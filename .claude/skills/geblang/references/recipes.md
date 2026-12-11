# Geblang recipes

<!-- doctest:strict -->

Complete programs for common tasks, each run on both backends by the
toolchain's test suite. Adapt them rather than translating idioms from other
languages.

## Typed JSON input with validation

Keep `any` at the boundary: parse into classes, catch the specific failures,
and pass only typed values inward.

<!-- doctest:run -->
```gb
import io;
import json;

class LineItem {
    string sku;
    int quantity;
    decimal unitPrice;
}

class Order {
    string id;
    list<LineItem> items;
    ?string note = null;

    func total(): decimal {
        return this.items.reduce((sum, i) => sum + i.unitPrice * i.quantity, 0.0);
    }
}

func readOrder(string text): ?Order {
    try {
        return json.parseAs(text, Order);
    } catch (ParseError e) {
        io.println("malformed JSON at ${e.line}:${e.column}");
    } catch (MissingFieldError e) {
        io.println("incomplete order: ${e.message}");
    } catch (TypeError e) {
        io.println("wrong field type: ${e.message}");
    }
    return null;
}

let order = readOrder(
    '{"id": "A1", "items": [{"sku": "pen", "quantity": 3, "unitPrice": 1.20}, {"sku": "ink", "quantity": 1, "unitPrice": 4.5}]}'
);
if (order != null) {
    io.println("${order.id}: ${order.items.length()} items, total ${order.total().format(2)}");
}
readOrder('{"id": "A2", ');
readOrder('{"items": []}');
```

```text
A1: 2 items, total 8.10
malformed JSON at 1:13
incomplete order: Order.id is required
```

## Database rows mapped to classes

Portable placeholders, a migration list, a transaction that rolls back on
error, and rows mapped straight onto a class.

<!-- doctest:run -->
```gb
import db;
import io;

class Account {
    int id;
    string owner;
    int balanceCents;
}

func open(): db.Connection {
    let conn = db.Connection("sqlite", ":memory:");
    conn.migrate([
        {
            "id": "001-accounts",
            "sql": "create table accounts (id integer primary key, owner text not null, balance_cents integer not null)",
        },
    ]);
    return conn;
}

func transfer(db.Connection conn, int fromId, int toId, int cents): void {
    let tx = conn.begin();
    try {
        let from = tx.queryOne(Account, "select * from accounts where id = ?", fromId) as Account;
        if (from.balanceCents < cents) {
            throw ValueError("insufficient funds in account ${fromId}");
        }
        tx.exec("update accounts set balance_cents = balance_cents - :c where id = :id", {
            "c": cents,
            "id": fromId,
        });
        tx.exec("update accounts set balance_cents = balance_cents + :c where id = :id", {
            "c": cents,
            "id": toId,
        });
        tx.commit();
    } catch (Error e) {
        tx.rollback();
        throw e;
    }
}

let conn = open();
conn.exec("insert into accounts (owner, balance_cents) values (?, ?)", "ada", 5000);
conn.exec("insert into accounts (owner, balance_cents) values (?, ?)", "alan", 1000);
transfer(conn, 1, 2, 1500);
try {
    transfer(conn, 2, 1, 999999);
} catch (ValueError e) {
    io.println(e.message);
}
for (a in conn.query("select * from accounts order by id").mapTo(Account)) {
    io.println("${a.owner}: ${a.balanceCents}");
}
```

```text
insufficient funds in account 2
ada: 3500
alan: 2500
```

## A CLI tool with options

`cli.parseArgs` never throws: check `error`, print help, and return an exit
code from `main`. Bundle it with `geblang build --entry <module> --out app`.

<!-- doctest:run -->
```gb
import cli;
import io;

let SPEC = {
    "name": {"type": "string", "short": "n", "required": true, "help": "who to greet"},
    "times": {"type": "int", "short": "t", "default": 1, "min": 1, "max": 5},
    "shout": {"type": "bool", "short": "s"},
};

func run(list<string> args): int {
    let opts = cli.parseArgs(args, SPEC);
    if (opts["error"] != null) {
        io.stderrPrintln("error: ${opts["error"]}");
        return 2;
    }
    let greeting = "hello, ${opts["name"]}";
    if (opts["shout"] as bool) {
        greeting = greeting.upper();
    }
    for (i in 1..(opts["times"] as int)) {
        io.println(greeting);
    }
    return 0;
}

io.println(run(["-n", "Ada", "-t2", "-s"]));
io.println(run(["--times", "9"]));
```

```text
HELLO, ADA
HELLO, ADA
0
2
```

In a real program, `export func main(list<string> args): int { return
run(args); }` in a module makes it runnable with `geblang -m` and buildable
with `geblang build`.

## A worker pool over channels with clean shutdown

One producer owns and closes the jobs channel; each worker drains it; the main
task waits for every worker before closing the results channel. Await every
task you start so errors surface.

<!-- doctest:run -->
```gb
import io;
import async;
import async.channel as ch;

func work(int n): int {
    return n * n;
}

let jobs = ch.Channel<int>(8);
let results = ch.Channel<int>(8);

let producer = async.run(func(): void {
    for (n in 1..10) {
        jobs.send(n);
    }
    jobs.close();
});

list<Task> workers = [];
for (w in 1..3) {
    workers.push(async.run(func(): void {
        for (n in jobs) {
            results.send(work(n));
        }
    }));
}

let closer = async.run(func(): void {
    await producer;
    await async.all(workers);
    results.close();
});

let total = 0;
for (r in results) {
    total += r;
}
await closer;
io.println(total);
```

```text
385
```

For plain fan-out over a list, `async.tasks` is shorter:
`tasks.map(items, fn, {"concurrency": 4})` returns results in input order.

## Errors: hierarchy, wrapping and cleanup

<!-- doctest:run -->
```gb
import io;
import errors;
import option;

class AppError extends RuntimeError {}

class NotFound extends AppError {
    string key;
    func NotFound(string key) {
        parent("no entry for ${key}");
        this.key = key;
    }
}

dict<string, int> inventory = {"pen": 3};

func stock(string sku): int {
    let n = inventory.get(sku);
    if (n == null) {
        throw NotFound(sku);
    }
    return n as int;
}

func maybeStock(string sku): option.Option {
    return inventory.hasKey(sku) ? option.some(inventory[sku]) : option.none();
}

func report(string sku): string {
    defer io.println("checked ${sku}");
    try {
        return "${sku}: ${stock(sku)}";
    } catch (NotFound e) {
        let wrapped = errors.wrap(e, "report failed");
        io.println(wrapped.message);
        io.println(errors.is(wrapped, "NotFound"));    # class name as a string
        return "${sku}: missing";
    }
}

io.println(report("pen"));
io.println(report("ink"));
io.println(maybeStock("ink").unwrapOr(0));
```

```text
checked pen
pen: 3
report failed: no entry for ink
true
checked ink
ink: missing
0
```

Catch the narrowest class you can handle and let the rest propagate. `finally`
and `defer` run on every exit path; `FatalError` cannot be caught.
