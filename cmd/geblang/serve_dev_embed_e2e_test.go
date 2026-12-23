//go:build !windows

package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestServe_Dev_ReloadsWhenAnEmbeddedFileChanges(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	page := `import web.http as page;
export func handle(Request req): dict<string, any> {
    return page.render(embed("_templates/page.html"), {"name": "Ada"});
}
`
	layouts := map[string]func(t *testing.T, dir string) (string, string){
		"file": func(t *testing.T, dir string) (string, string) {
			mkdirs(t, filepath.Join(dir, "_templates"))
			writeFile(t, filepath.Join(dir, "site.gb"), page)
			return filepath.Join(dir, "site.gb"), filepath.Join(dir, "_templates", "page.html")
		},
		"folder": func(t *testing.T, dir string) (string, string) {
			mkdirs(t, filepath.Join(dir, "public", "_templates"))
			writeFile(t, filepath.Join(dir, "public", "index.gb"), page)
			return filepath.Join(dir, "public"), filepath.Join(dir, "public", "_templates", "page.html")
		},
	}
	for layout, build := range layouts {
		for name, runtimeFlags := range serveRuntimes {
			t.Run(layout+"/"+name, func(t *testing.T) {
				// Arrange
				target, template := build(t, t.TempDir())
				writeFile(t, template, "<p>v1 {{.name}}</p>")
				p := startServe(t, bin, append(append([]string{"serve", "--dev"}, runtimeFlags...), target, "--port", "0")...)
				base := "http://" + p.awaitListeners(1, 1)["http"]
				_, initial, _ := fetch(t, "GET", base+"/", "")

				// Act
				rewrite(t, template, "v1", "v2")
				base = "http://" + p.awaitListeners(1, 2)["http"]
				_, afterEdit, _ := fetch(t, "GET", base+"/", "")
				if err := os.Remove(template); err != nil {
					t.Fatal(err)
				}
				awaitStderr(t, p, "not reloading")
				_, afterRemove, _ := fetch(t, "GET", base+"/", "")
				writeFile(t, template, "<p>v3 {{.name}}</p>")
				future := time.Now().Add(4 * time.Second)
				if err := os.Chtimes(template, future, future); err != nil {
					t.Fatal(err)
				}
				base = "http://" + p.awaitListeners(1, 3)["http"]
				_, afterRestore, _ := fetch(t, "GET", base+"/", "")
				code := p.terminate()

				// Assert
				got := [4]string{initial, afterEdit, afterRemove, afterRestore}
				want := [4]string{"<p>v1 Ada</p>", "<p>v2 Ada</p>", "<p>v2 Ada</p>", "<p>v3 Ada</p>"}
				if got != want || code != 0 {
					t.Fatalf("bodies %q, want %q; exit %d\n%s", got, want, code, p.stderrText())
				}
			})
		}
	}
}

func TestServe_Dev_ReloadsWhenAMissingEmbedTargetIsCreated(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	page := `import web.http as page;
export func handle(Request req): dict<string, any> {
    return page.render(embed("_templates/old.html"), {"name": "Ada"});
}
`
	layouts := map[string]func(t *testing.T, dir string) (string, string){
		"file": func(t *testing.T, dir string) (string, string) {
			mkdirs(t, filepath.Join(dir, "_templates"))
			writeFile(t, filepath.Join(dir, "site.gb"), page)
			return filepath.Join(dir, "site.gb"), filepath.Join(dir, "site.gb")
		},
		"folder": func(t *testing.T, dir string) (string, string) {
			mkdirs(t, filepath.Join(dir, "public", "_templates"))
			writeFile(t, filepath.Join(dir, "public", "index.gb"), page)
			return filepath.Join(dir, "public"), filepath.Join(dir, "public", "index.gb")
		},
	}
	for layout, build := range layouts {
		for name, runtimeFlags := range serveRuntimes {
			t.Run(layout+"/"+name, func(t *testing.T) {
				// Arrange
				target, source := build(t, t.TempDir())
				templates := filepath.Join(filepath.Dir(source), "_templates")
				writeFile(t, filepath.Join(templates, "old.html"), "<p>old {{.name}}</p>")
				p := startServe(t, bin, append(append([]string{"serve", "--dev"}, runtimeFlags...), target, "--port", "0")...)
				base := "http://" + p.awaitListeners(1, 1)["http"]
				_, initial, _ := fetch(t, "GET", base+"/", "")

				// Act
				rewrite(t, source, "old.html", "new.html")
				awaitStderr(t, p, "not reloading")
				_, beforeCreate, _ := fetch(t, "GET", base+"/", "")
				writeFile(t, filepath.Join(templates, "new.html"), "<p>new {{.name}}</p>")
				base = "http://" + p.awaitListeners(1, 2)["http"]
				_, afterCreate, _ := fetch(t, "GET", base+"/", "")
				code := p.terminate()

				// Assert
				got := [3]string{initial, beforeCreate, afterCreate}
				want := [3]string{"<p>old Ada</p>", "<p>old Ada</p>", "<p>new Ada</p>"}
				if got != want || code != 0 {
					t.Fatalf("bodies %q, want %q; exit %d\n%s", got, want, code, p.stderrText())
				}
			})
		}
	}
}

func mkdirs(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
}
