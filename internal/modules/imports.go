package modules

import (
	"crypto/sha256"
	"os"
	"runtime"
	"strings"
	"sync"
	"weak"

	"geblang/internal/ast"
	"geblang/internal/lexer"
	"geblang/internal/parser"
	"geblang/internal/token"
)

// Import is one import statement in a file.
type Import struct {
	Module string
	// Nested marks an import inside a body, which loads when the body runs.
	Nested bool
	Token  token.Token
}

// programImports remembers ImportsOf by program, held weakly so an editor session does not keep every parse alive.
var programImports sync.Map

type listedImports struct {
	statements int
	imports    []Import
}

// ImportsOf lists program's imports: those at top level first, then those inside bodies.
func ImportsOf(program *ast.Program) []Import {
	key := weak.Make(program)
	if known, ok := programImports.Load(key); ok && known.(listedImports).statements == len(program.Statements) {
		return known.(listedImports).imports
	}
	imports := listImports(program)
	if _, known := programImports.Swap(key, listedImports{statements: len(program.Statements), imports: imports}); !known {
		runtime.AddCleanup(program, func(key weak.Pointer[ast.Program]) { programImports.Delete(key) }, key)
	}
	return imports
}

func listImports(program *ast.Program) []Import {
	var out []Import
	add := func(statements []ast.Statement, nested bool) {
		for _, stmt := range statements {
			if imp, ok := importOf(stmt); ok {
				imp.Nested = nested
				out = append(out, imp)
			}
		}
	}
	top, nested := program.Imports()
	add(top, false)
	add(nested, true)
	return out
}

func importOf(node any) (Import, bool) {
	var path []string
	var tok token.Token
	switch s := node.(type) {
	case *ast.ImportStatement:
		path, tok = s.Path, s.Token
	case *ast.FromImportStatement:
		path, tok = s.Path, s.Token
	}
	return Import{Module: strings.Join(path, "."), Token: tok}, len(path) > 0
}

type fileImports struct {
	sum     [32]byte
	imports []Import
}

var (
	fileImportsMu    sync.Mutex
	fileImportsCache = map[string]fileImports{}
)

// FileImports lists the imports of the module file at path, reparsing it only when its content changed.
func FileImports(path string) ([]Import, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(data)
	key := absOrClean(path)
	fileImportsMu.Lock()
	entry, ok := fileImportsCache[key]
	fileImportsMu.Unlock()
	if ok && entry.sum == sum {
		return entry.imports, nil
	}
	entry = fileImports{sum: sum, imports: ImportsOf(parser.New(lexer.New(string(data))).ParseProgram())}
	fileImportsMu.Lock()
	fileImportsCache[key] = entry
	fileImportsMu.Unlock()
	return entry.imports, nil
}

// ModuleNames lists the distinct modules that imports name, in order.
func ModuleNames(imports []Import) []string {
	var out []string
	seen := map[string]bool{}
	for _, imp := range imports {
		if !seen[imp.Module] {
			seen[imp.Module] = true
			out = append(out, imp.Module)
		}
	}
	return out
}
