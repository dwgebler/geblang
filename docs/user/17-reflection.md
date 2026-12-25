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

Import syntax only: add these imports to code that uses the listed modules.
This block by itself performs no work.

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

`typeof(x)` returns the runtime type of any value as a `Type` value, which
prints as the type's name:

```gb
import io;

io.println(typeof(42));        # int
io.println(typeof("hi"));      # string
io.println(typeof([1, 2, 3])); # list
io.println(typeof(3.14));      # decimal
```

Every value also carries a `.type` shorthand that returns the same `Type`:

```gb
import io;

let x = 42;
io.println(x.type);   # int
```

`reflect.typeOf(x)` returns the same `Type` value:

```gb
import io;
import reflect;

io.println(reflect.typeOf(42));         # int
io.println(reflect.typeOf("hi"));       # string
io.println(reflect.typeOf([1, 2, 3]));  # list
```

A `Type` value has no methods: `typeof(1).toString()` raises `RuntimeError`
"unknown method Type.toString", whatever the method name and argument count,
and `geblang check` reports it, also on a `.type` result (`x.type.toString()`)
and on a built-in type name used as a value (`int.toString()`). Reading any
member other than `.type` from a Type value raises "unknown method
Type.name" when the line runs, and so does assigning one
(`typeof(1).name = "n"`, `t.name += "n"`); `geblang check` reports the
read on a `typeof`, `reflect.typeOf` or `.type` result, or on a `let`
initialised from one (`typeof(1).name` is "Type has no member name"). Use
interpolation (`"${typeof(1)}"`) or
`as string` for its name. `.type` on a `Type` value is `Type`, like
`typeof`; on a type name written directly, `int.type` is that type. A
type parameter gives its binding (`T.type` is `int` in `f<int>`). Bound to
an interface or an enum, it gives that type's name, as `Shape.type` does:
`T.type` is `Shape` in `f<Shape>(sq)` and `Color` in `f(Color.RED)`, also when
the type comes from another module. A type alias of a class, interface or
plain type gives its target (`type Num = int;` makes `Num.type` `int`). An
alias of a bound generic class gives the class (`type IntBox = Box<int>;`
makes `IntBox.type` `Box`). An alias of a collection, union or nullable type
raises `TypeError`, as a type parameter bound to that type does
(`f<list<int>>(xs)`, `f<?Shape>(s)`). A type parameter bound to a bare
`list`, `dict` or `set` is a collection too, so `T.type` raises `TypeError`
in `f([1])` and `f<dict>(d)`; use `typeof(x)` for the value's type. Used as a value, as in `let t = T;`,
a type parameter bound to an interface or enum gives that interface or enum,
the same value writing its name gives, so `t == Shape` is `true`. Bound to a
generic interface such as `Holder<int>`, it gives the plain interface
`Holder`, as `T.type` gives `Holder`. `.type` on a
name that is not declared is a compile error, as using the name is. An
imported interface gives its name too, whether written directly, from-imported
or read through its module (`lib.Shape.type` is `Shape`); a variable holding
an interface gives `interface`. On any function, including a top-level,
overloaded or decorated one, `.type` is `func`, as `typeof` gives.
`.type` on a class or interface whose declaration has not run yet, such as
from a function called earlier in the file, raises `"Later" is not
declared`, as using the name as a value does.

### instanceof

`instanceof` tests whether a value is an instance of a class, a subclass, or an
implementer of an interface:

```gb
import io;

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
import io;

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
import io;
import reflect;

class Box<T> {
    T value;
    func Box(T v) {
        this.value = v;
    }
}

let b = Box<int>(5);
io.println(reflect.typeBindings(b));   # {"T": "int"}
```

A raw instance (created without type arguments and with nothing to infer from)
reports `{}`, and calling its methods does not change that: only type
arguments, typed declarations and parameters, constructor arguments and
subclass extends clauses bind a class's type parameters.

Built-in collections work the same way. A `list`, `dict` or `set` reports
bindings only after it passes a typed declaration, parameter or `as` cast; an
untagged value, such as the result of `json.parse`, reports `{}`. `typeof`
still returns the base type. See [Generic type parameters and built-in
collections](03-types.md#generic-type-parameters-and-built-in-collections).

```gb
import io;
import json;
import reflect;

let text = '{"a": true, "b": 2e2}';
let raw = json.parse(text);
io.println(reflect.typeBindings(raw));       # {}

dict<string, any> payload = json.parse(text);
io.println(reflect.typeBindings(payload));   # {"K": "string", "V": "any"}
io.println(typeof(payload));                 # dict
```

`reflect.typeParameters(target)` (1.49.0) returns the type-parameter names a
class or interface declares, in declared order, or `[]` when it declares none.
An instance answers for its class. Only the names are reported: a constraint
such as `<T implements Printable>` is not part of the result. A subclass
reports its own parameters, not its parent's:

```gb
import io;
import reflect;

class Pair<V, K> {}

class Named<T> extends Pair<T, string> {}

io.println(reflect.typeParameters(Pair));               # ["V", "K"]
io.println(reflect.typeParameters(Pair<int, bool>()));  # ["V", "K"]
io.println(reflect.typeParameters(Named));              # ["T"]
```

Any other value, such as an enum or a function, raises.

`reflect.parentType(class)` (1.49.0) returns the class's extends clause as it
was written, type arguments included, or `null` when the class has no
parent. An instance answers for its class, and a built-in error class reports
its parent's name. The text keeps the import alias or `from`-import name the
declaring module used, so pass the base name to `reflect.resolveClass` with
the class as scope to get the parent class, and take the type arguments apart
the same way:

```gb
import app.paging as p;
import io;
import reflect;

class TaskPage extends p.CursorPage<Task> {}

io.println(reflect.parentType(TaskPage));   # p.CursorPage<Task>
io.println(reflect.resolveClass(TaskPage, "p.CursorPage") == p.CursorPage);   # true
io.println(reflect.resolveClass(TaskPage, "Task") == Task);                   # true
```

Interfaces are not accepted; `reflect.interfaceParents` lists an interface's
parents by name.

## Looking things up by name or value

`reflect.class`, `reflect.interface`, `reflect.function`, and `reflect.module` each accept either a
name string or a value of the matching kind, and return the corresponding
reflectable target (or `null` when nothing resolves):

```gb
import io;
import reflect;

class Dog {
    func Dog() {}
}

let d = Dog();

let byName  = reflect.class("Dog");   # look up by name
let byValue = reflect.class(d);       # extract the class from an instance

io.println(reflect.className(byName));   # Dog
io.println(reflect.className(byValue));  # Dog
```

The class `reflect.class` returns is the class value itself, the same one the
class name refers to: `typeof` gives the class name, it equals the class
(`reflect.class("Dog") == Dog`), and calling it constructs the class exactly as
calling `Dog` does, with positional, named and spread arguments. This holds for
error classes, generic classes and classes imported from another module, and
the value can be stored, passed to another module, or given to any other
`reflect` call.

The built-in error classes (`Error`, `RuntimeError`, `TypeError` and the rest
listed in [Errors](08-errors.md)) resolve the same way:
`reflect.class("RuntimeError") == RuntimeError`, unless a local or declared
name shadows them. `reflect.isBuiltin` is `true` for them, `reflect.parent`
gives the parent's name (`"Error"` for `RuntimeError`, `null` for `Error`),
and they report no methods, fields, static methods or decorators.
`reflect.function("RuntimeError")` raises `reflect.function "RuntimeError" is
class, not function`.

`reflect.class` given any other kind of value (a number, list, function and so
on) raises a `RuntimeError` such as `reflect.class expects class, instance, or
name string, got int`. A name bound to something other than a class, such as
an enum, an interface, a function or a variable, raises `reflect.class "Color"
is Color, not class`; a variable holding a class resolves to that class.
Likewise `reflect.function` given the name of a binding that is not a function
raises `reflect.function "Color" is Color, not function`.

The name need not be a literal. A name computed at runtime, such as one held
in a variable or built from other strings, resolves exactly as the same name
written as a literal: top-level functions (exported or not), overload sets,
classes, enums, interfaces, variables and imported modules, plus the local
variables and parameters in scope where the call is made, including those of
an enclosing function seen from a closure or nested function. A local shadows
a top-level declaration of the same name. A variable is visible to a lookup
only once its declaration has run: in its own initialiser (`any ov =
reflect.function("ov");`) or before a later top-level declaration of the name,
the lookup skips it and finds what else the name resolves to, such as a
function an imported module exports. In `"prefix.name"`, a prefix bound
to anything but a module raises `reflect lookup "Box.make": Box is not a
module`.

```gb
import io;
import reflect;

func helper(int n): int {
    return n * 2;
}

func call(string name, int n): int {
    return reflect.function(name)(n);
}

io.println(call("helper", 4));   # 8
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
  `reflect.fields`, `reflect.constructors` and `reflect.returnClass` report,
  or `reflect.resolveClass(scope, name)` to resolve the name in the declaring
  module of `scope`.

`reflect.interface(name)` resolves an interface exactly as `reflect.class`
resolves a class: locals and parameters, the calling module's declarations and
`from` imports (including aliases), `"alias.Name"` for an imported module's
exports, `"module.Name"` for a canonical module name (exported or not), a bare
name across loaded modules, and computed names. It returns the interface value
itself (`reflect.interface("Shape") == Shape`), which `reflect.doc`,
`reflect.location`, `reflect.interfaceMethods` and `reflect.interfaceParents`
accept, and `null` when nothing resolves. A name bound to another kind raises
`reflect.interface "Dog" is class, not interface`, and a value other than an
interface or a name raises `reflect.interface expects interface or name string,
got int`:

```gb
import io;
import reflect;

interface Shape {
    func area(): int;
}

let s = reflect.interface("Shape");
io.println(s == Shape);                        # true
io.println(reflect.interfaceMethods(s)[0]["name"]);   # area
io.println(reflect.interface("Missing"));      # null
```

`reflect.function(name)` returns the named top-level function itself: it
renders as `<func name>`, has `typeof` `func`, and can be called. Pass it to
`reflect.parameters`, `reflect.returnType`, `reflect.decorators`, and the other
introspection calls below. For a decorated function it is the decorated value,
the same one the name refers to; for an overloaded name it is the whole
overload set, which picks the matching overload when called. An imported
function resolves the same way, by its `from` import name or as
`"module.name"`, and a bare name also finds a function another loaded module
exports. When several loaded modules export the name, the module whose
canonical name sorts first alphabetically wins, as for a class; import order
does not matter, and `"module.name"` picks a specific one. A function its module does not export stays private: inside that
module its name resolves, but from the entry script or any other module
`reflect.function` returns `null` for it, by bare or qualified name. Names match exactly, case included, for `reflect.function`
and `reflect.class` alike: `reflect.function("Top")` is `null` when only
`func top` exists:

```gb
import io;
import reflect;

func helper(int n, string s = "a"): int {
    return n;
}

let f = reflect.function("helper");
io.println(f(3));                     # 3
io.println(reflect.returnType(f));    # int
io.println(reflect.parameters(f));    # [{... "name": "n" ...}, {... "name": "s" ...}]

io.println(reflect.function("missing"));   # null
```

`reflect.function(value)` returns any function value unchanged: a top-level
function, an overload set, a closure, a method or static method value
(`obj.add`, `Shape.create`, `Color.Red.label`), or a method reflected with
`reflect.method`, bound or unbound, from a class or an enum variant. Any other
value raises a `RuntimeError` such as `reflect.function expects function, got
null`.

### Reflecting over imported native modules

`reflect.module("name")` resolves an imported module by its string name, or
returns `null` when nothing is imported under it. The name may be computed. For
checking what the running version has, see
[Supporting several Geblang versions](07-modules-packages.md#supporting-several-geblang-versions).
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
each with `name`, `type`, `nullable`, `hasDefault`, `doc`, `decorators`,
`class`, `elementClass` and `valueClass`. `hasDefault` is `true` when the field declares an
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
# [{"class": null, "decorators": [], "doc": "the breed, or null if unknown", "elementClass": null, "hasDefault": false, "name": "breed", "nullable": true, "type": "?string", "valueClass": null}]
```

`class`, `elementClass` and `valueClass` are described under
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
`elementClass` and `valueClass`, plus `decorators` when the parameter has any.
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

## Modules

`reflect.module("name")` resolves an imported module by name. `reflect.exports`,
`reflect.location`, and friends accept the resulting module value, and its
exports can be called through it (`reflect.module("mymod").add(1, 2)`), with
named and spread arguments, as through the import name.

Module values compare with `==` and key dicts and sets by the module they name:
the values for `import mymod;`, `import mymod as m;` and a module that another
module imported are equal and are one dict key.

`reflect.exports(module)` lists, sorted, the names a user module exports:
functions, classes, enums, interfaces and `let` values. Type aliases are not
listed:

Multi-file example: declare the exports in a companion module, then inspect
them from a separate script.

<!-- doctest:file mymod.gb -->
```gb
module mymod;

export func add(int a, int b): int {
    return a + b;
}

export func sub(int a, int b): int {
    return a - b;
}

export class Thing {
    int n;
    func Thing(int n) {
        this.n = n;
    }
}
```

Save that module as `mymod.gb`, then run this sibling script:

<!-- doctest:run -->
```gb
import mymod;
import io;
import reflect;

let m = reflect.module("mymod");
io.println(reflect.exports(m));   # ["Thing", "add", "sub"]
```

```text
["Thing", "add", "sub"]
```

`reflect.location(target)` returns the source position of a function, class,
interface or enum declaration as `{module, line, column}`, or `null` when no position was
recorded:

```gb
import io;
import reflect;

let cls = reflect.class("Thing");
io.println(reflect.location(cls)["line"]);   # the line Thing was declared on
```

`module` is the canonical name of the declaring module. For the program being
run, that is the name its `module X;` declaration gives, the same under
`geblang run` (cached or not, on either runtime), `geblang test` (including a
same-module test file) and a `geblang build` binary, whichever module asks. A
script with no `module` declaration reports `""`.

Function literals and capturing closures report the position of their `func`
token. Bound, static and inherited method values report the original method's
declaring module and position, including when reflected from another module.
Native functions without source metadata return `null`.

An overload set (a top-level function, method or static method with more than
one overload, including one a subclass inherits) has no single declaration, so
its location is `null` however it is reached. A function or method with a
single declaration reports its position:

```gb
import io;
import reflect;

func area(int side): int {
    return side * side;
}

func scale(int x): int {
    return x * 2;
}

func scale(string s): string {
    return s + s;
}

class Shape {
    func size(int x): int {
        return x;
    }
    func size(string s): int {
        return s.length();
    }
}

io.println(reflect.location(area)["line"]);   # 4
io.println(reflect.location(scale));          # null
io.println(reflect.location(Shape().size));   # null
```

An overload-set value has no single signature either: `reflect.parameters` and
`reflect.returnType` describe its first overload (for a method, the first one
declared on the most-derived class that declares the name). Calling the value
still selects among all overloads.

A function, method, static method or destructor whose decorator returns a new
callable reports where that callable was written (for example the lambda a
wrapping decorator returns), however the value is reached: by name, through an
`any` binding, as a bound method, or via `reflect.function`, `reflect.method`
or `reflect.staticMethod`. A decorator that returns its target unchanged keeps
the declaration's position.

## dir: the lightweight companion

`dir(value)` is a lighter-weight tool for listing the methods available on a
value. It returns a sorted list of names and works on instances, primitives, and
modules:

```gb
import io;

io.println(dir([1, 2, 3]).contains("push"));   # true
io.println(dir("hi").contains("upper"));        # true
```

On a class, `dir` lists fields, methods, static methods and static constants
gathered up the parent chain; on an instance, its fields and methods. On an
enum it lists the variants, the static surface (`values`, `fromName`, and
`from` / `tryFrom` on a backed enum) and the methods; on a variant, `variant`,
`fields` (plus `value` on a backed enum) and the methods. Method names keep the
spelling they were declared with, interface defaults included:

```gb
import io;

enum Colour {
    Red;

    func getColour(): string {
        return "red";
    }
}

io.println(dir(Colour));       # ["Red", "fromName", "getColour", "values"]
io.println(dir(Colour.Red));   # ["fields", "getColour", "variant"]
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
  written above a function, method, class, interface or enum, and each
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
