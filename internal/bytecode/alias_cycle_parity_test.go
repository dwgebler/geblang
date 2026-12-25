package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"

	"geblang/internal/check"
	"geblang/internal/modules"
)

func TestParitySelfReferringAliasIsRejected(t *testing.T) {
	cases := map[string]string{
		"list":        "type L = list<L>;\nL x = [];\n",
		"unused":      "type L = list<L>;\n",
		"union":       "type J = int | list<J>;\nJ x = 1;\n",
		"signature":   "type F = func(F): int;\nfunc f(F x): void {}\n",
		"mutual":      "type A = list<B>;\ntype B = dict<string, A>;\nA x = [];\n",
		"letter case": "type node = list<Node>;\nclass Node {}\nnode x = [Node()];\n",
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			if problem := cycleMismatch(t, nil, src, "refers to itself"); problem != "" {
				t.Fatal(problem)
			}
		})
	}
}

func TestParityAliasesThatEndAreAccepted(t *testing.T) {
	src := "import io;\nclass Node { int v = 3; }\ntype node = Node;\ntype Outer = dict<string, Inner>;\ntype Inner = list<node>;\nOuter x = {\"a\": [Node()]};\nio.println(x[\"a\"][0].v);\n"
	eval, vm := parityOutputs(t, src)
	if vm != "3\n" || eval != vm {
		t.Fatalf("vm %q, evaluator %q; want 3", vm, eval)
	}
}

func TestCheckFinishesForAnImportedSelfReferringAlias(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "rmod.gb"), []byte("module rmod;\nexport type J = int | list<J>;\nexport func f(J x): void {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	opts := check.Options{Resolver: modules.NewResolver([]string{dir}), CrossModule: true}
	finished := false

	withinDeadline(t, func() {
		check.Source(filepath.Join(dir, "main.gb"), "import rmod;\nrmod.f(1);\n", opts)
		finished = true
	})

	if !finished {
		t.Fatal("check stopped early")
	}
}
