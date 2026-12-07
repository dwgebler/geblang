package check

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPartialResultExpectedErrorFilesReportExactMessages(t *testing.T) {
	cases := map[string][]string{
		"partial_result_named_reassignment.gb": {
			"17:9: error[semantic]: cannot assign ?int to int y",
			"18:9: error[semantic]: cannot assign int | string to int y",
			"19:9: error[semantic]: cannot assign ?int to int y",
			"20:9: error[semantic]: cannot assign int | string to int y",
			"21:15: error[semantic]: cannot assign ?int to int counter",
		},
		"partial_result_named_declaration.gb": {
			"9:13: error[semantic]: cannot assign ?int to int y",
			"10:13: error[semantic]: cannot assign int | string to int z",
		},
		"partial_result_named_in_module.gb": {
			"12:13: error[semantic]: cannot assign ?int to int y",
		},
	}
	dir := filepath.Join("..", "..", "tests", "check")
	for name, want := range cases {
		path := filepath.Join(dir, name)
		source, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		_, diags := Source(path, string(source), classCheckOpts(dir))
		var got []string
		for _, d := range diags {
			got = append(got, d.String())
		}
		joined := strings.Join(got, "\n")
		if len(got) != len(want) {
			t.Fatalf("%s: expected %d diagnostics, got:\n%s", name, len(want), joined)
		}
		for i, w := range want {
			if !strings.HasSuffix(got[i], ":"+w) {
				t.Fatalf("%s: diagnostic %d: expected %q, got:\n%s", name, i, w, joined)
			}
		}
	}
}
