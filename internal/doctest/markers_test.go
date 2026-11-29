package doctest

import (
	"reflect"
	"strings"
	"testing"
)

func TestExamplesReadsMarkersOutputAndFiles(t *testing.T) {
	src := strings.Join([]string{
		"<!-- doctest:file shapes.gb -->",
		"```gb",
		"module shapes;",
		"```",
		"",
		"<!-- doctest:run -->",
		"```gb",
		"import io;",
		"io.println(1);",
		"```",
		"",
		"Output:",
		"",
		"```text",
		"1",
		"```",
		"",
		"<!-- doctest:check -->",
		"```gb",
		"import io;",
		"```",
		"",
		"```json",
		"{}",
		"```",
	}, "\n")
	examples, problems := Examples(src)
	if len(problems) != 0 {
		t.Fatalf("problems: %v", problems)
	}
	if len(examples) != 3 {
		t.Fatalf("got %d examples, want 3", len(examples))
	}
	file, run, check := examples[0], examples[1], examples[2]
	if file.Kind != KindFile || file.Arg != "shapes.gb" || len(file.Files) != 0 {
		t.Fatalf("file example: %+v", file)
	}
	if run.Kind != KindRun || run.Output != "1" || run.OutputLine != 14 {
		t.Fatalf("run example: %+v", run)
	}
	if !reflect.DeepEqual(run.Files, map[string]string{"shapes.gb": "module shapes;"}) {
		t.Fatalf("run example files: %v", run.Files)
	}
	if check.Kind != KindCheck || check.Code != "import io;" {
		t.Fatalf("check example: %+v", check)
	}
}

func TestExamplesReportsMarkerProblems(t *testing.T) {
	cases := map[string]string{
		"<!-- doctest:strict -->\n```gb\nlet x = 1;\n```":                                     "has no doctest marker",
		"<!-- doctest:run -->\n```gb\nlet x = 1;\n```\n\nMore.\n\nAnd more.\n```text\n1\n```": "not followed by a ```text",
		"<!-- doctest:skip -->\n```gb\nlet x = 1;\n```":                                       "needs a reason",
		"<!-- doctest:file notes -->\n```gb\nmodule notes;\n```":                              "module file name",
		"<!-- doctest:fragment -->\n```gb\nlet x = 1;\n```":                                   "context=<name>",
		"<!-- doctest:excerpt src=a.gb -->\n```gb\nlet x = 1;\n```":                           "src=<path>#<region>",
		"<!-- doctest:execute -->\n```gb\nlet x = 1;\n```":                                    "unknown doctest marker",
	}
	for src, want := range cases {
		examples, problems := Examples(src)
		if len(examples) != 0 || len(problems) != 1 || !strings.Contains(problems[0].Msg, want) {
			t.Errorf("%q: examples %v problems %v, want one problem containing %q", src, examples, problems, want)
		}
	}
}

func TestUnmarkedBlocksPassOutsideStrictChapters(t *testing.T) {
	examples, problems := Examples("```gb\nlet x = 1;\n```")
	if len(problems) != 0 || len(examples) != 1 || examples[0].Kind != "" {
		t.Fatalf("examples %v problems %v", examples, problems)
	}
}

func TestInsertFragmentKeepsIndent(t *testing.T) {
	got, ok := InsertFragment("func main() {\n    /* doctest:fragment */\n}", "let a = 1;\n\nlet b = 2;")
	want := "func main() {\n    let a = 1;\n\n    let b = 2;\n}"
	if !ok || got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if _, ok := InsertFragment("func main() {}", "x"); ok {
		t.Fatal("context without a fragment line was accepted")
	}
}

func TestSourceRegionDedents(t *testing.T) {
	src := "a\n    /* doctest:region demo */\n    let x = 1;\n        x = 2;\n    /* doctest:endregion */\n"
	got, ok := SourceRegion(src, "demo")
	if !ok || got != "let x = 1;\n    x = 2;" {
		t.Fatalf("got %q, %v", got, ok)
	}
	if _, ok := SourceRegion(src, "other"); ok {
		t.Fatal("missing region was found")
	}
}

func TestMarkerArg(t *testing.T) {
	if v, ok := MarkerArg("context=views flag", "context"); !ok || v != "views" {
		t.Fatalf("got %q %v", v, ok)
	}
	if _, ok := MarkerArg("context=", "context"); ok {
		t.Fatal("empty value accepted")
	}
}
