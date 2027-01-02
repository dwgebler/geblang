//go:build !windows

package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func TestNativeBuild_Serve_AnswersAsGeblangServeDoes(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping native build e2e in -short mode")
	}
	bin := geblangWithSource(t)
	app := t.TempDir()
	writeFile(t, filepath.Join(app, "app.gb"), "import http;\nimport sys;\nexport func handle(http.Request req): http.Response {\n    return http.response(\"${req.path} ${sys.args()}\", 201);\n}\n")
	pages := docRootSite(t, "docroot")

	for name, args := range map[string][]string{"app": {"--entry", "app", app}, "pages": {pages}} {
		t.Run(name, func(t *testing.T) {
			out := filepath.Join(t.TempDir(), "site"+executableSuffix())
			text, err := nativeBuildCommand(bin, append([]string{"--serve", "--out", out}, args...)...).CombinedOutput()
			if err != nil || !strings.Contains(string(text), "Compiling for "+hostTarget().String()) {
				t.Fatalf("%v\n%s", err, text)
			}

			server := startServe(t, out, "--port", "0", "--", "x")
			base := "http://" + server.awaitListeners(1, 1)["http"]
			var bad []string
			if name == "pages" {
				bad = docRootMismatches(t, base)
			} else if status, body, _ := fetch(t, "GET", base+"/a/b", ""); status != 201 || body != "/a/b [\"x\"]" {
				bad = append(bad, fmt.Sprint(status, " ", body))
			}

			if code := server.terminate(); code != 0 || len(bad) > 0 {
				t.Errorf("exit %d, wrong answers: %v", code, bad)
			}
		})
	}
}
