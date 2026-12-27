// Package analysis builds the semantic analyser of a program, so every command and both runtimes judge one source alike.
package analysis

import (
	"geblang/internal/ast"
	"geblang/internal/desugar"
	"geblang/internal/native"
	"geblang/internal/semantic"
	"geblang/internal/typealias"
)

// Modules is how a program's imports reach other source modules.
type Modules struct {
	// Canonical is the module path the program was imported by, or "" for an entry file.
	Canonical string
	Resolve   func(module string) (path string, ok bool)
	Load      func(module string) (*ast.Program, bool)
	// Aliases resolves "module.Name" to the target of the type alias that module exports.
	Aliases typealias.Lookup
	// Record, when set, is told each module consulted to decide what an import alias means.
	Record typealias.SourceRecorder
	// Earlier holds type declarations made before the program, as earlier REPL lines are.
	Earlier []ast.Statement
}

// TypeLookup spells every type in program that an ambiguous import alias qualifies with its module path, then resolves the aliases its types name.
func TypeLookup(program *ast.Program, m Modules) typealias.Lookup {
	desugar.HideModuleAliases(program, nil, typealias.NamesOtherModule(m.Resolve, m.Record))
	desugar.ModuleTypeNames(program, nil)
	desugar.TypeParamsHideNames(program, m.Aliases)
	return native.ScopedTypeLookup(program, m.Canonical, m.Aliases)
}

// loadHiding is Load with the aliases a type parameter hides renamed, as in the program itself.
func (m Modules) loadHiding(module string) (*ast.Program, bool) {
	if m.Load == nil {
		return nil, false
	}
	program, ok := m.Load(module)
	if ok {
		desugar.TypeParamsHideNames(program, m.Aliases)
	}
	return program, ok
}

// NewAnalyzer returns an analyser that sees program's types as the runtimes resolve them.
func NewAnalyzer(program *ast.Program, m Modules) *semantic.Analyzer {
	analyzer := semantic.New()
	analyzer.SetTypeAliasLookup(TypeLookup(program, m))
	canonical := m.Canonical
	if canonical == "" {
		canonical = program.SourceModule()
	}
	analyzer.SetEarlierTypes(m.Earlier)
	analyzer.SetSourceTypeGraph(semantic.NewSourceTypeGraph(WithEarlier(program, m.Earlier), canonical, m.loadHiding))
	return analyzer
}

// WithEarlier is program preceded by the declarations made before it.
func WithEarlier(program *ast.Program, earlier []ast.Statement) *ast.Program {
	if len(earlier) == 0 {
		return program
	}
	whole := *program
	whole.Statements = append(append([]ast.Statement(nil), earlier...), program.Statements...)
	whole.Parsed = false
	return &whole
}
