package bytecode_test

import "testing"

const costStateModule = `module cost_state;
export int value = 0;
export func get(): int { return value; }
export func set(int v): void { value = v; }
export func drive(any g, int v): any { value = v; let r = g.next(); value = value + 100; return "${r}/${value}"; }
export func relay(callable f): any { value = value + 1; return f(); }
export async func later(int x): int { value = value + 1000; return x + value; }
export class Holder { func drive(any g, int v): any { value = v; return g.next(); } }
export class Sub extends Holder {}
`

const costGensModule = `module cost_gens;
import cost_state as st; from cost_state import value;
export func keep(callable f): callable { return func(any ... a): any { return f(...a); }; }
export func each(): generator<string> { while (true) { yield "${st.get()} ${st.value} ${value}"; } }
@keep export func wrapped(): generator<string> { while (true) { yield "${st.get()} ${st.value} ${value}"; } }
export func nested(any src): generator<string> { for (v in src) { yield "${v}|${st.get()}"; st.set(st.value + 1); } }
export class G { func each(): generator<string> { while (true) { yield "${st.get()} ${st.value}"; } } }
export class H extends G {}
`

// A generator's caller changes between its steps, also below a wrapper VM the generator yields from, and a worker entered again leaves the chain in order.
func TestModuleVariables_CallersChangingBetweenSteps_AreFoundOnTheChain(t *testing.T) {
	modules := map[string]string{"cost_state.gb": costStateModule, "cost_gens.gb": costGensModule}
	source := `import io; import async; import cost_state as st; import cost_gens as gn;
func steps(string tag, any g): void {
    st.set(5);
    io.println("${tag} ${g.next()} ${st.drive(g, 10)} ${g.next()} ${st.Sub().drive(g, 20)} ${st.relay(() => g.next())} ${st.relay(() => st.relay(() => st.drive(g, 30)))} ${g.next()}");
}
steps("fn", gn.each()); steps("wrapped", gn.wrapped()); steps("method", gn.H().each());
steps("nested", gn.nested(gn.nested(gn.each())));
let cg = func(): generator<string> { while (true) { yield "${st.get()} ${st.value}"; } };
steps("closure", cg());
steps("made inside", st.relay(() => gn.each()));
steps("made in task", await async.run(func(): any { return st.relay(() => gn.nested(gn.each())); }));
let g = gn.each(); st.drive(g, 1);
io.println(await async.run(func(): any { return st.relay(() => g.next()); }));
func boom(callable f): any { try { return st.relay(() => { f(); throw ValueError("x"); }); } catch (ValueError e) { return "caught ${st.value} ${st.get()}"; } }
io.println(boom(() => st.set(77))); io.println(boom(() => st.set(78)));
io.println(async.call(st.later, 1)); io.println(async.call(gn.keep(st.later), 1)); io.println(st.relay(() => async.call(st.later, x: 1)));
io.println(st.relay(() => { let t = async.run(func(): int { return st.get(); }); return await t; }));
io.println([1, 2, 3].map((int i) => st.relay(() => st.get() + i)));
func deepmix(int d): any { return d == 0 ? "${st.get()} ${st.value} ${gn.each().next()}" : st.relay(() => gn.nested(gn.nested([1])).next() + deepmix(d - 1)); }
io.println(deepmix(4)); io.println(deepmix(4));
`
	want := `fn 5 5 5 10 10 10/110 110 110 110 20 20 20 21 21 21 30 30 30/130 130 130 130
wrapped 5 5 5 10 10 10/110 110 110 110 20 20 20 21 21 21 30 30 30/130 130 130 130
method 5 5 10 10/110 110 110 20 20 21 21 30 30/130 130 130
nested 5 5 5|5|5 12 12 12|12|12/112 114 114 114|114|114 22 22 22|22|22 25 25 25|25|25 32 32 32|32|32/132 134 134 134|134|134
closure 5 5 10 10/110 110 110 20 20 21 21 30 30/130 130 130
made inside 5 5 5 10 10 10/110 110 110 110 20 20 20 21 21 21 30 30 30/130 130 130 130
made in task 5 5 5|5 11 11 11|11/111 112 112 112|112 21 21 21|21 23 23 23|23 31 31 31|31/131 132 132 132|132
102 102 102
caught 77 77
caught 78 78
1079
2079
3080
3080
[3082, 3084, 3086]
1|3084|30841|3085|30851|3086|30861|3087|30873087 3087 3087 3087 3087
1|3088|30881|3089|30891|3090|30901|3091|30913091 3091 3091 3091 3091
`

	ev, vm := parityModuleOutputs(t, modules, source)

	if ev != want {
		t.Fatalf("evaluator: got %q, want %q", ev, want)
	}
	if vm != want {
		t.Fatalf("vm: got %q, want %q", vm, want)
	}
}
