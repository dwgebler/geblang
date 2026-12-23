//go:build !windows

package main

import (
	"path/filepath"
	"strings"
	"testing"
)

const aliasTypesModule = `module types;

export class A {
    func name(): string {
        return "A";
    }
}

export class B {
    func name(): string {
        return "B";
    }
}

export type Pick = A;

export func a(): any {
    return A();
}
`

const aliasLibModule = `module lib;

import types;

func check(types.Pick p): string {
    return p.name();
}

export func kind(): string {
    any v = types.a();
    try {
        return "accepted " + check(v);
    } catch (Error e) {
        return "rejected";
    }
}
`

const aliasApp = `import http;
import lib;

export func handle(Request req): Response {
    return http.response(lib.kind());
}
`

func TestServe_Dev_ReloadsAModuleWhoseImportedAliasChanged(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	for name, runtimeFlags := range serveRuntimes {
		t.Run(name, func(t *testing.T) {
			// Arrange
			isolatedBytecodeCache(t)
			dir := t.TempDir()
			writeFile(t, filepath.Join(dir, "types.gb"), aliasTypesModule)
			writeFile(t, filepath.Join(dir, "lib.gb"), aliasLibModule)
			writeFile(t, filepath.Join(dir, "app.gb"), aliasApp)
			p := startServe(t, bin, append(append([]string{"serve", "--dev"}, runtimeFlags...), filepath.Join(dir, "app.gb"), "--port", "0")...)
			base := "http://" + p.awaitListeners(1, 1)["http"]
			_, before, _ := fetch(t, "GET", base+"/", "")

			// Act
			rewrite(t, filepath.Join(dir, "types.gb"), "type Pick = A;", "type Pick = B;")
			base = "http://" + p.awaitListeners(1, 2)["http"]
			_, after, _ := fetch(t, "GET", base+"/", "")
			code := p.terminate()

			// Assert
			if before != "accepted A" || after != "rejected" || code != 0 {
				t.Fatalf("before %q, after %q, exit %d\n%s", before, after, code, p.stderrText())
			}
		})
	}
}

const renamedExportLib = `module lib;

export func kind(): string {
    return "kind";
}
`

const renamedExportApp = `import http;
import lib;

export func handle(Request req): Response {
    return http.response(lib.kind());
}
`

func TestServe_Dev_DependencyExportRenamed_KeepsTheOldGenerationServing(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	for name, runtimeFlags := range serveRuntimes {
		t.Run(name, func(t *testing.T) {
			// Arrange
			isolatedBytecodeCache(t)
			dir := t.TempDir()
			writeFile(t, filepath.Join(dir, "lib.gb"), renamedExportLib)
			writeFile(t, filepath.Join(dir, "app.gb"), renamedExportApp)
			p := startServe(t, bin, append(append([]string{"serve", "--dev"}, runtimeFlags...), filepath.Join(dir, "app.gb"), "--port", "0")...)
			base := "http://" + p.awaitListeners(1, 1)["http"]
			beforeStatus, before, _ := fetch(t, "GET", base+"/", "")

			// Act
			rewrite(t, filepath.Join(dir, "lib.gb"), "func kind()", "func kindRenamed()")
			awaitStderr(t, p, "not reloading")
			brokenStatus, broken, _ := fetch(t, "GET", base+"/", "")
			code := p.terminate()

			// Assert
			if beforeStatus != 200 || brokenStatus != 200 || before != "kind" || broken != "kind" || code != 0 {
				t.Fatalf("before %d %q, after rename %d %q, exit %d\n%s", beforeStatus, before, brokenStatus, broken, code, p.stderrText())
			}
			if !strings.Contains(p.stderrText(), "lib has no exported member kind") || strings.Contains("\n"+p.stderrText()+"\n", "\ngeblang serve: reloading\n") {
				t.Fatalf("stderr: %s", p.stderrText())
			}
		})
	}
}
