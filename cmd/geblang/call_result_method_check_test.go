package main

import (
	"os/exec"
	"strings"
	"testing"
)

const callResultLib = `module lib;
export class P { func name(): string { return "p"; } }
export class S extends P { func own(): int { return 7; } }
export func pick(): P { return S(); }
export func make(): P { return P(); }
export func names(): list<string> { return ["a"]; }
`

func TestRun_SubclassMethodOnADeclaredParentResult_RunsEveryWay(t *testing.T) {
	// Arrange
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	writeCheckFiles(t, dir, map[string]string{
		"lib.gb": callResultLib,
		"app.gb": "import io;\nimport lib;\nlet held = lib.pick();\nio.println(lib.pick().own() + held.own());\n",
	})

	// The second VM run loads the cached bytecode.
	for _, args := range [][]string{{"--disable-vm", "app.gb"}, {"app.gb"}, {"app.gb"}} {
		// Act
		cmd := exec.Command(bin, args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()

		// Assert
		if err != nil || string(out) != "14\n" {
			t.Fatalf("%v: err %v, output %q", args, err, out)
		}
	}
}

func TestRun_UnknownMethodOnACertainCallResult_RejectedOnBothRuntimes(t *testing.T) {
	cases := map[string][2]string{
		"built-in result":    {"lib.names().size();", "list has no method size"},
		"constructed result": {"lib.make().own();", "lib.P has no method own"},
	}
	bin := buildGeblangBinary(t, false)
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			// Arrange
			dir := t.TempDir()
			writeCheckFiles(t, dir, map[string]string{
				"lib.gb": callResultLib,
				"app.gb": "import io;\nimport lib;\nio.println(\"started\");\n" + c[0] + "\n",
			})

			for _, args := range [][]string{{"--disable-vm", "app.gb"}, {"app.gb"}, {"app.gb"}, {"check", "app.gb"}} {
				// Act
				cmd := exec.Command(bin, args...)
				cmd.Dir = dir
				out, err := cmd.CombinedOutput()

				// Assert
				if err == nil || !strings.Contains(string(out), c[1]) || strings.Contains(string(out), "started") {
					t.Fatalf("%v: err %v, output %q", args, err, out)
				}
			}
		})
	}
}
