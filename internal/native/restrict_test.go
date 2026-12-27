package native_test

import (
	"io"
	"regexp"
	"strings"
	"testing"

	"geblang/internal/evaluator"
	"geblang/internal/native"
	"geblang/internal/runtime"
)

func TestRestrictTableCoversEveryNativeMember(t *testing.T) {
	symbols := evaluator.NativeModuleSymbols()
	modules := native.RestrictModules()

	seen := map[string]bool{}
	for _, m := range native.RestrictMembers() {
		key := native.Key(m.Module, m.Name)
		if seen[key] {
			t.Errorf("%s is classified twice in restrictRules", key)
		}
		seen[key] = true
		if _, ok := symbols[m.Module][m.Name]; !ok {
			t.Errorf("restrictRules names %s, which does not exist", key)
		}
	}
	for module, members := range symbols {
		if !modules[module] {
			t.Errorf("native module %s has no row in restrictRules", module)
		}
		for name := range members {
			if !seen[native.Key(module, name)] {
				t.Errorf("%s.%s is not classified in restrictRules; restricted mode denies it", module, name)
			}
		}
	}
	for module := range native.NativeModuleNames {
		if !modules[module] {
			t.Errorf("native module %s has no row in restrictRules", module)
		}
	}
}

func TestInertRestrictNamesAreTypesOnly(t *testing.T) {
	e := evaluator.New(io.Discard)
	for _, m := range native.RestrictMembers() {
		value, found := e.NativeMemberValue(m.Module, m.Name)
		_, isInterface := value.(*runtime.Interface)
		if m.Inert && found && !isInterface {
			t.Errorf("%s.%s is marked inert but can be called", m.Module, m.Name)
		}
	}
}

// These natives never reach the tables the policy rewrites, so none of them may need a group.
func TestNativesHandledOutsideTheTablesNeedNoGrant(t *testing.T) {
	outside := map[string]bool{}
	for _, key := range native.ConversionKeys() {
		outside[key] = true
	}
	inline := map[string]bool{"collections": true, "reflect": true, "async": true, "errors": true}
	always := map[string]bool{"io.print": true, "io.println": true, "io.stdoutWrite": true, "sys.exit": true}

	checked := 0
	for _, m := range native.RestrictMembers() {
		key := native.Key(m.Module, m.Name)
		if !outside[key] && !inline[m.Module] && !always[key] {
			continue
		}
		checked++
		if m.Need != 0 {
			t.Errorf("%s is dispatched without the policy tables and must not need a group", key)
		}
	}
	if checked < len(outside)+len(always) {
		t.Fatalf("only %d natives checked", checked)
	}
}

func TestRestrictionRejectsUnknownNames(t *testing.T) {
	for _, preset := range []string{"", "Pure", "none", "off"} {
		if _, err := native.NewRestriction(preset, nil); err == nil {
			t.Errorf("preset %q was accepted", preset)
		}
	}
	for _, group := range []string{"", "tasks", "ffi", "all", "FS"} {
		if _, err := native.NewRestriction("pure", []string{group}); err == nil {
			t.Errorf("group %q was accepted", group)
		}
	}
}

func TestRestrictionDecisions(t *testing.T) {
	cases := []struct {
		grants  string
		member  string
		allowed bool
	}{
		{"", "math.abs", true},
		{"", "io.println", true},
		{"", "io.readText", false},
		{"", "sys.getenv", false},
		{"", "nosuch.member", false},
		{"", "math.nosuch", false},
		{"env", "sys.getenv", true},
		{"env", "sys.hostname", false},
		{"fs", "io.readText", true},
		{"fs", "db.connect", false},
		{"net", "db.connect", false},
		{"fs net", "db.connect", true},
		{"stdin", "io.stdinReadLine", true},
		{"stdin", "io.open", false},
		{"stdin", "io.redirectStdin", false},
		{"stdin fs", "io.open", true},
		{"fs stdin", "cli.prompt", true},
		{"fs", "io.stdin", true},
		{"env host-info net process", "io.stdin", false},
		{"env host-info fs net process stdin", "ffinative.dlopen", false},
		{"env host-info fs net process stdin", "browser.launch", false},
		{"env host-info fs net process stdin", "onnx.session", false},
		{"env host-info fs net process stdin", "process.setuid", false},
		{"env host-info fs net process stdin", "test.patch", false},
	}
	for _, c := range cases {
		policy, err := native.NewRestriction("pure", strings.Fields(c.grants))
		if err != nil {
			t.Fatal(err)
		}
		module, name, _ := strings.Cut(c.member, ".")
		err = policy.CheckMember(module, name)
		if (err == nil) != c.allowed {
			t.Errorf("%s with grants %q: allowed=%v, want %v", c.member, c.grants, err == nil, c.allowed)
		}
		if err != nil && err.Error() != c.member+" is not available in restricted mode (pure)" {
			t.Errorf("unexpected message %q", err)
		}
	}
}

// A native object's methods are not checked, so whatever returns one must need at least what the object's class needs.
func TestNativesReturningHostObjectsNeedTheSameGroups(t *testing.T) {
	needs := map[string]native.RestrictGroup{}
	for _, m := range native.RestrictMembers() {
		needs[native.Key(m.Module, m.Name)] = m.Need
	}
	typeName := regexp.MustCompile(`\b([a-z_]\w*\.)?[A-Z]\w*`)

	checked := 0
	for _, m := range native.RestrictMembers() {
		doc, _ := native.StdlibModuleDoc(m.Module)
		for _, result := range doc.Functions[m.Name].SignatureResults() {
			for _, name := range typeName.FindAllString(result, -1) {
				key := name
				if !strings.Contains(name, ".") {
					key = native.Key(m.Module, name)
				}
				need, classified := needs[key]
				if !classified {
					continue
				}
				checked++
				if missing := need &^ m.Need; missing != 0 {
					t.Errorf("%s.%s returns %s but needs fewer groups than it", m.Module, m.Name, key)
				}
			}
		}
	}
	if checked < 30 {
		t.Fatalf("only %d object results checked", checked)
	}
}
