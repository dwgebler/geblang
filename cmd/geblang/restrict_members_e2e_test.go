package main

import (
	"fmt"
	"sort"
	"strings"
	"testing"

	"geblang/internal/evaluator"
	"geblang/internal/native"
)

type nativeMember struct{ module, name string }

func allNativeMembers() []nativeMember {
	var out []nativeMember
	for module, names := range evaluator.NativeModuleSymbols() {
		for name := range names {
			out = append(out, nativeMember{module, name})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].module+"."+out[i].name < out[j].module+"."+out[j].name
	})
	return out
}

const restrictProbeHeader = `import io;
func probe(string label, callable body): void {
    try { body(); io.println(label + " returned"); }
    catch (PermissionError e) { io.println(label + " denied: " + e.message); }
    catch (Error e) { io.println(label + " failed"); }
}
`

func TestRestrictedModeDeniesEveryDeniedMember(t *testing.T) {
	isolatedBytecodeCache(t)
	policy, err := native.NewRestriction("pure", nil)
	if err != nil {
		t.Fatal(err)
	}
	var program, want strings.Builder
	program.WriteString(restrictProbeHeader)
	add := func(label, body, message string) {
		fmt.Fprintf(&program, "probe(%q, func(): void { %s });\n", label, body)
		fmt.Fprintf(&want, "%s denied: %s\n", label, message)
	}
	members := 0
	imported := map[string]bool{}
	for _, m := range allNativeMembers() {
		denied := policy.CheckMember(m.module, m.name)
		if denied == nil {
			continue
		}
		members++
		key := m.module + "." + m.name
		if whole := policy.CheckModule(m.module); whole != nil {
			if !imported[m.module] {
				imported[m.module] = true
				add(m.module+" import", "import "+m.module+" as m;", whole.Error())
			}
			add(key+" from-import", "from "+m.module+" import "+m.name+" as f;", whole.Error())
			continue
		}
		add(key+" call", "any a = 1; import "+m.module+" as m; m."+m.name+"("+anyArguments(m)+");", denied.Error())
		add(key+" value", "import "+m.module+" as m; let f = m."+m.name+"; f();", denied.Error())
		add(key+" from-import", "from "+m.module+" import "+m.name+" as f; f();", denied.Error())
	}
	if members < 300 {
		t.Fatalf("only %d denied members found", members)
	}
	dir := writeProject(t, map[string]string{"main.gb": program.String()})

	vm, vmCode := runCLI(t, dir, nil, "run", "--vm-strict", "--restrict", "pure", "main.gb")
	eval, evalCode := runCLI(t, dir, nil, "run", "--disable-vm", "--restrict", "pure", "main.gb")

	if vm != want.String() || vmCode != 0 {
		t.Fatalf("VM (exit %d): %s", vmCode, firstDifference(vm, want.String()))
	}
	if eval != want.String() || evalCode != 0 {
		t.Fatalf("evaluator (exit %d): %s", evalCode, firstDifference(eval, want.String()))
	}
}

func TestRestrictedModeKeepsEveryAllowedMember(t *testing.T) {
	isolatedBytecodeCache(t)
	policy, err := native.NewRestriction("pure", nil)
	if err != nil {
		t.Fatal(err)
	}
	byModule := map[string][]string{}
	for _, m := range allNativeMembers() {
		// sys.exit ends the program; TestRestrictedExit covers it.
		if m == (nativeMember{"sys", "exit"}) || policy.CheckMember(m.module, m.name) != nil || native.IsObjectType(m.module, m.name) {
			continue
		}
		byModule[m.module] = append(byModule[m.module], m.name)
	}
	if len(byModule) < 50 {
		t.Fatalf("only %d modules with allowed members", len(byModule))
	}
	for module, names := range byModule {
		var program strings.Builder
		program.WriteString(restrictProbeHeader)
		for _, name := range names {
			fmt.Fprintf(&program, "probe(%q, func(): void { import %s as m; let f = m.%s; f(); });\n", module+"."+name, module, name)
		}
		dir := writeProject(t, map[string]string{"main.gb": program.String()})
		for _, flag := range []string{"--vm-strict", "--disable-vm"} {
			restricted, code := runCLI(t, dir, nil, "run", flag, "--restrict", "pure", "main.gb")
			if code != 0 || strings.Contains(restricted, "denied: ") {
				t.Errorf("%s %s: an allowed member is denied (exit %d):\n%s", flag, module, code, restricted)
			}
		}
	}
}

func TestRestrictedExit(t *testing.T) {
	isolatedBytecodeCache(t)
	dir := writeProject(t, map[string]string{"main.gb": "import sys;\nsys.exit(7);\n"})

	_, vm := runCLI(t, dir, nil, "run", "--vm-strict", "--restrict", "pure", "main.gb")
	_, eval := runCLI(t, dir, nil, "run", "--disable-vm", "--restrict", "pure", "main.gb")

	if vm != 7 || eval != 7 {
		t.Fatalf("exit codes: VM %d, evaluator %d, want 7", vm, eval)
	}
}

// anyArguments is the shortest argument list the compiler accepts for m.
func anyArguments(m nativeMember) string {
	for argc := 0; argc < 10; argc++ {
		if fits, known := native.NativeArityFits(m.module, m.name, argc); fits || !known {
			return strings.TrimSuffix(strings.Repeat("a, ", argc), ", ")
		}
	}
	return ""
}

func firstDifference(got, want string) string {
	g, w := strings.Split(got, "\n"), strings.Split(want, "\n")
	for i := range w {
		if i >= len(g) || g[i] != w[i] {
			line := "<end of output>"
			if i < len(g) {
				line = g[i]
			}
			return fmt.Sprintf("line %d: got %q, want %q", i+1, line, w[i])
		}
	}
	return fmt.Sprintf("%d extra lines", len(g)-len(w))
}
