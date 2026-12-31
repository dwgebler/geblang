package runtime

import (
	"fmt"
	"strings"
)

const (
	// Values that together print longer than this get a line saying where they first differ.
	differenceMinLength = 60
	differenceMaxDepth  = 64
	differenceExcerpt   = 40
)

// describeInequality is the failure text for two values that ValuesEqual found different.
func describeInequality(expected, actual Value) string {
	want, got := expected.Inspect(), actual.Inspect()
	if want == got && expected.TypeName() != actual.TypeName() {
		return fmt.Sprintf("expected %s (%s), got %s (%s)", want, expected.TypeName(), got, actual.TypeName())
	}
	text := fmt.Sprintf("expected %s, got %s", want, got)
	if want != got && len(want)+len(got) <= differenceMinLength && !strings.Contains(text, "\n") {
		return text
	}
	if where, detail := firstDifference(expected, actual, 0); detail != "" {
		text = strings.TrimSuffix(text, "\n") + "\n  first difference"
		if where != "" {
			text += " at " + where
		}
		return text + ": " + detail
	}
	return text
}

// firstDifference returns the path to the first unequal part and what differs there; detail is empty when nothing helps.
func firstDifference(expected, actual Value, depth int) (string, string) {
	if depth < differenceMaxDepth {
		switch want := expected.(type) {
		case *List:
			if got, ok := actual.(*List); ok {
				return listDifference(want.Items(), got.Items(), depth)
			}
		case Dict:
			if got, ok := actual.(Dict); ok {
				return dictDifference(want, got, depth)
			}
		case Set:
			if got, ok := actual.(Set); ok {
				return setDifference(want, got)
			}
		case *Instance:
			if got, ok := actual.(*Instance); ok && SameClassDecl(want.Class, got.Class) {
				return fieldDifference(want, got, depth)
			}
		case String:
			if got, ok := actual.(String); ok {
				return "", textDifference(want.Value, got.Value)
			}
		}
	}
	if depth == 0 {
		return "", ""
	}
	return "", expectedGot(expected, actual)
}

func expectedGot(expected, actual Value) string {
	want, got := excerpt(expected.Inspect()), excerpt(actual.Inspect())
	if expected.TypeName() != actual.TypeName() {
		return fmt.Sprintf("expected %s (%s), got %s (%s)", want, expected.TypeName(), got, actual.TypeName())
	}
	return fmt.Sprintf("expected %s, got %s", want, got)
}

func listDifference(want, got []Value, depth int) (string, string) {
	for i := range min(len(want), len(got)) {
		if !ValuesEqual(want[i], got[i]) {
			where, detail := firstDifference(want[i], got[i], depth+1)
			return fmt.Sprintf("[%d]%s", i, where), detail
		}
	}
	if len(want) > len(got) {
		return fmt.Sprintf("[%d]", len(got)), "missing " + excerpt(want[len(got)].Inspect())
	}
	if len(got) > len(want) {
		return fmt.Sprintf("[%d]", len(want)), "unexpected " + excerpt(got[len(want)].Inspect())
	}
	return "", ""
}

func dictDifference(want, got Dict, depth int) (string, string) {
	for key, entry := range want.ForEachEntry {
		other, ok := got.GetEntry(key)
		if !ok {
			return differenceKey(entry.Key), "missing " + excerpt(entry.Value.Inspect())
		}
		if !ValuesEqual(entry.Value, other.Value) {
			where, detail := firstDifference(entry.Value, other.Value, depth+1)
			return differenceKey(entry.Key) + where, detail
		}
	}
	for key, entry := range got.ForEachEntry {
		if _, ok := want.GetEntry(key); !ok {
			return differenceKey(entry.Key), "unexpected " + excerpt(entry.Value.Inspect())
		}
	}
	return "", ""
}

func differenceKey(key Value) string {
	if text, ok := key.(String); ok {
		return fmt.Sprintf("[%q]", text.Value)
	}
	return "[" + key.Inspect() + "]"
}

func setDifference(want, got Set) (string, string) {
	for key, entry := range want.All() {
		if _, ok := got.Lookup(key); !ok {
			return "", "missing " + excerpt(entry.Value.Inspect())
		}
	}
	for key, entry := range got.All() {
		if _, ok := want.Lookup(key); !ok {
			return "", "unexpected " + excerpt(entry.Value.Inspect())
		}
	}
	return "", ""
}

func fieldDifference(want, got *Instance, depth int) (string, string) {
	found := ""
	for name, value := range want.Fields() {
		other, ok := got.GetField(name)
		if (!ok || !ValuesEqual(value, other)) && (found == "" || name < found) {
			found = name
		}
	}
	if found == "" {
		return "", ""
	}
	value, _ := want.GetField(found)
	other, ok := got.GetField(found)
	if !ok {
		return "." + found, "missing " + excerpt(value.Inspect())
	}
	where, detail := firstDifference(value, other, depth+1)
	return "." + found + where, detail
}

// textDifference quotes both texts from just before the first character that differs, naming its line in longer texts.
func textDifference(want, got string) string {
	lines := strings.Contains(want, "\n") || strings.Contains(got, "\n")
	if !lines && len(want) <= differenceExcerpt && len(got) <= differenceExcerpt {
		return fmt.Sprintf("expected %q, got %q", want, got)
	}
	a, b := []rune(want), []rune(got)
	at := 0
	for at < len(a) && at < len(b) && a[at] == b[at] {
		at++
	}
	line, start := 1, 0
	for i, c := range a[:at] {
		if c == '\n' {
			line, start = line+1, i+1
		}
	}
	detail := fmt.Sprintf("expected %s, got %s", quoteFrom(a, max(start, at-10)), quoteFrom(b, max(start, at-10)))
	if lines {
		return fmt.Sprintf("line %d, column %d: %s", line, at-start+1, detail)
	}
	return fmt.Sprintf("character %d: %s", at+1, detail)
}

func quoteFrom(text []rune, start int) string {
	end := start
	for end < len(text) && end < start+differenceExcerpt && (end == start || text[end-1] != '\n') {
		end++
	}
	quoted := fmt.Sprintf("%q", string(text[start:end]))
	if start > 0 && text[start-1] != '\n' {
		quoted = "..." + quoted
	}
	if end < len(text) && text[end-1] != '\n' {
		quoted += "..."
	}
	return quoted
}

func excerpt(text string) string {
	runes := []rune(text)
	if len(runes) <= 2*differenceExcerpt {
		return text
	}
	return string(runes[:2*differenceExcerpt]) + "..."
}
