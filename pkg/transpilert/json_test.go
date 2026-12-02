package transpilert

import (
	"math/big"
	"testing"
)

func TestJSONStringifyKeepsInsertionOrderNoSpaces(t *testing.T) {
	d := NewOrderedDict[string, any]()
	d.Set("b", int64(2))
	d.Set("a", int64(1))
	if got := JSONStringify(d); got != `{"b":2,"a":1}` {
		t.Errorf("JSONStringify = %q", got)
	}
}

func TestJSONStringifyOptions(t *testing.T) {
	d := NewOrderedDict[string, any]()
	d.Set("b", NewList([]any{int64(1)}))
	d.Set("a", NewOrderedDict[string, any]())
	sortOpts := NewOrderedDict[string, bool]()
	sortOpts.Set("sortKeys", true)
	if got := JSONStringify(d, sortOpts); got != `{"a":{},"b":[1]}` {
		t.Errorf("sortKeys = %q", got)
	}
	indentOpts := NewOrderedDict[string, int64]()
	indentOpts.Set("indent", 2)
	if got := JSONStringify(d, indentOpts); got != "{\n  \"b\": [\n    1\n  ],\n  \"a\": {}\n}" {
		t.Errorf("indent = %q", got)
	}
	bad := NewOrderedDict[string, int64]()
	bad.Set("indent", 17)
	defer func() {
		if recover() == nil {
			t.Error("indent 17 must panic")
		}
	}()
	JSONStringify(d, bad)
}

func TestJSONStringifyScalars(t *testing.T) {
	cases := []struct {
		v    any
		want string
	}{
		{int64(42), "42"},
		{true, "true"},
		{nil, "null"},
		{"a\"b\n", `"a\"b\n"`},
		{NewList([]int64{1, 2}), "[1,2]"},
		{big.NewRat(7, 2), "3.5"},
		{[]byte("abc"), `"YWJj"`},
	}
	for _, c := range cases {
		if got := JSONStringify(c.v); got != c.want {
			t.Errorf("JSONStringify(%v) = %q, want %q", c.v, got, c.want)
		}
	}
}

func TestJSONParseClassifiesNumbers(t *testing.T) {
	if v := JSONParse("42"); v != int64(42) {
		t.Errorf("parse 42 = %T %v", v, v)
	}
	if v := JSONParse("3.5"); JSONStringify(v) != "3.5" {
		t.Errorf("parse 3.5 round trip = %q", JSONStringify(v))
	}
}

func TestJSONParseObjectPreservesInsertionOrder(t *testing.T) {
	v := JSONParse(`{"z": 1, "a": 2}`)
	d, ok := v.(*OrderedDict[string, any])
	if !ok {
		t.Fatalf("parse object type = %T", v)
	}
	if keys := d.Keys(); keys[0] != "z" || keys[1] != "a" {
		t.Errorf("keys = %v, want insertion order [z a]", keys)
	}
}

func TestJSONValidate(t *testing.T) {
	if !JSONValidate(`{"a":1}`) {
		t.Error("valid JSON reported invalid")
	}
	if JSONValidate("{bad") {
		t.Error("invalid JSON reported valid")
	}
}
