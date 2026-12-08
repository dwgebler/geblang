package bytecode

import (
	"sync"
	"time"
	"weak"
)

// IdleVMPool is a LIFO of idle VMs that grows to max under load and releases the VMs left unused for a whole trim period.
type IdleVMPool struct {
	mu   sync.Mutex
	free []*VM
	// low is the fewest idle VMs since the last trim: that many went unused all period.
	low   int
	max   int
	floor int
}

// idleVMTrimPeriod is how long a pooled VM may sit unused before it is released.
const idleVMTrimPeriod = 10 * time.Second

var idlePools struct {
	once  sync.Once
	mu    sync.Mutex
	pools []weak.Pointer[IdleVMPool]
}

// NewIdleVMPool returns a pool retaining at most max idle VMs and trimming down to floor.
func NewIdleVMPool(max, floor int) *IdleVMPool {
	p := &IdleVMPool{}
	p.Init(max, floor)
	return p
}

// Init sizes a zero pool and registers it for trimming; call it before the pool is shared.
func (p *IdleVMPool) Init(max, floor int) {
	p.max, p.floor = max, floor
	idlePools.once.Do(func() { go runIdleVMTrimmer() })
	idlePools.mu.Lock()
	idlePools.pools = append(idlePools.pools, weak.Make(p))
	idlePools.mu.Unlock()
}

func (p *IdleVMPool) Get() *VM {
	p.mu.Lock()
	n := len(p.free)
	if n == 0 {
		p.low = 0
		p.mu.Unlock()
		return nil
	}
	vm := p.free[n-1]
	p.free[n-1] = nil
	p.free = p.free[:n-1]
	if n-1 < p.low {
		p.low = n - 1
	}
	p.mu.Unlock()
	return vm
}

// Put keeps vm for reuse and reports false when the pool is full.
func (p *IdleVMPool) Put(vm *VM) bool {
	p.mu.Lock()
	if len(p.free) >= p.max {
		p.mu.Unlock()
		return false
	}
	p.free = append(p.free, vm)
	p.mu.Unlock()
	return true
}

// Idle reports how many VMs the pool holds.
func (p *IdleVMPool) Idle() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.free)
}

// trim drops the oldest VMs that stayed idle since the previous trim, keeping floor.
func (p *IdleVMPool) trim() {
	p.mu.Lock()
	drop := min(p.low, len(p.free)-p.floor)
	if drop > 0 {
		n := copy(p.free, p.free[drop:])
		clear(p.free[n:])
		p.free = p.free[:n]
	}
	if cap(p.free) > 2*p.floor+8 && cap(p.free) > 4*len(p.free) {
		p.free = append([]*VM(nil), p.free...)
	}
	p.low = len(p.free)
	p.mu.Unlock()
}

func runIdleVMTrimmer() {
	ticker := time.NewTicker(idleVMTrimPeriod)
	defer ticker.Stop()
	for range ticker.C {
		trimIdleVMPools()
	}
}

func trimIdleVMPools() {
	idlePools.mu.Lock()
	live := idlePools.pools[:0]
	var pools []*IdleVMPool
	for _, w := range idlePools.pools {
		if p := w.Value(); p != nil {
			live = append(live, w)
			pools = append(pools, p)
		}
	}
	clear(idlePools.pools[len(live):])
	idlePools.pools = live
	idlePools.mu.Unlock()
	for _, p := range pools {
		p.trim()
	}
}
