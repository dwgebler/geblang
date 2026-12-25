package runtime

import (
	"fmt"
	"testing"
)

type exportCopier struct {
	cloner *IsolatedCloner
	copies int
}

func (c *exportCopier) CopyLazy(value Value) Value {
	c.copies++
	return c.cloner.CloneValue(value)
}

func newExportCopier() *exportCopier {
	copier := &exportCopier{cloner: NewIsolatedCloner()}
	copier.cloner.DeferExports(copier)
	return copier
}

func TestCopiesAsIs_ImmutableExportKinds(t *testing.T) {
	overloads := func(members ...Function) OverloadedFunction { return OverloadedFunction{Name: "f", Overloads: members} }
	scoped := &Interface{Name: "Scoped", Env: NewEnvironment()}
	for name, tc := range map[string]struct {
		value Value
		want  bool
	}{
		"overload set":                    {overloads(Function{Name: "f"}, Function{Name: "f"}), true},
		"enum":                            {&EnumDef{Name: "E"}, true},
		"enum variant":                    {EnumVariant{}, true},
		"interface":                       {&Interface{Name: "I", Parents: []*Interface{{Name: "P"}}}, true},
		"overload with a scope":           {overloads(Function{Name: "f"}, Function{Name: "f", Env: NewEnvironment()}), false},
		"overload with a receiver":        {overloads(Function{Name: "f", Rebinding: &MethodRebinding{}}), false},
		"decorated overload":              {OverloadedFunction{Callables: []Value{BytecodeClosure{}}}, false},
		"enum variant with fields":        {EnumVariant{Fields: []Value{&List{}}}, false},
		"interface whose parent has one":  {&Interface{Name: "I", Parents: []*Interface{scoped}}, false},
		"closure":                         {BytecodeClosure{Upvalues: []Value{&BytecodeCell{}}}, false},
		"object":                          {&Instance{}, false},
		"function bound to a method call": {Function{Bound: &BoundMethod{}}, false},
	} {
		if got := CopiesAsIs(tc.value); got != tc.want {
			t.Errorf("%s: CopiesAsIs = %v, want %v", name, got, tc.want)
		}
	}
}

func TestRequestModule_CopiesOnlyTheMutableExportsItReads(t *testing.T) {
	items := &List{Elements: []Value{SmallInt{Value: 1}}}
	exports := map[string]Value{"items": items, "unread": &List{}}
	for i := range 400 {
		exports[fmt.Sprintf("f%d", i)] = BytecodeFunction{Name: "f"}
	}
	program := &Module{Name: "lib", Exports: exports}
	program.MarkShared()
	copier := newExportCopier()

	request := copier.cloner.CloneValue(program).(*Module)
	for name := range exports {
		if name != "items" && name != "unread" {
			request.ExportedValue(name)
		}
	}
	afterFunctions := copier.copies
	first, _ := request.ExportedValue("items")
	second, _ := request.BoundAs("alias").ExportedValue("items")
	first.(*List).Elements[0] = SmallInt{Value: 9}

	if afterFunctions != 0 {
		t.Fatalf("reading function exports made %d copies", afterFunctions)
	}
	if copier.copies != 1 || first != second {
		t.Fatalf("reading one list twice made %d copies, same object %v", copier.copies, first == second)
	}
	if items.Elements[0] != Value(SmallInt{Value: 1}) {
		t.Fatal("a request changed the program's list")
	}
	if len(request.ExportNames()) != len(exports) || !request.HasExport("unread") || request.HasExport("missing") {
		t.Fatal("a request's copy lists other exports than the module")
	}
}

func TestRequestModule_CopiedAgainCopiesFromTheRequest(t *testing.T) {
	program := &Module{Name: "lib", Exports: map[string]Value{"items": &List{Elements: []Value{SmallInt{Value: 1}}}}}
	outer := newExportCopier().cloner.CloneValue(program).(*Module)
	held, _ := outer.ExportedValue("items")
	held.(*List).Elements[0] = SmallInt{Value: 2}

	inner := newExportCopier().cloner.CloneValue(outer).(*Module)
	got, _ := inner.ExportedValue("items")

	if got == held || got.(*List).Elements[0] != Value(SmallInt{Value: 2}) {
		t.Fatalf("copy of a request's module holds %s", got.Inspect())
	}
}

func TestRequestModule_CopiedWholeMakesNoRequestCopies(t *testing.T) {
	unread := &List{Elements: []Value{SmallInt{Value: 1}}}
	program := &Module{Name: "lib", Exports: map[string]Value{"read": &List{Elements: []Value{SmallInt{Value: 1}}}, "unread": unread}}
	copier := newExportCopier()
	request := copier.cloner.CloneValue(program).(*Module)
	held, _ := request.ExportedValue("read")
	held.(*List).Elements[0] = SmallInt{Value: 2}

	whole := NewIsolatedCloner().CloneValue(request).(*Module)

	if copier.copies != 1 {
		t.Fatalf("copying a request's module made %d copies for the request, want the one it read", copier.copies)
	}
	if got := whole.Exports["read"]; got == held || got.(*List).Elements[0] != Value(SmallInt{Value: 2}) {
		t.Fatalf("the copy holds %s for the list the request changed", got.Inspect())
	}
	if whole.Exports["unread"] == Value(unread) {
		t.Fatal("the copy shares the program's list")
	}
}
