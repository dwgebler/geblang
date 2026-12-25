package bytecode_test

import "testing"

func TestTypeAliasOfAnotherModule_HoldsInsideAServerHandler(t *testing.T) {
	// Arrange
	modules := map[string]string{
		"donor.gb": `module donor;
import http;
export type Native = http.Request;
export type Many = list<http.Request>;
export type Either = http.Request | int;
export interface Shape {}
export type S = Shape;
export class Box implements Shape {}
export func only<T implements S>(T x): string { return "ok"; }
`,
	}
	main := `import donor as d;
import http as nh;
import io;
import web.http as http;
class Mine implements d.Shape {}
func pick(d.Native r): string { return "native"; }
func pick(http.Request r): string { return "web"; }
func own<T implements d.S>(T x): string { return "ok"; }
func t(callable f): string { try { return "${f()}"; } catch (Error e) { return "-"; } }
func probe(any n): string {
    return "${t(() => pick(n))} ${n instanceof d.Native} ${t(func(): any { n as d.Native; return "cast"; })} ${t(func(): any { [n] as d.Many; return "list"; })} ${t(func(): any { n as d.Either; return "union"; })} ${t(func(): any { list<d.Native> x = [n]; return "decl"; })} ${t(() => own(n))} ${t(() => d.only(n))}";
}
func handle(nh.Request r): nh.Response {
    return nh.response([probe(r), probe(http.Request({"path": "/"})), probe(Mine()), probe(d.Box())].join("\n"));
}
for (options in [{}, {"shareHandler": true}] as list<dict<string, any>>) {
    let server = nh.listen("127.0.0.1:0", handle, options);
    for (int i = 0; i < 2; i++) { io.println(nh.get("http://" + nh.serverAddr(server) + "/").text()); }
    nh.close(server);
}
`
	once := `native true cast list union decl - -
web false - - - - - -
- false - - - - ok ok
- false - - - - ok ok
`
	want := once + once + once + once

	// Act
	ev, vm := parityModuleOutputs(t, modules, main)

	// Assert
	if ev != want || vm != want {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
	}
}
