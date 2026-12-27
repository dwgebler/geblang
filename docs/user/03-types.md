# Types

## Primitive Types

| Type | Description | Operations |
|------|-------------|------------|
| `int` | Arbitrary-precision signed integer (no overflow). | [Numeric methods](#numeric-methods) |
| `decimal` | Exact base-10 number (arbitrary precision, no binary rounding). | [Numeric methods](#numeric-methods) |
| `float` | 64-bit IEEE-754 binary floating point. | [Numeric methods](#numeric-methods) |
| `bool` | `true` or `false`. | [Boolean methods](#boolean-methods) |
| `string` | Immutable UTF-8 text. A single character is just a length-one string; there is no separate `char` type. | [String methods](stdlib/09-text.md) |
| `bytes` | Immutable sequence of raw bytes. | [bytes instance methods](#bytes-instance-methods) |
| `null` | The absence of a value. | - |
| `any` | A dynamic value at typed boundaries (decoded JSON, request data). | - |

Collection types:

| Type | Description | Operations |
|------|-------------|------------|
| `list<T>` / `T[]` | Ordered, growable sequence. | [Collection methods](stdlib/08-collections.md) |
| `dict<K, V>` | Insertion-ordered key/value map. | [Collection methods](stdlib/08-collections.md) |
| `set<T>` | Unordered collection of unique values. | [Collection methods](stdlib/08-collections.md) |

Every method list in this chapter is the set the engine actually
recognises - the same source powers `dir(value)`, editor completion,
and `geblang check`, so completion never lags the language.
Primitive method names are case-sensitive: use `isEmpty()`, `toInt()`,
and `startsWith()` exactly as documented.

Runtime and framework types include `Type`, `Task<T>`, `generator<T>`,
`iterable<T>`, classes, interfaces, and enums.

`func` (or its aliases `callable` and `function`) is the catch-all type for
any callable value - a function, lambda, method reference, or closure. Use it
when storing a function in a field or accepting one as a parameter:

```gb
class Scheduler {
    func cb;
    func Scheduler(func cb) {
        this.cb = cb;
    }
    func fire(): void {
        let handler = this.cb;
        handler();
    }
}
```

To say which arguments the callable takes and what it returns, write a
signature type such as `func(int x, string sep): bool`; values passed or
assigned to it are checked against it. See Typed Callables in Functions And
Callables.

Use concrete collection element types whenever possible:

```gb
list<string> names = ["Ada", "Grace"];
dict<string, int> scores = {"Ada": 10};
```

Use `any` at dynamic boundaries such as decoded JSON, request dictionaries, and
extension responses. Convert or validate it before passing values deeper into
typed application code.

`string.length()` counts Unicode characters; `string.byteLength()` counts
stored UTF-8 bytes without allocating a bytes copy. For example,
`"\u{20ac}".length()` is 1 and `"\u{20ac}".byteLength()` is 3.

## Numeric methods

`int`, `decimal`, and `float` share a core set of numeric operations.
The rounding family returns the *same* type (keeping a `decimal` a
`decimal`), unlike `math.floor/ceil/round`, which return `int`. See
[stdlib/11-math-datetime](stdlib/11-math-datetime.md) for the `math`
module.

Common to all three numeric types:

| Method | Returns | Description |
|--------|---------|-------------|
| `abs()` | same type | Absolute value. |
| `sign()` | `int` | `-1`, `0`, or `1` by sign. |
| `clamp(lo, hi)` | same type | Constrain to the range `[lo, hi]`. |
| `isBetween(lo, hi)` | `bool` | True if `lo <= value <= hi`. Bounds may be any numeric type; `lo > hi` throws `ValueError`, and `NaN` is never between. |
| `isPositive()` | `bool` | True if `> 0`. |
| `isNegative()` | `bool` | True if `< 0`. |
| `isZero()` | `bool` | True if `== 0`. |
| `toString()` | `string` | Text form (see per-type notes below). |

`int` also has:

| Method | Returns | Description |
|--------|---------|-------------|
| `isEven()` | `bool` | True if divisible by 2. |
| `isOdd()` | `bool` | True if not divisible by 2. |
| `toString(base = 10)` | `string` | Format in base 2-36. |
| `gcd(other)` | `int` | Greatest common divisor; never negative, `0.gcd(0)` is `0`. |
| `lcm(other)` | `int` | Least common multiple; never negative, `0` if either value is `0`. |
| `digits()` | `list<int>` | Decimal digits of the absolute value: `(-120).digits()` is `[1, 2, 0]`. |
| `isPowerOfTwo()` | `bool` | True for `1, 2, 4, 8, ...`; false for zero and negatives. |
| `bitCount()` | `int` | Number of 1 bits in the absolute value. |
| `toDecimal()` | `decimal` | Convert exactly. |
| `toDecimal(int places)` | `decimal` | Convert, rounded to `places` digits. |
| `toFloat()` | `float` | Convert to float. |

`decimal` and `float` add the value-keeping rounding family (each takes
an optional `places`, default 0, and rounds half away from zero for
`round`):

| Method | Returns | Description |
|--------|---------|-------------|
| `round(places = 0)` | same type | Round to `places` digits. |
| `floor(places = 0)` | same type | Round down to `places` digits. |
| `ceil(places = 0)` | same type | Round up to `places` digits. |
| `truncate(places = 0)` | same type | Round toward zero to `places` digits. |

`float` additionally has `isNaN()`, `isInf()` and
`isCloseTo(other, relTol = 1e-9, absTol = 0)`, which is true when
`|a - b| <= max(relTol * max(|a|, |b|), absTol)`. The relative tolerance
scales with the values, so comparing against zero needs an `absTol`:
`(0.1f + 0.2f).isCloseTo(0.3f)` is `true`, `(0.0f).isCloseTo(1e-12f)` is
`false` and `(0.0f).isCloseTo(1e-12f, absTol: 1e-9)` is `true`. Primitive
methods take named arguments like any other call. `decimal`
additionally has `format(scale)` and `toString(scale)` for
fixed-scale rendering (a `decimal` is an exact value with no stored
scale, so the default display shows up to 10 places with trailing zeros
dropped; pass a scale for a fixed number of places).

Both `float` and `decimal` have `isInt()`, which reports whether the
value is a whole number. `float.isInt()` is true only for a finite
value equal to its truncation (`3.0f.isInt()` is `true`, `3.5f`, `NaN`,
and infinities are `false`); `decimal.isInt()` is true when the exact
value has denominator 1.

A numeric literal like `2.9` is a `decimal`; floats are written with an
`f` suffix (`2.9f`). Scientific notation follows the same rule: `1e3`
is the exact decimal `1000`, while `1e3f` is a `float`. Decimals display
with up to 10 places by default, dropping trailing zeros (they store an exact
value, not a scale), so use `toString(scale)` or a format spec to fix the
rendered precision:

```gb
import io;
let r = (2.567 as decimal).round(2);
io.println(r);                  # 2.57          (rounded to 2 places)
io.println(r.toString(2));      # 2.57          (pick the display scale)
io.println((2.9).floor());      # 2.0           (2.9 is a decimal; floor keeps the type)
io.println((-7).sign());        # -1
io.println((12).clamp(0, 10));  # 10
io.println((4).isEven());       # true
io.println((255).toString(16)); # ff
io.println((3.1415926536 as decimal).toString(13));  # 3.1415926536000
```

Rendering at a fixed scale rounds. `format(scale)` and `toString(scale)`
round half away from zero to the requested number of places, which is the
usual expectation for displaying a value. To scale a value *down* without
rounding, truncate it to that scale first and then render - the value
already sits at the target scale, so the render step has nothing left to
round:

```gb
import io;
decimal price = 1.246;
io.println(price.format(2));                 # 1.25  (rounds when rendering)
io.println(price.truncate(2).format(2));     # 1.24  (cut off toward zero, then render)
io.println((-1.246).truncate(2).format(2));  # -1.24 (truncates toward zero, not -1.25)
```

The same composition works with `toString`: `price.truncate(2).toString(2)`
yields `"1.24"`. `truncate` does the cutting-off; `format` / `toString`
just choose how many places to show.

### Mixing numeric types

The three numeric types interact by a single rule, designed to protect the
exact types from silent precision loss:

- `int` and `decimal` mix freely and stay exact: `3 + 2.5` is a `decimal`,
  `1 / 2` is the exact `decimal` `0.5` (not truncated).
- `int` and `float` mix in arithmetic by promoting the `int` to `float`:
  `3 + 2.5f` is the `float` `5.5`.
- `decimal` and `float` do **not** mix in arithmetic - `2.5 + 2.5f` is an error,
  reported by `geblang check` when both operand types are known and at runtime
  otherwise. A `decimal` is exact and a `float` is not, so the result type would
  be ambiguous and lossy. Cast one side, choosing the tradeoff: `as float` is
  fast but drops the decimal's exactness; `as decimal` keeps an exact type but
  adopts the float's binary imprecision.

An `int` written where a single `float` or `decimal` value is expected converts
to that type, whether it is a literal or a variable: `float f = 3;` stores the
`float` `3`, `return count;` in a function declared `decimal` returns a
`decimal`, and passing an `int` variable to a `decimal` parameter passes its
`decimal` value. The slots that convert are parameters (including defaults and
variadic arguments), returns, typed variables, and instance, static and
constructor-assigned fields, including a type parameter bound to `float` or
`decimal` (`Box<float>`). Collections never convert: an `int` pushed into a
`list<decimal>` is a `TypeError`, and a `list<int>` is not a `list<decimal>`.
`decimal` and `float` never convert into each other, and an `int` outside float
range is a `TypeError` rather than infinity.

```gb
func half(decimal d): decimal {
    return d / 2;
}

int count = 3;
half(count);             # 1.5 - count arrives as the decimal 3.0
float rate = count;      # float 3
list<decimal> ds = [];
ds.push(count);          # TypeError: cannot push int to list<decimal>
```

The details for literals, which follow the same rule with a few extra forms:

| Situation | Behaviour |
|-----------|-----------|
| Where it applies | Declarations, `return`, field assignments and defaults (static fields too), and arguments to a `float`/`decimal` parameter, positional or named (`half(3)`, `half(k: 2, x: 3)`), including `parent(...)` and `parent.method(...)` |
| Generic parameters | A `T` bound to `float` or `decimal` (`Box<float>(1)`, through `extends Box<float>`, or at the call, as in `meter.read<float>(n)`) converts literals and variables, positional, named or spread, and default values |
| What counts as a literal | `3`, a negated literal such as `-1`, and a conditional whose branches are both literals (`on ? 1 : 2`); a field default must be a plain or negated literal |
| Mixed branches | Each branch of `?:`, `??` and a `match` expression's arms is typed on its own, in every context above and for any call target, including a method reached through `any` and overload selection: in `decimal total = paid ? amount : 0;` the `0` converts, and so does an `int` variable branch |
| Overloads | An overload that takes the `int` as-is wins, including one inherited from another module; otherwise the overload needing the fewest conversions wins. A named argument converts only when every overload agrees on its type |
| Union parameters | Prefer `int` if accepted; otherwise an `int` takes the sole compatible numeric type (`float` or `decimal`). A `float \| decimal` target requires an explicit cast to choose between them |
| Dynamic call targets | Closures and cross-module functions, constructors, methods and `parent` calls convert literals the same way, including a call through a function value (`let f = mod.half; f(3)`), an overload set held in a variable, and a callback another module calls with a literal |

A literal typed as `float` is rounded to the nearest float, so
`float f = 9007199254740993;` stores 2^53, the nearest float. A literal outside
float range is an error rather than infinity: `geblang check` and the compiler
report `integer literal ... is too large for float`, and a call the checker
cannot see through raises `TypeError` when it runs. Write the value as a float
literal or cast explicitly when you mean it.

Because `/` is true division, its result is a `decimal` (or `float`) even when it
divides evenly, so `int n = a / b` is a compile-time error. Use `//` (floor
division) for an integer result, `int n = a // b`, or truncate explicitly with
`int n = (a / b) as int`.

Converting a `float` to `int` (`as int`, `toInt()`, and `math.floor`, `ceil`
and `round` on a float) truncates toward zero to an exact integer of any size:
`1e30f.toInt()` is `1000000000000000019884624838656`. `NaN` and infinity have
no integer value and raise `ValueError`.

`**` with a `decimal` on either side yields a `decimal`. An integer exponent is
exact (`1.5 ** 2` is `2.25`, `2.0 ** -2` is `0.25`); a fractional exponent is
computed in float precision and converted back (`2 ** 1.5` is `2.8284271247...`).
Zero to a negative power, a fractional power with no finite real result such as
`(-2.0) ** 0.5`, and an integer exponent beyond the 64-bit range throw
`RuntimeError`. `int ** int` needs a non-negative exponent; write `2.0 ** -1`
for a reciprocal.

`<<` and `**` raise `ValueError` when the result would need more than
67108864 bits (8 MiB); for a `decimal` result the limit applies to its
numerator and denominator.

Comparisons (`== != < > <= >=`) and membership (`in`, `.contains()`) work across
*all* numeric types and compare by exact value - they never error and never lose
precision. This means they tell the truth: `3 == 3.0f` is `true`, `2.5 == 2.5f`
is `true` (2.5 is exactly representable as a float), but `0.1 == 0.1f` is
`false`, because the binary float `0.1f` is not exactly one tenth.

```gb
import io;

io.println(3 + 2.5f);     # 5.5    (int promoted to float)
io.println(3 + 2.5);      # 5.5  (decimal, exact)
# io.println(2.5 + 2.5f); # error: cannot mix decimal and float in +
io.println(3 == 3.0f);    # true
io.println(0.1 == 0.1f);  # false  (they genuinely differ)
```

## Boolean methods

| Method | Returns | Description |
|--------|---------|-------------|
| `not()` | `bool` | Logical negation. |
| `toString()` | `string` | `"true"` or `"false"`. |
| `toInt()` | `int` | `true` -> 1, `false` -> 0. |

## Nullability

Types are non-null by default. Prefix with `?` to allow `null`:

```gb
import io;

string name = "Ada";
?string maybeName = null;

if (maybeName != null) {
    io.println(maybeName.length());
}
```

A nullable value must be checked or handled before calling methods that require
a non-null value. Optional chaining is useful when absence is acceptable:

```gb
let city = user?.address?.city ?? "unknown";
```

Calling any method on `null` raises a `RuntimeError` ("cannot call method
toString on null"), on both runtimes and for every method, including the
conversion methods below. Use `?.` to skip the call when the receiver is
null, or `as` to convert: `null as string` is `"null"`.

```gb
import io;

?string missing = null;
io.println(missing?.upper());   # null
io.println(missing as string);  # null
# missing.upper();              # RuntimeError: cannot call method upper on null
```

A nullable value can be passed where a non-null type is expected: a function,
method, static method or constructor parameter accepts a `?int` argument
wherever it accepts an `int`, and `geblang check` only rejects the call when the
non-null type itself does not fit. An actual `null` still raises a `TypeError`
when the call runs:

```gb
class Counter {
    func add(int n): int {
        return n;
    }
}

?int maybe = 3;
Counter().add(maybe);             # ok: 3
?int none = null;
# Counter().add(none);            # TypeError: add expects int for parameter 'n', got null
?string text = "x";
# Counter().add(text);            # error: Counter.add expects int for parameter 'n', got ?string
```

### Narrowing and assignment

A `!= null` or `is not null` check, an `instanceof` test (also inside `&&`
chains and `?:`), or an early-return guard narrows a variable for the rest of
that branch. `is null` and `is not null` narrow exactly like `== null` and
`!= null`. An
assignment inside the branch is checked against the variable's declared type,
not the narrowed one, and the variable then takes the assigned value's type:

```gb
func pick(any input): any {
    any value = input;
    if (value instanceof string) {
        value = null;        # ok: value is declared any
    }
    return value;
}

func reset(?string s): ?string {
    if (s != null) {
        s = null;            # ok: s is declared ?string
        # s = 5;             # error: cannot assign int to ?string s
    }
    return s;
}
```

In a `?:` expression the condition narrows the true branch and its negation
narrows the false branch, so the whole expression has the narrowed type wherever
it is used: a declaration, an assignment, a field write, a `return` or a
`yield`:

```gb
import sys;

?string xdg = sys.getenv("XDG_CACHE_HOME");
string base = (xdg != null && !xdg.isEmpty()) ? xdg : "/fallback";
?string name = null;
string shown = (name == null) ? "anonymous" : name;
```

After an assignment in a nested block, a loop body or a closure, the variable
goes back to its declared type once that block ends, since the assignment may
or may not have run. A loop that assigns a narrowed variable drops the
narrowing for the whole loop, including its condition.

A closure created inside a narrowed branch keeps the narrowing it saw when it
was created. If the branch reassigns the variable after creating the closure,
`geblang check` does not flag the closure's use of it; the mismatch surfaces
when the closure runs. Capture the value in a local before creating the closure
if the variable changes afterwards.

## Union types

A parameter or return type can list alternatives separated by `|`. The
caller may pass any value matching one of the branches; the runtime
enforces "any branch matches".

```gb
func get(int | string id): User {
    if (id instanceof string) {
        return User.byName(id as string);
    }
    return User.byId(id as int);
}

get(42);        # int branch
get("ada");     # string branch
```

Union types compose with nullability: `?int | string` is a three-way
union of `int`, `string`, and `null`. You can write the `?` on the
union as a whole or on individual branches; the meaning is the same.

```gb
func parseAge(?int | string raw): int {
    if (raw == null) {
        return 0;
    }
    if (raw instanceof int) {
        return raw as int;
    }
    return (raw as string).toInt();
}
```

Returns work the same way. The body must produce a value matching one
of the declared branches; the caller can narrow with `instanceof` /
`as` or just consume the union directly when an `any`-typed slot
suffices.

```gb
class NotFoundError extends Error {}

func lookup(string key): User | NotFoundError {
    let row = db.findByKey(key);
    if (row == null) {
        return NotFoundError("no user with key " + key);
    }
    return User.fromRow(row);
}
```

When a mismatching value reaches the function boundary, the runtime
throws a `TypeError` with the expected and actual types:

```
get expects int | string for parameter 'id', got bool
```

Catch with `try` / `catch (TypeError e)` - but only when
the mismatch is genuinely runtime-opaque (the value arrives through an
`any`-typed or otherwise dynamic path). A bad value the compiler can already
see at the call site (`get(true)`) is reported as a static error and aborts
before the `try` body runs, so it is not catchable.

The same call-site check applies to union parameters of methods and of
functions, constructors and methods imported from another source module,
positional or named, including a nullable union (`?int | string`) and an
alias of a union (`type Key = int | string`) declared in the other module:
`geblang check` and the compile step reject `lib.maybe(key: true)` as
`lib.maybe expects int | string for parameter 'key', got bool`. An argument
typed `any` is checked when the call runs.

The intersection operator `&` is also supported in parameter and
return positions: a value must match every branch. It's mainly useful
for interface intersection, e.g. `Comparable & Hashable`.

Calls are checked against an intersection parameter the same way as against
a union: an argument fits when its static type satisfies every member, such
as a class implementing both interfaces or a subclass of one. This covers
functions, methods, constructors and methods of a generic class, positional
or named, an alias of an intersection and a nullable alias (`?Key`, which
also accepts `null`), and the functions, constructors and methods of another
source module. Passing a class that implements only `Comparable` is reported
by `geblang check` and before the program runs as
`sortKey expects Comparable & Hashable for parameter 'k', got Version`. An
argument typed `any` or of a type the checker cannot see is checked when the
call runs.

`instanceof` and match type patterns follow the same rule: `v instanceof Comparable & Hashable`,
or an alias `type Key = Comparable & Hashable` tested as `v instanceof Key`, is
true when `v` matches every member. `&` binds tighter than `|`
(`v instanceof A & B | int`), and `?Key` also matches null. Inside
`if (v instanceof Key)`, `geblang check` leaves `v` unchecked rather than
narrowing it to one member, so using it as any of the members is accepted.

A union can also type a local variable or field, written directly or through
a type alias. Every assignment is checked against the branches:

```gb
type IntOrString = int | string;

int | string code = 5;
IntOrString id = 5;
id = "a-17";          # ok: string branch
# id = 1.5;           # error: cannot assign decimal to int | string id
```

Parentheses group part of a type. `&` binds tighter than `|`, so
`A & B | int` already means `(A & B) | int`; write `A & (B | int)` for the
other reading. A function type's return takes everything after the `:`, so
`func(int): int | string` returns `int | string`. To make a function type one
member of a union, group it or name it with an alias:

<!-- doctest:run -->
```gb
import io;

type IntFn = func(int): int;

func describe((func(int): int) | string op): string {
    return op instanceof string ? op : "a function";
}

func describeAlias(IntFn | string op): string {
    return op instanceof string ? op : "a function";
}

io.println(describe((int n) => n + 1));
io.println(describeAlias("label"));
```

```text
a function
label
```

Error messages and reflection add the parentheses only where they are
needed, so `IntFn | string` shows as `(func(int): int) | string`, and
`(int | string) | bool` as `int | string | bool`. A `[]` or `?` after or
before a group applies to the whole group: `(int | string)[]` is a list whose
elements are `int` or `string`, and `?(int | string)[]` is that list or
`null`.

Inside a function body, a union-typed value can be narrowed with
`instanceof` and re-bound via `as`.

A union-typed value can also be passed straight on to another function.
The call is accepted when the receiving parameter takes at least one of
the union's branches, and the receiver checks the actual value at runtime:

```gb
func label(int | string id): string {
    return "${id}";
}

func describe(int | string id): string {
    return "id " + label(id);
}

func double(int n): int {
    return n * 2;
}

func twice(int | string v): int {
    return double(v);
}

twice(21);      # 42
twice("x");     # TypeError: double expects int for parameter 'n', got string
```

A call is only a static error when no branch of the union could match
the parameter.

When a call made through a dynamic value (an `any` binding, a function value,
a field decorator) both omits a required argument and passes one of the wrong
type, the missing argument is reported: `two(5)` against
`func two(string label, int v)` raises `two missing argument v`, not a
`TypeError` for `label`.

### Runtime return checks

Every return annotation other than `void` and `any` is checked at runtime,
using the same rules as parameter checks. This covers primitives, collections
and their element types, classes, interfaces, enums, `func`, unions, and
nullable types. A mismatch the compiler cannot see raises a `TypeError`:

```gb
interface Shape {
    func area(): int;
}

class Dog {
    func Dog() {}
}

func ids(list raw): list<int> {
    return raw;
}

func first(list items): Shape {
    return items[0];
}

ids(["a"]);       # TypeError: ids expects list<int> return, got list<string>
first([Dog()]);   # TypeError: first expects Shape return, got Dog
```

A function that falls off the end without returning returns `null`, which
fails a non-nullable return annotation such as `Dog` or `int`.

A function, method or function literal with no return annotation returns a
dynamic value. Its result may be passed to any parameter, assigned to any
typed variable or returned from any typed function without a compile-time or
`geblang check` error; the receiving parameter, variable or return annotation
checks the actual value at run time. A function annotated `: void` is not
dynamic: passing its result to a typed parameter is still an error.

```gb
func count() {
    return 5;
}

func word() {
    return "w";
}

func double(int n): int {
    return n * 2;
}

double(count());  # 10
double(word());   # TypeError: double expects int for parameter 'n', got string
```

A type parameter in a return or parameter type is checked against the type
bound for it: the receiver's binding (`Box<string>`), an explicit call type
argument (`first<string>(...)`), or the enclosing function's binding for a
closure. This applies at any depth, so `list<T>`, `dict<string, T>`, `T[]` and
`list<T> | string` check each element against the binding. A binding inferred
only from the arguments is not enforced, and when `T` is unbound any value is
accepted. Generator functions are not checked. A failing check names the bound
type, as parameter errors do: `Box<int>().get("s")` with `func get(any v): T`
raises `Box.get expects int return, got string`, and the same holds for
interface defaults and closures.

Casts to a class's type parameter follow the same rule. Inside a generic class
created without type arguments (`Box()`, or a subclass declared as
`class Sub<T> extends Box<T>` and created as `Sub()`), the unbound `T` casts
like `any`: `v as T`, `v as ?T` and `v as list<T>` return the value unchanged,
in methods, constructors, static methods and closures declared in the class.
Once `T` is bound (`Box<int>()`, `class IntBox extends Box<int>`), the cast
checks against the binding and raises `TypeError` on a mismatch. A function's
or method's own type parameter (`func cast<T>(any v): T`) has no class
instance to fall back on, so casting to it without a type argument raises
`TypeError`.

The difference is deliberate. A class type parameter belongs to an instance,
and a raw instance has opted out of binding it, so treating it as `any` matches
how the instance's parameters and returns are already checked. A generic
function's or method's type parameter is chosen per call: when the call gives
no type argument there is nothing to check against, and a cast or `instanceof`
that silently accepted any value would hide the missing argument, so both stay
strict.

`instanceof` follows the same rule: with `T` unbound in a raw instance,
`v instanceof T` is `true` for any non-null value (matching `v as T`) and
`false` for `null`; `v instanceof ?T` is `true` for every value. Bound, it
checks against the binding as before:

<!-- doctest:run -->
```gb
import io;

class Box<T> {
    func accepts(any v): bool {
        return v instanceof T;
    }
}

io.println(Box().accepts("text"));
io.println(Box().accepts(null));
io.println(Box<int>().accepts("text"));
```

```text
true
false
false
```

A class type parameter is bound only by explicit type arguments (`Box<int>()`),
a typed declaration or parameter (`Box<int> b = Box();`), the constructor's
`T`-typed parameters, or a subclass's extends clause. Calling a method on a raw
instance never binds it, so a raw `Box()` stays raw however its methods are
called. A subclass may rename the parameter (`class Named<X> extends Box<X>`):
created raw it leaves `Box`'s `T` unbound, and `Named<int>()` binds it to `int`
through every level of the chain, in the same module or across modules.

Interface default methods see the interface's own type parameters, bound
through the implementing class's implements clause. In
`class Raw<T> implements Holder<T>`, a raw `Raw()` leaves `Holder`'s `T`
unbound, so a default's `v as T` casts like `any` and `v instanceof T` matches
any non-null value; `Raw<int>()`, `class IntHolder implements Holder<int>` and
renamed parameters (`class Cell<Z> implements Holder<Z>`) bind it, and a
failing cast names the bound type (`cannot cast Item to int`). This holds for
defaults declared in another module too.

Type arguments also flow through interface extends clauses. With
`interface Titled<A> extends Holder<A>`, `class IntT implements Titled<int>`
binds `Holder`'s `T` to `int`, so `Holder`'s defaults check parameters,
returns, casts and `instanceof` exactly as for `implements Holder<int>`. This
holds through renamed parameters, longer chains, several parent interfaces
(`interface Both<X, Y> extends Holder<X>, Named<Y>`), aliases
(`type IntHolder = Holder<int>; interface Fixed extends IntHolder {}`) and
module boundaries. A raw implementer (`class Raw implements Titled {}`) leaves
`T` unbound.

### Runtime checks on typed variables

A typed variable is checked against its declared type whenever it is bound:
at its declaration, on every reassignment (including compound assignment such
as `+=`), and for a typed loop variable on each iteration. Parameters are
typed variables too, so reassigning one inside the body is checked. A value
the compiler can already prove (a literal, arithmetic on typed operands, a
typed local, a constructor call, a call to a function with a declared return
type, an `int` range in a loop) is not re-checked. A value arriving through
`any` (an `any` parameter, variable or field, an element of a `list<any>`, a
call returning `any`, or a `?:` or `??` branch of one) is accepted by
`geblang check` and the compiler, and checked when it is written; a mismatch
raises a `TypeError`:

```gb
func raw(any x): any {
    return x;
}

string s = raw(5);              # TypeError: type error: cannot assign int to string
string t = "a";
t = raw(5);                     # TypeError: type error: cannot assign int to string
for (string n in raw([1])) {}   # TypeError: type error: cannot assign int to string
```

A `list`, `dict` or `set` written without element types accepts any elements,
and still refuses a value of another kind: `list rows = raw(5)` raises
`cannot assign int to list`. The same goes for `?list`, a union, and an alias.

An `int` takes a `float` or `decimal` variable's type on reassignment as it
does on declaration, so `float f = 1.0f; f = 5;` stores a `float`, and so does
`float f = raw(5)`. A `decimal` value is not a `float`: `float f = raw(1.5)`
raises a `TypeError`. Untyped variables (`let x = ...`) and variadic parameters
are not checked.

`geblang check` reads each branch of a `?:` or `??` value on its own wherever
the value is written: a reassignment (including `??=`, a field, a union or
nullable variable, and a `let` whose type was inferred) or an argument to a
function, constructor, method or built-in. A branch that cannot fit is an
error even when the other branch fits; a branch typed `any` is left to the
runtime check:

```gb
func pick(bool on, ?string maybe): string {
    string s = "a";
    s = on ? "b" : "c";  # ok
    # s = on ? 5 : "c";  # error: cannot assign int to string s
    # s = maybe ?? 4;    # error: cannot assign int to string s
    return s;
}
```

A type parameter in a variable's declared type (`T x`, `?T x`, `list<T> xs`)
is checked against its binding whenever the variable is assigned: in a method
of a `Box<decimal>`, `T held = "s";` is a `TypeError` and `T held = 2;` stores
the `decimal` `2.0`. A method's own type parameter hides its class's parameter
of the same name, and closures see the binding of the code that defines them.
A type parameter with no binding accepts any value, and the rest of the type is
still checked, so `list<T> xs` must hold a list.

## Casts And Type Checks

```gb
import io;

let text = value as string;
io.println(value instanceof string);
io.println(user instanceof User);
```

`typeof(value)` returns a `Type` value. Compare it with a built-in type name,
class name, or `.type` selector for exact runtime type equality; use
`instanceof` when subclasses or interface implementations should match:

```gb
import io;

io.println(typeof("x"));             # string
io.println(typeof(typeof("x")));     # Type
io.println(typeof("x") == string);   # true
io.println(typeof("x") == "string"); # true (compare to a type-name string)
io.println("x" instanceof string);   # true

class User {}

User u = User();
io.println(typeof(u) == User);     # true
io.println(typeof(u) == "User");   # true
io.println(u.type == User);        # true (shorthand for typeof)
io.println("x".type == string);    # true
io.println(string.type);           # string
```

The `.type` selector is a shorthand for `typeof` - `expr.type` is equivalent to
`typeof(expr)`. Primitive type names (`string`, `int`, `bool`, `decimal`, etc.)
and class names can be used directly as type values in comparisons.

`Type` comparisons match by NAME: `typeof(x) == SomeClass` is true for any
class named `SomeClass`, even one declared in a different module. `instanceof`,
by contrast, is module-exact and is the precise runtime check: its right-hand
side resolves to the specific class or interface declaration in scope and
matches by identity, walking the value's real parent chain (subclasses and
interface implementations still match). `x instanceof a.Config` is false for an
instance of a same-named `b.Config` from another module. Class values are
likewise module-exact (`a.Config == b.Config` is false for two same-named
classes), and `reflect.location(SomeClass)` reports the declaring module. When
two modules declare same-named classes, use `instanceof` (or a class-value
comparison) rather than `typeof` to distinguish them.

A `TypeError` that rejects a value whose class or enum shares its name with the
declared type names both with their modules, so the two sides never read the
same: `collect expects set<a.Role> return, got set<b.Role>`. This applies to
returns, yields, parameters, field writes, typed variables and casts, including
the element a collection cast blames:
`cannot cast list to list<Part>: [0] is lib.Part, not Part`. Types declared in
the program being run read without a module; under `geblang -m app` the entry
module is imported, so its types read `app.Part`.

`v instanceof any` is true for every value, including `null`. A nullable
target `?T` is true when `v` is `null` or when `v instanceof T` is true, for
every kind of `T`: primitives, classes, interfaces, enums, generic types such as
`?list<int>`, unions and type aliases. Match type patterns (`case ?int n`) follow
the same rule. Element types inside a generic keep their own nullability, so
`[null] instanceof list<int>` stays false.

```gb
import io;

class P {}

io.println(null instanceof any);    # true
io.println(null instanceof ?int);   # true
io.println(5 instanceof ?int);      # true
io.println("x" instanceof ?int);    # false
io.println(P() instanceof ?P);      # true
io.println(null instanceof P);      # false
```

A `Type` is its own value, not a string, so it does not concatenate with
`+` directly. Compare it to a type or a type-name string (both shown above);
to build a message from it, convert with `as string` or interpolate it:

```gb
import io;

io.println(typeof(u) as string);   # "User"
io.println("got a ${typeof(u)}");  # "got a User"
# "got a " + typeof(u)             # error: a Type is not a string
```

### Checked collection and class casts

`as` validates the complete target type, including nested collection elements
and a generic class's recorded arguments. For example, `["bad"] as list<int>`
raises `TypeError`, as does casting a `Box<string>` instance to `Box<int>`.
Successful instance casts preserve identity. `?int[]` means a nullable list of
integers; `list<?int>` permits null elements instead. `T[]` is the same type
as `list<T>` everywhere a type is written, including `instanceof` and explicit
type arguments: `isType<int[]>([1, 2])` and `[1] instanceof int[]` are true.
The element keeps its own type arguments, so `Box<int>[]` is `list<Box<int>>`.
Each `[]` adds a level: `int[][]` is `list<list<int>>`, `int[][][]` is
`list<list<list<int>>>`, and `?int[][]` is a nullable list of `int[]`.

Class identity includes its declaring module. Import aliases and re-exported
classes retain that identity; an unrelated class with the same name does not
satisfy the cast. A qualified factory name used as a type resolves to the
factory's declared return class, preserving facade APIs.

The same identity applies to every runtime type check: parameters, typed
variable declarations, and writes into typed lists, sets and dicts (`push`,
index and key assignment) accept a class, interface or enum value only when its
type, a parent class or an implemented interface (including that interface's
parents) is the declared type from the declaring module. A `list<b.Named>`
rejects an object that implements a different module's `a.Named`, even though
both interfaces are called `Named`. This holds wherever the code runs: a list
created as `list<Named>` in one module keeps checking that module's `Named`
after it is passed to another.

Types that native modules export, such as `datetime.Instant`,
`errors.StackTrace` and `io.FileHandle`, match under any import alias of their
module: after `import datetime as dt;`, `dt.Instant`, `list<dt.Instant>` and
`now instanceof dt.Instant` accept the values `datetime` returns, on both
runtimes and across modules.

### Conversion methods

`value as type` is the idiomatic cast. Primitives also carry conversion
methods (`toInt`, `toDecimal`, `toFloat`, `toString`, `toBool`) that do
the same thing but chain cleanly and, in two cases, offer finer control:

- `toDecimal(places)` rounds to a precision while converting, returning a
  `decimal` (`math.pi().toDecimal(4)` -> `3.1416`). With no argument it
  is a plain cast.
- `toInt(base)` on a string parses in the given base.

`toString()` works on every non-null primitive value, collections included:
on a list, dict, set or range it returns the same text as `value as string`
and `"${value}"` (`[1, 2].toString()` is `"[1, 2]"`). The other conversion
methods raise `TypeError` ("cannot cast list to int") for a collection, as
`as` does.

Only primitives carry them: on a function, method value or type value
(`int`) every conversion method raises `RuntimeError`
("unknown method func.toInt"), while `value as string` still renders it.

Unlike `as`, the conversion methods need a receiver: `x.toString()` raises
a `RuntimeError` when `x` is null, while `x as string` yields `"null"`.

For input that may be invalid, strings offer `toIntOrNull(base)`,
`toDecimalOrNull()`, and `toFloatOrNull()`. They return null when the
corresponding conversion cannot parse the text, avoiding a separate
predicate and second parse:

```gb
let count = "42".toIntOrNull(); /* 42 */
let missing = "no".toIntOrNull(); /* null */
let hex = "ff".toIntOrNull(16); /* 255 */
```

With no base argument, integer parsing matches `toInt()`, including
`0x`/`0o`/`0b` prefixes and digit separators. An explicit base must be
2..36 and uses the existing base parser. Invalid API arguments still
raise errors; for example, `"12".toIntOrNull(1)` raises `ValueError`.
Decimal and float parsing retain the precision and syntax of their
existing conversions; these helpers do not impose domain validation.

To test before converting (instead of catching a thrown error), a
string carries three non-throwing predicates:

- `isInt()` is `true` exactly when `toInt()` would succeed (same parse:
  signs, `0b`/`0o`/`0x` bases, and `_` separators).
- `isDecimal()` is `true` exactly when `toDecimal()` would succeed.
- `isNumeric()` is `true` when the string parses as an int or a decimal
  (`isInt() || isDecimal()`).

Strings also carry validation predicates: ASCII character classes
(`isDigits`, `isAlpha`, `isAlphanumeric`, `isLower`, `isUpper`,
`isAscii`), format checks (`isHex`, `isUuid`, `isEmail`, `isUrl`) and
`isUtf8`. See the text reference for the exact rules.

The value-keeping rounding methods (`round`, `floor`, `ceil`,
`truncate`) and the `sign` / `clamp` helpers also live on the numeric
types; see [Numeric methods](#numeric-methods) above for the full list.

### Generic type parameters and built-in collections

Concrete collection types are retained by the backing storage. Wider covariant
references and `any` aliases do not replace them, and every write checks the
backing type. After the first validation, compatible typed boundaries compare
metadata without scanning the elements. Nested concrete collections retain their
own guarantees. See [collection semantics](stdlib/08-collections.md) for nested
writes and copies.

Explicitly dynamic collections remain mixed-type. A `list<any>` containing
integers can be passed to a `list<int>` parameter, but this validates the current
contents without narrowing the backing type. A later string insertion remains
valid and the next `list<int>` call rejects the mixed contents. Such dynamic
boundaries continue to scan.

`typeof([1, 2, 3])` returns `list` (not `list<int>`); the base type
name remains the canonical identifier for the kind. There is no
`Type<T>` expression syntax.

The element-type bindings on `list<T>`, `dict<K,V>`, and `set<T>`
are **preserved when the value flows through a typed declaration or
parameter boundary**. The runtime attaches a reified
tag that downstream `reflect.typeBindings` and `instanceof` checks
can read:

```gb
import reflect;

list<int> xs = [1, 2, 3];
reflect.typeBindings(xs);    # {"T": "int"}
xs instanceof list<int>;     # true
xs instanceof list<string>;  # false

# An untagged collection (no typed boundary) has no bindings;
# reflect.typeBindings returns an empty dict and instanceof
# walks the elements structurally.
let raw = [1, 2, 3];
reflect.typeBindings(raw);   # {}
raw instanceof list<int>;    # true (every element is int)
raw instanceof list<string>; # false
```

`any` is universally accepting: every list satisfies `list<any>`,
every dict satisfies `dict<K, any>`, and so on. Union arguments
match elementwise on untagged collections and tag-satisfies on
tagged ones, so both cases below hold:

```gb
[1, "f", true] instanceof list<string | bool | int>;  # true
xs instanceof list<int | string>;                   # true
```

`dict<K,V>` exposes the tag as `{"K": "...", "V": "..."}`;
`set<T>` exposes `{"T": "..."}`.

Class, interface and enum element types compare by module identity, tagged
or not. After `from shapes import Point as P`, a `list<P>` satisfies
`instanceof list<shapes.Point>` and `instanceof list<P>`, but not
`instanceof list<Point>` when the current module declares its own `Point`. An
untagged list passes when every element is an instance of the named class
(subclasses included); a tagged list passes when its tag names the same
class. Nested, nullable and union element types follow the same rule.

Type annotations on parameters using generic collections are enforced at typed
function/method call boundaries and typed declaration boundaries:
`list<int>` on a parameter checks that the value is a list **and** that every
element is an `int` when the call is made. The same boundary check applies when
a typed variable is declared or reassigned (see
[Runtime checks on typed variables](#runtime-checks-on-typed-variables)).

```gb
func sumInts(list<int> items): int {
    let total = 0;
    for (item in items) {
        total = total + item;
    }
    return total;
}

func raw(any x): any {
    return x;
}

sumInts([1, 2, 3]);          # ok
sumInts(raw(["a", "b"]));    # TypeError: sumInts expects list<int> for parameter 'items', got list (element at index 0 is string)

list<int> nums = [1, 2, 3];          # ok
list<int> bad  = raw(["a", "b"]);    # TypeError: type error: cannot assign list to list<int> (element at index 0 is string)
```

When the mismatch is visible in the source, as in `sumInts(["a", "b"])` or
`list<int> bad = ["a", "b"]`, the analyzer reports it before the program runs.

The error message names the function (or variable), the expected type and
the first element that does not fit:

```
sumInts expects list<int> for parameter 'items', got list (element at index 0 is string)
type error: cannot assign list to list<int> (element at index 0 is string)
```

If you need a custom error message you can inspect elements yourself before
calling or assigning.

Typed boundaries attach a tag to primitive collections and to the collections
nested inside them. Direct writes check that tag, including writes through a
wider type such as `list<any>`, and a write into a collection of collections
checks the written value's nested element types as well (see the write barrier
section below).

### Reified generics on user-defined classes

Generic type parameters **are** preserved for user-defined generic classes.
`reflect.typeBindings(instance)` returns a dict mapping each type parameter
name to the concrete type it was bound with:

```gb
import reflect;
import io;

class Box<T> {
    T value;
    func Box(T v) {
        this.value = v;
    }
}

Box<string> b = Box("hello");
io.println(typeof(b) == Box);              # true
io.println(reflect.typeBindings(b));       # {"T": "string"}
io.println(reflect.typeBindings(b)["T"]);  # string
```

Writing the type arguments fixes them: the constructor converts an `int` for a `T`
that is `float` or `decimal`, and refuses a value that does not fit. This covers
default values too, so give a parameter of type `T` a default only when it fits every
type the class is used with:

```gb
import io;

class Range<T> {
    T low;
    T step;

    func Range(T low, T step = 1) {
        this.low = low;
        this.step = step;
    }
}

int start = 3;
io.println(typeof(Range<float>(start).low));   # float
io.println(typeof(Range<float>(start).step));  # float

try {
    Range<string>("a");
} catch (TypeError e) {
    io.println(e.message);  # Range expects string for parameter 'step', got int as its default value
}
```

Use `reflect.typeOf(value)` when you want a stdlib function form that can be
passed around like any other callable.

## The bytes Type

`bytes` represents a raw, immutable sequence of octets. It is the correct type
for binary data: file content read in binary mode, cryptographic hashes and
ciphertext, compressed payloads, HTTP request/response bodies that are not
guaranteed to be valid UTF-8, and any value that must survive a round-trip
without text encoding assumptions.

`bytes` is distinct from `string`. A `string` is always valid text encoded as
UTF-8. A `bytes` value is just a sequence of unsigned octets with no inherent
encoding; converting it to `string` requires an explicit call.

### Creating bytes values

Use the `bytes` module to produce `bytes` values:

```gb
import bytes;

let raw  = bytes.fromString("hello");          # encode UTF-8 string to bytes
let hex  = bytes.fromHex("48656c6c6f");        # decode hexadecimal
let b64  = bytes.fromBase64("aGVsbG8=");       # decode Base64
let both = bytes.concat(raw, hex);             # join two byte sequences
```

### bytes instance methods

`bytes` values expose these methods directly:

| Method | Returns | Description |
|--------|---------|-------------|
| `length()` | `int` | Number of bytes (also available as the `.length` property) |
| `isEmpty()` | `bool` | True when length is zero |
| `get(int index)` | `?int` | Byte value at position (0-255); negative indexes count from the end; `null` when out of range |
| `contains(needle)` | `bool` | True if the byte value or byte sequence `needle` appears anywhere |
| `toString()` | `string` | Decode as UTF-8; throws on invalid bytes |
| `toHex()` | `string` | Lowercase hex representation |
| `toBase64()` | `string` | Standard Base64 encoding |

```gb
import bytes;
import io;

let data = bytes.fromString("Geblang");
io.println(data.length);        # 7  (property form)
io.println(data.length());      # 7  (method form)
io.println(data.toHex());       # 4765626c616e67
io.println(data.toBase64());    # R2VibGFuZw==
io.println(data.get(0));        # 71 (ASCII 'G')
```

> The `.length` property works on every sequence-like type: `list`, `dict`,
> `set`, `string`, `bytes`, and `range`. It is identical to calling
> `.length()` and is preferred for readability when no other arguments are
> needed.

### Common patterns

**Cryptography and hashing**: the `crypt` hash functions return a lowercase hex
`string`, ready for storage or comparison. For the raw digest as `bytes` (for
example to Base64-encode it), decode the hex with `bytes.fromHex`, or use
`crypt.hmacSha256Bytes` for HMACs:

```gb
import crypt;
import bytes;
import io;

let hex = crypt.sha256("password123");
io.println(hex);                                # hex digest
io.println(bytes.fromHex(hex).toBase64());      # Base64 digest
io.println(crypt.hmacSha256Bytes("key", "msg").toBase64());
```

**Compression**: `compress.gzip` takes and returns `bytes`:

```gb
import bytes;
import compress;
import io;

let payload  = bytes.fromString("lots of repeated text...");
let packed   = compress.gzip(payload);
let unpacked = compress.gunzip(packed);
io.println(unpacked.toString());
```

**HTTP bodies**: when a response body is not guaranteed to be text, read it as
`bytes` and convert only when you know the encoding:

```gb
import http;
import bytes;
import io;

let resp = http.get("https://example.com/data.bin");
bytes body = resp.bytes();   # the raw body; resp.text() decodes it as UTF-8
io.println(body.length());
```

**Binary file I/O**: read and write binary files with `io.readBytes(path)`,
`io.writeBytes(path, data)` and `io.appendBytes(path, data)`; the value in
memory is `bytes`. See [I/O](stdlib/01-io.md).

### bytes vs string summary

| | `string` | `bytes` |
|---|----------|---------|
| Content | Valid UTF-8 text | Raw octets, any content |
| Literal syntax | `"hello"` or `'hello'` | No literal; use `bytes.fromString` / `bytes.fromHex` |
| Length | Characters (Unicode) | Octets |
| Indexing | Not directly - use `.chars()` | `.get(i)` returns `?int` (0-255, or `null` out of range) |
| Concatenation | `+` operator | `bytes.concat(a, b)` |
| Conversion | `value as string` | `.toString()` (UTF-8 decode) / `.toHex()` / `.toBase64()` |

## Built-in object types

Some standard-library functions return objects that are neither classes you
declare nor primitives: streams, buffers, readers, loggers and handles. Each has a type
name exported by its module, usable anywhere a type is written (variables,
parameters, return types, fields, `instanceof` and casts):

| Type | Returned by |
|------|-------------|
| `io.IOStream` | `io.memory`, `io.stdout`, `io.stderr`, `io.stdin` |
| `io.IOBuffer` | `io.buffer` |
| `io.IOCapture` | `io.captureStdout`, `io.captureStderr` |
| `json.JsonReader`, `yaml.YamlReader`, `xml.XmlReader`, `csv.CsvReader` | each module's `reader` |
| `log.Logger` | `log.stdout`, `log.stderr`, `log.file`, `log.toStream`, `log.custom`, `log.syslog` |
| `complex.Complex` | `complex.of`, `complex.fromPolar` and its arithmetic methods |
| `stats.Distribution` | `stats.normal`, `stats.uniform` and the other distribution constructors |
| `strbuilder.StringBuilder` | `strbuilder.new` |
| `secureRandom.SecureRandomSession` | `secureRandom.openSession`, `secureRandom.fromSeed` |
| `http.StreamResponse` | `http.requestStream` |
| `onnx.Session` | `onnx.session` |
| `browser.Browser`, `browser.Context`, `browser.Page` | `browser.launch`, `newContext`, `newPage` |
| `ndarray.NDArray` | `ndarray.array`, `zeros`, `ones` and the other ndarray constructors |
| `dataframe.DataFrame`, `dataframe.Series` | `dataframe.fromRecords` and the other loaders; a frame's `col(name)` |
| `dataframe.Expr`, `dataframe.GroupBy` | `dataframe.col`, `dataframe.lit`; a frame's `groupBy` |
| `html.Node` | `html.parse` |
| `hnsw.HnswIndex` | `hnsw.new` |
| `random.Generator` | `random.Generator(seed)` |

```gb
import io;
import log;

func save(io.IOStream out, log.Logger logger): void {
    io.writeln(out, "saved");
    logger.info("saved");
}
```

A value of another kind fails the check like any other mismatch: assigning
an `io.IOBuffer` to an `io.IOStream` is a `TypeError`. The `streams` module's
wrappers (`streams.memory()` and friends) are a separate class,
`streams.IOStream`, even though `typeof` names both `IOStream`.

`from io import IOStream` imports the type by name, with an optional `as`
rename, so it can be written without the module prefix. These names are types
only, so using one as a value is an error. `random.Generator` is the
exception: it is also the function that creates one.

Every spelling of a built-in type names the same type. After
`import http as h;` and `from http import Response as Reply;`, the names
`h.Response` and `Reply` are interchangeable in declarations, collection
elements, signatures, casts and `instanceof`. Two overloads that differ only in
the spelling are duplicates, which is an error. A class, alias or type
parameter of your own with the same name takes priority over the built-in one.

## Type Aliases

```gb
type UserId = string;
type Money = decimal;
type IntList = int[];
```

Aliases document intent but do not create distinct runtime types. An alias may
name another alias, declared before or after it in the file. An alias
means exactly its target everywhere a type is written, including `instanceof`
and `as`, and an alias declared without type arguments can be given some:
`type Rows = list;` makes `Rows<int>` mean `list<int>`. A `[]` suffix makes a
list of the alias's target, so `IntList[]` is `list<int[]>` and, with
`type MaybeInt = ?int;`, `MaybeInt[]` is `list<?int>`.

A `?` on an alias of a union or intersection makes the whole type nullable.
After `type Num = int | float;` and `type MaybeNum = ?Num;`, `MaybeNum` accepts
`null`, an `int` or a `float` everywhere it is used: parameters, returns,
fields, variables, casts, `instanceof`, match type patterns and generic
arguments such as `list<MaybeNum>`, including through alias chains and
imported or from-imported aliases. The expanded type is written with the `?`
on each member, so error messages and reflection show `MaybeNum` as
`?int | ?float`:

<!-- doctest:run -->
```gb
import io;
import reflect;

type Num = int | float;
type MaybeNum = ?Num;

func show(MaybeNum x): string {
    return "${x}";
}

io.println(show(null));
io.println(null instanceof MaybeNum);
io.println(reflect.parameters(show)[0]["type"]);
```

```text
null
true
?int | ?float
```

Match type patterns resolve aliases the same way `instanceof` does, so
`case MaybeNum n` matches `null`, `1` and `2.5`.

An alias that names a class or interface can be used in `extends` and
`implements` clauses, whether it is declared in the same module, imported
(`extends facade.Base`), from-imported, or an alias of another alias. The
subclass extends the target class itself, so `instanceof`, inherited members,
`parent(...)` and `reflect.parent` all see the target. An alias of a
parameterized class carries its type arguments: after
`type IntBox = Box<int>;`, `class Cell extends IntBox {}` behaves exactly like
`class Cell extends Box<int> {}`.

An alias keeps the types of the file that declares it. A file that uses it may
import a different module under the same name, or declare a class with the same
name, and the alias still means its own target.

An alias is private to the module that declares it. Use `export type` to make
an alias available to importers (see Modules And Packages).

An alias cannot refer to itself, directly or through other aliases. For nested
data of unknown depth, declare a class or use `any`:

<!-- doctest:skip intentional compile error -->
```gb
type Tree = int | list<Tree>;
# error: type alias Tree refers to itself; use a class for nested data, or any
```

An alias cannot take the name of a built-in type: `string`, `int`, `float`,
`decimal`, `bool`, `bytes`, `list`, `dict`, `set`, `range`, `void`, `any`,
`null`, `callable`, `func`, `function`, `iterable` or `generator`. The check
ignores letter case for aliases, so `type String = decimal;` is rejected too.
The program fails to compile, on both runtimes and in `geblang check`, with an
error at the alias name:

<!-- doctest:skip intentional compile error -->
```gb
type string = decimal;
# error: cannot use built-in type name "string" as a type alias name
```

The same rule applies to class, interface and enum names (an exact lower-case
match, so `class Range` is fine) and to type parameters (see Generics).

A class, interface or enum whose name differs from a built-in type only by
letter case, such as `Set`, `Null` or `Callable`, is an ordinary user type. In
a module that declares it or imports it with `from ... import`, that name means
the class wherever a type is written: parameters, returns, fields, casts,
collection elements, `instanceof` and match patterns. Only its own instances
(and subclasses) match it, and a built-in value matches only the lower-case
built-in name:

```gb
class Set {}

func keep(Set s): void {}

any builtin = {1};
builtin instanceof Set;   # false
builtin instanceof set;   # true
Set() instanceof set;     # false
keep(builtin);            # TypeError: keep expects Set for parameter 's', got set<int>
```

In a module with no such declaration, a capitalised built-in name such as
`Set` or `String` still means the built-in type.

## Ranges and lists

A range expression `start..end` (or `start..<end` exclusive) produces
a `Range` value. Ranges are iterable - `for (x in 1..5) { ... }` walks
the inclusive sequence - and support `.length`, `.contains(n)`,
`.first`, `.last`, and `.toList()`. The list form is the canonical way
to assign a range to a typed declaration:

```gb
let xs = (1..5).toList();     # [1, 2, 3, 4, 5]
list<int> ys = (1..5).toList();
```

Ranges expose read-only `start`, `end`, and `step` fields, without parentheses.
`end` is the written bound: included by `..` and excluded by `..<`.

<!-- doctest:run -->
```gb
import io;

range inclusive = 1..5;
range exclusive = 1..<5;
io.println([inclusive.start, inclusive.end, inclusive.step]);
io.println([exclusive.start, exclusive.end, exclusive.step]);
io.println(inclusive.toList());
io.println(exclusive.toList());
```

```text
[1, 5, 1]
[1, 5, 1]
[1, 2, 3, 4, 5]
[1, 2, 3, 4]
```

For convenience, the top-level `range(int start, int end)` builtin (or
`range(int start, int end, int step)`)
returns the list directly without an intermediate `Range`:

```gb
let xs = range(1, 5);            # [1, 2, 3, 4, 5]
let ys = range(10, 2, -2);       # [10, 8, 6, 4, 2]
let zs = range(5, 1);            # [5, 4, 3, 2, 1] (auto-negative step)
```

Both forms are inclusive of both endpoints. Use `..<` for a half-open
range (`(1..<5).toList()` is `[1, 2, 3, 4]`).

A char-range literal `'a'..'e'` evaluates eagerly to a `list<string>`
of single-character entries:

```gb
let letters = 'a'..'e';          # ["a", "b", "c", "d", "e"]
let digits  = '0'..<'5';         # ["0", "1", "2", "3", "4"]
list<string> alphabet = 'a'..'z';   # works in a typed declaration too
```

> **Watch out for the bracket trap.** `['a'..'z']` is a list containing
> *one* element which is itself the char-range list. The char range
> *is* the list; you don't wrap it. Single and double quotes both
> work for the bounds (`"a".."z"` is equivalent to `'a'..'z'`).

Char ranges don't produce a `Range` value - they go straight to the
list, so `.toList()` on the result is a no-op (which `list.toList()`
supports for symmetry).

Geblang has no separate `char` type. Single characters are simply
strings of length one, so the element type of a char range is
`string`.

## Generics

Functions, classes, methods, and interfaces can declare type parameters inside
angle brackets. The type parameter is then available as a type name throughout
the declaration:

```gb
import io;

func identity<T>(T value): T {
    return value;
}

class Box<T> {
    T value;
    func Box(T value) {
        this.value = value;
    }
    func get(): T {
        return this.value;
    }
}

let b = Box<string>("hello");
io.println(b.get());   # hello
```

A type parameter cannot use the name of a built-in type in any letter case,
so `class Box<string>` and `func f<Int>(...)` fail to compile with
`cannot use built-in type name "string" as a type parameter name`. Pick a name
such as `T`, `K` or `Item` instead.

A type parameter may share its name with a class, interface, enum or type alias,
declared in the same file or imported. The parameter wins inside its function,
class, interface or method, and the other type keeps its meaning everywhere else:

```gb
import io;

type Item = int;

func wrap<Item>(Item value): list<Item> {
    return [value];      # Item is the type parameter
}

Item count = 3;          # Item is int
io.println(wrap("a"));   # ["a"]
io.println(count);       # 3
```

This covers every use: `list<Item>`, `instanceof`, casts, `Item.type`, and `Item`
as a value, so `Item(...)` and `Item.create()` in `class Repo<Item>` use the class
that `Item` is bound to. Two things keep their meaning: a variable, parameter or
function of that name inside the generic code, and the class's own type parameters
in a `static` method, where they are not bound. To use both types, give the
parameter another name.

A value typed by the parameter may go where the class of that name, or a type that
the class fits, is expected, as in `Shape s = item;` where `Item` implements `Shape`.
It is checked when that line runs, and an object that does not fit is a `TypeError`.

At the `geblang repl` prompt this holds within one entry. An alias from an
earlier entry still hides a type parameter of the same name.

### Reified type bindings

Geblang generics are *reified* - type bindings are tracked at runtime, not
erased. This means `instanceof T` works inside generic functions and methods,
and framework code can inspect actual bound types with `reflect.typeBindings`:

```gb
import io;

func assertIs<T>(any value): bool {
    return value instanceof T;
}

io.println(assertIs<string>("hello"));   # true
io.println(assertIs<int>("hello"));      # false
```

The parameter is `any value` because the function's purpose is to *test*
the value's type against T at runtime. T is bound from the explicit
`<int>` / `<string>` at the call site, and `instanceof T` consults that
binding inside the body.

When `T` is bound to a class, interface or enum, `instanceof T` is
module-exact like any other `instanceof`: it matches the declaration the
binding names (and its subclasses or implementers), however that declaration
was reached at the call site (directly, through an import alias, a `from`
import or a type alias), but not a same-named type from another module. A
generic declared in another module reads the binding as the caller wrote it,
so `lib.isT<Point>(p)` tests against the caller's `Point` even when `lib`
declares its own `Point`. The same holds for a bound `T` inside a composite
target such as `list<T>`, `T[]`, `?T`, `T | int` or `dict<string, T>`.

Declaring the parameter as `T value` instead makes it a constraint: a mismatched
argument is rejected before the body runs. For example, an `int` binding rejects
a string with `TypeError`, reporting `expects int for parameter 'value'` rather
than the unbound name `T`. Nested parameter types and element diagnostics also
use the resolved bindings, such as `list<int>`.

Call-site bindings also project through to instances the body constructs.
A generic function returning a generic class reports the
concrete types, whether T was inferred from an argument or passed
explicitly:

```gb
import reflect;

class Pair<A, B> {
    A first;
    B second;
    func Pair(A first, B second) {
        this.first = first;
        this.second = second;
    }
}

func make<T>(T v): Pair<T, T> {
    return Pair(v, v);
}

reflect.typeBindings(make("hello"));   # {"A": "string", "B": "string"}
reflect.typeBindings(make(42));        # {"A": "int", "B": "int"}
```

> **Strict binding.** Explicit type arguments on a generic call replace T
> in every position of the signature - parameters, return type, and the
> body - just like in Kotlin, Swift, Rust, and C#. If you write
> `func id<T>(T value): T { return value; }` then `id<int>("hi")` is a
> type error (T is int; the string argument doesn't satisfy T). When you
> want a function that accepts any value but tests its type, use `any` on
> the parameter as `assertIs` does above.

A type argument names the type as the call site sees it. `lib.Box<Point>(p)`
binds `T` to the caller's `Point`, even when `lib` imports a different class
called `Point`; types written inside `Box` itself keep resolving in `lib`.
`reflect.typeBindings` reports a bound class with its module, unless it is
declared in the program's entry file.

Type bindings flow through call chains. When you call a method on a generic
class instance, the method sees the concrete binding that was established when
the instance was created:

```gb
import io;

class Typed<T> {
    T value;
    func Typed(T v) {
        this.value = v;
    }

    func isCorrectType(any candidate): bool {
        return candidate instanceof T;   # T is the concrete type at runtime
    }
}

let t = Typed<string>("Ada");
io.println(t.isCorrectType("Grace"));   # true
io.println(t.isCorrectType(42));        # false
```

The checker substitutes a receiver's known generic arguments into its own and
inherited method signatures, including across imports. A known string passed
to an int-bound parameter is a static error; input whose type is unknown during
checking is still checked by the runtime when the method is called.

### Type parameters as values

Inside generic code, a type parameter can be used anywhere a class reference
is accepted. `T` evaluates to whatever it is bound to at runtime, so a
generic helper can hand it to `json.parseAs`, `reflect`, or construct it:

```gb
import json;

class User {
    int id = 0;
    string name = "";
}

func decode<T>(string body): T {
    return json.parseAs(body, T);
}

func make<T>(): T {
    return T();
}

let u = decode<User>("{\"id\": 1, \"name\": \"Mara\"}");   # a checked User
let blank = make<User>();
```

What `T` evaluates to depends on its binding:

| Binding | `T` as a value |
|---------|----------------|
| A class (`User`) | The class, exactly as writing `User`. |
| A generic class (`Box<int>`) | The class carrying its type arguments, shown as `<class Box<int>>`. |
| An interface or enum (`Shape`, `Color`) | The interface or enum, exactly as writing `Shape`. Calling `T()` raises a `TypeError`. |
| A generic interface (`Holder<int>`) | The plain interface, exactly as writing `Holder`, so `T == Holder` is `true`. Calling `T()` raises a `TypeError`. |
| A builtin type (`int`, `string`) | The same `Type` value as writing `int`. |
| A collection, union or nullable type (`list`, `list<User>`, `dict`, `set`, `int \| string`, `?User`) | A `TypeError` naming `T` and its binding. A bare `list`, `dict` or `set`, written or inferred from an argument such as `[1]`, counts as a collection. |
| Unbound | A `TypeError` naming `T`; pass a type argument. |

A generic class binding keeps its arguments wherever the class is used.
`json.parseAs(body, T)` with `T` bound to `Box<int>` builds a `Box<int>` and
rejects a field that is not an `int`, and nested fields typed `T` hydrate as
the bound class. Calling `T(...)` constructs it with the same checks as
writing `Box<int>(...)`. A bound class compares equal only to the same class
with the same arguments, so `T == Box` is `false` when `T` is `Box<int>`.

`T` is bound by an explicit type argument (`decode<User>(...)`) or inferred
from an argument whose parameter type mentions `T`. The expected type of the
call does not bind it, so `User u = make();` leaves `T` unbound. `geblang check`
reports a call that can never bind a `T` the function uses as a value:

```gb
func make<T>(): T {
    return T();
}

make();          # error: type parameter T of make cannot be inferred; pass a type argument
make<User>();    # ok
```

### Inspecting type bindings

`reflect.typeBindings(instance)` returns a dict mapping each type parameter
name to its concrete bound type. This is how frameworks discover what types a
container, validator, or wrapper is parameterized with:

```gb
import reflect;
import io;

class Container<T> {
    list<T> items = [];

    func add(T item): void {
        this.items.push(item);
    }
}

let c = Container<string>();
io.println(reflect.typeBindings(c));   # {"T": "string"}
```

### Enforcement of explicit type arguments

Explicit type arguments are a contract, not a hint. When a constructor is
called with an explicit `<TypeArgs>` clause, every constructor parameter
typed with a bound type parameter is validated against the binding, on both
runtimes. A mismatch visible in the source is reported before the program
runs; one arriving through `any` raises a `TypeError` at the call:

```gb
class Box<T> {
    T value;
    func Box(T value) {
        this.value = value;
    }
}

func raw(any x): any {
    return x;
}

let ok  = Box<string>("hello");     # fine
let bad = Box<string>(raw(42));     # TypeError: Box expects string for parameter 'value', got int
# Box<string>(42) is rejected before the program runs
```

Subtype arguments still pass (`Pen<Animal>(Dog())` is fine), and a call
without explicit type arguments stays inference-open (`Box(42)` binds
`T = int` from the argument). When the contradiction is statically visible -
a literal or a typed variable against an explicit type argument -
`geblang check` reports it as `error[semantic]` before anything runs, and so
do `geblang run`, `test`, and `build`.

Method parameters typed with a class-level type parameter are enforced the
same way, against the instance's reified bindings:

```gb
let b = Box<string>("hello");
b.put(42);    # TypeError: Box.put expects string for parameter 'value', got int
```

This applies to inherited methods too: with `class IntBox extends Box<int>`,
calling `put("nope")` on an `IntBox` throws, because the extends clause bound
`T = int` for every instance. A method's *own* type parameters
(`func tag<U>(U label)`) are unaffected - they bind per call as always.

Each class sees its own type parameters, whatever the others are called. The
extends clauses give the parent's parameters their types:

<!-- doctest:run -->
```gb
import io;

class Box<T> {
    list<T> values = [] as list<T>;

    func put(T value): void {
        this.values.push(value);
    }

    func holds(any value): bool {
        return value instanceof T;    # list<int> for a ListBox<int>
    }
}

class ListBox<T> extends Box<list<T>> {
    func isElement(any value): bool {
        return value instanceof T;    # int for a ListBox<int>
    }
}

let box = ListBox<int>();
box.put([1, 2]);
io.println("${box.values} ${box.holds([3])} ${box.isElement(3)}");
```

```text
[[1, 2]] true true
```

`geblang check` follows the bindings through a method's declared return. A
method returning `T`, `?T`, `list<T>` or the generic class itself yields that
type with the receiver's arguments, so after
`let b = Basket<Product>().add(Product("KB-01"));` the call `b.add("KB-03")` is
rejected as `Basket.add expects Product for parameter 'item', got string`. This
covers chained calls, inherited, static and imported methods, an untyped `let`
holding the result (unless the program assigns to that name again), typed
declarations, and fields typed with `T` read or written through the result.
A result used as an argument or assigned to a typed target is still accepted
when a value of its declared type might fit, such as a subclass.

`instanceof` consults the same bindings. A parameterized check against a user
generic class is true when the class matches and the recorded bindings match
the type arguments exactly (the same invariant model as `list<int>`):

```gb
let s = Box<string>("hi");
s instanceof Box<string>;   # true
s instanceof Box<int>;      # false
s instanceof Box;           # true (bare-name check is unchanged)
```

A declaration annotation over a direct constructor call of the same class is
explicit type arguments by another spelling: `Box<int> x = Box("text")`
validates exactly like `Box<int>("text")` and is rejected - statically by
`geblang check` when the contradiction is visible, at runtime otherwise. The
annotation still wins over inference for the recorded bindings; a `let`
declaration without an annotation stays inference-open.

Explicit type arguments also resolve constructor overloads. With both
`Box(T value)` and `Box(int value)` declared, `Box<string>(42)` is not
ambiguous: binding `T = string` rules the generic constructor out for an
int, so `Box(int value)` is selected. The bindings only break ties - a
single-candidate mismatch still reports the precise per-parameter error.

### Type inference

The type parameter is inferred from the call arguments - you rarely need to
write it explicitly for functions:

```gb
func first<T>(list<T> items): ?T {
    return items.length() > 0 ? items[0] : null;
}

let names = ["Ada", "Grace"];
let name = first(names);   # T inferred as string; returns ?string
```

Any expression can supply the argument, including another call: with
`func ident<T>(T x): T`, `ident(getOne())` binds `T` to the type of
`getOne()`'s result.

For classes, specify the type parameter at construction when inference is not
possible from the constructor arguments:

```gb
let empty = Box<int>();   # T cannot be inferred from an empty constructor
```

An inferred type parameter can sit at any depth inside another generic type.
In `func wrapList<T>(T x): Box<list<T>>`, the call `wrapList(p)` returns a
`Box<list<Point>>` and the return check accepts it; the same holds for
parameters (`func takes<T>(T x, Box<list<T>> b)`), generator yields, fields,
methods, static methods and constructors, in the same module or another one.
An inferred parameter matches whatever the value binds in its place, so only
the surrounding shape is checked: a `Box<set<Point>>` is still rejected
where `Box<list<T>>` is declared. An explicit type argument
(`wrapList<Point>(p)`) checks the full type.

### Invariance

User-defined generic class types are **invariant** in their type parameters.
Even when `Sub extends Base`, a `Box<Sub>` is *not* assignable to a
`Box<Base>` parameter or typed variable - the analyzer rejects it at compile
time, and the runtime rejects it at the function-parameter boundary when the
caller's reified bindings disagree with the callee's declared bindings:

```gb
class Base {}

class Sub extends Base {}

class Box<T> {
    func Box() {}
}

Box<Base> b = Box<Sub>();   # static error: cannot assign Box<Sub> to Box<Base>

func consume(Box<Base> b): void {}

consume(Box<Sub>());        # static error: consume expects Box<Base> for argument 1, got Box<Sub>; generic class type arguments are invariant
```

This is the standard invariance rule. Without it, a function declared with
`Box<Base>` could be called with a `Box<Sub>` and then mutate the box with a
sibling subtype, leaving the original `Box<Sub>` containing values that
violate its declared element type. Invariance closes that hole.

When the value is constructed without explicit type arguments (so its
reified bindings are inferred rather than pinned), the runtime accepts
the call - the bindings inherit from the parameter type at that point.

Generic interface types follow the same rule, with the arguments taken from
the implementer's implements clause. A `Holder<string>` declaration,
parameter, return, field or cast rejects a value whose class implements
`Holder<int>`, directly, through a parent class, or through an interface
extends clause (`interface Titled<A> extends Holder<A>`), in the same module
or across modules; aliases such as `type TextHolder = Holder<string>` check
the same way, and `geblang check` reports the contradiction when it is
visible statically. The static check follows the interface and its
implementers into other source modules, whether the interface is written
qualified (`gh.Holder<string>`), through an import alias or a `from` import,
and whether the binding comes from an imported class, a local class, or a
local interface that extends an imported one. A constructor call on an
imported class (`gh.IntHolder()`) is typed as that class for these checks.
A raw implementer (`class Raw<T> implements Holder<T>`
created as `Raw()`) leaves the argument unbound and is accepted, like a raw
generic class instance. `instanceof` and match type patterns agree:

```gb
interface Holder<T> {
    func get(): T;
}

class IntHolder implements Holder<int> {
    func get(): int {
        return 1;
    }
}

Holder<string> h = IntHolder();   # static error: cannot assign IntHolder to Holder<string>

IntHolder() instanceof Holder<int>;     # true
IntHolder() instanceof Holder<string>;  # false
```

The same check applies to collection elements: a `list<Holder<int>>` (or a
`dict`, `set`, `Holder<int>[]` or nested shape) accepts classes, subclasses,
interface-extends implementers and enums that bind `int`, and rejects an
element that binds another argument. `list<Holder<any>>` accepts any
`Holder`, and a raw implementer is accepted for every argument.

### Covariance for built-in collections

Built-in collections (`list<T>`, `set<T>`, `dict<K,V>`) are **covariant**
in their element types, unlike the user-defined generics above. A
`list<Dog>` is accepted where a `list<Animal>` is expected, and any
collection is accepted where the element type is `any`:

```gb
class Animal {}

class Dog extends Animal {}

func count(list<Animal> xs): int {
    return xs.length();
}

list<Dog> dogs = [Dog(), Dog()];
count(dogs);            # ok - Dog is an Animal

func countAny(list<any> xs): int {
    return xs.length();
}

countAny([1, 2, 3]);   # ok - any element type satisfies list<any>
```

An *unrelated* element type is rejected, both by `geblang check`
statically and at the runtime boundary. Element types never widen
numerically, even though a single `int` value converts to `float`: a
`list<int>` does not satisfy `list<float>` or `list<string>`.

```gb
func countStrings(list<string> xs): int {
    return xs.length();
}

list<int> ints = [1, 2, 3];
countStrings(ints);    # static + runtime error: list<int> is not list<string>
```

Direct covariant writes are checked against the collection's reified element
tag - `push`, `insert`,
`prepend`, `unshift`, index assignment, `list.set`, dict key and value
writes, and `set.add`. A function that received your `list<Dog>` through a
`list<Animal>` parameter cannot smuggle a `Cat` into it; the write throws
`TypeError` against the real tag, whatever the static view says:

```gb
func sneak(list<Animal> xs): void {
    xs.push(Cat());   # TypeError: cannot push Cat to list<Dog>
}

list<Dog> dogs = [Dog()];
sneak(dogs);
```

When the collection's declared type and the written value's type are both
known statically, `geblang check` (and `run`/`test`, which run the same
analysis) reports a mismatched index write before the program runs, with the
runtime's wording. This covers typed variables, parameters, fields, nested
elements, exported variables of another module, compound assignment, `??=`
and each `?:`/`??` branch. Ints, literal or not, do not widen into `float` or
`decimal` elements. A value typed `any`, or a collection held by an untyped
`let`, is left to the runtime check:

```gb
list<string> names = ["a"];
names[0] = 1;          # error: cannot assign int to list<string>
dict<string, int> ages = {};
ages[2] = 30;          # error: cannot use int key in dict<string, int>
list<float> rates = [1.0f];
rates[0] = 2;          # error: cannot assign int to list<float>
```

The same static check covers the collection methods that write an element,
key or value: `push`, `append`, `prepend`, `unshift`, `insert`, `list.set`,
`fill`, `extend`, `set.add` and `dict.set`/`dict.insert`, on variables,
fields and parameters alike. These follow the runtime too, so an int is not
accepted for a `float` or `decimal` element slot, including a `?float` or a
union such as `string | float` that has no `int` member:

```gb
list<float> samples = [];
samples.push(2);       # error: cannot use int as list<float>.push element of samples
samples.push(2.0f);    # ok
list<int | float> mixed = [];
mixed.push(2);         # ok - int is a member of the union
```

A single value is different: `float f = 2;` widens the int.

Writes that *honestly* satisfy the tag pass by hierarchy: a `Dog` or
anything implementing a tagged interface goes into a `list<Animal>` or
`list<Scored>` like you would expect. A nullable element type accepts
null: `null` may be written into a `list<?int>` or a `dict<string, ?int>`,
while a non-nullable `list<int>` rejects it.

When the element type is itself a collection, the write barrier checks the
whole nested type, not just the outer kind. Writing into a `list<list<int>>`
(or a `dict<string, list<int>>`, a `set<list<int>>`, a
`list<list<list<int>>>`) accepts:

- a collection whose own element type is compatible, such as a `list<int>`;
- an untyped collection, such as a literal held in an `any`, whose contents
  match the element type at every depth. That collection then takes the
  element type as its tag, so a later write through any alias is checked.

Anything else throws, even when the outer kind matches: a `list<string>`, a
`list<any>` (even one holding only ints), or an untyped `[1, "s"]`. The
message names the outer kind:

```gb
list<list<int>> grid = [[1]];
any words = ["s"];
grid.push(words);      # TypeError: cannot push list to list<list<int>>
any row = [2, 3];
grid.push(row);        # ok - row is now a list<int>
row.push("x");         # TypeError: cannot push string to list<int>
```

Inner collections keep their tags too: a row read back out of `grid` (even
into an `any`) still rejects a `string` push.

A field declared as a class type parameter tags a collection with the type
the instance binds. In `class Box<T> { T item; }`, a `Box<list<Point>>` (or
one built inside generic code as `Box<list<T>>` with `T` bound to `Point`)
stores its list as a `list<Point>`, so a later `box.item.push(other)` is
checked against `Point`. This holds for dicts, sets and nested collections,
for inherited fields and for classes declared in another module.

A local variable declared with a collection type that mentions a type
parameter (`list<T>`, `dict<string, T>`, `set<T>`, `T[]`, `list<list<T>>`)
is checked against, and tagged with, the type `T` is bound to when it is
assigned. Inside `func wrap<T>(T x)` called as `wrap<Point>(p)`, the local
`list<T> xs = [x]` becomes a `list<Point>`, so a later `xs.push(other)`
raises `cannot push Other to list<Point>`, and assigning a list holding an
`Other` raises `type error: cannot assign list to list<T> (list<Point>)
(element at index 0 is Other)`. This applies in functions, methods, static
methods, constructors, closures, generators and loop variables, and when
the generic is declared in another module. A type parameter with no binding
(one that cannot be inferred) leaves the local unchecked.

`instanceof` honours nullable element types: a `list<?int>` satisfies
`instanceof list<?int>` but not `instanceof list<int>`, while a `list<int>`
satisfies both. `reflect.typeBindings` reports the base element type, so a
`list<?int>` reports `T` as `int`.

### Container types

Generic collection type hints document and enforce call/declaration boundaries.
The type binder infers `T` from the element type in the call arguments:

```gb
func sumBy<T>(list<T> items, func selector): int {
    int total = 0;
    for (item in items) {
        total = total + selector(item);
    }
    return total;
}

let total = sumBy(orders, func(Order o): int { return o.amount; });
```

### Constraints

Add `implements InterfaceName` after the type parameter to require the
concrete type to satisfy an interface. The constraint lets you call interface
methods inside the function:

```gb
interface Printable {
    func print(): string;
}

func show<T implements Printable>(T item): string {
    return item.print();   # valid because T implements Printable
}
```

Without the constraint, calling methods on `T` is a type error because the
compiler cannot verify that the method exists.

Union constraints (`|`) mean the type must satisfy at least one branch.
Intersection constraints (`&`) mean it must satisfy all of them:

```gb
# T must implement Swimmer OR Runner
func move<T implements Swimmer | Runner>(T item): void {}

# T must implement both Printable AND Persistable
func persist<T implements Printable & Persistable>(T item): void {}
```

`<T implements Printable, Persistable>` is accepted as a shorthand for the
`&` form; `geblang fmt` rewrites it to `&`.

Constraint branches are not limited to interfaces. A primitive name
(`string`, `int`, `float`, `bool`, `decimal`, `bytes`) is satisfied by that
exact type, and a class name is satisfied by the class or any subclass:

```gb
func pick<T implements string | int>(T v): T {
    return v;
}

pick(42);      # ok: int branch
pick("ada");   # ok: string branch
pick(true);    # TypeError: type bool does not satisfy constraint string|int for type parameter T
```

When the constraint is not an interface, the `implements` keyword can be
dropped: `<T string | int>` means the same as `<T implements string | int>`,
on functions and classes alike. `geblang fmt` writes the `implements` form,
which the examples here use:

```gb
func pick<T implements string | int>(T v): T {
    return v;
}

class Holder<T implements string | int> {
    T value;
    func Holder(T value) {
        this.value = value;
    }
}

Holder(7);        # ok, T = int
Holder(true);     # TypeError: constraint violated at construction
```

### Generics on methods and interfaces

Type parameters can appear on individual methods inside a class, not just on
the class itself. Interface declarations can also be generic:

```gb
class Converter {
    func to<T>(string raw): T {
        return raw as T;
    }
}

interface Container<T> {
    func get(): T;
    func set(T value): void;
}
```

### Generics across function boundaries

A generic function or method can pass a value of its own type parameter to
another generic function. `geblang check` compares the two constraints and
reports the call when no value can meet both; otherwise the constraint is
checked for the actual type when the call runs.

A lambda declared inside a generic function's body inherits the
outer call site's type bindings. The same is true when a generic
function is referenced by name and passed as a value: the reference
captures the surrounding generic frame's bindings at the moment the
value is taken. This lets higher-order code keep its type guarantees
even when control flows through a stdlib helper such as
`collections.maxBy`.

```gb
import collections;

interface Scored {
    func score(): int;
}

func topBy<T implements Scored>(list<T> items): T {
    # The lambda's `T x` parameter resolves to the same concrete type
    # as the outer call - if topBy is called with a list<Player>, T is
    # Player inside the lambda too, and a non-Player would be rejected
    # at the parameter boundary.
    return collections.maxBy(items, func(T x): int { return x.score(); });
}
```

If the surrounding frame has no binding for the named type parameter
(for example when the lambda escapes its creation scope and is called
later from somewhere else), the matcher falls back to the literal
type-parameter behaviour and accepts any value.
