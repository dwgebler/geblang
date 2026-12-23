package lsp

import (
	"fmt"
	"strings"

	"geblang/internal/ast"
	"geblang/internal/check"
	"geblang/internal/lexer"
	"geblang/internal/parser"
)

func ambientTypeActions(uri, source string, diag Diagnostic) []CodeAction {
	start := diag.Range.Start
	name := wordAtPosition(source, start.Line, start.Character)
	program := parser.New(lexer.New(source)).ParseProgram()
	fixes := check.AmbientTypeFixes(program, name)
	actions := make([]CodeAction, 0, len(fixes))
	for _, fix := range fixes {
		var edits []TextEdit
		if fix.Import != "" {
			edits = append(edits, importInsertion(source, program, fix.Import))
		}
		if fix.Replacement != name {
			end := Position{Line: start.Line, Character: start.Character + len(name)}
			edits = append(edits, TextEdit{Range: Range{Start: start, End: end}, NewText: fix.Replacement})
		}
		title := "Write " + fix.Replacement
		if fix.Import != "" {
			title = fmt.Sprintf("Add '%s' and write %s", fix.Import, fix.Replacement)
		}
		if fix.Replacement == name {
			title = fmt.Sprintf("Add '%s'", fix.Import)
		}
		actions = append(actions, CodeAction{
			Title:       title,
			Kind:        "quickfix",
			Diagnostics: []Diagnostic{diag},
			IsPreferred: len(fixes) == 1,
			Edit:        &WorkspaceEdit{Changes: map[string][]TextEdit{uri: edits}},
		})
	}
	return actions
}

// importInsertion adds statement after the file's leading imports, else after its module line, else at the top.
func importInsertion(source string, program *ast.Program, statement string) TextEdit {
	lines := strings.Split(source, "\n")
	eol := "\n"
	if strings.HasSuffix(lines[0], "\r") {
		eol = "\r\n"
	}
	after, separator := -1, eol+eol
leading:
	for _, stmt := range program.Statements {
		switch s := stmt.(type) {
		case *ast.ModuleStatement:
			after = statementEnd(lines, s.Token.Line-1)
		case *ast.ImportStatement:
			after, separator = statementEnd(lines, s.Token.Line-1), eol
		case *ast.FromImportStatement:
			after, separator = statementEnd(lines, s.Token.Line-1), eol
		default:
			break leading
		}
	}
	if after >= 0 {
		text := strings.TrimSuffix(lines[after], "\r")
		at := Position{Line: after, Character: utf16Offset(text, len(text))}
		return TextEdit{Range: Range{Start: at, End: at}, NewText: separator + statement}
	}
	at := Position{Line: headerEnd(lines)}
	return TextEdit{Range: Range{Start: at, End: at}, NewText: statement + eol + eol}
}

func statementEnd(lines []string, line int) int {
	for i := line; i < len(lines); i++ {
		if strings.Contains(lines[i], ";") {
			return i
		}
	}
	return line
}

// headerEnd returns the line after a shebang and after a file comment set apart by a blank line; a comment touching code belongs to that code.
func headerEnd(lines []string) int {
	start := 0
	if strings.HasPrefix(lines[0], "#!") && len(lines) > 1 {
		start = 1
	}
	line := start
	for line < len(lines) && strings.HasPrefix(lines[line], "#") {
		line++
	}
	if line == start && strings.HasPrefix(lines[line], "/*") {
		for line < len(lines) && !strings.Contains(lines[line], "*/") {
			line++
		}
		line++
	}
	if line > start && line+1 < len(lines) && strings.TrimSpace(lines[line]) == "" {
		return line + 1
	}
	return start
}
