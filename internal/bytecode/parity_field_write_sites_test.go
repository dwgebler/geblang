package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParityFieldWriteSitesRepeat(t *testing.T) {
	source := `import io;

class Slot {
    int n;
    float ratio;
    func Slot(any n) {
        this.n = n;
        this.ratio = 2;
    }
    func fromOptional(?int v): void { this.n = v; }
    func fromUnion(int|string v): void { this.n = v; }
}

class Cell<T> {
    T value;
    func Cell(any value) { this.value = value; }
}

@immutable
class Frozen {
    int v;
    func Frozen(int v) { this.v = v; }
}

class Ticket {
    @immutable
    int id;
    string state;
    func Ticket(int id) {
        this.id = id;
        this.state = "open";
    }
}

class Open {
    int known = 0;
    dict<string, any> seen = {};
    func Open() {}
    func __set(string name, any value): void { this.seen[name] = value; }
}

class Base {
    int x;
    func Base(int v) { this.x = v; }
}

class Shadow extends Base {
    string x;
    func Shadow() { parent(5); }
}

class Square extends Base {
    int size;
    func Square(int size) {
        parent(size * 2);
        this.size = size;
    }
}

class Left {
    int v = 0;
    func Left() {}
}

class Right {
    string v = "";
    func Right() {}
}

func attempt(callable body): string {
    try {
        body();
        return "ok";
    } catch (Error e) {
        return "${e.class}: ${e.message}";
    }
}

func store(any target, any value): void {
    target.v = value;
}

for (any v in [1, "x", 2, null, 3]) {
    io.println(attempt(() => Slot(v)));
}
let s = Slot(1);
io.println("${s.ratio}");
for (int i = 0; i < 2; i++) {
    io.println(attempt(() => s.fromOptional(null)));
    s.fromOptional(i);
    io.println(attempt(() => s.fromUnion("u")));
    s.fromUnion(i + 10);
    io.println(s.n);
}
for (int i = 0; i < 2; i++) {
    io.println(Cell<int>(i).value);
    io.println(attempt(() => Cell<int>("s")));
    io.println(Cell<string>("t").value);
}
for (int i = 0; i < 2; i++) {
    let f = Frozen(i);
    io.println(attempt(() => { f.v = 9; }));
    let t = Ticket(i);
    t.state = "closed";
    io.println(attempt(() => { t.id = 9; }));
    io.println("${f.v} ${t.id} ${t.state}");
}
for (int i = 0; i < 2; i++) {
    let o = Open();
    any target = o;
    target.known = i;
    target.extra = i;
    io.println("${o.known} ${o.seen}");
}
for (int i = 0; i < 2; i++) {
    io.println(Base(i).x);
    io.println(attempt(() => Shadow()));
    let sq = Square(i);
    io.println("${sq.x} ${sq.size}");
}
let l = Left();
let r = Right();
for (int i = 0; i < 2; i++) {
    io.println(attempt(() => store(l, i)));
    io.println(attempt(() => store(r, "s")));
    io.println(attempt(() => store(l, "bad")));
    io.println(attempt(() => store(r, i)));
}
io.println("${l.v} ${r.v}");
`
	want := `ok
TypeError: cannot assign string to int field Slot.n
ok
TypeError: cannot assign null to int field Slot.n
ok
2
TypeError: cannot assign null to int field Slot.n
TypeError: cannot assign string to int field Slot.n
10
TypeError: cannot assign null to int field Slot.n
TypeError: cannot assign string to int field Slot.n
11
0
TypeError: cannot assign string to T (int) field Cell.value
t
1
TypeError: cannot assign string to T (int) field Cell.value
t
ImmutableError: cannot modify frozen instance of Frozen
ImmutableError: cannot modify immutable field id of Ticket
0 0 closed
ImmutableError: cannot modify frozen instance of Frozen
ImmutableError: cannot modify immutable field id of Ticket
1 1 closed
0 {"extra": 0}
1 {"extra": 1}
0
TypeError: cannot assign int to string field Shadow.x
0 0
1
TypeError: cannot assign int to string field Shadow.x
2 1
ok
ok
TypeError: cannot assign string to int field Left.v
TypeError: cannot assign int to string field Right.v
ok
ok
TypeError: cannot assign string to int field Left.v
TypeError: cannot assign int to string field Right.v
1 s
`
	ev, vm := parityOutputs(t, source)
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}

func TestParityFieldWriteSitesAcrossModules(t *testing.T) {
	dir := t.TempDir()
	donor := `module fieldwritedonor;
export class Account {
    string owner;
    int balance;
    func Account(string owner, int balance) {
        this.owner = owner;
        this.balance = balance;
    }
    func deposit(any amount): void { this.balance = amount; }
}
export class Locked {
    @immutable
    int id;
    func Locked(int id) { this.id = id; }
}
`
	if err := os.WriteFile(filepath.Join(dir, "fieldwritedonor.gb"), []byte(donor), 0o644); err != nil {
		t.Fatal(err)
	}
	source := `import io;
import fieldwritedonor as d;

class Savings extends d.Account {
    float rate;
    int balance;
    func Savings(string owner, float rate) {
        parent(owner, 100);
        this.rate = rate;
    }
}

class Tagged extends d.Locked {
    string tag;
    func Tagged(int id) {
        parent(id);
        this.tag = "t${id}";
    }
}

func attempt(callable body): string {
    try {
        body();
        return "ok";
    } catch (Error e) {
        return "${e.class}: ${e.message}";
    }
}

func setBalance(any account, any value): void {
    account.balance = value;
}

for (int i = 0; i < 3; i++) {
    let sv = Savings("ann", 0.5f);
    io.println("${sv.owner} ${sv.balance} ${sv.rate}");
    io.println(attempt(() => sv.deposit("lots")));
    sv.deposit(i);
    let plain = d.Account("bob", i);
    io.println(attempt(() => setBalance(plain, "x")));
    setBalance(plain, i + 1);
    io.println("${sv.balance} ${plain.balance}");
    let t = Tagged(i);
    io.println(attempt(() => { t.id = 9; }));
    io.println("${t.id} ${t.tag}");
}
`
	want := `ann 100 0.5
TypeError: cannot assign string to int field Savings.balance
TypeError: cannot assign string to int field Account.balance
0 1
ImmutableError: cannot modify immutable field id of Tagged
0 t0
ann 100 0.5
TypeError: cannot assign string to int field Savings.balance
TypeError: cannot assign string to int field Account.balance
1 2
ImmutableError: cannot modify immutable field id of Tagged
1 t1
ann 100 0.5
TypeError: cannot assign string to int field Savings.balance
TypeError: cannot assign string to int field Account.balance
2 3
ImmutableError: cannot modify immutable field id of Tagged
2 t2
`
	ev, vm := parityOutputsModulesDir(t, dir, source)
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}
