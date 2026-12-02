package check

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"geblang/internal/modules"
)

const staticDonor = `module settings;

export class Settings {
    static int level = 1;
    static func make(): Settings { return Settings(); }
    int own = 0;
}
`

func staticViaInstanceDiagnostics(t *testing.T, source string) []Diagnostic {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "settings.gb"), []byte(staticDonor), 0o644); err != nil {
		t.Fatal(err)
	}
	opts := Options{Resolver: modules.NewResolver([]string{dir}), CrossModule: true}
	_, diags := Source(filepath.Join(dir, "main.gb"), source, opts)
	return diags
}

func staticErrorLines(diags []Diagnostic) []string {
	var out []string
	for _, d := range diags {
		if d.Severity == SeverityError && strings.Contains(d.Message, "is a static") {
			out = append(out, strconv.Itoa(d.Line)+":"+strconv.Itoa(d.Column)+":"+d.Message)
		}
	}
	return out
}

func TestCheckFlagsStaticMembersThroughTypedInstances(t *testing.T) {
	source := `import io;
import settings;

class Config {
    static int level = 1;
    static func make(): Config { return Config(); }
    int own = 0;
}

class Sub extends Config {}

class Remote extends settings.Settings {}

Config c = Config();
c.level = 2;
io.println(c.level);
c.level += 1;
c.make();
let f = c.make;
Sub s = Sub();
io.println(s.level);
s.make();
settings.Settings r = settings.Settings();
io.println(r.level);
r.level = 3;
r.make();
Remote rr = Remote();
io.println(rr.level);
`
	got := staticErrorLines(staticViaInstanceDiagnostics(t, source))
	want := []string{
		"15:3:Config.level is a static field; assign it as Config.level",
		"16:14:Config.level is a static field; read it as Config.level",
		"17:3:Config.level is a static field; read it as Config.level",
		"18:3:Config.make is a static method; call it as Config.make",
		"19:11:Config.make is a static method; call it as Config.make",
		"21:14:Sub.level is a static field; read it as Sub.level",
		"22:3:Sub.make is a static method; call it as Sub.make",
		"24:14:Settings.level is a static field; read it as Settings.level",
		"25:3:Settings.level is a static field; assign it as Settings.level",
		"26:3:Settings.make is a static method; call it as Settings.make",
		"28:15:Remote.level is a static field; read it as Remote.level",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("static-via-instance diagnostics:\ngot:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestCheckStaticViaInstanceStaysSilentWhenRuntimeAllows(t *testing.T) {
	source := `import io;

class Config {
    static int level = 1;
    static func make(): int { return 1; }
    int own = 0;
    func bump(): void { Config.level += 1; this.own = Config.level; }
}

class Shadow extends Config {
    int level = 5;
    func make(): int { return 2; }
}

class Magic {
    static int level = 1;
    func __get(string name): any { return name; }
}

Config.level = 3;
io.println(Config.level);
io.println(Config.make());
Config c = Shadow();
io.println(c.level);
io.println(c.make());
Shadow sh = Shadow();
io.println(sh.level);
any d = Config();
io.println(d.own);
?Config maybe = null;
io.println(maybe?.own);
Magic m = Magic();
io.println(m.level);
`
	if got := staticErrorLines(staticViaInstanceDiagnostics(t, source)); len(got) != 0 {
		t.Fatalf("unexpected static-via-instance errors:\n%s", strings.Join(got, "\n"))
	}
}
