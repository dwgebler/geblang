# Functions and callables

## Functions

```gb
func add(int a, int b): int {
    return a + b;
}
```

Return types may be explicit or inferred.

Use explicit return types for exported functions and public methods. Inferred
return types are convenient for short local helpers, but explicit signatures are
better module documentation.

```gb
export func loadUser(string id): ?User {
    return repository.find(id);
}
```

## Nested Functions

A function declared inside a function, method or closure body, or inside a
top-level block (`if`, `else`, `for`, `while`, `try`, `catch`, `finally`, or a
module's `init` block), is local to the block it is declared in. Top-level
functions are hoisted: code anywhere in the file can call them. Nested
functions follow a narrower rule:

- The bodies of functions and closures in the same block see every function
  declared in that block, whatever the order, so nested helpers can call each
  other and be mutually recursive.
- A nested function captures the variables declared before its declaration,
  like any closure. Variables keep the declare-before-use rule.
- The block's own code, outside those bodies, may use a nested function only
  after its declaration. Using it earlier is a compile error,
  `"name" is used before its declaration`, also when an outer function of the
  same name exists.
- A nested function shadows a top-level or imported function of the same
  name inside its block: calls there use the nested function's signature.
- A nested function exists once execution reaches its declaration. A sibling
  or closure that calls it before then raises
  `RuntimeError: "name" is not declared`.
- A nested function's name cannot be assigned to: `f = func...;` is a compile
  error, `cannot assign to constant "f"`, even in a branch that never runs. A
  variable of the same name declared in an inner block can be assigned.

```gb
import io;

func parity(int n): string {
    func even(int k): bool {
        if (k == 0) {
            return true;
        }
        return odd(k - 1);
    }
    func odd(int k): bool {
        if (k == 0) {
            return false;
        }
        return even(k - 1);
    }
    return even(n) ? "even" : "odd";
}

io.println(parity(7)); # odd
```

Each pass through a loop body declares its nested functions again, so a
function saved from one pass keeps that pass's siblings and captures.

## Multiple Return Values

A function can return several values by separating them with commas, and the
caller unpacks them into multiple variables:

```gb
import io;

func minMax(list<int> xs): list<int> {
    int lo = xs[0];
    int hi = xs[0];
    for (x in xs) {
        if (x < lo) {
            lo = x;
        }
        if (x > hi) {
            hi = x;
        }
    }
    return lo, hi;        # returns the two values
}

let lo, hi = minMax([3, 1, 4, 1, 5]);   # unpack into two variables
io.println("${lo} ${hi}");              # 1 5
```

The returned values are carried as a list, so the declared return type is a
list (`list<int>` here, or `list<any>` for mixed types). Unpacking also works
in plain assignment and supports the swap idiom:

```gb
import io;

let a, b = 1, 2;     # declare and unpack a literal list
a, b = b, a;         # swap - no temporary needed
io.println("${a} ${b}");   # 2 1
```

The `let a, b = ...` form is shorthand for list destructuring (`let [a, b] =
...`); both are equivalent. Unpacking takes the leading values when there are
more on the right than names; too few raises a runtime error.

## Defaults And Named Arguments

Default parameters must be trailing:

```gb
func connect(string host, int port = 80, bool tls = true): void {}

connect("example.com");                       # uses both defaults
connect("example.com", 443);                  # overrides port
connect("example.com", 443, false);           # overrides both
```

Any parameter can be passed by name. The name matches the parameter
identifier in the function declaration:

```gb
connect(host: "example.com", port: 443, tls: false);
connect(host: "example.com", tls: false);     # default port kept
```

Arguments are evaluated in the order they are written, whatever order the
parameters are declared in.

Positional and named arguments can be mixed in either order. A
positional argument fills the next parameter slot that nothing has
claimed yet, so naming an earlier parameter does not block later
positional ones:

```gb
connect("example.com", tls: false);           # positional then named
connect(host: "example.com", 443);            # named then positional: port=443
```

Unknown names are an error so typos surface immediately; `geblang check`
reports them, for your own functions and for stdlib functions alike
(`json.stringify(value, indent: 2)` is rejected because `stringify` has no
`indent` parameter):

```gb
connect("example.com", tsl: false);           # error - no parameter "tsl"
```

The same check covers functions and constructors imported from another
source module, whether called through the module (`shapes.make(size: 2)`,
an aliased `s.Box(size: 2)`) or by a `from`-imported name. A named call that
no overload binds, or whose argument types no bound overload accepts, is
rejected by `geblang check` and before the program runs, as
`no matching overload for shapes.make: got (sise: int)`. When the called
function or constructor has a single signature and the arguments bind, the
error names the parameter instead, as it does for a local function:
`shapes.make expects int for parameter 'size', got string`. Parameter types
naming the other module's classes and interfaces are checked when the calling
file can name them (through `import shapes` or a `from` import). An argument
typed `any` is checked by name only; its type is checked when the call runs. Calls
to a decorated imported function, or to an imported class that declares no
constructor of its own but extends a parent, are checked when the call runs.

A default expression is evaluated **fresh on every call** where the argument
is omitted, so a mutable default like `[]` or `{}` is a new value each time -
Geblang has no Python-style "shared mutable default" pitfall:

```gb
import io;

func collect(list<int> xs = []): list<int> {
    xs.append(1);
    return xs;
}

io.println(collect());   # [1]
io.println(collect());   # [1]   (a fresh list, not [1, 1])
```

A default can be any expression. It runs inside the called function, so it can
use parameters declared before it, variables a closure captured, and `this` in
a method. A parameter declared later is not in scope yet; its name resolves
outside the parameter list. The value is checked against the parameter type
like a supplied argument, and an error raised by the default is reported from
the called function:

```gb
import io;

int base = 10;

func window(int start, int end = start + base): string {
    return "${start}..${end}";
}

io.println(window(5));       # 5..15
io.println(window(5, 7));    # 5..7
```

### Built-in methods and native functions

Methods on strings, numbers, lists, dicts, sets, bytes and ranges, native
module functions, and methods of native classes such as `db.Connection` take
named arguments too. The names are the parameter names shown in the reference
tables and in editor hover:

```gb
import datetime;

"7".padStart(pad: "0", width: 3);                  # "007"
[1, 2, 3].reduce(initial: 10, combine: (int a, int b) => a + b);
(1.0f).isCloseTo(1.1f, absTol: 0.2);               # relTol keeps its default
datetime.make(2024, 1, 2, second: 5);              # hour and minute default to 0
```

Naming a later parameter while skipping an optional one before it gives the
skipped parameter its documented default; a skipped parameter without a fixed
default raises a missing-argument error. When the receiver's type is known at compile
time, the call compiles to an ordinary positional call and costs nothing extra
at run time; on an `any` value the names are matched when the call runs.

Named arguments also feed overload resolution. When overloads share
an arity, naming an argument can pick the intended one:

```gb
func area(decimal w, decimal h): decimal {
    return w * h;
}

func area(decimal radius): decimal {
    return 3.14159 * radius * radius;
}

area(radius: 5.0);                            # picks the one-arg overload
```

A named argument always goes to the parameter it names, so an overload without
that parameter is not a candidate, even when the values in order fit it better:

```gb
func span(float length, int start): string {
    return "start and length";
}

func span(int end, int length): string {
    return "end and length";
}

span(length: 3, start: 1);                    # "start and length"
span(3, 1);                                   # "end and length"
```

This holds for every kind of call: functions, methods, static methods, `parent`
calls, constructors, function and method values, and names that come from a
dict spread.

## How Arguments Are Passed

Geblang passes arguments by **call by sharing** (the same model as Python,
Java, JavaScript, and Ruby). The argument is a reference to the same value the
caller holds, so:

- **In-place mutation of a collection or object is visible to the caller** -
  the in-place mutators (`list.push(x)`, `list.append(x)`, `list.set(i, x)`,
  `dict.set(k, v)`, and `obj.field = x`) all change the caller's value.
  `push` and `append` mutate the list and return the receiver (the same
  object), so chaining off the return value keeps mutating the caller's list.
- **The copy variants do not** - `list.sorted()`, `list.reversed()`, and
  `list.copy()` return new, independent lists and leave the caller's list
  unchanged.
- **Rebinding the parameter does not affect the caller** - assigning a whole new
  value to the parameter name (`xs = [9, 9]`) only changes the local binding.

```gb
import io;

func addOne(list<int> xs): void {
    xs.push(1);       # mutates the caller's list in place
    xs = [99];        # rebinds the local only; caller is unaffected
}

let nums = [1, 2, 3];
addOne(nums);
io.println(nums);     # [1, 2, 3, 1]
```

Primitives (`int`, `decimal`, `float`, `bool`, `string`) are immutable, so the
distinction never matters for them.

When you want a function to work on independent data, pass a copy: `.copy()`
for a shallow copy or `clone.deep(x)` for a fully independent deep copy (see
the utilities chapter). When you want to guarantee a function cannot mutate
your data, freeze it (`freeze.shallow` / `freeze.deep`).

## `const` Parameters

Prefix a parameter with `const` to make it read-only inside the function. The
argument is shallow-frozen on entry, so any attempt to mutate it raises
`ImmutableError`, and the **caller's value is left untouched** (the function
receives a frozen shallow copy, not the original):

```gb
import io;

func sum(const list<int> xs): int {
    int total = 0;
    for (x in xs) {
        total = total + x;
    }
    # xs.append(0);   # would raise ImmutableError
    return total;
}

let nums = [1, 2, 3];
io.println(sum(nums));   # 6
io.println(nums);        # [1, 2, 3]  (caller unaffected)
```

`const` is shallow: it protects the parameter's own container or object, not
deeply nested values reached through it. Use it to document and enforce that a
function only reads its argument. (For a deep guarantee, pass
`freeze.deep(x)`.)

The copy keeps everything but writability: a `const` error object can still be
thrown, and a generic instance keeps its type arguments.

## Variadic Parameters And Spread

A variadic parameter collects trailing arguments into a list inside
the function:

```gb
func sum(int ... values): int {
    int total = 0;
    for (v in values) {
        total += v;
    }
    return total;
}

sum(1, 2, 3);                                 # 6
sum();                                        # 0
```

Inside the body the variadic name is an ordinary `list<T>`, so list
methods work on it directly (`values.length()`, `values.join(", ")`).
Defaulted parameters may sit before the variadic slot; the defaults
engage when the call leaves them unfilled:

```gb
func tag(string base, string sep = "-", string ... parts): string {
    if (parts.isEmpty()) {
        return base;
    }
    return base + sep + parts.join(sep);
}

tag("x");                                     # x
tag("x", "+", "y", "z");                      # x+y+z
tag("x", sep: "*");                           # x
```

At the call site, `...` (spread) does the inverse: it expands a
collection into arguments. Spread dispatches on the runtime type
of its operand. Spread works in every dispatch context: plain
functions, lambdas, instance methods, static methods, and
constructors.

### List spread to positional arguments

A list spread fills positional slots in order:

```gb
let nums = [1, 2, 3];
sum(...nums);                                 # 6

connect(...["example.com", 443, false]);      # host, port, tls
```

A list spread can follow positional arguments:

```gb
let tail = [443, false];
connect("example.com", ...tail);
```

A spread does not have to be last. Arguments after a spread, multiple
spreads, and named arguments before or after a spread all bind in
source order (named arguments bind by name, positionals fill the
remaining slots):

```gb
let mid = [443];
connect("example.com", ...mid, false);        # host, port, tls
connect(tls: false, ...["example.com", 443]); # host, port by position
```

### Dict spread to named arguments

A string-keyed dict spread maps each entry's key to the parameter
of the same name:

```gb
let opts = {"port": 443, "tls": false};
connect("example.com", ...opts);              # host="example.com", port=443, tls=false
```

Keys that do not name a parameter of the target function are
silently ignored, so options dicts can carry more entries than the
target consumes:

```gb
let opts = {"port": 443, "tls": false, "loggedAt": 1717000000};
connect("example.com", ...opts);              # loggedAt is dropped
```

This holds for overloaded functions, methods, static and enum methods,
constructors and `parent` calls too, wherever they are declared. A named
argument written in the call itself must still name a parameter.

A required parameter that the dict does not cover still errors:

```gb
let opts = {"port": 443};
connect(...opts);                             # error - missing host
```

A spread and an explicit named argument that target the same
parameter raise a "passed more than once" error. Build the dict
the way you want or override on the dict, not at the call site:

```gb
let opts = {"port": 443, "tls": true};
connect("example.com", ...opts, tls: false);  # error - tls passed twice
connect("example.com", ...opts.merge({"tls": false}));   # ok
```

When dict spread is involved in overload resolution and multiple
overloads can bind, the runtime prefers the overload that drops the
fewest spread keys. Two overloads tied on that score are still
reported as ambiguous.

Native module functions and the methods of built-in values (strings,
numbers, lists, dicts, sets, bytes, ranges, enum variant constructors,
native objects, and the built-in methods of errors, including on a class
that extends a built-in error) take list spread only. A dict spread raises
`spread argument must be a list`, whether the callee is called directly,
through a method value such as `xs.push`, or in a `defer`, and a direct
call cannot mix named arguments with a spread. Methods declared on a user
enum take dict spread like any other Geblang method.

```gb
[0].push(...[3]);                             # [0, 3]
[0].push(...{"value": 3});                    # error - spread argument must be a list
"7".padStart(...[3], pad: "0");               # error - named arguments with a spread
```

`geblang check` checks the variadic tail of a call to a function or method
it can resolve: each trailing argument, a named variadic argument, and a list
spread that falls entirely within the tail must fit the element type. A
spread of `list<any>`, or one that also fills fixed parameters, is checked at
run time.

```gb
sum(1, "2");                                  # error - sum expects int for parameter 'values', got string
let words = ["a"];
sum(...words);                                # error - the same, reported by check
```

## Pipe Operator

`x |> f(...)` is shorthand for a call where `x` is passed as the first
positional argument: `f(x, ...)`. The pipe is left-associative, so
chains read left-to-right as a transformation pipeline.

```gb
import io;

func double(int x): int {
    return x * 2;
}

func add(int a, int b): int {
    return a + b;
}

io.println(5 |> double);                 # 10  (bare callable form)
io.println(5 |> double());               # 10  (explicit-paren form)
io.println(5 |> add(3));                 # 8   (extra positional args follow)
io.println(5 |> double() |> add(1));     # 11  (chained)
```

The right-hand side can be a bare identifier, a `module.fn` selector,
a free-function call, or a `class.staticMethod(...)` selector call.
For each, the pipe value is prepended to whatever arguments are
already there.

<!-- doctest:run -->
```gb
import io;
import collections;

class Util {
    static func wrap(string value, string before, string after): string {
        return before + value + after;
    }
}

func scorer(int value): int {
    return value;
}

let xs = [2, 7, 3];
io.println("hello" |> Util.wrap("[", "]"));
io.println(xs |> collections.maxBy(scorer));
```

```text
[hello]
7
```

The operator binds at very low precedence (just above assignment), so
each side absorbs full expressions:

<!-- doctest:run -->
```gb
import io;

func double(int value): int {
    return value * 2;
}

io.println(2 + 3 |> double);       # (2 + 3) |> double
io.println((true ? 5 : 0) |> double);
```

```text
10
10
```

If the right-hand side isn't a call, identifier, or selector, the
pipe is a parse-time error - `x |> 42` is rejected.

## Partial Application

A call where one or more arguments are the placeholder `_` does not call the
function; it returns a new callable with those positions left open. Supplying
the missing arguments later fills the holes left to right.

```gb
import io;

func add(int a, int b): int {
    return a + b;
}

let add10 = add(_, 10);   # a function of one argument: add(x, 10)
io.println(add10(3));     # 13

let inc = add(1, _);      # add(1, x)
io.println(inc(9));       # 10
```

Holes may appear in any position, more than once, and as a named argument's
value:

```gb
import io;

func wrap(string a, string b, string c): string {
    return a + b + c;
}

let f = wrap(_, "-", _);  # a function of two arguments
io.println(f("L", "R"));  # L-R

let around = wrap(a: "[", b: _, c: "]");  # a named hole
io.println(around("x"));  # [x]
```

The non-hole arguments are evaluated once, when the partial is created. The
function or method itself is resolved when the partial is applied, so a partial
over an overloaded function selects the overload from the full argument list at
call time. Partial application works for free functions, methods, static
methods, constructors, native builtins, module functions, callable values, and
objects with `__invoke`.

When a function has multiple overloads of the same arity distinguished only by
parameter type, the overload is chosen at application from the argument passed
for the hole, on both backends and in a compiled build.

`_` is a hole only when it is an entire argument. Inside a larger expression
(`_ + 1`) it is an ordinary identifier. A hole cannot be combined with a spread
(`...`) argument in the same call.

The `functools` module's `partial` helper remains available for binding leading
arguments; the `_` syntax is the general form because holes may sit anywhere.
See also: [functools - Functional Composition](stdlib/20-utilities.md#functools---functional-composition).

## Function Overloading

Multiple functions may share the same name as long as they differ in the number
or types of their parameters. At call time the runtime picks the best-matching
overload:

```gb
import io;

func describe(string s): string {
    return "string: " + s;
}

func describe(int n): string {
    return "int: ${n}";
}

func describe(bool b): string {
    return "bool: ${b}";
}

io.println(describe("hello"));  # string: hello
io.println(describe(42));       # int: 42
io.println(describe(true));     # bool: true
```

Overload resolution rules:

1. A call must match exactly one overload by argument count and compatible
   parameter types.
2. If no overload matches, or more than one overload matches, the call is
   rejected. When the argument types are visible in the source, `geblang check`
   and `geblang run` report it before the program starts. For a value
   arriving through `any`, the overload is chosen at runtime by the actual
   value, and the error is raised there.
3. The `any` type matches any value, so an `any` overload makes every other
   overload of the same arity ambiguous: `describe("hello")` would match both
   `describe(string)` and `describe(any)` and raise "ambiguous overload". The
   same applies to a class overload and an interface overload that one value
   satisfies at once, and to an overload for a class and one for its parent, also
   when the classes come from another module. A
   cast does not choose, because it leaves the value as it is: give one overload
   another name, or drop the `any` overload.
4. For methods, the candidates include the overloads a class inherits and does
   not override. When candidates declared on different classes all match, the
   one declared on the most-derived class is chosen instead of raising
   "ambiguous overload".
5. Written type arguments break a tie between generic overloads, and the overload
   that runs is checked against them: `label<string>(1, v)` raises `TypeError`
   for the `1`, whichever overload `v` selects. This holds for functions, methods,
   static methods, `parent` calls and function values, imported ones included, and
   for positional, named and spread arguments. Methods of an enum ignore them.

The type that the surrounding code expects takes part in the choice. A typed
variable, a typed argument and a declared return type provide one. One rule covers
every call to a function, by its name or through a value:

- An overload that takes the arguments as they are and may return the expected type
  runs before one that has to convert an `int` argument, or an integer literal, to
  `float` or `decimal`.
- Among overloads that take the arguments equally well, the one whose return type is
  closest to the expected type runs. Overloads that are equally close, such as two
  that return different subclasses of the expected type, are ambiguous.

An argument beside a spread has the type of its parameter as its expected type, as
`load("u-1")` does in `show(load("u-1"), ...rest)`. An argument given by position
after a spread has none, because the spread decides which parameter it reaches; pass
it by name instead.

An overload may return the expected type when it is declared to return that type,
with or without `?`, a subclass or an implementation of it, or `any`. An `int` is
accepted where a `float` or `decimal` is expected, a collection where an `iterable`
is expected and an object with `__invoke` where a `callable` is expected. The type
itself is the closest, `?` included, and `any` the least close:

```gb
func find(int id): any {
    return 5;
}

func find(float id): int {
    return 1;
}

int id = 7;
int byInt = find(id);               # 5 - takes the int as it is
int byFloat = find(id as float);    # 1 - pass a float to run the other one
```

With `find(int): string` instead, `int found = find(id);` runs the `float`
overload, because a `string` does not fit. A cast on the result does not choose,
because `load("x") as Order` applies to the result after the call: assign the call to
a typed variable first, as in `Order order = load("x");`. When overloads differ only
by return type, a bare call with no expected type is ambiguous:

```gb
func load(string id): User {
    return findUser(id);
}

func load(string id): Order {
    return findOrder(id);
}

User user = load("u-123");      # expected type selects User overload
Order order = load("o-123");    # expected type selects Order overload
# load("x");                    # ambiguous without an expected return type
```

An overloaded function used as a value carries all of its overloads. Calling it
through that value (for example as a callback) selects from the positional
arguments supplied at runtime, including arity, defaults, variadics, unions,
nullability, and exact runtime type names:

```gb
func scale(int x): int {
    return x * 2;
}

func scale(int x, int y): int {
    return x + y;
}

func apply(any f, int v): int {
    return f(v);
}

apply(scale, 5);   # 10 - the one-argument overload is selected at the call
```

A call through the value selects exactly as a direct call would, including class
and interface parameter types and the type the surrounding code expects:
`callable f = load; User user = f("u-123");` runs the overload that returns
`User`. A native callback such as `list.map(load)` expects no type, so overloads
that differ only by return type are ambiguous there.

Overloading works in the same way for class methods, apart from when the expected
type counts (see
[Overloads that differ by return type](06-classes-interfaces.md#overloads-that-differ-by-return-type)).
Named overloads improve error messages: when a call fails you will see which
name and which expected types did not match.

## Anonymous Functions And Closures

```gb
let inc = func(int x): int { return x + 1; };

func makeCounter(): callable {
    int n = 0;
    return func(): int {
        n++;
        return n;
    };
}
```

Closures capture outer variables by reference.

That means updates made inside the closure are visible to later calls:

```gb
let next = makeCounter();
io.println(next()); # 1
io.println(next()); # 2
```

A closure can call itself through the variable it is assigned to, inside a
function as well as at the top level. The rest of the initializer still
reads any outer variable of the same name:

```gb
import io;

func factorial(int n): int {
    let fact = func(int k): int { return k <= 1 ? 1 : k * fact(k - 1); };
    return fact(n);
}

io.println(factorial(5)); # 120
```

Use closures for callbacks, collection helpers, middleware, decorators, and
small pieces of behavior that do not need a full class.

A function literal without a return type returns whatever its `return`
statements return, unchecked, and `null` if it ends without returning. Like
any function without a return annotation, its result is dynamic: it may be
passed to a typed parameter, which checks the value at run time.

## Arrow Functions

An arrow function is a short form of a function literal. The body is either
a single expression, whose value is returned, or a block:

```gb
import io;

let double = (int n) => n * 2;
let label = (string name, int age) => {
    let group = age >= 18 ? "adult" : "minor";
    return "${name}: ${group}";
};
let greeting = () => "hello";
let later = async (int n) => n + 1;

io.println(double(21));        # 42
io.println(label("Ada", 36));  # Ada: adult
io.println(await later(41));   # 42
```

Arrow functions are closures like any other function literal: they capture
outer variables by reference and can be stored, passed and returned.

A parameter may leave out its type when the arrow is passed straight to a
callback method of a list whose element type is known, such as `map`,
`filter`, `find`, `any`, `all`, `sortBy`, `groupBy`, `sumBy` or `flatMap`.
The parameter then takes the element type, including one such as
`dict<string, any>` or a union such as `int | string`:

```gb
import io;

let prices = [12, 7, 30];

io.println(prices.map((p) => p * 2));          # [24, 14, 60]
io.println(prices.filter((p) => p > 10));      # [12, 30]
io.println(prices.sorted((a, b) => b - a));    # [30, 12, 7]
io.println(prices.reduce((sum, p) => sum + p, 0));   # 49
```

`sort` and `sorted` comparators take two elements, `zipWith` takes an
element of each list, and `reduce` and `scan` take the accumulator (typed
from the initial value) and an element. The arrow and the other argument may
be passed by name, in either order:
`prices.reduce(initial: 0, combine: (sum, p) => sum + p)`. The type is filled
in before the program runs and is checked, statically and at run time,
exactly as if you had written it.

The checker also validates explicitly typed callbacks when their signatures
and the receiver's element types are known. It rejects a callback with the
wrong arity, incompatible parameter types, or a non-boolean predicate return.
For example, `values.reduce(0, combine)` is an error: the list method takes
the callback first. Named arguments may appear in either order. Callbacks
received through `any` retain runtime validation.

Everywhere else a parameter needs a type. An untyped parameter the checker
cannot type is an error before the program runs, on both runtimes and in
`geblang check`:

```gb
let f = (x) => x * 2;   # error: arrow parameter x needs a type here; write (Type x) => ...
let g = (int x) => x * 2;
```

The element type is known for a variable declared with a type or initialised
from a literal, a class field, and the result of a string or list method
(including a chain such as `xs.filter((n) => n > 1).map((n) => n * 2)`).
It is also known for the result of a method of a class declared in the same
module, and for a field of an instance of one, with the instance's type
arguments filled in:

```gb
import io;

class Shelf<T> {
    list<T> items = [];
    func add(T item): Shelf<T> {
        this.items.push(item);
        return this;
    }
}

let shelf = Shelf<string>();
io.println(shelf.add("a").items.map((s) => s.upper()));   # ["A"]
```

An arrow also takes its parameter types from a function signature type such
as `func(int x): bool` when it goes into a slot declared with one: an argument
to a function, method or constructor, a variable or field declared with that
type (at its declaration or a later assignment), a parameter default, a
`return` from a function returning that type, a value stored by `push`,
`insert`, `set`, `add` or an index assignment into a collection of that type,
and an element of a collection literal in such a slot:

```gb
import io;

func apply(int n, func(int x): int f): int {
    return f(n);
}

func(string s): string shout = (s) => s.upper();
list<func(int x): bool> checks = [(x) => x > 0];
checks.push((x) => x % 2 == 0);

io.println(apply(4, (x) => x * x));    # 16
io.println(shout("hi"));               # HI
io.println(checks.map((c) => c(6)));   # [true, true]
```

The slot must be declared in the same module. An arrow passed to a function
of another module, or stored in a field of a class imported from one, needs
written parameter types, as does an arrow stored as `any` or plain `func`, or
assigned to a variable declared without a type.

For anything else, such as the result of `json.parseAs`, a class imported
from another module, or a generic class written without its type arguments
(`Shelf raw = ...`), write the type: `(Order o) => o.total`. In the REPL, a variable from an earlier line keeps the type it was
declared with or inferred as, so `let xs = [1, 2, 3];` on one line lets
`xs.map((x) => x * 2)` infer `x` on the next.

Arrow parameters cannot have default values or be variadic, and the return
type is never written: like a function literal without a return type, the
returned value is not checked. Use `func(...)` when you need those.

## Methods As Values

Naming a method without calling it gives a function bound to its receiver.
This works for instance methods and for the built-in methods of strings,
numbers, lists, dicts, sets and bytes:

```gb
import io;

list<int> ids = [4, 8, 15];
let position = ids.indexOf;
io.println(position(8));                      # 1

ids.push(16);
io.println(position(16));                     # 3: the list itself, not a copy

let shout = "hello".upper;
io.println(shout());                          # HELLO

let replace = "aaa".replace;
io.println(replace(from: "a", to: "b"));      # bbb

io.println([[1], [8]].map([1, 8].indexOf));   # [-1, -1]
```

The bound value keeps a reference to its receiver, so a list's later changes
are visible to it. It accepts named arguments by the method's parameter
names, and can be stored, passed to another module or run in a task like any
function. `length` is the exception: `xs.length` without parentheses reads the
length, as a property.

## Callable Objects

Objects can be callable with `__invoke`:

```gb
import io;

class Prefixer {
    string prefix;
    func Prefixer(string prefix) {
        this.prefix = prefix;
    }
    func __invoke(string name): string {
        return this.prefix + name;
    }
}

let hello = Prefixer("hello ");
io.println(hello("Ada"));
```

Use `callable` as a type hint when an API accepts a function literal, named
function, decorated callable, or object implementing `__invoke`.
A subclass inherits `__invoke`, and an interface can declare it, so a value
typed as such a class or interface is accepted wherever `callable` is
expected.

Calling `__invoke` on a function value calls it: `fn.__invoke(2)` is
`fn(2)`, with the same named, default and spread arguments.

```gb
func twice(callable fn, int value): int {
    return fn(fn(value));
}
```

Calling a value that is not a function, class or object with `__invoke` (an
`int`, a `null`, a field holding a string, an imported variable) raises
`RuntimeError` naming the callee, such as `n is not callable`. The callee is
checked first: none of the call's arguments are evaluated, so
`n(record("x"))` never runs `record`.

## Typed Callables

A function type can spell out its signature: `func(int x, string sep): bool`
takes an `int` and a `string` and returns a `bool`. Parameter names are
optional and only document the type; `func(int, string): bool` is the same
type. `function` and `callable` accept the same form, and without `: T` the
return is not checked. A signature type works anywhere a type does: a
parameter, a return, a variable, a field, a generic argument such as
`list<func(int): bool>`, and a nullable callable written `?func(int): int`.

<!-- doctest:run -->
```gb
import io;

func apply(int n, func(int x): int f): int {
    return f(n);
}

func double(int n): int {
    return n * 2;
}

io.println(apply(4, double));
io.println(apply(4, (x) => x + 1));
io.println(apply(4, func(int x): int { return x * x; }));
```

```text
8
5
16
```

Fields, collections and returns take the same types, and an untyped arrow
stored in one is typed from it (see Arrow Functions):

<!-- doctest:run -->
```gb
import io;

class Button {
    ?func(string label): void onClick = null;
    list<func(string label): bool> guards = [];

    func click(string label): void {
        for (guard in this.guards) {
            if (!guard(label)) {
                return;
            }
        }
        if (this.onClick != null) {
            (this.onClick)(label);
        }
    }
}

func shouter(string suffix): func(string s): string {
    return (s) => s.upper() + suffix;
}

let b = Button();
b.guards.push((label) => label != "");
b.onClick = (label) => io.println("clicked ${label}");
b.click("ok");
b.click("");

func(string s): string loud = shouter("!");
io.println(loud("hey"));
```

```text
clicked ok
HEY!
```

A value fits a signature type when it can be called with those arguments and
its result fits the return:

- it takes the same number of arguments. Extra trailing parameters are
  allowed when they have defaults or are variadic, so
  `func pad(int n, int width = 3)` fits `func(int): int`;
- each parameter it declares accepts the signature's argument type, so a
  function taking `any` fits `func(int): void`. A parameter written without a
  type accepts anything. An `int` argument converts to a `decimal` or `float`
  parameter as it does in a call, so `func(decimal d)` fits `func(int): void`;
  a `float | decimal` parameter does not, and element types such as
  `list<decimal>` against `list<int>` never convert;
- its declared return fits the signature's return. A `void` return in the
  signature means the result is ignored, so any return fits it, and a function
  with no declared return fits any return type. Returns do not convert: a
  function declared to return `int` does not fit `func(): decimal`.

Named functions, function literals, arrows, bound methods, objects whose class
(or a parent class) defines `__invoke`, stdlib functions and native built-ins
are all checked this way. A native built-in without declared parameter types
is checked on its number of arguments.

<!-- doctest:run -->
```gb
import io;
import math;

class Scale {
    int factor;

    func Scale(int factor) {
        this.factor = factor;
    }

    func __invoke(int n): int {
        return n * this.factor;
    }

    func shift(int n): int {
        return n + this.factor;
    }
}

func apply(int n, func(int x): int f): int {
    return f(n);
}

func pad(int n, int width = 3): int {
    return n + width;
}

io.println(apply(2, Scale(10)));
io.println(apply(2, Scale(10).shift));
io.println(apply(2, pad));
io.println(apply(-2, math.abs));
```

```text
20
12
5
2
```

The check runs once, when the function is passed, assigned, stored or
returned, not on every call. A mismatch the checker can see is reported by
`geblang check` and before the program runs. A value that arrives through
`any` or plain `func` is checked at run time and raises `TypeError`. The
message names the passed function's own signature:

<!-- doctest:run -->
```gb
import io;

func apply(int n, func(int x): int f): int {
    return f(n);
}

func label(string s): int {
    return s.length();
}

any handler = label;
try {
    apply(1, handler);
} catch (TypeError e) {
    io.println(e.message);
}
```

```text
apply expects func(int): int for parameter 'f', got func(string): int
```

`instanceof` and `as` test the same rule: `f instanceof func(int): int`.

Type parameters can appear in a signature. They bind from the other arguments,
and an untyped arrow gets the bound type:

<!-- doctest:run -->
```gb
import io;

func mapAll<T, U>(list<T> items, func(T item): U f): list<U> {
    list<U> out = [];
    for (T item in items) {
        out.push(f(item));
    }
    return out;
}

func size(string s): int {
    return s.length();
}

io.println(mapAll(["a", "bcd"], size));
io.println(mapAll([1, 2], (n) => n * 10));
```

```text
[1, 3]
[10, 20]
```

A signature's return takes everything after the `:`, so
`func(int): int | string` returns `int | string`. To make a function type one
member of a union, group it, `(func(int): int) | string`, or name it with a
type alias, `type IntFn = func(int): int;` and then `IntFn | string`. Error
messages, reflection and editor hovers show the canonical form, without
parameter names and spelled `func`: `func(int, string): bool`. `typeof`
returns only the kind, `"func"`.

## Decorators

Decorators attach metadata and can also be callable wrappers when their names
resolve to functions:

```gb
import log;

func logged(any next): any {
    return func(string name): string {
        log.info("enter");
        defer log.info("exit");
        return next(name);
    };
}

@logged
func greet(string name): string {
    return "hello " + name;
}
```

The wrapper a decorator returns may be a closure, a named nested function, a
top-level function, a static method or a bound method value, on any decorated
function, method, static method or nested function:

```gb
func plusOne(any next): any {
    func inner(int x): int {
        return next(x) + 1;
    }
    return inner;
}
```

A bound method wrapper keeps its own receiver as `this`, and the decorated
method's original body, called from it, still sees the instance the decorated
method was called on. That holds when the wrapper is async or a generator, and
when it calls the original body from an async function or generator it starts.
An original body a decorator keeps and calls later, outside its own decorated
call (for example from inside a different decorated method's call), has no
instance to run against and throws; it never borrows the instance of whichever
decorated call happens to be running.

### Decorators on async functions

Decorating an `async` function or method keeps the call async: calling it
(directly, as a method value, through `reflect.method`, or across modules)
always returns one Task, so its declared signature stays true for callers and
for `geblang check`. The whole wrapper call runs inside that Task:

- Inside the wrapper, `next(x)` runs the original async body to completion and
  gives its plain value, not a Task, so `return next(x) + 1;` works. Awaiting
  that value (`await next(x)`) is harmless and gives the same value.
- Whatever the wrapper returns is what the Task resolves to, even when the
  wrapper never calls `next`. If the wrapper returns a Task, the decorated
  call's Task resolves to that Task's value.
- A wrapper that is a generator gives a Task that resolves to the generator.

<!-- doctest:run -->
```gb
import io;

func plusOne(any next): any {
    return func(int x): any { return next(x) + 1; };
}

func fixed(any next): any {
    return func(int x): any { return 5; };
}

@plusOne
async func fetch(int x): int {
    return x * 10;
}

@fixed
async func lookup(int x): int {
    return x;
}

io.println(typeof(fetch(4)));
io.println(await fetch(4));
io.println(typeof(lookup(1)));
io.println(await lookup(1));
```

```text
Task
41
Task
5
```

The wrapper of an `async` function or method may itself be async, whatever its
shape (closure, nested function, static method or bound method, from this module
or another). It runs inside the decorated call's Task, so awaiting the decorated
call gives the wrapper's final value, not a Task inside a Task:

```gb
import io;

class Retry {
    any next;
    func Retry(any next) {
        this.next = next;
    }
    async func call(int x): int {
        return await (this.next)(x) + 1;
    }
}

func retry(any next): any {
    return Retry(next).call;
}

class Jobs {
    int base = 10;

    @retry
    async func run(int x): int {
        return x + this.base;
    }
}

io.println(await Jobs().run(1));  # 12
```

A set of overloaded nested functions, or an instance with `__invoke`, is not a
valid wrapper (`decorator @name must return function`), and a wrapper must
accept the decorated function's arguments
(`decorator @name returned incompatible wrapper for f`).

`reflect.decorators(value)` exposes decorator metadata for functions, classes,
methods, and static methods.

Decorators are evaluated at declaration time, in source order with the
module's other top-level code (see
[When decorators run](06-classes-interfaces.md#when-decorators-run)). A
decorator can be used as pure metadata for reflection, as a callable wrapper,
or both. Framework code can scan
metadata with `reflect` and register handlers without introducing framework
syntax into the language.

A callable decorator's wrapper is transparent to callers: `greet(name: "Ada")`
binds `name` against the original `greet` function's declared parameters, even
though the wrapper above names its own parameter `name` too (or, for a
`func(any ...args)` forwarding wrapper, declares no named parameter at all).
An argument that does not match the declared signature raises a `TypeError`
naming the decorated member, not its wrapper: `Shop.add expects string for
parameter 'label', got int` for a decorated method `add` of class `Shop`, or
`greet expects ...` for a decorated top-level function.

The wrapper is still what runs, so its own parameter types apply after the
call has matched the declared signature. That holds for overloads too: when
each overload of `over(int x)` and `over(string s)` is decorated with a
wrapper declared `func(int x): int`, `obj.over("z")` selects the string
overload and then raises the wrapper's
`TypeError: <closure> expects int for parameter 'x', got string`. Direct
calls, method values, `reflect.method`, static methods and imported
functions all behave the same way.

## @memoize

`@memoize` caches a top-level function's result by its arguments: the body runs
once per distinct argument tuple, and later calls with the same arguments return
the stored result. Recursion through the function's own name is memoized too, so
naive recursive definitions become efficient.

```gb
@memoize
func fib(int n): int {
    if (n < 2) {
        return n;
    }
    return fib(n - 1) + fib(n - 2);  # each fib(n) body runs once
}
```

The cache key is the canonical form of the arguments (the same value identity
used by dict keys), so equal values share a cache entry. The cache is unbounded
and lives for the life of the process, so `@memoize` is intended for pure
functions over a bounded input domain. Applying `@memoize` to a method, an
`async` function, a generator, or a `void` function is a compile-time error.
