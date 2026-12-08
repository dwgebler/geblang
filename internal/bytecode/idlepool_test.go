package bytecode

import (
	"runtime"
	"testing"
)

func fillIdlePool(p *IdleVMPool, n int) []*VM {
	vms := make([]*VM, n)
	for i := range vms {
		vms[i] = &VM{}
		p.Put(vms[i])
	}
	return vms
}

func TestIdleVMPoolCapsRetained(t *testing.T) {
	p := NewIdleVMPool(3, 1)
	fillIdlePool(p, 3)
	if p.Put(&VM{}) {
		t.Fatal("Put past max should report false")
	}
	if got := p.Idle(); got != 3 {
		t.Fatalf("idle = %d, want 3", got)
	}
}

func TestIdleVMPoolTrimReleasesUnusedDownToFloor(t *testing.T) {
	p := NewIdleVMPool(16, 2)
	vms := fillIdlePool(p, 10)
	p.trim()
	if got := p.Idle(); got != 10 {
		t.Fatalf("first trim must keep VMs pooled during the period, idle = %d", got)
	}
	p.trim()
	if got := p.Idle(); got != 2 {
		t.Fatalf("idle after a quiet period = %d, want floor 2", got)
	}
	if a, b := p.Get(), p.Get(); a != vms[9] || b != vms[8] {
		t.Fatal("trim must release the oldest VMs and keep the most recent")
	}
}

func TestIdleVMPoolTrimKeepsVMsInUse(t *testing.T) {
	p := NewIdleVMPool(16, 0)
	fillIdlePool(p, 8)
	p.trim()
	for range 5 {
		a, b, c := p.Get(), p.Get(), p.Get()
		p.Put(a)
		p.Put(b)
		p.Put(c)
	}
	p.trim()
	if got := p.Idle(); got != 3 {
		t.Fatalf("idle = %d, want the 3 VMs the period used", got)
	}
	p.Get()
	p.Get()
	p.Get()
	p.trim()
	if got := p.Idle(); got != 0 {
		t.Fatalf("idle = %d, want 0", got)
	}
}

func TestIdleVMPoolRegistryDropsCollectedPools(t *testing.T) {
	before := func() int {
		idlePools.mu.Lock()
		defer idlePools.mu.Unlock()
		return len(idlePools.pools)
	}
	trimIdleVMPools()
	base := before()
	for range 50 {
		NewIdleVMPool(4, 0)
	}
	runtime.GC()
	trimIdleVMPools()
	if got := before(); got > base {
		t.Fatalf("registry kept %d collected pools", got-base)
	}
}
