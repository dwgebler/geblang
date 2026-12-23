package main

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const gateProbeTest = `import io;
import onnx;
import test;

class GateProbeTest extends test.Test {
    @test
    func reportsTheGate(): void {
        try {
            onnx.session("/no/such/model.onnx");
            io.println("@@NAME@@ opened");
        } catch (PermissionError e) {
            io.println("@@NAME@@ GATE-CLOSED");
        } catch (Error e) {
            io.println("@@NAME@@ GATE-OPEN");
        }
        this.assertTrue(true);
    }
}
`

func TestTest_ManifestGrantOfOneFile_DoesNotReachTheNextFile(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	writePermFile(t, filepath.Join(dir, "granted", "geblang.yaml"), "name: granted\npermissions:\n  onnx: true\n")
	first := filepath.Join(dir, "granted", "first_test.gb")
	second := filepath.Join(dir, "plain", "second_test.gb")
	writePermFile(t, first, strings.ReplaceAll(gateProbeTest, "@@NAME@@", "first"))
	writePermFile(t, second, strings.ReplaceAll(gateProbeTest, "@@NAME@@", "second"))

	for _, runtimeFlag := range []string{"--runtime=vm", "--runtime=evaluator"} {
		for _, jobs := range []string{"1", "2"} {
			for label, launch := range map[string]string{"manifest only": "", "launch flag": "--allow-onnx"} {
				t.Run(runtimeFlag+"/jobs="+jobs+"/"+label, func(t *testing.T) {
					args := []string{"test", runtimeFlag, "--jobs", jobs}
					if launch != "" {
						args = append(args, launch)
					}

					out, err := exec.Command(bin, append(args, first, second)...).CombinedOutput()

					wantSecond := "second GATE-CLOSED"
					if launch != "" {
						wantSecond = "second GATE-OPEN"
					}
					if err != nil || !strings.Contains(string(out), "first GATE-OPEN") || !strings.Contains(string(out), wantSecond) {
						t.Fatalf("%v: %v\n%s", args, err, out)
					}
				})
			}
		}
	}
}
