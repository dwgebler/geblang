# Types

Every value in Geblang has a type, and you can say which type a variable,
parameter or field must hold. Geblang then refuses a wrong value, often before
the program runs. This chapter covers the built-in types: numbers, text, raw
bytes, ranges, "no value" (`null`), and how to give a type a name of your own.

| You want to | See |
|---|---|
| Find the name of a type | [Primitive types](#primitive-types) |
| Choose between `int`, `decimal` and `float` | [Numbers](#numbers) |
| Round a number, or show it with two decimal places | [Rounding and displaying](#rounding-and-displaying) |
| Allow a value to be missing | [Nullability](#nullability) |
| Work with binary data | [The bytes type](#the-bytes-type) |
| Count from one number to another | [Ranges and lists](#ranges-and-lists) |
| Give a type a shorter or clearer name | [Type aliases](#type-aliases) |
| Name the type of a stream, logger or other library object | [Built-in object types](#built-in-object-types) |
| Accept one of several types, convert a value, or test its type | [Unions, casts and type checks](03b-unions-casts.md) |
| Write code that works for any type | [Generics](03a-generics.md) |

## Primitive types

| Type | Description | Operations |
|------|-------------|------------|
| `int` | Whole number of any size. It never overflows. | [Numeric methods](#numeric-methods) |
| `decimal` | Exact base-10 number of any precision, with no binary rounding. | [Numeric methods](#numeric-methods) |
| `float` | 64-bit IEEE-754 binary floating point. | [Numeric methods](#numeric-methods) |
| `bool` | `true` or `false`. | [Boolean methods](#boolean-methods) |
| `string` | Immutable UTF-8 text. A single character is a string of length one; there is no separate `char` type. | [String methods](stdlib/09-text.md) |
| `bytes` | Immutable sequence of raw bytes. | [bytes instance methods](#bytes-instance-methods) |
| `null` | The absence of a value. | [Nullability](#nullability) |
| `any` | A value whose type is not known in advance, such as decoded JSON or request data. | - |

Collections hold other values. Name the type of the elements whenever you can,
so that a wrong one is caught:

| Type | Description | Operations |
|------|-------------|------------|
| `list<T>` or `T[]` | Ordered sequence that can grow. | [Collection methods](stdlib/08-collections.md) |
| `dict<K, V>` | Keys and their values, in the order you inserted them. | [Collection methods](stdlib/08-collections.md) |
| `set<T>` | Unordered collection of unique values. | [Collection methods](stdlib/08-collections.md) |

```gb
list<string> names = ["Ada", "Grace"];
dict<string, int> scores = {"Ada": 10};
```

You will also meet `Type`, `Task<T>`, `generator<T>`, `iterable<T>`, classes,
interfaces and enums. Each has its own place in the manual.

**Values you know nothing about yet.** Use `any` where data enters the program:
decoded JSON, request dictionaries and responses from extensions. Convert or
check the value there, before you pass it deeper into typed code.

**Functions.** `func` is the type of anything you can call: a function, lambda,
method reference or closure. `callable` and `function` are other names for it.
Use it to keep a function in a field or accept one as a parameter:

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

To say which arguments it takes and what it returns, write a signature type such
as `func(int x, string sep): bool`. Values you pass or assign are checked
against it. See [Typed callables](05a-closures-callables.md#typed-callables).

**Length of text.** `string.length()` counts Unicode characters.
`string.byteLength()` counts the stored UTF-8 bytes, without making a `bytes`
copy: `"\u{20ac}".length()` (a euro sign) is 1, and `"\u{20ac}".byteLength()` is
3.

**Method names** on these types are case-sensitive: write `isEmpty()`, `toInt()`
and `startsWith()` exactly as shown. The methods listed in this chapter are the
ones `dir(value)`, editor completion and `geblang check` know about.

## Numbers

There are three number types:

| Type | Write it as | Use it for |
|---|---|---|
| `int` | `42` | Counting, and anything that is a whole number |
| `decimal` | `2.9`, `1e3` | Prices, measurements, and any fraction that must be exact |
| `float` | `2.9f`, `1e3f` | Scientific calculation and speed, where a tiny error is acceptable |

A number with a decimal point is a `decimal` unless you add `f`. Scientific
notation follows the same rule: `1e3` is the exact decimal 1000, and `1e3f` is a
`float`.

### Division and powers

`/` gives the true answer, so its result is a `decimal` (or a `float`), even
when it divides evenly. `//` is floor division, which rounds down to a whole
number:

<!-- doctest:run -->
```gb
import io;

io.println(1 / 2);
io.println(6 / 2);
io.println(7 // 2);
io.println((7 / 2) as int);
```

```text
0.5
3.0
3
3
```

So `int n = a / b` is a compile-time error. Write `int n = a // b`, or cut off
the fraction yourself with `int n = (a / b) as int`.

`**` raises to a power:

- With a `decimal` on either side the result is a `decimal`. A whole-number
  exponent is exact: `1.5 ** 2` is `2.25` and `2.0 ** -2` is `0.25`.
- A fractional exponent is computed in `float` precision and converted back:
  `2 ** 1.5` is `2.8284271247...`.
- `int ** int` needs an exponent of zero or more. For a reciprocal, write
  `2.0 ** -1`.
- These throw `RuntimeError`: zero to a negative power, a fractional power with
  no finite real result, such as `(-2.0) ** 0.5`, and a whole-number exponent
  outside the 64-bit range.
- `<<` and `**` raise `ValueError` when the result would need more than 67108864
  bits (8 MiB). For a `decimal` result the limit applies to its numerator and
  its denominator.

### Rounding and displaying

A `decimal` stores an exact value, not a number of places. Printed as it is, it
shows up to 10 places and drops trailing zeros. To control the display, give
`format` or `toString` the number of places, or use a
[format specifier](02-syntax-basics.md#format-specifiers) such as `"${price:.2f}"`:

<!-- doctest:run -->
```gb
import io;

decimal price = 1.246;
io.println(price.round(1));               # still a decimal
io.println(price.format(2));              # text, rounded
io.println((2.5).toString(2));            # text, padded
io.println((3.1415926536).toString(13));
io.println((2.9).floor());                # 2.0, not 2
```

```text
1.2
1.25
2.50
3.1415926536000
2.0
```

`round`, `format` and `toString` round half away from zero, which is what people
usually expect to see. `round`, `floor`, `ceil` and `truncate` return the same
type they were given, unlike `math.floor`, `math.ceil` and `math.round`, which
return `int` (see [Math and dates](stdlib/11-math-datetime.md)).

To cut digits off without rounding, truncate first. The value then has nothing
left to round:

<!-- doctest:run -->
```gb
import io;

io.println((1.246).truncate(2).format(2));
io.println((1.246).truncate(2).toString(2));
io.println((-1.246).truncate(2).format(2));   # toward zero, so not -1.25
```

```text
1.24
1.24
-1.24
```

**From `float` to `int`.** `as int`, `toInt()`, and `math.floor`, `math.ceil`
and `math.round` on a float give an exact integer of any size. The first two cut
the fraction off, toward zero. `1e30f.toInt()` is
`1000000000000000019884624838656`. `NaN` and infinity have no integer value and
raise `ValueError`.

### Mixing numeric types

Whether two number types can meet in one calculation depends on whether an exact
value would become inexact without your noticing:

| You write | Result | Why |
|---|---|---|
| `3 + 2.5` | `decimal` `5.5` | `int` and `decimal` are both exact |
| `3 + 2.5f` | `float` `5.5` | the `int` becomes a `float` |
| `2.5 + 2.5f` | an error | an exact and an inexact value have no safe common type |

`geblang check` reports the last one when it knows both types. Otherwise it is
an error at runtime. Cast one side to say what you want: `as float` is fast but
gives up exactness, and `as decimal` gives an exact type that has taken on the
float's binary imprecision.

**Comparisons always work.** `==`, `!=`, `<`, `>`, `<=`, `>=`, `in` and
`.contains()` accept any mix of number types and compare the exact values. That
can show a difference that you cannot see in the source: the float `0.1f` is not
exactly one tenth.

<!-- doctest:run -->
```gb
import io;

io.println(3 == 3.0f);
io.println(2.5 == 2.5f);    # 2.5 is exact as a float too
io.println(0.1 == 0.1f);
```

```text
true
true
false
```

To compare two floats that came out of a calculation, use
[`isCloseTo`](#numeric-methods).

### Passing an int where a decimal or float is expected

You do not have to write `3.0` to fill a `decimal`. A single `int`, literal or
variable, converts to the type the place asks for:

<!-- doctest:run -->
```gb
import io;

func half(decimal d): decimal {
    return d / 2;
}

int count = 3;
io.println(half(count));      # arrives as the decimal 3.0
float rate = count;
io.println(typeof(rate));
```

```text
1.5
float
```

This happens for:

- parameters, including default values and variadic arguments;
- return values: `return count;` in a function declared `decimal` returns a
  `decimal`;
- typed variables;
- instance fields, static fields, and fields assigned in a constructor;
- a type parameter bound to `float` or `decimal`, as in `Box<float>`.

It does not happen for:

- **Collections.** An `int` pushed into a `list<decimal>` is a `TypeError`
  (`cannot push int to list<decimal>`), and a `list<int>` is not a
  `list<decimal>`.
- **`decimal` and `float`.** They never convert into each other.
- **An `int` too large for a `float`.** That is a `TypeError`, not infinity.

The exact rules, for when you need them:

| Situation | Behaviour |
|-----------|-----------|
| Where literals convert | Declarations, `return`, field assignments and defaults (static fields too), and arguments to a `float` or `decimal` parameter, positional or named (`half(3)`, `half(k: 2, x: 3)`), including `parent(...)` and `parent.method(...)` |
| Generic parameters | A `T` bound to `float` or `decimal` (`Box<float>(1)`, through `extends Box<float>`, or at the call, as in `meter.read<float>(n)`) converts literals and variables, positional, named or spread, and default values |
| What counts as a literal | `3`, a negated literal such as `-1`, and a conditional whose branches are both literals (`on ? 1 : 2`). A field default must be a plain or negated literal |
| Mixed branches | Each branch of `?:`, `??` and a `match` expression's arms is typed on its own, in every place listed above and for any call target, including a method reached through `any` and overload selection. In `decimal total = paid ? amount : 0;` the `0` converts, and so does an `int` variable branch |
| Overloads | An overload that takes the `int` as it is wins, including one inherited from another module. Otherwise the overload that needs the fewest conversions wins. A named argument converts only when every overload agrees on its type |
| Union parameters | `int` is preferred if the union accepts it. Otherwise an `int` takes the only compatible numeric type (`float` or `decimal`). A `float \| decimal` target needs an explicit cast to choose between them |
| Dynamic call targets | Closures, and functions, constructors, methods and `parent` calls in another module, convert literals the same way. So do a call through a function value (`let f = mod.half; f(3)`), an overload set held in a variable, and a callback that another module calls with a literal |

A literal stored as a `float` is rounded to the nearest float, so
`float f = 9007199254740993;` stores 2^53. For a literal outside the float
range, `geblang check` and the compiler report
`integer literal ... is too large for float`, and a call that the checker cannot
see through raises `TypeError` when it runs. If you mean it, write a float
literal or cast.

## Numeric methods

All three number types have:

| Method | Returns | Description |
|--------|---------|-------------|
| `abs()` | same type | Absolute value. |
| `sign()` | `int` | `-1`, `0` or `1`: `(-7).sign()` is `-1`. |
| `clamp(lo, hi)` | same type | Keep within `lo` to `hi`: `(12).clamp(0, 10)` is `10`. |
| `isBetween(lo, hi)` | `bool` | True if `lo <= value <= hi`. The bounds may be any numeric type. `lo > hi` throws `ValueError`, and `NaN` is never between. |
| `isPositive()` | `bool` | True if `> 0`. |
| `isNegative()` | `bool` | True if `< 0`. |
| `isZero()` | `bool` | True if `== 0`. |
| `toString()` | `string` | The number as text. `int` and `decimal` also take an argument, shown below. |

`int` also has:

| Method | Returns | Description |
|--------|---------|-------------|
| `isEven()` | `bool` | True if divisible by 2. |
| `isOdd()` | `bool` | True if not divisible by 2. |
| `toString(base = 10)` | `string` | Text in base 2 to 36: `(255).toString(16)` is `"ff"`. |
| `gcd(other)` | `int` | Greatest common divisor. Never negative; `0.gcd(0)` is `0`. |
| `lcm(other)` | `int` | Least common multiple. Never negative; `0` if either value is `0`. |
| `digits()` | `list<int>` | Decimal digits of the absolute value: `(-120).digits()` is `[1, 2, 0]`. |
| `isPowerOfTwo()` | `bool` | True for `1, 2, 4, 8, ...`; false for zero and negatives. |
| `bitCount()` | `int` | Number of 1 bits in the absolute value. |
| `toDecimal()` | `decimal` | Convert exactly. |
| `toDecimal(int places)` | `decimal` | Convert, rounded to `places` digits. |
| `toFloat()` | `float` | Convert to float. |

`decimal` and `float` also have:

| Method | Returns | Description |
|--------|---------|-------------|
| `round(places = 0)` | same type | Round to `places` digits, half away from zero. |
| `floor(places = 0)` | same type | Round down to `places` digits. |
| `ceil(places = 0)` | same type | Round up to `places` digits. |
| `truncate(places = 0)` | same type | Round toward zero to `places` digits. |
| `isInt()` | `bool` | True if the value is a whole number: `3.0f.isInt()` is `true`, `3.5f.isInt()` is `false`. Always false for `NaN` and infinities. |

Only `decimal` has:

| Method | Returns | Description |
|--------|---------|-------------|
| `format(scale)` | `string` | Text with exactly `scale` places. |
| `toString(scale)` | `string` | The same as `format(scale)`. |

Only `float` has:

| Method | Returns | Description |
|--------|---------|-------------|
| `isNaN()` | `bool` | True for `NaN`, "not a number". |
| `isInf()` | `bool` | True for positive or negative infinity. |
| `isCloseTo(other, relTol = 1e-9, absTol = 0)` | `bool` | True if the two are equal apart from rounding error. |

`isCloseTo` is true when `|a - b| <= max(relTol * max(|a|, |b|), absTol)`. The
relative tolerance grows and shrinks with the values, so nothing is relatively
close to zero. Give an `absTol` for that. Methods take named arguments like any
other call:

<!-- doctest:run -->
```gb
import io;

io.println((0.1f + 0.2f).isCloseTo(0.3f));
io.println((0.0f).isCloseTo(1e-12f));
io.println((0.0f).isCloseTo(1e-12f, absTol: 1e-9));
```

```text
true
false
true
```

## Boolean methods

| Method | Returns | Description |
|--------|---------|-------------|
| `not()` | `bool` | Logical negation. |
| `toString()` | `string` | `"true"` or `"false"`. |
| `toInt()` | `int` | `1` for `true`, `0` for `false`. |

## Nullability

`null` means there is no value. An ordinary type does not accept it, so a
`string` variable always holds text. Put `?` in front of the type when a value
may be missing. You then deal with the missing case before you use the value:

<!-- doctest:run -->
```gb
import io;

func greet(?string name): string {
    if (name == null) {
        return "Hello, whoever you are";
    }
    return "Hello, ${name.upper()}";
}

io.println(greet("Ada"));
io.println(greet(null));
```

```text
Hello, ADA
Hello, whoever you are
```

When a missing value is fine, `?.` and `??` are shorter than an `if`. `?.` skips
the call and gives `null` if there is nothing to call it on, and `??` supplies a
replacement for `null`:

```gb
let city = user?.address?.city ?? "unknown";
```

Calling any method on `null` with a plain dot raises a `RuntimeError`,
conversion methods included. To turn a possibly missing value into text, use
`as`:

<!-- doctest:run -->
```gb
import io;

?string missing = null;
io.println(missing?.upper());
io.println(missing as string);    # the text "null"

any nothing = null;
try {
    nothing.toString();
} catch (RuntimeError e) {
    io.println(e.message);
}
```

```text
null
null
cannot call method toString on null
```

**Passing a nullable value on.** A function, method, static method or
constructor parameter of type `int` accepts a `?int` argument. `geblang check`
rejects the call only when the type without the `?` does not fit. An actual
`null` raises a `TypeError` when the call runs:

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

After you have checked a value, Geblang remembers what the check proved. This is
called **narrowing**: inside `if (name != null)`, a `?string` counts as a
`string`. These checks narrow a variable for the rest of the branch:

- `!= null` or `is not null`, and `== null` or `is null`, which mean the same;
- an `instanceof` test, also inside `&&` chains and `?:`;
- an early return, `continue`, `break` or `throw`, as in `greet` above, also with
  a negated test such as `if (!(row instanceof Wide)) { return; }`.

In a `?:` expression the condition narrows the first branch, and its opposite
narrows the second. The whole expression has the narrowed type wherever you use
it: in a declaration, an assignment, a field write, a `return` or a `yield`.

```gb
import sys;

?string xdg = sys.getenv("XDG_CACHE_HOME");
string base = (xdg != null && !xdg.isEmpty()) ? xdg : "/fallback";
?string name = null;
string shown = (name == null) ? "anonymous" : name;
```

**Assigning inside the branch.** The new value is checked against the type you
declared, not the narrowed one. The variable then takes the type of the new
value:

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

**Collections and generic types.** After `v instanceof dict<string, any>`, or
any other collection, generic class, nullable type or alias, you can use `v`
wherever that type is expected. The test does not change the collection itself,
so it takes the same elements as before:

```gb
import io;

func count(list<int> numbers): int {
    return numbers.length();
}

any v = [1, 2];
if (v instanceof list<int>) {
    list<int> numbers = v;
    io.println(count(v));    # 2
    v.push("x");             # ok: the list was not declared list<int>
}
```

**Fields and elements.** Only variables are narrowed. In
`if (holder.row instanceof Wide)`, `geblang check` lets you call the methods of
`Wide` on `holder.row`, but does not check the calls against `Wide`. For full
checking, copy the value into a variable first.

**When narrowing ends.** After an assignment in a nested block, a loop body or a
closure, the variable goes back to its declared type once that block ends,
because the assignment may not have run. A loop that assigns a narrowed variable
drops the narrowing for the whole loop, including its condition.

**Closures.** A closure created inside a narrowed branch keeps the narrowing it
saw. If the branch changes the variable afterwards, `geblang check` does not
flag the closure's use of it, and the mismatch appears only when the closure
runs. If the variable changes later, copy the value into a local before you
create the closure.

## The bytes type

A `string` is text. A `bytes` value is a run of raw bytes, each from 0 to 255,
with no claim about what they mean. Use `bytes` for images and other binary
files, hashes and encrypted data, compressed data, HTTP bodies that may not be
valid UTF-8, and anything that must come back exactly as it went in.

### Creating bytes values

There is no literal syntax for bytes. Create them with the `bytes` module:

<!-- doctest:run -->
```gb
import bytes;
import io;

let raw = bytes.fromString("Geblang");         # the UTF-8 bytes of the text
let hex = bytes.fromHex("48656c6c6f");
let b64 = bytes.fromBase64("aGVsbG8=");
let both = bytes.concat(hex, b64);             # joined

io.println(raw.length);
io.println(raw.get(0));                        # 71 is ASCII 'G'
io.println(raw.toHex());
io.println(raw.toBase64());
io.println(both.toString());                   # back to text
```

```text
7
71
4765626c616e67
R2VibGFuZw==
Hellohello
```

### bytes instance methods

| Method | Returns | Description |
|--------|---------|-------------|
| `length()` | `int` | Number of bytes, also available as the `.length` property |
| `isEmpty()` | `bool` | True when the length is zero |
| `get(int index)` | `?int` | Byte value at a position (0-255). A negative index counts from the end. `null` when out of range |
| `contains(needle)` | `bool` | True if the byte value or byte sequence `needle` appears anywhere |
| `toString()` | `string` | Decode as UTF-8. Throws on invalid bytes |
| `toHex()` | `string` | Lowercase hex |
| `toBase64()` | `string` | Standard Base64 |

> The `.length` property works on every type with a length: `list`, `dict`,
> `set`, `string`, `bytes` and `range`. It is the same as calling `.length()`,
> and reads better.

### bytes vs string summary

| | `string` | `bytes` |
|---|----------|---------|
| Content | Valid UTF-8 text | Raw bytes, any content |
| Literal syntax | `"hello"` or `'hello'` | No literal; use `bytes.fromString` or `bytes.fromHex` |
| Length | Unicode characters | Bytes |
| Indexing | `s[i]` gives one character, as a `string`; `.get(i)` gives `null` out of range | `b[i]` gives one byte, as an `int` (0-255); `.get(i)` gives `null` out of range |
| Concatenation | `+` operator | `bytes.concat(a, b)` |
| Conversion | `value as string` | `.toString()` (UTF-8 decode), `.toHex()` or `.toBase64()` |

### Common patterns

**Hashing.** The `crypt` hash functions return a lowercase hex `string`, ready
to store or compare. When you need the raw digest, for example to encode it as
Base64, decode the hex with `bytes.fromHex`. For an HMAC, use
`crypt.hmacSha256Bytes`:

```gb
import crypt;
import bytes;
import io;

let hex = crypt.sha256("password123");
io.println(hex);                                # hex digest
io.println(bytes.fromHex(hex).toBase64());      # Base64 digest
io.println(crypt.hmacSha256Bytes("key", "msg").toBase64());
```

**Compression.** `compress.gzip` takes and returns `bytes`:

<!-- doctest:run -->
```gb
import bytes;
import compress;
import io;

let payload = bytes.fromString("lots of repeated text...");
let packed = compress.gzip(payload);
io.println(compress.gunzip(packed).toString());
```

```text
lots of repeated text...
```

**HTTP bodies.** When a response may not be text, read it as `bytes`, and
convert it only when you know the encoding:

```gb
import http;
import io;

let resp = http.get("https://example.com/data.bin");
bytes body = resp.bytes();   # the raw body; resp.text() decodes it as UTF-8
io.println(body.length);
```

**Binary files.** Use `io.readBytes(path)`, `io.writeBytes(path, data)` and
`io.appendBytes(path, data)`. See [I/O](stdlib/01-io.md).

## Ranges and lists

A range is a run of whole numbers. `1..5` includes the last number, and `1..<5`
stops before it. Use one to loop, or turn it into a list:

<!-- doctest:run -->
```gb
import io;

for (n in 1..3) {
    io.println(n);
}

range inclusive = 1..5;
range exclusive = 1..<5;
io.println(inclusive.toList());
io.println(exclusive.toList());
io.println([inclusive.start, inclusive.end, inclusive.step]);
io.println([exclusive.start, exclusive.end, exclusive.step]);
```

```text
1
2
3
[1, 2, 3, 4, 5]
[1, 2, 3, 4]
[1, 5, 1]
[1, 5, 1]
```

A range has `.length`, `.contains(n)`, `.first`,
`.last` and `.toList()`, and the read-only fields `start`, `end` and `step`,
which take no parentheses. `end` is the bound as you wrote it, so it is the same
for `1..5` and `1..<5`.

A range is not a list. To fill a list variable, convert it:

```gb
list<int> ys = (1..5).toList();
```

**A list in one step.** The built-in function `range(int start, int end)`
returns a list directly. It includes both ends, counts down when `start` is the
larger, and takes an optional step:

```gb
let xs = range(1, 5);            # [1, 2, 3, 4, 5]
let ys = range(10, 2, -2);       # [10, 8, 6, 4, 2]
let zs = range(5, 1);            # [5, 4, 3, 2, 1]
```

**Letters.** A range between two characters gives a `list<string>` of
one-character strings at once, not a `Range`. The quotes may be single or
double. Calling `.toList()` on the result is allowed and changes nothing:

```gb
let letters = 'a'..'e';          # ["a", "b", "c", "d", "e"]
let digits  = '0'..<'5';         # ["0", "1", "2", "3", "4"]
list<string> alphabet = 'a'..'z';
```

> **Do not add brackets.** `'a'..'z'` is already a list, so `['a'..'z']` is a
> list holding one element, which is the list of letters.

## Type aliases

An alias gives an existing type another name. Use one to say what a value is
for, or to avoid repeating a long type:

```gb
type UserId = string;
type Money = decimal;
type IntList = int[];
```

The alias is not a new type. It means exactly its target everywhere, including
`instanceof` and `as`, so a plain `string` is a valid `UserId`.

**Where you can use one.** An alias is private to the module that declares it.
Write `export type` to let other modules import it (see
[Modules](07-modules-packages.md)). An alias may name another alias, declared
before or after it in the file.

**Building on an alias.**

- `[]` makes a list of the target. `IntList[]` is `list<int[]>` and, with
  `type MaybeInt = ?int;`, `MaybeInt[]` is `list<?int>`.
- An alias declared without type arguments can be given some:
  `type Rows = list;` makes `Rows<int>` mean `list<int>`.
- `?` on an alias of a [union](03b-unions-casts.md#union-types) or intersection
  makes the whole type nullable.

With `type MaybeNum = ?Num;` below, `MaybeNum` accepts `null`, an `int` or a
`float` everywhere: parameters, returns, fields, variables, casts, `instanceof`,
match type patterns and generic arguments such as `list<MaybeNum>`. It works
through chains of aliases and imported ones. Error messages and reflection show
the full type, with the `?` on each member:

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

Match type patterns read aliases as `instanceof` does, so `case MaybeNum n`
matches `null`, `1` and `2.5`.

**An alias for a class or interface** can be used in `extends` and `implements`,
whether you declare it in the same module, import it (`extends facade.Base`),
import it with `from`, or name another alias. The subclass extends the target
class itself: `instanceof`, inherited members, `parent(...)` and
`reflect.parent` all see the target. An alias of a class with type arguments
keeps them, so after `type IntBox = Box<int>;`, `class Cell extends IntBox {}`
is the same as `class Cell extends Box<int> {}`.

**An alias keeps the meaning it had where it was declared.** A file that uses it
may import a different module, or declare a class, under one of the names the
alias mentions. The alias still means its own target.

**An alias cannot refer to itself**, directly or through other aliases. For
nested data of unknown depth, declare a class or use `any`:

<!-- doctest:skip intentional compile error -->
```gb
type Tree = int | list<Tree>;
# error: type alias Tree refers to itself; use a class for nested data, or any
```

### Names you cannot give a type

An alias cannot take the name of a built-in type: `string`, `int`, `float`,
`decimal`, `bool`, `bytes`, `list`, `dict`, `set`, `range`, `void`, `any`,
`null`, `callable`, `func`, `function`, `iterable` or `generator`. The program
does not compile, and `geblang check` reports it, with an error at the name:

<!-- doctest:skip intentional compile error -->
```gb
type string = decimal;
# error: cannot use built-in type name "string" as a type alias name
```

Upper and lower case count as the same for aliases, so `type String = decimal;`
is rejected too. The rule also covers type parameters (see
[Generics](03a-generics.md#names-of-type-parameters)), and class, interface and
enum names. For those last three only the exact lower-case name is refused, so
`class Range` is fine.

A class, interface or enum called `Set`, `Null` or `Callable` is an ordinary
type of yours. In a module that declares it, or imports it with
`from ... import`, the name means your type wherever you write it: parameters,
returns, fields, casts, collection elements, `instanceof` and match patterns.
Only its own instances and those of its subclasses match. A built-in value
matches only the lower-case name:

```gb
class Set {}

func keep(Set s): void {}

any builtin = {1};
builtin instanceof Set;   # false
builtin instanceof set;   # true
Set() instanceof set;     # false
keep(builtin);            # TypeError: keep expects Set for parameter 's', got set<int>
```

In a module without such a declaration, a capitalised name such as `Set` or
`String` still means the built-in type.

## Built-in object types

Some library functions return an object that is neither a primitive nor a class
of yours: a stream, a logger, a reader. The module exports a type name for it,
so that you can write it wherever a type goes (variables, parameters, return
types, fields, `instanceof` and casts):

```gb
import io;
import log;

func save(io.IOStream out, log.Logger logger): void {
    io.writeln(out, "saved");
    logger.info("saved");
}
```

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

**Checking.** A value of another kind is refused like any other mismatch:
assigning an `io.IOBuffer` to an `io.IOStream` is a `TypeError`. The wrappers in
the `streams` module (`streams.memory()` and the others) are a separate class,
`streams.IOStream`, even though `typeof` names both of them `IOStream`.

**Importing the name.** `from io import IOStream` lets you write the type
without the module prefix, with an optional `as` to rename it. These names are
types only, so using one as a value is an error. `random.Generator` is the
exception: it is also the function that creates one.

**Different spellings are the same type.** After `import http as h;` and
`from http import Response as Reply;`, `h.Response` and `Reply` are
interchangeable in declarations, collection elements, signatures, casts and
`instanceof`. Two overloads that differ only in the spelling are duplicates,
which is an error. A class, alias or type parameter of your own with the same
name takes priority over the built-in one.
