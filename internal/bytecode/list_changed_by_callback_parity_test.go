package bytecode_test

import (
	"fmt"
	"testing"
)

const listChangedByCallbackPrelude = `
import async;
import collections;
import io;

list<any> left = [];
list<any> right = [];
bool armed = false;

func change(): void {
    %s
}

func now(): void {
    if (!armed) { return; }
    armed = false;
    %s
}

class Rank {
    int value;
    func Rank(int value) { this.value = value; }
    func __lt(Rank o): bool { now(); return this.value < o.value; }
    func __gt(Rank o): bool { now(); return this.value > o.value; }
}

class Match {
    int value;
    func Match(int value) { this.value = value; }
    func __eq(any o): bool { now(); return o instanceof Match && (o as Match).value == this.value; }
}

func num(any x): int { now(); return x instanceof Rank ? (x as Rank).value : (x as Match).value; }
func low(any x): bool { return num(x) < 4; }
func shown(any x): string {
    if (x instanceof list) { return "[" + (x as list<any>).map(func(any y): string { return shown(y); }).join(" ") + "]"; }
    if (x instanceof Rank || x instanceof Match) { return "${num(x)}"; }
    return "${x}";
}
func run(string name, callable f): void {
    left = [Rank(i) for i in 0..5];
    right = [Rank(i) for i in 10..15];
    armed = true;
    let result = f();
    armed = false;
    io.println("${name} ${shown(result)}");
}
func runEqual(string name, callable f): void {
    left = [Match(1), Match(2), Match(1), Match(3)];
    right = [Match(2), Match(9)];
    armed = true;
    let result = f();
    armed = false;
    io.println("${name} ${shown(result)}");
}

func sum(any a, any b): int { return num(a) + num(b); }
run("zipWith", func(): any { return left.zipWith(right, sum); });
run("collections.zipWith", func(): any { return collections.zipWith(left, right, sum); });
run("binarySearch", func(): any { return left.binarySearch(Rank(5)); });
run("collections.binarySearch", func(): any { return collections.binarySearch(left, Rank(5)); });
run("lowerBound", func(): any { return left.lowerBound(Rank(4)); });
run("collections.lowerBound", func(): any { return collections.lowerBound(left, Rank(4)); });
run("upperBound", func(): any { return left.upperBound(Rank(4)); });
run("collections.upperBound", func(): any { return collections.upperBound(left, Rank(4)); });
run("differenceBy", func(): any { return left.differenceBy(right, num); });
run("intersectionBy", func(): any { return left.intersectionBy(left, num); });
run("groupBy", func(): any { return left.groupBy(low).values(); });
run("partition", func(): any { return left.partition(low); });
run("takeWhile", func(): any { return left.takeWhile(low); });
run("dropWhile", func(): any { return left.dropWhile(low); });
run("findLast", func(): any { return left.findLast(low); });
run("uniqueBy", func(): any { return left.uniqueBy(num); });
run("topBy", func(): any { return left.topBy(num, 2); });
runEqual("unique", func(): any { return left.unique(); });
runEqual("difference", func(): any { return left.difference(right); });
runEqual("intersection", func(): any { return left.intersection(right); });
runEqual("mode", func(): any { return left.mode(); });
runEqual("frequencies", func(): any { return left.frequencies().values(); });
`

const listChangedByCallbackWant = `zipWith [10 12 14 16 18 20]
collections.zipWith [10 12 14 16 18 20]
binarySearch 5
collections.binarySearch 5
lowerBound 4
collections.lowerBound 4
upperBound 5
collections.upperBound 5
differenceBy [0 1 2 3 4 5]
intersectionBy [0 1 2 3 4 5]
groupBy [[0 1 2 3] [4 5]]
partition [[0 1 2 3] [4 5]]
takeWhile [0 1 2 3]
dropWhile [4 5]
findLast 3
uniqueBy [0 1 2 3 4 5]
topBy [5 4]
unique [1 2 3]
difference [1 1 3]
intersection [2]
mode 1
frequencies [2 1 1]
`

func TestListMethods_ProgramCodeChangesTheLists_UseTheElementsAtTheStart(t *testing.T) {
	changes := map[string]string{
		"removeAt":  `left.removeAt(0); right.removeAt(0);`,
		"remove":    `left.remove(left[0]); right.remove(right[0]);`,
		"take all":  `while (left.length() > 0) { left.takeFirst(); } while (right.length() > 0) { right.shift(); }`,
		"pop":       `left.pop(); left.pop(); right.pop(); right.pop();`,
		"clear":     `left.clear(); right.clear();`,
		"refill":    `let a = left[0]; left.clear(); right.clear(); for (i in 0..9) { left.push(a); right.push(a); }`,
		"reverse":   `left.reverse(); right.reverse();`,
		"sort":      `left.sortBy(func(any x): int { return -num(x); }); right.sortBy(func(any x): int { return -num(x); });`,
		"insert":    `left.insert(0, left[-1]); right.insert(0, right[-1]);`,
		"assign":    `left[0] = left[-1]; left[1] = left[-1]; right[0] = right[-1]; right[1] = right[-1];`,
		"push many": `for (i in 0..40) { left.push(left[0]); right.push(right[0]); }`,
	}
	callers := map[string]string{
		"directly":  `change();`,
		"in a task": `await async.run(change);`,
	}
	for name, change := range changes {
		for how, call := range callers {
			t.Run(name+" "+how, func(t *testing.T) {
				source := fmt.Sprintf(listChangedByCallbackPrelude, change, call)

				ev, vm := parityOutputs(t, source)

				if ev != listChangedByCallbackWant {
					t.Errorf("evaluator printed:\n%s", ev)
				}
				if vm != listChangedByCallbackWant {
					t.Errorf("vm printed:\n%s", vm)
				}
			})
		}
	}
}

func TestListSearch_ListChangedMeanwhile_KeepsTheChange(t *testing.T) {
	source := `
import io;
list<any> xs = [];
bool armed = true;
class Rank {
    int value;
    func Rank(int value) { this.value = value; }
    func __lt(Rank o): bool {
        if (armed) { armed = false; xs.lowerBound(Rank(9)); xs.removeAt(0); xs[0] = Rank(7); xs.push(Rank(8)); }
        return this.value < o.value;
    }
}
xs = [Rank(1), Rank(2), Rank(3)];
io.println(xs.lowerBound(Rank(3)));
io.println([(x as Rank).value for x in xs]);
xs[1] = Rank(6);
io.println([(x as Rank).value for x in xs]);
`
	want := "2\n[7, 3, 8]\n[7, 6, 8]\n"

	ev, vm := parityOutputs(t, source)

	if ev != want || vm != want {
		t.Fatalf("evaluator printed %q, vm printed %q, want %q", ev, vm, want)
	}
}
