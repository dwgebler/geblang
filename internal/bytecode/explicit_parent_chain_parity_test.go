package bytecode_test

import "testing"

const explicitParentChainSource = `import io;
func tag(any f): any { return func(any ...a): any { return f(...a); }; }
class G { func G() { io.println("G()"); } }
class P extends G {
    func P() { io.println("P()"); }
    func P(int x) { io.println("P(int)"); }
}
class S extends P { func S() { parent(); io.println("S body"); } }
class SArgs extends P { func SArgs() { parent(3); io.println("SArgs body"); } }
class SDecorated extends P { @tag func SDecorated() { parent(); io.println("SDecorated body"); } }
class PD extends G { @tag func PD() { io.println("PD()"); } }
class SToDecorated extends PD { func SToDecorated() { parent(); io.println("SToDecorated body"); } }
class Mid extends P {}
class SThroughInherited extends Mid { func SThroughInherited() { parent(); io.println("SThroughInherited body"); } }
class PExplicit extends G { func PExplicit() { parent(); io.println("PExplicit()"); } }
class SToExplicit extends PExplicit { func SToExplicit() { parent(); io.println("SToExplicit body"); } }
class Leaf extends S { func Leaf() { io.println("Leaf body"); } }
S();
SArgs();
SDecorated();
SToDecorated();
SThroughInherited();
SToExplicit();
Leaf();
any cls = S;
cls();
class E1 extends Error { func E1() { io.println("E1()"); } }
class E2 extends E1 { func E2() { io.println("E2()"); } }
class E3 extends E1 { func E3() { parent(); io.println("E3()"); } }
any e2 = E2();
any e3 = E3();
`

func TestParityExplicitParentRunsGrandparentAutoConstructor(t *testing.T) {
	ev, vm := parityOutputs(t, explicitParentChainSource)
	want := "G()\nP()\nS body\n" +
		"G()\nP(int)\nSArgs body\n" +
		"G()\nP()\nSDecorated body\n" +
		"G()\nPD()\nSToDecorated body\n" +
		"G()\nP()\nSThroughInherited body\n" +
		"G()\nPExplicit()\nSToExplicit body\n" +
		"G()\nP()\nS body\nLeaf body\n" +
		"G()\nP()\nS body\n" +
		"E1()\nE2()\n" +
		"E1()\nE3()\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestParityExplicitParentRunsGrandparentAutoConstructorCrossModule(t *testing.T) {
	donor := `module chain_donor;
import io;
export class G { func G() { io.println("G()"); } }
export class P extends G {
    func P() { io.println("P()"); }
    func P(int x) { io.println("P(int)"); }
}
export class Mid extends P {}
`
	main := `import io;
import chain_donor;
from chain_donor import Mid;
class S extends chain_donor.P { func S() { parent(); io.println("S body"); } }
class SArgs extends chain_donor.P { func SArgs() { parent(1); io.println("SArgs body"); } }
class SMid extends Mid { func SMid() { parent(); io.println("SMid body"); } }
S();
SArgs();
SMid();
`
	ev, vm := parityModuleOutputs(t, map[string]string{"chain_donor.gb": donor}, main)
	want := "G()\nP()\nS body\nG()\nP(int)\nSArgs body\nG()\nP()\nSMid body\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
