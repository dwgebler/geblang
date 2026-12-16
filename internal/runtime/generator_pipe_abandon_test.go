package runtime

import (
	goruntime "runtime"
	"testing"
	"time"
)

func startCounting(exited chan<- struct{}) *Generator {
	pipe := NewGeneratorPipe()
	return pipe.Generator(func() {
		go func() {
			defer close(exited)
			for i := int64(0); pipe.Yield(SmallInt{Value: i}); i++ {
			}
			pipe.Finish(nil)
		}()
	}, func(err error) error { return err })
}

func stepOnce(t *testing.T, exited chan<- struct{}) {
	if _, ok, err := startCounting(exited).Next(); !ok || err != nil {
		t.Fatalf("first step: ok=%v err=%v", ok, err)
	}
}

func TestGeneratorPipe_AbandonedAfterStepping_EndsItsBody(t *testing.T) {
	// Arrange
	exited := make(chan struct{})
	stepOnce(t, exited)

	// Act
	deadline := time.After(10 * time.Second)
	for {
		goruntime.GC()
		select {
		case <-exited:
			// Assert
			return
		case <-deadline:
			t.Fatal("the body of an unreachable generator is still parked")
		case <-time.After(10 * time.Millisecond):
		}
	}
}

func TestGeneratorPipe_HeldGenerator_SurvivesCollection(t *testing.T) {
	// Arrange
	exited := make(chan struct{})
	gen := startCounting(exited)
	gen.Next()

	// Act
	for i := 0; i < 5; i++ {
		goruntime.GC()
		time.Sleep(5 * time.Millisecond)
	}
	value, ok, err := gen.Next()

	// Assert
	if !ok || err != nil || value.(SmallInt).Value != 1 {
		t.Fatalf("second step = %v ok=%v err=%v, want 1", value, ok, err)
	}
	gen.Close()
	<-exited
}

func TestGeneratorPipe_UnheldGeneratorStepped_ReturnsWhenCollectedMidStep(t *testing.T) {
	for i := 0; i < 50; i++ {
		// Arrange
		pipe := NewGeneratorPipe()
		gen := pipe.Generator(func() {
			go func() {
				for {
					goruntime.GC()
					time.Sleep(2 * time.Millisecond)
					if !pipe.Yield(SmallInt{Value: 1}) {
						break
					}
				}
				pipe.Finish(nil)
			}()
		}, func(err error) error { return err })
		stepped := make(chan struct{})

		// Act
		go func(g *Generator) {
			g.Next()
			close(stepped)
		}(gen)
		gen = nil

		// Assert
		select {
		case <-stepped:
		case <-time.After(10 * time.Second):
			t.Fatalf("step %d never returned", i)
		}
	}
}
