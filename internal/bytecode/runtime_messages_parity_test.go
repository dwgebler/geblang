package bytecode_test

import "testing"

const runtimeMessagesHarness = `import io;
func t(callable b): void {
    try { b(); io.println("ok"); } catch (Error e) { io.println("${e.class}: ${e.message}"); }
}
`

func TestParityStaticMemberThroughInstanceMessage(t *testing.T) {
	source := runtimeMessagesHarness + `
class Config {
    static int level = 1;
    static func bump(): int { return Config.level + 1; }
    func readOwn(): any { return (this as any).level; }
}
class Sub extends Config {}
class Magic {
    static int level = 1;
    func __get(string name): any { return "get " + name; }
}
any c = Config();
t(() => { return c.level; });
t(() => { c.level = 2; });
t(() => { c.level += 1; });
t(() => { return c.bump(); });
t(() => { return c.bump; });
t(() => { return (c as Config).readOwn(); });
any s = Sub();
t(() => { return s.level; });
t(() => { return s.bump(); });
t(() => { c.nope = 1; });
t(() => { return c.nope(); });
any m = Magic();
io.println(m.level);
io.println(Config.level);
`
	want := `RuntimeError: Config.level is a static field; read it as Config.level
RuntimeError: Config.level is a static field; assign it as Config.level
RuntimeError: Config.level is a static field; read it as Config.level
RuntimeError: Config.bump is a static method; call it as Config.bump
RuntimeError: Config.bump is a static method; call it as Config.bump
RuntimeError: Config.level is a static field; read it as Config.level
RuntimeError: Sub.level is a static field; read it as Sub.level
RuntimeError: Sub.bump is a static method; call it as Sub.bump
RuntimeError: Config has no field nope
RuntimeError: unknown method Config.nope
get level
1
`
	ev, vm := parityOutputs(t, source)
	if ev != vm {
		t.Fatalf("backend mismatch\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	if ev != want {
		t.Fatalf("unexpected output\ngot:\n%s\nwant:\n%s", ev, want)
	}
}

func TestParityStaticMemberThroughForeignInstanceMessage(t *testing.T) {
	dir := writeParityModules(t, map[string]string{
		"svi_donor.gb": `module svi_donor;
export class Settings {
    static int level = 1;
    static func bump(): int { return Settings.level + 1; }
}
`,
	})
	source := runtimeMessagesHarness + `import svi_donor as donor;
class Derived extends donor.Settings {}
any s = donor.Settings();
t(() => { return s.level; });
t(() => { s.level = 3; });
t(() => { return s.bump(); });
any d = Derived();
t(() => { return d.level; });
t(() => { return d.bump(); });
`
	want := `RuntimeError: Settings.level is a static field; read it as Settings.level
RuntimeError: Settings.level is a static field; assign it as Settings.level
RuntimeError: Settings.bump is a static method; call it as Settings.bump
RuntimeError: Derived.level is a static field; read it as Derived.level
RuntimeError: Derived.bump is a static method; call it as Derived.bump
`
	ev, vm := parityOutputsModulesDir(t, dir, source)
	if ev != vm {
		t.Fatalf("backend mismatch\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	if ev != want {
		t.Fatalf("unexpected output\ngot:\n%s\nwant:\n%s", ev, want)
	}
}

func TestParityListIndexMutatorMessages(t *testing.T) {
	source := runtimeMessagesHarness + `
any l = [1, 2, 3];
t(() => { l.removeAt(9); });
t(() => { l.removeAt(-9); });
t(() => { l.set(9, 1); });
t(() => { l[9] = 1; });
t(() => { l.removeAt("x"); });
t(() => { l.insert("x", 1); });
t(() => { l.set("x", 1); });
io.println(l);
`
	want := `RuntimeError: list index out of range
RuntimeError: list index out of range
RuntimeError: list index out of range
ValueError: list index out of range
TypeError: index must be int, got string
TypeError: index must be int, got string
TypeError: index must be int, got string
[1, 2, 3]
`
	ev, vm := parityOutputs(t, source)
	if ev != vm {
		t.Fatalf("backend mismatch\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	if ev != want {
		t.Fatalf("unexpected output\ngot:\n%s\nwant:\n%s", ev, want)
	}
}
