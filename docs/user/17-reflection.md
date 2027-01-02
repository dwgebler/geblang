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

You need reflection mainly to write libraries, frameworks and tools. To see what a
value offers while you work, `dir` is usually enough.

| You want to | See |
|---|---|
| Find the type of a value | [Type introspection](#type-introspection) |
| Find a class or function by its name | [Looking things up](#looking-things-up-by-name-or-value) |
| List a class's fields and methods | [Class reflection](17b-class-reflection.md#class-reflection) |
| Find all classes of a kind | [Enumerating classes](17b-class-reflection.md#enumerating-classes) |
| Read or set a field by name | [Instances and fields](17b-class-reflection.md#instances-and-fields) |
| Read decorators | [Decorators and metadata](17b-class-reflection.md#decorators-and-metadata) |
| Read documentation comments | [Docblocks](17b-class-reflection.md#docblocks) |
| List a module's members | [Modules](#modules) or [`dir`](#dir-the-lightweight-companion) |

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

An object whose class has a [field named
`type`](06-classes-interfaces.md#names-a-field-can-have) gives that field instead.
Use `typeof` when the value can be any object.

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
and `geblang check` reports it, also on the `.type` of a value known to have no
such field (`x.type.toString()`)
and on a built-in type name used as a value (`int.toString()`). Reading any
member other than `.type` from a Type value raises "unknown method
Type.name" when the line runs, and so does assigning one
(`typeof(1).name = "n"`, `t.name += "n"`); `geblang check` reports the
read on a `typeof`, `reflect.typeOf` or `.type` result (unless the value might have a
field named `type`), or on a `let`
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
collections](03a-generics.md#generic-type-parameters-and-built-in-collections).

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
[Supporting several Geblang versions](07a-packages.md#supporting-several-geblang-versions).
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
