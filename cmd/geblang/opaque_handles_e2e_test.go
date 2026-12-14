package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckAndRun_IntTypedFileHandle_NamesFileHandleType(t *testing.T) {
	// Arrange
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	script := filepath.Join(dir, "main.gb")
	source := "import io;\n\nint h = io.open(\"" + filepath.Join(dir, "data.txt") + "\", \"w\");\nio.close(h);\n"
	if err := os.WriteFile(script, []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	want := "cannot assign io.FileHandle to int h"

	// Act
	checked, checkErr := exec.Command(bin, "check", script).CombinedOutput()
	vm, eval, vmErr, evalErr := runBothBackends(t, bin, script)

	// Assert
	if checkErr == nil || !strings.Contains(string(checked), "main.gb:3:") || !strings.Contains(string(checked), want) {
		t.Fatalf("check: err=%v\n%s", checkErr, checked)
	}
	if vmErr == nil || !strings.Contains(vm, want) {
		t.Fatalf("VM run: err=%v\n%s", vmErr, vm)
	}
	if evalErr == nil || !strings.Contains(eval, want) {
		t.Fatalf("evaluator run: err=%v\n%s", evalErr, eval)
	}
}

func TestCheck_IntPassedAsHandle_NamesHandleType(t *testing.T) {
	// Arrange
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	script := filepath.Join(dir, "main.gb")
	source := "import io;\nimport db;\n\nint n = 5;\nio.read(n, 16);\nlet conn = db.open(\"sqlite\", \":memory:\");\nio.close(conn);\n"
	if err := os.WriteFile(script, []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}

	// Act
	checked, checkErr := exec.Command(bin, "check", script).CombinedOutput()

	// Assert
	out := string(checked)
	if checkErr == nil ||
		!strings.Contains(out, "io.read expects FileHandle|IOStream for parameter 'stream', got int") ||
		!strings.Contains(out, "io.close expects FileHandle|IOStream for parameter 'stream', got db.ConnectionHandle") {
		t.Fatalf("check: err=%v\n%s", checkErr, out)
	}
}

func TestOpaqueHandles_CachedRunAndBundle_MatchFreshRun(t *testing.T) {
	cacheRoot := isolatedBytecodeCache(t)
	// Arrange
	bin := buildGeblangBinary(t, false)
	project := t.TempDir()
	write := func(name, source string) {
		if err := os.WriteFile(filepath.Join(project, name), []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("geblang.yaml", "name: handles\nversion: 0.1.0\n")
	write("journal.gb", `module journal;

import io;
import db;

export class Log {
    io.FileHandle out;

    func Log(string path) {
        this.out = io.open(path, "w");
    }

    func close(): void {
        io.close(this.out);
    }
}

export func rows(db.ConnectionHandle conn): int {
    return db.query(conn, "select 1 as n")[0]["n"] as int;
}
`)
	write("app.gb", `module app;

import io;
import db;
import json;
import journal;

export func main(list<string> args): void {
    string path = io.tempFile("handles");
    let entries = journal.Log(path);
    io.println(typeof(entries.out));
    io.writeln(entries.out, "[1, 2]");
    entries.close();
    io.FileHandle handle = io.open(path, "r");
    let reader = json.reader(handle);
    io.println(reader.next()["type"]);
    reader.close();
    io.close(handle);
    let conn = db.open("sqlite", ":memory:");
    io.println(journal.rows(conn));
    any number = "3" as int;
    try {
        journal.rows(number);
    } catch (Error e) {
        io.println(typeof(e));
    }
    try {
        io.read(number, 1);
    } catch (Error e) {
        io.println(e.message);
    }
    db.close(conn);
    io.remove(path);
}
`)
	write("runner.gb", "import app;\n\napp.main([]);\n")
	want := "FileHandle\nstartArray\n1\nTypeError\nio.read expects io.FileHandle, got int\n"
	run := func(path string, args ...string) string {
		t.Helper()
		cmd := exec.Command(path, args...)
		cmd.Dir = project
		output, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %v\n%s", cmd.Args, err, output)
		}
		return string(output)
	}

	// Act
	fresh := run(bin, "run", "runner.gb")
	cached := run(bin, "run", "runner.gb")
	evaluated := run(bin, "--disable-vm", "runner.gb")
	cache, globErr := filepath.Glob(filepath.Join(cacheRoot, "*", "*.gbc"))
	executable := filepath.Join(project, "handles-app")
	run(bin, "build", "--entry", "app", "--out", executable, ".")
	bundled := run(executable)

	// Assert
	if globErr != nil || len(cache) == 0 {
		t.Fatalf("expected cached bytecode: %v, files %v", globErr, cache)
	}
	for label, got := range map[string]string{"fresh": fresh, "cached": cached, "evaluator": evaluated, "bundle": bundled} {
		if got != want {
			t.Errorf("%s run printed %q, want %q", label, got, want)
		}
	}
}
