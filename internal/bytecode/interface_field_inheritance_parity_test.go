package bytecode_test

import (
	"strings"
	"testing"
)

const interfaceFieldInheritanceSource = `import io;
import reflect;
interface Named {
    string tag;
}
interface Titled extends Named {
    string title;
}
interface Deep extends Titled {
    int rank;
}
interface Again {
    string tag;
}
class Person implements Titled {
    func Person(string n) {
        this.tag = n;
        this.title = "Dr";
    }
}
class Ranked implements Deep, Again {
    func Ranked(any r) {
        this.tag = "r";
        this.title = "t";
        this.rank = r;
    }
}
func names(any cls): list<string> {
    return reflect.fields(cls).map(func(any f): string { return f["name"] + ":" + f["type"]; });
}
let p = Person("ada");
io.println(p.title + " " + p.tag);
io.println(names(Person));
io.println(names(Ranked));
io.println(Ranked(3).rank);
try { Ranked("x"); } catch (TypeError e) { io.println(e.message); }
`

func TestParityInterfaceFieldsInheritTransitively(t *testing.T) {
	ev, vm := parityOutputs(t, interfaceFieldInheritanceSource)
	want := "Dr ada\n" +
		"[\"tag:string\", \"title:string\"]\n" +
		"[\"rank:int\", \"tag:string\", \"title:string\"]\n" +
		"3\n" +
		"cannot assign string to int field Ranked.rank\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

const interfaceFieldDonor = `module ifdonor;
export class Badge {}
export interface Named {
    string tag;
}
export interface Titled extends Named {
    string title;
}
export interface Counted {
    int n;
    Badge badge;
}
export interface Deep extends Titled, Counted {}
export interface IntTag {
    int tag;
}
`

func TestParityCrossModuleInterfaceFieldsInheritTransitively(t *testing.T) {
	dir := writeParityModules(t, map[string]string{"ifdonor.gb": interfaceFieldDonor})
	source := `import io;
import reflect;
import ifdonor;
interface LocalSub extends ifdonor.Titled {
    string extra;
}
interface Again {
    string tag;
}
class A implements ifdonor.Titled {
    func A() {
        this.tag = "a";
        this.title = "t";
    }
}
class B implements LocalSub, Again {
    func B() {
        this.tag = "b";
        this.title = "t";
        this.extra = "e";
    }
}
class C implements ifdonor.Deep {
    func C(any v) {
        this.n = v;
    }
    func setBadge(any b): void {
        this.badge = b;
    }
}
func names(any cls): list<string> {
    return reflect.fields(cls).map(func(any f): string { return f["name"] + ":" + f["type"]; });
}
io.println(A().tag + A().title);
io.println(B().tag + B().title + B().extra);
io.println(names(A));
io.println(names(B));
io.println(names(C));
try { C("x"); } catch (TypeError e) { io.println(e.message); }
let c = C(3);
c.setBadge(ifdonor.Badge());
io.println("${c.n} ${typeof(c.badge)}");
try { c.setBadge(A()); } catch (TypeError e) { io.println(e.message); }
`
	ev, vm := parityOutputsModulesDir(t, dir, source)
	want := "at\nbte\n" +
		"[\"tag:string\", \"title:string\"]\n" +
		"[\"extra:string\", \"tag:string\", \"title:string\"]\n" +
		"[\"badge:Badge\", \"n:int\", \"tag:string\", \"title:string\"]\n" +
		"cannot assign string to int field C.n\n" +
		"3 Badge\n" +
		"cannot assign A to Badge field C.badge\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestParityInterfaceFieldConflictsAcrossChain(t *testing.T) {
	dir := writeParityModules(t, map[string]string{"ifdonor.gb": interfaceFieldDonor})
	want := "class X inherits field tag from Named (string) and IntTag (int) with conflicting types"
	for _, source := range []string{
		"interface Named {\n    string tag;\n}\ninterface Titled extends Named {}\ninterface IntTag {\n    int tag;\n}\nclass X implements Titled, IntTag {}\n",
		"import ifdonor;\nclass X implements ifdonor.Titled, ifdonor.IntTag {}\n",
		"import ifdonor;\ninterface Sub extends ifdonor.Titled {}\nclass X implements Sub, ifdonor.IntTag {}\n",
	} {
		_, _, evErr, vmErr := parityModulesDirWithErrors(t, dir, source)
		if evErr == nil || vmErr == nil || !strings.Contains(evErr.Error(), want) || !strings.Contains(vmErr.Error(), want) {
			t.Fatalf("source %q: evaluator %v, vm %v, want %q", source, evErr, vmErr, want)
		}
	}
}
