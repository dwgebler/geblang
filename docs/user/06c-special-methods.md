# Special methods

<!-- docsite:split-from 05-functions-callables.md -->
<!-- docsite:split-from 06-classes-interfaces.md -->

<a id="magic-methods"></a>

Your own objects can behave like built-in values: print nicely, add with `+`, be
looped over, or be called like a function. You get this by writing an ordinary
method with a reserved name, which starts with two underscores. Geblang calls it
when your code uses the matching syntax.

| So that you can write | Define | Section |
|---|---|---|
| `"${x}"`, `x as string`, `x as int` | `__string`, `__int` and others | [Cast overloading](#cast-overloading) |
| `a + b`, `a == b`, `a < b` | `__add`, `__eq`, `__lt` and others | [Operator overloading](#operator-overloading) |
| `x(...)` | `__invoke` | [Callable objects](#callable-objects) |
| `x[key]`, `key in x` | `__index`, `__setIndex`, `__contains` | [Subscript access](#subscript-access---index---setindex) |
| `for (item in x)` | `__iter`, `__done`, `__next` | [Iterator protocol](#iterator-protocol---iter---done---next) |
| `with (x) { ... }` | `__enter`, `__exit` | [Context managers](#context-managers-with---enter---exit) |
| `json.stringify(x)`, `json.parseAs(text, X)` | `__serialize`, `__deserialize` | [Serialisation](#serialisation---serialize-and---deserialize) |
| `x.anyName`, `x.anyName(...)` | `__get`, `__set`, `__call` | [Dynamic access](#dynamic-access-and-method-dispatch) |
| `clone.deep(x)` | `__clone` | [Copy hook](#copy-hook---clone) |
| `del x;`, and cleanup at exit | `~ClassName` | [Destructors](#destructors) |

Define only the ones that match what the class is for. Someone reading `a + b`
should be able to guess what it does.

## Cast overloading

Without help, an instance prints as `<ClassName>`. Define `__string` to choose
the text. String interpolation, `io.println` and `io.print` use it, and so does
an `as string` cast. Similar methods answer casts to other types:

<!-- doctest:run -->
```gb
import io;

class Money {
    int cents;

    func Money(int cents) {
        this.cents = cents;
    }

    func __string(): string {
        return "$" + ((this.cents / 100).format(2));
    }

    func __int(): int {
        return this.cents;
    }
}

let m = Money(550);
io.println(m);
io.println("paid ${m}");
io.println(m as int);
```

```text
$5.50
paid $5.50
550
```

| Method | Answers |
|---|---|
| `__string(): string` | `as string` and printing |
| `__int(): int` | `as int` |
| `__float(): float` | `as float` |
| `__decimal(): decimal` | `as decimal` |
| `__bool(): bool` | `as bool` |
| `__bytes(): bytes` | `as bytes` |

Each must declare the return type shown. A different one is rejected before the
program runs, and the value it actually returns is checked at run time. A cast
to a type you have not covered does what it would for any object, which is an
error when no conversion exists.

**Enums** can declare these methods or inherit them from an interface default,
with the same rule for the return type. `Mode.On as int` calls `__int`, and
`__string` is used in casts, interpolation, `io.println` and `io.print`. Without
one, a variant keeps its default text (`Mode.On`) and other casts are errors.

## Operator overloading

Give a class the operators that make sense for it. Money can be added and
compared:

<!-- doctest:run -->
```gb
import io;

class Money {
    int cents;

    func Money(int cents) {
        this.cents = cents;
    }

    func __add(Money other): Money {
        return Money(this.cents + other.cents);
    }

    func __eq(Money other): bool {
        return this.cents == other.cents;
    }

    func __lt(Money other): bool {
        return this.cents < other.cents;
    }
}

let total = Money(500) + Money(250);
io.println(total == Money(750));
io.println(total >= Money(800));
io.println([Money(9), Money(2)].sorted()[0].cents);
```

```text
true
false
2
```

| Operators | Methods |
|---|---|
| `==`, `!=` | `__eq(other)` |
| `<`, `<=`, `>`, `>=` | `__lt`, `__lte`, `__gt`, `__gte` |
| `+`, `-`, `*`, `/`, `//`, `%`, `**` | `__add`, `__sub`, `__mul`, `__div`, `__intdiv`, `__mod`, `__pow` |
| `&`, `\|`, `^`, `<<`, `>>` | `__bitand`, `__bitor`, `__bitxor`, `__lshift`, `__rshift` |
| `!x`, `-x`, `~x` | `__not`, `__neg`, `__bitnot` |

Return what people expect from the operator. Equality and ordering methods must
return `bool`, and arithmetic usually returns the same kind of object.

These methods have no effect on enums: variants keep their built-in equality and
have no order.

### Ordering

One ordering method is enough for all four comparisons. `a > b` becomes
`b.__lt(a)`, `a < b` becomes `b.__gt(a)`, and `a <= b` and `a >= b` become the
opposite of the strict comparison. A method you define is always used before a
derived one.

Defining `__lt` or `__gt` also lets instances be sorted and ranked by `sort()`,
`sorted()`, `sortBy`, `minBy`, `maxBy`, `topK`, `bottomK`, `topBy`,
`binarySearch`, `lowerBound`, `upperBound` and `collections.sort`.

### Equality

Without `__eq`, two instances are equal when they are of the same class and all
their fields are equal. `__eq` is never called for `== null` and `!= null`,
which compare with null directly.

- **Inside collections** the same rule applies, so
  `[Money(500)] == [Money(500)]` is `true`. Two lists, dicts or sets are equal
  when their elements are equal, not only when they hold the same objects.
- **The same class** means the same declaration. A `Money` from one module never
  equals a `Money` declared in another, even with equal fields. One class
  reached through an alias or a `from` import is still one class.
- **Objects that contain themselves** compare without looping forever. An object
  equals itself, and two such structures are equal when they have the same shape
  and field values. A class with `__eq` is still asked, even when an object is
  compared with itself.

<!-- doctest:run -->
```gb
import io;

class Node {
    string name;
    ?Node next = null;
    func Node(string name) {
        this.name = name;
    }
}

func ring(): Node {
    let first = Node("a");
    first.next = Node("b");
    first.next.next = first;
    return first;
}

io.println(ring() == ring());
```

```text
true
```

<a id="callable-objects-1"></a>

## Callable objects

A function that needs settings can be an object: the constructor takes the
settings, and `__invoke` makes the object callable. This suits middleware,
guards, predicates, command handlers and interchangeable strategies:

<!-- doctest:run -->
```gb
import io;

class Prefixer {
    string prefix;

    func Prefixer(string prefix) {
        this.prefix = prefix;
    }

    func __invoke(string value): string {
        return this.prefix + value;
    }
}

func twice(callable fn, string value): string {
    return fn(fn(value));
}

let quote = Prefixer("> ");
io.println(quote("hello"));
io.println(twice(quote, "hello"));
```

```text
> hello
> > hello
```

Declare a parameter as `callable` to accept a function literal, a named or
decorated function, or an object with `__invoke`. A subclass inherits `__invoke`
and an interface can declare it, so a value typed as such a class or interface
is accepted too.

Functions answer to the same name: `fn.__invoke(2)` is `fn(2)`, with the same
named, default and spread arguments.

Calling something that is not a function, a class or an object with `__invoke`,
such as an `int`, a `null`, a field that holds a string or an imported variable,
raises a `RuntimeError` that names it: `n is not callable`. That is checked
before any argument is evaluated, so `n(record("x"))` never runs `record`.

## Subscript access (`__index`, `__setIndex`)

Square brackets work on a class that defines `__index` for reading and
`__setIndex` for writing:

<!-- doctest:run -->
```gb
import io;

class Headers {
    dict<string, string> values = {};

    func __index(string key): ?string {
        return this.values.get(key.lower());
    }

    func __setIndex(string key, string value): void {
        this.values.set(key.lower(), value);
    }

    func __contains(string key): bool {
        return this.values.hasKey(key.lower());
    }
}

let h = Headers();
h["Content-Type"] = "application/json";
io.println(h["content-type"]);
io.println(h["missing"]);
io.println("CONTENT-TYPE" in h);
```

```text
application/json
null
true
```

`__contains(key)` answers the `in` operator. A class without `__index` cannot be
used with brackets: `obj[key]` raises "not indexable".

For an object that acts as a whole dict, implement `maps.DictInterface` from the
standard library. You write `__index` and `keys`, optionally `__setIndex`, and
get `contains`, `get`, `values`, `length`, `isEmpty` and `__contains` from it.
See [maps](stdlib/20-utilities.md#maps---dict-like-objects).

## Iterator protocol (`__iter`, `__done`, `__next`)

A `for` loop can walk your object if it can answer two questions:
`__done(): bool`, are there no more values, and `__next()`, what is the next
one. `__iter()` returns the object that answers them, and gives you a place to
start again from the beginning:

<!-- doctest:run -->
```gb
import io;

class Countdown {
    int from;
    int current = 0;

    func Countdown(int from) {
        this.from = from;
    }

    func __iter(): Countdown {
        this.current = this.from;
        return this;
    }

    func __done(): bool {
        return this.current == 0;
    }

    func __next(): int {
        let value = this.current;
        this.current -= 1;
        return value;
    }
}

for (n in Countdown(3)) {
    io.println(n);
}
```

```text
3
2
1
```

The loop calls `__iter()` once at the start. Then it calls `__done()` and, while
that is `false`, `__next()`, until `__done()` returns `true`.

- `__iter()` may return any object that has `__done` and `__next`. Return a new
  one each time if loops over the same object may be nested; returning `this`,
  as above, gives them one shared position.
- Without `__iter`, the instance itself is the iterator. That suits a sequence
  that can be read only once.
- Such a class can be passed as an `iterable<T>` parameter, and used wherever
  generators, lists and dicts can be looped over.

A [generator](09b-generators.md) is often shorter than a class with these three
methods.

## Context managers (`with`, `__enter`, `__exit`)

Some work needs an ending as well as a beginning: a transaction, a lock, a
temporary setting. `with` runs `__enter()` at the start of a block and
`__exit()` when the block is left, however that happens:

<!-- doctest:run -->
```gb
import io;

class Transaction {
    string label;

    func Transaction(string label) {
        this.label = label;
    }

    func __enter(): Transaction {
        io.println("begin " + this.label);
        return this;
    }

    func __exit(): void {
        io.println("end " + this.label);
    }
}

with (tx = Transaction("write")) {
    io.println("inside " + tx.label);
}
```

```text
begin write
inside write
end write
```

- `with (name = expr) { ... }` gives `name` the result of `__enter()`, or the
  object itself when it has no `__enter`. `with (expr) { ... }` keeps no name.
- `__exit()` runs after normal completion, an exception, `return`, `break` or
  `continue`. Without one, leaving the block does nothing.
- `with` does not run the class's [destructor](#destructors), which belongs to
  the end of the object's life, not of the block. Declare both methods if you
  want both.

## Serialisation: `__serialize` and `__deserialize`

You can turn an instance into JSON, YAML or TOML, and back, with no extra code.
`json.stringify`, `yaml.stringify` and `toml.stringify` write its fields, and
`parseAs` builds an instance from text:

<!-- doctest:run -->
```gb
import io;
import json;

class Endpoint {
    string host;
    int port;
    int _attempts = 0;

    func Endpoint(string host, int port = 8080) {
        this.host = host;
        this.port = port;
    }
}

io.println(json.stringify(Endpoint("example.com", 443)));
let e = json.parseAs("{\"host\": \"example.com\"}", Endpoint);
io.println(e.port);
```

```text
{"host":"example.com","port":443}
8080
```

**Writing.** A field whose name starts with `_` is private and is left out.

**Reading.** `parseAs` calls the class's first constructor, matching keys to
parameter names exactly as declared: `userId` reads the key `userId`. When a key
is absent the parameter takes its default. A missing parameter with no default
is a runtime error, even if it is nullable. A variadic parameter takes the
elements of a list under its name, or none when the key is absent.
`yaml.parseAs`, `toml.parseAs` and `xml.parseAs` work in the same way.

To choose the format yourself, define `__serialize`, which returns any dict,
list or simple value to write instead. The static `__deserialize` does the
reverse: `parseAs` looks for it first, and calls it with the parsed value.

<!-- doctest:run -->
```gb
import io;
import json;

class Tagged {
    string kind;
    string label;

    func Tagged(string kind, string label) {
        this.kind = kind;
        this.label = label;
    }

    func __serialize(): dict {
        return {"tag": "${this.kind}:${this.label}", "v": 1};
    }

    static func __deserialize(dict d): Tagged {
        let parts = (d["tag"] as string).split(":");
        return Tagged(parts[0], parts[1]);
    }
}

let text = json.stringify(Tagged("bug", "login"));
io.println(text);
io.println(json.parseAs(text, Tagged).label);
```

```text
{"tag":"bug:login","v":1}
login
```

See [Data
formats](stdlib/07-data-formats.md#class-instances-stringify-and-parseas) for
more.

## Dynamic access and method dispatch

Records, proxies, configuration wrappers and adapters may not know their field
names in advance. `__get`, `__set` and `__call` handle names the class does not
declare:

<!-- doctest:run -->
```gb
import io;

class Bag {
    dict<string, any> values = {};

    func __get(string name): any {
        return this.values.get(name);
    }

    func __set(string name, any value): void {
        this.values[name] = value;
    }

    func __call(string name, list<any> args): any {
        return "${name} called with ${args}";
    }
}

let bag = Bag();
bag.colour = "red";
io.println(bag.colour);
io.println(bag.size);
io.println(bag.resize(3));
```

```text
red
null
resize called with [3]
```

Prefer declared fields and methods in ordinary code. They are easier to type
check and to document.

**Declared names always win.** The hooks run only for names the class does not
define. A method inherited from a parent or an interface default counts as
defined, even from another module.

**Static access** has the same hooks for undeclared static members:

| Syntax | Method |
|---|---|
| `Class.name` | `static func __getStatic(string name)` |
| `Class.name = value` | `static func __setStatic(string name, any value)` |
| `Class.name(...)` | `static func __callStatic(string name, list<any> args)` |

**The hooks belong to the class**, wherever it is used. Subclasses inherit them,
also in another module, and they apply to an imported class or instance just as
they do at home. Two classes with one name in different modules each use their
own.

### Named arguments in `__call`

`__call` and `__callStatic` come in three forms, for positional arguments, named
arguments or both. Declare any of them, as overloads:

<!-- doctest:run -->
```gb
import io;

class Finder {
    func __call(string name, list<any> args): any {
        return "${name} ${args}";
    }

    func __call(string name, dict<string, any> named): any {
        return "${name} ${named}";
    }

    func __call(string name, list<any> args, dict<string, any> named): any {
        return "${name} ${args} ${named}";
    }
}

any finder = Finder();
io.println(finder.find(1, 2));
io.println(finder.find(limit: 5));
io.println(finder.find(1, limit: 5));
```

```text
find [1, 2]
find {"limit": 5}
find [1] {"limit": 5}
```

| The call has | It goes to | If that form is missing |
|---|---|---|
| only positional arguments | `(name, args)` | `(name, args, named)` with an empty `named` |
| only named arguments, or a dict spread such as `...{"limit": 5}` | `(name, named)` | `(name, args, named)` with an empty `args` |
| both | `(name, args, named)` | an error |

- `named` holds the names in call order. The keys of a spread dict arrive sorted
  by name.
- Passing one name twice raises `RuntimeError`, for example
  `Finder.find parameter limit passed more than once`.
- Only a hook whose last parameter is declared as a `dict` type receives named
  arguments. If no form accepts them, including a hook typed
  `__call(string name, any args)`, the call raises a `RuntimeError` such as
  `Bag.find is handled by __call, which does not accept named arguments; declare __call(string name, list<any> args, dict<string, any> named) to accept them`.

## Copy hook (`__clone`)

`clone.deep(v)`, and `deepCopy()` on a list, dict or set, copy every object they
reach. Some objects need a finishing touch, such as a new id. Declare `__clone`
to run on each copy. `this` is the copy, whose fields already hold deep copies:

<!-- doctest:run -->
```gb
import io;
import clone;

class Ticket {
    int id;
    list<string> notes = [];
    static int next = 1;

    func Ticket() {
        this.id = Ticket.next;
        Ticket.next = Ticket.next + 1;
    }

    func __clone(Ticket original): void {
        this.id = Ticket.next;
        Ticket.next = Ticket.next + 1;
        this.notes.push("copied from #${original.id}");
    }
}

let t = Ticket();
let copy = clone.deep(t);
io.println("${t.id} ${copy.id} ${copy.notes} ${t.notes}");
```

```text
1 2 ["copied from #1"] []
```

Write `func __clone(): void`, or take the original as a parameter, as here.
`geblang check` reports a `__clone` that is static, returns anything but `void`,
takes another parameter, or is declared in both forms in one class.

**Refusing a copy.** Throw from `__clone`. The exception comes out of
`clone.deep` or `deepCopy()`, and the copy is discarded. Hooks that already ran
are not undone. A class that owns a file or connection should do this, or reopen
the resource. Otherwise the original and the copy each run the
[destructor](#destructors), and both close the same handle:

```gb
class Connection {
    func __clone(): void {
        throw RuntimeError("Connection cannot be copied");
    }
}
```

**When it runs.** Only `clone.deep` and `deepCopy()` run the hook. A `const`
parameter, a `store.Store` snapshot and the copies a server makes for each
request do not.

- It runs once for each copied object, after the whole value has been copied. An
  object reached twice, through an alias or a cycle, is copied and finished
  once.
- An object's hook runs after the hooks of the objects it holds. Lists go in
  order, dict entries in insertion order, set elements and instance fields in
  name order. An object reached only through a closure comes last.
- A subclass inherits the hook, and an interface default counts too. An override
  replaces the parent's; call `parent.__clone()`, with `original` if the parent
  takes it, to run both.
- The copy can be changed inside the hook even if its class is `@immutable` or a
  field is set-once, as in a constructor. It is locked again when the hook
  returns.
- A hook may call `clone.deep` itself. That copy is separate, with its own
  hooks.

## Destructors

A destructor cleans up at the end of an object's life. It is named after the
class with `~` in front, and takes no arguments. It runs when you delete the
object with `del`, or when the program ends:

<!-- doctest:run -->
```gb
import io;

class LogFile {
    string path;

    func LogFile(string path) {
        this.path = path;
        io.println("open " + path);
    }

    func ~LogFile() {
        io.println("close " + this.path);
    }
}

let first = LogFile("a.log");
let second = LogFile("b.log");
del first;
io.println("last line");
```

```text
open a.log
open b.log
close a.log
last line
close b.log
```

A destructor belongs to the object's whole life. For cleanup at the end of a
block, use [`with`](#context-managers-with---enter---exit).

### Explicit destruction with `del`

`del x;` runs the destructor at once, if the class has one, and removes the name
`x`.

- It takes a plain name. `del a.b;` and `del a[0];` are parse errors.
- Using `x` afterwards on the same path through the code is rejected before the
  program runs (`use of destroyed binding "x"`). A new `let x = ...;` starts
  again with a new object.
- A function can delete a variable it captured. Other functions that share it
  then find it undeclared. A `del` inside a closure or nested function counts
  when that function runs, so the code around it can go on using the variable.

### Releasing objects early

An object whose class has a destructor stays in memory until its destructor has
run, wherever it was made. In a script that hardly matters. A worker, scheduler
or long loop that makes many of them keeps growing unless it deletes them.
Objects without a destructor are freed as soon as nothing uses them.

So delete the object when a function is done with it. `defer`, or `del` in a
`finally` block, also covers an error on the way:

<!-- doctest:run -->
```gb
import io;

class Batch {
    list<int> rows = [1, 2, 3];

    func ~Batch() {
        io.println("batch released");
    }
}

async func process(): int {
    let batch = Batch();
    defer func(): void {
        del batch;
    }();
    return batch.rows.length();
}

io.println(await process());
```

```text
batch released
3
```

Without a `del`, where the object was made decides how long it lives:

| Made by | Lives until |
|---|---|
| the program, a module, an `async` function, a generator, a callback, or a server started with `{"shareHandler": true}` | the program exits |
| an isolated server request or connection, or a `sys.onSignal` handler | that request, connection or handler call has finished |
| another task that such a request started | the request or the task has finished, whichever is later |
| a generator or callback of such a request, run after the request has finished | the program exits |

A task, a stream callback or a WebSocket callback that a handler returns
continues its request. The handler's objects are destroyed once, after the
callback and any task it returns have finished.

### Destructors and inheritance

Destructors run from the object's own class up to its ancestors, the opposite
order to constructors. The parent's runs automatically after the class's own.
Call `parent()` to run it earlier:

<!-- doctest:run -->
```gb
import io;

class Connection {
    func ~Connection() {
        io.println("connection closed");
    }
}

class Session extends Connection {
    func ~Session() {
        io.println("session ended");
    }
}

class LoggedSession extends Session {
    func ~LoggedSession() {
        io.println("ending");
        parent();
        io.println("logged");
    }
}

let session = LoggedSession();
del session;
```

```text
ending
session ended
connection closed
logged
```

- A class with no destructor runs its nearest ancestor's.
- `parent()` takes no arguments here. As in a constructor, writing it anywhere
  in the destructor's own body turns the automatic call off, even in a branch
  that does not run.
- `parent()` inside a nested function or closure does not turn it off. Calling
  that function runs the parent's destructor, which then runs again
  automatically, so write `parent()` in the destructor's own body.
- `parent` in a nested function or closure always means the parent of the class
  it is written in, whatever calls it.

These rules apply at every level, and to parents from another module.

### At program exit

Every object that still has a destructor to run is destroyed when the program
ends, newest first, because a newer object may depend on an older one. After
that, the runtime closes the native handles left open, such as files, sockets,
database transactions and connections. An error in that last step is ignored and
never changes the output or exit status, so close a handle yourself when the
result of closing matters.

**A destructor that throws:**

- does not stop the parent's destructor from running automatically;
- at program exit, is reported on stderr, and the remaining objects are still
  destroyed;
- in `del` and `parent()`, raises its error there. When several of one object's
  destructors throw, the first error is raised and the others are written to
  stderr.

**A destructor that calls `sys.exit(code)`:**

- in a `del`, ends the program at once, as `sys.exit` always does;
- at program exit, sets the exit status without printing an error, and the
  remaining destructors still run. The last one to call it wins. A program that
  already ended with a non-zero status (a failing `sys.exit`, a non-zero `main`
  result or an uncaught error) keeps that status;
- when a request's objects are destroyed, is written to stderr like any other
  destructor error. The response is still sent and the server keeps running.

### Decorated destructors

A destructor takes [decorators](06b-decorators.md) like a method. One that is a
function receives the destructor and returns its replacement, which is what runs
at `del` or at exit. It is applied once, when the class declaration runs, in
member order with the static values and other member decorators.

<!-- doctest:run -->
```gb
import io;
import reflect;

func traced(any dtor): any {
    return () => {
        io.println("closing");
        dtor();
    };
}

class Handle {
    string name = "h1";

    /** Releases the handle. */
    @traced
    func ~Handle() {
        io.println("closed " + this.name);
    }
}

let h = Handle();
io.println(reflect.doc(reflect.method(Handle, "~Handle")));
del h;
```

```text
Releases the handle.
closing
closed h1
```

`reflect.method(classOrInstance, "~ClassName")` returns the class's own
destructor, with its doc comment and decorators. Given an instance it is bound
to it; given the class it takes the instance as its first argument. Calling it
runs the destructor, through its decorators, without marking the object
destroyed, so it still runs again at `del` or at exit.
