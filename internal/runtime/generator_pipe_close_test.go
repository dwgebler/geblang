package runtime

import (
	"sync"
	"testing"
)

func TestGeneratorPipe_ClosedByAnotherGoroutineDuringAStep_FinishesItsCleanupBeforeBothReturn(t *testing.T) {
	for i := range 5000 {
		// Arrange
		pipe := NewGeneratorPipe()
		running := false
		gen := pipe.Generator(func() {
			go func() {
				running = true
				for pipe.Yield(SmallInt{Value: 1}) {
				}
				running = false
				pipe.Finish(nil)
			}()
		}, func(err error) error { return err })
		gen.Next()

		// Act
		var both sync.WaitGroup
		both.Go(func() { gen.Next() })
		both.Go(func() { gen.Close() })
		both.Wait()

		// Assert
		if running {
			t.Fatalf("round %d: the body was still running", i)
		}
	}
}
