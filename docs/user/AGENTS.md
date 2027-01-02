# Geblang for AI agents

<!-- doctest:strict -->

A single-page reference for coding agents writing Geblang. It covers the rules
that differ from other languages, the whole language with tested examples, the
toolchain and every standard-library module. The Claude Code skill shipped in
the toolchain repository (`.claude/skills/geblang/`) splits the same content
into files loaded on demand, and adds per-module signature cards and recipes.

Geblang is a statically-typed scripting language for backend services, CLIs,
scripts and tests. Files end in `.gb`. Two backends run every program and must
print the same output: the bytecode VM (`geblang run`, `geblang test`,
`geblang build`) and a tree-walking evaluator (`--disable-vm`,
`geblang test --runtime evaluator`). Report a difference as a bug instead of
working around it.

## Looking things up

Check in this order; never guess a name, dunder or convention from another
language (the string-cast hook is `__string`, not `toString`).

1. **The installed toolchain** always matches the user's version.
   `geblang --version`; `geblang help <topic>` for a command; `geblang doc
   <file-or-dir>` for signatures of Geblang source (the user's code and
   packages); `dir(module)` lists a module's members; `typeof(x)` and `dump(x)`
   inspect a value. To settle a question, write a five-line script and run
   `geblang check --strict probe.gb` or `geblang probe.gb`.
2. **The online manual at <https://geblang.com/docs/>** documents the latest
   release: full signatures, options and examples for every module. If
   `geblang --version` is older, a feature in the manual may not exist yet;
   check the [release notes](18-release-notes.md).

| Topic | Page |
|---|---|
| Syntax, types, control flow | [syntax-basics](02-syntax-basics.md), [types](03-types.md), [unions-casts](03b-unions-casts.md), [generics](03a-generics.md), [control-flow](04-control-flow.md) |
| Functions, classes, modules | [functions-callables](05-functions-callables.md), [closures-callables](05a-closures-callables.md), [classes-interfaces](06-classes-interfaces.md), [inheritance-interfaces](06a-inheritance-interfaces.md), [enums](06d-enums.md), [special-methods](06c-special-methods.md), [decorators](06b-decorators.md), [modules-packages](07-modules-packages.md), [packages](07a-packages.md) |
| Errors, async, generators | [errors](08-errors.md), [async-generators](09-async-generators.md), [channels-shared-state](09a-channels-shared-state.md), [generators](09b-generators.md) |
| Testing, tooling, building | [testing](10-testing.md), [tooling-examples](12-tooling-examples.md), [bundling](13-bundling.md), [deployment](16-deployment.md) |
| Reflection | [reflection](17-reflection.md) |
| Standard library | [stdlib index](stdlib/00-index.md), one page per module group |

## Gotchas

1. **`//` is integer (floor) division, NOT a comment.** Comments are `#` and
   `/* ... */`; `/** ... */` is a doc block.
2. **`/` always yields `decimal` (or `float`)**: `7 / 2` is `3.5`, and
   `int n = a / b;` is a compile error. Use `a // b` or `(a / b) as int`.
3. **Floating literals are `decimal`.** `1.5` is a decimal; `1.5f` or
   `x as float` is an IEEE float. Decimal and float do not mix without a cast,
   and a `float` field rejects `0.0` (write `0.0f`).
4. **`parent(args)` calls the parent constructor, `parent.m(args)` a parent
   method.** There is no `super`.
5. **List mutators change the list in place and return it**: `push`, `pop`,
   `shift`, `insert`, `remove`, `sort`, `sortBy`, `reverse` and friends.
   `let ys = xs.sort();` makes `ys` the same list as `xs`, and `xs.pop()`
   returns `xs`, not the element (use `takeLast()`). `sorted()`,
   `reversed()`, `copy()` and `deepCopy()` copy.
6. **Objects only have declared fields.** Assigning `obj.extra = 1` to an
   undeclared field is an error. Declare every field in the class body.
7. **`as` is a checked cast that throws, not a type test.** Test with
   `instanceof`, then cast: `if (v instanceof Foo) { (v as Foo).m(); }`.
8. **Only double quotes interpolate**: `"hi ${name}"`. Single quotes are raw.
   `+` does not coerce: `"n=" + 5` is an error; interpolate or cast.
9. **`is` is identity, `==` is value**: `[1] == [1]` is true, `[1] is [1]`
   is false.
10. **Import every module you use**, stdlib included (`import io;`). Never
    name a source file after a stdlib module it imports: the local file wins.
11. **`io.open` returns an opaque `io.FileHandle`, not an int.** For an object
    with methods and `with` auto-close, use `file.open(path, mode)`.
12. **`async.sleep(ms)` returns a Task**; `await async.sleep(ms);` pauses.
    Never mutate a plain list, dict or object from several tasks; use
    `store.Store`, channels, or one owner.
13. **Arrow parameters need types** (`(int n) => n * 2`) except when the arrow
    is passed straight to a typed collection's callback (`xs.map((x) => x * 2)`).
    Callback predicates (`filter`, `any`, `find`, ...) must return `bool`.
14. **Catch clauses need a type**: `catch (Error e)`. `Error` is the base;
    malformed `json`/`yaml`/`toml`/`xml`/`csv` input throws `ParseError`.
15. **`type` is a keyword** (`type UserId = string;`) and cannot name a
    variable or parameter. Any reserved word can name a field: `event.type` is
    the field if the class has one, else the type (`typeof(x)` always). There is no `do`/`while` loop and no `public`/`private`: module
    `export` is the visibility boundary.
16. **Decimals print short** (`12.5`, `1.0`); floats print in shortest form
    (`1.0f` prints `1`). For fixed places use `d.format(2)` (rounds half away
    from zero) or `"${d:.2f}"`.
17. **A descending range literal is empty**: `3..1` has step 1. Write
    `3..1 by -1`; `range(3, 1)` (an eager list) does count down.

<!-- doctest:run -->
```gb
import io;

let xs = [3, 1, 2];
let ys = xs.sort();               # same list, now sorted
io.println(xs is ys);
io.println(7 / 2);
io.println(7 // 2);
io.println(typeof(1.5));
io.println(typeof(1.5f));
io.println("${(2.345).format(2)} and ${[1] == [1]}");
```

```text
true
3.5
3
decimal
float
2.35 and true
```

## Workflow

After writing or changing Geblang code:

1. `geblang check --strict <path>` and fix every diagnostic, including
   pre-existing ones in files you touched.
2. `geblang fmt <path>` (`--check` to list unformatted files without writing).
3. `geblang test <path>` runs `*_test.gb` files on the VM. For anything subtle
   (casts, numeric types, closures, async, cross-module classes) also run
   `geblang test --runtime evaluator <path>` or `geblang --disable-vm file.gb`
   and confirm the output matches.

## Language

### Files, modules and imports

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

Manual: [modules-packages](07-modules-packages.md)

### Variables, types and numbers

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
- `typeof(x)` (parentheses required) returns the runtime type as a `Type`
  value that prints as its name and compares equal to `int`, `"int"`, etc.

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

Manual: [types](03-types.md)

### Strings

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

Manual: [text](stdlib/09-text.md),
[syntax-basics](02-syntax-basics.md)

### Collections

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

Manual: [collections](stdlib/08-collections.md),
[types](03-types.md)

### Control flow and match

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

Manual: [control-flow](04-control-flow.md)

### Null handling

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

Manual: [types](03-types.md)

### Functions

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

Manual: [functions-callables](05-functions-callables.md),
[closures-callables](05a-closures-callables.md)

### Generics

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

Manual: [generics](03a-generics.md)

### Classes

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

Manual: [classes-interfaces](06-classes-interfaces.md)

### Operator overloading (dunders)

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

Manual: [special-methods](06c-special-methods.md)

### Interfaces and enums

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

Manual: [inheritance-interfaces](06a-inheritance-interfaces.md),
[enums](06d-enums.md)

### Errors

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

Manual: [errors](08-errors.md)

### Generators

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

Manual: [generators](09b-generators.md)

### Async and concurrency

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

Manual: [async-generators](09-async-generators.md),
[channels-shared-state](09a-channels-shared-state.md),
[async](stdlib/05-async.md)

### Context managers and decorators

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

Manual: [special-methods](06c-special-methods.md),
[decorators](06b-decorators.md),
[reflection](17-reflection.md)

### Reflection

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

Manual: [reflection](17-reflection.md)

## geblang test and the test framework

```sh
geblang test <file-or-dir>...                  # finds *_test.gb recursively (not in vendor/), runs on the VM
geblang test --runtime evaluator <path>        # same suite on the evaluator
geblang test --jobs 4 <path>                   # up to 4 files at once, each in its own process
geblang test --tag integration <path>          # only @tag("integration") methods (repeatable)
geblang test --class UserTest --method login <path>
geblang test --filter 'User*.login*' <path>     # Class.method glob, case-insensitive (repeatable)
geblang test --verbose <path>                  # PASS/FAIL per method
geblang test --format teamcity <path>          # JetBrains service messages
geblang test --junit out.xml <path>            # also writes JUnit XML, for CI
```

Each run gets its own temp directory (`TMPDIR`). Pass the same `--allow-*`
flags as for `run` when tests touch gated features.

<!-- doctest:check -->
```gb
import test;
import datetime;

func half(int n): int {
    if (n % 2 != 0) {
        throw ValueError("odd: ${n}");
    }
    return n // 2;
}

class Clock {
    func now(): int {
        return datetime.nowUnix();
    }
}

class HalfTest extends test.Test {
    list<int> seen = [];

    func setup(): void {
        this.seen = [];
    }

    @test
    func halvesEvenNumbers(): void {
        for (row in [[4, 2], [0, 0], [-6, -3]]) {
            this.assertEquals(row[1], half(row[0]));
        }
    }

    @test
    @tag("errors")
    func rejectsOddNumbers(): void {
        this.assertThrowsOf(func(): void {
            half(3);
        }, ValueError, "odd");
    }

    @test
    func mocksAndPatches(): void {
        test.mock("datetime", {"nowUnix": func(): int { return 1700000000; }});
        this.assertEquals(1700000000, Clock().now());
        test.patch(Clock, "now", (Clock self) => 42);
        this.assertEquals(42, Clock().now());
    }
}
```

- Tests are methods marked `@test` on a subclass of `test.Test`; the runner
  finds them, so there is no `main` or `test.run()`. Hooks: `setup` /
  `teardown` around each method, `setupClass` / `teardownClass` once per
  class.
- Assertions: `assertEquals(expected, actual)`, `assertNotEquals`,
  `assertTrue`, `assertFalse`, `assertNull`, `assertNotNull`,
  `assertContains(container, needle)`, `assertNotContains`, `assertEmpty`,
  `assertNotEmpty`, `assertGreaterThan(threshold, actual)` (and
  `OrEqual` / `assertLessThan...`), `assertThrows(fn[, substring])`,
  `assertThrowsOf(fn, Class[, substring])`, `fail(msg)`, `skip(reason)`. Each
  assertion takes an optional last message: `assertEquals(5, n, "row 3")`.
  `AssertionError` is not a `RuntimeError`, but a broad `catch (Error e)`
  around an assertion would still hide its failure.
- Table tests: `@test @cases("rows")` runs the method once per row; `rows()` returns
  a list or a dict of rows, each a list (by position) or dict (by name).
- `test.mock(module, {name: fn})` replaces stdlib functions and
  `test.patch(ClassOrObject, method, fn)` replaces methods (the replacement
  takes the receiver first); both are undone after each method.
- `io.captureStdout()` / `io.toString(capture)` capture output in a test;
  `io.withStdin` feeds prompts.
- To test a module's private members, give the test file the same
  `module name;` declaration; it then runs inside the module. A test file
  without a `module` line tests the exported surface through `import`.

## Packages: geblang.yaml, init, install, doc

```yaml
name: myapp
version: 0.1.0
source: src                          # default src/
paths: []
dependencies:
  shared:
    path: ../shared                  # path dependency
  httplib:
    git: github.com/acme/httplib     # git dependency (scheme-less means https)
    version: v1.2.0                  # tag or branch; `latest` = newest semver tag
permissions:                         # capabilities baked into built binaries
  ffi: true
  processControl: true
# restrict:                          # or: run without host access
#   preset: pure
#   limits: {time: 5s, memory: 128M}
```

```sh
geblang init [--name myapp] [--source src]      # write geblang.yaml
geblang install                                 # fetch every dependency into vendor/, pin geblang.lock
geblang install --update                        # re-resolve every dependency and re-pin the lock
geblang install <git-url>[@version] [<name>]    # add one dependency and fetch it
geblang resolve --explain <module>              # why an import resolves where it does
geblang resolve --from <file> --entry <main.gb> <module>  # the file that import loads in that program
geblang doc [--format markdown|json] [--out f] <file-or-dir>   # API docs from doc comments
```

Commit `geblang.lock`; `vendor/` can be regenerated. Tests sit next to the
source as `*_test.gb`.

## geblang build

```sh
geblang build --entry app.main --out build/app [<package-dir>]
geblang build --entry app.main --out build/app --docker --docker-port 8080
geblang build --entry app.main --out build/app --resource templates/
geblang build --entry app.main --out build/app --native     # compiled to machine code; needs Go
```

- `--entry` is a MODULE name, not a file path. That module must
  `export func main()` or `export func main(list<string> args)`, optionally
  returning `int` as the exit code.
- The binary bundles the reachable source, precompiled bytecode, the source
  stdlib and vendored dependencies; it needs no Geblang install. `--resource`
  embeds files the program reads at run time.
- A `main` that takes `args` receives every argument, `--help` and
  `--version` included. The runtime only answers `--geblang-help`,
  `--geblang-version` and `--geblang-notices` as the first argument.
- `--docker` writes a Dockerfile beside the binary. `--native` compiles
  the program's functions to machine code through Go and behaves the same as the plain
  build, for every program. It helps the program's own code, not the time spent in
  libraries or waiting. It needs Go: `geblang build --native --check` says whether the computer is ready.
- Grant capabilities with `--allow-ffi <glob>`, `--allow-onnx`,
  `--allow-process-control`, `--allow-browser`, or the manifest's
  `permissions:`, which applies only to scripts inside the project's module
  roots (for `geblang test`, anywhere under the manifest's directory) and, on Unix, only when the manifest is owned by the current user and
  not group- or world-writable.

## Standard library

### Core runtime, files and OS

| Module | Purpose | Page |
|---|---|---|
| `io` | console output, whole-file read/write, directories, copy/move, stat, temp files, file handles | [io](stdlib/01-io.md) |
| `file` | `File` objects (`file.open(path, mode)`) with methods, line iteration and `with` auto-close | [io](stdlib/01-io.md) |
| `sys` | arguments, environment, exit, platform, signals, `sys.appInfo()`, subprocesses | [sys](stdlib/02-sys.md) |
| `proc` | streaming subprocess handles | [proc](stdlib/02a-proc.md) |
| `process` | own pid/uid; inspect other processes; `kill`/`signal`/`setuid` behind `--allow-process-control` | [sys](stdlib/02-sys.md) |
| `path`, `pathlib` | join, split, normalise, glob; object-style paths | [path](stdlib/03-path.md) |
| `watch` | filesystem change notifications | [watch](stdlib/04-watch.md) |
| `time` | wall-clock ms, monotonic clocks, `sleep` | [dates-times](stdlib/11a-dates-times.md) |
| `datetime` | `Instant`, `Duration`, `Zone`, parse/format, calendar arithmetic | [dates-times](stdlib/11a-dates-times.md) |
| `uuid`, `cron` | UUID generation; cron schedule expressions | [uuid](stdlib/11b-uuid.md), [dates-times](stdlib/11a-dates-times.md) |

### Data formats, text and bytes

| Module | Purpose | Page |
|---|---|---|
| `json`, `yaml`, `toml`, `xml`, `csv`, `msgpack`, `jsonl` | parse / stringify, `parseAs` into typed classes, streaming readers; malformed input throws `ParseError` | [data-formats](stdlib/07-data-formats.md) |
| `serde`, `schema` | format-agnostic serialisation; JSON-Schema-style validation | [data-formats](stdlib/07-data-formats.md), [schema](stdlib/16-data-stores/04-schema.md) |
| `string`, `strings` | string factories, `StringBuilder`, Unicode-aware helpers | [text](stdlib/09-text.md) |
| `strbuilder` | low-level O(n) string accumulation | [text](stdlib/09-text.md) |
| `re`, `pcre` | RE2 regex (`re.compile` returns a reusable `Pattern`, `re.set` for many patterns); PCRE-style regex | [text](stdlib/09-text.md) |
| `markdown`, `template`, `unicode` | Markdown to HTML; text templates; normalisation | [text](stdlib/09-text.md) |
| `html` | HTML parsing, querying and escaping | [html](stdlib/36-html.md) |
| `bytes`, `encoding`, `binary` | byte helpers; base64/hex/URL encoding; binary packing | [bytes](stdlib/10-bytes.md) |
| `compress`, `archive` | gzip/zlib/etc.; zip and tar archives | [bytes](stdlib/10-bytes.md) |
| `i18n`, `locale` | translations; locale-aware number and date formatting | [localization](stdlib/37-localization.md) |
| `barcode` | barcodes and QR codes | [barcode](stdlib/39-barcode.md) |

### Collections and utilities

| Module | Purpose | Page |
|---|---|---|
| `collections` | `groupBy`, `chunk`, `sortBy`, `maxBy`, lazy `lazyMap`/`lazyFilter` over any list | [collection-modules](stdlib/08a-collection-modules.md) |
| `streams`, `seq` | lazy fluent pipelines | [collection-modules](stdlib/08a-collection-modules.md) |
| `deque`, `lrucache`, `priorityq` | double-ended queue; LRU cache; priority queue | [collection-modules](stdlib/08a-collection-modules.md) |
| `freeze`, `clone` | deep immutability (safe to share across tasks); deep copies | [utilities](stdlib/20-utilities.md) |
| `option`, `result` | explicit absence / failure values | [utilities](stdlib/20-utilities.md) |
| `maps`, `functools`, `random` | dict-like objects; function composition; seeded pseudo-random numbers | [utilities](stdlib/20-utilities.md) |
| `money` | immutable currency amounts, explicit rounding, `split`/`allocate` that keep totals | [money](stdlib/38-money.md) |

### Security and configuration

| Module | Purpose | Page |
|---|---|---|
| `crypt` | hashing, HMAC, AES, bcrypt/argon passwords, JWT (`jwtSign(payload, key, {alg})`, `jwtVerify`), JWK, X.509 | [cryptography](stdlib/12-security.md) |
| `secrets` | random tokens, constant-time compare, `requireEnv(name)` | [secrets-random](stdlib/12a-secrets-random.md) |
| `secureRandom` | provably-fair audited random draws | [secrets-random](stdlib/12a-secrets-random.md) |
| `dotenv` | `.env` files; applying never overwrites variables already set, so load the most specific file first | [env-ext](stdlib/19-env-ext.md) |
| `config` | layered configuration from files and the environment | [config](stdlib/16-data-stores/03-config.md) |

### Networking, servers and stores

| Module | Purpose | Page |
|---|---|---|
| `http` | HTTP client (`get`, `post`, the `request(url)` builder, clients, streaming) and server (`serve`, `listen`, TLS, limits) | [http-net](stdlib/14-http-net.md), [http-server](stdlib/14c-http-server.md) |
| `url`, `net`, `websocket` | URL parsing; TCP/UDP and IP helpers; WebSocket client/server | [net-url](stdlib/14e-net-url.md), [websocket](stdlib/14d-websocket.md) |
| `web.*` | router, middleware, validation, forms, sessions, SSE, WebSockets | [web-router](stdlib/15-web-router.md) |
| `sockets`, `ssh` | low-level sockets; SSH client | [sockets](stdlib/14a-sockets.md), [ssh](stdlib/14b-ssh.md) |
| `mailer`, `smtp` | sending mail | [mailer-smtp](stdlib/15-mailer-smtp.md) |
| `db` | SQLite / PostgreSQL / MySQL: portable placeholders, streaming rows, row-to-class mapping, transactions, pools, migrations | [database](stdlib/16-data-stores/01-database.md) |
| `redis` | Redis client, pub/sub, TLS | [redis](stdlib/16-data-stores/02-redis.md) |
| `store` | thread-safe key-value state shared by tasks and request handlers | [async](stdlib/05-async.md) |
| `jobs` | durable SQL-backed job queue, workers, scheduling, dead letters | [jobs](stdlib/40-jobs.md) |
| `messaging` | RabbitMQ, Kafka, SQS/SNS, STOMP producers and consumers | [messaging](stdlib/21-messaging.md) |

### Concurrency

| Module | Purpose | Page |
|---|---|---|
| `async` | tasks, `all`/`race`/`timeout`/`cancel`, timers, `async.scope` | [async](stdlib/05-async.md) |
| `async.channel`, `async.sync`, `async.atomic` | typed channels and `select`; locks and wait groups; atomic cells | [async](stdlib/05-async.md) |
| `async.tasks` | bounded parallel `map`/`forEach`, `retry`, `settle`, `any`, `parallel` | [async](stdlib/05-async.md) |
| `async.io`, `async.http`, `async.net`, `async.rate` | non-blocking file, HTTP and network calls; rate limiting | [async-io](stdlib/06-async-io.md) |

### CLI, observability and reflection

| Module | Purpose | Page |
|---|---|---|
| `cli`, `args`, `cli.widgets` | argument parsing and commands, prompts, styling, tables, progress bars | [cli](stdlib/13-cli.md) |
| `log`, `metrics`, `trace`, `profiler` | structured logging; metrics; tracing; timers and profiles | [observability](stdlib/17-observability.md), [logging](stdlib/17a-logging.md) |
| `errors` | `wrap`, `is`, `stackTrace`, `frames` | [errors chapter](08-errors.md) |
| `reflect`, `test` | class / function / decorator metadata; the test framework | [reflect-test](stdlib/18-reflect-test.md) |

### Numerics, data and AI

| Module | Purpose | Page |
|---|---|---|
| `math` | trig, logs, rounding, primes, special functions | [maths](stdlib/11-math-datetime.md) |
| `ndarray` | N-dimensional arrays, broadcasting, reductions, linear algebra | [ndarray](stdlib/30-ndarray.md) |
| `dataframe` | columnar frames, expressions, `groupBy().agg()`, joins, pivot, CSV/JSON/SQL IO | [dataframe](stdlib/31-dataframe.md) |
| `stats`, `complex`, `physics`, `geo` | statistics; complex numbers; units and constants; geodesy | [stats](stdlib/32-stats.md), [complex](stdlib/34-complex.md), [physics](stdlib/33-physics.md), [geo](stdlib/35-geo.md) |
| `image` | decode/encode PNG/JPEG/GIF/WebP, resize, crop, rotate | [image](stdlib/27-image.md) |
| `llm` | one client for OpenAI, Azure, Anthropic, Bedrock, Gemini, Vertex: `chat`, `chatStream`, tools, `llm.tools` from functions, `llm.conversation` tool loops, `llm.fake` for tests, embeddings | [llm](stdlib/23-llm.md) |
| `mcp` | Model Context Protocol servers (typed functions as tools, resources, prompts; stdio, Streamable HTTP, bearer auth) and clients (`mcp.connect`, `llmTools()`) | [mcp](stdlib/41-mcp.md) |
| `vecmath`, `vectorstore`, `rag`, `hnsw` | vector maths; vector indexes incl. pgvector; retrieval pipelines | [vectorstore-rag](stdlib/24-vectorstore-rag.md) |
| `transformers`, `onnx` | local model inference, behind `--allow-onnx` | [onnx-transformers](stdlib/25-onnx-transformers.md) |
| `browser` | headless Chrome automation (experimental), behind `--allow-browser` | [browser](stdlib/26-browser.md) |
| `ffi`, `clib.zstd`, `clib.magic`, `clib.curses`, `clib.systemd` | C libraries, behind `--allow-ffi` | [ffi](stdlib/22-ffi.md) |

Privileged operations are denied unless the program is launched with the
matching flag (`--allow-ffi <lib>`, `--allow-process-control`,
`--allow-onnx`, `--allow-browser`) or a built binary's `geblang.yaml` grants
it under `permissions:`. A denied call throws `PermissionError`.

`--restrict pure` (run, -m, repl, test, check, build), `restrict: {preset: pure}`
in `geblang.yaml` or `GEBLANG_RESTRICT=pure` denies files, network, processes,
environment and host details with `PermissionError`; `--grant
fs|stdin|net|process|env|host-info` gives a group back. It filters calls, so it is
not by itself safe for hostile code. `sys.restricted()` tells whether it is on.
See [Restricted mode](17a-security.md#restricted-mode).

`--max-time 5s`, `--max-cpu 3s`, `--max-memory 128M` and `--max-output 64K` (run,
-m, repl, test, build; or `limits:` under `restrict:`) end the program with exit
code 120, 121, 122 or 123, and it cannot catch that. `--max-tasks` makes `await`
throw `LimitError`; `--max-depth` and `--max-value` lower the fixed limits. See
[Resource limits](17a-security.md#resource-limits).

