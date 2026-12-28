# Modules and packages

## Imports

Import syntax only: add these imports to code that uses the listed modules.
This block by itself performs no work.

```gb
import io;
import web.router as router;
```

Module paths are dot-separated. Imports can use aliases.

An import binds a module under that name for qualified access (`name.member`).
Imported module bindings are constants and cannot be reassigned, so importing
the same module twice under the same name is idempotent. Importing it under
two names (`import shapes; import shapes as geo;`) loads it once and shares
its state, and a runtime error from a call names the module the way the call
wrote it: `no matching overload for geo.area` for `geo.area(...)`.

Imports are required: using a module as a selector base without importing it
is a semantic error, reported by `geblang check` and before a program runs.
The exceptions are `string` and `bytes`, which share their names with primitive
types: their functions (`string.fromCodePoint`, `bytes.fromHex`, ...) are
statics of the type and work with or without `import string;` /
`import bytes;`. A name they do not have, such as `string.nosuch()`, is an
error, `string has no exported member nosuch`, reported by `geblang check`
and before a program runs, with or without the import. The statics belong
to the type name as written: a `Type` value held in a variable or returned
by `typeof` has no methods, so `any t = string; t.compare("a", "b");`
raises `unknown method Type.compare`, and so does reading the static as a
value (`let h = t.compare;`); `let h = string.compare;` gives the function.
The other built-in type names (`int`, `float`, `decimal`, `bool`, `list`,
`dict`, `set`, `any`, ...) have no statics, so reading one, such as
`int.nosuch`, is the same error (`int has no exported member nosuch`);
`int.type` is allowed.

```gb
import io;
import math;

io.println(math.sqrt(4.0));   /* error[semantic]: module "math" is used
                                 without an import; add 'import math;' */
```

Import syntax only: add these imports to code that uses the listed modules.
This block by itself performs no work.

```gb
import json;
import json; # harmless

# json = {}; # invalid: imported module bindings are constant
```

A module name is not a first-class value. Use `module.member` to reach its
members, alias it with `import module as alias;`, or pass it to `dir(module)`
to list its members. Assigning, passing, returning, or storing the module name
itself is a compile-time error. To introspect a module by name at runtime, use
`reflect.module("name")` (a string).

```gb
import math;
import reflect;

let r = math.sqrt(16.0);        # ok: qualified member access
let names = dir(math);          # ok: list a module's members

# let x = math;                 # error: a module is not a value
# someFunc(math);               # error: cannot pass a module
let h = reflect.module("math"); # ok: introspect by name string
```

A module's members are values, even though the module itself is not. Any
function of a built-in module (`math.round`, `io.println`, `db.open`,
`sys.onSignal`) and any class it exports (`http.Response`) can be stored,
passed to another function or module, and called later. Calling the value
behaves exactly like calling the member directly, including named arguments:

```gb
import io;
import math;
import collections;

let round = math.round;
io.println(round(value: 2.5));                      # 3
io.println([1.0, 4.0, 9.0].map(math.sqrt));         # [1, 2, 3]
let group = collections.groupBy;
io.println(group([1, 2, 3], (int x) => x % 2));     # {1: [1, 3], 0: [2]}
```

`from X import Y` binds the same values. `ext.call` and `ext.callWithOptions`
pass their named arguments on to the foreign function, so they accept named
arguments only in a direct call.

## Selective imports

`from X import Y` binds named symbols from a module into the current
scope without the namespace prefix. Multiple names may share one
statement and each name supports an `as` alias.

```gb
from crypt import passwordHash;
from crypt import passwordHash, passwordVerify;
from crypt import passwordVerify as verify;
from bytes import toHex as hex;
import bytes;
import io;

let h = passwordHash("hunter2");
io.println(verify("hunter2", h));   # true
io.println(passwordVerify("x", h)); # false
io.println(hex(bytes.fromString("hi")));  # "6869"
```

The form is module-as-source, not module-as-binding: `from crypt
import passwordHash` does not bind `crypt` itself. Use `import
crypt;` alongside if you need both the namespace and a directly imported name, as the
example does for `bytes`.

A class imported this way can be used directly as a parent: `from
shapes import Shape; class Circle extends Shape { ... }` works the same
as the qualified `extends shapes.Shape`. Either way, an instance of the
subclass is accepted wherever the parent type is expected: by a parameter
typed `shapes.Shape`, and by a field that `Shape` declares with its own type.
Imported interfaces work the same way: after `from shapes import Drawable;`
(or the alias `from shapes import Drawable as D;`), `interface Round extends Drawable {}` and
`class Circle implements Drawable` link to `shapes.Drawable`, and a
`catch (Drawable e)` clause matches errors implementing it. An interface
that extends an imported class fails with `"Shape" is not an interface`.

An `as` alias names the same type as the original, including its type
arguments. With `from store import Holder as RH;`, a class written
`class Box implements RH<string>` implements `store.Holder<string>`, so
`RH<string>`, `Holder<string>` and `store.Holder<string>` are interchangeable in
declarations, parameters, returns, fields, casts, `instanceof`, `match` cases
and collection element types, and `RH<int>` rejects a `Box` in every one of
them.

The types of a built-in module follow the same rule as any other member: import
the module and qualify the type, or import the type by name.

```gb
import http;
from http import Response as Reply;

func handle(http.Request req): Reply {
    return http.jsonResponse({"path": req.path});
}
```

A few built-in class and interface names, such as `Request` and `Response`, are
also accepted without an import for compatibility. `geblang check` warns about
them (`warning[ambient-type]`), and new code should import them.
Primitive types, the built-in error classes and `Task` need no import.

A from-imported variable refers to the exporting module's own object.
Importing never freezes or copies it: with `from lm import items;`, the
module's own functions can still `items.push(...)`, and the importer sees
those changes.

`from` is a soft keyword: existing identifiers named `from` (function
parameters, class fields) keep working unchanged.

## Exports

User modules export declarations explicitly:

```gb
export class User {}

export func findUser(string id): ?User {
    return null;
}
```

Declarations without `export` are private to the module. Use this for helper
functions, constants, and implementation classes that should not become part of
the public API.

Inside a module, call its own functions, classes and variables directly by
name, exported or not. A module cannot import itself or refer to itself
through its module name: in `module users`, write `normalizeId(id)`, not
`users.normalizeId(id)`, which is reported as `module users cannot refer to
itself by name; call its own functions directly`.

```gb
module app.users;

const TABLE = "users";

func normalizeId(string id): string {
    return id.trim().lower();
}

export func findUser(string id): dict<string, any> {
    let key = normalizeId(id);
    return {"id": key, "table": TABLE};
}
```

Importers cannot call, construct or `from`-import a private name, but a
module-qualified type annotation may still name a class, interface or enum the
module declares without `export`. That way an exported function can return a
private class and callers can still annotate the value:

```gb
module app.session;

class Session {
    string id = "";
}

export func open(): Session {
    return Session();
}
```

Multi-file negative example: use the preceding `app.session` module. The typed
result is allowed; the direct constructor call intentionally fails because
`Session` is private.

```gb
import app.session as session;

session.Session s = session.open();   # allowed
session.Session();                    # error: no exported member Session
```

A class cannot extend or implement a private class or interface of another
module, and an interface cannot extend one, even through an exported type alias
that names it: `class Mine extends session.Session {}` fails with
`parent class "session.Session" is not declared`. `geblang check` reports it,
and both runtimes reject the declaration when it runs.

### Exporting destructured names

`export` on a destructuring declaration exports every name it binds, for the
list, dict and bare forms alike. `export const` names are constants; `export
let` names are exported variables, live as described below. Each one reads as
`module.name`, through an aliased import, or by `from module import name`.

For this multi-file example, save the module as `limits.gb`:

<!-- doctest:file limits.gb -->
```gb
module limits;

export const [LOW, HIGH] = [1, 10];
export let {current} = {"current": 5};

export func raise(): void {
    current += 1;
}
```

Put this script in the same directory:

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

### Exported variables are live

An exported variable is a live binding, not a copy taken at import time.
Reading it as `module.name`, through an aliased import (`import m as q;
q.name`), or as a name brought in by `from module import name` always returns
the exporting module's current value. This holds in every reading context: top
level, functions, closures, class methods, other modules that import the same
module, and a callback the module is running at that moment. A collection is the
module's own object, so its identity is kept until the module assigns a new
one, after which readers see the new collection. Exported `const` values never
change.

For this multi-file example, save the module as `tally.gb`:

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

Put this script in the same directory:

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

Writes are unchanged by this rule: an importer cannot assign `module.name`, and a
module's variables are reassigned only by that module's own code, typically
through an exported function such as `clear` above. When the member does not
exist, every form (`m.nope`, `m.nope = 1`, `m.nope += 1`, `m.nope++`) reports
the same compile-time error, `m has no exported member nope`, on both runtimes
and in `geblang check`.

### Writing through imported names

A name brought in by `from module import name` (or `from module import name as alias`)
cannot be reassigned. Every assignment form is a compile-time error on both
runtimes, reported by `geblang check` too: `=`, compound assignment such as
`+=` or `??=`, `++` and `--`, and list destructuring. This applies at the top
level and inside functions, closures and methods, and to imported variables,
constants, functions and classes alike.

```gb
from tally import total, seen, add;
from tally import total as count;

total = 5;        # error: cannot assign to imported name "total"
count += 1;       # error: cannot assign to imported name "count"
seen = [];        # error: cannot assign to imported name "seen"
add = null;       # error: cannot assign to imported name "add"
```

The name still refers to the module's own object, so mutating that object
follows the object's normal rules and the module sees the change. Pushing to an
imported list, setting a key on an imported dict, adding to an imported set and
setting a field on an imported instance all update the module's value; the
module's own later reassignment is then seen through the imported name.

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

A local declaration with the same name, such as a parameter, a `let` or typed
declaration, a `for` loop variable or a `catch` variable, shadows the imported
name in its scope and can be reassigned as usual.
`geblang check` warns when a local typed `any`, or of a type check cannot
know, hides an imported module and is used like that module, as in `json.parse(text)` where `json` is an `any`
parameter, since the call goes to the local, not the module.

### Exporting type aliases

`export type` publishes another name for a type. Importers use the alias under
the exporting module's name, and it means exactly its target wherever a type is
written: parameter, return, variable and field annotations, generic arguments,
`implements`, `extends`, `instanceof` and `as`. It does not create a new type
or a subtype: values accepted under either name are accepted under the other.

For this multi-file example, save the contract as `contract.gb`:

<!-- doctest:file contract.gb -->
```gb
module contract;

export interface Client {
    func charge(decimal amount): bool;
}
```

Save the facade as `shop.gb` in the same directory:

<!-- doctest:file shop.gb -->
```gb
module shop;
import contract;

export type Client = contract.Client;
export type Money = decimal;
```

Here `contract.Client` is an exported interface. Another module can implement
that same interface through `shop.Client`, and use `Money` to mean `decimal`:

Multi-file example: use `contract.gb` and `shop.gb` from the preceding
declarations, then put this implementation in a separate application file.

<!-- doctest:check -->
```gb
import shop;
from shop import Money;

class LocalClient implements shop.Client {
    func LocalClient() {}
    func charge(Money amount): bool {
        return true;
    }
}
```

Aliases of exported classes, interfaces and enums also expose the target type
in executable code. What you can do depends on the target:

- A class alias supports construction and access to static members. For example,
  an alias `Order = orders.Order` lets `shop.Order(...)` construct an
  `orders.Order`. It is the original class, with no wrapper or subclass, and
  `geblang check` compares the arguments with its constructors.
- An alias of a built-in error class or a native type works the same way. With
  `export type Fault = RuntimeError;` and `export type Moment = datetime.Instant;`,
  `shop.Fault("no stock")` constructs a `RuntimeError` and `shop.Moment(5)` an
  `Instant`.
- An interface alias names the original interface; it does not make the
  interface constructible.
- An enum alias exposes its variants, such as `shop.Status.Open`.

`from shop import Order` likewise imports the aliased class itself.

Aliases of other types work only in type positions. For example, `Money amount`
declares a decimal variable, but `Money = decimal` does not introduce a callable
`Money(...)` constructor. The same restriction applies to a collection alias
such as `Names = list<string>`. These aliases still work in annotations,
generic arguments, `instanceof` and `as`, and `.type` reads them through the
module: `shop.Money.type` is `decimal`, and `shop.Names.type` raises
`TypeError` as `.type` on a collection alias does.

#### Re-exporting a class from a facade

Aliases are how a package presents classes from its submodules under one
name. Suppose `shop.orders` declares the class and creates the objects:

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

The `shop` facade re-exports both:

```gb
module shop;
import shop.orders as orders;

export type Order = orders.Order;

export func place(string id): Order {
    return orders.place(id);
}
```

Application code then needs only `shop`:

Multi-file example: save the preceding modules as `shop/orders.gb` and
`shop.gb`. Run this application from the directory containing `shop.gb`.

```gb
import io;
import shop;

func receipt(shop.Order order): string {
    return "Receipt for ${order.id}";
}

io.println(receipt(shop.place("A-1")));   # Receipt for A-1
io.println(receipt(shop.Order("A-2")));   # Receipt for A-2
```

Do not re-export with an empty subclass such as
`export class Order extends orders.Order {}`. That declares a new class, and the
orders that `shop.orders` creates are not instances of it, so a parameter typed
`shop.Order` rejects them:

```text
receipt expects shop.Order for parameter 'order', got shop.orders.Order
```

#### Same-named types in different modules

A class, interface or enum belongs to the module that declares it. Two modules
can each declare an `Address`, and they are different types: a parameter,
typed variable or typed collection that expects one rejects the other, just as
`instanceof` and `as` do.

```gb
module shipping;

export class Address {
    string line = "2 Ship Rd";
}

export func label(Address to): string {
    return "Ship to ${to.line}";
}
```

Multi-file negative example: use the preceding `billing.gb` and `shipping.gb`
modules. Passing the billing address to the shipping function intentionally
raises `TypeError`.

```gb
import billing;
import shipping;

any billTo = billing.Address();
shipping.label(billTo);
```

The call fails with a `TypeError` that names both modules:

```text
label expects shipping.Address for parameter 'to', got billing.Address
```

The rule applies wherever the value goes. A `list<Address>` created in
`shipping` and returned to another module still accepts only
`shipping.Address`, and an object that implements `a.Named` is not accepted
where another module's `b.Named` is expected, even though the interfaces share
a name. A common use of interface aliases is re-exporting an interface from a
leaf module, so implementations in other submodules can declare `implements`
without importing the facade (which would be a circular import).

An imported class is accepted wherever one of its ancestors is expected, also
when the ancestor comes from a third module. The same holds for the interfaces
that an imported class, interface or enum declares:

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

A name brought in with `from M import N` is not part of the importing module's
public surface. To re-export a type, declare an `export type` alias for it.

When you run `geblang check` over a file or directory, module declarations are
validated with the normal module resolver. If `module app.users;` resolves to a
different file than the one declaring it, or if two checked files declare the
same module name, `check` reports an error before anything is executed.

## Executable Modules

Use `geblang -m module.name` to run a module without writing a small wrapper
script. The module is imported normally, then its exported `main` function is
called. A `main(list<string> args)` receives the remaining command-line
arguments; a `main()` with no parameters is called without them:

```gb
module app.cli;
import io;

export func main(list<string> args): int {
    io.println("hello " + (args[0] as string));
    return 0;
}
```

```sh
geblang -m app.cli Ada
```

The recommended contract is `main(list<string> args): int`, or `main(): int`
when the module reads no arguments. Returning `0` means success; returning a
non-zero integer exits with that code. A `void` or `null` result is treated as
success. Top-level module code still runs during
import, but executable behavior should live in `main`.

Running a file directly does the same thing: `geblang path/to/file.gb` (or just
`geblang file.gb`) auto-invokes an exported top-level `main` when the file
declares one, forwarding the remaining command-line arguments and using an
`int` return value as the exit code. So `geblang app/cli.gb Ada` runs the
`main` above without `-m` and without a wrapper. `-m` is the way to run a module
by its canonical name (resolved through the module path) rather than by file
path; both invoke `main` the same way, after all of the file's top-level code,
including any code below its `init` block. A file with no exported `main` runs
as a plain script (its top-level statements execute).

## Module Top-Level

A file that opens with `module name;` is a **module file** and is held to a
stricter shape than a script: only declarative statements are allowed at the
top level. Anything that performs work, such as a function call, an `if`, a
`for`, or an assignment to an existing binding, must live inside an
`init { ... }` block.

Allowed at the top level of a module:

| Statement                                 | Example                                  |
|-------------------------------------------|------------------------------------------|
| `module name;`                            | `module app.ids;`                        |
| `import ...`                              | `import uuid;`                           |
| `export ...`                              | `export func f(): int { return 1; }`     |
| `type alias`                              | `type UserId = string;`                  |
| Constant / variable declaration           | `const PREFIX = "x";`                    |
|                                           | `let bootId = uuid.v7();`                |
|                                           | `int counter = 0;`                       |
| `func` declaration                        | `func g(int n): int { return n + 1; }`  |
| `class` / `interface` / `enum` declaration | `class Tag { ... }`                     |
| `init { ... }` block (at most one)        | see below                                |

Anything else (`io.println("loaded");`, `if (cond) { ... }`, `[a, b] = ...`)
is rejected by `geblang check` with a diagnostic like
`free-standing top-level expression is not allowed in a module file; wrap
imperative setup in an init { ... } block`.

The reasoning: a module file should be readable as a contract. Looking at the
top of the file, a caller should see what the module declares (`const`, `func`,
`class`) and what setup runs on import (`init`). Hiding `io.println("loaded")`
between two declarations partway down the file is exactly the
load-order-as-execution-order trap that Python and PHP have to warn about in
style guides; Geblang prevents it at the parser level.

```gb
module app.ids;
import uuid;

const PREFIX = "usr";

# Side-effecting *initialiser* on a declaration is fine - it's part of
# the binding's value, not a free-standing effect.
let bootId = uuid.v7();

export func nextUserId(): string {
    return PREFIX + "-" + uuid.v7();
}
```

The cached-on-first-import behaviour still applies: the module body (including
the `init` block, if any) runs at most once. Subsequent imports reuse the
exports.

### Module-level mutable state across calls

A module's top-level `let`/typed variables are **persistent module state**.
After a successful exported-function call completes, later calls, including
calls from other modules, observe its assignments on both runtimes.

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

Multi-file example: save the preceding module as `counter.gb` and this caller
as a separate sibling script.

```gb
import counter;
import io;
counter.bump();
counter.bump();
io.println(counter.get());   # 2 on both `geblang test` and a built binary
```

Module-level state is **shared mutable state**, so the usual concurrency rule
applies: two async tasks mutating the same module global at the same time race,
and a contended write can be lost. The same goes for requests to a server
started with `shareHandler: true`; by default each request changes only its own
copy (see [Isolated and shared handlers](11-web-development.md#isolated-and-shared-handlers)). For state that is shared and
mutated across concurrent tasks or requests, use an explicit concurrency-safe
holder such as `store.Store` (see the async chapter). An instance can hold state
for one owner, but sharing a mutable instance across concurrent tasks still requires
synchronisation:

```gb
# suitable for one owner; do not mutate one shared instance concurrently
class Counter {
    int n = 0;
    func bump(): void {
        this.n = this.n + 1;
    }
    func get(): int {
        return this.n;
    }
}
```

Assignments made by a call are kept even when the call throws. A callback that
re-enters the same module during a call sees that call's assignments. An async
task may not see the caller's latest assignments, and the caller is not
guaranteed to see the task's writes. Do not use module globals for concurrent or
transactional coordination; use an explicit concurrency-safe state object (for
example `store.Store`).

### Init Blocks

`init { ... }` is the single place imperative module setup lives:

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

Rules:

- **One per file.** The semantic analyzer rejects more than one init block
  per module with `only one init block is allowed per file`. If you have a
  lot of setup, break it into a private helper function called from inside
  `init`.
- **Runs once.** The block fires the first time the module is imported.
  Subsequent imports reuse the cached exports and `init` does not run again.
- **In source order.** Code above the `init` block runs first (typically
  declarations and their initialisers), then the block, then code below.
- **Imports load first.** Every top-level `import` and `from ... import` is
  resolved and loaded before the module's own top-level code and `init`
  block run, wherever the import appears in the file. A module that fails to
  load is a load-time error: nothing in the importer has run yet.
- **Inside a module, init is the only imperative escape hatch.** Free-
  standing calls, `if`, `while`, `for`, `match`, `try` and assignments to
  existing bindings have to be inside `init` (or, if they belong to a piece
  of logic the module wants to expose, inside an exported function).
- **No special privileges.** `init` can do anything top-level code in a
  script can do: call functions, declare locals, throw exceptions (which
  propagate out of the import). It cannot `return` and is not an event hook.

An exception that escapes a module while it is being imported keeps its
original class and message, so the importer can catch it around the `import`.
The module is not cached, so a later import runs it again. Uncaught, the trace
names the module's top level as `<module NAME>` before the importer's frames:

```text
uncaught ValueError: config missing
  at loadConfig (line 4)
  at <module app.settings> (line 9)
  at <top level> (line 2)
```

`sys.exit` during an import ends the program with that exit code.

A module whose source does not parse, or that fails static analysis (a type
error, an unknown member), is reported by file, line and column, the same way
as an error in the file being run. `geblang run`, `geblang test` and
`geblang build` check every top-level import, including modules imported by
imported modules and modules from manifest dependencies, before anything runs:

```text
lib/shapes.gb:4:31: expected expression, got ;
lib/shapes.gb:9:12: cannot return string from area returning int
```

Warnings in imported modules are printed but never stop the program. A module
already compiled into the bytecode cache is not checked again.

An `import` inside a function, method or block loads when that code runs.
Under `geblang run` and `geblang test`, an error in such a module raises a
`RuntimeError` when the import runs, whose message starts with
`parse module NAME:` for a parse error or `module NAME:` otherwise, followed
by the same `file:line:col` lines. The same applies to a module that fails
when the program's own compiled form is reused from the cache.
`geblang build` checks every imported module, wherever the import is, so an
error in a module imported only inside a function, or an import there of a
module that cannot be found, stops the build.

A name imported inside a function, method or block is bound only there, like
a local variable. Inside that body it hides a same-named top-level function,
class, enum or constant; outside it the top-level declaration is unchanged,
so `func late()` may itself do `import late;`. A type imported this way can be
used in that body wherever a type is written: declarations, nested function
signatures, casts, `catch` and `instanceof`.

### Script files

Files **without** a `module` declaration are scripts. They keep their full
top-level freedom: top-level imperative code is the whole point. `geblang
script.gb` runs `script.gb` top to bottom, so an `init` block isn't useful
there and isn't required. As in a module, the script's top-level imports all
load before its first statement runs, so a failing import stops the script
before it prints anything.

The rule of thumb: if you're authoring a reusable module that other code
will `import`, write `module name;` at the top and keep imperative setup in
`init`. If you're writing a script, omit `module` and write the body
directly.

## Package Manifest

A package is any directory with a `geblang.yaml` manifest at its root. The
manifest names the package, points at its source, lists its dependencies, and
declares the resources a release binary should embed. The toolchain (`geblang`,
`geblang test`, `geblang build`, `geblang check`) finds a manifest by walking up
from the current file, so a manifest placed above your code configures
resolution for everything beneath it. `geblang.yml` and `geblang.json` are
accepted as alternate filenames.

Scaffold one with `geblang init`:

```sh
geblang init                                  # name inferred from the directory
geblang init --name acme.tools --source src
```

`geblang init` writes `geblang.yaml` (defaulting to `version: 0.1.0` and
`source: src`), creates the source directory, and refuses to overwrite an
existing manifest unless `--force` is given. With no `--name`, the package name
is derived from the current directory.

### Fields

```yaml
name: acme.tools          # package namespace (the canonical module prefix)
version: 0.1.0            # informational; also embedded by geblang build
source: src               # primary module root, relative to the manifest
paths:                    # extra module roots, relative to the manifest
  - generated
resources:                # files embedded into a geblang build binary
  - templates
  - assets
dependencies:             # other packages, by dependency key (see below)
  shared: ../shared
  httplib:
    git: https://github.com/acme/httplib
    version: v1.4.0
```

| Field | Purpose |
|-------|---------|
| `name` | The package namespace and canonical module prefix. With `source: src`, the file `src/app/users.gb` is imported as `import app.users;`. Pick a top-level namespace you own (e.g. `acme.*`) to avoid colliding with a reserved built-in name. |
| `version` | Free-form version string. Resolution ignores it; `geblang build` embeds it as the binary's version (shown by the built binary's `--version`). |
| `source` | The primary module root, a single directory. Its tree resolves as modules: `import app.users;` finds `<source>/app/users.gb` or `<source>/app/users/init.gb`. When omitted, the manifest's own directory is the root. |
| `paths` | Additional module roots, each relative to the manifest, searched after `source`. Use for generated or co-located code that should also resolve as modules. `modulePaths` is accepted as an alias and merged in. |
| `resources` | Files and directories embedded into the binary by `geblang build`, so a single-file release can read them at runtime. They are not part of the import tree. See the Bundling chapter for details. |
| `dependencies` | Other packages this one imports: a local path, Git repository, or explicitly named workspace member (next section). |
| `permissions` | Privileged capabilities the project's scripts and built binaries get. See [Capabilities in built binaries](13-bundling.md#capabilities-in-built-binaries). |
| `restrict` | `preset: pure` runs the project's programs in [restricted mode](17a-security.md#restricted-mode). `limits` adds [resource limits](17a-security.md#resource-limits) such as `{time: 5s, memory: 128M}`. No other key is accepted, and the block cannot grant anything, turn the mode off or raise a limit. |

A nested `package:` block with `name:` and `version:` keys is accepted as an
alternative to the top-level `name` and `version`.

### Module resolution order

Reserved built-in names resolve only to the built-in provider, regardless of
local files. Other names are looked up from the file that contains the import,
wherever that import is written, including inside a function. The stages are:

1. The importing file's own package. A file belongs to the package of the
   nearest `geblang.yaml` in its folder or above. When that manifest has a
   `name` and the import is that name, or starts with that name and a dot, the
   package's own `source` and `paths` folders are searched first. Within each,
   try the full dotted path, then the path with the package name removed. If
   the package has no such module, the next stages apply.
2. Direct dotted paths under the importing file's folder, the program's search
   directories (the entry file's folder first), source stdlib directories, and
   `GEBLANG_PATH` directories, in that order.
3. Package manifests found from those directories: `source`, then `paths`,
   followed by dependencies recursively. Within a package root, try the full
   dotted path, then the path with that package's declared name removed.
4. When resolution starts inside a package's `tests/` directory, names under
   `<package>.tests.` map to that directory: `tally.tests.support.db` is
   `tests/support/db.gb` or `tests/support/db/init.gb`. Only the package whose
   `tests/` holds the starting file gets this stage, not its dependencies.
5. A direct dotted path relative to the current working directory.

Each candidate base tries `.gb` before `/init.gb`; the first existing file
wins. Dependency entries are traversed by alphabetical key, depth first. Use
`resolve --explain` below to inspect the actual candidates for your invocation.

The first stage means a package always gets its own modules. If a dependency
named `auth` has a file importing `auth.codec`, it loads the `codec` module of
that package, even when your application has a file at `src/auth/codec.gb`.

### One name, one file

In one program a module name stands for one file. When two imports use the same
name and resolve to different files, the second import is an error:

```text
module "auth.codec" resolves to two different files:
  /work/app/vendor/auth/src/codec.gb   (imported by auth.totp)
  /work/app/src/auth/codec.gb          (imported by main)
rename one of them, or import the app's module by its full package name
```

`geblang check` reports the error at the second import, and `geblang build`
fails. A running program fails when the second import runs, with a
`RuntimeError`: at startup for an import at the top of a file, or when the
function runs for an import inside a function. A file that nothing imports is
no conflict, and neither are two links to the same file.

To fix it, give your own module a name that belongs to your application. With
`name: app` in `geblang.yaml`, `import app.auth.codec;` loads
`src/auth/codec.gb` under a name the dependency does not use. The same applies
to short names within one package: `src/codec.gb` and `src/sub/codec.gb` can
both be found as `codec`, so import them as `app.codec` and `app.sub.codec`.

### Dependencies

Dependency keys identify dependency entries and Git vendor directories. They do
not rename the dependency's declared package namespace. If a dependency keyed
`shared` declares `name: acme.tools`, import its modules as `acme.tools.*`.
Both existing layouts remain supported: a full path such as
`src/acme/tools/users.gb`, and a package-relative path such as `src/users.gb`.
The resolver tries the full path first, then the package-relative path.

Each dependency has a key and a path, Git source, or explicit workspace source.

**Path dependencies** point at another package on disk. A relative path is
resolved against the manifest; an absolute path is used as-is. A leading `~`
expands to the home directory and `$VAR` / `${VAR}` expand from the environment.
A bare string is shorthand for a path; the mapping form is equivalent:

```yaml
dependencies:
  shared: ../shared
  widgets:
    path: ../packages/widgets
  vendored:
    path: /opt/geblang/packages/vendored
  tooling:
    path: ~/src/tooling
```

Use a target package with its own `geblang.yaml` to define its namespace,
`source`, `paths`, and transitive dependencies. Legacy dependency directories
without a manifest remain supported, using the dependency key as the package
name and that directory as its source root. Path dependencies need no fetch;
their external Git dependencies still need installation.

**Git dependencies** point at a remote repository:

```yaml
dependencies:
  httplib:
    git: https://github.com/acme/httplib
    version: v1.4.0      # tag or branch; `latest` for the newest semver tag; omit for the default branch
```

A scheme-less `git` value such as `github.com/acme/httplib` is treated as
`https://github.com/acme/httplib`. Explicit schemes (`https://`, `ssh://`) and
the scp-like `git@github.com:acme/httplib.git` form are used unchanged.

The leading `v` of a version is optional: `v1.4.0` and `1.4.0` both find the tag,
whichever way the package spells it. If both tags exist, the one you wrote is used.

`geblang install` clones every git dependency into `vendor/<name>` beside the
manifest and pins the resolved commit in `geblang.lock`:

```sh
geblang install                                              # fetch all declared git deps
geblang install --update                                     # resolve every dep again and re-pin
geblang install https://github.com/acme/httplib              # add one and fetch it
geblang install https://github.com/acme/httplib@v1.4.0 http  # pin a version, dependency key http
```

The add form adds or replaces that one entry under `dependencies:` in
`geblang.yaml`, inferring the dependency key from the URL's last path segment when
you omit it. The rest of the file, including comments and keys that tools other
than `geblang` read, is kept. A git dependency that has not
been installed is skipped during resolution until you run `geblang install`.
Commit `geblang.lock` so collaborators and CI resolve the same commits:

```yaml
# geblang.lock
dependencies:
  httplib:
    url: https://github.com/acme/httplib
    version: v1.4.0
    commit: 9f2c1ab4e8d7b6...
```

Once a dependency is in `geblang.lock`, `geblang install` checks out exactly
the locked commit, even if the tag or branch has since moved; a `vendor/`
checkout at any other commit is replaced. A dependency whose `git` or `version`
changed in `geblang.yaml` is resolved again and re-pinned. `geblang install
--update` resolves every dependency again and re-pins it. A `geblang.lock` that
cannot be parsed, or a locked commit that is not a full commit id, stops the
install with an error instead of being ignored.

Dependency keys may contain only letters, digits, `_`, `.` and `-`, and must not
start with `.` or `-`, because each names a directory under `vendor/`. A `git`
value starting with `-` is rejected.

A fetched package must stay inside its own folder. Its `source`, `paths`,
`path` dependencies, workspace members, `vendor/<name>` git dependencies and module files are checked by real
path, following symbolic links and Windows junctions. Importing from a package
with any of these outside its folder fails with an `is outside the package`
error, and `geblang install` refuses a `path` dependency or workspace member
outside it. The package's own imports follow the same rule for every file they
find in its folder, by short name (`import secret;`) as well as by package name
(`import auth.secret;`).

## Workspaces

A module is a source file; a package groups modules under one manifest. A
workspace explicitly lists related packages, each with its own manifest,
namespace, source directories and dependencies. Ordinary submodules need no
extra manifests.

```text
project/
  geblang.yaml
  apps/api/
    geblang.yaml
    src/main.gb
  packages/domain/
    geblang.yaml
    src/task.gb
```

The root manifest lists member directories. Paths are literal relative
directories inside the workspace, rather than recursive discovery or globs:

```yaml
name: project
workspace:
  members:
    - apps/api
    - packages/domain
dependencies:
  app:
    workspace: true
```

`apps/api/geblang.yaml` declares its dependency explicitly:

```yaml
name: app
source: src
dependencies:
  domain:
    workspace: true
```

`packages/domain/geblang.yaml` declares the selected member's package name:

```yaml
name: domain
source: src
```

Now `apps/api/src/main.gb` can declare `module app.main;` and import
`domain.task`, which resolves to `packages/domain/src/task.gb`. The root's
explicit `app` dependency also lets `geblang -m app.main` and
`geblang build --entry app.main --out app` resolve the entry from the root.
Inside apps/api/, those commands use the member's own manifest.

`workspace: true` looks up the dependency key as an exact member package name
in an ancestor workspace. The requesting package must be that workspace root
or a listed member. A listed member does not automatically become a dependency
of other packages. Existing transitive dependencies remain available.
Workspace dependencies cannot also specify `path`, `git` or `version`.
Missing member manifests, duplicate member package names, and unknown member
dependencies produce contextual errors when the workspace is used.

Members may freely combine workspace, existing local path, and Git dependency
entries. The explicit workspace form never replaces an existing path or Git
dependency automatically. An external dependency's own manifest still controls
its namespace and source roots.

```sh
geblang install --workspace
```

This installs Git dependencies for the root, all listed members, and their
transitive dependencies. Each package retains its own `vendor/` and
`geblang.lock`; local workspace references need no download or lock entry.
Plain `geblang install` keeps its existing scope: the nearest package's direct
Git dependencies. Workspaces do not introduce shared version constraints or
automatically override external packages with local members.

## Explain module resolution

```sh
geblang resolve app.main
geblang resolve --from apps/api --explain domain.task
geblang resolve --from apps/api --strict domain.task
geblang resolve --from vendor/auth/src/totp.gb --entry src/main.gb auth.codec
geblang resolve --explain geblang.io
```

`resolve` prints the selected source path or native built-in. `--from` chooses
the importing file or directory. `--entry` names the file the program starts
from, whose folder is also searched when the program runs. Give both to see
which file an import inside a dependency loads in your program. Without
`--from`, the entry file is taken as the importing file, or the working
directory when there is no `--entry` either.

`--explain` lists candidates, their search origin, package manifests, and
whether each is missing, selected or shadowed. The origin `own package` marks a
file found in the importing file's own package. A failed lookup exits nonzero;
use `--explain` to see the searched paths.

Competing source providers produce a warning from this diagnostic command.
`--strict` makes that ambiguity a failing exit status, suitable for CI. A
program takes the first match without a warning; it fails only when two of its
imports reach [different files under one name](#one-name-one-file). Reserved
built-ins cannot be shadowed by workspace packages.
The evaluator, VM, checker, bundler and language server use the shared resolver.

## Source Stdlib

Geblang ships many modules as Geblang source under `stdlib/`, written as
normal `.gb` modules; examples include `config`, `cli.command`,
`testing.assertions`, `web.router` and `redis`. See the
[standard library reference](stdlib/00-index.md) for the full list.

The binary embeds these source modules and falls back to that embedded copy
when no stdlib is found on disk, so a standalone `geblang` resolves them with no
setup. Set `GEBLANG_STDLIB` to add or override stdlib roots - for example, to
develop against a working-copy `stdlib/` rather than the embedded one. A
`stdlib/` directory beside the binary (or at `../share/geblang/stdlib`) is also
used. An on-disk stdlib root always takes precedence over the embedded copy.
The working directory and its parents are never searched for a stdlib.

The embedded copy is extracted to the per-user cache directory. If that
directory cannot be determined or used, or is writable by another user,
Geblang uses a private `geblang-<uid>` directory under the system temp
directory; if that cannot be used either, it extracts to a fresh private
temporary directory that is removed when the program exits. Another user
therefore cannot substitute stdlib modules.

## Reserved built-in module names

Built-in module names - every native module and every shipped stdlib module -
are reserved. A program or package module may not use one of these names: doing
so is an error reported by `geblang` and `geblang check`. Built-in names always
resolve to the built-in, so a stray local file can never silently shadow `io`,
`json`, `math`, and the like, and resolution is identical on both the evaluator
and the bytecode VM.

```gb
/* a file declaring a reserved name is rejected: */
module io;            /* error: module io shadows a reserved built-in name */
```

This applies to the declared module name, not the filename, so a namespaced
module is fine even if its file is named like a built-in - for example a file
`errors.gb` that declares `module myapp.errors;` is accepted, because its
canonical name is `myapp.errors`, not `errors`. Choose a top-level namespace for
your own modules (e.g. `myapp.*`) and you will never collide.

A stray local file that does declare a reserved name is never selected by
imports: `import math;` next to an offending local `math.gb` still binds the
built-in `math` on both runtimes, and running the offending file itself
reports the reserved-name error. When code uses a member the built-in lacks,
the error names the hidden file:

```text
line 3:20: browser has no exported member hi (src/browser.gb is shadowed by the built-in browser module; rename it)
```

To see whether a name is reserved, run `geblang resolve <name>`: a reserved
name prints `builtin: <name>` or a path inside the stdlib, and
`geblang resolve --explain <name>` lists any project file it hides as
`shadowed:`. The [standard library reference](stdlib/00-index.md) lists every
built-in module.

The `geblang` namespace is also reserved. `import geblang.X` resolves explicitly
and unambiguously to the built-in module `X` (whether native or stdlib):

Import syntax only: add these imports to code that uses the listed modules.
This block by itself performs no work.

```gb
import geblang.json as json;   /* always the built-in json */
import geblang.math;           /* always the built-in math */
```

`geblang.X` is only valid when `X` is a built-in; `import geblang.something` for
a non-built-in is an error. Resolution for ordinary (non-reserved) names is
unchanged: your own modules resolve from the program and package paths first,
then bundled stdlib, then `GEBLANG_PATH`.

### Native + stdlib dual-name modules

When a stdlib `.gb` module and a native module share the same canonical
name (e.g. `async.sync` ships as both a Go-side native primitive set
and a Geblang stdlib of wrapper classes), the resolver picks the
stdlib externally and the native internally:

- `import async.sync` from user code returns the stdlib module. Method
  calls that miss the stdlib's exports fall back to the native
  registry, so both the classes and the underlying free functions are
  reachable through one alias.
- The stdlib's own `import async.sync as native;` (inside `module
  async.sync;`) resolves to the native module so the wrapper can call
  its primitives.

The two surfaces of a bundled dual-name module are always disjoint, so
a member resolves the same way on both runtimes.

## Supporting several Geblang versions

A program or package can run on several Geblang versions by checking what the
running version has. Prefer checking for the feature itself; compare version
numbers only when nothing else tells the versions apart.

### Check whether something exists

| To check for | Use |
|--------------|-----|
| a function in an imported module | `reflect.function("math.sqrt") != null` |
| a class | `reflect.class("http.Client") != null` |
| an interface | `reflect.interface("log.LogInterface") != null` |
| an imported module | `reflect.module("math") != null` |
| any member of an imported module | `dir(math).contains("sqrt")` |
| a method of a value | `dir(value).contains("upper")` |

<!-- doctest:run -->
```gb
import io;
import math;
import reflect;

io.println(reflect.function("math.sqrt") != null);
io.println(reflect.function("math.warpSpeed") != null);
io.println(reflect.class("Widget") != null);
io.println(dir(math).contains("sqrt"));
io.println(dir("text").contains("upper"));
```

```text
true
false
false
true
true
```

Calling a member that does not exist, as in `math.warpSpeed(1)`, is an error
before the program runs, even inside an `if` that checks for it. Call the value
that `reflect.function` returns instead.

### Provide a missing function

`??` picks the built-in function when there is one, and your own when there is
not. Keep these in one module, so the rest of the program imports that:

<!-- doctest:file compat.gb -->
```gb
module compat;
import math;
import reflect;

func clampFallback(int value, int low, int high): int {
    if (value < low) {
        return low;
    }
    return value > high ? high : value;
}

export let clamp = reflect.function("math.clampInt") ?? clampFallback;
```

<!-- doctest:run -->
```gb
import compat;
import io;

io.println(compat.clamp(12, 0, 10));
```

```text
10
```

### Use a module that may be missing

An import inside a function runs when the function does, so a missing module can
be caught:

<!-- doctest:run -->
```gb
import io;

func hasModule(): bool {
    try {
        import teleport;
        return true;
    } catch (Error e) {
        return false;
    }
}

io.println(hasModule());
```

```text
false
```

Code that needs newer syntax goes in its own file. Import that file inside the
branch that needs it, and older versions never read it. `geblang check` follows
the import whichever branch it is in, so run the check on the newest version
you support.

### Compare versions

`sys.version()` is the running Geblang version, and the
[`semver` module](stdlib/20-utilities.md#semver---version-comparison) compares
versions by number, so `1.10` is newer than `1.9`:

<!-- doctest:run -->
```gb
import io;
import semver;
import sys;

if (semver.satisfies(sys.version(), ">=1.54 <2.0")) {
    io.println("supported");
}
io.println(semver.compare("1.9.0", "1.10.0"));
```

```text
supported
-1
```

Both were added in 1.54.0. From 1.46.0, `sys.appInfo()["runtime"]` holds the same
version string.

## Project Layout

Geblang does not impose a layout. Start with the smallest shape that fits and
move to the next one when the code asks for it; each shape below keeps working
as the project grows into the next.

### A script

One file and no manifest. Run it with `geblang run hello.gb`. Imports reach
built-in modules and files beside the script.

```text
hello.gb
```

### A package with flat modules

When the program outgrows one file, run `geblang init` to write a
`geblang.yaml` and keep one module per concern in `src/`. The entry point stays
thin: it reads arguments, wires the modules together and calls into them, so
the rest of the program can be imported and tested without running it.

```text
geblang.yaml       # name: tally, source: src
src/
  main.gb          # module main; export func main(list<string> args): int
  counter.gb       # module counter;
  report.gb        # module report;
tests/
  counter_test.gb  # import counter;
```

`geblang run -m main` calls the exported `main`, and `geblang test tests/` runs
the tests. A short module name works only while it differs from every built-in
module: `module config;` in `src/config.gb` loses `import config` to the
built-in `config` module, and `config`, `log`, `http`, `web` and the other
[reserved names](#reserved-built-in-module-names) are taken. `geblang resolve
NAME` prints `builtin: NAME` or a stdlib path for a reserved name.

### A package with namespaced modules

Naming every module under the package namespace, the `name` in `geblang.yaml`,
removes the collision for good and is the better default for anything you
publish or expect to grow: `src/config.gb` declares `module tally.config;` and
is imported as `import tally.config as config;`, from `src/` and from `tests/`
alike. A short declaration such as `module config;` in a package is also
reachable by its full name, `tally.config`.

### Subdirectories by concern

As the domain grows, group modules into directories by concern. The directory
becomes part of the module name, which must carry the namespace:
`module web.routes;` is rejected because `web` is reserved, while
`module expense.web.routes;` is fine.

```text
geblang.yaml       # name: expense
src/
  main.gb          # module main;
  config.gb        # module expense.config;
  domain/
    expense.gb     # module expense.domain.expense; classes and domain rules
  storage/
    repository.gb  # module expense.storage.repository; persistence
  web/
    routes.gb      # module expense.web.routes; HTTP route registration
tests/
  domain/
    expense_test.gb
  storage/
    repository_test.gb
```

Name directories after what the code is about, such as `domain`, `storage` or
`billing`, rather than one directory per kind of file, and keep each module
small enough to read in one sitting. `examples/expense_tracker/` is a small
multi-module application.

### Where tests go

`geblang test DIR` runs every `*_test.gb` file under `DIR`. A separate `tests/`
directory, mirroring `src/`, keeps test files out of the source tree; a
`counter_test.gb` beside `counter.gb` also works and suits small packages.

Helpers that only tests use, such as fixtures or a schema loader, live in
`tests/` under the `<package>.tests` namespace:

```text
tests/
  fixtures.gb        # module tally.tests.fixtures;
  support/db.gb      # module tally.tests.support.db;
  counter_test.gb    # import tally.tests.fixtures as fixtures;
```

These names resolve only for code that starts inside `tests/`: a test file, a
helper, or a script run as `geblang run tests/try.gb`. A program that starts in
`src/` cannot import them, and `geblang build`, which resolves from the package
directory, never includes them. Test files are never bundled either:
`geblang build` includes only the modules the entry point imports.

### Several packages

When parts of a project need their own manifests, versions or dependencies,
such as a shared domain package used by an API and a worker, make it a
[workspace](#workspaces) of packages, each with one of the layouts above.
