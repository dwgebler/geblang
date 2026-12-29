# Functions

A function gives a name to a piece of work, so that you can run it from many
places with different input. This chapter covers writing functions and calling
them. Storing a function in a variable, or passing one to another function, is
in [Closures and callables](05a-closures-callables.md).

| You want to | See |
|---|---|
| Write a function | [Your first function](#your-first-function) |
| Make an argument optional, or pass it by name | [Defaults and named arguments](#defaults-and-named-arguments) |
| Return more than one value | [Multiple return values](#multiple-return-values) |
| Accept any number of arguments | [Variadic parameters](#variadic-parameters-and-spread) |
| Pass a list or dict as separate arguments | [Spread](#list-spread-to-positional-arguments) |
| Know whether a function can change your list | [How arguments are passed](#how-arguments-are-passed) |
| Promise not to change an argument | [`const` parameters](#const-parameters) |
| Keep a helper inside the function that uses it | [Nested functions](#nested-functions) |
| Give one name to versions for different types | [Function overloading](#function-overloading) |

## Your first function

A function lists its parameters with their types, and the type it returns after
a colon:

<!-- doctest:run -->
```gb
import io;

func add(int a, int b): int {
    return a + b;
}

io.println(add(2, 3));
```

```text
5
```

A function that returns nothing is declared `: void`.

You can leave the return type out. That is handy for a short local helper, but
[the result is then not checked](03b-unions-casts.md#runtime-return-checks)
where you return it. Write the type on exported functions and public methods,
where it also documents the module:

```gb
export func loadUser(string id): ?User {
    return repository.find(id);
}
```

Functions at the top level of a file can be called from anywhere in it, also
from code above them.

## Defaults and named arguments

Give a parameter a default value, and callers may leave it out. Put
parameters with defaults last. If one comes earlier, callers can skip it only by
naming the arguments after it:

<!-- doctest:run -->
```gb
import io;

func connect(string host, int port = 80, bool tls = true): string {
    return "${host}:${port} tls=${tls}";
}

io.println(connect("example.com"));                # both defaults
io.println(connect("example.com", 443));           # by position
io.println(connect("example.com", tls: false));    # by name, port stays 80
io.println(connect(host: "example.com", 443));     # 443 goes to port
```

```text
example.com:80 tls=true
example.com:443 tls=true
example.com:80 tls=false
example.com:443 tls=true
```

Any parameter can be passed by name, using the name in the function's
declaration. This lets you skip an optional one, and makes a call such as
`connect(host: "example.com", port: 443, tls: false)` explain itself.

**Mixing the two.** Positional and named arguments may come in either order. A
positional argument fills the next parameter that nothing has claimed yet, as in
the last call above. Arguments are evaluated in the order you write them,
whatever the order of the parameters.

**Misspelled names** are an error, reported by `geblang check` for your own
functions and for library functions alike:

```gb
connect("example.com", tsl: false);   # error: no parameter "tsl"
json.stringify(value, indent: 2);     # error: stringify has no parameter indent
```

### Default values

A default is evaluated again at each call that needs it. A list or dict as a
default is therefore a new one every time, and nothing is left over from the
previous call:

<!-- doctest:run -->
```gb
import io;

func collect(list<int> xs = []): list<int> {
    xs.append(1);
    return xs;
}

io.println(collect());
io.println(collect());
```

```text
[1]
[1]
```

A default can be any expression. It runs inside the function, so it can use the
parameters before it, variables that a closure captured, and `this` in a method:

<!-- doctest:run -->
```gb
import io;

int base = 10;

func window(int start, int end = start + base): string {
    return "${start}..${end}";
}

io.println(window(5));
io.println(window(5, 7));
```

```text
5..15
5..7
```

A parameter declared later is not available yet, so its name means whatever it
means outside the parameter list. The value is checked against the parameter's
type like an argument, and an error raised by a default is reported from the
called function.

### Calls to other modules

Functions and constructors from another source module are checked in the same
way, whether you call them through the module (`shapes.make(size: 2)`), through
an alias (`s.Box(size: 2)`) or by a name imported with `from`. `geblang check`
rejects a call with named arguments, and the program does not start, when no
overload takes those names or the types do not fit:
`no matching overload for shapes.make: got (sise: int)`. If there is only one
signature and the arguments match its parameters, the error names the parameter,
as for a local function:
`shapes.make expects int for parameter 'size', got string`.

Some things are checked only when the call runs:

- the type of an argument typed `any` (its name is still checked before);
- calls to a decorated imported function;
- calls to an imported class that has no constructor of its own but extends a
  parent.

A parameter typed with a class or interface of the other module is checked
before running if the calling file can name that type, through `import shapes`
or a `from` import.

### Built-in methods and native functions

Methods on strings, numbers, lists, dicts, sets, bytes and ranges take named
arguments too. So do the functions of built-in modules, and the methods of their
classes, such as `db.Connection`. Use the parameter names in the reference
tables and in the editor's hover text:

```gb
import datetime;

"7".padStart(pad: "0", width: 3);                  # "007"
[1, 2, 3].reduce(initial: 10, combine: (int a, int b) => a + b);
(1.0f).isCloseTo(1.1f, absTol: 0.2);               # relTol keeps its default
datetime.make(2024, 1, 2, second: 5);              # hour and minute default to 0
```

An optional parameter that you skip gets its documented default. If it has no
fixed default, you get a missing-argument error. Names cost nothing at run time
when the type of the object is known before the program runs. On an `any` value,
they are matched when the call runs.

## Multiple return values

Separate values with commas to return several, and unpack them the same way:

<!-- doctest:run -->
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
    return lo, hi;
}

let lo, hi = minMax([3, 1, 4, 1, 5]);
io.println("${lo} ${hi}");

let a, b = 1, 2;
a, b = b, a;             # swap
io.println("${a} ${b}");
```

```text
1 5
2 1
```

The values travel as a list, so declare a list type: `list<int>` here, or
`list<any>` for mixed types.

`let a, b = ...` is short for `let [a, b] = ...` (see
[Destructuring](04-control-flow.md#destructuring)). If there are more values
than names, you get the first ones. If there are too few, it is a runtime error.

## Variadic parameters and spread

Put `...` before the last parameter to accept any number of arguments. Inside
the function they are an ordinary list, so list methods work on it:

<!-- doctest:run -->
```gb
import io;

func sum(int ... values): int {
    int total = 0;
    for (v in values) {
        total += v;
    }
    return total;
}

io.println(sum(1, 2, 3));
io.println(sum());
```

```text
6
0
```

Parameters with defaults may come before it, and use their defaults if the call
does not reach them:

<!-- doctest:run -->
```gb
import io;

func tag(string base, string sep = "-", string ... parts): string {
    if (parts.isEmpty()) {
        return base;
    }
    return base + sep + parts.join(sep);
}

io.println(tag("x"));
io.println(tag("x", "+", "y", "z"));
io.println(tag("x", sep: "*"));
```

```text
x
x+y+z
x
```

In a call, `...` does the reverse. It **spreads** a collection into separate
arguments: a list by position, a dict by name. It works for functions, lambdas,
instance and static methods, and constructors. Whether the value is a list or a
dict is decided when the call runs.

### List spread to positional arguments

```gb
let nums = [1, 2, 3];
sum(...nums);                                 # 6
connect(...["example.com", 443, false]);      # host, port, tls
```

Other arguments may come before or after a spread, and there may be more than
one. Named arguments go to their parameters, and the rest fill what is left, in
the order you write them:

```gb
connect("example.com", ...[443, false]);
connect("example.com", ...[443], false);      # host, port, tls
connect(tls: false, ...["example.com", 443]); # host and port by position
```

### Dict spread to named arguments

Each key of the dict goes to the parameter of that name. This is useful for
options that you build up or read from a file:

<!-- doctest:run -->
```gb
import io;

func connect(string host, int port = 80, bool tls = true): string {
    return "${host}:${port} tls=${tls}";
}

let opts = {"port": 443, "tls": true, "loggedAt": 1717000000};
io.println(connect("example.com", ...opts));    # loggedAt is ignored

try {
    connect("example.com", ...opts, tls: false);
} catch (RuntimeError e) {
    io.println(e.message);
}
io.println(connect("example.com", ...opts.merge({"tls": false})));

try {
    connect(...{"port": 443});
} catch (RuntimeError e) {
    io.println(e.message);
}
```

```text
example.com:443 tls=true
connect parameter tls passed more than once
example.com:443 tls=false
connect missing argument host
```

- **Extra keys are ignored without an error**, so a dict may hold more than the
  function needs. This holds for overloaded functions, methods, static and enum
  methods, constructors and `parent` calls too, wherever they are declared. An
  argument that you name in the call itself must still exist.
- **You cannot override a key in the call.** The dict and a named argument for
  the same parameter are an error. Change the dict instead, as with `merge`
  above.
- **A required parameter that is missing** from the dict is an error.
- **With overloads**, if several fit, the one that ignores the fewest keys is
  chosen. If two are equal in that, the call is ambiguous.

### Limits of spread

**Built-in functions and methods take a list spread only.** This covers the
functions of native modules and the methods of strings, numbers, lists, dicts,
sets, bytes, ranges, enum variant constructors and native objects. It also
covers the built-in methods of errors, including on a class that extends a
built-in error. A dict spread raises `spread argument must be a list`, whether
you call the method directly, through a method value such as `xs.push`, or in a
`defer`. A direct call also cannot mix a spread with named arguments. Methods
that you declare on an enum of your own do take a dict.

```gb
[0].push(...[3]);                             # [0, 3]
[0].push(...{"value": 3});                    # error: spread argument must be a list
"7".padStart(...[3], pad: "0");               # error: named arguments with a spread
```

**Checking the variadic part.** For a function or method that it can find,
`geblang check` tests each extra argument, a variadic argument passed by name,
and a list spread that falls completely within the variadic part. A spread of a
`list<any>`, or one that also fills other parameters, is checked at run time.

```gb
sum(1, "2");                                  # error: sum expects int for parameter 'values', got string
let words = ["a"];
sum(...words);                                # the same error, reported by check
```

## How arguments are passed

A function receives the same value that the caller holds, not a copy. (This is
**call by sharing**, as in Python, Java, JavaScript and Ruby.) So a change made
inside a list, dict or object is visible to the caller, but giving the parameter
a new value is not:

<!-- doctest:run -->
```gb
import io;

func addOne(list<int> xs): void {
    xs.push(1);       # changes the caller's list
    xs = [99];        # only this name now means another list
}

let nums = [1, 2, 3];
addOne(nums);
io.println(nums);
```

```text
[1, 2, 3, 1]
```

- **These change the caller's value:** `list.push(x)`, `list.append(x)`,
  `list.set(i, x)`, `dict.set(k, v)` and `obj.field = x`. `push` and `append`
  return the same list, so chained calls keep changing it.
- **These give you a new list** and leave the original alone: `list.sorted()`,
  `list.reversed()` and `list.copy()`.
- **Numbers, booleans and strings** (`int`, `decimal`, `float`, `bool`,
  `string`) cannot be changed in place, so the question does not arise.

To let a function work on data of its own, pass `x.copy()`, or `clone.deep(x)`
if nested values must be independent too. To make sure that nobody can change
your data, freeze it with `freeze.shallow` or `freeze.deep`. Both modules are in
[Utilities](stdlib/20-utilities.md).

## `const` parameters

Write `const` before a parameter to promise that the function only reads it. The
function receives a frozen copy, so an attempt to change it raises
`ImmutableError`, and the caller's value stays as it was:

<!-- doctest:run -->
```gb
import io;

func sum(const list<int> xs): int {
    int total = 0;
    for (x in xs) {
        total = total + x;
    }
    return total;
}

func broken(const list<int> xs): void {
    xs.append(0);
}

let nums = [1, 2, 3];
io.println(sum(nums));
try {
    broken(nums);
} catch (ImmutableError e) {
    io.println(e.message);
}
io.println(nums);
```

```text
6
cannot modify frozen list
[1, 2, 3]
```

`const` is shallow. It protects the list or object itself, not the values nested
in it. To protect those as well, pass `freeze.deep(x)`. Apart from being
read-only, the copy is the same as the original: a `const` error can still be
thrown, and a generic object keeps its type arguments.

## Nested functions

A function declared inside another one is a private helper. It can use the
variables of the function around it, and nothing outside can call it:

<!-- doctest:run -->
```gb
import io;

func parity(int n): string {
    func even(int k): bool {
        return k == 0 ? true : odd(k - 1);
    }
    func odd(int k): bool {
        return k == 0 ? false : even(k - 1);
    }
    return even(n) ? "even" : "odd";
}

io.println(parity(7));
```

```text
odd
```

The same goes for a function declared in a method, a closure, or a top-level
block (`if`, `else`, `for`, `while`, `try`, `catch`, `finally`, or a module's
`init` block): it belongs to that block.

**What can call it, and when:**

- Functions and closures in the same block can call each other in any order, as
  `even` and `odd` do.
- The block's own code can use the function only after its declaration. Earlier
  is a compile error, `"name" is used before its declaration`, even if an outer
  function has the same name.
- The function exists once execution reaches its declaration. If another
  function or closure calls it before that, the call raises
  `RuntimeError: "name" is not declared`.

**Variables.** A nested function captures the variables declared before it, like
any [closure](05a-closures-callables.md#anonymous-functions-and-closures).
Variables must still be declared before they are used. Each pass through a loop
declares its nested functions again, so a function you save from one pass keeps
the variables and the neighbouring functions of that pass.

**Names.** Inside its block, a nested function hides a top-level or imported
function of the same name, and calls follow the nested one's signature. You
cannot assign to its name: `f = func...;` is a compile error,
`cannot assign to constant "f"`, even in a branch that never runs. A variable of
the same name in an inner block can be assigned.

## Function overloading

Several functions may share a name if their parameters differ in number or type.
Each is called an **overload**, and the arguments decide which one runs:

<!-- doctest:run -->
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

io.println(describe("hello"));
io.println(describe(42));
io.println(describe(true));
```

```text
string: hello
int: 42
bool: true
```

### When no overload fits, or several do

A call must match exactly one overload, by the number of arguments and their
types. If none matches, or more than one does, the call is rejected. When the
argument types are visible in the source, `geblang check` and `geblang run` report a
call that matches nothing before the program starts. They also report one that
matches several if its result goes to a declared type, as in
`string s = describe(x);`. Otherwise, more than one match is an error when the call
runs. For a value that arrives through `any`, the overload is chosen at run time by
the actual value, and the error is raised there. The message names the function and,
where it can, the types that did not match.

**Overlapping overloads are ambiguous.** `any` matches everything, so with
`describe(string)` and `describe(any)`, the call `describe("hello")` matches
both and raises "ambiguous overload". The same happens with an overload for a
class and one for an interface it implements, or one for its parent, also when
they come from another module. A cast does not help, because it leaves the value
as it is. Give one overload another name, or drop the `any` one.

**Methods** also consider the overloads that a class inherits and does not
override. If matching ones are declared on different classes, the one from the
most-derived class runs, instead of an error.

**Named arguments** can choose. A named argument always goes to the parameter it
names, so an overload without that parameter is out, even if the values in order
would fit it better:

<!-- doctest:run -->
```gb
import io;

func area(decimal w, decimal h): decimal {
    return w * h;
}

func area(decimal radius): decimal {
    return 3.14159 * radius * radius;
}

func span(float length, int start): string {
    return "start and length";
}

func span(int end, int length): string {
    return "end and length";
}

io.println(area(radius: 5.0));
io.println(span(length: 3, start: 1));
io.println(span(3, 1));
```

```text
78.53975
start and length
end and length
```

This holds for every kind of call: functions, methods, static methods, `parent`
calls, constructors, function and method values, and names from a dict spread.

**Type arguments** break a tie between [generic](03a-generics.md) overloads, and
the one that runs is checked against them: `label<string>(1, v)` raises
`TypeError` for the `1`, whichever overload `v` selects. This holds for
functions, methods, static methods, `parent` calls and function values, imported
ones included, with positional, named and spread arguments. Methods of an enum
ignore type arguments.

### Overloads that differ by return type

Overloads may even take the same arguments and return different types. The type
that you ask for then decides:

```gb
func load(string id): User {
    return findUser(id);
}

func load(string id): Order {
    return findOrder(id);
}

User user = load("u-123");      # runs the User overload
Order order = load("o-123");    # runs the Order overload
# load("x");                    # ambiguous: nothing says which type is wanted
```

The **expected type** comes from a typed variable, a typed argument or a
declared return type. A cast on the result does not count: `load("x") as Order`
applies after the call, so assign to a typed variable first.

For every call to a function, by name or through a value, the choice is made in
this order:

1. An overload that takes the arguments as they are and may return the expected
   type runs before one that has to convert an `int`, literal or not, to `float`
   or `decimal`.
2. Among overloads that take the arguments equally well, the one whose return
   type is closest to the expected type runs. If they are equally close, such as
   two that return different subclasses of it, the call is ambiguous.

"May return the expected type" means that the overload is declared to return:

- that type, with or without `?`, which is the closest match;
- a subclass or an implementation of it;
- an `int` where a `float` or `decimal` is expected, a collection where an
  `iterable` is expected, or an object with `__invoke` where a `callable` is;
- `any`, which is the least close.

<!-- doctest:run -->
```gb
import io;

func find(int id): any {
    return 5;
}

func find(float id): int {
    return 1;
}

int id = 7;
int byInt = find(id);               # takes the int as it is
int byFloat = find(id as float);    # pass a float to run the other one
io.println([byInt, byFloat]);
```

```text
[5, 1]
```

With `find(int): string` instead, `int found = find(id);` runs the `float`
overload, because a `string` does not fit.

**Next to a spread.** An argument beside a spread has the type of its parameter
as its expected type, as `load("u-1")` does in `show(load("u-1"), ...rest)`. A
positional argument after a spread has none, because the spread decides which
parameter it reaches. Pass it by name instead.

**Methods** can be overloaded in the same way, but the expected type counts at
other times. See [Overloads that differ by return
type](06-classes-interfaces.md#overloads-that-differ-by-return-type) in the
classes chapter.

### Overloaded functions as values

An overloaded function that you store or pass on keeps all of its overloads.
Each call through the value chooses one, exactly as a direct call would:

<!-- doctest:run -->
```gb
import io;

func scale(int x): int {
    return x * 2;
}

func scale(int x, int y): int {
    return x + y;
}

func apply(any f, int v): int {
    return f(v);
}

io.println(apply(scale, 5));
```

```text
10
```

The choice uses the arguments given at run time: how many there are, their exact
types, defaults, variadics, unions and nullable types, class and interface
parameters, and the expected type. `callable f = load; User user = f("u-123");`
runs the overload that returns `User`. A built-in method that calls your
function, such as `list.map(load)`, expects no type, so overloads that differ
only by return type are ambiguous there.
