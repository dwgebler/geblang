package bytecode_test

import "testing"

func TestExportedAliasOfBuiltinClass_StandsForTheClass(t *testing.T) {
	modules := map[string]string{
		"faults.gb": `module faults;
import http;
import datetime;
import url;
export type Err = RuntimeError;
export type Deep = Err;
export type Late = TimeoutError;
export type Reply = http.Response;
export type Moment = datetime.Instant;
export type Link = url.URL;
export type Maybe = ?RuntimeError;
export class Own extends Err { func Own(string m) { parent(m); } }
`,
		"relay.gb": `module relay;
import faults;
from faults import Err as Source;
export type Again = faults.Deep;
export type Third = Source;
`,
	}
	for name, tc := range map[string]struct{ body, want string }{
		"construct":                {`import faults; io.println(faults.Err("a").message);`, "a"},
		"construct alias of alias": {`import faults; io.println(faults.Deep("a").message);`, "a"},
		"construct named":          {`import faults; io.println(faults.Err(message: "a").message);`, "a"},
		"construct spread":         {`import faults; io.println(faults.Err(...["a"]).message);`, "a"},
		"from import":              {`from faults import Err; io.println(Err("a").message);`, "a"},
		"renamed":                  {`from faults import Deep as D; io.println(D("a").message);`, "a"},
		"second module":            {`import relay; io.println(relay.Again("a").message + relay.Third("b").message);`, "ab"},
		"runtime type":             {`import faults; io.println(typeof(faults.Late("a")));`, "TimeoutError"},
		"value":                    {`import faults; let c = faults.Err; io.println(c("a").message); io.println(c == RuntimeError);`, "a\ntrue"},
		"caught by built-in":       {`import faults; try { throw faults.Late("a"); } catch (IOError e) { io.println(e.message); }`, "a"},
		"catches":                  {`import faults; try { throw RuntimeError("a"); } catch (faults.Deep e) { io.println(e.message); }`, "a"},
		"instanceof":               {`import faults; any x = faults.Err("a"); io.println("${x instanceof faults.Deep} ${x instanceof RuntimeError} ${x instanceof faults.Late}");`, "true true false"},
		"extend":                   {`import faults; class E extends faults.Err {} try { throw E("a"); } catch (RuntimeError e) { io.println(e.message); }`, "a"},
		"extend from import":       {`from faults import Deep; class E extends Deep { func E(string m) { parent(m + "!"); } } class F extends E { func F() { parent("f"); } } try { throw F(); } catch (Deep e) { io.println(e.message); }`, "f!"},
		"extended in the module":   {`import faults; try { throw faults.Own("a"); } catch (faults.Err e) { io.println(e.message); }`, "a"},
		"extend local alias":       {`type Local = RuntimeError; class E extends Local {} try { throw E("a"); } catch (Local e) { io.println(e.message); }`, "a"},
		"as a type":                {`import faults; func f(faults.Err e): faults.Deep { return e; } list<faults.Err> all = [f(RuntimeError("a"))]; io.println(all[0].message);`, "a"},
		"type argument":            {`import faults; func same<T>(T v): T { return v; } io.println(same<faults.Err>(faults.Err("a")).message);`, "a"},
		"native class":             {`import faults; any r = faults.Reply(); io.println("${typeof(r)} ${r instanceof faults.Reply}");`, "Response true"},
		"native constructor":       {`import faults; from faults import Link; io.println(faults.Moment(5).unix()); io.println(typeof(Link("http://a.b/c")));`, "5\nurl.URL"},
		"native constructor value": {`from faults import Moment; let c = Moment; io.println(c(5).unix()); io.println([1, 2].map(Moment)[1].unix()); Moment m = Moment(7); any x = m; io.println(x instanceof Moment);`, "5\n2\ntrue"},
		"nullable is no class":     {`import faults; faults.Maybe m = null; try { any made = faults.Maybe("a"); } catch (Error e) { io.println(e.message); }`, "module faults has no export Maybe"},
	} {
		t.Run(name, func(t *testing.T) {
			ev, vm := parityModuleOutputs(t, modules, "import io;\n"+tc.body+"\n")

			if ev != tc.want+"\n" || vm != tc.want+"\n" {
				t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, tc.want)
			}
		})
	}
}
