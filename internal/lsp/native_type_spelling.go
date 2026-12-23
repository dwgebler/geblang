package lsp

import (
	"strings"

	"geblang/internal/ast"
	"geblang/internal/lexer"
	"geblang/internal/native"
	"geblang/internal/parser"
)

// nativeTypeSpelling maps each way source can write a native type to module.Name, and leaves other names alone.
func nativeTypeSpelling(source string) func(string) string {
	var lookup func(string) (string, bool)
	var inBodies map[string]string
	return func(name string) string {
		if lookup == nil {
			program := parser.New(lexer.New(source)).ParseProgram()
			lookup = native.ScopedTypeLookup(program, "", func(string) (string, bool) { return "", false })
			inBodies = bodyImports(program)
		}
		if target, ok := inBodies[name]; ok {
			if isNativeTypeName(target) {
				return target
			}
			return name
		}
		if target, ok := lookup(name); ok {
			return target
		}
		return name
	}
}

// bodyImports maps the names imported inside a body to module.Name.
func bodyImports(program *ast.Program) map[string]string {
	names := map[string]string{}
	ast.Inspect(program, func(node any) {
		block, ok := node.(*ast.BlockStatement)
		if !ok {
			return
		}
		for _, stmt := range block.Statements {
			if from, ok := stmt.(*ast.FromImportStatement); ok {
				for _, item := range from.Names {
					if item.Name != nil {
						names[item.Local()] = strings.Join(from.Path, ".") + "." + item.Name.Value
					}
				}
			}
		}
	})
	return names
}

func isNativeTypeName(qualified string) bool {
	dot := strings.LastIndexByte(qualified, '.')
	return native.IsNativeType(qualified[:dot], qualified[dot+1:])
}

func nativeTypeHover(source, written string) string {
	qualified := nativeTypeSpelling(source)(written)
	module, class, ok := splitQualifiedClass(qualified)
	if !ok {
		return ""
	}
	doc, ok := stdlibCatalog()[module].Classes[class]
	if !ok {
		return ""
	}
	return "```geblang\n" + qualified + "\n```\n\n" + doc
}
