package main

import (
	"os/exec"
	"path/filepath"
	"testing"
)

func TestCatchByInterfaceOnEveryPath(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{
		"geblang.yaml":  "name: catchiface\nversion: 0.0.1\nsource: src\n",
		"src/ifaces.gb": "module ifaces;\nexport interface Coded { func code(): int; }\nexport interface Retryable extends Coded { func attempts(): int; }\n",
		"src/errs.gb":   "module errs;\nimport ifaces;\nexport class CodedError extends RuntimeError implements ifaces.Coded { func code(): int { return 7; } }\nexport class RetryError extends CodedError implements ifaces.Retryable { func attempts(): int { return 3; } }\n",
		"src/app.gb":    "module app;\nimport io;\nimport errs;\nimport ifaces;\nfunc classify(Error e): string {\n    try { throw e; } catch (ifaces.Retryable r) { return \"retryable ${r.attempts()}\"; } catch (ifaces.Coded c) { return \"coded ${c.code()}\"; } catch (IOError | ValueError v) { return \"union ${v.class}\"; } catch (Error o) { return \"error ${o.class}\"; }\n    return \"none\";\n}\nexport func main(list<string> args): int {\n    io.println(classify(errs.CodedError(\"a\")));\n    io.println(classify(errs.RetryError(\"b\")));\n    io.println(classify(ValueError(\"c\")));\n    io.println(classify(RuntimeError(\"d\")));\n    return 0;\n}\n",
	})
	want := "coded 7\nretryable 3\nunion ValueError\nerror RuntimeError\n"
	for _, args := range [][]string{{"-m", "app"}, {"-m", "app"}, {"--disable-vm", "-m", "app"}} {
		cmd := exec.Command(bin, args...)
		cmd.Dir = filepath.Join(dir, "src")
		if out, err := cmd.CombinedOutput(); err != nil || string(out) != want {
			t.Fatalf("%v: err %v, output %q", args, err, out)
		}
	}
	out := filepath.Join(dir, "catchiface")
	if output, err := exec.Command(bin, "build", "--entry", "app", "--out", out, dir).CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, output)
	}
	if output, err := exec.Command(out).CombinedOutput(); err != nil || string(output) != want {
		t.Fatalf("built binary: err %v, output %q", err, output)
	}
}
