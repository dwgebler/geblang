# Reflecting on classes

<!-- docsite:split-from 17-reflection.md -->

A program can ask what a class contains: its fields, methods, parents, decorators
and documentation. Libraries use this to fill objects from data, register handlers
or build documentation. [Reflection](17-reflection.md) covers the basics, such as
finding a value's type and looking a class up by name.

| You want to | See |
|---|---|
| List a class's fields, methods or parents | [Class reflection](#class-reflection) |
| Read a function's parameters | [Parameter metadata](#parameter-metadata) |
| Find all classes of a kind | [Enumerating classes](#enumerating-classes) |
| Read an enum's cases | [Enum declarations](#enum-declarations) |
| Read or set a field by name | [Instances and fields](#instances-and-fields) |
| Read decorators | [Decorators and metadata](#decorators-and-metadata) |
| Read documentation comments | [Docblocks](#docblocks) |

## Class reflection

Given a class value (from `reflect.class`, an instance, or a class name used
directly), these calls report its structure. Field and method listings cover the
class's own declared members; inherited members live on the parent class, which
you can reach with `reflect.parent`. `reflect.fields` can also include inherited
fields (see below). The examples in this section and in
[Instances and fields](#instances-and-fields) build on these declarations:

Shared declarations: place these above the class and instance reflection
fragments below, in the same script. The imports are used by those later
calls.

```gb
import io;
import reflect;

interface Greeter {
    func greet(): string;
}

@immutable
class Animal {
    string name;
    int legs = 4;
    func Animal(string name) {
        this.name = name;
    }
    func describe(): string {
        return this.name;
    }
}

class Dog extends Animal implements Greeter {
    ?string breed;
    func Dog(string name, ?string breed) {
        parent(name);
        this.breed = breed;
    }
    func greet(): string {
        return "Woof";
    }
}
```

`reflect.className(target)` returns the class name as a string. For an
interface it returns the interface's declared name:

```gb
import io;
import reflect;

io.println(reflect.className(Dog));   # Dog
```

`reflect.fields(class)` returns one dict per declared field, sorted by name,
each with `name`, `type`, `position`, `nullable`, `hasDefault`, `doc`,
`decorators`, `class`, `elementClass` and `valueClass`. `hasDefault` is `true` when the field declares an
initial value, literal or computed (`int count = 0;`). `type` is the field's
type as written; `nullable` is `true` when that type admits `null`, including
through an alias such as `type MaybeNum = ?Num;`. A docblock (a `##` line comment or a `/** ... */`
block) written immediately before a field is surfaced as its `doc` string;
fields without one report `doc` as `null`:

```gb
import io;
import reflect;

class Pet {
    /** the breed, or null if unknown */
    ?string breed;
}

io.println(reflect.fields(Pet));
# [{"class": null, "decorators": [], "doc": "the breed, or null if unknown", "elementClass": null, "hasDefault": false, "name": "breed", "nullable": true, "position": 0, "type": "?string", "valueClass": null}]
```

`position` is the field's place in the class body, counted from 0, so sorting by
it gives the declared order. Fields that come from interfaces follow the class's
own. With `inherited: true` each class counts its own fields from 0:

<!-- doctest:run -->
```gb
import io;
import reflect;

class Booking {
    string venue = "";
    int seats = 1;
    string contact = "";
}

let fields = reflect.fields(Booking);
io.println(fields.map((any f) => f["name"]));
let declared = fields.sorted((any a, any b) => (a["position"] as int) - (b["position"] as int));
io.println(declared.map((any f) => f["name"]));
```

```text
["contact", "seats", "venue"]
["venue", "seats", "contact"]
```

`class`, `elementClass`, `valueClass` and `typeArguments` are described under
[parameter metadata](#parameter-metadata); a field's type is resolved in the
module that declares the field. Fields a class gains from the interfaces it
implements, including those declared on their parent interfaces, are listed
with the class's own.

`reflect.fields(class, inherited: true)` also lists inherited fields:
the class's own fields first, then each ancestor's, nearest first, each group
sorted by name. A field redeclared lower in the chain appears once, from the
class that redeclares it. Every entry gains `declaringClass`, the class that
declares the field. Ancestors in other modules are included. Without the flag
(or with `inherited: false`) the result is unchanged.

```gb
import io;
import reflect;

for (f in reflect.fields(Dog, inherited: true)) {
    io.println("${f["name"]} ${reflect.className(f["declaringClass"])}");
}
# breed Dog
# legs Animal
# name Animal
```

`reflect.methods(class)` returns the names of the class's own methods:

```gb
import io;
import reflect;

io.println(reflect.methods(Dog));   # ["greet"]
```

The list includes the interface defaults the class (or enum) adopts from the
interfaces it implements, including defaults inherited through interface
`extends` and from interfaces declared in other modules. Methods and defaults
inherited from a parent class are not listed; `dir(value)` lists those.
Names keep the spelling they were declared with, for an enum's methods as for
a class's. Passing an instance lists its class's methods, and passing an enum
variant (`reflect.methods(Colour.Red)`) lists its enum's methods, including for
an enum declared in another module.

`reflect.method(target, name)` (a class, instance, enum or enum variant) finds an own or inherited method,
including across module boundaries. Passing an instance, or an enum variant, returns a bound function
that renders as `<func name>`, has `typeof` `func`, accepts named arguments, and
answers `reflect.parameters` and `reflect.doc` like the method itself; this
holds for an interface default the class inherits too. Built-in modules accept
it wherever they take a function, such as an `http.listen` handler. For a decorated method,
every value `reflect.method` or `reflect.staticMethod` returns calls through
the decorator chain exactly as a direct call does, and `reflect.parameters` and
`reflect.returnType` report the method's declared signature, not the
wrapper's.
`reflect.staticMethod(class, name)` also searches ancestors and returns a callable
that selects the matching overload. Both return `null` for a missing name.
For an overloaded name, the bound callable from `reflect.method(instance,
name)`, the unbound one from `reflect.method(class, name)` and the one from
`reflect.staticMethod` select the overload on every call, with positional,
named or spread arguments, like the plain method value `instance.name`.

Passing a class to `reflect.method` returns the unbound method: also a `func`
rendered `<func name>`, with the method's own `reflect.parameters` and
`reflect.doc`, that takes the receiver as its first argument and the method's
arguments (positional or named) after it. The call dispatches on the receiver,
so a subclass override runs, as an ordinary method call would. A receiver that
is not an instance of the reflected class (or of a subclass) raises a
`TypeError`. The name `"~ClassName"` finds the class's own destructor the same
way, with its doc comment and decorators; calling it also runs the parents'
destructors, as `del` does. Static methods are found with
`reflect.staticMethod`, not `reflect.method`:

```gb
import io;
import reflect;

class Counter {
    int base = 10;
    func add(int n, int extra = 0): int {
        return this.base + n + extra;
    }
}

let add = reflect.method(Counter, "add");
io.println(add);                            # <func add>
io.println(add(Counter(), 3));              # 13
io.println(add(Counter(), 3, extra: 2));    # 15
add(5, 3);   # TypeError: Counter.add expects a Counter instance as its first argument, got int
```

Passing an enum works the same way: the method (own or an adopted interface
default) takes a variant of that enum first, and any other first argument
raises a `TypeError`:

```gb
import io;
import reflect;

enum Colour {
    Red,
    Green;

    func tag(string prefix, int n = 1): string {
        return "${prefix}${this.variant}${n}";
    }
}

let tag = reflect.method(Colour, "tag");
io.println(tag(Colour.Green, "#"));        # #Green1
io.println(tag(Colour.Red, "#", n: 2));    # #Red2
tag("Red", "#");   # TypeError: Colour.tag expects a Colour variant as its first argument, got string
```

Bound, unbound and static reflected methods raise the same argument errors as
calling the method value (`Counter().add`): a `TypeError` naming the parameter
for a wrong argument type (`Counter.add expects int for parameter 'n', got
string`), `Counter.add missing argument n` for a missing one, and `Counter.add
expects at most 2 arguments, got 3` for too many. An overloaded method with no
matching overload raises `no matching overload for Counter.add`.
An overloaded static reflected with `reflect.staticMethod` also renders as
`<func name>`, and its miss names the class it was reflected from, so
`reflect.staticMethod(B, "s")` for a `B` that inherits all of `A.s` raises
`no matching overload for B.s`, as the call `B.s(...)` does. The value is the
static method value itself: `reflect.staticMethod(A, "s") is A.s` (and `==`)
is `true`, and the two are the same dict or set key.
`reflect.staticMethods(class)` lists only the class's own static methods.

`reflect.constructors(class)` returns one entry per constructor overload, each a
list of parameter dicts (see [parameter metadata](#parameter-metadata) below):

```gb
import io;
import reflect;

io.println(reflect.constructors(Dog));
# [[{"class": null, "elementClass": null, "hasDefault": false, "name": "name", "type": "string", "valueClass": null, "variadic": false},
# {"class": null, "elementClass": null, "hasDefault": false, "name": "breed", "type": "?string", "valueClass": null, "variadic": false}]]
```

`reflect.parent(class)` returns the parent class name as a string, or `null`
when the class has no parent. `reflect.interfaces(class)` returns the names of
the interfaces the class implements:

```gb
import io;
import reflect;

io.println(reflect.parent(Dog));       # Animal
io.println(reflect.parent(Animal));    # null
io.println(reflect.interfaces(Dog));   # ["Greeter"]
```

`reflect.parentClass(class)` returns the parent class itself,
resolved in the module that declares the child, so it is the right class even
when the parent was written through an import alias or another module declares
a class with the same name. A parent exported by a built-in module, such as
`test.Test`, is returned as that class. A built-in error parent is returned as
its class value, so for `class AppErr extends RuntimeError {}`
`reflect.parentClass(AppErr) == RuntimeError`, and the built-in classes
continue the walk: `reflect.parentClass(RuntimeError)` is `Error` and
`reflect.parentClass(TimeoutError)` is `IOError`. It returns `null` for a
class with no parent, including `Error` and `FatalError`. Every class of such
a walk can be passed to `reflect.methods`, `reflect.interfaces`,
`reflect.fields` and the other class reflection calls; the built-in error
classes report none. Walk a hierarchy with it rather than
`reflect.class(reflect.parent(c))`:

```gb
import io;
import reflect;

let current = Dog;
while (current != null) {
    io.println(reflect.className(current));   # Dog, then Animal
    current = reflect.parentClass(current);
}
```

### Passing an instance instead of its class

`reflect.className`, `reflect.parent`, `reflect.parentClass`,
`reflect.methods`, `reflect.fields`, `reflect.interfaces`,
`reflect.staticMethods`, `reflect.constructors`, `reflect.staticMethod`,
`reflect.location`, `reflect.doc` and `reflect.docs` accept an instance in
place of a class and answer for the instance's class, whether that class is
declared in this module or another, is generic, or is a subclass: for the
declarations above, `reflect.constructors(Dog("Rex", null))` is the same as
`reflect.constructors(Dog)`, `reflect.staticMethod(obj, name)` is
`reflect.staticMethod(reflect.class(obj), name)`, and `reflect.doc(obj)` is the
class's docblock. `reflect.class(obj)` returns that class, and
`reflect.method(obj, name)` is the exception that keeps the instance: it
returns the method bound to `obj`. `reflect.isBuiltin`, `reflect.decorators`,
`reflect.hasDecorator` and `reflect.decorator` take the class itself and raise
for an instance; pass `reflect.class(obj)` to them. A value that is neither a
class nor an instance, such as `reflect.constructors(42)`, raises.

An enum variant stands in for its enum the same way for `reflect.doc`,
`reflect.docs`, `reflect.location` and `reflect.methods`: `reflect.doc(Color.Red)`
is the docblock of `Color`, and `reflect.location(Color.Red)` is where `Color`
is declared.

An error value is an instance of its error class for reflection, whether it
was constructed, caught, or received from another module. The calls above, and
`reflect.class`, answer for that class: `reflect.parent(AppErr("x"))` is `"RuntimeError"` and
`reflect.parentClass(AppErr("x")) == RuntimeError`, and an instance of a
built-in error class reflects as that built-in class
(`reflect.parentClass(ValueError("x")) == Error`). An instance of a user
error class binds `reflect.method` and answers `reflect.getField`,
`reflect.setField` and `reflect.typeBindings` as any instance does.
Calls that take only a class, such as `reflect.isBuiltin` and
`reflect.decorators`, reject an error value as they reject any instance.

### Function names (1.51.0)

`reflect.functionName(function)` returns the declared name of a function,
method or static method, local or imported, own or inherited. A module
function's name is unqualified (`println` for `io.println`). An anonymous
function gives `null`. A function replaced by a wrapping decorator keeps its
declared name. Any value that is not a function or method raises.

```gb
import io;
import reflect;

func handler(int id): string {
    return "${id}";
}

callable held = handler;
io.println(reflect.functionName(held));                        # handler
io.println(reflect.functionName(io.println));                  # println
io.println(reflect.functionName(func(int x): int { return x; }));   # null
```

### Parameter metadata

`reflect.parameters(function)` returns one dict per parameter. Each entry has
`name`, `type` (the type as written, with `type` aliases resolved), `hasDefault`, `variadic`, `class`,
`elementClass` and `valueClass`, plus `decorators` when the parameter has any and
`typeArguments` when its type is a generic class with type arguments.
`reflect.returnType(function)` returns the declared return type, including its
type arguments (`list<int>`, `?Box<string>`), with `type` aliases resolved the
same way. An imported alias, whether `from`-imported, renamed or qualified by
its module, reflects as its target:

```gb
import io;
import reflect;

func handler(int id, string name = "anon"): string {
    return name;
}

io.println(reflect.parameters(handler));
# [{"class": null, "elementClass": null, "hasDefault": false, "name": "id", "type": "int", "valueClass": null, "variadic": false},
# {"class": null, "elementClass": null, "hasDefault": true, "name": "name", "type": "string", "valueClass": null, "variadic": false}]

io.println(reflect.returnType(handler));   # string
```

A function signature type reflects in its canonical form: parameter names are
dropped and `function` or `callable` is spelled `func`. The same form appears
in field types, interface method entries and nested types:

```gb
import io;
import reflect;

type Check = func(string text): bool;

func register(Check check, list<function(int n): int> steps): ?callable(): void {
    return null;
}

io.println(reflect.parameters(register).map((any p) => p["type"]));
# ["func(string): bool", "list<func(int): int>"]
io.println(reflect.returnType(register));   # ?func(): void
```

`class`, `elementClass` and `valueClass` give the class the type names, resolved in
the module that declares the function, so import aliases, `from` imports and
unexported classes all resolve even when the caller is another module:

- `class` is the class for `Widget`, `?Widget`, `geo.Widget` or `Box<int>`
  (the generic class `Box`).
- `elementClass` is the element class for `list<Widget>`, `set<Widget>` and
  `Widget[]`.
- `valueClass` is the value class for `dict<string, Widget>` and
  `?dict<int, Widget>`. It is `null` when the value type is not itself a
  class, as in `dict<string, list<Widget>>`.
- All three are `null` for primitives, unions, function types and type
  parameters. `class` and `elementClass` are also `null` for `dict`.
- `typeArguments` is present only for a generic class with type arguments. It
  lists the class each argument names, or `null` for an argument that is not a
  class: `[Widget]` for `Box<Widget>`, `[null, Widget]` for `Pair<string, Widget>`.
  Fields and `reflect.returnClass` report it too.
- A class provided by a built-in module, such as `http.Request`, resolves like
  any other class. Use `reflect.isBuiltin(cls)` to tell it from a class
  declared in source, for example to skip classes that have no fields of
  their own to describe:

```gb
import http;
import io;
import reflect;

class Order {}

func handle(http.Request req, Order order): void {}

for (dict<string, any> p in reflect.parameters(handle)) {
    let cls = p["class"];
    if (cls != null && !reflect.isBuiltin(cls)) {
        io.println(reflect.className(cls));   # Order
    }
}
```

`reflect.isBuiltin(cls)` is `true` for classes the runtime provides (built-in
module classes such as `http.Request`, `http.Response` and `test.Test`) and
`false` for every class declared in Geblang source, including classes in other
modules and in the standard library's Geblang modules such as `pathlib.Path`.

Multi-file example: the companion module defines the qualified type being
reflected.

<!-- doctest:file shapes.gb -->
```gb
module shapes;

export class Widget {
    string id;
}
```

Save that module as `shapes.gb`, then run this sibling script:

<!-- doctest:run -->
```gb
import io;
import reflect;
import shapes as geo;

func save(geo.Widget w, list<geo.Widget> batch): void {}

let params = reflect.parameters(save);
io.println(params[0]["class"] == geo.Widget);          # true
io.println(params[1]["elementClass"] == geo.Widget);   # true
```

```text
true
true
```

A framework that binds request bodies or builds schemas should read `class`
rather than calling `reflect.class(p["type"])`: the alias `geo` only exists in
the module that imported it.

`reflect.returnClass(function)` returns `{class, elementClass, valueClass}` for the
declared return type, resolved the same way.

`reflect.resolveClass(scope, typeName)` resolves one class name the same way,
in the module that declares `scope` (a function, method, class or instance).
Use it for names taken out of a type string, such as the `t.Task` argument of
`CursorPage<t.Task>`; it returns `null` for anything that is not a plain class
name. See the [reflect module reference](stdlib/18-reflect-test.md#resolving-type-names-1490).
`reflect.resolveEnum(scope, typeName)` (1.49.0) does the same for an enum
name, such as a parameter typed with an enum imported under an alias. Like a
plain reference, both see a class or enum only once its declaration has run,
and return `null` for one declared further down the file before that point.

The same shape is produced for class fields (`reflect.fields`), constructors
(`reflect.constructors`), and methods, so framework code can walk parameters
uniformly.

### Enumerating classes

`reflect.classes()` takes no arguments and returns a list of every class
declared in the program. Frameworks use it to scan for classes carrying a
particular decorator. The entry file's classes come first, then each module's
in the order the modules started loading, each in declaration order. Classes
with the same name in different modules are all listed.

```gb
import io;
import reflect;

let all = reflect.classes();
io.println(all instanceof list);   # true
```

### Enum declarations

`reflect.enumCases(enum)` (1.49.0) lists an enum's variants in declared order.
Each entry is a dict with `name`, `value` (the backing value of a backed enum,
otherwise `null`) and `fields` (the payload types as written, `[]` for a
variant without a payload). `reflect.enumBacking(enum)` returns the backing
type, `"int"` or `"string"`, or `null` for an enum that is not backed. Both
accept a variant in place of its enum, and raise for any other value:

```gb
import io;
import reflect;

enum Status: int {
    Active = 1,
    Closed = 2
}

enum Shape {
    Circle(float),
    Dot
}

io.println(reflect.enumCases(Status));
# [{"fields": [], "name": "Active", "value": 1}, {"fields": [], "name": "Closed", "value": 2}]
io.println(reflect.enumCases(Shape)[0]);   # {"fields": ["float"], "name": "Circle", "value": null}
io.println(reflect.enumBacking(Status));   # int
io.println(reflect.enumBacking(Shape.Dot)); # null
```

## Instances and fields

`reflect.getField(instance, name)` reads a named field off an instance, and
returns `null` when the field is absent (no separate existence probe needed):

```gb
let d = Dog("Rex", "Lab");
io.println(reflect.getField(d, "name"));    # Rex
io.println(reflect.getField(d, "breed"));   # Lab
io.println(reflect.getField(d, "missing")); # null
```

`reflect.setField(instance, name, value)` writes a named field and returns the
instance. It accepts a field that was not declared, which is what dynamic
binding code (PATCH-style partial updates, deserializers) needs. A declared field keeps its type: a value
of the wrong type throws `TypeError`, exactly as a normal assignment does.
Unlike a normal assignment, `setField` ignores immutability: it writes to an
instance of an `@immutable` class and to a locked set-once field. Treat it as
an escape hatch for code that builds objects, not as a way to change values
that callers rely on staying fixed.

```gb
import io;
import reflect;

reflect.setField(d, "name", "Fido");
io.println(d.name);   # Fido
```

`reflect.reaches(root, target)` (1.53.3) returns `true` when `target` is
`root` or can be reached from it through list and set elements, dict keys and
values, the fields of instances, including inherited fields and fields whose
names start with `_`, and the fields of built-in errors, such as the `fields`
list of a `MissingFieldError` or the `line` of a `ParseError`. It also walks
the payload of an enum variant (`Res.Ok(items)`), the receiver of a bound
method value (`box.size`, `items.push`), and the variables a closure captures:
those it reads from an enclosing function or block, including `this` in a
lambda inside a method. Module-level variables are not captured, so a function
that reads one does not reach it. Each step compares with `is`, so a list is found
only when it is the same list, while numbers, strings and `null` match by type
and value. Cycles are followed once, and the walk ends when the target is
found or every reachable value has been visited.

```gb
import io;
import reflect;

let owner = [1];
let graph = {"items": [owner]};
graph["self"] = graph;
io.println(reflect.reaches(graph, owner));   # true
io.println(reflect.reaches(graph, [1]));     # false

func counterOver(list<int> items): func(): int {
    return func(): int { return items.length(); };
}

io.println(reflect.reaches(counterOver(owner), owner));   # true
io.println(reflect.reaches(owner.push, owner));           # true
```

## Decorators and metadata

Decorators in Geblang are inspectable, not erased. `reflect.decorators(target)`
returns the decorator metadata attached to a function, class, method, or field.
Each entry carries the decorator `name`, its positional `args`, its `namedArgs`,
the `target` kind, and the source `line` / `column`:

```gb
import io;
import reflect;

@tag("admin")
func handler(int id): string {
    return "";
}

io.println(reflect.decorators(handler));
# [{"args": ["admin"], "column": 1, "line": 1, "name": "tag",
# "namedArgs": {}, "overload": 0, "position": 0, "target": "function"}]
```

`reflect.hasDecorator(target, name)` reports whether a target carries a named
decorator, and `reflect.decorator(target, name)` returns that single decorator's
metadata dict (or `null` when absent):

```gb
import io;
import reflect;

@immutable
class Widget {
    func Widget() {}
}

io.println(reflect.hasDecorator(Widget, "immutable"));   # true
io.println(reflect.hasDecorator(Widget, "sealed"));      # false
io.println(reflect.decorator(Widget, "immutable"));
# {"args": [], "column": 1, "line": 1, "name": "immutable",
# "namedArgs": {}, "overload": 0, "position": 0, "target": "class"}
```

The name argument matches exactly, case included, as does the optional filter of
`reflect.decorators(target, name)`. For `@Get("/users")`,
`reflect.hasDecorator(target, "Get")` is `true` and
`reflect.hasDecorator(target, "get")` is `false`. A dotted decorator is matched
by its full name, such as `"Assert.email"`. To match names loosely, read
`reflect.decorators(target)` and compare the `name` fields yourself.

All three accept any function value, however it was obtained. A function
passed as an argument or stored in a variable keeps its decorators, a function
literal or closure reports none, and an overloaded top-level function lists the
decorators of every overload, each tagged with its `overload` index. Any other
value is an error.

An overloaded method or static method reports only its first overload's
decorators (`overload` 0), the overload `reflect.parameters` describes: the
first declared on the most-derived class that declares the name. This holds
however the value is reached, whether `obj.m`, `Cls.s`, `reflect.method(obj,
"m")`, `reflect.method(Cls, "m")` or `reflect.staticMethod(Cls, "s")`, and for
`reflect.hasDecorator` and `reflect.decorator` too. When that first overload is
undecorated, the list is empty even if a later overload has decorators.

A decorator can act as pure metadata for reflection, as a callable wrapper, or
both. See [Functions and callables](06b-decorators.md#decorators) for
how to define and apply decorators.

Since 1.44.0, arguments can hold class, interface and enum references or function
literals, including inside lists and dictionaries. They resolve in the module
that declares the decorated item. Field, parameter, constructor and interface
reflection use that same scope and report invalid arguments. See
[Type and function arguments](06b-decorators.md#type-and-function-arguments).

## Docblocks

A docblock written immediately before a declaration is retained and readable at
runtime. A docblock is either a run of `##` line comments or a `/** ... */`
block placed directly above the declaration.

`reflect.doc(target)` returns the raw docblock string for a function, method,
class, interface or enum, or `null` when it has none:

<!-- doctest:run -->
```gb
import io;
import reflect;

/** Greets a person by name. */
func greet(string name): string {
    return "hi " + name;
}

io.println(reflect.doc(greet));
```

Output:

```text
Greets a person by name.
```

`reflect.docs(target)` returns the same text parsed into a dict with `text` (the
full docblock), `summary` (the first non-empty line), `body` (everything after
the summary), and `lines` (the raw lines):

<!-- doctest:run -->
```gb
import io;
import reflect;

/**
 * Greets a person by name.
 * The name is not translated.
 */
func greet(string name): string {
    return "hi " + name;
}

let docs = reflect.docs(greet);
io.println(docs["summary"]);
io.println(docs["body"]);
```

Output:

```text
Greets a person by name.
The name is not translated.
```

The target is the declaration itself: an identifier, an imported member, or a
value holding one. A name string is not looked up, so `reflect.doc("Greeter")`
raises a `RuntimeError` on both runtimes, as do `reflect.docs`,
`reflect.interfaceMethods` and `reflect.interfaceParents` given a string. To
start from a name, resolve it first with `reflect.class`, `reflect.interface`
or `reflect.function`.

Field docblocks are surfaced separately, through the `doc` key of each
`reflect.fields` entry (see [Class reflection](#class-reflection) above).
