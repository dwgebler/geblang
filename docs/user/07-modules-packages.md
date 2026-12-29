# Modules

A module is a file of code that other files can use. Split a program into modules
when it outgrows one file, or when two programs need the same code. Each module
decides what it shares and keeps the rest to itself.

This chapter covers writing and importing modules.
[Packages and projects](07a-packages.md) covers what comes next: a manifest,
dependencies and how to lay out a larger project.

| You want to | See |
|---|---|
| Use a module | [Imports](#imports) |
| Use one function from it without the prefix | [Selective imports](#selective-imports) |
| Share your own code | [Exports](#exports) |
| Share a variable | [Exported variables are live](#exported-variables-are-live) |
| Offer classes from several modules under one name | [Re-exporting a class](#re-exporting-a-class-from-a-facade) |
| Run a module as a program | [Executable modules](#executable-modules) |
| Do some setup when a module loads | [Init blocks](#init-blocks) |
| Find out why an import failed | [When an import fails](#when-an-import-fails) |

## Your first module

A module starts with its name, and marks what others may use with `export`. Save
this as `prices.gb`:

<!-- doctest:file prices.gb -->
```gb
module prices;

const RATE = 0.2;

export func withTax(decimal amount): decimal {
    return amount + tax(amount);
}

func tax(decimal amount): decimal {
    return amount * RATE;
}
```

A program in the same folder can now import it:

<!-- doctest:run -->
```gb
import io;
import prices;

io.println(prices.withTax(50.0));
```

```text
60.0
```

`tax` and `RATE` have no `export`, so they are private: `prices.withTax` can use
them and the program cannot.

## Imports

`import` makes a module available under its name, and you reach its members with
a dot. A module path can have several parts, and `as` gives the module a shorter
name:

```gb
import io;
import web.router as router;
```

You must import a module before you use it. `geblang check` reports a missing
import, and the program does not start:

```gb
import io;

io.println(math.sqrt(4.0));   /* error[semantic]: module "math" is used
                                 without an import; add 'import math;' */
```

**Importing twice is harmless.** The module loads once. If you import it under two
names (`import shapes; import shapes as geo;`), both share its state. A runtime
error names the module as your call wrote it: `geo.area(...)` gives
`no matching overload for geo.area`.

**An imported name is a constant.** `json = {};` after `import json;` is an error.

**`string` and `bytes` need no import.** They are also type names, and functions
such as `string.fromCodePoint` and `bytes.fromHex` belong to the type. They work
with or without `import string;` and `import bytes;`. A name they do not have,
such as `string.nosuch()`, is reported before the program runs:
`string has no exported member nosuch`. The other built-in types (`int`, `float`,
`decimal`, `bool`, `list`, `dict`, `set`, `any` and so on) have no such functions,
so `int.nosuch` is the same kind of error. `int.type` is allowed.

These functions belong to the type's name, not to a type held in a variable.
After `any t = string;`, both `t.compare("a", "b")` and `let h = t.compare;` raise
`unknown method Type.compare`. `let h = string.compare;` gives you the function.

### Selective imports

`from X import Y` brings in single names, so you can use them without the prefix.
Each can have an alias:

<!-- doctest:run -->
```gb
import bytes;
import io;
from bytes import toHex as hex;
from math import floor, sqrt;

io.println(sqrt(16.0));
io.println(floor(2.7));
io.println(hex(bytes.fromString("hi")));
```

```text
4
2
6869
```

This does not bring in the module itself. The example also has `import bytes;`
because it uses `bytes.fromString`.

An imported class can be used at once as a parent: `from shapes import Shape;
class Circle extends Shape { ... }` means the same as `extends shapes.Shape`.

`from` is not a reserved word. You can still use it as the name of a parameter or
field.

### Types from built-in modules

A type in a built-in module works like any other member. Import the module and
write the prefix, or import the type by name:

```gb
import http;
from http import Response as Reply;

func handle(http.Request req): Reply {
    return http.jsonResponse({"path": req.path});
}
```

Primitive types, the built-in error classes and `Task` need no import. A few
others, such as `Request` and `Response`, are also accepted without one for
compatibility. `geblang check` warns about them (`warning[ambient-type]`), and
new code should import them.

### Passing a module's functions around

The functions and classes of a built-in module are values. You can store them,
pass them to another function and call them later, with named arguments too:

<!-- doctest:run -->
```gb
import collections;
import io;
import math;

let round = math.round;
io.println(round(value: 2.5));
io.println([1.0, 4.0, 9.0].map(math.sqrt));
let group = collections.groupBy;
io.println(group([1, 2, 3], (int x) => x % 2));
```

```text
3
[1, 2, 3]
{1: [1, 3], 0: [2]}
```

`from X import Y` gives you the same values. One exception: `ext.call` and
`ext.callWithOptions` pass their named arguments on to the foreign function, so
they accept named arguments only when you call them directly.

**The module itself is not a value.** You cannot assign it, pass it, return it or
store it; each is a compile-time error. To list its members use `dir(math)`. To
look a module up by name while the program runs, use `reflect.module("math")`:

```gb
import math;
import reflect;

let names = dir(math);          # ok: list a module's members
let h = reflect.module("math"); # ok: look it up by name
# let x = math;                 # error: a module is not a value
# someFunc(math);               # error: cannot pass a module
```

### Imports inside a function

An `import` inside a function, method or block loads the module when that code
runs. Use it for a module that only one branch needs, or that
[may be missing](07a-packages.md#use-a-module-that-may-be-missing).

The name exists only inside that body, like a local variable. There it hides a
top-level function, class, enum or constant of the same name, so `func late()` may
itself do `import late;`. A type imported this way can be used in that body
wherever a type is written: declarations, nested function signatures, casts,
`catch` and `instanceof`.

## Exports

Put `export` in front of each declaration that others may use:

```gb
export class User {}

export func findUser(string id): ?User {
    return null;
}
```

Everything else is private. Keep helper functions, constants and internal classes
private, so that you can change them later without breaking anyone.

Inside the module, use its own functions, classes and variables by their plain
names, exported or not. A module cannot import itself or use its own name as a
prefix. In `module users`, write `normalizeId(id)`; `users.normalizeId(id)` is
reported as `module users cannot refer to itself by name; call its own functions
directly`.

A name you bring in with `from M import N` is not exported again. To pass a type
on, [export an alias](#exporting-type-aliases) for it.

### Private classes in public functions

An exported function may return a private class. Callers cannot construct the
class or import it by name, but they can still name it as a type:

```gb
module app.session;

class Session {
    string id = "";
}

export func open(): Session {
    return Session();
}
```

```gb
import app.session as session;

session.Session s = session.open();   # allowed
session.Session();                    # error: no exported member Session
```

The same holds for private interfaces and enums. A class in another module cannot
extend or implement a private class or interface, and an interface cannot extend
one, even through an exported alias.
`class Mine extends session.Session {}` fails with
`parent class "session.Session" is not declared`. `geblang check` reports it, and
otherwise the declaration fails when it runs.

### Exported variables are live

When you import a variable, you do not get a copy. You see the module's current
value each time you read it. Save this as `tally.gb`:

<!-- doctest:file tally.gb -->
```gb
module tally;

export int total = 0;
export list<string> seen = [];

export func add(string name): void {
    total += 1;
    seen.push(name);
}

export func clear(): void {
    total = 0;
    seen = [];
}
```

<!-- doctest:run -->
```gb
import io;
import tally;
import tally as t;
from tally import total;

let first = tally.seen;
tally.add("a");
tally.add("b");
io.println([tally.total, t.total, total]);
io.println(tally.seen is first);
tally.clear();
io.println([total, tally.seen, tally.seen is first]);
```

```text
[2, 2, 2]
true
[0, [], false]
```

All three ways of reading `total` agree, wherever you read it: at the top level,
in functions, closures and methods, in other modules, and in a callback that the
module is running. A list or other collection is the module's own object. It stays
the same object until the module assigns a new one, as `clear` does, and then
every reader sees the new one. An exported `const` never changes.

**Only the module can assign its variables.** `tally.total = 5` is an error for an
importer. Offer an exported function, such as `clear`, instead. A member that does
not exist gives the same compile-time error however you use it (`m.nope`,
`m.nope = 1`, `m.nope += 1`, `m.nope++`): `m has no exported member nope`.

### Writing through imported names

A name you bring in with `from ... import` cannot be reassigned either, whether it
is a variable, constant, function or class:

```gb
from tally import total, seen, add;
from tally import total as count;

total = 5;        # error: cannot assign to imported name "total"
count += 1;       # error: cannot assign to imported name "count"
seen = [];        # error: cannot assign to imported name "seen"
add = null;       # error: cannot assign to imported name "add"
```

This covers every kind of assignment (`=`, `+=`, `??=`, `++`, `--` and list
destructuring), at the top level and inside functions, closures and methods. It
is a compile-time error, which `geblang check` reports too.

You can still change what the name refers to. Pushing to an imported list, setting
a key of an imported dict, adding to an imported set or setting a field of an
imported object all change the module's own value:

<!-- doctest:run -->
```gb
import io;
import tally;
from tally import seen;

tally.clear();
seen.push("x");
io.println(tally.seen);
tally.clear();
seen.push("y");
io.println([seen, tally.seen]);
```

```text
["x"]
[["y"], ["y"]]
```

**A local name wins.** A parameter, `let`, typed declaration, `for` variable or
`catch` variable with the same name hides the imported one in its scope, and can
be reassigned as usual. Take care with a local that hides a module: if `json` is
an `any` parameter, `json.parse(text)` calls the parameter. `geblang check` warns
when a local typed `any`, or one whose type it cannot know, hides an imported
module and is used like it.

### Exporting destructured names

`export` on a destructuring declaration exports every name in it. This works for
the list, dict and bare forms. `export const` gives constants, and `export let`
gives live variables:

<!-- doctest:file limits.gb -->
```gb
module limits;

export const [LOW, HIGH] = [1, 10];
export let {current} = {"current": 5};

export func raise(): void {
    current += 1;
}
```

<!-- doctest:run -->
```gb
import io;
import limits;
from limits import HIGH, current;

limits.raise();
io.println([limits.LOW, HIGH, limits.current, current]);
```

```text
[1, 10, 6, 6]
```

## Sharing types between modules

A class, interface or enum belongs to the module that declares it. This section
covers what that means when types cross from one module to another, and how to
give them a second name.

### Using imported classes and interfaces

However you import a class, an object of a subclass is accepted wherever the parent
type is expected: by a parameter typed `shapes.Shape`, and by a field that `Shape`
declares with its own type. This also holds when the parent comes from a third
module, and for the interfaces that an imported class, interface or enum declares:

<!-- doctest:file kennel.gb -->
```gb
module kennel;

export interface Named {
    func name(): string;
}

export class Animal implements Named {
    func name(): string {
        return "animal";
    }
}

export class Dog extends Animal {
    func name(): string {
        return "dog";
    }
}
```

<!-- doctest:run -->
```gb
import io;
import kennel;

func adopt(): kennel.Dog {
    return kennel.Dog();
}

func greet(kennel.Animal animal): string {
    return "Hello ${animal.name()}";
}

kennel.Named named = adopt();
io.println(greet(adopt()));
io.println(named.name());
```

```text
Hello dog
dog
```

Imported interfaces work in the same way. After `from shapes import Drawable;`, or
with an alias such as `Drawable as D`, you can write
`interface Round extends Drawable {}` or `class Circle implements Drawable`, and
`catch (Drawable e)` catches errors that implement it. An interface that extends
an imported class fails with `"Shape" is not an interface`.

An `as` alias is the same type, including its type arguments. After
`from store import Holder as RH;`, the types `RH<string>`, `Holder<string>` and
`store.Holder<string>` are interchangeable everywhere: in declarations,
parameters, returns, fields, casts, `instanceof`, `match` cases and element types.
A `class Box implements RH<string>` therefore implements `store.Holder<string>`,
and `RH<int>` rejects a `Box` in every one of those places.

### Same-named types in different modules

Two modules can each declare an `Address`. They are different types, and one is not
accepted where the other is expected:

<!-- doctest:file billing.gb -->
```gb
module billing;

export class Address {
    string line = "1 Bill St";
}
```

<!-- doctest:file shipping.gb -->
```gb
module shipping;

export class Address {
    string line = "2 Ship Rd";
}

export func label(Address to): string {
    return "Ship to ${to.line}";
}
```

<!-- doctest:run -->
```gb
import billing;
import io;
import shipping;

any billTo = billing.Address();
try {
    shipping.label(billTo);
} catch (TypeError e) {
    io.println(e.message);
}
```

```text
label expects shipping.Address for parameter 'to', got billing.Address
```

The rule follows the value wherever it goes, and applies to parameters, typed
variables, typed collections, `instanceof` and `as`. A `list<Address>` created in
`shipping` still accepts only `shipping.Address` after it is returned to another
module. An object that implements `a.Named` is not accepted where another module's
`b.Named` is expected, though the interfaces share a name.

### Exporting type aliases

`export type` gives a type a second name, under your module. It means exactly the
original type. It does not create a new type or a subtype, so values accepted
under one name are accepted under the other.

<!-- doctest:file contract.gb -->
```gb
module contract;

export interface Client {
    func charge(decimal amount): bool;
}
```

<!-- doctest:file shop.gb -->
```gb
module shop;
import contract;

export type Client = contract.Client;
export type Money = decimal;
```

A third module can now use both names without knowing about `contract`:

<!-- doctest:run -->
```gb
import contract;
import io;
import shop;
from shop import Money;

class LocalClient implements shop.Client {
    func charge(Money amount): bool {
        return amount > 0.0;
    }
}

contract.Client client = LocalClient();
io.println(client.charge(9.99));
```

```text
true
```

You can use an alias wherever a type is written: parameter, return, variable and
field types, generic arguments, `implements`, `extends`, `instanceof` and `as`.
What else you can do with it depends on what it names:

| Alias of | You can also |
|---|---|
| A class | Construct it and use its static members. `shop.Order(...)` constructs an `orders.Order`; there is no wrapper or subclass, and `geblang check` compares the arguments with its constructors. |
| A built-in error class or native type | The same. With `export type Fault = RuntimeError;` and `export type Moment = datetime.Instant;`, `shop.Fault("no stock")` constructs a `RuntimeError` and `shop.Moment(5)` an `Instant`. |
| An enum | Use its variants, such as `shop.Status.Open`. |
| An interface | Nothing more. An interface cannot be constructed under any name. |
| Any other type, such as `decimal` or `list<string>` | Nothing more. `Money amount` declares a decimal, but there is no `Money(...)` to call. |

`from shop import Order` imports the aliased class itself. `.type` reads an alias
through the module: `shop.Money.type` is `decimal`, while `.type` on an alias of a
collection such as `shop.Names` raises `TypeError`.

### Re-exporting a class from a facade

A larger package usually has several modules inside but wants its users to import
one. Aliases let that one module, often called a facade, offer classes from the
others. Suppose `shop/orders.gb` declares the class:

```gb
module shop.orders;

export class Order {
    string id;

    func Order(string id) {
        this.id = id;
    }
}

export func place(string id): Order {
    return Order(id);
}
```

`shop.gb` offers it to everyone else:

```gb
module shop;
import shop.orders as orders;

export type Order = orders.Order;

export func place(string id): Order {
    return orders.place(id);
}
```

The application needs only `shop`:

```gb
import io;
import shop;

func receipt(shop.Order order): string {
    return "Receipt for ${order.id}";
}

io.println(receipt(shop.place("A-1")));   # Receipt for A-1
io.println(receipt(shop.Order("A-2")));   # Receipt for A-2
```

**Do not use an empty subclass for this.**
`export class Order extends orders.Order {}` declares a new class. The orders that
`shop.orders` creates are not instances of it, so a parameter typed `shop.Order`
rejects them:

```text
receipt expects shop.Order for parameter 'order', got shop.orders.Order
```

Aliases of interfaces also help you avoid circular imports. Declare the interface
in a small module of its own, and export it again from the facade. Other modules
in the package can then implement it without importing the facade.

## Executable modules

A module can also be a program. Give it an exported `main` function:

```gb
module app.cli;
import io;

export func main(list<string> args): int {
    let name = args.isEmpty() ? "world" : args[0];
    io.println("hello " + name);
    return 0;
}
```

Run it by file, or by module name with `-m`. Both print `hello Ada`:

```sh
geblang app/cli.gb Ada
geblang -m app.cli Ada
```

Both load the file, run all its top-level code and then call `main`. `-m` finds
the module by its name, as an import would. A file with no exported `main` runs as
a plain script.

- **Arguments:** `main(list<string> args)` receives the rest of the command line. A
  `main()` without parameters is called without them.
- **Exit code:** return `0` for success and any other whole number for failure.
  `void` and `null` count as success.

Prefer `main(list<string> args): int`, or `main(): int` if you read no arguments.
Keep the work in `main` and not at the top level, so that other code can import
the module without starting the program.

## Module top-level

A file that starts with `module name;` may contain only declarations at the top
level. A reader can then see what a module offers and what it does when loaded,
without searching for stray statements. Code that does something belongs in a
function, or in an [`init` block](#init-blocks).

| Allowed at the top level | Example |
|---|---|
| `module name;` | `module app.ids;` |
| `import` | `import uuid;` |
| `export` | `export func f(): int { return 1; }` |
| A type alias | `type UserId = string;` |
| A constant or variable | `const PREFIX = "x";` `let bootId = uuid.v7();` `int counter = 0;` |
| A function | `func g(int n): int { return n + 1; }` |
| A class, interface or enum | `class Tag { ... }` |
| One `init { ... }` block | see below |

Anything else, such as `io.println("loaded");`, `if (cond) { ... }` or
`[a, b] = ...`, is rejected: `free-standing top-level expression is not allowed in
a module file; wrap imperative setup in an init { ... } block`.

A declaration's starting value may call a function. That is part of the
declaration:

```gb
module app.ids;
import uuid;

const PREFIX = "usr";
let bootId = uuid.v7();

export func nextUserId(): string {
    return PREFIX + "-" + uuid.v7();
}
```

All of this runs once, the first time the module is imported. Later imports reuse
the result.

### Init blocks

Put setup that has to do something in `init { ... }`:

```gb
module app.metrics;
import metrics;
import sys;

const SERVICE = sys.getenv("SERVICE_NAME") ?? "unnamed";

init {
    metrics.counter("requests_total", {"help": "Requests handled", "labels": ["service"]});
    metrics.counter("errors_total", {"help": "Requests that failed", "labels": ["service"]});
}

export func recordRequest(): void {
    metrics.inc("requests_total", 1, {"service": SERVICE});
}
```

- **One per file.** A second is an error: `only one init block is allowed per
  file`. Break up a long setup into private functions and call them from `init`.
- **It runs once,** the first time the module is imported.
- **It runs in its place.** Code above it runs first, usually the declarations and
  their starting values, then the block, then the code below.
- **Imports load first,** wherever they are written in the file. If one fails to
  load, nothing in the importing file has run yet.
- **It is ordinary code.** It can call functions, declare local variables and
  throw. It cannot `return`, and it is not an event hook.

### Script files

A file without a `module` line is a script. It runs from top to bottom and may
contain any statement at the top level, so it needs no `init` block. Its top-level
imports also load before its first statement, so a failing import stops it before
it prints anything.

As a rule: write `module name;` in a file that other code will import, and leave it
out of a file that you only run.

### Module-level mutable state across calls

A module's variables keep their values between calls, for every importer:

<!-- doctest:file counter.gb -->
```gb
module counter;
let n = 0;

export func bump(): void {
    n = n + 1;
}

export func get(): int {
    return n;
}
```

<!-- doctest:run -->
```gb
import counter;
import io;

counter.bump();
counter.bump();
io.println(counter.get());
```

```text
2
```

What a call assigned stays assigned, even if the call then throws. A callback that
calls back into the module sees the assignments made so far.

**Take care with several tasks.** `n = n + 1` is a read and then a write, so two
tasks that call `bump` together can lose an update. Requests to a server started
with `shareHandler: true` share the variable in the same way. By default each
request changes only its own copy; see
[Isolated and shared handlers](11a-requests-state.md#isolated-and-shared-handlers).
For state that tasks or requests share, use a `store.Store`, an atomic or a lock.
Moving the counter into an object does not help if tasks share the object.
[Sharing mutable state safely](09a-channels-shared-state.md#sharing-mutable-state-safely)
explains the choices.

## When an import fails

**An error thrown while a module loads** keeps its class and message, so you can
catch it around an `import` inside a function. The module does not count as
loaded, and a later import runs it again. If nobody catches the error, the trace
shows the module's top level as `<module NAME>`:

```text
uncaught ValueError: config missing
  at loadConfig (line 4)
  at <module app.settings> (line 9)
  at <top level> (line 2)
```

`sys.exit` during an import ends the program with that exit code.

**A mistake in a module's source,** such as a syntax error, a wrong type or an
unknown member, is reported with file, line and column, as in the file you run:

```text
lib/shapes.gb:4:31: expected expression, got ;
lib/shapes.gb:9:12: cannot return string from area returning int
```

`geblang run`, `geblang test` and `geblang build` check every top-level import
before anything runs, including modules that your modules import and modules from
dependencies. Warnings in imported modules are printed and never stop the program.
A module already in the bytecode cache is not checked again.

**A mistake in a module imported inside a function** appears when that import runs.
Under `geblang run` and `geblang test` it raises a `RuntimeError`. The message
starts with `parse module NAME:` for a syntax error and `module NAME:` otherwise,
followed by the same `file:line:col` lines. A module that fails when the program
itself comes from the cache behaves in the same way. `geblang build` checks every
imported module wherever the import is, so a mistake in one, or a module it cannot
find, stops the build.

**A module name that does not match its file** is reported by `geblang check`. If
`module app.users;` leads to a different file from the one that declares it, or
two checked files declare the same name, you get an error before anything runs.

To see where a name leads, use
[`geblang resolve`](07a-packages.md#explain-module-resolution).

## Reserved built-in module names

The name of every built-in module, such as `io`, `json` or `math`, is reserved.
Your own module cannot use one:

```gb
/* a file declaring a reserved name is rejected: */
module io;            /* error: module io shadows a reserved built-in name */
```

A file left lying around can therefore never replace a built-in module. Put your
modules under a name of your own, such as `myapp.errors`, and you will not
collide. Only the name in the `module` line matters. A file called `errors.gb`
that declares `module myapp.errors;` is fine.

To see whether a name is taken, run `geblang resolve NAME`. A reserved name prints
`builtin: NAME`, or a path inside the standard library.
`geblang resolve --explain NAME` also lists any file of yours that it hides, as
`shadowed:`. The [standard library reference](stdlib/00-index.md) lists every
built-in module.

**If your file has a reserved name anyway,** imports ignore it: with a `math.gb` of
your own in the folder, `import math;` still gives the built-in module. Running the
file itself reports the reserved name. If you use a member that the built-in
module does not have, the error names the hidden file:

```text
line 3:20: browser has no exported member hi (src/browser.gb is shadowed by the built-in browser module; rename it)
```

**To name a built-in module beyond doubt,** put `geblang.` in front. That prefix is
reserved too, and works only for built-in modules:

```gb
import geblang.json as json;   /* always the built-in json */
import geblang.math;           /* always the built-in math */
```

Names that are not reserved are looked up in your program and package first, then
in the bundled standard library, then in the `GEBLANG_PATH` folders.
[Module resolution order](07a-packages.md#module-resolution-order) has the full
rules.

### Source stdlib

Part of the standard library is written in Geblang, as normal `.gb` modules, such
as `config`, `cli.command`, `testing.assertions`, `web.router` and `redis`. The
`geblang` binary carries a copy, so you have nothing to set up.

You can use another copy, for example to work on the standard library itself. Set
`GEBLANG_STDLIB` to its folder, to add or override modules. A `stdlib/` folder
beside the binary, or at `../share/geblang/stdlib`, is also used. A copy on disk
always comes before the one in the binary. The working directory and its parents
are never searched for a standard library.

The copy in the binary is unpacked into your user cache directory. If that
directory cannot be found or used, or another user can write to it, Geblang uses a
private `geblang-<uid>` directory under the system's temporary directory. If that
fails too, it uses a new private directory and removes it when the program exits.
Another user therefore cannot swap in different modules.

### Native + stdlib dual-name modules

A few built-in modules, such as `async.sync`, have two halves under one name: a
part written in Go, and classes written in Geblang on top of it. You see them as
one module. `import async.sync` gives you the classes, and a function that they do
not define comes from the Go part. The two halves never define the same name, so a
member always means the same thing.

Inside the Geblang half, `import async.sync as native;` reaches the Go half. This
matters only if you work on the standard library.
