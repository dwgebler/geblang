package runtime

import (
	"sync"
	"testing"
)

func sharedVarHolding(v VMValue) *SharedVar {
	vars := NewSharedVars(1)
	vars[0].Init(v, false)
	return &vars[0]
}

func TestSharedVar_EveryKind_ReadsBackWhatWasStored(t *testing.T) {
	values := map[string]VMValue{
		"int":    {Kind: VMKindSmallInt, I64: -7},
		"float":  VMValueFromValue(Float{Value: 1.5}),
		"true":   VMValueFromValue(Bool{Value: true}),
		"false":  VMValueFromValue(Bool{Value: false}),
		"null":   VMValueNull,
		"string": VMValueFromValue(String{Value: "text"}),
	}
	for from, first := range values {
		for to, second := range values {
			shared := sharedVarHolding(first)

			stored := shared.Store(second)

			if got := shared.Load(); !stored || got != second {
				t.Fatalf("%s then %s: stored %v, got %#v, want %#v", from, to, stored, got, second)
			}
		}
	}
}

func TestSharedVar_AfterDel_RefusesAssignmentUntilDeclaredAgain(t *testing.T) {
	for _, v := range []VMValue{{Kind: VMKindSmallInt, I64: 1}, VMValueFromValue(String{Value: "s"}), VMValueNull} {
		shared := sharedVarHolding(v)
		shared.Define(VMValueFromValue(DeletedVariable{Name: "x"}))

		if shared.Store(v) {
			t.Fatalf("assignment of %#v after del was accepted", v)
		}
		if deleted, ok := shared.Load().Boxed.(DeletedVariable); !ok || deleted.Name != "x" {
			t.Fatalf("after a refused assignment got %#v", shared.Load())
		}

		shared.Define(v)

		if got := shared.Load(); got != v {
			t.Fatalf("after a new declaration got %#v, want %#v", got, v)
		}
	}
}

func TestSharedVar_ConcurrentKindChanges_NeverReadAsAnythingNotStored(t *testing.T) {
	stored := []VMValue{
		{Kind: VMKindSmallInt, I64: 11},
		VMValueFromValue(String{Value: "eleven"}),
		VMValueFromValue(Float{Value: 1.25}),
		VMValueNull,
		VMValueFromValue(Bool{Value: true}),
		VMValueFromValue(String{Value: "twelve"}),
	}
	known := map[VMValue]bool{}
	for _, v := range stored {
		known[v] = true
	}
	shared := sharedVarHolding(stored[0])
	var writers sync.WaitGroup
	done := make(chan struct{})
	for w := range 3 {
		writers.Go(func() {
			for i := range 30000 {
				if !shared.Store(stored[(i+w)%len(stored)]) {
					t.Error("assignment refused although nothing was deleted")
					return
				}
			}
		})
	}
	go func() { writers.Wait(); close(done) }()

	for {
		if got := shared.Load(); !known[got] {
			t.Fatalf("read %#v, which nobody stored", got)
		}
		select {
		case <-done:
			return
		default:
		}
	}
}

type copyAll struct{ cloner *IsolatedCloner }

func (c copyAll) CopyLazy(value Value) Value { return c.cloner.CloneValue(value) }

func TestRequestCopies_OfSharedVariables_AreNotTheSharedVariables(t *testing.T) {
	number := sharedVarHolding(VMValue{Kind: VMKindSmallInt, I64: 3})
	text := sharedVarHolding(VMValueFromValue(String{Value: "text"}))
	program := []VMValue{{Kind: VMKindBoxed, Boxed: number}, {Kind: VMKindBoxed, Boxed: text}}
	copies := map[string][]VMValue{
		"cloned":   CloneVMValues(program),
		"deferred": DeferVMValues(program, copyAll{NewIsolatedCloner()}),
	}

	for how, request := range copies {
		for slot := range request {
			if _, shared := request[slot].Boxed.(*SharedVar); shared {
				t.Errorf("%s slot %d is the program's own variable", how, slot)
			}
		}
	}
	number.Store(VMValue{Kind: VMKindSmallInt, I64: 4})
	for how, request := range copies {
		if request[0].I64 != 3 {
			t.Errorf("%s copy follows the program: got %d, want 3", how, request[0].I64)
		}
	}
}
