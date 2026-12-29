# Syntax basics

This chapter covers what every program uses: comments, variables, strings, numbers,
collections and operators. If you know another language, much of it will look
familiar. These are the points that differ most often:

- `#` starts a comment. `//` is whole-number division.
- `3.5` is an exact decimal number. Write `3.5f` for a floating-point one.
- Double quotes fill in values (`"Hello ${name}"`); single quotes do not.
- A variable has a type, even when you write only `let`.
- A value is never `null` unless its type says so, as in `?string`.

## Comments

```gb
# line comment

/* block
   comment */
```

`//` is integer division, not a comment.

Doc comments are retained for reflection and documentation tools. Use `##` for
line docblocks or `/** ... */` for block docblocks immediately before the
declaration they describe:

```gb
## Returns the display name.
func name(): string {
    return "Ada";
}

/**
 * Handles user routes.
 */
class UserController {}
```

## Variables And Constants

```gb
string name = "Ada";
int count = 3;
let inferred = 42;
const VERSION = "0.1.0";
```

Variables are mutable. Constants cannot be reassigned: `=`, every compound
assignment (`+=`, `??=`, ...), `++`/`--`, and destructuring assignment
targeting a const are compile errors (`cannot assign to constant "VERSION"`),
reported by `geblang check` and before either runtime starts. This holds at
top level and inside functions, closures and methods, including a module
function writing its module's const. A non-const binding of the same name in
an inner scope shadows the const and stays assignable. Names bound by a const
destructuring (`const [a, b] = pair;`) are constants under the same rules.

Use `let` when the type is obvious from the initializer. Use an explicit type
when it documents an API boundary, narrows a nullable value, or prevents an
accidental wider type.

A `let` takes its initializer's type, and writing a value of another static
type is a compile error. A value that arrives through `any` is not checked
when it is written to a `let`; from that write on, `geblang check` treats the
`let` as `any` (later writes are still checked against the initializer's
type), and a typed variable, parameter, field or return that later receives
it checks the value actually stored:

```gb
func raw(any v): any {
    return v;
}

let b = "y";
b = raw(6);         # accepted: the value comes through any
string s = b;       # TypeError: cannot assign int to string
```

```gb
import json;

let retries = 3;
dict<string, any> payload = json.parse(text);
```

The typed declaration checks the parsed value and tags it as
`dict<string, any>`; see [Generic type parameters and built-in
collections](03a-generics.md#generic-type-parameters-and-built-in-collections).

### Scope and shadowing

A name can be declared only once in a scope. Declaring it again in the
same scope is an error, reported by `geblang check` and by both runtimes:

```gb
let total = 1;
let total = 2;        # error: "total" is already declared in this scope
```

Each `{ ... }` block is a new scope. A declaration inside a block may
reuse an outer name; it shadows the outer one until the block ends:

```gb
let total = 1;
if (true) {
    let total = 2;    # a different variable, visible only in this block
}
# total is 1 here
```

Names that a construct introduces belong to a scope just outside its
body, so the body, being its own block, may shadow them. This applies to
function parameters, loop variables, `with` bindings and the error
variable of a `catch` clause:

```gb
func describe(int count): string {
    string count = "many";             # shadows the parameter
    return count;
}

for (i in 0..<3) {
    let i = "row";                     # shadows the loop variable for this pass
}

try {
    risky();
} catch (Error e) {
    string message = e.message;
    let e = "handled: " + message;     # shadows the caught error
}
```

Shadowing hides the outer value for the rest of the block, so read what
you need from a parameter or caught error before you reuse its name.
The initializer of the shadowing declaration is the last place that sees
the outer value, so a declaration can be built from what it replaces:

```gb
func size(string text): int {
    int text = text.length();          # text.length() reads the parameter
    return text;
}
```

A local variable or parameter may also take the name of a class, interface,
enum or imported class. A call of that name then calls the variable, not the
constructor, until the block ends. Type positions (`instanceof Foo`,
`as Foo`, `Foo f = ...`, `case Foo f`) still name the type. The built-in error
classes such as `RuntimeError` are the exception: calling one always
constructs the error.
The body's own scope still allows each name only once: two `let e`
declarations in the same `catch` body are an error.

`del name;` retires a variable. After it, the name may be declared again
in the same scope:

```gb
let buffer = load();
del buffer;
let buffer = [];      # allowed: the earlier binding was deleted
```

Two functions with the same name in one scope are not a redeclaration;
they are overloads (see [Function overloading](05-functions-callables.md#function-overloading)).

### The `any` type

`any` is Geblang's explicit opt-in for dynamic values. It is useful at
boundaries where the concrete shape is not known until runtime: decoded JSON,
HTTP request payloads, framework metadata, extension values, and generic
dictionary contents.

```gb
any value = "queued";
value = 42;
value = {"status": "done"};
```

The binding is still statically typed: its static type is `any`. That means the
analyzer allows assignments from different runtime types, but it also means you
must narrow or cast before using type-specific behaviour:

```gb
import json;

dict<string, any> payload = json.parse(text);
string name = payload["name"] as string;
int count = payload["count"] as int;
```

Prefer precise types for application logic and public APIs. Use `any` only
where a value is intentionally dynamic or where a generic container needs to
hold mixed values.

## Strings

Double-quoted strings process escape sequences and support interpolation:

```gb
string msg = "Hello ${name}!\n";
```

The escapes are:

| Escape | Value |
|--------|-------|
| `\n`, `\t`, `\r` | newline, tab, carriage return |
| `\0` | NUL (code point 0) |
| `\a`, `\b`, `\f`, `\v` | bell, backspace, form feed, vertical tab |
| `\e` | ESC (code point 27, the start of terminal colour codes) |
| `\\`, `\"`, `\'` | backslash, double quote, single quote |
| `\$` | a literal `$`; `"\${name}"` is the text `${name}`, not an interpolation |
| `\u{HEX}` | the Unicode code point with that hex value |

```gb
import io;

io.println("tab\tend");
io.println("\u{41}");      # A
io.println("\u{20AC}");    # prints U+20AC, the euro sign
io.println("\u{1F600}");   # prints U+1F600, a grinning-face emoji
io.println("\e[1mbold\e[0m");
io.println("cost: \$5");  # cost: $5
```

`\u{...}` is the idiomatic way to write a code point in a literal (the same
value `string.fromCodePoint(...)` produces). It takes 1 to 6 hex digits; an
empty, out-of-range, or surrogate value is a compile error. Escapes,
including `\u{...}`, are decoded inside interpolated strings too, so
`"emoji \u{1F600} for ${name}"` works as expected.

Any other backslash sequence is a compile error, including forms from other
languages such as `\x1b` and `\u0000` (write `\u{1B}` and `\u{0}`). To keep a
backslash in the text, write `\\` or use a single-quoted string, which is
useful for regular expressions: `'\d+'`.

Any expression can appear inside `${...}`:

```gb
import io;

io.println("${a} + ${b} = ${a + b}");
io.println("count: ${items.length()}");
```

Non-string values are automatically converted to their string representation:

```gb
import io;

let n = 42;
io.println("n = ${n}");  # n = 42
```

Single-quoted strings are raw - no escape processing and no interpolation:

```gb
string raw = 'Hello ${name}\n';  # literal: Hello ${name}\n
```

Multiline strings use triple quotes:

```gb
let user = {"name": "Ada"};
string html = """
<h1>${user["name"]}</h1>
""";
```

Choose single-quoted strings for regex patterns, shell fragments, or examples
where backslashes should stay literal. Choose triple-quoted strings for HTML,
SQL, Markdown, and larger fixture text.

An interpolation expression can itself contain string literals, so a dictionary
key works directly with double quotes in any interpolated string, regular or
triple-quoted: the parser skips nested string literals when it scans for the
closing `}`. Single-quoted keys are equivalent, and the expression can be
anything:

```gb
import io;

let foo = {"bar": 1};
io.println("${foo["bar"]}");        # 1   (double-quoted key)
io.println("${foo['bar']}");        # 1   (single-quoted key, equivalent)
io.println("${foo["bar"] + 10}");   # 11  (any expression, nesting allowed)
```

### Format specifiers

An interpolation can carry an optional `:spec` formatter that follows
Python's mini-language. The spec is parsed as

```
[[fill]align][sign][#][0][width][,][.precision][type]
```

with the following type characters:

| Type | Use |
|------|-----|
| `d`  | integer decimal |
| `x` / `X` | hex (lower / upper) |
| `o`  | octal |
| `b`  | binary |
| `f`  | fixed-point float (`f` works on `decimal` too) |
| `e`  | scientific notation |
| `g`  | general float (auto-pick fixed or scientific) |
| `s`  | string (default) |
| `%`  | percentage (value * 100, suffixed with `%`) |

```gb
import io;

let pi    = 3.14159;
let big   = 1234567;
let label = "Ada";

io.println("${pi:.2f}");        # 3.14
io.println("${big:,}");         # 1,234,567
io.println("${42:>5}|");        # "   42|"  (right-align width 5)
io.println("${42:<5}|");        # "42   |"  (left-align)
io.println("${42:^5}|");        # " 42  |"  (center)
io.println("${42:05}");         # 00042     (zero-pad)
io.println("${42:*>4}");        # **42      (custom fill)
io.println("${255:x}");         # ff
io.println("${255:#x}");        # 0xff
io.println("${42:+d}");         # +42       (forced sign)
io.println("${0.125:.2%}");     # 12.50%
io.println("${label:>10}|");    # "       Ada|"
io.println("${label:.3}");      # Ada
```

A bare `${expr}` without a `:` behaves as before - the value is
converted using its default representation. A width above 268435456 or a
precision above 1073741824 raises `ValueError`.

Numeric specs (`f`, `e`, `g`, `%`) on a `decimal` format from the
decimal's exact value rather than a binary `float` approximation, so
`${d:.Nf}` matches `d.toString(N)`:

```gb
import io;

let d = 3.1415926536 as decimal;
io.println("${d:.13f}");      # 3.1415926536000
io.println(d.toString(13));   # 3.1415926536000  (identical)
```

When the expression itself contains a ternary `?:`, the format-spec
`:` doesn't get confused: `${cond ? a : b}` keeps the inner `:` as
part of the ternary. To attach a spec to a ternary result, parenthesise
the expression: `${(cond ? a : b):03d}`.

Any other top-level `:` starts the spec, including the return-type `:` of a
function literal, so wrap a function literal in parentheses:
`${(func(int x): int { return x * 2; })(4)}`. An expression inside `${...}`
that does not parse, or that leaves tokens over (`${x )}`), is a compile-time
error.

## Numbers

Three numeric types:

```gb
int     count = 10;
decimal money = 12.50;
float   ratio = 0.25f;
```

Use `int` for counts, indexes, and whole-number values. Use `decimal` for
money, measurements, and any quantity where rounding errors are unacceptable.
Use `float` for scientific or graphics calculations where IEEE 754 semantics
and performance matter more than exactness.

Integer literals support decimal, binary, octal, hexadecimal, and `_`
separators:

```gb
let flags   = 0b1010;
let mode    = 0o644;
let mask    = 0xFF;
let million = 1_000_000;
```

Decimal and float literals also support scientific notation. An exponent makes
an unsuffixed literal a `decimal`; add the `f` suffix when you need an IEEE 754
`float`:

```gb
let exact = 1.5e-3;   # decimal
let wide  = 1e308f;   # float
```

A decimal exponent must lie between -10000 and 10000. Converting text to a
number at run time (`as int`, `as decimal`, `toInt`, data parsers) also rejects an
exponent outside that range or more than 10000 digits, with `ValueError`
(`ParseError` in parsers). Source literals have no digit limit.

Text converts to a `decimal` only in plain notation: an optional sign, digits
with an optional fraction (`12.5`, `.5`, `5.`), `_` separators, and an optional
`e`/`E` exponent. Other forms, such as `0x10`, `1p5`, `1/3` and `Inf`, are a
`ValueError` (`toDecimalOrNull` returns `null`).

### The `decimal` type

`decimal` stores values as exact rational numbers (numerator/denominator
pairs). Arithmetic never rounds - `0.1 + 0.2` is exactly `0.3`, not a
floating-point approximation:

```gb
import io;

decimal a = 0.1;
decimal b = 0.2;
decimal c = a + b;
io.println(c);   # 0.3 (exact)
```

Because values are stored as fractions, dividing `1` by `3` produces the
exact fraction `1/3`, not a truncated approximation:

```gb
import io;

decimal third = 1.0 / 3.0;
io.println(third);   # 0.3333333333  (rounded to 10 places for display)
io.println(third * 3);  # 1.0  (exactly 1, no rounding error)
```

The default display shows up to 10 decimal places: trailing zeros are dropped,
a whole value keeps one place (`3.0`), and a value that needs more than 10
places is rounded at the tenth. The stored value is always exact regardless of
what the display shows. Printing, string interpolation, `as string`, JSON and
other data formats all use this form.

#### Controlling decimal places

`toString(scale)` and `format(scale)` format a `decimal` to a specific number
of decimal places:

```gb
import io;

decimal price = 4.0 / 3.0;

io.println(price.toString());    # 1.3333333333  (default display)
io.println(price.toString(2));   # 1.33
io.println(price.toString(4));   # 1.3333
io.println(price.format(2));     # 1.33  (same result; format requires scale)
```

`toString()` with no argument gives the default display; `toString(10)` always
shows exactly ten places. `format(scale)` always requires the scale argument.

Casting to `string` also uses the default display:

```gb
let s = price as string;   # "1.3333333333"
```

When you need to display a currency value at exactly two places, always call
`.format(2)` or `.toString(2)` explicitly:

```gb
import io;

decimal subtotal = 19.99;
decimal tax      = subtotal * 0.2;
io.println("Tax: " + tax.format(2));   # Tax: 4.00
```

#### Rounding to an integer

`math.floor`, `math.round`, and `math.ceil` accept `decimal` and return `int`:

```gb
import math;
import io;

io.println(math.floor(2.9 as decimal));   # 2
io.println(math.round(2.5 as decimal));   # 3
io.println(math.ceil(2.1 as decimal));    # 3
```

To keep the result as a `decimal`, use the value-keeping methods. Each
takes an optional number of decimal places (default 0) and returns the
same numeric type. `round` rounds half away from zero:

```gb
import io;

io.println((2.567).round(2));      # 2.57
io.println((2.5).round());         # 3.0
io.println((2.9).floor());         # 2.0
io.println((2.1).ceil());          # 3.0
io.println((2.999).truncate(2));   # 2.99
```

These work on `float` too (`(3.14159f).round(2)` is the float `3.14`).

#### Mixed arithmetic

Arithmetic between `decimal` and `int` promotes the `int` to `decimal` and
returns `decimal`:

```gb
decimal price = 9.99;
int     qty   = 3;
decimal total = price * qty;   # 29.97 (exact)
```

Arithmetic between `decimal` and `float` is not directly supported - cast one
side explicitly:

```gb
decimal d = 1.5;
float   f = 2.0f;
decimal result = d * (f as decimal);
```

#### Type conversions

```gb
decimal d = 3.75;
int     i = d as int;     # 3  (truncates toward zero)
float   f = d as float;   # 3.75 (approximate; may lose precision)
string  s = d as string;  # "3.75"

# Convert from string or int
decimal fromStr = "12.50" as decimal;
decimal fromInt = 7 as decimal;
```

`as type` is the idiomatic cast. The equivalent conversion methods
(`toInt`, `toDecimal`, `toFloat`, `toString`, `toBool`) are an
alternative that allows chaining and, for `toDecimal`, finer control: it
takes an optional precision and rounds to that many decimal places in a
single step.

```gb
import math;

decimal pi4 = math.pi().toDecimal(4);   # 3.1416 (rounded, as a decimal)
decimal exact = (7).toDecimal();         # 7.0 (no rounding)
```

Casting a fractional decimal to `int` truncates toward zero. If exact integer
conversion is needed, verify first:

```gb
if (d.isZero() || (d - (d as int as decimal)).isZero()) {
    int whole = d as int;
}
```

## Collections

```gb
list<int> nums = [1, 2, 3];
dict<string, int> scores = {"ada": 10, "grace": 12};
set<int> ids = {1, 2, 2, 3};
```

Indexing is zero-based. Negative indexes count from the end:

```gb
nums[0];
nums[-1];
scores["ada"];
```

Use `length()` to count the number of elements or entries in a collection:

```gb
import io;

list<int> nums = [1, 2, 3];
set<int> unique = {1, 2, 2, 3};
dict<string, int> scores = {"ada": 10, "grace": 12};

io.println(nums.length());   # 3
io.println(unique.length()); # 3
io.println(scores.length()); # 2
```

Use `isEmpty()` when you only need to know whether a collection has no
elements:

```gb
import io;

if (!nums.isEmpty()) {
    io.println(nums.first());
}
```

Use `hasKey` or `contains` for dictionary key membership:

```gb
import io;

let data = {"name": "Ada", "middle": null};
io.println(data.contains("middle")); # true
io.println(data.hasKey("missing"));  # false
```

List mutation works in place (1.16.0): `push`, `removeAt`, and the other
mutators modify the receiver and return it, so calls chain. `append` and
`extend` also mutate in place but return `null`. Dict mutators (`set`,
`delete`) modify in place too.

```gb
nums.append(4);          # in place; nums is now [1, 2, 3, 4]
nums.push(5);            # in place; returns nums, so pushes chain
nums.removeAt(0);        # in place; removes index 0
scores.set("linus", 7);  # in place
scores.delete("ada");    # in place
```

Use `copy()` (or `sorted()` / `reversed()`) when you need a modified copy
that leaves the original untouched.

To build a transformed collection rather than update the original, use the
list methods `xs.map(f)` and `xs.filter(p)`, which return new lists, or the
`collections` module's helpers (`collections.map`, `collections.filter` and
related functions) for other collection types and combinators.

### Spread in collection literals

A list, dict, or set literal can include `...source` entries that splice
the source collection's elements into the new collection. The pattern
mirrors how `...args` works at function call sites.

```gb
import io;

let xs = [1, 2, 3];
io.println([0, ...xs, 4]);                 # [0, 1, 2, 3, 4]

let defaults = {"port": 80, "tls": false};
let opts     = {...defaults, "port": 443}; # {"port": 443, "tls": false}

let extra = {"x": 0, ...defaults};         # {"x": 0, "port": 80, "tls": false}

let small = {1, 2, 3};
let big   = {0, ...small, 4};              # set{0, 1, 2, 3, 4}
```

Rules:

- **List spread** requires a list source. The source's elements are inserted in
  order at the spread position.
- **Dict spread** requires a dict source. Subsequent entries (and later spreads)
  overwrite earlier values on key collision - last write wins.
- **Set spread** accepts a set or a list source; duplicates collapse naturally.
- A spread source of any other type raises a `RuntimeError`, for example
  `dict literal spread source must be dict, got int`.
- A literal whose entries are all spreads (`{...a}`, `{...a, ...b}`) is treated
  as a dict by default. To force a set, include at least one bare element:
  `{x, ...s}`.
- In a typed declaration, each dict spread source must fit the declared type:
  `dict<string, int> copy = {...counts};` is accepted when `counts` is a
  `dict<string, int>`, and spreading a `dict<string, string>` there is a
  compile error. A source typed `any` is checked when the literal is built.

## Operators

Arithmetic, comparison, equality, boolean, bitwise, null coalescing, optional
chaining, ternary, and casts are available:

```gb
let total = price * quantity;
let ok = enabled && count > 0;
let name = maybeName ?? "anonymous";
let city = user?.address?.city;
let text = value as string;
let label = count > 0 ? "items" : "empty";
```

Arithmetic operators (`+ - * / // % **`) work on any mix of `int`, `float`
and `decimal` (except `decimal` with `float`, which needs a cast), and `+`
also joins two strings. Bitwise operators (`& | ^ << >>`) take two ints.
Nothing else is converted: `"n=" + 5`, `"ab" * 2`, `true + true` and
`bytes + bytes` throw `TypeError: unsupported operands`. When both operand
types are known statically, `geblang check` (and `run`/`test`) reports the
same error before the program runs, for plain expressions and for compound
assignment to a variable, field or element. Interpolate or cast instead:
`"n=${5}"` or `"n=" + (5 as string)`. Operands typed `any`, and classes that
define operator methods such as `__add`, are checked when the operator runs.

The `in` operator tests membership and returns a `bool`: element for lists,
key for dicts, member for sets, substring for strings, and value-in-range for
ranges. Negate with `!`. (A range literal needs parentheses because `..` binds
looser than `in`: `x in (1..10)`.)

```gb
import io;

io.println(2 in [1, 2, 3]);        # true
io.println("id" in {"id": 1});     # true (key membership)
io.println("ell" in "hello");      # true (substring)
io.println(5 in (1..10));          # true
io.println(!(9 in [1, 2, 3]));     # true
```

User classes can support `in` by implementing `__contains` (see the classes
chapter); `for x in collection` loops are unaffected by the operator.

### Identity: `is` and `is not`

`==` compares values; `is` asks whether two references are the same object.
For instances, lists, dicts, sets, function values, tasks, and generators, `x is
y` is `true` only when both name one object, so a change made through one is
seen through the other. Two equal but separately built values are `==` without
being `is`. `is not` is the negation.

```gb
import io;

class Point {
    int x;
    func Point(int x) {
        this.x = x;
    }
}

let a = Point(1);
let b = a;
io.println(a is b);              # true  (same object)
io.println(a is Point(1));       # false (equal fields, different object)
io.println(a == Point(1));       # true

let items = [1, 2];
let alias = items;
alias.push(3);
io.println(items is alias);      # true
io.println(items is [1, 2, 3]);  # false
io.println(items is not alias);  # false
```

Numbers, strings, `bool`, `bytes`, enum members, and `null` have no object
identity to observe, so `is` compares them by type and value: `1 is 1` and
`"a" is "a"` are `true`, while `1 is 1.0f` is `false` even though `1 == 1.0f`.

A function value is identical to its copies. A named function or static method
is identical to itself wherever it is referenced (`helper is helper`). Each
evaluation of an anonymous `func` literal, and each `obj.method` binding,
creates a new value, so `obj.method is obj.method` is `false`; keep the value in
a variable to compare it later.

Function values have no other notion of equality, so `==` and `!=` on them
agree with `is`: `helper == helper` and `reflect.function("helper") == helper`
are `true`, an imported function equals itself however it is reached, and an
overload set equals itself. A static method value is the same value
`reflect.staticMethod` returns, overloaded or not, so `reflect.staticMethod(K,
"make") is K.make` is `true`, also for a class imported from another module;
a subclass that inherits the whole overload set gives the parent's value
(`Sub.make is K.make`), while one that adds an overload has its own. Function
values key dicts and sets the same way, so `{helper, reflect.function("helper")}`
has one element.

Identity holds across modules. A function passed into another module comes back
as the same function, whether that module returns it, stores it and hands it
back later, or puts it in a returned list or dict: `donor.echo(helper) is
helper` is `true`, inside the other module as well as in yours, and calling the
function still runs it in the module that declared it.

The ternary operator `condition ? then_expr : else_expr` is a compact inline
conditional. The condition must be a `bool` - values are never implicitly
treated as truthy or falsy:

```gb
import io;

let status = isActive ? "on" : "off";
io.println(score > 90 ? "A" : (score > 70 ? "B" : "C"));
```

Compound assignment operators are available for all binary operators:

```gb
x += 1;
x -= 1;
x *= 2;
x /= 4;
x //= 3;
x %= 10;
x **= 2;
x &= 0xff;
x |= 0x01;
x ^= mask;
x <<= 2;
x >>= 1;
n ??= "default";   # assigns only if n is null
```

When the target is a field, a static field or an element, its receiver and
index are evaluated once: `next().total += 5` calls `next()` a single time and
`xs[pick()] *= 2` calls `pick()` a single time, reading and writing the same
element. A compound assignment used as a value yields the value it stored
(after any field decorators).

### Increment and decrement

`++` and `--` add or subtract one. They work on variables, instance fields,
static fields (including ones inherited from a parent class or declared in
another module) and list or dict elements, and behave exactly like `+= 1` and
`-= 1`: the same numeric rules for `int`, `decimal` and `float`, the same field
decorators, `__get`/`__set` and `__index`/`__setIndex` hooks, and the same errors
(for example a `TypeError` when the field is `null`).

Postfix (`x++`) evaluates to the value before the change; prefix (`++x`) to the
value after it:

```gb
let counter = Counter();
counter.hits++;              # statement form
let before = counter.hits++; # old value
let after = ++counter.hits;  # new value
Counter.created--;           # static field
scores[i]++;                 # list element
totals["eu"]--;              # dict entry
```

The receiver and the index are evaluated once, so `next().count++` calls
`next()` a single time and `xs[i++]++` advances `i` by one. The operand must be
a variable, a field or an index expression; `5++` or `(a + b)++` is a compile
error, and so is `obj?.count++`.

Conditions are explicit. Values are not implicitly treated as truthy or falsy;
a non-`bool` condition raises `TypeError` (see
[Control flow](04-control-flow.md#conditionals)):

```gb
import io;

if (name != "") {
    io.println(name);
}

if (items.length() > 0) {
    io.println(items.first());
}
```

## Closing Bodies

Every body opened with `{` must close with `}`, including the last declaration
in a file. An unfinished class, function, interface, enum, match or select body
is a syntax error at end of input.

Expressions and blocks may nest at most 1000 levels deep; deeper source is a
syntax error.
