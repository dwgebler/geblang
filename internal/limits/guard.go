package limits

import (
	"errors"
	"io"
	"math"
	"os"
	goruntime "runtime"
	"runtime/debug"
	"runtime/metrics"
	"slices"
	"sync"
	"sync/atomic"
	"time"
)

const (
	watchInterval = 5 * time.Millisecond
	// exitGrace bounds how long the last line and cleanup may hold up the exit.
	exitGrace       = 2 * time.Second
	memoryExitGrace = 500 * time.Millisecond
	freezeGrace     = 100 * time.Millisecond
	// defaultMaxStack is what Go uses on 64-bit systems.
	defaultMaxStack = min(1_000_000_000, math.MaxInt)
)

type guard struct {
	set     Set
	started time.Time
	stopped atomic.Bool
	written atomic.Int64
	stdout  *stream
	stderr  *stream
	mu      sync.Mutex
	subject string
	onExit  []func()
}

// active is set once, before the program starts, and never changed.
var active *guard

// Options says what the platform may enforce for the caller.
type Options struct {
	// SoleProcess is true when the program cannot start processes, which would inherit the kernel's memory ceiling.
	SoleProcess bool
}

// Start begins enforcing set for the rest of the process. It must run before the program starts, and only once.
func Start(set Set, opts Options) error {
	if set[CPU] > 0 {
		if _, err := cpuTime(); err != nil {
			return errors.New("a CPU time limit is not supported on " + goruntime.GOOS)
		}
	}
	if set[Time]+set[CPU]+set[Memory]+set[Output] == 0 {
		return nil
	}
	if active != nil {
		return errors.New("limits are already set")
	}
	g := &guard{set: set, started: time.Now()}
	g.stdout, g.stderr = &stream{g: g, file: os.Stdout}, &stream{g: g, file: os.Stderr}
	active = g
	// With one processor a long native call would hold off the watcher until it ends.
	if goruntime.GOMAXPROCS(0) < 2 {
		goruntime.GOMAXPROCS(2)
	}
	if set[Memory] > 0 {
		g.limitCollector()
		if opts.SoleProcess {
			limitKernelMemory(set[Memory])
		}
	}
	if set[CPU] > 0 {
		limitKernelCPU(set.Duration(CPU))
	}
	if set[Time] > 0 {
		time.AfterFunc(set.Duration(Time), func() { g.stop(Time) })
	}
	if set[CPU]+set[Memory] > 0 {
		go g.watch()
	}
	return nil
}

// Stdout is the program's standard output, counted when an output limit is set.
func Stdout() io.Writer {
	if active == nil {
		return os.Stdout
	}
	return active.stdout
}

// Stderr is the program's standard error, counted when an output limit is set.
func Stderr() io.Writer {
	if active == nil {
		return os.Stderr
	}
	return active.stderr
}

// SetSubject names what is running, for the line a limit prints.
func SetSubject(text string) {
	if active != nil {
		active.mu.Lock()
		active.subject = text
		active.mu.Unlock()
	}
}

// OnExit runs fn when a limit ends the process, the last one added first; an ordinary exit does not call it.
func OnExit(fn func()) {
	if active != nil {
		active.mu.Lock()
		active.onExit = append(active.onExit, fn)
		active.mu.Unlock()
	}
}

// Settle never returns once a limit has been reached, so an ordinary exit cannot replace its exit code. Call it before the process exits.
func Settle() {
	if active != nil && active.stopped.Load() {
		select {}
	}
}

// stop ends the process for kind and never returns.
func (g *guard) stop(kind Kind) {
	if !g.stopped.CompareAndSwap(false, true) {
		select {}
	}
	grace := exitGrace
	if kind == Memory {
		grace = memoryExitGrace
	}
	done := make(chan struct{})
	// Nobody may be reading standard error, so the write must not hold up the exit.
	go func() {
		defer close(done)
		g.stdout.freeze()
		g.stderr.freeze()
		_, _ = os.Stderr.WriteString(g.lastLine(kind))
		g.mu.Lock()
		hooks := g.onExit
		g.mu.Unlock()
		for _, hook := range slices.Backward(hooks) {
			hook()
		}
	}()
	select {
	case <-done:
	case <-time.After(grace):
	}
	os.Exit(kinds[kind].exitCode)
}

func (g *guard) lastLine(kind Kind) string {
	g.mu.Lock()
	defer g.mu.Unlock()
	line := "geblang: " + g.set.exceeded(kind)
	if g.subject != "" {
		line += " in " + g.subject
	}
	if g.stderr.midLine.Load() || g.stdout.midLine.Load() && sameFile(os.Stdout, os.Stderr) {
		line = "\n" + line
	}
	return line + "\n"
}

// take reserves up to n bytes of the output limit.
func (g *guard) take(n int) int {
	limit := g.set[Output]
	if limit == 0 {
		return n
	}
	for {
		written := g.written.Load()
		granted := min(int64(n), limit-written)
		if g.written.CompareAndSwap(written, written+granted) {
			return int(granted)
		}
	}
}

func sameFile(a, b *os.File) bool {
	infoA, errA := a.Stat()
	infoB, errB := b.Stat()
	return errA == nil && errB == nil && os.SameFile(infoA, infoB)
}

// stream counts what is written to a file.
type stream struct {
	g    *guard
	file *os.File
	mu   sync.Mutex
	// midLine is true while the last thing written is an unfinished line.
	midLine atomic.Bool
}

func (s *stream) Write(p []byte) (int, error) {
	s.mu.Lock()
	if s.g.stopped.Load() {
		s.mu.Unlock()
		// Nothing the program writes may follow the limit's own line.
		select {}
	}
	granted := s.g.take(len(p))
	var n int
	var err error
	if granted > 0 || len(p) == 0 {
		n, err = s.file.Write(p[:granted])
	}
	if n > 0 {
		s.midLine.Store(p[n-1] != '\n')
	}
	s.mu.Unlock()
	if granted < len(p) {
		s.g.stop(Output)
	}
	return n, err
}

// freeze waits for a write in progress, unless nobody is reading it.
func (s *stream) freeze() {
	for deadline := time.Now().Add(freezeGrace); !s.mu.TryLock() && time.Now().Before(deadline); {
		time.Sleep(time.Millisecond)
	}
}

// File is the file behind the stream, for terminal checks.
func (s *stream) File() *os.File { return s.file }

// FileOf is the file w writes to, or nil.
func FileOf(w any) *os.File {
	if s, ok := w.(*stream); ok {
		return s.file
	}
	file, _ := w.(*os.File)
	return file
}

// Buffer is output held back until later, such as a test file's.
type Buffer interface {
	io.Writer
	String() string
}

// Capture counts what is written to buffer as output, and prints it if a limit ends the process first; release ends that.
func Capture(buffer Buffer) (w io.Writer, release func()) {
	if active == nil {
		return buffer, func() {}
	}
	c := &capture{g: active, buffer: buffer}
	OnExit(c.flush)
	return c, c.release
}

type capture struct {
	g      *guard
	mu     sync.Mutex
	buffer Buffer
	over   bool
}

func (c *capture) Write(p []byte) (int, error) {
	granted := c.g.take(len(p))
	c.mu.Lock()
	n, err := c.buffer.Write(p[:granted])
	c.mu.Unlock()
	if granted < len(p) {
		c.g.stop(Output)
	}
	return n, err
}

func (c *capture) flush() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.over {
		_, _ = os.Stdout.WriteString(c.buffer.String())
	}
}

func (c *capture) release() {
	c.mu.Lock()
	c.over = true
	c.mu.Unlock()
}

// limitCollector makes the garbage collector work harder as the program nears the limit.
func (g *guard) limitCollector() {
	target := g.set[Memory] - g.set[Memory]/8
	if current := debug.SetMemoryLimit(-1); target < current {
		debug.SetMemoryLimit(target)
	}
	// Go ends the process when one stack passes 1 GB; above that the watcher must be what stops a deep recursion.
	debug.SetMaxStack(int(max(defaultMaxStack, min(g.set[Memory], math.MaxInt/4)*4)))
	debug.FreeOSMemory()
}

func (g *guard) watch() {
	memory := memoryWatch{limit: g.set[Memory]}
	for {
		time.Sleep(watchInterval)
		if g.set[CPU] > 0 {
			if used, err := cpuTime(); err == nil && used >= g.set.Duration(CPU) {
				g.stop(CPU)
			}
		}
		if g.set[Memory] > 0 && memory.over(mappedMemory()) {
			g.stop(Memory)
		}
	}
}

// memoryWatch tells a program that needs too much memory from one that has garbage left to collect.
type memoryWatch struct {
	limit int64
	// collected is open while a collection started for this check runs.
	collected chan struct{}
}

func (m *memoryWatch) over(used int64) bool {
	if used <= m.limit {
		return false
	}
	// Far over, a collection would only give the program time to take more.
	if used > m.limit+m.limit/2 {
		return true
	}
	if m.collected == nil {
		done := make(chan struct{})
		m.collected = done
		go func() {
			debug.FreeOSMemory()
			close(done)
		}()
		return false
	}
	select {
	case <-m.collected:
		m.collected = nil
		return mappedMemory() > m.limit
	default:
		return false
	}
}

// mappedMemory is what the Go runtime holds from the operating system: heap, stacks and its own tables.
func mappedMemory() int64 {
	samples := []metrics.Sample{{Name: "/memory/classes/total:bytes"}, {Name: "/memory/classes/heap/released:bytes"}}
	metrics.Read(samples)
	return int64(samples[0].Value.Uint64() - samples[1].Value.Uint64())
}
