package main

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestSameNamedClass_RunsTheSameInEveryLane(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	files := map[string]string{
		"app/geblang.yaml":  "name: app\nsource: src\n",
		"app/src/one.gb":    "module one;\nexport class Base { func inherited(string key): string { return \"base \" + key; } }\nexport class Request extends Base { string name = \"one\"; func query(string key): string { return \"one \" + key; } }\n",
		"app/src/two.gb":    "module two;\nexport class Request { int name = 2; func query(): int { return 2; } }\n",
		"app/src/facade.gb": "module facade;\nimport one;\nexport type Request = one.Request;\n",
		"app/src/user.gb":   "module user;\nimport facade;\nimport two;\nexport func use(facade.Request r): string { string n = r.name; return r.query(\"a\") + n + r.inherited(\"b\") + \"${two.Request().query()}\"; }\n",
		"app/src/main.gb":   "module main;\nimport io;\nimport facade;\nimport two;\nimport user;\nclass Sub extends facade.Request { func go(): string { return this.query(\"c\") + this.inherited(\"d\"); } }\nexport func main(): void { io.println(user.use(Sub()) + Sub().go() + \"${two.Request().query()}\"); }\n",
	}
	valid := filepath.Join(writeProject(t, files), "app")
	files["app/src/main.gb"] = "module main;\nimport facade;\nimport two;\nexport func main(): void { facade.Request r = facade.Request(); r.query(); two.Request().query(); }\n"
	wrong := filepath.Join(writeProject(t, files), "app")

	for lane, got := range laneOutputs(t, bin, valid) {
		if want := "one aonebase b2one cbase d2\n"; got != want {
			t.Errorf("%s: got %q, want %q", lane, got, want)
		}
	}
	for lane, got := range laneOutputs(t, bin, wrong) {
		if want := "no matching overload for one.Request.query: got ()"; !strings.Contains(got, want) {
			t.Errorf("%s: got %q, want the error %q", lane, got, want)
		}
	}
}
