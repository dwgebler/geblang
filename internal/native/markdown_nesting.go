package native

import (
	"fmt"
	"strings"

	"geblang/internal/runtime"
)

// DefaultMarkdownMaxNesting bounds list and blockquote depth; deeper nesting parses in quadratic time.
const DefaultMarkdownMaxNesting = 100

func checkMarkdownNesting(src string, maxNesting int64, label string) error {
	for line := range strings.Lines(src) {
		if markdownLineDepth(line) > maxNesting {
			return runtime.ClassifiedError{Class: "ValueError", Message: fmt.Sprintf("%s: nesting deeper than %d levels", label, maxNesting)}
		}
	}
	return nil
}

func markdownLineDepth(line string) int64 {
	indent := 0
	i := 0
	for ; i < len(line); i++ {
		if line[i] == ' ' {
			indent++
		} else if line[i] == '\t' {
			indent += 4
		} else {
			break
		}
	}
	var depth int64
	for i < len(line) {
		for i < len(line) && (line[i] == ' ' || line[i] == '\t') {
			i++
		}
		if i >= len(line) {
			break
		}
		next := markdownContainerMarkerEnd(line, i)
		if next < 0 {
			break
		}
		depth++
		i = next
	}
	if depth == 0 {
		return 0
	}
	return depth + int64(indent/2)
}

// markdownContainerMarkerEnd returns the index after a blockquote or list marker at i, or -1.
func markdownContainerMarkerEnd(line string, i int) int {
	c := line[i]
	if c == '>' {
		return i + 1
	}
	end := -1
	switch {
	case c == '-' || c == '*' || c == '+':
		end = i + 1
	case c >= '0' && c <= '9':
		j := i
		for j < len(line) && j-i < 9 && line[j] >= '0' && line[j] <= '9' {
			j++
		}
		if j < len(line) && (line[j] == '.' || line[j] == ')') {
			end = j + 1
		}
	}
	if end < 0 || (end < len(line) && line[end] != ' ' && line[end] != '\t' && line[end] != '\n' && line[end] != '\r') {
		return -1
	}
	return end
}
