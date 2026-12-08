package bytecode

import (
	"fmt"
	"io"
	"sync"
	"testing"

	"geblang/internal/lexer"
	"geblang/internal/parser"
	"geblang/internal/runtime"
)

const wrapperShareSource = `
class Box {
    int n;
    func Box(int n) { this.n = n; }
}
func add(int a, int b): int { return a + b; }
func triple(int a): int { return a * 3; }
func make(int n): Box { return Box(n); }
func pick(): any { return triple; }
`

func compileWrapperShare(t *testing.T) (*VM, map[string]int64, int64) {
	t.Helper()
	p := parser.New(lexer.New(wrapperShareSource))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatalf("parse errors: %v", p.Errors())
	}
	chunk, err := Compile(program, []byte(wrapperShareSource), "share")
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	functions := map[string]int64{}
	for i, fn := range chunk.Functions {
		functions[fn.Name] = int64(i)
	}
	classIndex := int64(-1)
	for i, class := range chunk.Classes {
		if class.Name == "Box" {
			classIndex = int64(i)
		}
	}
	vm := NewVM(chunk, io.Discard)
	if err := vm.Run(); err != nil {
		t.Fatalf("run: %v", err)
	}
	return vm, functions, classIndex
}

// wrapperShareCalls runs every wrapper sequence kind: function calls of two arities, a constructor, and a bound-method invoke.
func wrapperShareCalls(vm *VM, functions map[string]int64, classIndex int64, i int) error {
	got, err := vm.CallFunction(functions["add"], []runtime.Value{runtime.SmallInt{Value: int64(i)}, runtime.SmallInt{Value: 2}})
	if err != nil {
		return err
	}
	if got.Inspect() != fmt.Sprint(i+2) {
		return fmt.Errorf("add(%d, 2) = %s", i, got.Inspect())
	}
	if got, err = vm.CallFunction(functions["triple"], []runtime.Value{runtime.SmallInt{Value: int64(i)}}); err != nil {
		return err
	} else if got.Inspect() != fmt.Sprint(i*3) {
		return fmt.Errorf("triple(%d) = %s", i, got.Inspect())
	}
	box, err := vm.ConstructClass(classIndex, []runtime.Value{runtime.SmallInt{Value: int64(i)}})
	if err != nil {
		return err
	}
	if got, err = vm.CallFunction(functions["make"], []runtime.Value{runtime.SmallInt{Value: int64(i)}}); err != nil {
		return err
	} else if _, ok := got.(*runtime.Instance); !ok {
		return fmt.Errorf("make(%d) = %s", i, got.Inspect())
	}
	if box.(*runtime.Instance).Class.Name != "Box" {
		return fmt.Errorf("constructed %s", box.Inspect())
	}
	callee, err := vm.CallFunction(functions["pick"], nil)
	if err != nil {
		return err
	}
	if got, err = vm.callScoped(callee, []runtime.Value{runtime.SmallInt{Value: int64(i)}}, false, nil); err != nil {
		return err
	} else if got.Inspect() != fmt.Sprint(i*3) {
		return fmt.Errorf("invoked triple(%d) = %s", i, got.Inspect())
	}
	return nil
}

func TestPooledWrapperVMsShareInstructions(t *testing.T) {
	vm, functions, classIndex := compileWrapperShare(t)
	base := vm.chunk.Instructions
	var wg sync.WaitGroup
	errs := make(chan error, 16)
	for g := 0; g < 16; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < 40; i++ {
				if err := wrapperShareCalls(vm, functions, classIndex, g*100+i); err != nil {
					errs <- err
					return
				}
			}
		}(g)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	shared := vm.chunk.sharedMeta.wrapperInstructions(base)
	if len(shared) != len(base)+2 || &shared[0] == &base[0] {
		t.Fatalf("wrapper code is %d instructions over a %d-instruction base", len(shared), len(base))
	}
	pooled, shapes := 0, 0
	vm.chunk.sharedMeta.vmPools.Range(func(key, value any) bool {
		if key.(wrapperShape).baseLen != len(base) {
			t.Fatalf("pool keyed by a %d-instruction base", key.(wrapperShape).baseLen)
		}
		shapes++
		pool := value.(*wrapperVMPool)
		for callVM := pool.Get(); callVM != nil; callVM = pool.Get() {
			pooled++
			if !sameInstructionBase(callVM.chunk.Instructions, shared) || !sameInstructionBase(callVM.curMod.Chunk.Instructions, shared) {
				t.Fatalf("pooled wrapper VM %d holds its own instruction copy", pooled)
			}
			if callVM.wrapperTail != nil {
				t.Fatalf("pooled wrapper VM %d kept its call sequence", pooled)
			}
		}
		return true
	})
	if pooled < 2 || shapes < 2 {
		t.Fatalf("%d wrapper VMs pooled across %d call shapes; concurrency did not exercise sharing", pooled, shapes)
	}
	for i, instruction := range base {
		if shared[i].Op != instruction.Op {
			t.Fatalf("shared code differs from the module at %d", i)
		}
	}
}
