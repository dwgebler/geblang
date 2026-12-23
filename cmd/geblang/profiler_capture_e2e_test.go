package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestProfilerCapture_CachedRunAndBuiltBinary_RecordCalls(t *testing.T) {
	// Arrange
	bin := buildGeblangBinary(t, false)
	project := t.TempDir()
	cacheHome := filepath.Join(project, "cache")
	cacheEnv := append(os.Environ(), "XDG_CACHE_HOME="+cacheHome)
	files := map[string]string{
		"geblang.yaml": "name: app\nversion: 0.0.0\n",
		"recorder.gb": `module recorder;
import db;
export func add(any conn, int id): void {
    db.exec(conn, "insert into t (id) values (?)", id);
}
`,
		"app.gb": `module app;
import db;
import http;
import io;
import profiler;
import recorder;
import time;
export func main(): int {
    let conn = db.open("sqlite", ":memory:");
    db.exec(conn, "create table t (id integer)");
    let server = http.listen("127.0.0.1:0", func(dict<string, any> req): dict<string, any> {
        return {"status": 202, "body": "ok"};
    });
    let before = time.monotonicNs();
    profiler.beginCapture();
    let depths = [profiler.captureDepth()];
    recorder.add(conn, 1);
    http.get("http://" + http.serverAddr(server) + "/");
    profiler.beginCapture({"db": false});
    depths.push(profiler.captureDepth());
    recorder.add(conn, 2);
    let inner = profiler.endCapture();
    let rows = db.query(conn, "select id from t");
    let events = profiler.endCapture();
    depths.push(profiler.captureDepth());
    let after = time.monotonicNs();
    http.shutdown(server);
    let ordered = before <= events[0]["startNs"] && events[0]["startNs"] < events[1]["startNs"] && events[1]["startNs"] < events[2]["startNs"] && events[2]["startNs"] <= after;
    io.println("depths ${depths} ordered ${ordered}");
    for (ev in events) {
        io.println("${ev["kind"]} ${ev["sql"] ?? ev["method"]} ${ev["params"] ?? ""} ${ev["rows"] ?? ev["status"]}");
    }
    io.println("inner ${inner.length()} rows ${rows.length()}");
    try {
        profiler.endCapture();
    } catch (RuntimeError e) {
        io.println("no capture");
    }
    return 0;
}
`,
		"runner.gb": `import app;
app.main();
`,
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(project, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want := "depths [1, 2, 0] ordered true\ndb insert into t (id) values (?) [1] 1\nhttp GET  202\ndb select id from t [] 2\ninner 0 rows 2\nno capture\n"

	// Act + Assert: the second source run loads cached bytecode.
	for run := 0; run < 2; run++ {
		cmd := exec.Command(bin, "run", "runner.gb")
		cmd.Dir = project
		cmd.Env = cacheEnv
		output, err := cmd.CombinedOutput()
		if err != nil || string(output) != want {
			t.Fatalf("source run %d: %v, output %q", run+1, err, output)
		}
	}
	cache, err := filepath.Glob(filepath.Join(cacheHome, "geblang", "bytecode", "*", "*.gbc"))
	if err != nil || len(cache) == 0 {
		t.Fatalf("expected cached bytecode: %v, files %v", err, cache)
	}
	executable := filepath.Join(project, "capture-app")
	build := exec.Command(bin, "build", "--entry", "app", "--out", executable, ".")
	build.Dir = project
	build.Env = cacheEnv
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build app: %v\n%s", err, output)
	}
	launch := exec.Command(executable)
	launch.Dir = t.TempDir()
	launch.Env = cacheEnv
	output, err := launch.CombinedOutput()
	if err != nil || string(output) != want {
		t.Fatalf("built app: %v, output %q", err, output)
	}
}
