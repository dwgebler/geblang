package bytecode

import (
	goast "go/ast"
	goparser "go/parser"
	gotoken "go/token"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"geblang/internal/ast"
	"geblang/internal/lexer"
	"geblang/internal/parser"
)

var identifierPtrType = reflect.TypeOf((*ast.Identifier)(nil))

// reflectIdentifierFields is the reflective scan identifierFields replaced.
func reflectIdentifierFields(node any) []*ast.Identifier {
	var out []*ast.Identifier
	v := reflect.ValueOf(node)
	if v.Kind() != reflect.Pointer || v.Elem().Kind() != reflect.Struct {
		return nil
	}
	v = v.Elem()
	for i := 0; i < v.NumField(); i++ {
		f := v.Field(i)
		switch {
		case f.Type() == identifierPtrType:
			out = append(out, f.Interface().(*ast.Identifier))
		case f.Kind() == reflect.Slice && f.Type().Elem() == identifierPtrType:
			for j := 0; j < f.Len(); j++ {
				out = append(out, f.Index(j).Interface().(*ast.Identifier))
			}
		}
	}
	return out
}

func explicitIdentifierFields(node any) []*ast.Identifier {
	var out []*ast.Identifier
	identifierFields(node, func(ident *ast.Identifier) { out = append(out, ident) })
	return out
}

func TestIdentifierFieldsCoverAST(t *testing.T) {
	instances := map[string]any{
		"Parameter": &ast.Parameter{}, "ImportStatement": &ast.ImportStatement{}, "FromImportName": &ast.FromImportName{},
		"TypeAliasStatement": &ast.TypeAliasStatement{}, "DeclarationStatement": &ast.DeclarationStatement{},
		"DestructuringStatement": &ast.DestructuringStatement{}, "DelStatement": &ast.DelStatement{},
		"WithStatement": &ast.WithStatement{}, "ForStatement": &ast.ForStatement{}, "TypeParam": &ast.TypeParam{},
		"FunctionStatement": &ast.FunctionStatement{}, "ClassStatement": &ast.ClassStatement{}, "Decorator": &ast.Decorator{},
		"InterfaceStatement": &ast.InterfaceStatement{}, "FunctionSignature": &ast.FunctionSignature{},
		"CatchClause": &ast.CatchClause{}, "EnumVariantDef": &ast.EnumVariantDef{}, "EnumStatement": &ast.EnumStatement{},
		"EnumPayloadParam": &ast.EnumPayloadParam{}, "EnumVariantPattern": &ast.EnumVariantPattern{},
		"MatchCase": &ast.MatchCase{}, "ListPatternBinding": &ast.ListPatternBinding{},
		"SelectorExpression": &ast.SelectorExpression{}, "CallArgument": &ast.CallArgument{},
		"ComprehensionFor": &ast.ComprehensionFor{},
	}
	fset := gotoken.NewFileSet()
	pkgs, err := goparser.ParseDir(fset, "../ast", func(fi fs.FileInfo) bool { return !strings.HasSuffix(fi.Name(), "_test.go") }, 0)
	if err != nil {
		t.Fatal(err)
	}
	var found []string
	for _, pkg := range pkgs {
		for _, file := range pkg.Files {
			goast.Inspect(file, func(n goast.Node) bool {
				spec, ok := n.(*goast.TypeSpec)
				if !ok {
					return true
				}
				st, ok := spec.Type.(*goast.StructType)
				if !ok {
					return true
				}
				for _, field := range st.Fields.List {
					typ := field.Type
					if arr, ok := typ.(*goast.ArrayType); ok {
						typ = arr.Elt
					}
					if star, ok := typ.(*goast.StarExpr); ok {
						if id, ok := star.X.(*goast.Ident); ok && id.Name == "Identifier" {
							found = append(found, spec.Name.Name)
							break
						}
					}
				}
				return true
			})
		}
	}
	sort.Strings(found)
	var listed []string
	for name := range instances {
		listed = append(listed, name)
	}
	sort.Strings(listed)
	if !reflect.DeepEqual(found, listed) {
		t.Fatalf("ast types with identifier fields changed:\n found %v\nlisted %v", found, listed)
	}
	for name, node := range instances {
		v := reflect.ValueOf(node).Elem()
		for i := 0; i < v.NumField(); i++ {
			f := v.Field(i)
			switch {
			case f.Type() == identifierPtrType:
				f.Set(reflect.ValueOf(&ast.Identifier{Value: name + "." + v.Type().Field(i).Name}))
			case f.Kind() == reflect.Slice && f.Type().Elem() == identifierPtrType:
				f.Set(reflect.ValueOf([]*ast.Identifier{{Value: "a"}, {Value: "b"}}))
			}
		}
		if got, want := explicitIdentifierFields(node), reflectIdentifierFields(node); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: identifierFields %v, want %v", name, got, want)
		}
	}
}

// eagerOwners is the pre-deferral owner assignment: every function body claims its declarations up front.
func eagerOwners(program *ast.Program) map[*ast.DeclarationStatement]ast.Node {
	owner := map[*ast.DeclarationStatement]ast.Node{}
	var functions []*ast.BlockStatement
	ast.Inspect(program, func(node any) {
		switch n := node.(type) {
		case *ast.DeclarationStatement:
			owner[n] = program
		case *ast.FunctionStatement:
			if n.Body != nil {
				functions = append(functions, n.Body)
			}
		case *ast.FunctionLiteral:
			if n.Body != nil {
				functions = append(functions, n.Body)
			}
		}
	})
	for _, body := range functions {
		ast.Inspect(body, func(node any) {
			if decl, ok := node.(*ast.DeclarationStatement); ok {
				owner[decl] = body
			}
		})
	}
	return owner
}

// TestLetStabilityScanMatchesReference pins the inputs of every let-stability decision over the corpus.
func TestLetStabilityScanMatchesReference(t *testing.T) {
	var files []string
	for _, dir := range []string{"../../tests", "../../stdlib", "../../examples"} {
		_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() && strings.HasSuffix(path, ".gb") {
				files = append(files, path)
			}
			return nil
		})
	}
	if len(files) < 100 {
		t.Fatalf("corpus too small: %d files", len(files))
	}
	checked := 0
	for _, path := range files {
		source, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		p := parser.New(lexer.New(string(source)))
		program := p.ParseProgram()
		if len(p.Errors()) > 0 {
			continue
		}
		checked++
		ast.Inspect(program, func(node any) {
			if got, want := explicitIdentifierFields(node), reflectIdentifierFields(node); !reflect.DeepEqual(got, want) {
				t.Errorf("%s: %T identifierFields %v, want %v", path, node, got, want)
			}
		})
		want := eagerOwners(program)
		c := &Compiler{program: program}
		s := c.letAnalysis()
		for decl, root := range want {
			if _, ok := s.owner[decl]; !ok {
				t.Fatalf("%s: declaration missing from owner set", path)
			}
			if decl.Name == nil {
				continue
			}
			if got := s.root(decl); got != root {
				t.Fatalf("%s: %s owned by a different region", path, decl.Name.Value)
			}
			if !s.written[decl.Name.Value] && len(s.region(root, program).writes[decl.Name.Value]) > 0 {
				t.Fatalf("%s: %s has region writes but no program-wide write", path, decl.Name.Value)
			}
		}
		if len(s.owner) != len(want) {
			t.Fatalf("%s: owner set has %d declarations, want %d", path, len(s.owner), len(want))
		}
	}
	if checked < 100 {
		t.Fatalf("only %d corpus files parsed", checked)
	}
}
