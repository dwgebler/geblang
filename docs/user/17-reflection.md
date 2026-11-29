# Reflection

Reflection lets a program inspect its own types, classes, functions, and
metadata at runtime. Geblang's reflection surface is built into the language
(`typeof`, the `.type` shorthand, `instanceof`) and the `reflect` module.
Everything described here works at runtime and behaves identically on both
execution backends (the bytecode VM, which `geblang run`, `geblang test` and
`geblang build` use, and the tree-walking evaluator behind `--disable-vm`).

Reflection is what makes Geblang's metadata-driven features possible: decorators
are inspectable rather than erased, generics are reified, and frameworks can
discover classes, read their fields and decorators, and bind request data to
typed handler parameters without any framework syntax in the language itself.

```gb
import reflect;
```

Like every module, `reflect` must be imported before use.

Name lookups such as `reflect.function("math.sqrt")` and
`reflect.class("http.Request")` resolve the first segment against the
program's imports, so the named module must be imported too; without the
import the lookup returns `null`. `geblang check` counts such a lookup as a
use of the import.

## Type introspection

`typeof(x)` returns the runtime type name of any value as a string:

```gb
import io;

io.println(typeof(42));        # int
io.println(typeof("hi"));      # string
io.println(typeof([1, 2, 3])); # list
io.println(typeof(3.14));      # decimal
```

Every value also carries a `.type` shorthand that returns the same name:

```gb
let x = 42;
io.println(x.type);   # int
```

For a richer type value (rather than a bare name string), use
`reflect.typeOf`, which returns a `Type` value:

```gb
io.println(reflect.typeOf(42));         # int
io.println(reflect.typeOf("hi"));       # string
io.println(reflect.typeOf([1, 2, 3]));  # list
```

### instanceof

`instanceof` tests whether a value is an instance of a class, a subclass, or an
implementer of an interface:

```gb
interface Greeter {
    func greet(): string;
}

class Animal {
    string name;
    func Animal(string name) {
        this.name = name;
    }
}

class Dog extends Animal implements Greeter {
    func Dog(string name) {
        parent(name);
    }
    func greet(): string {
        return "Woof";
    }
}

let d = Dog("Rex");
io.println(d instanceof Dog);      # true
io.println(d instanceof Animal);   # true (subclass)
io.println(d instanceof Greeter);  # true (implements)
```

### Reified generics

Generic type parameters are reified, so `instanceof` can test the element type
of a parameterized collection - and, with the same invariant model, the
recorded bindings of a user generic class instance:

```gb
let xs = [1, 2, 3];
io.println(xs instanceof list<int>);     # true
io.println(xs instanceof list<string>);  # false

class Box<T> {
    T value;
    func Box(T v) {
        this.value = v;
    }
}

let b = Box<string>("hi");
io.println(b instanceof Box<string>);    # true
io.println(b instanceof Box<int>);       # false
```

`reflect.typeBindings(value)` returns a dict mapping each type parameter name to
the concrete type it was bound to. This is how generic containers, validators,
and wrappers discover what they were parameterized with:

```gb
class Box<T> {
    T value;
    func Box(T v) {
        this.value = v;
    }
}

let b = Box<int>(5);
io.println(reflect.typeBindings(b));   # {"T": "int"}
```

## Looking things up by name or value

`reflect.class`, `reflect.function`, and `reflect.module` each accept either a
name string or a value of the matching kind, and return the corresponding
reflectable target (or `null` when nothing resolves):

```gb
class Dog {
    func Dog() {}
}

let d = Dog();

let byName  = reflect.class("Dog");   # look up by name
let byValue = reflect.class(d);       # extract the class from an instance

io.println(reflect.className(byName));   # Dog
io.println(reflect.className(byValue));  # Dog
```

A class name string is resolved as follows:

- A bare name (`"Dog"`) finds a class in the calling module first (its own
  classes and `from` imports), then in the entry script, then in the other
  loaded modules in alphabetical order of their canonical names. Every lookup
  gives the same answer on both runtimes, but when several modules declare
  the name the alphabetical winner may not be the class you meant; prefer one
  of the forms below.
- `"module.Class"` with a module's canonical name (`"shapes.Widget"`) finds
  the class that module declares, exported or not, even when the calling
  module never imported it.
- When the prefix is an import name in the calling scope (`import shapes as
  geo;` then `"geo.Widget"`), only that module's exports are visible.
- An import alias belongs to the module that wrote it. A framework that reads
  a type such as `geo.Widget` from your code cannot look it up by that string;
  it should use the resolved `class` that `reflect.parameters`,
  `reflect.fields`, `reflect.constructors` and `reflect.returnClass` report.

`reflect.function(name)` returns an inspectable handle for a top-level function.
Pass the handle to `reflect.parameters`, `reflect.returnType`,
`reflect.decorators`, and the other introspection calls below:

```gb
func helper(int n, string s = "a"): int {
    return n;
}

let f = reflect.function("helper");
io.println(reflect.returnType(f));    # int
io.println(reflect.parameters(f));    # [{... "name": "n" ...}, {... "name": "s" ...}]

io.println(reflect.function("missing"));   # null
```

### Reflecting over imported native modules

`reflect.module("name")` resolves an imported module by its string name.
`reflect.class` resolves a native module's class exports using the
`module.Class` form:

```gb
import http;
import io;
import reflect;

let request = reflect.class("http.Request");
io.println(reflect.className(request));   # Request
```

`reflect.function` also resolves a native module's functions. The
result is a first-class callable, the same value `math.sqrt` produces as an
expression. Unknown members return `null`:

```gb
import math;
import io;
import reflect;

let sqrt = reflect.function("math.sqrt");
io.println(sqrt(16.0));                       # 4
io.println(reflect.function("math.nope"));    # null
```

Native functions carry no source-level metadata, so structural calls such as
`reflect.parameters` or `reflect.location` report nothing useful for them;
they resolve and call.

## Class reflection

Given a class value (from `reflect.class`, an instance, or a class name used
directly), these calls report its structure. Field and method listings cover the
class's own declared members; inherited members live on the parent class, which
you can reach with `reflect.parent`. `reflect.fields` can also include inherited
fields (see below). The examples in this section and in
[Instances and fields](#instances-and-fields) build on these declarations:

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
io.println(reflect.className(Dog));   # Dog
```

`reflect.fields(class)` returns one dict per declared field, sorted by name,
each with `name`, `type`, `nullable`, `hasDefault`, `doc`, `decorators`,
`class` and `elementClass`. `hasDefault` is `true` when the field declares an
initial value, literal or computed (`int count = 0;`). A docblock (a `##` line comment or a `/** ... */`
block) written immediately before a field is surfaced as its `doc` string;
fields without one report `doc` as `null`:

```gb
class Pet {
    /** the breed, or null if unknown */
    ?string breed;
}

io.println(reflect.fields(Pet));
# [{"class": null, "decorators": [], "doc": "the breed, or null if unknown", "elementClass": null, "hasDefault": false, "name": "breed", "nullable": true, "type": "?string"}]
```

`class` and `elementClass` are described under
[parameter metadata](#parameter-metadata); a field's type is resolved in the
module that declares the field.

`reflect.fields(class, inherited: true)` also lists inherited fields:
the class's own fields first, then each ancestor's, nearest first, each group
sorted by name. A field redeclared lower in the chain appears once, from the
class that redeclares it. Every entry gains `declaringClass`, the class that
declares the field. Ancestors in other modules are included. Without the flag
(or with `inherited: false`) the result is unchanged.

```gb
for (f in reflect.fields(Dog, inherited: true)) {
    io.println("${f["name"]} ${reflect.className(f["declaringClass"])}");
}
# breed Dog
# legs Animal
# name Animal
```

`reflect.methods(class)` returns the names of the class's own methods:

```gb
io.println(reflect.methods(Dog));   # ["greet"]
```

`reflect.method(classOrInstance, name)` finds an own or inherited method,
including across module boundaries. Passing an instance returns a bound callable.
`reflect.staticMethod(class, name)` also searches ancestors and returns a callable
that selects the matching overload. Both return `null` for a missing name.
`reflect.staticMethods(class)` lists only the class's own static methods.

`reflect.constructors(class)` returns one entry per constructor overload, each a
list of parameter dicts (see [parameter metadata](#parameter-metadata) below):

```gb
io.println(reflect.constructors(Dog));
# [[{"class": null, "elementClass": null, "hasDefault": false, "name": "name", "type": "string", "variadic": false},
# {"class": null, "elementClass": null, "hasDefault": false, "name": "breed", "type": "?string", "variadic": false}]]
```

`reflect.parent(class)` returns the parent class name as a string, or `null`
when the class has no parent. `reflect.interfaces(class)` returns the names of
the interfaces the class implements:

```gb
io.println(reflect.parent(Dog));       # Animal
io.println(reflect.parent(Animal));    # null
io.println(reflect.interfaces(Dog));   # ["Greeter"]
```

`reflect.parentClass(class)` returns the parent class itself,
resolved in the module that declares the child, so it is the right class even
when the parent was written through an import alias or another module declares
a class with the same name. A parent exported by a built-in module, such as
`test.Test`, is returned as that class. It returns `null` for a class with no
parent and for the built-in error classes such as `Error`. Walk a hierarchy with it rather than
`reflect.class(reflect.parent(c))`:

```gb
let current = Dog;
while (current != null) {
    io.println(reflect.className(current));   # Dog, then Animal
    current = reflect.parentClass(current);
}
```

### Parameter metadata

`reflect.parameters(function)` returns one dict per parameter. Each entry has
`name`, `type` (the type as written, with `type` aliases resolved), `hasDefault`, `variadic`, `class` and
`elementClass`, plus `decorators` when the parameter has any.
`reflect.returnType(function)` returns the declared return type, including its
type arguments (`list<int>`, `?Box<string>`):

```gb
func handler(int id, string name = "anon"): string {
    return name;
}

io.println(reflect.parameters(handler));
# [{"class": null, "elementClass": null, "hasDefault": false, "name": "id", "type": "int", "variadic": false},
# {"class": null, "elementClass": null, "hasDefault": true, "name": "name", "type": "string", "variadic": false}]

io.println(reflect.returnType(handler));   # string
```

`class` and `elementClass` give the class the type names, resolved in
the module that declares the function, so import aliases, `from` imports and
unexported classes all resolve even when the caller is another module:

- `class` is the class for `Widget`, `?Widget`, `geo.Widget` or `Box<int>`
  (the generic class `Box`).
- `elementClass` is the element class for `list<Widget>`, `set<Widget>` and
  `Widget[]`.
- Both are `null` for primitives, `dict`, unions, function types and type
  parameters.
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

```gb
# in shapes.gb: export class Widget { string id; }
import shapes as geo;

func save(geo.Widget w, list<geo.Widget> batch): void {}

let params = reflect.parameters(save);
io.println(params[0]["class"] == geo.Widget);          # true
io.println(params[1]["elementClass"] == geo.Widget);   # true
```

A framework that binds request bodies or builds schemas should read `class`
rather than calling `reflect.class(p["type"])`: the alias `geo` only exists in
the module that imported it.

`reflect.returnClass(function)` returns `{class, elementClass}` for the
declared return type, resolved the same way.

The same shape is produced for class fields (`reflect.fields`), constructors
(`reflect.constructors`), and methods, so framework code can walk parameters
uniformly.

### Enumerating classes

`reflect.classes()` takes no arguments and returns a list of every class
declared in the program. Frameworks use it to scan for classes carrying a
particular decorator:

```gb
let all = reflect.classes();
io.println(all instanceof list);   # true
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

`reflect.setField(instance, name, value)` writes a named field. It accepts a
field that was not declared, which is what dynamic binding code (PATCH-style
partial updates, deserializers) needs. A declared field keeps its type: a value
of the wrong type throws `TypeError`, exactly as a normal assignment does.
Unlike a normal assignment, `setField` ignores immutability: it writes to an
instance of an `@immutable` class and to a locked set-once field. Treat it as
an escape hatch for code that builds objects, not as a way to change values
that callers rely on staying fixed.

```gb
reflect.setField(d, "name", "Fido");
io.println(d.name);   # Fido
```

## Decorators and metadata

Decorators in Geblang are inspectable, not erased. `reflect.decorators(target)`
returns the decorator metadata attached to a function, class, method, or field.
Each entry carries the decorator `name`, its positional `args`, its `namedArgs`,
the `target` kind, and the source `line` / `column`:

```gb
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

All three accept any function value, however it was obtained. A function
passed as an argument or stored in a variable keeps its decorators, a function
literal or closure reports none, and an overloaded function lists the
decorators of every overload, each tagged with its `overload` index. Any other
value is an error.

A decorator can act as pure metadata for reflection, as a callable wrapper, or
both. See [Functions and callables](05-functions-callables.md#decorators) for
how to define and apply decorators.

Since 1.44.0, arguments can hold class, interface and enum references or function
literals, including inside lists and dictionaries. They resolve in the module
that declares the decorated item. Field, parameter, constructor and interface
reflection use that same scope and report invalid arguments. See
[Type and function arguments](06-classes-interfaces.md#type-and-function-arguments).

## Docblocks

A docblock written immediately before a declaration is retained and readable at
runtime. A docblock is either a run of `##` line comments or a `/** ... */`
block placed directly above the declaration.

`reflect.doc(target)` returns the raw docblock string for a function, method,
class, or interface, or `null` when it has none:

```gb
/** Greets a person by name. */
func greet(string name): string {
    return "hi " + name;
}

io.println(reflect.doc(greet));   # Greets a person by name.
```

`reflect.docs(target)` returns the same text parsed into a dict with `text` (the
full docblock), `summary` (the first non-empty line), `body` (everything after
the summary), and `lines` (the raw lines):

```gb
io.println(reflect.docs(greet)["summary"]);   # Greets a person by name.
```

Field docblocks are surfaced separately, through the `doc` key of each
`reflect.fields` entry (see [Class reflection](#class-reflection) above).

## Modules

`reflect.module("name")` resolves an imported module by name. `reflect.exports`,
`reflect.location`, and friends accept the resulting module value.

`reflect.exports(module)` lists, sorted, the names a user module exports:
functions, classes, enums, interfaces and `let` values. Type aliases are not
listed:

```gb
# in mymod.gb:
# export func add(int a, int b): int { return a + b; }
# export func sub(int a, int b): int { return a - b; }
# export class Thing { int n; func Thing(int n) { this.n = n; } }

import mymod;
import io;
import reflect;

let m = reflect.module("mymod");
io.println(reflect.exports(m));   # ["Thing", "add", "sub"]
```

`reflect.location(target)` returns the source position of a function, class
or interface declaration as `{module, line, column}`, or `null` when no position was
recorded:

```gb
let cls = reflect.class("Thing");
io.println(reflect.location(cls)["line"]);   # the line Thing was declared on
```

Function literals and capturing closures report the position of their `func`
token. Bound, static and inherited method values report the original method's
declaring module and position, including when reflected from another module.
Native functions without source metadata return `null`.

## dir: the lightweight companion

`dir(value)` is a lighter-weight tool for listing the methods available on a
value. It returns a sorted list of names and works on instances, primitives, and
modules:

```gb
io.println(dir([1, 2, 3]).contains("push"));   # true
io.println(dir("hi").contains("upper"));        # true
```

`reflect.methods` and `dir` overlap for listing callable members; reach for
`reflect.methods` when you are already inside a reflection workflow, and `dir`
for quick interactive exploration. See [Syntax basics](02-syntax-basics.md) for
the introduction to `dir` and `typeof`.

## What is and isn't reflectable

- **User classes, functions, fields, and methods** are fully reflectable:
  structure, parameters, decorators, and locations are all available.
- **Decorators** are inspectable metadata, not erased.
- **Docblocks** are retained: `reflect.doc` / `reflect.docs` expose the comment
  written above a function, method, class, or interface, and each
  `reflect.fields` entry carries its field's `doc`.
- **Generics** are reified: `instanceof list<int>` and `reflect.typeBindings`
  resolve concrete type arguments at runtime.
- **Native module class exports** are reflectable via the `module.Class` form
  (`reflect.class("http.Request")`).
- **Native module functions** resolve to first-class callables
  (`reflect.function("math.sqrt")`, 1.16.0). They carry no source-level
  structure, so parameter and location introspection reports nothing for them.
- **Field and method listings cover a class's own declared members.** Inherited
  members live on the parent class, reachable with `reflect.parent`.
