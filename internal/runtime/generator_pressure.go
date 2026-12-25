package runtime

import (
	goruntime "runtime"
	"runtime/metrics"
	"sync"
	"sync/atomic"
	"time"
)

const (
	minBodiesPerCollection = 1024
	// parkedBodyBytes is roughly what one waiting body keeps from the system.
	parkedBodyBytes = 64 << 10
	crowdedBodies   = 64
	// maxCollectionRounds bounds the time a body can wait for one collection.
	maxCollectionRounds = 32
)

// generatorBodies bounds the bodies of dropped generators: only a collection finds them, and the collector's own pacing falls behind because every waiting body raises its next goal.
var generatorBodies bodyPressure

// GeneratorsCrowded reports whether so many generators wait at a yield that each should hold as little as it can.
func GeneratorsCrowded() bool { return generatorBodies.waiting.Load() > crowdedBodies }

type bodyPressure struct {
	waiting atomic.Int64
	// soft is the count that starts a collection, 0 until the first one; at twice that a new body waits for it.
	soft atomic.Int64
	// births numbers the bodies; released counts the ends of those numbered up to horizon, the ones the running collection may find.
	births, horizon, released atomic.Int64
	// leaving counts dropped bodies told to exit that have not yet.
	leaving    atomic.Int64
	mu         sync.Mutex
	collecting chan struct{}
	// base is the live heap without dropped bodies, as last measured; only the running collection uses it.
	base int64
}

// started counts a new body and returns its number.
func (b *bodyPressure) started() int64 {
	count := b.waiting.Add(1)
	number := b.births.Add(1)
	soft := max(b.soft.Load(), minBodiesPerCollection)
	if count <= soft {
		return number
	}
	done := b.collect()
	if count > 2*soft {
		<-done
	}
	return number
}

func (b *bodyPressure) ended(number int64) {
	b.waiting.Add(-1)
	if number <= b.horizon.Load() {
		b.released.Add(1)
	}
}

// collect starts a collection unless one is running and returns the channel closed when it is over.
func (b *bodyPressure) collect() <-chan struct{} {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.collecting != nil {
		return b.collecting
	}
	done := make(chan struct{})
	b.collecting = done
	go func() {
		b.released.Store(0)
		b.horizon.Store(b.births.Load())
		left := b.waiting.Load()
		// A generator that only a dropped body's own calls hold goes in the round after that body.
		found := left
		for round := 0; round < maxCollectionRounds && found > 0 && left > crowdedBodies; round++ {
			before := b.released.Load()
			goruntime.GC()
			found = b.settled() - before
			left = max(left-found, 0)
		}
		ranOut := found > 0 && left > crowdedBodies
		live := liveHeapBytes()
		if found > 0 && live > b.base+found*parkedBodyBytes {
			// The bodies just found still counted as live; allowing for them would let more wait each time.
			goruntime.GC()
			live, found = liveHeapBytes(), 0
		}
		if found == 0 || live < b.base {
			b.base = live
		}
		room := max(left, minBodiesPerCollection, b.base/parkedBodyBytes)
		if ranOut {
			// The rounds ran out before the dropped bodies did.
			room = minBodiesPerCollection
		}
		b.soft.Store(left + room)
		b.mu.Lock()
		b.collecting = nil
		b.mu.Unlock()
		close(done)
	}()
	return done
}

// settled waits for the bodies a collection found to end and returns how many have since the horizon was set.
func (b *bodyPressure) settled() int64 {
	queued := runtimeMetric("/gc/cleanups/queued:cleanups")
	// Some other cleanup may block, so this gives up when nothing moves for a while.
	for last, idle := int64(-1), 0; idle < 500; idle++ {
		executed, leaving := runtimeMetric("/gc/cleanups/executed:cleanups"), b.leaving.Load()
		if executed >= queued && leaving == 0 {
			break
		}
		if moved := executed - leaving; moved != last {
			last, idle = moved, 0
		}
		time.Sleep(200 * time.Microsecond)
	}
	return b.released.Load()
}

func liveHeapBytes() int64 { return runtimeMetric("/gc/heap/live:bytes") }

func runtimeMetric(name string) int64 {
	sample := []metrics.Sample{{Name: name}}
	metrics.Read(sample)
	if sample[0].Value.Kind() != metrics.KindUint64 {
		return 0
	}
	return int64(sample[0].Value.Uint64())
}
