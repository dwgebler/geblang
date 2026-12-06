package bytecode_test

import "testing"

func TestFrequenciesAndGroupByKeepFirstSeenOrderParity(t *testing.T) {
	ev, vm := parityOutputs(t, `import io;
import collections;

class Box {
    int v;
    func Box(int v) {
        this.v = v;
    }
}

class Crate extends Box {
    func Crate(int v) {
        parent(v);
    }
}

class Counter {
    func groups(list<int> xs, any odd, any even): dict<any, list<int>> {
        return xs.groupBy(func(int n): any { return n % 2 == 1 ? odd : even; });
    }
}

func counts(list<any> xs): dict<any, int> {
    return collections.frequencies(xs);
}

let early = Box(1);
let late = Box(2);
let sub = Crate(3);
io.println([late, early, early, sub].frequencies().values());
io.println(counts([sub, late, early, early]).values());
io.println([3, 4, 5].groupBy(func(int n): any { return n == 4 ? late : early; }).values());
io.println(Counter().groups([1, 2, 3], late, early).values());
io.println(collections.groupBy([1, 2], func(int n): any { return n == 1 ? sub : early; }).values());
io.println([10, 2, 2, 10, 3].frequencies());
io.println(["b", "a", "a", "c"].frequencies());
io.println(["1", 1, 1].frequencies());
io.println([10, 2, 3, 2].groupBy(func(int n): int { return n; }).keys());
`)
	want := "[1, 2, 1]\n[1, 1, 2]\n[[3, 5], [4]]\n[[1, 3], [2]]\n[[1], [2]]\n{10: 2, 2: 2, 3: 1}\n{\"b\": 1, \"a\": 2, \"c\": 1}\n{\"1\": 1, 1: 2}\n[10, 2, 3]\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestFrequenciesAndGroupByKeepFirstSeenOrderCrossModuleParity(t *testing.T) {
	ev, vm := parityModuleOutputs(t, map[string]string{
		"grouporder_home.gb": `module grouporder_home;

export class Box {
    int v;
    func Box(int v) {
        this.v = v;
    }
}

export func tally(list<any> xs): list<int> {
    return xs.frequencies().values();
}
`,
		"grouporder_twin.gb": `module grouporder_twin;

export class Box {
    int v;
    func Box(int v) {
        this.v = v;
    }
}
`,
	}, `import io;
import grouporder_home as home;
import grouporder_twin as twin;
from grouporder_home import Box;

class Local extends home.Box {
    func Local(int v) {
        parent(v);
    }
}

let first = home.Box(1);
let second = twin.Box(1);
let third = Local(1);
io.println([second, first, Box(1), first].frequencies().values());
io.println(home.tally([third, second, first, first]));
io.println([1, 2, 3].groupBy(func(int n): any { return n == 1 ? third : second; }).values());
`)
	want := "[1, 3]\n[1, 1, 2]\n[[1], [2, 3]]\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
