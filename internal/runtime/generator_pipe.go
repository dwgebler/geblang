package runtime

import (
	goruntime "runtime"
	"sync"
	"sync/atomic"
)

// GeneratorPipe hands control between a generator body on its own goroutine and its consumer, so only one of them runs at a time.
type GeneratorPipe struct {
	items     chan generatorPipeItem
	resume    chan generatorPipeWake
	abandoned chan struct{}
	finished  chan struct{}
	mu        sync.Mutex
	started   bool
	ended     bool
	endErr    error
	closeErr  error
	mapErr    func(error) error
	// parked is true while the body waits at a yield; whoever clears it wakes the body and waits for the outcome.
	parked atomic.Bool
	closed atomic.Bool
	// stepper and stepping belong to the body once it has started; stepping means a step is waiting for its outcome.
	stepper  any
	stepping bool
	body     *CallBody
	// number is the body's place among all started bodies.
	number int64
	// owner is the task the body belongs to once ownerKnown; goroutine is the body's id in bodyPipes, 0 while it is not there.
	owner      *Task
	ownerKnown bool
	goroutine  int64
	// kept passes what the body puts aside to the handle and back; asks is a running body's question to the goroutine waiting for it and asked the answer.
	kept  any
	asks  func() *Task
	asked *Task
}

// pipeHandle is what a generator's closures hold, so a copied Generator keeps the body alive too.
type pipeHandle struct {
	pipe *GeneratorPipe
	// kept is what the waiting body put aside; held here and not on the body's stack, it goes in the same collection as the generator.
	kept any
}

// generatorPipeWake wakes a parked body for stepper, to go on or, when closing, to clean up.
type generatorPipeWake struct {
	stepper any
	closing bool
}

type generatorPipeItem struct {
	value Value
	err   error
}

func NewGeneratorPipe() *GeneratorPipe {
	return &GeneratorPipe{
		items:     make(chan generatorPipeItem),
		resume:    make(chan generatorPipeWake),
		abandoned: make(chan struct{}),
		finished:  make(chan struct{}),
	}
}

// ForBody makes body the generator's depth record, which counts as running only during a step.
func (p *GeneratorPipe) ForBody(body *CallBody) *GeneratorPipe {
	p.body, body.parked = body, &p.parked
	return p
}

// Yield delivers value and parks the body until the consumer asks for more; false means the generator was closed.
func (p *GeneratorPipe) Yield(value Value) bool {
	resumed, _ := p.YieldKeeping(value, nil)
	return resumed
}

// YieldKeeping is Yield for a body that puts kept aside for the wait and gets it back when woken; it must hold no other reference to kept.
func (p *GeneratorPipe) YieldKeeping(value Value, kept any) (bool, any) {
	// A close made during this step ends it here, while its stepper still waits.
	if !p.stepping || p.closed.Load() {
		return false, kept
	}
	p.kept, kept = kept, nil
	p.items <- generatorPipeItem{value: value}
	p.stepper, p.stepping = nil, false
	select {
	case wake := <-p.resume:
		p.stepper, p.stepping = wake.stepper, !wake.closing
		p.bind()
		kept, p.kept = p.kept, nil
		return !wake.closing, kept
	case <-p.abandoned:
		p.unbind()
		generatorBodies.ended(p.number)
		generatorBodies.leaving.Add(-1)
		// No program code may run once nothing can step the generator.
		goruntime.Goexit()
		return false, nil
	}
}

func (p *GeneratorPipe) abandon() {
	if p.parked.Load() {
		generatorBodies.leaving.Add(1)
	}
	close(p.abandoned)
}

// Run runs the body on the calling goroutine.
func (p *GeneratorPipe) Run(body func() (Value, error)) (Value, error) {
	p.bind()
	return body()
}

// bind makes the body's goroutine known; a known body may still step it for a task that has ended.
func (p *GeneratorPipe) bind() {
	if p.goroutine == 0 && (boundTasks.Load() > 0 || boundPipes.Load() > 0) {
		p.goroutine = GoroutineID()
		bodyPipes.Store(p.goroutine, p)
		boundPipes.Add(1)
	}
}

func (p *GeneratorPipe) unbind() {
	if p.goroutine != 0 {
		bodyPipes.Delete(p.goroutine)
		boundPipes.Add(-1)
		p.goroutine = 0
	}
}

// owningTask is found when first needed: looking it up at every start would walk the starter's whole stack.
func (p *GeneratorPipe) owningTask() *Task {
	if !p.ownerKnown {
		p.owner, p.ownerKnown = p.askStepper(OwningTask), true
	}
	return p.owner
}

// askStepper has the goroutine waiting for this step or close answer; only the body may call it.
func (p *GeneratorPipe) askStepper(question func() *Task) *Task {
	p.asks = question
	p.items <- generatorPipeItem{}
	<-p.resume
	task := p.asked
	p.asked = nil
	return task
}

// next is the body's next item, once the questions before it are answered.
func (p *GeneratorPipe) next() (generatorPipeItem, bool) {
	for {
		item, ok := <-p.items
		if p.asks == nil {
			return item, ok
		}
		p.asked, p.asks = p.asks(), nil
		p.resume <- generatorPipeWake{}
	}
}

// Finish ends the body; it must be the body goroutine's last step.
func (p *GeneratorPipe) Finish(err error) {
	p.body.End()
	p.unbind()
	generatorBodies.ended(p.number)
	if err != nil && p.stepping {
		p.items <- generatorPipeItem{err: err}
	} else {
		p.closeErr = err
	}
	p.stepper = nil
	close(p.items)
	close(p.finished)
}

// Generator wraps the pipe; start launches the body goroutine on the first step and mapErr converts a body error for the consumer.
func (p *GeneratorPipe) Generator(start func(), mapErr func(error) error) *Generator {
	p.mapErr = mapErr
	h := &pipeHandle{pipe: p}
	goruntime.AddCleanup(h, (*GeneratorPipe).abandon, p)
	return NewSteppedGenerator(func(stepper any) (Value, bool, error) {
		// The consumer may hold nothing else while it waits, so a collection mid-step must not abandon the body.
		defer goruntime.KeepAlive(h)
		return h.step(start, stepper)
	}, func(stepper any) error {
		defer goruntime.KeepAlive(h)
		h.pipe.closed.Store(true)
		return h.cleanUp(stepper)
	})
}

func (h *pipeHandle) step(start func(), stepper any) (Value, bool, error) {
	p := h.pipe
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.ended {
		return nil, false, p.endErr
	}
	if !p.started {
		p.started = true
		p.stepper, p.stepping = stepper, true
		p.number = generatorBodies.started()
		start()
	} else if p.parked.CompareAndSwap(true, false) {
		p.resume <- h.wake(stepper, false)
	}
	item, ok := p.next()
	if !ok {
		p.ended = true
		return nil, false, nil
	}
	if item.err != nil {
		p.ended = true
		p.endErr = p.mapErr(item.err)
		return nil, false, p.endErr
	}
	h.kept, p.kept = p.kept, nil
	p.parked.Store(true)
	// Another task's close found the body running and left its cleanup to this step.
	if p.closed.Load() {
		if err := h.cleanUp(stepper); err != nil {
			return nil, false, err
		}
	}
	return item.value, true, nil
}

// Stepper names the runtime that asked for the step or close now running, nil when there is none; only the body may call it.
func (p *GeneratorPipe) Stepper() any {
	return p.stepper
}

// cleanUp runs a parked body's pending cleanup to completion for stepper, returning the error or exit that cleanup raised; a body that is running ends at its next yield instead.
func (h *pipeHandle) cleanUp(stepper any) error {
	p := h.pipe
	if !p.parked.CompareAndSwap(true, false) {
		return nil
	}
	p.resume <- h.wake(stepper, true)
	p.next()
	<-p.finished
	if p.closeErr == nil {
		return nil
	}
	return p.mapErr(p.closeErr)
}

// wake gives the body back what it put aside.
func (h *pipeHandle) wake(stepper any, closing bool) generatorPipeWake {
	h.pipe.kept, h.kept = h.kept, nil
	return generatorPipeWake{stepper: stepper, closing: closing}
}
