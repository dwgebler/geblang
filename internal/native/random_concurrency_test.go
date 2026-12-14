package native_test

import (
	"sync"
	"testing"

	"geblang/internal/native"
	"geblang/internal/runtime"
)

func TestRandom_ConcurrentCallsOnSharedGenerators_StayInRange(t *testing.T) {
	registry := native.NewBuiltinRegistry()
	gen, err := registry.Call("random", "Generator", []runtime.Value{runtime.NewInt64(7)})
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 32)

	for worker := 0; worker < 16; worker++ {
		wg.Add(1)
		go func(withHandle bool) {
			defer wg.Done()
			for i := 0; i < 500; i++ {
				args := []runtime.Value{runtime.NewInt64(0), runtime.NewInt64(10)}
				if withHandle {
					args = append([]runtime.Value{gen}, args...)
				}
				v, err := registry.Call("random", "intRange", args)
				if err != nil {
					errs <- err
					return
				}
				if n, ok := native.AsInt64(v); !ok || n < 0 || n >= 10 {
					t.Errorf("intRange = %v, want [0, 10)", v)
					return
				}
			}
		}(worker%2 == 0)
	}
	wg.Wait()
	close(errs)

	for err := range errs {
		t.Fatal(err)
	}
}
