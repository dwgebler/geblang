package doctest

import (
	"regexp"
	"strings"
)

// Marker kinds placed on the line above a fenced block.
const (
	KindRun      = "run"
	KindCheck    = "check"
	KindFile     = "file"
	KindFragment = "fragment"
	KindExcerpt  = "excerpt"
	KindSkip     = "skip"
)

// StrictMarker requires every gb block in the chapter to carry a marker.
const StrictMarker = "<!-- doctest:strict -->"

var markerPattern = regexp.MustCompile(`^<!--\s*doctest:([a-z]+)\s*(.*?)\s*-->$`)

// Example is one fenced block of a chapter with the marker above it.
type Example struct {
	Line       int
	Kind       string
	Arg        string
	Code       string
	Geblang    bool
	Output     string
	OutputLine int
	// Files holds the chapter's earlier doctest:file modules, keyed by name.
	Files map[string]string
}

// Problem is a marker error found without running anything.
type Problem struct {
	Line int
	Msg  string
}

// Examples returns a chapter's gb blocks and file-marked blocks, plus marker problems.
func Examples(src string) ([]Example, []Problem) {
	lines := strings.Split(src, "\n")
	strict := strings.Contains(src, StrictMarker)
	var examples []Example
	var problems []Problem
	files := map[string]string{}
	for i := 0; i < len(lines); i++ {
		fence := strings.TrimSpace(lines[i])
		if !strings.HasPrefix(fence, "```") {
			continue
		}
		indent := leadingSpace(lines[i])
		ex := Example{Line: i + 1, Geblang: fence == "```gb" || fence == "```geblang"}
		ex.Kind, ex.Arg = markerAbove(lines, i)
		body, end := fenceBody(lines, i+1, indent)
		ex.Code = body
		i = end
		if !ex.Geblang && ex.Kind != KindFile {
			continue
		}
		hasOutput := false
		if ex.Kind == KindRun {
			ex.Output, ex.OutputLine, hasOutput = outputBelow(lines, end+1)
		}
		ex.Files = make(map[string]string, len(files))
		for name, code := range files {
			ex.Files[name] = code
		}
		if msg := markerProblem(ex, strict, hasOutput); msg != "" {
			problems = append(problems, Problem{ex.Line, msg})
			continue
		}
		if ex.Kind == KindFile {
			files[ex.Arg] = ex.Code
		}
		examples = append(examples, ex)
	}
	return examples, problems
}

// MarkerArg reads `key=value` from a marker argument.
func MarkerArg(arg, key string) (string, bool) {
	for _, field := range strings.Fields(arg) {
		if value, ok := strings.CutPrefix(field, key+"="); ok && value != "" {
			return value, true
		}
	}
	return "", false
}

func markerAbove(lines []string, fence int) (string, string) {
	for j := fence - 1; j >= 0; j-- {
		t := strings.TrimSpace(lines[j])
		if t == "" {
			continue
		}
		if m := markerPattern.FindStringSubmatch(t); m != nil && m[1] != "strict" {
			return m[1], m[2]
		}
		return "", ""
	}
	return "", ""
}

func leadingSpace(line string) string {
	return line[:len(line)-len(strings.TrimLeft(line, " \t"))]
}

func fenceBody(lines []string, start int, indent string) (string, int) {
	var body []string
	i := start
	for ; i < len(lines) && strings.TrimSpace(lines[i]) != "```"; i++ {
		body = append(body, strings.TrimPrefix(lines[i], indent))
	}
	return strings.Join(body, "\n"), i
}

// outputBelow finds the ```text block after a run example, allowing one lead-in paragraph such as "Output:".
func outputBelow(lines []string, start int) (string, int, bool) {
	paragraphs := 0
	inParagraph := false
	for i := start; i < len(lines); i++ {
		t := strings.TrimSpace(lines[i])
		switch {
		case t == "":
			inParagraph = false
		case t == "```text":
			body, _ := fenceBody(lines, i+1, leadingSpace(lines[i]))
			return body, i + 1, true
		case strings.HasPrefix(t, "```"):
			return "", 0, false
		case !inParagraph:
			inParagraph = true
			paragraphs++
			if paragraphs > 1 {
				return "", 0, false
			}
		}
	}
	return "", 0, false
}

func markerProblem(ex Example, strict, hasOutput bool) string {
	switch ex.Kind {
	case "":
		if strict {
			return "gb block has no doctest marker (run, check, file, fragment, excerpt or skip)"
		}
	case KindRun:
		if !hasOutput {
			return "doctest:run block is not followed by a ```text output block"
		}
	case KindCheck:
	case KindFile:
		if ex.Geblang && (!strings.HasSuffix(ex.Arg, ".gb") || strings.ContainsAny(ex.Arg, "/ ")) {
			return "doctest:file needs a module file name such as notes.gb"
		}
		if !ex.Geblang && (ex.Arg == "" || strings.Contains(ex.Arg, " ")) {
			return "doctest:file needs a relative path such as data/config.json"
		}
	case KindFragment:
		if _, ok := MarkerArg(ex.Arg, "context"); !ok {
			return "doctest:fragment needs context=<name>"
		}
	case KindExcerpt:
		src, ok := MarkerArg(ex.Arg, "src")
		if _, region, found := strings.Cut(src, "#"); !ok || !found || region == "" {
			return "doctest:excerpt needs src=<path>#<region>"
		}
	case KindSkip:
		if strings.TrimSpace(ex.Arg) == "" {
			return "doctest:skip needs a reason"
		}
	default:
		return "unknown doctest marker " + ex.Kind
	}
	return ""
}

// InsertFragment splices fragment into context at its `/* doctest:fragment */` line, keeping that line's indent.
func InsertFragment(context, fragment string) (string, bool) {
	lines := strings.Split(context, "\n")
	for i, l := range lines {
		if strings.TrimSpace(l) != "/* doctest:fragment */" {
			continue
		}
		indent := leadingSpace(l)
		var body []string
		for _, f := range strings.Split(fragment, "\n") {
			if strings.TrimSpace(f) == "" {
				body = append(body, "")
			} else {
				body = append(body, indent+f)
			}
		}
		out := append(append(append([]string{}, lines[:i]...), body...), lines[i+1:]...)
		return strings.Join(out, "\n"), true
	}
	return "", false
}

// SourceRegion returns the dedented lines between `/* doctest:region NAME */` and `/* doctest:endregion */`.
func SourceRegion(src, name string) (string, bool) {
	lines := strings.Split(src, "\n")
	open := "/* doctest:region " + name + " */"
	for i, l := range lines {
		if strings.TrimSpace(l) != open {
			continue
		}
		for j := i + 1; j < len(lines); j++ {
			if strings.TrimSpace(lines[j]) == "/* doctest:endregion */" {
				return dedent(lines[i+1 : j]), true
			}
		}
		return "", false
	}
	return "", false
}

func dedent(lines []string) string {
	common := -1
	for _, l := range lines {
		if strings.TrimSpace(l) == "" {
			continue
		}
		if n := len(leadingSpace(l)); common < 0 || n < common {
			common = n
		}
	}
	out := make([]string, len(lines))
	for i, l := range lines {
		if common > 0 && len(l) >= common {
			out[i] = l[common:]
		} else {
			out[i] = strings.TrimRight(l, " \t")
		}
	}
	return strings.TrimRight(strings.Join(out, "\n"), "\n")
}
