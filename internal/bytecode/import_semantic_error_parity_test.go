package bytecode_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestImportedModuleStaticErrorNamesFileOnBothBackends(t *testing.T) {
	for _, tc := range []struct{ name, donor, main, want string }{
		{"semantic top level", "module donor;\nexport func f(): int { return \"x\"; }\n",
			"import io;\nimport donor;\nio.println(donor.f());\n", ":2:31: cannot return string from f returning int"},
		{"semantic lazy", "module donor;\nexport func f(): int { return \"x\"; }\n",
			"import io;\nfunc load(): int { import donor; return donor.f(); }\nio.println(load());\n", ":2:31: cannot return string from f returning int"},
		{"compile lazy", "module donor;\nexport func f(): int { return 1; }\nfunc stray(): void { break; }\n",
			"import io;\nfunc load(): int { import donor; return donor.f(); }\nio.println(load());\n", ":3:22: break is only supported inside bytecode loops"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			donorPath := filepath.Join(dir, "donor.gb")
			if err := os.WriteFile(donorPath, []byte(tc.donor), 0o644); err != nil {
				t.Fatal(err)
			}
			want := "module donor: " + donorPath + tc.want
			evOut, vmOut, evErr, vmErr := parityModulesDirWithErrors(t, dir, tc.main)
			if evErr == nil || !strings.Contains(evErr.Error(), want) {
				t.Fatalf("evaluator error = %v, want %q", evErr, want)
			}
			if vmErr == nil || !strings.Contains(vmErr.Error(), want) {
				t.Fatalf("vm error = %v, want %q", vmErr, want)
			}
			if evOut != "" || vmOut != "" {
				t.Fatalf("program ran despite the error: eval %q, vm %q", evOut, vmOut)
			}
		})
	}
}

func TestImportedModuleStaticErrorIsCatchable(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "donor.gb"), []byte("module donor;\nexport func f(): int { return \"x\"; }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	src := "import io;\nfunc load(): int { import donor; return donor.f(); }\n" +
		"try { load(); } catch (RuntimeError e) { io.println(e.message.contains(\"donor.gb:2:31: cannot return string\")); }\n" +
		"try { load(); } catch (any e) { io.println(\"again\"); }\n"
	eval, vm := parityOutputsModulesDir(t, dir, src)
	if want := "true\nagain\n"; eval != want || vm != want {
		t.Fatalf("eval %q, vm %q", eval, vm)
	}
}
