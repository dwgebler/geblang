# Closures and callables

<!-- docsite:split-from 05-functions-callables.md -->

In Geblang a function is a value, like a number or a string. You can keep one in
a variable, pass it to another function, or return it. That lets you hand over a
piece of behaviour: what to do with each item of a list, what to run when a
button is clicked, how to sort.

| You want to | See |
|---|---|
| Write a function without a name | [Anonymous functions and closures](#anonymous-functions-and-closures) |
| Write a very short one, for `map` or `filter` | [Arrow functions](#arrow-functions) |
| Say what kind of function you accept | [Typed callables](#typed-callables) |
| Pass a method of an object | [Methods as values](#methods-as-values) |
| Fix some arguments now and give the rest later | [Partial application](#partial-application) |
| Send a value through a series of functions | [Pipe operator](#pipe-operator) |

A named function is used as a value by writing its name without parentheses:

<!-- doctest:run -->
```gb
import io;

func shout(string s): string {
    return s.upper() + "!";
}

io.println(["hi", "bye"].map(shout));
```

```text
["HI!", "BYE!"]
```

## Anonymous functions and closures

Leave out the name, and you have a **function literal**: a function written
where it is needed. It can use the variables around it. A function that does so
is called a **closure**, and it keeps those variables alive after the code
around it has finished:

<!-- doctest:run -->
```gb
import io;

func makeCounter(): callable {
    int n = 0;
    return func(): int {
        n++;
        return n;
    };
}

let next = makeCounter();
io.println(next());
io.println(next());
io.println(makeCounter()());     # a new counter has its own n
```

```text
1
2
1
```

A closure captures variables by reference: it uses the variable itself, not a
copy of its value. A change made inside the closure is still there at the next
call.

Closures suit callbacks, collection helpers, middleware, decorators, and other
small pieces of behaviour that do not need a class.

**Calling itself.** A closure can call itself through the variable it is
assigned to, inside a function as well as at the top level:

<!-- doctest:run -->
```gb
import io;

func factorial(int n): int {
    let fact = func(int k): int { return k <= 1 ? 1 : k * fact(k - 1); };
    return fact(n);
}

io.println(factorial(5));
```

```text
120
```

The rest of the initializer still reads any outer variable of the same name.

**Without a return type**, a function literal returns whatever its `return`
statements give, unchecked, and `null` if it ends without one. Like [any
function without a return type](03b-unions-casts.md#runtime-return-checks), its
result may be passed to a typed parameter, which checks the value at run time.

## Arrow functions

An arrow function is a shorter way to write a function literal. After `=>` comes
one expression, whose value is returned, or a block. Everything above about
closures applies to arrows too:

<!-- doctest:run -->
```gb
import io;

let double = (int n) => n * 2;
let greeting = () => "hello";
let later = async (int n) => n + 1;
let label = (string name, int age) => {
    let group = age >= 18 ? "adult" : "minor";
    return "${name}: ${group}";
};

io.println(double(21));
io.println(greeting());
io.println(await later(41));
io.println(label("Ada", 36));
```

```text
42
hello
42
Ada: adult
```

You will use them most with list methods. There you can leave out the
parameter's type, because the list already says what its elements are:

<!-- doctest:run -->
```gb
import io;

let prices = [12, 7, 30];

io.println(prices.map((p) => p * 2));
io.println(prices.filter((p) => p > 10));
io.println(prices.sorted((a, b) => b - a));
io.println(prices.reduce((sum, p) => sum + p, 0));
```

```text
[24, 14, 60]
[12, 30]
[30, 12, 7]
49
```

**What an arrow cannot have:** default values, variadic parameters, or a written
return type. The returned value is not checked. Use `func(...)` when you need
those.

### When you can leave out the type

A parameter without a type is allowed only where Geblang can fill the type in.
Anywhere else it is an error before the program runs:

```gb
let f = (x) => x * 2;   # error: arrow parameter x needs a type here; write (Type x) => ...
let g = (int x) => x * 2;
```

There are two such places. In both, the type is filled in before the program
runs and is then checked, statically and at run time, exactly as if you had
written it.

**1. A callback method of a list whose element type is known**, such as `map`,
`filter`, `find`, `any`, `all`, `sortBy`, `groupBy`, `sumBy` or `flatMap`. The
parameter takes the element type, including one such as `dict<string, any>` or
`int | string`. A few methods pass two values:

| Method | The arrow receives |
|---|---|
| `sort`, `sorted` | two elements |
| `zipWith` | one element of each list |
| `reduce`, `scan` | the running result, typed from the initial value, and an element |

The arrow and the other argument may be passed by name, in either order:
`prices.reduce(initial: 0, combine: (sum, p) => sum + p)`.

The element type is known for:

- a variable declared with a type, or initialised from a literal;
- a class field;
- the result of a string or list method, also in a chain such as
  `xs.filter((n) => n > 1).map((n) => n * 2)`;
- the result of a method of a class in the same module, or a field of an
  instance of one, with the instance's type arguments filled in:

<!-- doctest:run -->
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
io.println(shelf.add("a").items.map((s) => s.upper()));
```

```text
["A"]
```

It is not known for, among others, the result of `json.parseAs`, a class
imported from another module, or a generic class written without its type
arguments (`Shelf raw = ...`). Write the type there: `(Order o) => o.total`. In
the REPL, a variable keeps the type it got on an earlier line, so after
`let xs = [1, 2, 3];` you can write `xs.map((x) => x * 2)`.

**2. A place declared with a [signature type](#typed-callables)**, such as
`func(int x): bool`:

- an argument to a function, method or constructor;
- a variable or field declared with that type, at its declaration or later;
- a parameter's default value;
- a `return` from a function that returns that type;
- a value stored with `push`, `insert`, `set`, `add` or an index into a
  collection of that type, or an element of a collection literal in such a
  place.

<!-- doctest:run -->
```gb
import io;

func apply(int n, func(int x): int f): int {
    return f(n);
}

func(string s): string shout = (s) => s.upper();
list<func(int x): bool> checks = [(x) => x > 0];
checks.push((x) => x % 2 == 0);

io.println(apply(4, (x) => x * x));
io.println(shout("hi"));
io.println(checks.map((c) => c(6)));
```

```text
16
HI
[true, true]
```

The place must be declared in the same module. Write the parameter types in an
arrow that you pass to a function of another module, or store in a field of a
class imported from one. You also need them for an arrow stored as `any` or
plain `func`, or in a variable declared without a type.

### Checking callbacks

Callbacks with written types are checked before the program runs as well, when
their signature and the list's element type are known. A callback with the wrong
number of parameters, parameters of the wrong type, or a test that does not
return `bool` is rejected. So is a call with its arguments the wrong way round:
`values.reduce(0, combine)` is an error, because the callback comes first. A
callback that arrives through `any` is checked at run time.

## Typed callables

A parameter of type `func` accepts any function, so a wrong one fails only when
it is called. A **signature type** says what the function must take and return:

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

`func(int x, string sep): bool` takes an `int` and a `string` and returns a
`bool`. The parameter names are optional and only explain the type to a reader,
so `func(int, string): bool` is the same type. `function` and `callable` may be
written instead of `func`. Without `: T`, the return is not checked.

You can use a signature type anywhere a type goes: a parameter, return, variable
or field, inside another type as in `list<func(int): bool>`, and nullable, as in
`?func(int): int`:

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

### Which functions fit

A function fits when it can be called with those arguments and its result is
what the signature promises:

- **Number of parameters.** It must be the same. Extra ones at the end are
  allowed if they have defaults or are variadic, so
  `func pad(int n, int width = 3)` fits `func(int): int`.
- **Parameter types.** Each must accept what the signature passes. A function
  that takes `any` fits `func(int): void`, and a parameter without a type
  accepts anything. An `int` converts to a `decimal` or `float` parameter as in
  a call, so `func(decimal d)` fits `func(int): void`. A `float | decimal`
  parameter does not fit, and element types never convert (`list<decimal>`
  against `list<int>`).
- **Return type.** It must fit the signature's. `void` in the signature means
  that the result is ignored, so any return fits. A function with no declared
  return fits any. Returns do not convert: a function declared to return `int`
  does not fit `func(): decimal`.

This works for named functions, function literals, arrows, bound methods,
library functions and native built-ins. It also works for objects whose class,
or a parent class, defines `__invoke` (see [Special
methods](06c-special-methods.md)). A native built-in without declared parameter
types is checked on its number of arguments only.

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

io.println(apply(2, Scale(10)));          # the object itself
io.println(apply(2, Scale(10).shift));    # one of its methods
io.println(apply(2, pad));
io.println(apply(-2, math.abs));
```

```text
20
12
5
2
```

### When a signature is checked

The check runs once, when the function is passed, assigned, stored or returned,
not at every call. A mismatch that can be seen in the source is reported by
`geblang check` and before the program runs. A value that arrives through `any`
or plain `func` is checked at run time and raises `TypeError`. The message shows
the signature of the function you passed:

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

`instanceof` and `as` use the same rule: `f instanceof func(int): int`.

Error messages, reflection and editor hovers always show a signature in one
form, spelled `func` and without parameter names: `func(int, string): bool`.
`typeof` gives only the kind, `"func"`.

### Signatures with type parameters

In a [generic function](03a-generics.md#your-first-generic-function), a
signature can use the type parameters. They are worked out from the other
arguments, and an arrow without types gets the result:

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

To make a function type one member of a union, write `(func(int): int) | string`
or use an alias. Without the parentheses the `|` belongs to the return type. See
[Grouping with parentheses](03b-unions-casts.md#grouping-with-parentheses).

## Methods as values

Name a method without calling it, and you get a function that is tied to its
object. This works for methods of your classes, and for the built-in methods of
strings, numbers, lists, dicts, sets and bytes:

<!-- doctest:run -->
```gb
import io;

list<int> ids = [4, 8, 15];
let position = ids.indexOf;
io.println(position(8));

ids.push(16);
io.println(position(16));                     # the list itself, not a copy

let shout = "hello".upper;
io.println(shout());

let replace = "aaa".replace;
io.println(replace(from: "a", to: "b"));

io.println([[1], [8]].map([1, 8].indexOf));
```

```text
1
3
HELLO
bbb
[-1, -1]
```

The function refers to the object, so it sees later changes to it. It accepts
named arguments by the method's parameter names. You can store it, pass it to
another module or run it in a task, like any function.

`length` is the exception. `xs.length` without parentheses is a property, and
gives the length.

## Partial application

Sometimes a function takes more arguments than the place you want to use it
supplies. Put `_` where an argument is still missing. The call then does not
run. It gives you a new function that waits for the missing ones:

<!-- doctest:run -->
```gb
import io;

func add(int a, int b): int {
    return a + b;
}

let add10 = add(_, 10);          # a function of one argument
io.println(add10(3));
io.println([1, 2, 3].map(add10));

func wrap(string a, string b, string c): string {
    return a + b + c;
}

let join = wrap(_, "-", _);      # filled from left to right
io.println(join("L", "R"));

let around = wrap(a: "[", b: _, c: "]");
io.println(around("x"));
```

```text
13
[11, 12, 13]
L-R
[x]
```

The `_`, called a **hole**, may stand in any position, more than once, and as
the value of a named argument. This works for functions, methods, static
methods, constructors, built-ins, module functions, callable values, and objects
with `__invoke`.

**When things happen.** The arguments you do give are evaluated once, when you
write the partial call. The function or method itself is looked up when you call
the result. If it is overloaded, the overload is chosen then, from the full list
of arguments. That includes overloads with the same number of parameters that
differ only in type.

**What counts as a hole.** `_` must be the whole argument. Inside a larger
expression (`_ + 1`) it is an ordinary name. A hole cannot be used in the same
call as a spread (`...`).

To fix only the first arguments, you can also use `functools.partial`. See
[functools](stdlib/20-utilities.md#functools---functional-composition).

## Pipe operator

Nested calls are read from the inside out: `add(double(5), 1)`. The pipe lets
you write the steps in the order they happen. `x |> f(...)` calls `f` with `x`
as its first argument, so it means `f(x, ...)`:

<!-- doctest:run -->
```gb
import io;

func double(int x): int {
    return x * 2;
}

func add(int a, int b): int {
    return a + b;
}

io.println(5 |> double);                 # double(5)
io.println(5 |> double());               # the same
io.println(5 |> add(3));                 # add(5, 3)
io.println(5 |> double() |> add(1));     # add(double(5), 1)
```

```text
10
10
8
11
```

The right-hand side can be a name, a function in a module, a function call, or a
static method call. The piped value goes in front of any arguments already
there:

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

Anything else on the right, as in `x |> 42`, is an error before the program
runs.

**Precedence.** The pipe binds more loosely than everything except assignment,
so each side can be a full expression. Chains run from left to right:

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
