package runtime

import (
	goruntime "runtime"
	"testing"
)

// walkingPipe is a generator walking another depth-1 deep; aside says whether its body lets go of that one while it waits.
func walkingPipe(depth int, aside bool) *Generator {
	pipe := NewGeneratorPipe()
	body := func() {
		inner := NewGeneratorFromSlice([]Value{SmallInt{Value: 1}, SmallInt{Value: 2}})
		if depth > 1 {
			inner = walkingPipe(depth-1, aside)
		}
		for resumed := true; resumed; {
			value, ok, _ := inner.Next()
			if !ok {
				break
			}
			if !aside {
				resumed = pipe.Yield(value)
				continue
			}
			kept := any(inner)
			inner = nil
			resumed, kept = pipe.YieldKeeping(value, kept)
			inner = kept.(*Generator)
		}
		pipe.Finish(nil)
	}
	return pipe.Generator(func() { go body() }, func(err error) error { return err })
}

func mostWaiting(t *testing.T, chains, depth int, aside bool) int64 {
	most := int64(0)
	for range chains {
		if _, ok, err := walkingPipe(depth, aside).Next(); !ok || err != nil {
			t.Fatalf("first step: ok=%v err=%v", ok, err)
		}
		most = max(most, generatorBodies.waiting.Load())
	}
	return most
}

func TestGeneratorPipe_DroppedChain_KeepsWaitingBodiesBounded(t *testing.T) {
	// Arrange
	const chains, depth = 2000, 32

	// Act
	most := mostWaiting(t, chains, depth, true)

	// Assert
	if most > chains*depth/3 {
		t.Fatalf("%d of %d bodies waited at once", most, chains*depth)
	}
}

func TestGeneratorPipe_DroppedChainHeldByItsBodies_KeepsWaitingBodiesBounded(t *testing.T) {
	// Arrange
	const chains, depth = 2000, 20

	// Act
	most := mostWaiting(t, chains, depth, false)

	// Assert
	if most > chains*depth/2 {
		t.Fatalf("%d of %d bodies waited at once", most, chains*depth)
	}
}

func TestGeneratorPipe_DroppedChain_LeavesAnInnerGeneratorHeldElsewhere(t *testing.T) {
	// Arrange
	shared := walkingPipe(3, true)
	pipe := NewGeneratorPipe()
	ended := make(chan struct{})
	pipe.Generator(func() {
		go func() {
			defer close(ended)
			value, _, _ := shared.Next()
			pipe.YieldKeeping(value, shared)
			pipe.Finish(nil)
		}()
	}, func(err error) error { return err }).Next()

	// Act
	for waiting := true; waiting; {
		goruntime.GC()
		select {
		case <-ended:
			waiting = false
		default:
		}
	}
	value, ok, err := shared.Next()

	// Assert
	if !ok || err != nil || value.(SmallInt).Value != 2 {
		t.Fatalf("second step = %v ok=%v err=%v, want 2", value, ok, err)
	}
	shared.Close()
}
