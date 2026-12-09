package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/creack/pty"
)

func TestCliIsTerminal_ReportsEachStreamSeparately(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	script := filepath.Join(dir, "term.gb")
	src := `import io;
import cli;
io.stderrWrite("stdout=${cli.isTerminal("stdout")} stderr=${cli.isTerminal()} stdin=${cli.isTerminal("stdin")}");
`
	if err := os.WriteFile(script, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	master, tty, err := pty.Open()
	if err != nil {
		t.Skipf("no pty available: %v", err)
	}
	defer master.Close()
	defer tty.Close()
	devNull, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer devNull.Close()

	cases := []struct {
		name          string
		stdin, stdout *os.File
		want          string
	}{
		{"stdout on a terminal", devNull, tty, "stdout=true stderr=false stdin=false"},
		{"stdin on a terminal", tty, nil, "stdout=false stderr=false stdin=true"},
	}
	for _, c := range cases {
		for _, mode := range [][]string{{"run", script}, {"run", "--disable-vm", script}} {
			cmd := exec.Command(bin, mode...)
			var stderr bytes.Buffer
			cmd.Stdin, cmd.Stderr = c.stdin, &stderr
			if c.stdout != nil {
				cmd.Stdout = c.stdout
			}

			err := cmd.Run()

			if err != nil || stderr.String() != c.want {
				t.Fatalf("%s %v: %v, got %q, want %q", c.name, mode, err, stderr.String(), c.want)
			}
		}
	}
}
