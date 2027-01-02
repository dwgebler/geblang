package gocompile

import (
	"fmt"
	"strconv"
	"strings"

	"geblang/internal/bytecode"
)

// Generated calls end with their Geblang line behind a control character until their file is whole and its line numbers are known.
const (
	lineMark  = "\x01"
	lineTable = "\x02"
)

func sourceMark(line, mark int) string { return fmt.Sprintf("%s%d %d", lineMark, line, mark) }

func (b *body) source(ip, mark int) string {
	return sourceMark(int(b.chunk.Instructions[ip].Line), mark)
}

// takeSourceLines moves the marks of a file into its line table.
func takeSourceLines(source string) []byte {
	var out strings.Builder
	var table []byte
	last, number := 0, 0
	for line := range strings.Lines(source) {
		number++
		code, mark, marked := strings.Cut(line, lineMark)
		out.WriteString(code)
		if !marked {
			continue
		}
		out.WriteByte('\n')
		text, kind, _ := strings.Cut(strings.TrimSuffix(mark, "\n"), " ")
		at, err := strconv.Atoi(text)
		how, err2 := strconv.Atoi(kind)
		if err != nil || err2 != nil {
			panic("malformed line mark " + mark)
		}
		table = bytecode.AppendCompiledLine(table, number-last, at, how)
		last = number
	}
	quoted := strconv.QuoteToASCII(string(table))
	return []byte(strings.Replace(out.String(), lineTable, quoted[1:len(quoted)-1], 1))
}
