// Package sigexit runs cleanup before a signal ends the process, which still dies by that signal.
package sigexit

import (
	"os"
	"os/signal"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// grace bounds how long cleanup may hold up the exit.
const grace = 3 * time.Second

var (
	mu      sync.Mutex
	watch   sync.Once
	nextID  int
	hooks   = map[int]func(){}
	claimed = map[os.Signal]int{}
	ending  atomic.Bool
	// events is the watcher's queue; nil until it starts.
	events chan os.Signal
)

// released queues the end of a claim behind the signals received while it held.
type released struct{ sig os.Signal }

func (r released) String() string { return "released " + r.sig.String() }
func (released) Signal()          {}

// OnExit runs fn when SIGINT, SIGTERM or SIGHUP ends the process; remove takes it off again. An ordinary exit does not call it.
func OnExit(fn func()) (remove func()) {
	mu.Lock()
	nextID++
	id := nextID
	hooks[id] = fn
	mu.Unlock()
	watch.Do(start)
	return func() {
		mu.Lock()
		delete(hooks, id)
		mu.Unlock()
	}
}

// Claim leaves sig to another handler until release is called.
func Claim(sig os.Signal) (release func()) {
	mu.Lock()
	claimed[sig]++
	mu.Unlock()
	return sync.OnceFunc(func() {
		// Stop waits for a delivery under way, so the watcher's copy of a handled signal is queued.
		signal.Stop(make(chan os.Signal))
		mu.Lock()
		queue := events
		if queue == nil {
			claimed[sig]--
		}
		mu.Unlock()
		if queue != nil {
			queue <- released{sig}
		}
	})
}

// Settle never returns once a signal is ending the process, so what cleanup breaks cannot surface as an error or another exit code.
func Settle() {
	if ending.Load() {
		select {}
	}
}

func start() {
	ch := make(chan os.Signal, 4)
	for _, sig := range []os.Signal{syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP} {
		// Notify would turn on a signal that nohup or a background shell had turned off.
		if !signal.Ignored(sig) {
			signal.Notify(ch, sig)
		}
	}
	mu.Lock()
	events = ch
	mu.Unlock()
	go func() {
		for sig := range ch {
			mu.Lock()
			if end, ok := sig.(released); ok {
				claimed[end.sig]--
				mu.Unlock()
				continue
			}
			free := claimed[sig] == 0
			mu.Unlock()
			if free {
				End(sig)
			}
		}
	}()
}

// End runs the cleanup and ends the process as sig would, even when sig is claimed. It never returns.
func End(sig os.Signal) {
	if !ending.CompareAndSwap(false, true) {
		select {}
	}
	mu.Lock()
	var running sync.WaitGroup
	for _, hook := range hooks {
		running.Go(hook)
	}
	mu.Unlock()
	done := make(chan struct{})
	go func() {
		running.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(grace):
	}
	signal.Reset(sig)
	raise(sig)
	select {}
}
