package semantic_test

import (
	"strings"
	"testing"
)

const nestedGenericCallPrelude = `
class Q {
    int v;
    func Q(int v) { this.v = v; }
}
class R {
    int v;
    func R(int v) { this.v = v; }
}
interface Source<T> {
    func get(): T;
}
class QSource implements Source<list<Q>> {
    func get(): list<Q> { return [Q(1)]; }
}
class Holder<T> {
    T item;
    func Holder(T item) { this.item = item; }
}
class Box<T> {
    Holder<list<T>> held;
    func Box(T seed, Holder<list<T>> held) { this.held = held; }
}
func takes<T>(T x, Holder<list<T>> held): int { return 1; }
func takesHolder<T>(T x, Holder<T> held): int { return 1; }
func fromSource<T>(T x, Source<list<T>> source): int { return 1; }
`

func TestNestedGenericCallArgumentsAcceptInferredBindings(t *testing.T) {
	for _, call := range []string{
		"takes(Q(1), Holder<list<Q>>([Q(2)]));",
		"takesHolder(Q(1), Holder<Q>(Q(2)));",
		"fromSource(Q(1), QSource());",
		"Box(Q(1), Holder<list<Q>>([Q(2)]));",
		"Box<Q>(Q(1), Holder<list<Q>>([Q(2)]));",
	} {
		if diags := analyzeInput(t, nestedGenericCallPrelude+call); len(diags) != 0 {
			t.Fatalf("%s: unexpected diagnostics %+v", call, diags)
		}
	}
}

func TestNestedGenericCallArgumentsRejectExplicitMismatch(t *testing.T) {
	for _, call := range []string{
		"takes<Q>(Q(1), Holder<list<R>>([R(2)]));",
		"Box<Q>(Q(1), Holder<list<R>>([R(2)]));",
	} {
		diags := analyzeInput(t, nestedGenericCallPrelude+call)
		if len(diags) == 0 || !strings.Contains(diags[0].Message, "Holder<list<R>>") {
			t.Fatalf("%s: want a mismatch naming Holder<list<R>>, got %+v", call, diags)
		}
	}
}
