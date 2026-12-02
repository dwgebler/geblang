package evaluator

import (
	"math/big"
	"reflect"
	"testing"

	"geblang/internal/runtime"
)

func TestDBArgBindsExactDecimalText(t *testing.T) {
	rat := func(text string) *big.Rat {
		r, ok := new(big.Rat).SetString(text)
		if !ok {
			t.Fatalf("bad rat %q", text)
		}
		return r
	}
	cases := map[string]string{
		"0.123456789012345678":    "0.123456789012345678",
		"-12.5":                   "-12.5",
		"42":                      "42",
		"1/1024":                  "0.0009765625",
		"1/3":                     "0.33333333333333333333",
		"-2/3":                    "-0.66666666666666666667",
		"123456789012345678.0001": "123456789012345678.0001",
	}
	for in, want := range cases {
		got, err := dbArg(runtime.Decimal{Value: rat(in)})
		if err != nil || got != want {
			t.Errorf("%s: got %#v, %v; want %q", in, got, err, want)
		}
	}
	list := &runtime.List{Elements: []runtime.Value{runtime.Decimal{Value: rat("0.000000000001")}, runtime.Decimal{Value: rat("7")}}}
	got, err := dbArgFor("pgx", list)
	if err != nil || !reflect.DeepEqual(got, []string{"0.000000000001", "7"}) {
		t.Errorf("array: got %#v, %v", got, err)
	}
}
