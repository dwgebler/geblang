package bytecode_test

import (
	"testing"

	"geblang/internal/bytecode"
)

const leaseBookkeepingDonor = `module lb;
import io;

int hits = 0;

export class Res {
    string name;
    func Res(string n) { this.name = n; io.println("construct " + n); }
    func ~Res() { io.println("destruct " + this.name); }
}

export func make(string n): Res { return Res(n); }
export func plain(int a): int { return a + 1; }
export func bump(): int {
    hits = hits + 1;
    return hits;
}
export func hitCount(): int { return hits; }
export async func bumpLater(): int {
    hits = hits + 10;
    return hits;
}
export func spawn(): any {
    return func(): int {
        hits = hits + 100;
        return hits;
    };
}
`

// Leased calls that create no destructible between ones that do keep the exit sweep's order, and global writes from tasks and closures still land.
func TestParityLeasedCallsMixDestructiblesAndGlobals(t *testing.T) {
	_, taken := bytecode.ModuleLeases("lb")
	main := `import io;
import lb;

int total = 0;
for (int i = 0; i < 3; i++) {
    total = lb.plain(total);
}
lb.Res a = lb.make("A");
for (int i = 0; i < 3; i++) {
    total = lb.plain(total);
}
lb.Res b = lb.make("B");
total = lb.plain(total);
io.println(total);
io.println(lb.bump());
int later = await lb.bumpLater();
io.println(later);
io.println(lb.bump());
let f = lb.spawn();
io.println(f());
io.println(lb.plain(0));
io.println(lb.hitCount());
lb.Res c = lb.make("C");
io.println("end");
`
	want := "construct A\nconstruct B\n7\n1\n11\n12\n112\n1\n112\nconstruct C\nend\ndestruct C\ndestruct B\ndestruct A\n"
	if ev, vm := crossModuleDestructorOutputs(t, map[string]string{"lb.gb": leaseBookkeepingDonor}, main); ev != want || vm != want {
		t.Fatalf("evaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
	if _, total := bytecode.ModuleLeases("lb"); total <= taken {
		t.Fatalf("expected the module calls to take a lease")
	}
}
