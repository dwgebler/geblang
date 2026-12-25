package bytecode_test

import "testing"

func TestParityRowMapperFillsSetFields(t *testing.T) {
	src := `import db;
import io;
enum Role: string { Admin = "admin", Guest = "guest" }
class Base { set<Role> roles; }
class Member extends Base { ?set<string> tags = null; }
let conn = db.connect("sqlite", ":memory:");
let found = conn.queryOne(Member, "SELECT '[\"admin\",\"admin\"]' AS roles, '[\"b\",\"a\",\"b\"]' AS tags") as Member;
io.println("${found.roles.length()} ${found.roles.contains(Role.Admin)} ${found.tags}");
try {
    conn.queryOne(Member, "SELECT '{}' AS roles");
} catch (TypeError e) {
    io.println(e.message);
}
conn.close();
`
	want := "1 true set{\"a\", \"b\"}\ndb: cannot map column \"roles\" to Member.roles: cannot convert string \"{}\" to set<Role>\n"
	eval, vm := parityOutputsStdlib(t, src)
	if vm != want || eval != want {
		t.Fatalf("vm %q, evaluator %q; want %q", vm, eval, want)
	}
}
