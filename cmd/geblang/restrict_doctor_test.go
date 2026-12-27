package main

import (
	"os/exec"
	"strings"
	"testing"
)

func TestDoctorReportsRestrictedMode(t *testing.T) {
	isolatedBytecodeCache(t)
	const permissions = "name: app\npermissions:\n  processControl: true\n"
	cases := []struct {
		name, manifest string
		env            []string
		want, absent   string
	}{
		{"off", permissions, nil, "permissions: processControl", "restricted mode"},
		{"manifest", permissions + "restrict:\n  preset: pure\n", nil, "restricted mode: pure (from ", "permissions: "},
		{"limits", "name: app\nrestrict: {preset: pure, limits: {memory: 128M, time: 5s}}\n", nil, "\nlimits: time 5s, memory 128M\n", "permissions: "},
		{"environment", permissions, []string{"GEBLANG_RESTRICT=pure"}, "restricted mode: pure (from GEBLANG_RESTRICT)", "permissions: "},
		{"unknown preset", permissions, []string{"GEBLANG_RESTRICT=x"}, "restricted mode: error: GEBLANG_RESTRICT: unknown restrict preset", "restricted mode: pure"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := writeProject(t, map[string]string{"geblang.yaml": c.manifest})

			out, _ := runCLI(t, dir, c.env, "doctor")

			if !strings.Contains(out, c.want) || strings.Contains(out, c.absent) {
				t.Fatalf("want %q and not %q in:\n%s", c.want, c.absent, out)
			}
		})
	}
}

func TestBashCompletionOffersRestrictFlags(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash is not installed")
	}
	complete := func(words string, index string) string {
		script := bashCompletionScript() + "\nCOMP_WORDS=(" + words + ")\nCOMP_CWORD=" + index + "\n_geblang_complete\necho \"${COMPREPLY[*]}\"\n"
		out, err := exec.Command(bash, "-c", script).CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		return strings.TrimSpace(string(out))
	}

	flags := complete("geblang run --", "2")
	checkFlags := complete("geblang check --", "2")
	presets := complete("geblang run --restrict ''", "3")
	groups := complete("geblang --restrict pure --grant ''", "4")
	filtered := complete("geblang test --restrict pure --grant n", "5")

	if flags != "--restrict --grant --max-time --max-cpu --max-memory --max-output --max-tasks --max-depth --max-value" || checkFlags != "--restrict --grant" || presets != "pure" || groups != "env fs host-info net process stdin" || filtered != "net" {
		t.Fatalf("flags %q, presets %q, groups %q, filtered %q", flags, presets, groups, filtered)
	}
}
