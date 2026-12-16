package runtime

import (
	goruntime "runtime"
	"sync"
	"sync/atomic"
)

// GeneratorPipe hands control between a generator body on its own goroutine and its consumer, so only one of them runs at a time.
type GeneratorPipe struct {
	items     chan generatorPipeItem
	resume    chan struct{}
	done      chan struct{}
	finished  chan struct{}
	stop      sync.Once
	mu        sync.Mutex
	started   bool
	ended     bool
	endErr    error
	closeErr  error
	mapErr    func(error) error
	parked    atomic.Bool
	abandoned atomic.Bool
	consumer  any
}

// pipeHandle is what a generator's closures hold, so a copied Generator keeps the body alive too.
type pipeHandle struct{ pipe *GeneratorPipe }

type generatorPipeItem struct {
	value Value
	err   error
}

func NewGeneratorPipe() *GeneratorPipe {
	return &GeneratorPipe{
		items:    make(chan generatorPipeItem),
		resume:   make(chan struct{}),
		done:     make(chan struct{}),
		finished: make(chan struct{}),
	}
}

// Yield delivers value and parks the body until the consumer asks for more; false means the generator was closed.
func (p *GeneratorPipe) Yield(value Value) bool {
	select {
	case p.items <- generatorPipeItem{value: value}:
	case <-p.done:
		return p.closed()
	}
	select {
	case <-p.resume:
		return true
	case <-p.done:
		return p.closed()
	}
}

// closed ends an abandoned body's goroutine outright: no program code may run once nothing can step the generator.
func (p *GeneratorPipe) closed() bool {
	if p.abandoned.Load() {
		goruntime.Goexit()
	}
	return false
}

func (p *GeneratorPipe) abandon() {
	p.abandoned.Store(true)
	p.stop.Do(func() { close(p.done) })
}

// Finish ends the body; it must be the body goroutine's last step.
func (p *GeneratorPipe) Finish(err error) {
	if err != nil {
		select {
		case p.items <- generatorPipeItem{err: err}:
		case <-p.done:
			p.closeErr = err
		}
	}
	close(p.items)
	close(p.finished)
}

// Generator wraps the pipe; start launches the body goroutine on the first step and mapErr converts a body error for the consumer.
func (p *GeneratorPipe) Generator(start func(), mapErr func(error) error) *Generator {
	p.mapErr = mapErr
	h := &pipeHandle{pipe: p}
	goruntime.AddCleanup(h, (*GeneratorPipe).abandon, p)
	gen := NewClosableGenerator(nil, func() error {
		defer goruntime.KeepAlive(h)
		return h.pipe.close()
	})
	gen.nextFor = func(consumer any) (Value, bool, error) {
		p := h.pipe
		// The consumer may hold nothing else while it waits, so a collection mid-step must not abandon the body.
		defer goruntime.KeepAlive(h)
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.ended {
			return nil, false, p.endErr
		}
		p.consumer = consumer
		if !p.started {
			p.started = true
			start()
		} else if p.parked.CompareAndSwap(true, false) {
			select {
			case p.resume <- struct{}{}:
			case <-p.finished:
			}
		}
		item, ok := <-p.items
		p.consumer = nil
		if !ok {
			p.ended = true
			return nil, false, nil
		}
		if item.err != nil {
			p.ended = true
			p.endErr = mapErr(item.err)
			return nil, false, p.endErr
		}
		p.parked.Store(true)
		return item.value, true, nil
	}
	return gen
}

// Consumer names the runtime driving the current step; only the body may read it, between a resume and its next yield.
func (p *GeneratorPipe) Consumer() any {
	return p.consumer
}

// close runs a parked body's pending cleanup to completion, returning the error or exit that cleanup raised.
func (p *GeneratorPipe) close() error {
	p.stop.Do(func() { close(p.done) })
	if !p.parked.CompareAndSwap(true, false) {
		return nil
	}
	<-p.finished
	if p.closeErr == nil {
		return nil
	}
	return p.mapErr(p.closeErr)
}
