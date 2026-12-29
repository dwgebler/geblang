# Control flow

This chapter covers choosing between branches, repeating work, and running code when
a function ends.

| You want to | Use |
|---|---|
| Do something only if a condition holds | [`if`](#conditionals) |
| Repeat, or go through a collection | [Loops](#loops) |
| Take a list, dict or object apart into variables | [Destructuring](#destructuring) |
| Build a list or dict from another in one line | [Comprehensions](#comprehensions) |
| Choose between several values, types or shapes | [`match`](#match) |
| Make sure that cleanup runs | [`defer`](#defer) |

Many short examples here use placeholder names such as `score`, `items` or
`person`. To run one as a script, declare them first, for example with
`int score = 75;`.

## Conditionals

Conditions must be `bool`.

```gb
import io;

if (score >= 90) {
    io.println("excellent");
} else if (score >= 60) {
    io.println("pass");
} else {
    io.println("retry");
}
```

There is no implicit truthiness. Every condition (`if`, `else if`, `while`,
the `for` condition, the ternary, `!`, `&&`, `||`, `assert` and comprehension
filters) must be a `bool`; any other value raises `TypeError` at run time.
When the condition's type is a built-in that is never `bool`, such as `int`,
`string` or `list<T>`, `geblang check` reports it as an error and the program
does not start. The right operand of `&&` and `||` is reported as a warning,
because it is not evaluated when the left operand decides the result. Check
length, nullability, or equality directly:

```gb
import io;

if (items.length() > 0 && currentUser != null) {
    io.println("ready");
}
```

## Loops

```gb
import io;

while (i < 10) {
    i++;
}

for (int i = 0; i < 3; i++) {
    io.println(i);
}

for (n in [1, 2, 3]) {
    io.println(n);
}

for (key in data.keys()) {
    io.println(key);
}
```

`break` exits a loop. `continue` skips to the next iteration.

The loop variable may carry a type annotation, and it is checked the same way a
typed declaration is: `for (int n in [1, 2, 3])` is fine, but `for (string n in
[1, 2, 3])` is an error ("cannot assign int to string n"), and an unknown type
name is rejected ("unknown type ..."). When the elements arrive through `any`,
each one is checked as it is bound and a mismatch raises a `TypeError`. Omit the
type to let it be inferred from the iterable.

Each pass of a `for-in` loop has its own loop variable, so a closure created in
the body keeps the value from its pass:

```gb
import io;

list<callable> readers = [];
for (n in [1, 2, 3]) {
    readers.push(func(): int { return n; });
}
io.println([(r as callable)() for r in readers]); # [1, 2, 3]
```

A C-style `for` loop has one counter for the whole loop, so closures created in
its body all see the counter's final value.

Use `for-in` for collections and generators. Use C-style `for` loops when the
index itself matters:

```gb
import io;

list<string> names = ["Ada", "Grace", "Linus"];

for (int i = 0; i < names.length(); i++) {
    io.println("${i}: ${names[i]}");
}
```

This is the direct equivalent of a basic counter loop in C, JavaScript, PHP, or
Go. The loop variable is available in the loop body and can be used as an index.
Use this pattern when you need both the current value and its position.

Range literals support an optional `by` step:

```gb
import io;

for (i in 0..10 by 2) {    # 0 2 4 6 8 10
    io.print("${i} ");
}

for (i in 10..0 by -2) {   # 10 8 6 4 2 0
    io.print("${i} ");
}

for (i in 0..<10 by 3) {   # 0 3 6 9 (exclusive upper bound)
    io.print("${i} ");
}
```

The step defaults to 1 when omitted. It can be any integer expression.

An explicit `null` start or step is invalid. Character ranges use adjacent
codepoints; an explicit `by` expression is evaluated once, but its value does
not change their stride.

### What for-in iterates over

`for-in` accepts lists, ranges, generator-returning calls, classes that
implement the iterator protocol, and (1.16.0) dicts, sets, and strings
directly:

- A **list** observes replacements to existing elements and visits at most
  its original length. Appending does not extend the loop; removing elements
  can shorten it. The same rule applies to list comprehensions.
- A **dict** yields insertion-ordered `[key, value]` pairs. Two binders
  destructure them: `for (k, v in d) { ... }`. The loop visits the entries
  present when it started, whatever its body or a task changes.
- A **set** yields its elements in the same order as `set.toList()`. The order
  is fixed but follows each element's text form, not its numeric value:
  `{30, 4, 100}` iterates as `100`, `30`, `4`. Like a dict loop, it visits the
  elements present when it started.
- A **string** yields single-character strings, matching `.chars()`.

```gb
import io;

for (k, v in {"a": 1, "b": 2}) {
    io.println("${k}=${v}");      # a=1  b=2
}

for (n in {3, 1, 2}) {
    io.print("${n} ");            # 1 2 3
}

for (c in "abc") {
    io.print(c);                  # abc
}
```

For lazy range iteration over large sequences, import `collections` and use
`collections.range(start, end, step)`:

```gb
import collections;
import io;

for (i in collections.range(0, 5, 1)) {
    io.println(i);
}

for (i in collections.range(10, 0, -2)) {
    io.println(i);
}
```

`collections.range` is lazy and suitable for large ranges. Use the `by` clause
on range literals for the common case; use `collections.range` when you need
lazy evaluation or runtime-constructed sequences.

Two eager integer-range builtins exist. `range(int start, int end)` (or
`range(int start, int end, int step)`) builds an
*inclusive* list (`range(0, 3)` is `[0, 1, 2, 3]`), and the one-arg form
`range(n)` is `range(0, n)` (`range(3)` is `[0, 1, 2, 3]`, `range(-2)` is
`[0, -1, -2]`). `zrange` is the *exclusive*,
Python-style counterpart: `zrange(0, 3)` is `[0, 1, 2]`, and the one-arg form
`zrange(n)` ranges from 0 (`zrange(5)` is `[0, 1, 2, 3, 4]`). Both accept an
optional step and infer a negative step when `start > end`. The `a..b` and
`a..<b` operators are the inclusive and exclusive range-literal equivalents.
`collections.range` is not a builtin but a module function that produces the
same exclusive range lazily. `range` and `zrange` raise `ValueError` for a
list over 67108864 elements.

## Range methods and properties

Range literals produce first-class values with methods and read-only properties.

<!-- doctest:run -->
```gb
import io;

let r = 0..10 by 2;

io.println(r.length);
io.println(r.isEmpty());
io.println(r.contains(4));
io.println(r.contains(3));
io.println(r.first);
io.println(r.last);
io.println(r.toList());

io.println(r.start);
io.println(r.end);
io.println(r.step);
```

```text
6
false
true
false
0
10
[0, 2, 4, 6, 8, 10]
0
10
2
```

`toList()` materialises the range into a list. Avoid it for large ranges -
iterate with `for-in` instead. A range over 67108864 elements raises
`ValueError`.

`first` and `last` return `null` for empty ranges (e.g. `5..3`).

A range converts to a string via `as string` or interpolation:

```gb
import io;

io.println(r as string);         # 0..10 by 2
io.println("range: ${r}");       # range: 0..10 by 2
```

## Destructuring

```gb
import io;

let [first, second] = pair;
let {name, age} = person;

for (key, value in data.items()) {
    io.println(key);
}
```

A pattern holds plain names separated by commas. `{name}` reads the key `name`;
there is no renaming, nesting, default or type, so `{name: n}` is a syntax error.

`const [a, b] = pair;`, `const {name} = person;` and `const a, b = 1, 2;`
bind every name as a constant: reassigning one is a compile error, as for a
plain `const`, and a list, dict, set or object value is frozen the same way.

Destructuring into existing variables (`[a, b] = pair;`, `a, b = 1, 2;`,
`{name} = person;`) checks each value against the variable's declared type,
exactly like a plain assignment: a mismatch raises `TypeError` (and is a
`geblang check` error when the element type is statically known). An integer
literal written directly in the right-hand side widens to a `float` or
`decimal` target as it does in a plain assignment (`a, f = 1, 2;` stores
`2.0f` in a `float f`); an `int` value from anywhere else is not converted. A
key missing from a dict assigns `null`, so it fails for a non-nullable target.
The values are assigned left to right, so targets before a failing one keep
their new values. A list shorter than the target list raises `RuntimeError`
before anything is assigned; extra elements are ignored. Used as an
expression, `[a, b] = pair` evaluates to the right-hand list.

List destructuring (`[a, b]`, `a, b`, `let a, b`) accepts only a `list` and
dict destructuring (`{name}`) only a `dict`. Any other value, including a
string, set, bytes, generator or an object with `__index`, raises
`RuntimeError` (`cannot list-destructure string`, `cannot dict-destructure
int`). A loop or comprehension binder list (`for (k, v in xs)`, `[k for k, v
in xs]`) needs each element to be a list of exactly that many items, otherwise
it raises `RuntimeError` (`cannot destructure int into 2 loop variables`, or
`comprehension variables` in a comprehension).

At the top level of a file, names bound by a destructuring declaration are
globals like any `let` or `const`: a function, method or closure written
earlier in the file may refer to them, and calling it before the destructuring
runs fails with `"a" is not declared`, as for a plain declaration. Each name
also counts toward the one-declaration-per-scope rule, so `let a = 1;` followed
by `let [a, b] = pair;` is a compile error.

Destructuring is best for small, well-known shapes. For request bodies, decoded
JSON, or optional fields, check membership first so errors are clearer:

```gb
import io;

if (person.hasKey("name")) {
    let name = person["name"];
    io.println(name);
}
```

## Comprehensions

Comprehensions build a list, set, or dict from an iterable in one
expression instead of an explicit loop + accumulator. The general shape:

```
[ body for binder in iterable (if cond)* ]
{ body for binder in iterable (if cond)* }
{ key: value for binder in iterable (if cond)* }
```

A list comprehension uses `[...]`, a set comprehension uses `{body}`,
and a dict comprehension uses `{key: value}` - the parser picks the
form from the brackets and the presence of `:`.

```gb
let squares  = [x * x for x in [1, 2, 3, 4]];        # [1, 4, 9, 16]
let evens    = [x for x in [1, 2, 3, 4] if x % 2 == 0];  # [2, 4]
let uniqLens = {s.length() for s in ["a", "bb", "a"]};   # set{1, 2}
let byScore  = {p.name: p.score for p in players};
```

### Filters

A comprehension can carry zero or more `if` filters after the `for`. They
chain as logical `AND` - the body fires only when every filter passes.
Each filter must evaluate to `bool`; any other value raises `TypeError`.

```gb
let primes = [x for x in range(2, 20) if x > 1 if x % 2 != 0 if x % 3 != 0];
```

### Nested iteration

A comprehension can carry more than one `for` clause. Successive clauses
nest, with the rightmost varying fastest, matching the equivalent loop.

```gb
let products = [x * y for x in [1, 2, 3] for y in [10, 20]];
# [10, 20, 20, 40, 30, 60]
```

Filters can sit between for-clauses; each filter applies at its position in
the iteration nesting.

<!-- doctest:run -->
```gb
import io;

let xs = [-1, 2];
let ys = [-3, 4];
io.println([x * y for x in xs if x > 0 for y in ys if y > 0]);
```

```text
[8]
```

### Typed binders and destructuring

The `for` binder accepts the same forms as the corresponding `for-in`
loop: an untyped identifier, a typed identifier, or a comma-separated
binder list that destructures a two-element value.

<!-- doctest:run -->
```gb
import io;

io.println([x * 2 for int x in [1, 2, 3]]);
io.println([k + "=" + (v as string) for k, v in {"a": 1, "b": 2}.items()]);
```

```text
[2, 4, 6]
["a=1", "b=2"]
```

### Result types

A list comprehension produces `list<T>`, a set comprehension produces
`set<T>`, and a dict comprehension produces `dict<K, V>`. Element types
are inferred from the body expression and the binder.

### What comprehensions iterate over

The same iterables the `for-in` loop accepts: `list`, `range`,
generator-returning calls, classes that implement the iterator protocol,
`streams` pipelines, `dict` (insertion-ordered `[key, value]` pairs,
destructurable into two binders), `set` (in `toList()` order, which is fixed
but not numeric: use `toList().sorted()` when order matters), and
`string` (per character, matching `.chars()`):

<!-- doctest:run -->
```gb
import io;

io.println([k + "=" + (v as string) for k, v in {"a": 1, "b": 2}]);
io.println([n * 2 for n in {3, 1, 2}].sorted());
io.println([c for c in {c for c in "abca"}].sorted());
```

```text
["a=1", "b=2"]
[2, 4, 6]
["a", "b", "c"]
```

The set-derived results above are sorted for predictable display.

`.items()`, `.keys()`, and `.chars()` remain available when you want the
intermediate list itself.

### Generator comprehensions

Parentheses instead of brackets make a lazy generator comprehension. It
returns a `generator`, and each value is computed only when the consumer
asks for it, so it suits large or unbounded sources:

```gb
import collections;
import io;

let squares = (n * n for n in collections.range(1, 1000000) if n % 2 == 0);
io.println(squares.next());   # 4
io.println(squares.next());   # 16
squares.close();
```

It takes the same clauses as the other comprehensions: several `for`
clauses, `if` filters, typed binders and destructuring. It can be passed
straight to anything that iterates, including a function taking
`iterable<T>`, and keeps its own parentheses inside a call:

```gb
func total(iterable<int> xs): int {
    int sum = 0;
    for (x in xs) {
        sum += x;
    }
    return sum;
}

total((x * x for x in [1, 2, 3]));   # 14
```

The first `in` source is evaluated where the comprehension is written, and
must be iterable: `(x for x in null)` raises `TypeError: null is not
iterable` at that point. Reassigning the variable afterwards does not change
what the generator walks. Everything else, including later `for` sources,
filters and the body, runs only as values are read, and sees variables as
they are at that moment:

<!-- doctest:run -->
```gb
import io;

int scale = 1;
let scaled = (x * scale for x in [1, 2]);
scale = 10;
io.println([v for v in scaled]);   # [10, 20]
```

```text
[10, 20]
```

Like any generator, it can be read only once. Use a list comprehension when
the input is small or you need the values more than once; it is cheaper per
item. For longer pipelines, `collections.lazyMap`, `collections.lazyFilter`
and the `streams` module offer the same laziness as chained calls, and a
`generator` function with `yield` handles anything that needs statements
(see [Generators](09b-generators.md)).

## Match

`match` dispatches on a value, comparing it against a sequence of `case`
patterns. It works as either a **statement** or an **expression** depending
on context.

### Match expression

When assigned to a variable or used inside a larger expression, `match`
produces a value. Every branch must end with a semicolon and produce a value.
A trailing `;` after the closing `}` marks it as an expression statement:

```gb
let label = match (status) {
    case 200 => "ok";
    case 404 => "missing";
    default  => "error";
};
```

The entire `match (status) { ... }` evaluates to the value of the matched
branch. Use `default` (or `case _`) to ensure every possible input is covered;
a `MatchError` is thrown if no case matches and there is no default.

Match expressions can appear anywhere a value is expected:

```gb
import io;

io.println(match (x % 2) {
    case 0 => "even";
    default => "odd";
});
```

### Match statement

When `match` appears as a top-level statement - not assigned or used as a
value - each branch executes an action and there is no trailing `;` after `}`:

```gb
match (command) {
    case "serve"   => startServer();
    case "migrate" => runMigrations();
    default        => showHelp();
}
```

The distinction is syntactic: expression `match` is terminated by `;` after
`}` and the whole expression has a type; statement `match` is not and produces
no value.

### Multi-statement branches

An arm is a single expression - there is no block-body arm. When a branch needs
more than one step, call a helper that performs them and returns the value:

```gb
let report = match (status) {
    case "ok" => summarize(results);
    default   => "failed";
};
io.println(report);
```

### Constants as patterns

A bare name in a `case` can hold a value: a constant, a variable, a
parameter, a class static constant, or a constant imported from another
module. Such a case matches by equality, the same as a literal. A name that
denotes a type (a class, interface, enum, enum variant, type alias, builtin
type or native class such as `datetime.Instant`) tests membership instead,
whether it is written qualified or brought in with `from ... import`:

```gb
const string APPROVE = "approve";
const string REQUEST_CHANGES = "request_changes";

class Verdicts {
    static const string COMMENT = "comment";
}

func icon(string verdict): string {
    return match (verdict) {
        case APPROVE          => "pass";
        case REQUEST_CHANGES  => "fail";
        case Verdicts.COMMENT => "note";
        case "skip" | "draft" => "skip";
        default               => "unknown";
    };
}
```

A case name that resolves to nothing, neither a type nor a value, is an
error reported by `geblang check` and by `run`, `test` and `build`:

```text
error[type]: unknown type or value "NoSuchThing" in case pattern
```

### Or-patterns

A `case` can list alternates separated by `|`; the case matches when
any one of them does. Alternates are bindless - they cover literals,
constants, bare types (or unions), and enum variants without payload.

```gb
import io;

match (x) {
    case 1 | 2 | 3 => io.println("small");
    case Color.Red | Color.Blue => io.println("warm-ish");
}

func numeric(any v): string {
    return match (v) {
        case int | float | decimal => "numeric";
        case string | bytes        => "text";
        default                    => "other";
    };
}
```

Bare-type forms use Geblang's existing union-type syntax
(`int | float`), so they tolerate generic arguments and nullable
markers - `case ?string | bytes` is valid. Literal and enum
alternates use `|` directly between the patterns.

Guards apply to the whole or-pattern: `case A | B if (cond) => ...`
means "match A or B, then check cond".

Bindings inside an or-pattern are not supported; use
separate cases when a branch needs to bind a value, or a single
typed case with an internal `if/else`.

### Guard clauses

An `if` guard filters a case with an additional boolean condition:

```gb
import io;

match (score) {
    case int n if (n >= 90) => io.println("A");
    case int n if (n >= 70) => io.println("B");
    default                 => io.println("C");
}
```

### Pattern matching with types

`case` can match by type, binding the value to a name if it matches:

```gb
import io;

match (value) {
    case int n    => io.println("int: " + (n as string));
    case string s => io.println("string: " + s);
    case null     => io.println("null");
    default       => io.println("other");
}
```

### Enum payload destructuring

Enum variants with associated values can be destructured in `case`:

```gb
enum Result {
    Ok(string),
    Err(string)
}

let text = match (result) {
    case Result.Ok(string value) => value;
    case Result.Err(string message) => "error: " + message;
};
```

An enum imported from another module can be named through its module alias:

Fragment: provide your `shop.shipping` module, a `quote` value and its `Money`
type. The `Offered` and `Declined` cases must match that module's `Quote`
declaration.

```gb
import shop.shipping as shipping;

let label = match (quote) {
    case shipping.Quote.Offered(string carrier, Money price) => "${carrier}: ${price}";
    case shipping.Quote.Declined(string carrier, string reason) => "${carrier} declined";
};
```

### List patterns

A bracketed pattern matches a list of exactly that length and
binds each element. Bindings may be typed (the element must match)
or untyped (matches any value); `_` is a wildcard that skips
binding. Length mismatch and type mismatch both fall through to
the next case.

Elements can also be literals (1.16.0): a non-identifier element
matches by equality instead of binding, so a pattern can pin some
positions and capture the rest. Numbers (including negatives),
strings, bools, and `null` all work:

```gb
let cmd = ["go", 50];
let action = match (cmd) {
    case ["go", n] if (n > 10) => "fast ${n}";
    case ["go", n]             => "slow ${n}";
    case ["stop"]              => "halt";
    case [1, x, 3]             => "sandwiched ${x}";
    default                    => "unknown";
};
```

```gb
let pair = [3, 7];
let label = match (pair) {
    case [int x, int y] if (x > y)  => "first wins";
    case [int x, int y] if (x == y) => "tie";
    case [int x, int y]             => "second wins";
    default                         => "no match";
};
```

Mixed-type rows and wildcard slots:

```gb
let mixed = ["ada", 37];
let greet = match (mixed) {
    case [string name, int age] => name + " (" + (age as string) + ")";
    default                     => "unknown";
};

let xs = [99, 100];
let first = match (xs) {
    case [int kept, _] => kept;     # discard second element
    default            => 0;
};
```

A non-list value (string, dict, int, ...) never matches a list
pattern; the case falls through to whichever later case (typed,
literal, or default) can handle it.

```gb
import io;

let value = "hello";
match (value) {
    case [int a, int b] => io.println("a pair");
    case string s       => io.println("a string: " + s);
}
# prints: a string: hello
```

### Exhaustiveness checking

When a `match` subject is an enum, `geblang check` verifies that every
variant is handled. A match that omits a variant and has no `default`
case is reported as `warning[match-nonexhaustive]`, listing the missing
variants:

```gb
enum Color {
    Red,
    Green,
    Blue
}

func describe(Color c): string {
    return match (c) {
        case Color.Red   => "red";
        case Color.Green => "green";
    };
}
# geblang check: warning[match-nonexhaustive]: match on enum 'Color'
# is not exhaustive: missing Blue (add the missing case(s) or a 'default:' case)
```

Add the missing cases, or a `default` (or a `case Color c` catch-all),
to make it exhaustive. A variant handled only by a guarded case
(`case Color.Blue if (...)`) still counts as missing, since the guard
may be false at runtime. The check is advisory: a non-exhaustive match
still runs and throws `MatchError` only if an unhandled value reaches
it.

## Defer

`defer` registers a call to run when the surrounding function or top-level
script exits. Deferred calls run in last-in, first-out order.

```gb
import io;

func run(): void {
    defer io.println("done");
    io.println("working");
}
```

Any call can be deferred: a function, a method, a static method, a
construction, a function held in a field (`defer (lock.release)(id)`) or a
function literal called on the spot. What the call needs, its receiver and its
arguments, is evaluated once when the `defer` statement is executed, and an
error there is raised there, before the call is registered. Only the call
itself waits. With a null-safe call (`defer lock?.close()`), a null receiver
defers nothing and the arguments are not evaluated. A spread argument (`defer f(...xs)`) freezes which list `xs`
refers to at that point; a later reassignment of `xs` does not change what
runs, but an in-place mutation of the same list does, since the deferred
call reads the list's elements when it fires. A dict spread
(`defer f(...opts)`) works the same way and, as in a direct call, binds the
keys as named arguments and ignores keys the callee does not declare.

A deferred constructor call (`defer Report(...)`) builds the object when the
deferred call runs, choosing among overloaded constructors the same way a
direct construction does.

If a deferred call fails, the error is reported at the `defer` statement's
line and keeps its class, so `catch (IOError e)` catches a failed deferred
file operation.

Deferred calls also run when an error leaves the function, whether it was
thrown or raised by the runtime (a division by zero, an index out of range, a
failed builtin call), and whether or not any `try` is active. Generators that
an interrupted `for-in` loop was walking are closed on the same way out, so
their `finally` blocks and deferred calls run before the error reaches the
caller or ends the program. A `FatalError` is the exception (see
[Errors](08-errors.md)).

Every deferred call runs, even when an earlier one throws. Once they have all
run, the function raises the first error a deferred call threw, and later
errors from other deferred calls are dropped. An error that was already
leaving the function takes precedence: errors thrown by its deferred calls are
dropped and the original error continues to the caller. A deferred call that
throws a `FatalError` stops at once, skipping the remaining deferred calls.

```gb
import io;

func close(string name): void {
    io.println("closing ${name}");
    throw IOError("${name} failed to close");
}

func work(): void {
    defer close("a");
    defer close("b");
    io.println("working");
}

try {
    work();
} catch (IOError e) {
    io.println(e.message);
}
# prints "working", "closing b", "closing a", then "b failed to close"
```

`sys.exit(code)` also runs pending deferred calls and cleanup: every function
that is still active runs its deferred calls, innermost first, and then the
program exits with `code`. On the way out, each enclosing `finally` block and
`with` cleanup (`__exit`) runs as well, before the deferred calls of the
function it sits in, as it would for a thrown error; `catch` clauses never
catch the exit. A deferred call or `finally` block that calls `sys.exit` again
replaces the code. A deferred call that throws while the program is exiting
does not stop the exit: the error is dropped, the remaining deferred calls run
and the program exits with the same code. A deferred `sys.exit` likewise
takes precedence over errors from the function's other deferred calls. A
`finally` block that throws replaces the exit with that error, which a
surrounding `try` can catch. A `return` or `break` inside such a `finally`
discards the exit, as it discards a pending error.

```gb
import io;
import sys;

func save(): void {
    defer io.println("deferred");
    try {
        sys.exit(3);
    } finally {
        io.println("finally");
    }
}
# prints "finally", then "deferred", then exits with status 3
```

`defer` is especially useful with files, sockets, database transactions, and
locks:

```gb
import io;

func writeLocked(any file, string text): void {
    io.lock(file);
    defer io.unlock(file);
    io.writeln(file, text);
}
```
