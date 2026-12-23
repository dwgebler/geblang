package lsp

import (
	"reflect"
	"strings"

	"geblang/internal/ast"
	"geblang/internal/lexer"
	"geblang/internal/parser"
)

// memberReceiver returns the declared type of the value left of the dot the cursor follows, or "".
func memberReceiver(prefix, source string, pos Position) string {
	trimmed := strings.TrimRightFunc(prefix, isIdentRune)
	if !strings.HasSuffix(trimmed, ".") {
		return ""
	}
	before := strings.TrimSpace(strings.TrimSuffix(strings.TrimSuffix(trimmed, "."), "?"))
	name := trailingIdentifier(before)
	if name == "" {
		return ""
	}
	owner, qualifier := strings.TrimSuffix(before, name), ""
	if strings.HasSuffix(owner, ".") {
		if trailingIdentifier(strings.TrimSuffix(owner, ".")) != "this" {
			return fileVarTypes(source)[name]
		}
		qualifier = "this"
	}
	if typ, found := declaredType(source, pos, name, qualifier); found {
		return typ
	}
	return fileVarTypes(source)[name]
}

// declaredType resolves name at pos to its innermost declaration and reports the type written there.
func declaredType(source string, pos Position, name, qualifier string) (string, bool) {
	var best *localBinding
	for _, candidate := range completedSources(source, pos) {
		p := parser.New(lexer.New(candidate))
		program := p.ParseProgram()
		c := &bindingCollector{}
		c.walk(reflect.ValueOf(program), bindingContext{scope: fileSpan})
		column := runeColumn(splitLine(source, pos.Line), pos.Character)
		binding := resolveLocalBinding(c.bindings, pos.Line, column, name, qualifier)
		clean := len(p.Errors()) == 0
		if binding != nil && (best == nil || clean) {
			best = binding
		}
		if clean {
			break
		}
	}
	if best == nil {
		return "", false
	}
	if best.typ == nil {
		return varTypes(splitLine(source, best.line), nativeTypeSpelling(source))[name], true
	}
	return receiverTypeName(best.typ, source), true
}

func receiverTypeName(ref *ast.TypeRef, source string) string {
	if ref.Operator != "" || ref.Signature {
		return ""
	}
	if ref.ListAlias {
		return "list"
	}
	name := strings.TrimPrefix(ref.Name, "?")
	if _, primitive := primitiveTypeNames[name]; primitive {
		return name
	}
	return nativeTypeSpelling(source)(name)
}

// completedSources yields source, then versions with the unfinished expression at pos closed so its surroundings parse.
func completedSources(source string, pos Position) []string {
	lines := strings.Split(source, "\n")
	if pos.Line < 0 || pos.Line >= len(lines) {
		return []string{source}
	}
	offset := 0
	for _, line := range lines[:pos.Line] {
		offset += len(line) + 1
	}
	offset += byteOffset(lines[pos.Line], pos.Character)
	head, tail := source[:offset], source[offset:]
	if strings.HasSuffix(head, ".") {
		head += "x"
	}
	out := []string{source}
	for _, closing := range []string{"", ";", ");", "));", "; }", "); }"} {
		out = append(out, head+closing+tail)
	}
	return out
}

// nativeModule returns the native module name is bound to in source, or name itself.
func nativeModule(source, name string) string {
	if canonical, ok := parseFileImports(source).aliases[name]; ok {
		if _, native := stdlibCatalog()[canonical]; native {
			return canonical
		}
	}
	return name
}
