package modules

import (
	"strings"

	"geblang/internal/ast"
)

// importReach answers which file a program loads for each module its imports lead to.
type importReach struct {
	program *ast.Program
	// direct holds the modules program imports itself; nil until first needed.
	direct map[string]bool
	chosen map[string]string
	// pending lists the files whose imports are not read yet, nearest to the importing file first.
	pending []reachedFile
	walked  map[string]bool
	imports func(file string) []Import
}

type reachedFile struct {
	resolver *Resolver
	modules  []string
}

// Following returns a copy of r whose Chosen follows the imports of program, the importing file; imports reads another file's.
func (r *Resolver) Following(program *ast.Program, imports func(file string) []Import) *Resolver {
	copied := *r
	copied.reach = nil
	// Every module of a bundle sits at its own name.
	if confinedToBundle() {
		return &copied
	}
	copied.reach = &importReach{program: program, chosen: map[string]string{}, walked: map[string]bool{}, imports: imports}
	return &copied
}

// FollowingFiles is Following with the imports read from disk.
func (r *Resolver) FollowingFiles(program *ast.Program) *Resolver {
	return r.Following(program, func(file string) []Import {
		imports, _ := FileImports(file)
		return imports
	})
}

// Choosing returns a copy of r whose Chosen answers from chosen, an earlier run's result, for modules program does not import itself.
func (r *Resolver) Choosing(program *ast.Program, chosen map[string]string) *Resolver {
	copied := *r
	copied.reach = &importReach{program: program, chosen: chosen}
	return &copied
}

// importsItself reports whether the importing file imports canonical, which its own search then answers.
func (g *importReach) importsItself(r *Resolver, canonical string) bool {
	if g.direct == nil {
		names := ModuleNames(ImportsOf(g.program))
		g.direct = make(map[string]bool, len(names))
		for _, name := range names {
			g.direct[name] = true
		}
		if g.imports != nil {
			g.pending = []reachedFile{{resolver: r, modules: names}}
		}
	}
	return g.direct[canonical]
}

// Chosen resolves canonical to the file the program loads for it: the one found from the file that imports it.
func (r *Resolver) Chosen(canonical string) (string, error) {
	if r.reach == nil || strings.HasPrefix(canonical, ReservedNamespace+".") || r.IsReservedModuleName(canonical) || r.reach.importsItself(r, canonical) {
		return r.Resolve(canonical)
	}
	if path, ok := r.reach.find(canonical); ok {
		return path, nil
	}
	return r.Resolve(canonical)
}

func (g *importReach) find(canonical string) (string, bool) {
	for {
		if path, ok := g.chosen[canonical]; ok {
			return path, true
		}
		if len(g.pending) == 0 {
			return "", false
		}
		file := g.pending[0]
		g.pending = g.pending[1:]
		g.expand(file)
	}
}

func (g *importReach) expand(file reachedFile) {
	for _, module := range file.modules {
		// Built-in modules never import a project's.
		if file.resolver.IsReservedModuleName(module) {
			continue
		}
		path, err := file.resolver.Resolve(module)
		if err != nil {
			continue
		}
		if _, ok := g.chosen[module]; !ok {
			g.chosen[module] = path
		}
		key := absOrClean(path)
		if g.walked[key] {
			continue
		}
		g.walked[key] = true
		g.pending = append(g.pending, reachedFile{resolver: file.resolver.Nested(path), modules: ModuleNames(g.imports(path))})
	}
}
