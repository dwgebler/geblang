package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const aliasedGenericBoxModule = `module shapes.box;

export class Box<T> {
    list<T> items;
    func Box(list<T> items) { this.items = items; }
}
`

const aliasedGenericOtherModule = `module shapes.other;

export class Box<T> {
    list<T> items;
    func Box(list<T> items) { this.items = items; }
}
`

const aliasedGenericRepoModule = `module shapes.repo;
import shapes.box as bx;

export class Repo<T> {
    func wrap(list<T> xs): bx.Box<T> { return bx.Box<T>(xs); }
    func size(bx.Box<T> b): int { return b.items.length(); }
}

export class UserRepo<T> extends Repo<T> {}
`

const aliasedGenericSource = `import io;
import shapes.box as bx;
import shapes.other as ot;
import shapes.repo as rp;

class User { int id = 0; }

class Local<T> {
    func wrap(list<T> xs): bx.Box<T> { return bx.Box<T>(xs); }
    func size(bx.Box<T> b): int { return b.items.length(); }
}

io.println(Local<User>().wrap([User(), User()]).items.length());
io.println(Local<User>().size(bx.Box<User>([User()])));
io.println(rp.Repo<User>().wrap([User()]).items.length());
io.println(rp.Repo<User>().size(bx.Box<User>([User(), User(), User()])));
io.println(rp.UserRepo<User>().wrap([User()]).items.length());
try {
    Local<User>().size(ot.Box<User>([User()]));
} catch (TypeError e) {
    io.println("param rejected");
}
try {
    rp.Repo<User>().size(ot.Box<User>([User()]));
} catch (TypeError e) {
    io.println("cross-module param rejected");
}
`

func TestParityImportAliasedGenericSignatures(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "shapes"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"box.gb":   aliasedGenericBoxModule,
		"other.gb": aliasedGenericOtherModule,
		"repo.gb":  aliasedGenericRepoModule,
	} {
		if err := os.WriteFile(filepath.Join(dir, "shapes", name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ev, vm := parityOutputsModulesDir(t, dir, aliasedGenericSource)
	want := "2\n1\n1\n3\n1\nparam rejected\ncross-module param rejected\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
