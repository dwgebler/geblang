package native

import (
	"reflect"
	"testing"

	"geblang/internal/runtime"
)

func TestSplitSignatureKeyKeepsGenericArguments(t *testing.T) {
	got := SplitSignatureKey("string,list<any>,dict<string,any>")
	want := []string{"string", "list<any>", "dict<string,any>"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
	if got := SplitSignatureKey("func(int, string): bool,dict"); len(got) != 2 {
		t.Fatalf("function type split: %q", got)
	}
	if got := SplitSignatureKey(""); got != nil {
		t.Fatalf("empty key: %q", got)
	}
}

func TestDeclaredDictTypeRejectsUnionsAndOtherTypes(t *testing.T) {
	for typ, want := range map[string]bool{
		"dict":                      true,
		"dict<string, any>":         true,
		"?dict<string,any>":         true,
		"any":                       false,
		"list<any>":                 false,
		"dict<string, any> | null":  false,
		"(dict<string,any> | list)": false,
		"dictionary":                false,
	} {
		if got := isDeclaredDictType(typ); got != want {
			t.Errorf("isDeclaredDictType(%q) = %v, want %v", typ, got, want)
		}
	}
}

func TestMagicCallHookArgsShapes(t *testing.T) {
	one := runtime.SmallInt{Value: 1}
	listForm := []string{"string", "list<any>"}
	namedForm := []string{"string", "dict<string,any>"}
	bothForm := []string{"string", "list<any>", "dict<string,any>"}
	loose := []string{"string", "any"}
	cases := []struct {
		label     string
		overloads [][]string
		names     []string
		wantLen   int
		wantErr   bool
	}{
		{"positional to list", [][]string{listForm, bothForm}, []string{""}, 2, false},
		{"positional to both only", [][]string{bothForm}, []string{""}, 3, false},
		{"positional to named only keeps list", [][]string{namedForm}, []string{""}, 2, false},
		{"named to named", [][]string{listForm, namedForm, bothForm}, []string{"a"}, 2, false},
		{"named to both", [][]string{bothForm}, []string{"a"}, 3, false},
		{"mixed to both", [][]string{namedForm, bothForm}, []string{"", "a"}, 3, false},
		{"mixed without both", [][]string{listForm, namedForm}, []string{"", "a"}, 0, true},
		{"loose rejects named", [][]string{loose}, []string{"a"}, 0, true},
		{"duplicate name", [][]string{namedForm}, []string{"a", "a"}, 0, true},
	}
	for _, tc := range cases {
		args := make([]runtime.Value, len(tc.names))
		for i := range args {
			args[i] = one
		}
		got, err := MagicCallHookArgs("C", "m", "__call", tc.overloads, args, tc.names)
		if tc.wantErr {
			if err == nil {
				t.Errorf("%s: want error, got %v", tc.label, got)
			}
			continue
		}
		if err != nil || len(got) != tc.wantLen {
			t.Errorf("%s: got %v (%v), want %d values", tc.label, got, err, tc.wantLen)
		}
	}
}
