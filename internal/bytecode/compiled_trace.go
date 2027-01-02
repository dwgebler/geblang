package bytecode

import (
	"encoding/binary"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"

	values "geblang/internal/runtime"
)

// Compiled calls leave no record, so a trace reads them from the Go stack when an error is made.

// compiledLines maps each generated package to the source lines of its calls.
var compiledLines = map[string]*lineTable{}

type lineTable struct {
	text string
	once sync.Once
	line map[int]sourceLine
}

// sourceLine is a Geblang line; tail marks a tail call, whose function has left the trace, and whole a unit that runs the whole function of the VM's frame.
type sourceLine struct {
	line        int32
	tail, whole bool
}

// What CompiledLine adds to a source line.
const (
	CompiledLineTail  = 1
	CompiledLineWhole = 2
)

// AppendCompiledLine adds a generated line to a table for RegisterCompiledLines; skipped counts the Go lines since the one before.
func AppendCompiledLine(table []byte, skipped, line, mark int) []byte {
	return binary.AppendUvarint(binary.AppendUvarint(table, uint64(skipped)), uint64(line)<<2|uint64(mark))
}

// RegisterCompiledLines adds the line table of a generated package.
func RegisterCompiledLines(pkg, table string) { compiledLines[pkg] = &lineTable{text: table} }

func (t *lineTable) at(goLine int) sourceLine {
	t.once.Do(func() {
		t.line = map[int]sourceLine{}
		text := []byte(t.text)
		next := func() int {
			v, n := binary.Uvarint(text)
			text = text[max(n, 1):]
			return int(v)
		}
		for at := 0; len(text) > 0; {
			at += next()
			code := next()
			t.line[at] = sourceLine{line: int32(code >> 2), tail: code&CompiledLineTail != 0, whole: code&CompiledLineWhole != 0}
		}
	})
	return t.line[goLine]
}

type stackEntry uint8

const (
	otherCode stackEntry = iota
	capturing            // no VM code ran between the compiled code and the capture
	vmLoop
	compiledFunction
	compiledUnit
	generalStep
	finishedByVM
	workerCall
	callbackCall
	leasedCall
)

var vmEntries = map[string]stackEntry{
	"Run": vmLoop, "CompiledGeneral": generalStep, "finishFunction": finishedByVM,
	"callWorker": workerCall, "callCompiled": callbackCall, "runEntryForCaller": leasedCall,
}

// codeFrame is what one Go frame stands for.
type codeFrame struct {
	entry      stackEntry
	number, fn int32
	sourceLine
}

// codeFrames remembers the codeFrame of each return address.
var codeFrames sync.Map

func codeFrameAt(pc uintptr) codeFrame {
	if known, ok := codeFrames.Load(pc); ok {
		return known.(codeFrame)
	}
	frame, _ := runtime.CallersFrames([]uintptr{pc}).Next()
	code := codeFrame{}
	if method, ok := strings.CutPrefix(frame.Function, "geblang/internal/bytecode.(*VM)."); ok {
		code.entry = vmEntries[method]
	} else if dot := strings.LastIndexByte(frame.Function, '.'); dot > 0 {
		if table := compiledLines[frame.Function[:dot]]; table != nil {
			code = compiledFrame(frame.Function[dot+1:])
			code.sourceLine = table.at(frame.Line)
		}
	}
	codeFrames.Store(pc, code)
	return code
}

// compiledFrame reads the name of a generated function: D or r, its chunk's number and its own.
func compiledFrame(name string) codeFrame {
	first, second, ok := strings.Cut(name[1:], "_")
	number, err := strconv.Atoi(first)
	fn, err2 := strconv.Atoi(second)
	if !ok || err != nil || err2 != nil {
		return codeFrame{}
	}
	switch name[0] {
	case 'D':
		return codeFrame{entry: compiledFunction, number: int32(number), fn: int32(fn)}
	case 'r':
		return codeFrame{entry: compiledUnit, number: int32(number)}
	}
	return codeFrame{}
}

// codeRun is compiled functions that called each other without the VM, innermost first; above is what the innermost called and below what called the outermost.
type codeRun struct {
	above, below stackEntry
	number       int32
	frames       []codeFrame
	unit         sourceLine
}

// callLine is the line that the run is at.
func (r *codeRun) callLine() int {
	if len(r.frames) > 0 {
		return int(r.frames[0].line)
	}
	return int(r.unit.line)
}

// codeTrace is the compiled code on a goroutine's stack; a walk over its VMs takes the runs in turn.
type codeTrace struct {
	runs []codeRun
	next int
	// fromWorker tells that the run taken last was called by compiled code of another VM.
	fromWorker bool
	taken      []usedEntries
}

// readCodeTrace returns nil when the goroutine runs no compiled code.
func readCodeTrace() *codeTrace {
	var few [128]uintptr
	pcs := few[:]
	n := runtime.Callers(2, pcs)
	for n == len(pcs) {
		pcs = make([]uintptr, 4*len(pcs))
		n = runtime.Callers(2, pcs)
	}
	var runs []codeRun
	above, open := capturing, false
	end := func(below stackEntry) {
		if open {
			runs[len(runs)-1].below = below
			open = false
		}
	}
	begin := func(number int32) *codeRun {
		if !open {
			runs = append(runs, codeRun{above: above, number: number})
			open = true
		}
		return &runs[len(runs)-1]
	}
	for _, pc := range pcs[:n] {
		switch code := codeFrameAt(pc); code.entry {
		case otherCode:
		case compiledFunction:
			run := begin(code.number)
			run.frames = append(run.frames, code)
		case compiledUnit:
			if open || above == capturing || above == workerCall {
				begin(code.number).unit = code.sourceLine
				end(compiledUnit)
			}
			above = vmLoop
		default:
			end(code.entry)
			above = code.entry
		}
	}
	if len(runs) == 0 {
		return nil
	}
	return &codeTrace{runs: runs}
}

// called reports that compiled code made the call to the VM that frames described last, and callLine where.
func (t *codeTrace) called() bool { return t != nil && t.fromWorker && t.next < len(t.runs) }

func (t *codeTrace) callLine() int { return t.runs[t.next].callLine() }

// unmarked takes the run that reached this point without leaving a mark.
func (t *codeTrace) unmarked() *codeRun {
	if t.next < len(t.runs) {
		run := &t.runs[t.next]
		if t.next == 0 && run.above == capturing || t.fromWorker && run.above == workerCall {
			t.next++
			return run
		}
	}
	return nil
}

// marked takes the run that left vm's newest mark.
func (t *codeTrace) marked(number int32) *codeRun {
	for t.next < len(t.runs) {
		run := &t.runs[t.next]
		t.next++
		if run.number == number && (run.above == generalStep || run.above == finishedByVM) {
			return run
		}
	}
	return nil
}

func (t *codeTrace) takenOf(vm *VM) *int {
	for i := range t.taken {
		if t.taken[i].vm == vm {
			return &t.taken[i].count
		}
	}
	t.taken = append(t.taken, usedEntries{vm: vm})
	return &t.taken[len(t.taken)-1].count
}

// vmMark is where compiled code and a VM's own frames meet.
type vmMark struct {
	frames  int // the VM's frames below the compiled code's
	entries int // the re-entries of the VM at that time
	line    int // of the call of a callback
	// callback tells that the VM called compiled code, not the other way round.
	callback bool
	// host and baseline tell runs apart that start with no VM frame between them.
	host     *VM
	baseline int
}

func (vm *VM) mark(callback bool, line int) int {
	native := vm.native
	native.marks = append(native.marks, vmMark{frames: len(vm.frames), entries: len(vm.reentrySaved), callback: callback, line: line, host: vm.traceHost, baseline: vm.traceFrameBaseline})
	return len(native.marks) - 1
}

func (n *nativeState) unmark(at int) {
	n.marks[at].host = nil
	n.marks = n.marks[:at]
}

// runsCompiled reports whether this VM's own part of a trace may need the Go stack.
func (vm *VM) runsCompiled() bool {
	return vm.native != nil && (len(vm.native.marks) > 0 || vm.native.joining)
}

// tracedWhole reports that no line is missing in err's trace.
func tracedWhole(err *values.Error) bool {
	return err.ErrorLine != 0 && err.TopLevelLine != 0 &&
		!slices.ContainsFunc(err.TraceFrames[1:], func(f values.StackFrame) bool { return f.CallLine == 0 })
}

// inCompiledCode reports that the current activation runs compiled functions, which have no VM frames.
func (vm *VM) inCompiledCode() bool {
	if vm.native == nil || len(vm.native.marks) == 0 {
		return false
	}
	mark := &vm.native.marks[len(vm.native.marks)-1]
	return !mark.callback && mark.entries == len(vm.reentrySaved) && mark.host == vm.traceHost && mark.baseline == vm.traceFrameBaseline
}

// frames is contractFramesBetween for a run that compiled code takes part in.
func (t *codeTrace) frames(a activation) ([]values.StackFrame, int) {
	vm := a.vm
	w := frameWriter{vm: vm}
	base, top := max(a.baseline, 0), a.frames
	taken := t.takenOf(vm)
	mark := func(callback bool) *vmMark {
		if vm.native == nil || *taken >= len(vm.native.marks) {
			return nil
		}
		m := &vm.native.marks[len(vm.native.marks)-1-*taken]
		if m.callback != callback || m.entries != a.entries || m.host != a.host || m.baseline != a.baseline || m.frames < base || m.frames > top {
			return nil
		}
		*taken++
		return m
	}
	run := t.unmarked()
	t.fromWorker = false
	for {
		if run == nil {
			m := mark(false)
			if m == nil {
				break
			}
			if run = t.marked(vm.chunk.sharedMeta.compiled.number); run == nil {
				break
			}
			w.vmFrames(m.frames, top)
			if run.above == finishedByVM && top > m.frames {
				w.join = sameFrame
			}
			top = m.frames
		}
		for i := range run.frames {
			w.compiled(&run.frames[i])
		}
		switch run.below {
		case compiledUnit:
			if run.unit.whole {
				w.join = sameFrame
			} else {
				w.line = int(run.unit.line)
			}
		case callbackCall:
			if m := mark(true); m != nil {
				w.line = m.line
			}
		case workerCall:
			t.fromWorker = true
		}
		if run.below == workerCall || run.below == leasedCall {
			break
		}
		run = nil
	}
	w.vmFrames(base, top)
	return w.done()
}

type frameJoin uint8

const (
	nextFrame  frameJoin = iota
	sameFrame            // another record of the function just written
	leftByTail           // a function that the one just written replaced
)

// frameWriter puts frames together innermost first.
type frameWriter struct {
	vm      *VM
	out     []values.StackFrame
	current values.StackFrame
	started bool
	// line is where the next frame called the current one.
	line      int
	inherited bool
	join      frameJoin
	repeat    int
	tailLine  int
}

func (w *frameWriter) add(name string, callLine, repeat, tailLine int) {
	if w.join != nextFrame && w.started {
		w.repeat += repeat
		if w.tailLine == 0 {
			w.tailLine = tailLine
		}
		w.join = nextFrame
		return
	}
	w.flush()
	w.join = nextFrame
	w.current, w.repeat, w.tailLine = w.vm.traceFrame(name), repeat, tailLine
	if w.started {
		w.current.CallLine = callLine
	}
	w.started = true
}

func (w *frameWriter) flush() {
	if !w.started {
		return
	}
	w.out = append(w.out, w.current)
	if w.repeat > 0 {
		again := w.current
		again.CallLine, again.Repeat = w.tailLine, w.repeat
		w.out = append(w.out, again)
	}
}

func (w *frameWriter) compiled(code *codeFrame) {
	name := w.vm.curMod.Chunk.Functions[code.fn].Name
	line, repeat, tailLine := int(code.line), 0, 0
	if name == inlineFrameName {
		if w.join == nextFrame && !w.inherited {
			w.line = line
		}
		w.inline()
		return
	}
	if code.tail {
		w.join, repeat, tailLine = leftByTail, 1, line
	} else if w.inherited {
		line = w.line
	}
	w.add(name, line, repeat, tailLine)
	w.line, w.inherited = 0, false
}

// inline leaves out a frame for code that belongs to its caller, which takes over the line it was at.
func (w *frameWriter) inline() { w.join, w.inherited = nextFrame, true }

func (w *frameWriter) vmFrames(from, to int) {
	for i := to - 1; i >= from; i-- {
		frame := &w.vm.frames[i]
		if frame.functionName == inlineFrameName {
			w.inline()
			continue
		}
		w.add(frame.functionName, w.line, frame.tailRepeat, frame.tailCallLine)
		w.line, w.inherited = frame.callLine, false
	}
}

func (w *frameWriter) done() ([]values.StackFrame, int) {
	if !w.started {
		return nil, 0
	}
	w.flush()
	return w.out, w.line
}

// joinCaller continues the trace of an error that a call into another VM returned to compiled code, unless it is whole.
func (vm *VM) joinCaller(err error) error {
	fault, ok := boundaryFaultToError(err)
	if !ok || fault.TraceSealed() || fault.CallerLinked && fault.ErrorLine != 0 {
		return err
	}
	line := 0
	if code := readCodeTrace(); code != nil {
		line = code.callLine()
	}
	vm.native.joining = true
	fault = vm.mergeBoundaryFrames(boundaryErrorLine(fault, line), line)
	vm.native.joining = false
	return vmThrownError{err: fault}
}

// catchCompiled looks for a handler of an error from a call that compiled code made in this VM; its trace already has every caller.
func (vm *VM) catchCompiled(instruction Instruction, ip int, err error) (int, error) {
	fault, ok := boundaryFaultToError(err)
	if !ok {
		return 0, vm.callPropagate(instruction, err)
	}
	vm.pendingThrow = &fault
	return vm.jumpToExceptionHandler(instruction, ip)
}
