package runtime

import "testing"

func TestModuleMarkShared_OnlyWhenEveryExportCopiesAsIs(t *testing.T) {
	plain := &Module{Name: "plain", Exports: map[string]Value{"f": BytecodeFunction{Name: "f"}, "s": String{Value: "x"}, "n": SmallInt{Value: 1}}}
	withList := &Module{Name: "listy", Exports: map[string]Value{"f": BytecodeFunction{Name: "f"}, "items": &List{}}}
	evaluated := &Module{Name: "ev", Exports: map[string]Value{"s": String{Value: "x"}}, Env: NewEnvironment()}

	for _, m := range []*Module{plain, withList, evaluated} {
		m.MarkShared()
	}

	if !CopiesAsIs(plain) || CopiesAsIs(withList) || CopiesAsIs(evaluated) {
		t.Fatalf("shared: plain=%v listy=%v evaluated=%v", CopiesAsIs(plain), CopiesAsIs(withList), CopiesAsIs(evaluated))
	}
	if CopiesAsIs(plain.BoundAs("alias")) != true {
		t.Fatal("an alias of a shared module must stay shared")
	}
}

func TestCloneValue_SharedModuleIsKeptAndOthersAreCopied(t *testing.T) {
	shared := &Module{Name: "plain", Exports: map[string]Value{"f": BytecodeFunction{Name: "f"}}}
	shared.MarkShared()
	other := &Module{Name: "listy", Exports: map[string]Value{"items": &List{}}}
	other.MarkShared()
	cloner := NewIsolatedCloner()

	keptShared := cloner.CloneValue(shared)
	copiedOther := cloner.CloneValue(other)

	if keptShared != Value(shared) {
		t.Fatal("a shared module was copied")
	}
	if copiedOther == Value(other) {
		t.Fatal("a module with a mutable export was not copied")
	}
}

func TestDeferVMValues_SharedModuleGlobalIsNotWrapped(t *testing.T) {
	shared := &Module{Name: "plain", Exports: map[string]Value{"f": BytecodeFunction{Name: "f"}}}
	shared.MarkShared()
	other := &Module{Name: "listy", Exports: map[string]Value{"items": &List{}}}
	other.MarkShared()
	globals := []VMValue{{Kind: VMKindBoxed, Boxed: shared}, {Kind: VMKindBoxed, Boxed: other}}

	out := DeferVMValues(globals, copierFunc(func(v Value) Value { return v }))

	if out[0].Boxed != Value(shared) {
		t.Fatalf("shared module global was wrapped: %T", out[0].Boxed)
	}
	if _, lazy := out[1].Boxed.(*LazyCopy); !lazy {
		t.Fatalf("copied module global was not deferred: %T", out[1].Boxed)
	}
}

type copierFunc func(Value) Value

func (f copierFunc) CopyLazy(v Value) Value { return f(v) }
