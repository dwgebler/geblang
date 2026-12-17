package runtime

import (
	"sync"
	"testing"
)

type countingCopier struct {
	mu     sync.Mutex
	copies int
}

func (c *countingCopier) CopyLazy(value Value) Value {
	c.mu.Lock()
	c.copies++
	c.mu.Unlock()
	return CloneValue(value)
}

func TestDeferVMValues_UnusedSlots_AreNeverCopied(t *testing.T) {
	big := &List{Elements: make([]Value, 1000)}
	small := &List{Elements: []Value{SmallInt{Value: 1}}}
	copier := &countingCopier{}

	out := DeferVMValues([]VMValue{VMValueFromValue(big), VMValueSmallInt(7), VMValueFromValue(String{Value: "s"}), VMValueFromValue(small)}, copier)
	settled := out[3].Boxed.(*LazyCopy).Settle()
	again := out[3].Boxed.(*LazyCopy).Settle()

	if copier.copies != 1 {
		t.Fatalf("copies = %d, want 1", copier.copies)
	}
	if settled == Value(small) || settled != again {
		t.Fatalf("settled value must be one private copy")
	}
	if out[1] != VMValueSmallInt(7) {
		t.Fatalf("inline slot changed: %#v", out[1])
	}
	if _, deferred := out[2].Boxed.(*LazyCopy); deferred {
		t.Fatalf("a string slot must not be deferred")
	}
}

func TestLazyCopy_ConcurrentSettle_CopiesOnce(t *testing.T) {
	copier := &countingCopier{}
	lazy := NewLazyCopy(&List{Elements: []Value{SmallInt{Value: 1}}}, copier)
	results := make([]Value, 16)

	var wg sync.WaitGroup
	for i := range results {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i] = lazy.Settle()
		}()
	}
	wg.Wait()

	if copier.copies != 1 {
		t.Fatalf("copies = %d, want 1", copier.copies)
	}
	for _, got := range results {
		if got != results[0] {
			t.Fatalf("settle returned different copies")
		}
	}
}

func requestScopeOver(t *testing.T, env *Environment) *Environment {
	t.Helper()
	fn := NewRequestCloner().CloneFunction(Function{Name: "handler", Env: env})
	if fn.Env == env {
		t.Fatalf("module scope was not copied")
	}
	return fn.Env
}

func TestRequestCloner_ModuleScope_CopiesBindingsOnFirstUse(t *testing.T) {
	env := NewEnvironment()
	big := &List{Elements: make([]Value, 1000)}
	shared := &List{Elements: []Value{SmallInt{Value: 1}}}
	for name, value := range map[string]Value{"big": big, "shared": shared, "alias": shared, "count": SmallInt{Value: 3}} {
		if err := env.Define(name, value, false); err != nil {
			t.Fatal(err)
		}
	}

	scope := requestScopeOver(t, env)
	alias, _ := scope.Get("alias")
	first, _ := scope.Get("shared")
	count, _ := scope.Get("count")

	if first != alias || first == Value(shared) {
		t.Fatalf("two names for one list must settle to one private copy")
	}
	if count != Value(SmallInt{Value: 3}) {
		t.Fatalf("count = %v", count)
	}
	big.Elements[0] = SmallInt{Value: 42}
	late, _ := scope.Get("big")
	if late.(*List).Elements[0] != Value(SmallInt{Value: 42}) {
		t.Fatalf("a binding unused until now must be copied at first use")
	}
}

func TestRequestCloner_ModuleScope_AssignReplacesDeferredBinding(t *testing.T) {
	env := NewEnvironment()
	original := &List{Elements: []Value{SmallInt{Value: 1}}}
	if err := env.Define("items", original, false); err != nil {
		t.Fatal(err)
	}

	scope := requestScopeOver(t, env)
	replacement := &List{}
	if err := scope.Assign("items", replacement); err != nil {
		t.Fatal(err)
	}
	got, _ := scope.Get("items")
	program, _ := env.Get("items")

	if got != Value(replacement) {
		t.Fatalf("assigned value was not kept")
	}
	if program != Value(original) {
		t.Fatalf("assignment reached the program scope")
	}
}

func TestRequestCloner_ModuleScope_EnumerationSettlesEveryBinding(t *testing.T) {
	env := NewEnvironment()
	items := &List{Elements: []Value{SmallInt{Value: 1}}}
	if err := env.Define("items", items, true); err != nil {
		t.Fatal(err)
	}

	scope := requestScopeOver(t, env)
	seen := map[string]Binding{}
	scope.ForEachBinding(func(name string, b Binding) { seen[name] = b })

	got := seen["items"]
	if _, isList := got.Value.(*List); !isList || got.Lazy || !got.Constant || got.Value == Value(items) {
		t.Fatalf("enumerated binding = %#v", got)
	}
}

func TestIsolateNDArray_ViewCopiedAfterFirstWrite_UsesThePrivateBuffer(t *testing.T) {
	buffer := []float64{1, 2, 3, 4}
	grid := &NDArray{F64: buffer, Dtype: "float64", Shape: []int{4}, Strides: []int{1}}
	view := &NDArray{F64: buffer, Dtype: "float64", Shape: []int{2}, Strides: []int{1}, Offset: 2}
	cloner := NewIsolatedCloner()

	first := cloner.CloneValue(view).(*NDArray)
	first.PrepareWrite()
	first.F64[2] = 30
	late := cloner.CloneValue(grid).(*NDArray)

	if late.F64[2] != 30 {
		t.Fatalf("late copy reads %v, want the request's buffer", late.F64)
	}
	if buffer[2] != 3 {
		t.Fatalf("program buffer was written: %v", buffer)
	}
}
