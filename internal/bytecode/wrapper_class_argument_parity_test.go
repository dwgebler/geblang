package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const wrapperClassArgumentModule = `module inspector;
import reflect;

func Traced(callable fn): callable {
    return func(any cls): string { return "traced " + fn(cls); };
}

export func describe(any cls): string {
    list<string> names = [];
    for (f in reflect.fields(cls, inherited: true)) {
        names.push(f["name"] + ":" + (f["decorators"].length() as string));
    }
    return reflect.className(cls) + " " + names.join(",");
}

@Traced
export func tracedDescribe(any cls): string { return describe(cls); }

export class Base<T> {
    string seen;
    func Base(any cls) { this.seen = describe(cls); }
    func inspect(any cls): string { return describe(cls); }
}

export class Named {
    string seen;
    func Named(any cls = null) { this.seen = describe(cls); }
}
`

const wrapperClassArgumentSource = `import io;
import inspector;

class User {
    @Id
    int id = 0;
    string name = "";
}

class UserBase extends inspector.Base<User> {
    func UserBase() { parent(User); }
    func again(): string { return parent.inspect(User); }
}

class UserNamed extends inspector.Named {
    func UserNamed() { parent(cls: User); }
}

io.println(inspector.Base<User>(User).seen);
let sub = UserBase();
io.println(sub.seen);
io.println(sub.again());
io.println(UserNamed().seen);
io.println(inspector.tracedDescribe(User));
`

func TestParityClassArgumentsKeepTheirModuleThroughWrapperCalls(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "inspector.gb"), []byte(wrapperClassArgumentModule), 0o644); err != nil {
		t.Fatal(err)
	}
	ev, vm := parityOutputsModulesDir(t, dir, wrapperClassArgumentSource)
	row := "User id:1,name:0\n"
	want := row + row + row + row + "traced " + row
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
