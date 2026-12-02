package bytecode

import (
	"slices"
	"testing"
)

func TestIntLiteralMaskMatchesBuiltMask(t *testing.T) {
	cases := [][]int64{{}, {0}, {1}, {0, 2}, {7}, {3, 3}, {6, 1, 4}, {8}, {0, 9}, {12, 2}}
	for bits := 0; bits < 256; bits++ {
		var positions []int64
		for p := int64(0); p < 8; p++ {
			if bits&(1<<p) != 0 {
				positions = append(positions, p)
			}
		}
		cases = append(cases, positions)
	}
	for _, positions := range cases {
		got, want := intLiteralMask(positions), buildIntLiteralMask(positions)
		if got == nil || !slices.Equal(got, want) {
			t.Fatalf("intLiteralMask(%v) = %v, want %v", positions, got, want)
		}
		if cap(got) != len(got) && len(positions) > 0 && slices.Max(positions) < 8 {
			t.Fatalf("interned mask for %v has spare capacity", positions)
		}
	}
}

func TestIntLiteralNeverWidens(t *testing.T) {
	for target, want := range map[string]bool{
		"int": true, "": true, "string": true, "mod.Class": true, "Float": false, "decimal": false,
		"float|string": false, "list<float>": false, "T": true,
	} {
		if got := intLiteralNeverWidens(target, nil); got != want {
			t.Errorf("intLiteralNeverWidens(%q) = %v, want %v", target, got, want)
		}
	}
	if intLiteralNeverWidens("T", map[string]string{"T": "float"}) {
		t.Error("a bound type parameter must keep the conversion pass")
	}
}
