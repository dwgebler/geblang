package bytecode_test

import "testing"

const rowMapperTypes = `import io;
import db;
import datetime;

enum Status: string { Active = "active", Closed = "closed" }
enum Level { Low, High }
enum Code: int { Ok = 200, Missing = 404 }

class Addr { string city; }

class Base { int id; }

class User extends Base {
    @Column("full_name")
    string name;
    ?string email;
    int score = 5;
    Status status;
    Level level;
    Code code;
    ?Addr addr;
    list<Addr> addrs;
    datetime.Instant createdAt;
    decimal balance;
    bool active;
    bytes avatar;
    float ratio;
    dict<string, int> counts;
}

let conn = db.Connection("sqlite", ":memory:");
conn.exec("create table users (id integer, full_name text, email text, status text, level text, code integer, addr text, addrs text, created_at datetime, balance text, active integer, avatar blob, ratio real, counts text, extra text)");
conn.exec("insert into users values (1, 'Ada', null, 'active', 'High', 404, '{\"city\": \"London\"}', '[{\"city\": \"Paris\"}]', '2026-01-31 10:20:30.5', '12.345678901234567890', 1, x'0102', 0.5, '{\"a\": 1}', 'x')");
`

func TestParityDBRowMapperConvertsFieldTypes(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, rowMapperTypes+`
for (u in conn.query("select * from users").as(User)) {
    io.println([u.id, u.name, u.email, u.score, u.status, u.level, u.code, u.addr.city, u.addrs[0].city, u.createdAt, u.active, u.avatar, u.ratio, u.counts]);
    io.println([u.balance == 12.345678901234567890, u.status == Status.Active, u instanceof Base, typeof(u)]);
}
io.println(conn.query("select * from users").mapTo(User).length());
io.println(conn.queryOne(User, "select * from users where id = ?", 1).name);
io.println(conn.queryOne(User, "select * from users where id = ?", 2));
`)
	want := "[1, \"Ada\", null, 5, Status.Active, Level.High, Code.Missing, \"London\", \"Paris\", <datetime.Instant 1769854830.5>, true, 0102, 0.5, {\"a\": 1}]\n[true, true, true, User]\n1\nAda\nnull\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator=%q VM=%q want %q", ev, vm, want)
	}
}

func TestParityDBRowMapperErrors(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, rowMapperTypes+`
try {
    conn.query("select id from users").mapTo(User);
} catch (ValueError e) {
    io.println(e.message);
}
try {
    conn.query("select 1 as id, 'Ada' as full_name, 'bogus' as status, 'Low' as level, 200 as code, '[]' as addrs, 0 as created_at, 1 as balance, 0 as active, x'00' as avatar, 1 as ratio, '{}' as counts").mapTo(User);
} catch (TypeError e) {
    io.println(e.message);
}
try {
    conn.query("select null as id, 'Ada' as full_name, 'closed' as status, 'Low' as level, 200 as code, '[]' as addrs, 0 as created_at, 1 as balance, 0 as active, x'00' as avatar, 1 as ratio, '{}' as counts").mapTo(User);
} catch (TypeError e) {
    io.println(e.message);
}
try {
    conn.query("select * from users").as("User");
} catch (TypeError e) {
    io.println(e.message);
}
io.println(conn.queryOne("select count(*) as n from users")["n"]);
`)
	want := "db: cannot map rows to User: field active has no column (expected \"active\")\n" +
		"db: cannot map column \"status\" to User.status: cannot convert string \"bogus\" to Status\n" +
		"db: cannot map column \"id\" to User.id: column is NULL but the field is not nullable\n" +
		"Rows.as expects a class, got string\n1\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator=%q VM=%q want %q", ev, vm, want)
	}
}

func TestParityDBRowMapperNamingAndContexts(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import db;

class Row {
    int userId;
    string createdAt;
    @Column("label")
    string title;
    ?int missing;
    string fallback = "none";
}

class Point {
    int x;
    int y;
    func Point(int x, int y) {
        this.x = x * 10;
        this.y = y;
    }
}

let conn = db.Connection("sqlite", ":memory:");
conn.exec("create table r (user_id integer, userId integer, created_at text, label text, title text)");
conn.exec("insert into r values (1, 2, 'snake', 'from-label', 'from-title')");
let r = conn.queryOne(Row, "select * from r");
io.println([r.userId, r.createdAt, r.title, r.missing, r.fallback]);
let p = conn.queryOne(Point, "select 1 as x, 2 as y");
io.println([p.x, p.y]);
let tx = conn.begin();
io.println(tx.queryOne(Row, "select * from r").title);
io.println(tx.query("select * from r").mapTo(Row)[0].userId);
io.println(tx.queryOne(Row, "select * from r where 1 = 0"));
tx.rollback();
let st = conn.prepare("select * from r where user_id = ?");
io.println(st.queryOne(Row, 1).createdAt);
io.println(st.queryOne(Row, 9));
io.println(st.queryOne(1)["label"]);
io.println(st.query(1).as(Row).first().userId);
st.close();
let rows = conn.query("select * from r").as(Row);
while (rows.next()) {
    io.println(rows.row().title);
}
io.println(rows.row());
`)
	want := "[2, \"snake\", \"from-label\", null, \"none\"]\n[10, 2]\nfrom-label\n2\nnull\nsnake\nnull\nfrom-label\n2\nfrom-label\nnull\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator=%q VM=%q want %q", ev, vm, want)
	}
}

func TestParityDBRowMapperCrossModule(t *testing.T) {
	modules := map[string]string{"rowmodels.gb": `module rowmodels;

import datetime;

export enum Tier: string {
    Free = "free";
    Pro = "pro";
}

export class Entity {
    int id;
    datetime.Instant createdAt;
}

export class Account extends Entity {
    string ownerName;
    Tier tier;
    ?string note;
}
`}
	ev, vm := parityModuleOutputs(t, modules, `import io;
import db;
import rowmodels;
from rowmodels import Entity, Tier;

class Local extends Entity {
    Tier tier;
}

let conn = db.Connection("sqlite", ":memory:");
conn.exec("create table a (id integer, created_at text, owner_name text, tier text)");
conn.exec("insert into a values (7, '2026-02-01T00:00:00Z', 'Grace', 'pro')");
let acct = conn.queryOne(rowmodels.Account, "select * from a");
io.println([acct.id, acct.createdAt, acct.ownerName, acct.tier, acct.note, acct.tier == rowmodels.Tier.Pro]);
let local = conn.query("select * from a").mapTo(Local)[0];
io.println([local.id, local.tier, local instanceof Entity, local.tier == Tier.Pro]);
`)
	want := "[7, <datetime.Instant 1769904000>, \"Grace\", Tier.Pro, null, true]\n[7, Tier.Pro, true, true]\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator=%q VM=%q want %q", ev, vm, want)
	}
}
