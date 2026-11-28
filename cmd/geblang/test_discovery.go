package main

import (
	"os"
	"strings"

	"geblang/internal/ast"
	"geblang/internal/modules"
)

type testProgramIndex struct {
	parents     map[string]string
	aliases     map[string]string
	fromImports map[string][2]string
}

func indexTestProgram(program *ast.Program) testProgramIndex {
	index := testProgramIndex{parents: map[string]string{}, aliases: map[string]string{}, fromImports: map[string][2]string{}}
	for _, stmt := range program.Statements {
		if exported, ok := stmt.(*ast.ExportStatement); ok {
			stmt = exported.Statement
		}
		switch s := stmt.(type) {
		case *ast.ClassStatement:
			parent := ""
			if s.Extends != nil {
				parent = s.Extends.Name
			}
			index.parents[s.Name.Value] = parent
		case *ast.ImportStatement:
			index.aliases[s.ModuleName()] = strings.Join(s.Path, ".")
		case *ast.FromImportStatement:
			for _, name := range s.Names {
				if name.Name != nil {
					index.fromImports[name.Local()] = [2]string{strings.Join(s.Path, "."), name.Name.Value}
				}
			}
		}
	}
	return index
}

// testAncestry resolves whether a class reaches test.Test, following parents into imported module sources.
type testAncestry struct {
	resolver *modules.Resolver
	modules  map[string]*testProgramIndex
}

func (a *testAncestry) moduleIndex(canonical string) (*testProgramIndex, bool) {
	if index, ok := a.modules[canonical]; ok {
		return index, index != nil
	}
	a.modules[canonical] = nil
	path, err := a.resolver.Resolve(canonical)
	if err != nil {
		return nil, false
	}
	source, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	program, err := parseOnly(string(source))
	if err != nil {
		return nil, false
	}
	index := indexTestProgram(program)
	a.modules[canonical] = &index
	return &index, true
}

func (a *testAncestry) reachesTest(index *testProgramIndex, className string, depth int) bool {
	if depth > 64 {
		return false
	}
	parent, ok := index.parents[className]
	if !ok || parent == "" {
		return false
	}
	return a.refersToTest(index, parent, depth)
}

func (a *testAncestry) refersToTest(index *testProgramIndex, name string, depth int) bool {
	if dot := strings.LastIndexByte(name, '.'); dot > 0 {
		prefix, class := name[:dot], name[dot+1:]
		canonical := prefix
		if mapped, ok := index.aliases[prefix]; ok {
			canonical = mapped
		}
		return a.inModule(canonical, class, depth)
	}
	if _, local := index.parents[name]; local {
		return a.reachesTest(index, name, depth+1)
	}
	if name == "Test" {
		return true
	}
	if target, ok := index.fromImports[name]; ok {
		return a.inModule(target[0], target[1], depth)
	}
	return false
}

func (a *testAncestry) inModule(canonical, class string, depth int) bool {
	if canonical == "test" {
		return class == "Test"
	}
	imported, ok := a.moduleIndex(canonical)
	return ok && a.reachesTest(imported, class, depth+1)
}
