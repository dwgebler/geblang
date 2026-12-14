package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestExtCall_DictShapedLikeAHandleStaysData(t *testing.T) {
	// Arrange
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 not available")
	}
	extension, err := filepath.Abs("../../examples/extensions/python/extension.py")
	if err != nil {
		t.Fatal(err)
	}
	bin := buildGeblangBinary(t, false)
	project := t.TempDir()
	manifest := "name: exthandle\nversion: 0.0.0\nsource: .\nextensions:\n  python_example:\n    command: [\"python3\", \"" + extension + "\"]\n    startup_timeout_ms: 10000\n"
	script := `import ext;
import io;
let conn = ext.load("python_example");
let literal = {"$ext_handle": 7, "note": "kept"};
let parsed = {"$ext_handle": "7" as int, "note": "kept"};
io.println(ext.call(conn, "echo", literal));
io.println(ext.call(conn, "echo", parsed));
ext.close(conn);
`
	writeFixtureFiles(t, project, map[string]string{"geblang.yaml": manifest, "main.gb": script})
	want := "{\"$ext_handle\": 7, \"note\": \"kept\"}\n{\"$ext_handle\": 7, \"note\": \"kept\"}\n"

	for _, args := range [][]string{{"run", "main.gb"}, {"--disable-vm", "main.gb"}} {
		// Act
		cmd := exec.Command(bin, args...)
		cmd.Dir = project
		cmd.Env = append(os.Environ(), "XDG_CACHE_HOME="+filepath.Join(t.TempDir(), "cache"))
		output, err := cmd.CombinedOutput()

		// Assert
		if err != nil || string(output) != want {
			t.Fatalf("%v: %v, output %q, want %q", args, err, output, want)
		}
	}
}
