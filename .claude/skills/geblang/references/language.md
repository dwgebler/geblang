# Geblang language reference

<!-- doctest:strict -->

Every example here is run on both backends by the toolchain's test suite.
Each section links its manual chapter for the full rules.

## Files, modules and imports

```text
# line comment            /* block comment */            /** doc block */
```

`//` is integer division, never a comment. A module file declares its name and
exports its public surface; everything else is private to the module. There
are no `public`/`private` modifiers.

<!-- doctest:file shapes.gb -->
```gb
module shapes;

func square(int n): int {
    return n * n;
}

export const int SIDES = 4;

export func area(int side): int {
    return square(side);
}
```

<!-- doctest:run -->
```gb
import io;
import shapes;
import shapes as sh;
from shapes import area as squareArea;

io.println(shapes.area(3));
io.println(sh.SIDES);
io.println(squareArea(4));
```

```text
9
4
16
```

- Import every module you use, stdlib included. Using `json.parse` without
  `import json;` is a compile error.
- Stdlib modules need no path. Local modules resolve from the importing file's
  directory and the manifest's `source` / `paths` / `dependencies`.
- Never name a file after a stdlib module it imports: the local file wins.
- `geblang -m app.main args` runs a module's exported
  `main(list<string> args)`.

Manual: [modules-packages](https://geblang.com/docs/modules-packages.html)

## Variables, types and numbers

Primitives: `int` (arbitrary precision), `decimal` (exact base 10), `float`
(IEEE 754), `string` (UTF-8), `bool`, `bytes`, `null`, `any`. `?T` is
nullable; `type Name = T;` declares an alias.

<!-- doctest:run -->
```gb
import io;

let count = 3;                    # inferred int
decimal price = 9.99;             # floating literals are decimal
float ratio = 0.5f;               # f suffix for float
?string nickname = null;
const int LIMIT = 10;
type UserId = string;
UserId id = "u-1";

io.println(10 ** 20 * 10);        # ints never overflow
io.println(7 / 2);                # / always gives decimal
io.println(7 // 2);               # integer (floor) division
io.println((7 / 2) as int);       # cast truncates
io.println(0.1 + 0.2);            # decimal arithmetic is exact
io.println(0.1f + 0.2f == 0.3f);
io.println(price * count);
io.println(ratio * 2.0f);          # whole floats print without ".0"
io.println(nickname ?? "anon");
io.println("${id} ${LIMIT}");
```

```text
1000000000000000000000
3.5
3
3
0.3
false
29.97
1
anon
u-1 10
```

- Decimal and float never mix implicitly: `price * ratio` is an error; cast
  one side with `as float` or `as decimal`. A `float` field rejects `0.0`;
  write `0.0f`. Integer values convert to either.
- Decimals print up to 10 places with trailing zeros dropped but keep one
  (`1.0`, `12.5`). Floats print in Go's shortest form: `1.0f` prints `1` and
  `1e8f` prints `1e+08`.
  `d.format(n)` returns a string with exactly `n` places, rounding half away
  from zero; `d.round(n)` and `d.truncate(n)` return decimals.
- Casts: `as int`, `as string`, `as decimal`, `as float`, `as bool`. `as` is
  CHECKED: a wrong runtime type throws. Test first with `instanceof`.
- `typeof(x)` (parentheses required) returns the runtime type name. `x.type` does
  too, unless the class has a field named `type`.

<!-- doctest:run -->
```gb
import io;

decimal total = 1.245;
io.println(total.format(2));
io.println(total.round(1));
io.println(total.truncate(2));
io.println("${3.14159:.2f} ${42:04d}");
io.println(typeof(1.5));
io.println(typeof(1.5f));
any v = "text";
if (v instanceof string) {
    io.println((v as string).upper());
}
```

```text
1.25
1.2
1.24
3.14 0042
decimal
float
TEXT
```

Manual: [types](https://geblang.com/docs/types.html)

## Strings

Double quotes interpolate `${expr}` (with an optional format spec) and read
escapes (`\n`, `\t`, `\e`, `\u{1F600}`). Single quotes are raw. `+` joins
strings only: `"n=" + 5` is an error; interpolate or cast.

<!-- doctest:run -->
```gb
import io;

let name = "geblang";
io.println("hi ${name.upper(1)}");
io.println('raw ${name}\n');
io.println("a,b,,c".split(","));
io.println("  pad ".trim() + "|" + "7".padStart(3, "0"));
io.println("7".padStart(width: 3, pad: "0"));
io.println("Hello World".snakeCase());
io.println("x".repeat(3));
io.println(name[0:3] + name[-4:]);
io.println(name.contains("bla") && name.startsWith("geb"));
io.println("42".isInt());
io.println("42".toInt() + 1);
```

```text
hi Geblang
raw ${name}\n
["a", "b", "", "c"]
pad|007
007
hello_world
xxx
geblang
true
true
43
```

Built-in methods on strings, numbers, lists, dicts, sets and bytes accept
named arguments by their documented parameter names. The full method list is
in the text manual page.

Manual: [text](https://geblang.com/docs/stdlib/text.html),
[syntax-basics](https://geblang.com/docs/syntax-basics.html)

## Collections

`list<T>` (`T[]` is an alias), `dict<K, V>` and `set<T>`. A brace literal with
`key: value` pairs is a dict and without them a set; bare `{}` is an empty
dict unless the target is typed `set<T>`. Dicts keep insertion order.

<!-- doctest:run -->
```gb
import io;

list<int> xs = [3, 1, 2];
let ys = xs.sort();               # sorts in place and returns xs
io.println(xs is ys);
let zs = xs.sorted((a, b) => b - a);   # copy
io.println("${xs} ${zs}");
xs.push(4).push(5);               # mutators chain
io.println(xs);
io.println(xs.takeLast());         # pop() returns the list; takeLast() the element
io.println(xs[1:3]);
io.println(xs[-1]);

dict<string, int> ages = {"ada": 36, "alan": 41};
ages["grace"] = 85;
for (k, v in ages) {
    io.println("${k}=${v}");
}
io.println(ages.get("bob") ?? 0);    # get returns null when absent
io.println(ages.hasKey("ada"));

set<string> tags = {};
tags.add("a");
tags.add("a");
io.println(tags.length());
io.println(typeof({}));
```

```text
true
[1, 2, 3] [3, 2, 1]
[1, 2, 3, 4, 5]
5
[2, 3]
4
ada=36
alan=41
grace=85
0
true
1
dict
```

- Mutators work in place and return the receiver: `push`, `pop`, `shift`,
  `prepend`, `insert`, `removeAt`, `remove`, `reverse`, `sort`, `sortBy`,
  `fill`, `clear`. To get the removed element use `takeLast()`,
  `takeFirst()` or `takeAt(i)`. Copies: `sorted()`, `reversed()`, `copy()`
  (shallow), `deepCopy()`.
- Collections are shared by reference when passed or assigned (no PHP-style
  copy-on-write).
- An arrow passed straight to a list callback method may leave its parameter
  types out; they come from the element type. Dict and set callbacks, and
  arrows anywhere else, need typed parameters.
- Callback predicates (`filter`, `find`, `any`, `all`, `count`, `partition`,
  `takeWhile`, ...) must return `bool`; a truthy non-bool is a `TypeError`.

<!-- doctest:run -->
```gb
import io;

let words = ["pear", "fig", "apple"];
io.println(words.map((w) => w.length()));
io.println(words.filter((w) => w.length() > 3));
io.println(words.sortBy((w) => w.length()));    # sorts words in place
io.println(words.reduce((acc, w) => acc + w.length(), 0));
io.println(words.reduce(initial: 0, combine: (acc, w) => acc + w.length()));
io.println(words.groupBy((w) => w.length()));
io.println([x * x for x in 1..5 if x % 2 == 1]);
io.println({w: w.length() for w in words});

dict<string, int> stock = {"fig": 0, "pear": 4};
io.println(stock.filter((string k, int v) => v > 0));
io.println(stock.mapValues((int v) => v * 10));
```

```text
[4, 3, 5]
["pear", "apple"]
["fig", "pear", "apple"]
12
12
{3: ["fig"], 4: ["pear"], 5: ["apple"]}
[1, 9, 25]
{"fig": 3, "pear": 4, "apple": 5}
{"pear": 4}
{"fig": 0, "pear": 40}
```

Manual: [collections](https://geblang.com/docs/stdlib/collections.html),
[types](https://geblang.com/docs/types.html)

## Control flow and match

<!-- doctest:run -->
```gb
import io;

for (i in 1..3) {                  # inclusive range
    io.print(i);
}
for (i in 0..<3) {                 # exclusive end
    io.print(i);
}
io.println("");
for (let int i = 0; i < 2; i++) {
    io.print(i);
}
io.println("");
for (i in 3..1 by -1) {             # a descending literal needs a negative step
    io.print(i);
}
io.println((3..1).toList());        # step defaults to 1, so this is empty
let n = 0;
while (true) {                     # no do/while: break out of a loop instead
    n += 1;
    if (n == 3) {
        break;
    }
}
io.println(n >= 3 ? "done" : "not yet");
io.println(range(1, 9, 4));
io.println(zrange(3));

func describe(any x): string {
    return match (x) {
        case int i if (i > 0) => "positive ${i}";
        case int i => "int ${i}";
        case ["go", d] => "go ${d}";
        case [a, b] => "pair ${a},${b}";
        case string s => "string ${s}";
        default => "other";
    };
}

io.println([
    describe(5),
    describe(-1),
    describe(["go", "north"]),
    describe([1, 2]),
    describe("x"),
    describe(1.5),
]);
```

```text
123012
01
321[]
done
[1, 5, 9]
[0, 1, 2]
["positive 5", "int -1", "go north", "pair 1,2", "string x", "other"]
```

- `match` arms use `=>`; a guard is `if (cond)` after the pattern. Patterns
  match a type (binding a name), a literal, a list shape or an enum variant.
  A `match` expression with no matching arm and no `default` throws
  `MatchError`.
- There are no labelled loops; `break` and `continue` act on the innermost
  loop.
- `range(start, end, step?)` returns an eager inclusive list and counts down
  when `start > end`; the literal `a..b` does not (write `by -1`).
- `defer expr;` runs at function exit, last registered first.

Manual: [control-flow](https://geblang.com/docs/control-flow.html)

## Null handling

<!-- doctest:run -->
```gb
import io;

class Profile {
    ?string bio = null;
}

class User {
    ?Profile profile = null;
}

func lookup(string id): ?string {
    return id == "1" ? "Ada" : null;
}

?string name = lookup("1");
if (name != null) {
    io.println(name.length());     # narrowed to string here
}
io.println(lookup("2") ?? "anonymous");
let u = User();
io.println(u.profile?.bio ?? "no bio");
```

```text
3
anonymous
no bio
```

Manual: [types](https://geblang.com/docs/types.html)

## Functions

<!-- doctest:run -->
```gb
import io;

func greet(string name, string greeting = "Hello"): string {
    return "${greeting}, ${name}";
}

func sum(int first, int ... rest): int {
    return rest.reduce((acc, n) => acc + n, first);
}

func add(int a, int b): int {
    return a + b;
}

func add(string a, string b): string {    # overloads resolve by arity and type
    return a + b;
}

io.println(greet("Ada"));
io.println(greet("Ada", greeting: "Hi"));
io.println(greet(...{"name": "Alan"}));    # dict spread to named arguments
io.println(sum(1, 2, 3));
io.println(sum(...[4, 5]));
io.println(add("a", "b"));

let add10 = add(_, 10);                    # partial application
io.println(add10(5));
io.println(5 |> add(1));                   # pipe: add(5, 1)

let twice = (int n) => n * 2;
let block = (int a, int b) => {
    let s = a + b;
    return s * 2;
};
io.println(twice(4) + block(1, 2));

list<callable> counters = [];
for (i in 1..3) {
    counters.push(func(): int { return i; });   # each for-in pass has its own i
}
io.println(counters.map((f) => f()));
list<callable> shared = [];
for (let i = 1; i <= 3; i += 1) {
    shared.push(func(): int { return i; });     # a C-style counter is one binding
}
io.println(shared.map((f) => f()));
```

```text
Hello, Ada
Hi, Ada
Hello, Alan
6
9
ab
15
6
14
[1, 2, 3]
[4, 4, 4]
```

- Defaults, named arguments, variadics, spread and `_` partials work in every
  call context: functions, closures, methods, static methods, constructors,
  native module functions and built-in methods.
- Closures capture variables by reference.
- `func(int x): bool` is a signature type, usable wherever a type goes
  (parameters, returns, fields, `list<func(int): bool>`, `?func(int): int`).
  Passed functions, arrows, bound methods and `__invoke` objects are checked
  against it; an untyped arrow in such a slot takes its parameter types.
  Group a callable union member: `(func(int): int) | string`.
- Arrow functions take no defaults or variadics. Use `func(...)` literals for
  those.

Manual: [functions-callables](https://geblang.com/docs/functions-callables.html)

## Generics

<!-- doctest:run -->
```gb
import io;
import reflect;

interface Scored {
    func score(): int;
}

class Player implements Scored {
    string name;
    int points;
    func Player(string name, int points) {
        this.name = name;
        this.points = points;
    }
    func score(): int {
        return this.points;
    }
}

class Box<T> {
    T item;
    func Box(T item) {
        this.item = item;
    }
    func get(): T {
        return this.item;
    }
}

func best<T implements Scored>(list<T> items): T {
    return items.sortBy((T i) => -i.score())[0];
}

func head<T>(list<T> xs): T {
    return xs[0];
}

let b = Box<string>("x");
io.println(b.get());
io.println(b instanceof Box<string>);
io.println(reflect.typeBindings(b));
io.println(head([7, 8]));
io.println(best([Player("a", 3), Player("b", 9)]).name);
any raw = 42;
try {
    Box<string>(raw);
} catch (TypeError e) {
    io.println("TypeError");
}
```

```text
x
true
{"T": "string"}
7
b
TypeError
```

Generics are reified: type arguments are checked at run time, and inside
generic code `T` can be used wherever a class reference is accepted
(`json.parseAs(text, T)`, `T(...)`). Constraints combine interface, class and
primitive leaves with `|` and `&`: `<T implements string|int>`.

Manual: [types](https://geblang.com/docs/types.html)

## Classes

<!-- doctest:run -->
```gb
import io;

class Counter {
    int value;
    list<string> log = [];
    static int created = 0;
    static const string KIND = "counter";

    func Counter(int start = 0) {
        this.value = start;
        Counter.created += 1;
    }

    func bump(): int {
        this.value++;
        return this.value;
    }

    static func total(): int {
        return Counter.created;
    }
}

class LabelledCounter extends Counter {
    string label;

    func LabelledCounter(string label) {
        parent(10);                       # parent constructor
        this.label = label;
    }

    func bump(): int {
        return parent.bump() + 100;       # parent method
    }

    func ~LabelledCounter() {             # destructor
        io.println("bye ${this.label}");
    }
}

let c = Counter();
c.bump();
let l = LabelledCounter("L");
io.println([c.value, l.bump(), Counter.total(), Counter.KIND]);
io.println(l instanceof Counter);
```

```text
[1, 111, 2, "counter"]
true
bye L
```

- Instances have only their declared fields: assigning an undeclared field is
  an error. Field defaults (`list<string> log = [];`) are fresh per instance.
- `@abstract` on a class blocks instantiation; on a method it forces
  subclasses to override. `@immutable` makes fields set-once in the
  constructor.
- `func __clone(): void` adjusts a copy made by `clone.deep` / `deepCopy()`.
- An override (same name and parameter types) may narrow its parent's return
  type (subclass, `int` for `?int`, anything for `any`) but not change it; an
  override returning `any`, no type, `?T` for `T`, or `int` for `decimal` is a
  compile-time error. Methods with wrapping decorators are exempt.

Manual: [classes-interfaces](https://geblang.com/docs/classes-interfaces.html)

## Operator overloading (dunders)

<!-- doctest:run -->
```gb
import io;

class Money {
    int cents;
    func Money(int cents) {
        this.cents = cents;
    }
    func __add(Money o): Money {
        return Money(this.cents + o.cents);
    }
    func __lt(Money o): bool {
        return this.cents < o.cents;
    }
    func __eq(Money o): bool {
        return this.cents == o.cents;
    }
    func __string(): string {
        return "GBP ${this.cents // 100}.${(this.cents % 100).toString().padStart(2, "0")}";
    }
}

let a = Money(150) + Money(275);
io.println(a);
io.println("${a > Money(100)} ${a == Money(425)}");
io.println(a as string);
```

```text
GBP 4.25
true true
GBP 4.25
```

Dunders: arithmetic `__add __sub __mul __div __intdiv __mod __pow`; ordering
`__lt __lte __gt __gte` (one derives the other three); `__eq`; bitwise
`__bitand __bitor __bitxor __lshift __rshift`; prefix `__not __neg __bitnot`;
`__index`, `__contains` (`in`), `__iter` or `__next`/`__done` (`for-in`),
`__invoke` (makes the object callable), `__call` (unknown method names),
`__clone`; casts `__string __int __float __bool __decimal __bytes` (driving
`as T`, printing and interpolation). The string hook is `__string`, not `toString`.

Manual: [classes-interfaces](https://geblang.com/docs/classes-interfaces.html)

## Interfaces and enums

<!-- doctest:run -->
```gb
import io;

interface Notifier {
    func send(string msg): string;
    func sendAll(list<string> msgs): list<string> {    # default method
        return msgs.map((m) => this.send(m));
    }
}

class Console implements Notifier {
    func send(string msg): string {
        return "> ${msg}";
    }
}

enum Color {
    Red,
    Green,
    Blue
}

enum Status: string {
    Active = "active",
    Closed = "closed"
}

enum Shape {
    Circle(decimal),
    Rect(decimal, decimal)
}

func area(Shape s): decimal {
    return match (s) {
        case Shape.Circle(decimal r) => 3.14 * r * r;
        case Shape.Rect(decimal w, decimal h) => w * h;
    };
}

io.println(Console().sendAll(["a", "b"]));
io.println(Color.values());
io.println(Color.fromName("Green"));
io.println(Status.Active.value);
io.println(Status.from("closed"));
io.println(area(Shape.Rect(2.0, 3.5)));
```

```text
["> a", "> b"]
[Color.Red, Color.Green, Color.Blue]
Color.Green
active
Status.Closed
7.0
```

Enums can declare methods and implement interfaces. `geblang check` warns when
a `match` over an enum misses a variant and has no `default`.

Manual: [classes-interfaces](https://geblang.com/docs/classes-interfaces.html)

## Errors

<!-- doctest:run -->
```gb
import io;
import json;

class InsufficientFunds extends ValueError {
    int shortBy;
    func InsufficientFunds(int shortBy) {
        parent("short by ${shortBy}");
        this.shortBy = shortBy;
    }
}

func withdraw(int balance, int amount): int {
    if (amount > balance) {
        throw InsufficientFunds(amount - balance);
    }
    return balance - amount;
}

try {
    withdraw(10, 25);
} catch (InsufficientFunds e) {
    io.println("${e.class}: ${e.message} (${e.shortBy})");
} finally {
    io.println("checked");
}

try {
    json.parse('{"a": ');
} catch (ParseError e) {
    io.println("bad JSON at line ${e.line}");
}
```

```text
InsufficientFunds: short by 15 (15)
checked
bad JSON at line 1
```

- A catch clause needs a type; it matches that class and its subclasses.
- The built-in classes are `Error`, `RuntimeError`, `ValueError`,
  `TypeError`, `IOError`, `ParseError`, `MatchError`, `ImmutableError`,
  `PermissionError`, `AssertionError`, `TimeoutError`, `TlsError`,
  `CancelledError`, `LimitError`, `MissingFieldError` and `FatalError` (`Error`
  is the base; `TimeoutError` and `TlsError` extend `IOError`, `ParseError`,
  `CancelledError` and `LimitError` extend `RuntimeError`, and
  `MissingFieldError` extends `ValueError`). `ParseError` carries `line`, `column` and `offset`.
  `FatalError`, raised for example when the call depth is exceeded, is not an
  `Error` and cannot be caught.
- Network failures raise `IOError`; database failures raise `RuntimeError`.
  Declare your own subclasses for finer catches.
- `errors.wrap(inner, msg)`, `errors.is(e, "ClassName")` (walks the wrap
  chain), `errors.stackTrace(e)`.
- The `option` and `result` modules model absence and failure without
  exceptions (`option.some(v)`, `option.none()`, `result.ok(v)`,
  `result.err(e)`, `.unwrapOr(default)`).

Manual: [errors](https://geblang.com/docs/errors.html)

## Generators

<!-- doctest:run -->
```gb
import io;

func countdown(int from): generator<int> {
    for (n in from..1 by -1) {
        yield n;
    }
}

for (n in countdown(3)) {
    io.print(n);
}
io.println("");
let g = countdown(2);
io.println([g.next(), g.done(), g.next(), g.next()]);
let lazy = (x * 10 for x in [1, 2, 3] if x > 1);
for (v in lazy) {
    io.print("${v} ");
}
io.println("");
```

```text
321
[2, false, 1, null]
20 30 
```

Every yielded value is checked against `T`. `return;` ends a generator early.
`iterable<T>` accepts anything `for-in` accepts.

Manual: [async-generators](https://geblang.com/docs/async-generators.html)

## Async and concurrency

Tasks run on real threads (goroutines): CPU-bound work scales across cores,
with no event loop and no global lock.

<!-- doctest:run -->
```gb
import io;
import async;
import async.channel as ch;

func square(int n): int {
    return n * n;
}

async func slowDouble(int n): int {
    await async.sleep(5);
    return n * 2;
}

let t1 = async.run(func(): int { return square(3); });
let t2 = slowDouble(4);                  # an async func starts at once
io.println(await async.all([t1, t2]));

let c = ch.Channel<int>(4);
let producer = async.run(func(): void {
    for (i in 1..3) {
        c.send(i);
    }
    c.close();                           # ends the consumer's loop
});
let got = [];
for (v in c) {
    got.push(v);
}
await producer;
io.println(got);
```

```text
[9, 8]
[1, 2, 3]
```

- `async.sleep(ms)` returns a Task: write `await async.sleep(ms);`.
- `async.all`, `async.race`, `async.timeout(task, ms)` (throws
  `TimeoutError`), `async.cancel`; `async.tasks` adds `map` (bounded
  parallelism), `retry`, `settle`, `any` and `parallel`.
- Never mutate a plain list, dict or object from several tasks: a race can
  crash the process. Share state through `store.Store`, pass messages over
  channels, or give each task its own data. A `freeze.deep` value is safe to
  read from any task.
- Give every channel one owner that closes it, and await the tasks you start
  so their errors surface.

Manual: [async-generators](https://geblang.com/docs/async-generators.html),
[async](https://geblang.com/docs/stdlib/async.html)

## Context managers and decorators

<!-- doctest:run -->
```gb
import io;
import file;

io.writeText("notes.txt", "one\ntwo");
with (f = file.open("notes.txt", "r")) {     # closed when the block ends
    io.println(f.readAll().split("\n"));
}

@memoize
func fib(int n): int {
    return n < 2 ? n : fib(n - 1) + fib(n - 2);
}

func logged(callable f): callable {
    return func(int x): int {
        io.println("call ${x}");
        return f(x);
    };
}

@logged
func double(int x): int {
    return x * 2;
}

io.println(fib(60));
io.println(double(4));
```

```text
["one", "two"]
1548008755920
call 4
8
```

A decorator whose name resolves to a function wraps the target. Any other
decorator is metadata that `reflect.decorators(target)` reads. Decorator
arguments may be literals, lists and dicts of literals, class / interface /
enum references, or function literals.

Manual: [functions-callables](https://geblang.com/docs/functions-callables.html),
[reflection](https://geblang.com/docs/reflection.html)

## Reflection

<!-- doctest:run -->
```gb
import io;
import reflect;

class Route {
    string path;
    func Route(string path) {
        this.path = path;
    }
}

class Users {
    int count = 0;

    @Route("/users")
    func list(): list<string> {
        return [];
    }
}

func helper(int n): int {
    return n;
}

io.println(reflect.typeOf(Users()));
io.println(reflect.fields(Users).map((dict<string, any> f) => f["name"]));
io.println(reflect.methods(Users));
let m = reflect.method(Users, "list");
io.println(reflect.decorators(m)[0]["args"]);
io.println(reflect.hasDecorator(m, "Route"));
io.println(reflect.functionName(helper));
io.println(reflect.parameters(helper).map((dict<string, any> p) => p["name"]));
```

```text
Users
["count"]
["list"]
["/users"]
true
helper
["n"]
```

Other entry points: `reflect.classes()` (every loaded class),
`reflect.class("module.Name")`, `reflect.parent(cls)`,
`reflect.interfaces(cls)` (the direct `implements` clause only),
`reflect.enumCases(enum)`, `reflect.typeParameters(cls)`,
`reflect.location(target)`. `dir(value)` lists members and `dump(value)`
prints a value's structure.

Manual: [reflection](https://geblang.com/docs/reflection.html)
