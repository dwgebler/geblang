package native

import (
	"errors"
	"strings"
)

const (
	maxTOMLDepth = 128
	// Keys and headers deeper than freeTOMLDepth are charged the square of the excess, as the decoder's cost grows.
	freeTOMLDepth    = 8
	maxTOMLDeepTotal = 4_000_000
)

var (
	errTOMLDepth     = errors.New("toml: maximum nesting depth exceeded")
	errTOMLDeepTotal = errors.New("toml: document nests too many deep tables")
)

// checkTOMLDepth bounds the key-path depth before the decoder runs; its
// per-level key copies make deep documents quadratic.
func checkTOMLDepth(text string) error {
	total := 0
	charge := func(level int) bool {
		if level > freeTOMLDepth {
			total += (level - freeTOMLDepth) * (level - freeTOMLDepth)
		}
		return total <= maxTOMLDeepTotal
	}
	var kinds []byte
	var saved []int
	base, depth, segments := 0, 0, 1
	keyContext, header := true, false
	for i := 0; i < len(text); i++ {
		c := text[i]
		switch {
		case c == '#':
			for i < len(text) && text[i] != '\n' {
				i++
			}
			i--
		case c == '"' || c == '\'':
			i = tomlSkipString(text, i)
		case c == '\n':
			if len(kinds) == 0 && !header {
				keyContext, segments = true, 1
			}
		case keyContext && c == '.':
			segments++
		case keyContext && c == '=':
			keyContext = false
			if !charge(base + depth + segments) {
				return errTOMLDeepTotal
			}
		case header && c == ']':
			base = segments
			if !charge(base) {
				return errTOMLDeepTotal
			}
			if i+1 < len(text) && text[i+1] == ']' {
				i++
			}
			header, keyContext, segments = false, false, 1
		case keyContext && len(kinds) == 0 && c == '[':
			header, base = true, 0
			if i+1 < len(text) && text[i+1] == '[' {
				i++
			}
		case c == '[' || c == '{':
			kinds = append(kinds, c)
			saved = append(saved, segments)
			depth += segments
			segments = 1
			keyContext = c == '{'
		case c == ']' || c == '}':
			if n := len(kinds); n > 0 {
				depth -= saved[n-1]
				segments = saved[n-1]
				kinds, saved = kinds[:n-1], saved[:n-1]
			}
			keyContext = false
		case c == ',' && len(kinds) > 0 && kinds[len(kinds)-1] == '{':
			keyContext, segments = true, 1
		}
		if base+depth+segments > maxTOMLDepth {
			return errTOMLDepth
		}
	}
	return nil
}

func tomlSkipString(text string, i int) int {
	quote := text[i]
	triple := strings.Repeat(string(quote), 3)
	if strings.HasPrefix(text[i:], triple) {
		end := strings.Index(text[i+3:], triple)
		if end < 0 {
			return len(text)
		}
		return i + 3 + end + 2
	}
	for j := i + 1; j < len(text); j++ {
		switch text[j] {
		case '\\':
			if quote == '"' {
				j++
			}
		case quote, '\n':
			return j
		}
	}
	return len(text)
}
