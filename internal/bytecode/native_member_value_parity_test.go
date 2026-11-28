package bytecode_test

import (
	"path/filepath"
	"testing"
)

func TestParityNativeModuleMembersAsValues(t *testing.T) {
	dir, err := filepath.Abs("../../tests/imports")
	if err != nil {
		t.Fatal(err)
	}
	ev, vm := parityOutputsModulesDir(t, dir, `import io;
import math;
import sys;
import http;
import collections;
import native_member_values_donor as donor;
from collections import groupBy;
from http import Request;
let round = math.round;
let say = io.println;
say([round(value: 2.5), "${typeof(sys.onSignal)}", "${typeof(http.Response)}", "${typeof(Request)}"]);
say([groupBy([1, 2, 3], (int x) => x % 2), collections.groupBy(values: [4], selector: (int x) => x)]);
say([donor.rounder(7.6), donor.roundNamed(math.round), donor.callWith(math.sqrt, 9.0)]);
import reflect;
let viaReflect = reflect.function("collections.groupBy");
say([viaReflect(values: [1, 2], selector: (int x) => x > 1), reflect.function("io.println") == null, reflect.function("math.nope") == null]);
try {
    round(nope: 1.5);
} catch (Error e) {
    say(e.message);
}
`)
	want := "[3, \"func\", \"Response\", \"Request\"]\n[{0: [2], 1: [1, 3]}, {4: [4]}]\n[8, 3, 3]\n[{false: [1], true: [2]}, false, true]\nround has no parameter nope\n"
	if ev != want || vm != want {
		t.Fatalf("native member values:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}

func TestParityNativeMemberValueSpreadAndDefer(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import math;
let p = io.println;
let r = math.round;
func t1(): void { defer p(...{"a": 1}); }
func t2(): void { defer p(...["spread ok"]); }
func t3(): void { defer p(value: "named ok"); }
func t4(): void { defer r(nope: 1.5); }
func t5(): void { defer p(...5); }
func t6(): void { p(...{"a": 1}); }
func t7(): void { p(r(...[2.5])); }
for (fn in [t1, t2, t3, t4, t5, t6, t7]) {
    try { fn(); } catch (Error e) { let top = e.stackTrace().first(); io.println("${typeof(e)}: ${e.message} @${top.function()}:${top.line()}"); }
}
`)
	want := "RuntimeError: spread argument must be a list @t1:5\nspread ok\nnamed ok\nRuntimeError: round has no parameter nope @t4:8\nRuntimeError: spread argument must be a list or dict @t5:9\nRuntimeError: spread argument must be a list @t6:10\n3\n"
	if ev != want || vm != want {
		t.Fatalf("native value spread/defer:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}
