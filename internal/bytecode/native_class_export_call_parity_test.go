package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNativeClassExportDirectCallParity(t *testing.T) {
	src := `import io;
import http;
import net;
import re;
import pcre;
import process;
import db;
import test;

func show(any v): void { io.println(typeof(v)); }

func viaFunction(): void {
  show(http.Request({"method": "GET", "path": "/a"}));
  show(http.Response({"status": 201}));
  show(http.Client());
  show(http.Builder());
  show(http.CookieJar());
  show(http.FetchStream());
  show(net.IpSet());
  show(re.Pattern());
  show(re.RegexSet());
  show(pcre.Pattern());
  show(process.Process());
  show(process.Result());
  show(db.Connection("sqlite", ":memory:"));
  show(db.Transaction());
  show(db.Statement());
  show(db.Rows());
  show(test.Test());
}
viaFunction();
let r = http.Request({"method": "POST", "path": "/top"});
io.println(r.method + " " + r.path);
io.println(r instanceof http.Request);
`
	want := `Request
Response
Client
Builder
CookieJar
FetchStream
IpSet
Pattern
RegexSet
Pattern
Process
Result
Connection
Transaction
Statement
Rows
Test
POST /top
true
`
	ev, vm := parityOutputsStdlib(t, src)
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}

func TestNativeClassExportValueCallParity(t *testing.T) {
	src := `import io;
import http;
import re;
from http import Request;
from re import Pattern;

func viaLocal(): any {
  let ctor = http.Request;
  return ctor({"method": "PUT"});
}
func viaParam(any ctor): any { return ctor({"method": "PATCH"}); }
io.println(viaLocal().method);
io.println(viaParam(http.Request).method);
io.println(Request({"method": "DELETE"}).method);
io.println(typeof(Pattern()));
let p = re.Pattern;
io.println(typeof(p()));
func head(): any { return http.Request({"method": "HEAD"}).method; }
io.println(head());
`
	want := `PUT
PATCH
DELETE
Pattern
Pattern
HEAD
`
	ev, vm := parityOutputsStdlib(t, src)
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}

func TestNativeClassExportConstructorErrorParity(t *testing.T) {
	src := `import io;
import re;
import process;
func bad(): any { return re.Pattern("a+"); }
func badProcess(): any { return process.Process(["echo"]); }
try { bad(); } catch (any e) { io.println(e.message); }
try { badProcess(); } catch (any e) { io.println(e.message); }
`
	want := `Pattern constructor expects no arguments
Process constructor expects no arguments
`
	ev, vm := parityOutputsStdlib(t, src)
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}

func TestNativeClassExportCrossModuleParity(t *testing.T) {
	dir := t.TempDir()
	module := `module factory;
import http;
import re;
export func request(string method): http.Request { return http.Request({"method": method}); }
export func pattern(): any { return re.Pattern(); }
export class Wrapped {
  any req;
  func Wrapped(string method) { this.req = http.Request({"method": method}); }
}
`
	if err := os.WriteFile(filepath.Join(dir, "factory.gb"), []byte(module), 0o644); err != nil {
		t.Fatal(err)
	}
	src := `import io;
import factory;
io.println(factory.request("GET").method);
io.println(typeof(factory.pattern()));
io.println(factory.Wrapped("POST").req.method);
`
	want := "GET\nPattern\nPOST\n"
	ev, vm := parityOutputsModulesDir(t, dir, src)
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}
