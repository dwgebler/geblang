package bytecode

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"strings"
	"testing"
)

// The module set of a VM is only right while nothing else writes the links it is built from.
func TestChainLinks_AreWrittenOnlyWhereTheirModuleSetIs(t *testing.T) {
	links := map[string]bool{"reentryHost": true, "wrapperHost": true, "reentrySaved": true, "callerTargets": true, "above": true, "beyond": true, "first": true, "chainLinks": true}
	files := token.NewFileSet()
	packages, err := parser.ParseDir(files, ".", func(info fs.FileInfo) bool {
		return !strings.HasSuffix(info.Name(), "_test.go") && info.Name() != "chain_modules.go"
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, pkg := range packages {
		for _, file := range pkg.Files {
			seen++
			ast.Inspect(file, func(n ast.Node) bool {
				var written []ast.Expr
				switch node := n.(type) {
				case *ast.AssignStmt:
					written = node.Lhs
				case *ast.UnaryExpr:
					if node.Op == token.AND {
						written = []ast.Expr{node.X}
					}
				case *ast.KeyValueExpr:
					if key, ok := node.Key.(*ast.Ident); ok && key.Name == "chainLinks" {
						t.Fatalf("%s: chainLinks built outside chain_modules.go", files.Position(node.Pos()))
					}
				}
				for _, target := range written {
					if selector, ok := target.(*ast.SelectorExpr); ok && links[selector.Sel.Name] {
						t.Fatalf("%s: writes %s; use the methods in chain_modules.go", files.Position(target.Pos()), selector.Sel.Name)
					}
				}
				return true
			})
		}
	}
	if seen == 0 {
		t.Fatalf("no source files checked")
	}
}

func TestMayReach_LinksEnteredAndLeft_NamesExactlyTheModulesAbove(t *testing.T) {
	named := func(name string) *VM {
		vm := &VM{}
		vm.SetModuleName(name)
		return vm
	}
	outside, main, worker, wrapper, task := named("reach_outside"), named("reach_main"), named("reach_worker"), named("reach_wrapper"), named("reach_task")
	reached := func(vm *VM) string {
		var out []string
		for _, name := range []string{"reach_outside", "reach_main", "reach_worker", "reach_wrapper", "reach_task", "reach_creator", "reach_unknown"} {
			if vm.MayReachModule(name) {
				out = append(out, strings.TrimPrefix(name, "reach_"))
			}
		}
		return strings.Join(out, " ")
	}
	want := func(step string, vm *VM, modules string) {
		if got := reached(vm); got != modules {
			t.Fatalf("%s: reaches %q, want %q", step, got, modules)
		}
	}

	worker.linkBorrowed(main)
	want("borrowed", worker, "main worker")
	wrapper.linkCall(worker, worker)
	want("wrapper of the borrower", wrapper, "main worker wrapper")
	wrapper.linkCall(nil, worker)
	want("wrapper alone", wrapper, "main worker wrapper")
	worker.pushEntry(outside)
	want("entered again", worker, "outside main worker")
	worker.popEntry()
	want("left again", worker, "main worker")
	task.linkStart(map[string]*targetChain{"reach_creator": nil})
	want("started", task, "task creator")
	wrapper.linkCall(task, nil)
	want("on a task", wrapper, "wrapper task creator")
	task.linkStep(worker)
	want("generator stepped below its wrapper", wrapper, "main worker wrapper task creator")
	task.linkStep(outside)
	want("stepped by another", wrapper, "outside wrapper task creator")
	task.linkStep(nil)
	want("between steps", wrapper, "wrapper task creator")
	worker.linkBorrowed(nil)
	worker.linkBorrowed(outside)
	want("borrowed by another", worker, "outside worker")

	if (*VM)(nil).MayReachModule("reach_main") || (*VM)(nil).MayReach(0) {
		t.Fatalf("no caller reaches a module")
	}
}

func TestOnCallChain_MoreModulesThanTheSetHolds_StillAnswersExactly(t *testing.T) {
	main, worker := &VM{}, &VM{}
	main.SetModuleName("crowd_0")
	worker.SetModuleName("crowd_1")
	worker.linkBorrowed(main)
	shared := 0
	for i := 2; i < 1200; i++ {
		name := fmt.Sprintf("crowd_%d", i)
		ModuleNumber(name)
		if worker.MayReachModule(name) {
			shared++
		}
		if worker.OnCallChain(name) {
			t.Fatalf("%s is reported on the chain", name)
		}
	}
	if shared == 0 {
		t.Fatalf("no two modules shared a place, so the walk was never needed")
	}
	if !worker.OnCallChain("crowd_0") || !worker.OnCallChain("crowd_1") {
		t.Fatalf("a module on the chain was not found")
	}
}
