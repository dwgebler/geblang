package main

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestInterfaceMethods_IncompleteImplementerIsRejectedBeforeRunning(t *testing.T) {
	// Arrange
	bin := buildGeblangBinary(t, false)
	dir := writeTestCorpus(t, map[string]string{
		"contracts.gb": "export interface Task { func run(int times): void; }\n",
		"worker.gb":    "import contracts;\nexport class Worker implements contracts.Task { }\n",
		"native.gb":    "import io;\nimport log;\nclass A implements log.LogInterface { }\nio.println(\"ran\");\n",
		"imported.gb":  "import io;\nimport worker;\nio.println(worker.Worker() != null);\n",
	})
	wants := map[string]string{
		"native.gb":   "3:7: class A implements LogInterface but is missing compatible method handle(level,message,fields)",
		"imported.gb": "class Worker implements Task but is missing compatible method run(int):void",
	}

	for script, want := range wants {
		// The second VM run would load a cached chunk if the first had stored one.
		for _, args := range [][]string{{"run"}, {"run"}, {"run", "--disable-vm"}, {"check"}} {
			// Act
			out, err := exec.Command(bin, append(args, filepath.Join(dir, script))...).CombinedOutput()

			// Assert
			text := strings.ReplaceAll(string(out), "error[type]: ", "")
			if err == nil || !strings.Contains(text, want) || strings.Contains(text, "ran\n") {
				t.Errorf("%v %s: err=%v output %q", args, script, err, out)
			}
		}
	}
}
