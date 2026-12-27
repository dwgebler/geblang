# Classes, interfaces and enums

## Classes

```gb
class User {
    string name;

    func User(string name) {
        this.name = name;
    }

    func displayName(): string {
        return this.name;
    }
}
```

Constructors use the class name. Instance methods use `this`.

A class is also a value: calling a class held in a variable, list or
parameter (`any cls = User; cls(name: "ada")`) constructs it exactly as
calling it by name does, including named arguments, defaults, overloads and
dict spread, whether the class is declared here or imported.

A class value is not an instance of the class. Passing `User` itself where a
`User` (or a parent class or interface) is expected raises `TypeError`
"... got class", and `geblang check` reports it for a class of the same
module. Declare a parameter that takes class values as `any` or a type
parameter.

A class held in a variable reaches the class's static methods and fields,
inherited ones included: `let cls = User; cls.find(1);` calls `User.find`.

A member is a constructor only when its name matches the class name
exactly. A method whose name differs by case, such as `box()` on a class
`Box`, is an ordinary method.

Functions are hoisted, but classes and enums exist only once execution reaches
their declaration. A function declared above a class may name it, but calling
that function before the declaration has run (to construct the class, read,
write or call a static member, or use the class as a value) throws
`RuntimeError` (`"Box" is not declared`), and `instanceof` against the class is
`false`. The same holds for an imported module's top level. An interface name
used as a value, or its `.type`, before the interface declaration has run
raises `"Shape" is not declared` too; type annotations, `implements`, casts
and `instanceof` against the interface work before it.

<!-- doctest:run -->
```gb
import io;

func make(): any {
    return Box();
}

try {
    make();
} catch (RuntimeError e) {
    io.println(e.message);
}

class Box {}

io.println(make() instanceof Box);
```

```text
"Box" is not declared
true
```

The `extends` and `implements` clauses are linked across the whole module, so a
class may extend or implement a class or interface declared further down the
same module, and an interface may extend a later interface. A clause may also
name a type alias of such a declaration (`type Base = Root; class Mid extends
Base {}` above `class Root`), wherever the alias is declared in the module. The
later class is still not usable before its own declaration runs:

<!-- doctest:run -->
```gb
import io;

class Admin extends User {}

io.println(Admin().role());

class User {
    func role(): string {
        return "user";
    }
}
```

```text
user
```

Linking ahead does not run the later class early: its static initialisers and
method decorators run when its own declaration is reached, so a module's
static initialisers always run in source order.

An `extends` chain must not lead back to where it started. A class that extends
itself, two or more classes that extend each other (directly or through a type
alias), and interfaces that extend each other in a loop are rejected before the
program runs, with `inheritance cycle: A -> B -> A` naming the loop. `geblang
check` reports the same error.

Fields should be declared on the class so instances have a predictable shape:

```gb
class User {
    string id;
    string email;

    func User(string id, string email) {
        this.id = id;
        this.email = email;
    }
}
```

A field's declared type is enforced at run time on every write: assignment
(including from an `any` value), writes inside methods and constructors, field
defaults, static fields, `reflect.setField`, and `parseAs`. Type aliases are
resolved, so a `Cash balance;` field with `type Cash = decimal;` accepts a
decimal. A value of the wrong type
throws `TypeError` (`cannot assign string to int field User.age`), and `null`
is only accepted by a nullable field (`?string`). A field of generic type `T`
is checked against the instance's bound type (`Box<int>` accepts only `int`),
and so are the elements of a collection field such as `list<T>`. The message
shows the declared type followed by the binding:
`cannot assign string to T (int) field Box.value`, or
`cannot assign list to list<T> (list<int>) field Box.items (element at index 0 is string)`.
Fields that have not been assigned yet still start as `null`. When the value's
type is known before the program runs (`account.balance = "lots"` on an `int`
field), `geblang check` and the compiler report the error up front; values typed
`any` are checked when the write happens.

A field with no initialiser holds `null` until something assigns it, whatever
its declared type: `int count;` and `Leaf leaf;` both read as `null` on a new
instance, and nothing checks that the constructor filled them in. `geblang
check` warns (`warning[unset-field]`) about a field whose type is a class,
interface or enum when the class or a parent declared in the same file has a
constructor, the field has no initialiser, and no such constructor assigns it
with `this.<field> = ...`:

```gb
class Leaf {
    int v = 1;
}

class Tree {
    Leaf leaf;   # warning[unset-field]: Tree.leaf has no initialiser and no constructor assigns it
    int size;

    func Tree(int size) {
        this.size = size;
    }
}
```

Give the field a default, assign it in the constructor, or declare it nullable
(`?Leaf leaf;`) when it is filled in later. A class with no constructor at all
is treated as a data class that `parseAs`, `rows.as(Class)` or a similar mapper
fills in, and is not warned about. The warning is also skipped for classes with
a class decorator, for classes whose parent lives in another module, and for
generic `T` fields; `geblang run` and `geblang test` do not report it.

Primitive fields are no exception, and `unset-field` does not cover them: an
`int` field with no initialiser reads as `null`, not `0`, so arithmetic on it
before its first write raises `TypeError`. Declare the field nullable (`?int`)
when "not set yet" is a meaningful state, and give it an initialiser
(`int total = 0;`) when it is not:

<!-- doctest:run -->
```gb
import io;

class Tally {
    ?int best;
    int total = 0;
    int hits;
}

let t = Tally();
io.println(t.best);
io.println(t.total);
io.println(t.hits);
try {
    t.hits += 1;
} catch (TypeError e) {
    io.println(e.message);
}
```

```text
null
0
null
unsupported operands for +: null and int
```

`geblang check` also reads the declared return type of a function or method
call written to a typed target: a field written through a variable, `this`,
the class itself or a module-qualified receiver, a field initialiser (even in a
class that is never constructed), a typed local and a declared return.
`account.balance = loadAccount()` on an `int` field, or `int n = box.give()`
where `give` returns `Box`, is an error before the program runs. A result that
might still fit at run time stays quiet: a parent-class result written to a
subclass-typed target, an interface result, a nullable result written to a
nullable target, and calls whose result depends on a decorator, `async`, a
generic parameter or an `any` return.

An instance only has the fields its class and its parents declare. Writing any
other name, like reading one or applying a compound assignment or `++` to it,
throws `RuntimeError` (`User has no field nickname`) unless the class defines
[`__set`](#dynamic-access-and-method-dispatch) (or `__get` for reads). Methods are not
fields, so assigning to one, such as `user.displayName = () => "x"`, throws the
same error and the method is unchanged. `geblang check` reports both mistakes
when the receiver's class is known, including members inherited from a parent
in another module.

Code can't monkey-patch methods, because the language keeps classes in the
shape they're declared in. When a behaviour needs to vary, design for it:

- Depend on an interface and pass the implementation in, so a test passes a
  fake.
- Use a subclass that overrides the method.
- Declare a `callable` field and call the value it holds, when the behaviour
  itself is the thing that varies:

```gb
import datetime;
import io;

class Clock {
    callable now;

    func Clock() {
        this.now = () => datetime.now();
    }
}

Clock clock = Clock();
clock.now = () => datetime.parse("2026-01-01T00:00:00Z");
io.println((clock.now)());
```

Tests have one exception. [`test.patch`](stdlib/18-reflect-test.md#patching-methods)
replaces an instance method on a class or one object, and the runner restores it
after each test. Use it for code you can't restructure, such as a class that
creates its own collaborators. Prefer the designs above when you can: a patch
ties the test to the method's name and to how the code calls it internally.

Keep constructors focused on valid initialization. Use named static factories
or module functions when construction needs parsing, I/O, or fallback behavior.

A field default can be any expression. It runs again for every new instance,
before the constructor body, with parent-class fields initialized first. It is
evaluated in the scope where the class is declared, so it can call functions
and read module variables but cannot use `this`. An error raised by a default
is reported under the class name, followed by the line that created the
instance:

```gb
import io;

int nextId = 0;

func allocate(): int {
    nextId = nextId + 1;
    return nextId;
}

class Ticket {
    int id = allocate();
    list<string> notes = ["opened"];
}

io.println(Ticket().id);     # 1
io.println(Ticket().id);     # 2
```

## Method Overloading

A class may define multiple methods (or constructors) with the same name, as
long as the signatures differ by the number or types of parameters. The runtime
selects the best-matching overload at call time:

```gb
import io;

class Printer {
    func print(string s): void {
        io.println("string: " + s);
    }

    func print(int n): void {
        io.println("int: ${n}");
    }

    func print(string label, int n): void {
        io.println("${label}: ${n}");
    }
}

let p = Printer();
p.print("hello");        # string: hello
p.print(42);             # int: 42
p.print("count", 7);     # count: 7
```

Constructor overloading follows the same rules:

```gb
class Point {
    decimal x;
    decimal y;

    func Point() {
        this.x = 0;
        this.y = 0;
    }

    func Point(decimal x, decimal y) {
        this.x = x;
        this.y = y;
    }
}

let origin = Point();
let p = Point(3.0, 4.0);
```

The names in a call decide too: with constructors `Span(float length, int start)`
and `Span(int end, int length)`, `Span(length: 3, start: 1)` runs the first one,
since only it has both names, although `Span(3, 1)` runs the second.

When a call matches no overload, or multiple overloads match equally well, a
runtime type error is raised identifying the method name and the arguments
that were passed.

### Overloads that differ by return type

Methods, static methods, interface methods, enum methods and `__invoke` may
declare overloads with the same parameters and different return types. The type
that the surrounding code expects then selects the overload:

<!-- doctest:run -->
```gb
import io;

interface Source {
    func read(int id): string;
    func read(int id): list<string>;
}

class Memory implements Source {
    func read(int id): string {
        return "row ${id}";
    }

    func read(int id): list<string> {
        return ["row", "${id}"];
    }
}

Source source = Memory();
string text = source.read(7);
list<string> parts = source.read(7);
io.println(text);
io.println(parts.length());
```

```text
row 7
2
```

A typed variable, a typed parameter and a declared return type all provide an
expected type. It is used only when the arguments leave a choice:

1. The arguments choose, as for any overloaded call.
2. When several overloads accept them, the one declared on the most-derived class
   wins.
3. When that class declares several, the one whose return type is closest to the
   expected type wins. The same type is closest, `?` included: `User u = ...` picks
   `find(int): User` over `find(int): ?User`, and `?User u = ...` picks the other.
   An overload that returns `?User` still answers a `User` variable when nothing
   closer fits. Two that are equally close are ambiguous.

An integer literal is not yet an `int` in a static call on a class of the same
file and in a `parent` call. With `make(int): Shape` and `make(float): Circle`,
where `Circle` extends `Shape`, `Circle c = Maker.make(1);` runs the `float`
overload, as a call to a plain function does. The same holds for
`Maker.make(size: 1)`, for a class held in a variable and for a literal in a
written-out spread, `Maker.make(...[1])`. A variable of type `int` runs the
`int` overload, and the assignment then raises `TypeError`. The
overloads of an imported parent take part in the same way.

A method taken as a value, such as `let make = Maker.make;`, and an object with
`__invoke` are called as functions are: see
[Function Overloading](05-functions-callables.md#function-overloading).

A call without an expected type, such as `source.read(7);`,
`let row = source.read(7);` or `any row = source.read(7);`, raises "ambiguous
overload" when the overloads differ only by return type.
The same holds for enum methods and for hook methods such as `__call`. An operator
or index hook (`__add`, `__index`) never takes an expected type into account.

Overloads are inherited. A subclass sees its own overloads of a method plus
every parent overload it does not override, so overriding one signature leaves
the parent's other signatures callable; see
[Inherited overloads](#inherited-overloads).

### Method values of overloaded methods

A method value (`p.print`) or static method value (`Class.make`) of an
overloaded name carries the whole overload set, and every call selects the
overload exactly as a direct call would: own and inherited overloads (also
from a parent in another module), the most-derived tie-break, named arguments,
spreads and defaults. This holds however the value is called later: stored in
a variable or field, passed to a native callback such as `list.map` or
`sortBy`, handed to another module, or obtained with `reflect.method` /
`reflect.staticMethod`. An enum method value of an overloaded enum method
behaves the same way.

```gb
let show = p.print;
show("hello");           # string: hello
show(42);                # int: 42
show("count", 7);        # count: 7
show(n: 5);              # int: 5
```

A call that no overload accepts raises `no matching overload for
Printer.print`, the same error as a direct call. A method with a single
declaration is unaffected: its value still reports that method's own argument
errors (`Printer.only expects int for parameter 'n', got string` for a
single `func only(int n)`).

`geblang check` reports those errors ahead of time for a call through a local
that holds a method value, when the local is declared with `let`, `const` or
`func` and never reassigned (`let show = p.print; show(true);`). A value
passed as an argument, stored in a field or collection, or held in an `any`
local is checked only when called.

Each read of an instance method value creates a new value (`p.print is
p.print` is `false`, while a stored value is identical to itself); reads of the
same static overload set are identical (`Shape.make is Shape.make`).
`typeof` is `func` and the value renders as `<func print>`. Reflection on an
overload-set value describes its first overload (as for an overloaded
top-level function), except `reflect.location`, which is `null`; see
[Reflection](17-reflection.md).

## Inheritance

Classes use `extends` to inherit from one parent class:

```gb
class Admin extends User {
    func Admin(string name) {
        parent(name);
    }

    func displayName(): string {
        return "admin " + parent.displayName();
    }
}
```

Geblang classes currently support single class inheritance: one class can extend
one parent class. Multiple class inheritance is not part of the language today.
Use interfaces for multiple behavioral contracts and composition for sharing
services or collaborators.

Child classes inherit parent fields and methods. If the parent has a
zero-argument constructor and the child constructor does not explicitly call
`parent(...)`, Geblang calls the parent constructor automatically. If the parent
constructor requires arguments, call `parent(...)` yourself:

```gb
class Animal {
    string name;

    func Animal(string name) {
        this.name = name;
    }

    func speak(): string {
        return this.name + " makes a sound";
    }
}

class Dog extends Animal {
    func Dog(string name) {
        parent(name);
    }

    func speak(): string {
        return parent.speak() + ", then barks";
    }
}
```

`parent.method()` calls the parent implementation from an override. `parent(...)`
calls the parent constructor. An explicit `parent(...)` call suppresses the
automatic no-argument parent constructor call, so the parent constructor only
runs once. A call inside a nested function or closure does not suppress it. The
rule applies at every level: a parent constructor reached through
`parent(...)` that does not call `parent(...)` itself still runs its own parent
constructor automatically first, so in `G <- P <- S` with `S()` calling
`parent()`, the order is `G()`, `P()`, then the rest of `S()`.

A class that declares no constructor runs the nearest ancestor constructor
that can be called without arguments, skipping any ancestors that also declare
none. The same search applies when a child constructor (or `parent()` with no
arguments) reaches a parent without a constructor. An ancestor constructor that
requires arguments is not called automatically. Passing arguments to
`parent(...)` when the parent declares no constructor raises a `RuntimeError`
(`Base constructor expects no arguments`), except for an error class, which
takes its optional message there (see [Errors](08-errors.md)).

`parent(...)` accepts the same arguments as calling the parent class by name,
including list and dict spread (`parent(...args)`, `parent(...options)`), for
a parent declared here, imported from another module, or built in. A spread
counts the arguments it expands to, so spreading an empty list passes none.
`parent.method(...)` expands them in the same way, and chooses an overload from
the values the spread holds.

When the parent is generic, `parent(...)` in a class that `extends Reading<float>`
does what `Reading<float>(...)` does: `T` is `float` inside the constructor, an
`int` argument is converted, and a value of another type is a `TypeError`. The same
holds through a generic class in between, for the automatic call and for default
values: with `T second = 7`, `second` is the float `7`, and in a class that
`extends Reading<string>` leaving it out is a `TypeError`.

```gb
import io;

class Reading<T> {
    list<T> all = [];

    func Reading(T first) {
        this.all.push(first);
        io.println("${T} ${typeof(first)}");
    }
}

class Celsius extends Reading<float> {
    func Celsius(int degrees) {
        parent(degrees);
    }
}

Celsius(20);            # float float
Reading<float>(20);     # float float
```

Automatic parent constructor example:

```gb
import io;

class Base {
    int count = 0;

    func Base() {
        this.count = this.count + 1;
    }
}

class Child extends Base {
    func Child() {
        # Base() is called automatically before this body runs.
    }
}

io.println(Child().count); # 1
```

### Inherited overloads

A subclass inherits every parent overload it does not override. An override
matches by parameter signature: a subclass method with the same name and the
same parameter types replaces that one parent overload, and the parent's
overloads with other signatures stay callable on the subclass. When the parent
has several overloads with those parameter types, which differ only by return
type, the method replaces all of them, so declare each one you want to keep:

<!-- doctest:run -->
```gb
import io;

class Formatter {
    func format(string s): string {
        return "text: " + s;
    }

    func format(int n): string {
        return "number: ${n}";
    }
}

class LoudFormatter extends Formatter {
    func format(string s): string {
        return "TEXT: " + s;
    }
}

func show(Formatter f): void {
    io.println(f.format(7));
}

LoudFormatter loud = LoudFormatter();
io.println(loud.format("hi"));  # the override
io.println(loud.format(42));    # inherited from Formatter
show(loud);                     # inherited, through a Formatter value
```

```text
TEXT: hi
number: 42
number: 7
```

The rules:

- Selection runs over the whole visible set: the class's own overloads plus the
  inherited ones, from every ancestor, including ancestors declared in other
  modules. It works the same through the subclass's own type, a parent-typed
  variable or parameter, an `any` value, named arguments and spreads, and
  `reflect.method(instance, name)`.
- When more than one overload accepts a call, the one declared on the
  most-derived class wins. A subclass `format(any)` therefore takes
  `format("x")` even though the parent also declares `format(string)`. Two
  overloads of one class that both accept a call are still ambiguous.
- `parent.method(...)` selects from the parent's own visible set, so it can
  reach a parent overload that the subclass overrides.
- Static methods follow the same rules. Constructors are not inherited this
  way; see the constructor rules above.
- A method value such as `let f = loud.format;` stands for the whole visible
  overload set, so each call `f(...)` selects exactly as `loud.format(...)`
  would (see [Method values of overloaded methods](#method-values-of-overloaded-methods)).
  `reflect.methods(Class)` still lists the class's own methods.
- A call that no overload in the whole chain accepts fails as before, with
  "no matching overload", both in `geblang check` and at run time. The error
  names the receiver's class (`no matching overload for SameChild.pick`), even
  when every overload is inherited. For a static method the receiver is the
  class named in the call (`Child.make(...)`, a class held in `any`, a static
  method value or `reflect.staticMethod(Child, "make")`), also when the
  overloads are inherited from a class in another module, and the method is
  named as declared whatever case the lookup used. Named arguments follow the
  same rule: when the class declares one overload and an ancestor in another
  module declares another, a call neither accepts reports `no matching
  overload`, not the parameter error of either one. A named call that only
  an inherited overload accepts, such as `Child.pick(x: 1)` where the
  ancestor in another module declares `pick(int x)` and `Child` declares
  `pick(bool flag)`, compiles and runs that overload. `geblang check` and
  the compile step reject a named call (static or instance) when no overload
  in the chain has the named parameters or accepts the argument types; an
  argument typed `any` is checked by name only, and its type is checked when
  the call runs.
- Static calls on a class imported from another module (`Counter.add(...)`
  after `from counters import Counter`, `counters.Counter.add(...)` or an
  aliased module) are checked the same way, positionally and by name,
  including statics the class inherits from further modules. A name the class
  does not declare is reported as `counters.Counter has no method nope`. The
  check stays silent for a decorated static, a class with `__callStatic` or a
  class-level decorator, and a class whose ancestry cannot be resolved.
- When no overload accepts the arguments as given, one that accepts them after
  converting integers to `float` or `decimal` runs. The most derived class comes
  first, whether the integers are literals or variables and whichever module the
  class is in. If overloads of that class tie, a call with an integer literal
  runs the overload that needs the fewest literal conversions.
- When several overloads take an integer literal as given and none is preferred,
  such as `k(int)` and `k(any)` in one class, the literal converts in the same way:
  `k(float)` runs for `o.k(1)` and `o.k(a: 1)`, wherever in the chain it is
  declared. Without such an overload, or with a variable of type `int`, the call
  raises "ambiguous overload".
- When the subclass overrides every parent overload of a method, its own
  overloads are the whole candidate set: a single override that rejects an
  argument reports the precise parameter error
  (`Child.only expects int for parameter 'x', got string`).

### Override return types

An override must return something its parent's callers can use. Code that holds
a `Shelter` and calls `adopt()` relies on `Shelter.adopt`'s declared type, so an
override may narrow that type but never change it:

<!-- doctest:run -->
```gb
import io;

class Animal {
    func name(): string {
        return "animal";
    }
}

class Dog extends Animal {
    func name(): string {
        return "dog";
    }
}

class Shelter {
    func adopt(): Animal {
        return Animal();
    }
    func count(): ?int {
        return null;
    }
}

class DogShelter extends Shelter {
    func adopt(): Dog {
        return Dog();
    }
    func count(): int {
        return 3;
    }
}

Shelter shelter = DogShelter();
io.println(shelter.adopt().name());
io.println(shelter.count());
```

Output:

```text
dog
3
```

An override's return type is accepted when it is:

- the same type, or a subclass or implementer of it (`Dog` for `Animal`);
- the non-null form of a nullable type (`int` for `?int`);
- one member, or a narrower union, of a union (`int` for `int|string`);
- anything, when the parent returns `any` or `void` or declares no type
  (callers of a `void` method ignore its result).

Everything else is a compile-time error, reported by `geblang check` and by
`geblang run`, `test` and `build` before the program starts:

```text
error[semantic]: method Child.value returns string but overrides Base.value, which returns int
```

In particular, an override under a typed parent cannot return `any` or leave
its return type off, cannot add `?`, and an `int` does not override `decimal`
or `float` (returns never convert, the same rule as typed callables).

The rule applies to every override, including:
- instance and static methods;
- parents and interfaces imported from other modules;
- a generic parent, with its type arguments substituted (`IntBox extends Box<int>` may return `int` for `Box`'s `?T`);
- an interface's default methods;
- methods inherited through an ancestor that implements the interface.

A class that implements an interface method directly follows the same return
rule.

Some methods are not compared, because their call result is not simply
their declared return:
- a method with a decorator that resolves to a function (it may replace the method);
- `async` and generator methods;
- methods with their own type parameters;
- methods of a class that has class-level decorators.

Metadata decorators such as `@override` and `@deprecated` do not exempt a method.

### Cross-module inheritance

A class can extend a parent defined in another module. Two forms are
equivalent:

<!-- doctest:file shapes.gb -->
```gb
# shapes.gb
module shapes;

export class Shape {
    string color;
    func Shape(string color) {
        this.color = color;
    }
    func area(): float {
        return 0.0f;
    }
}
```

Qualified import - use the module prefix in the `extends` clause:

Multi-file example: save the preceding `module shapes` block as `shapes.gb`,
then put this code in a sibling file. The two import forms below are
alternatives.

<!-- doctest:check -->
```gb
import shapes;

class Circle extends shapes.Shape {
    float radius;
    func Circle(float radius) {
        parent("red");
        this.radius = radius;
    }
    func area(): float {
        return 3.14159f * this.radius * this.radius;
    }
}
```

From-import - bring the name into scope first:

Multi-file example: save the preceding `module shapes` block as `shapes.gb`,
then put this code in a sibling file. The two import forms below are
alternatives.

<!-- doctest:check -->
```gb
from shapes import Shape;

class Square extends Shape {
    float side;
    func Square(float side) {
        parent("blue");
        this.side = side;
    }
    func area(): float {
        return this.side * this.side;
    }
}
```

Both forms give the subclass full access to inherited fields and methods.

A type alias that names a class works as a parent too. A module can re-export
a class under its own name with `export type Shape = shapes.Shape;`, and both
that module and its importers can then write `extends Shape` or
`extends facade.Shape`. The subclass extends the aliased class itself. The same
holds for interface aliases in `implements` and interface `extends` clauses;
see [Type Aliases](03-types.md#type-aliases).
`geblang check` follows the alias as well: calls to methods inherited through
an aliased parent or interface, including the type arguments the alias binds,
are checked like calls through the declaration itself.

The kind must match: `extends` must name a class and `implements` an
interface, whether written directly, through an import or through an alias.
`class X implements shapes.Shape` or `class Y extends shapes.Drawable` raises
`RuntimeError` (`"shapes.Shape" is not an interface`, `"shapes.Drawable" is not
a class`) when the declaration runs, on both runtimes, and `geblang check`
reports the same error when the imported module resolves.

`instanceof` is module-exact: its right-hand side resolves to the specific
class or interface declaration named in scope and matches by identity, walking
the value's real parent chain, so `x instanceof shapes.Shape` matches instances
of `Shape` (and its subclasses) declared in `shapes`, but never a same-named
class or interface from another module. An enum value matches its own enum and
every interface it implements, including those interfaces' parents, by the same
rule. Use `instanceof` rather than `typeof`, which matches by name, to
distinguish same-named types across modules. Parameters and typed collections
check types the same way; see [Types](03-types.md#checked-collection-and-class-casts).

Use inheritance for true specialization. Prefer composition when one object
merely needs to use another service:

```gb
class UserService {
    UserRepository repo;

    func UserService(UserRepository repo) {
        this.repo = repo;
    }
}
```

## Static Members

Classes can declare both immutable constants and mutable fields at
class scope, plus static methods. `static const` makes an immutable
class-level binding; `static let` and the typed form `static <type>`
declare a mutable class-level field that any code in scope can read
and reassign.

```gb
import io;

class Build {
    static const VERSION = "0.1.0";

    static func label(): string {
        return Build.VERSION;
    }
}

class Counter {
    static let count = 0;            # untyped, mutable
    static int errors = 0;           # typed, mutable

    static func tick(): int {
        Counter.count = Counter.count + 1;
        return Counter.count;
    }
}

Counter.tick();
Counter.tick();
io.println(Counter.count);           # 2
Counter.errors = 5;                  # external assignment also works
io.println(Counter.errors);          # 5
```

Reading static members from inside the class uses the same `ClassName.member`
syntax; there is no implicit `self` for static methods.

Static members belong to the class, not to its instances. Reading, assigning
or calling one through an instance throws `RuntimeError` naming the class form
to use instead: `Counter().count` reports
`Counter.count is a static field; read it as Counter.count`, an assignment
says `assign it as Counter.count`, and `Counter().tick()` reports
`Counter.tick is a static method; call it as Counter.tick`. A class that
defines `__get`, `__set` or `__call` receives those names through the magic
method first.

When the receiver has a declared class type (`Counter c = Counter();`),
`geblang check` reports the same message as an error for reads, assignments,
compound assignments and static method calls, including statics inherited
from a class in another module, so `run`, `test` and `build` reject the
program before it starts. It stays silent when a known subclass redeclares
the name as an instance member, since an instance of that subclass reads its
own member.

A class has one set of static values for the whole program. A write is seen by
every later read however the writing code was reached: from another module,
with named or spread arguments, through `parent(...)`, a decorated member, a
method value, `reflect.method`, an interface default, an enum method, an async
or generator method, or a callback run by a native function such as
`list.map`.

A static initializer can be any expression. It runs once, when the class
declaration is reached, and is checked against a declared static type.

Static initializers run in declaration order, and while they run the class
name already refers to the class being defined, so an initializer can read
earlier statics, call static methods, or construct the class. Code that the
initializer calls (a function, a static method) sees the class the same way.
A static whose initializer is a literal (a number, string, boolean, `null`, an
embedded file, or an empty list, set or dict) holds its value from the start;
a computed static reads as `null` until its own initializer has run, which
raises a `TypeError` when that `null` is stored into a non-nullable typed
static.

<!-- doctest:run -->
```gb
import io;

func base(): int {
    return 6;
}

class Limits {
    static int low = base();
    static int high = Limits.low + Limits.step;   # 6 + 4: step is a literal
    static int step = 4;
    static any early = Limits.late;               # null: late is computed
    static int late = base() * 2;
}

io.println(Limits.high);    # 10
io.println(Limits.early);   # null
```

```text
10
null
```

Outside the class body, the name is still bound only after the declaration
(and its class decorators) has run.

## Immutable Classes

Apply the `@immutable` decorator to freeze every instance after its constructor
returns. Fields are readable; any assignment to a field raises `ImmutableError`.

```gb
import io;

@immutable
class Point {
    int x;
    int y;
    func Point(int x, int y) {
        this.x = x;
        this.y = y;
    }
}

Point p = Point(3, 4);
io.println(p.x);   # 3
p.x = 99;          # throws ImmutableError
```

A subclass of an `@immutable` class is immutable too. Its constructor may set
its own fields and call `parent(...)` as usual; once the subclass constructor
returns, the instance is frozen and every field, its own or inherited, rejects
assignment. This holds when the parent is declared in another module.

Produce modified copies using the *wither* pattern instead of mutation:

```gb
@immutable
class Point {
    int x;
    int y;
    func Point(int x, int y) {
        this.x = x;
        this.y = y;
    }
    func withX(int x): Point {
        return Point(x, this.y);
    }
}
```

See the `freeze` module documentation for `freeze.shallow`, `freeze.deep`,
`freeze.isFrozen`, `.copy()`, and `const` collection auto-freeze behavior.

A deep copy keeps an instance's immutability: `clone.deep(p)` of an
`@immutable` instance (and a `deepCopy()` or `store.Store` snapshot that holds
one) is frozen as well, and set-once fields stay locked in the copy. See
[clone](stdlib/20-utilities.md#clone---deep-copies). A
[`__clone` hook](#copy-hook---clone) may still assign them while it finishes
the copy.

### Set-once fields

For finer control, annotate an individual field with `@immutable` instead of
the whole class. A set-once field is freely writable while the constructor runs
and locked once construction completes; a later assignment raises
`ImmutableError`. Other fields stay mutable.

```gb
class User {
    @immutable string id;   # set once, then locked
    string name;            # mutable

    func User(string id, string name) {
        this.id = id;       # ok
        this.name = name;
    }
}

let u = User("u1", "Ada");
u.name = "Ada L.";          # ok
u.id = "u2";                # throws ImmutableError
```

A set-once field is locked at the end of construction, so the constructor may
assign it more than once if it needs to; the lock applies afterwards. An
`@immutable` field inherited from a parent class is locked too. An `@immutable`
field may not declare a default value (`@immutable int x = 5;` is a compile
error) - the constructor must set it.

## Data Classes

The `@dataclass` decorator generates the boilerplate that a value-style class
usually needs, from its declared fields:

- a constructor taking the fields in declaration order (generated only when the
  class declares no constructor of its own),
- value-based equality (`__eq`) comparing every field,
- a readable `__string` rendering (`Point(x=1, y=2)`),
- a `with(...)` copy helper that returns a new instance with named fields
  replaced.

```gb
import io;

@dataclass
class Point {
    int x;
    int y;
}

let p = Point(1, 2);
io.println(p);              # Point(x=1, y=2)
io.println(p == Point(1, 2));  # true
let q = p.with({"y": 9});  # Point(x=1, y=9), p is unchanged
```

A field with a default becomes an optional constructor parameter:

```gb
@dataclass
class Tag {
    string name;
    int weight = 1;
}

Tag("a");        # weight defaults to 1
Tag("b", 3);
```

Any member you write yourself takes precedence over the generated one, so you
can override `__string`, `__eq`, the constructor, or `with` as needed.

`@dataclass(frozen: true)` additionally makes instances immutable (the same
whole-instance freeze as `@immutable`), so a frozen data class is a true value
object:

```gb
@dataclass(frozen: true)
class Money {
    int cents;
}

let m = Money(500);
# m.cents = 0;  # throws ImmutableError
let n = m.with({"cents": 250});  # build a changed copy instead
```

A frozen instance is also usable as a dict key or set member by value: two
frozen instances with equal fields are the same key, so sets deduplicate them
and dict lookups find them regardless of which instance you pass.

```gb
let prices = {Money(100), Money(100), Money(200)};
io.println(prices.length());        # 2
io.println(prices.contains(Money(100)));  # true
```

Only frozen instances key by value; a mutable instance keys by identity (so it
cannot change out from under a dict). The key includes the declaring class, so
a same-named class from another module is a different key. `@dataclass` operates on the class's own
declared fields and is intended for flat value classes; a data class that
extends another class must declare its own constructor.

## @override

Annotate a method with `@override` to assert that it overrides a method of the
same name declared on an ancestor class or an implemented interface, including
an interface's default method. If neither
declares it, it is a compile-time error - which catches a parent or interface
method that was renamed or removed out from under the override.

```gb
class Animal {
    func speak(): string {
        return "...";
    }
}

class Dog extends Animal {
    @override
    func speak(): string {
        return "woof";
    }
}
```

The check is by method name. When the parent class is not visible (for example,
imported from another module the analyzer cannot resolve), the assertion is
skipped rather than reported, so it never false-positives.

`@override` checks only that the name exists. Every override, annotated or not,
must also keep a compatible return type; see
[Override return types](#override-return-types).

## @deprecated

Mark a function, method, or class `@deprecated` to flag it for removal. Every use
site is reported by `geblang check` as a `warning[deprecated]`; an optional
message points callers at the replacement. It is advisory only and never changes
whether code runs.

```gb
@deprecated("use fetchUser instead")
func getUser(int id): User {
    return fetchUser(id);
}

# geblang check: warning[deprecated]: use of deprecated getUser: use fetchUser instead
let u = getUser(1);
```

## Other built-in decorators

`@memoize` caches a function's result by its arguments. It applies to top-level
functions only (not methods), so it is documented with the other function
features in [Functions And Callables](05-functions-callables.md#memoize).

## Interfaces

```gb
interface Printable {
    func print(): string;
}

class Report implements Printable {
    func print(): string {
        return "report";
    }
}
```

Interfaces can inherit from other interfaces. Classes explicitly declare
`implements`.

Interfaces may extend multiple interfaces:

```gb
interface Printable {
    func print(): string;
}

interface Serializable {
    func serialize(): string;
}

interface Reportable extends Printable, Serializable {
    func title(): string;
}
```

Classes can implement multiple interfaces:

```gb
class Report implements Printable, Serializable {
    func print(): string {
        return "report";
    }

    func serialize(): string {
        return "{\"type\":\"report\"}";
    }
}
```

This is the main way to model "multiple inheritance" style contracts in
Geblang: one concrete parent class for implementation inheritance, many
interfaces for capabilities.

A class or enum that declares `implements` must have every method the interface
requires, whether it declares the method, inherits it, or takes an interface
default. A missing method is an error before the program runs. For an interface
from another module or a built-in one such as `log.LogInterface`, the method
name and number of parameters are checked. `@abstract` classes follow the same
rule.

Interfaces are named contracts: a class satisfies one only by declaring
`implements`, never by happening to have matching methods. They work well for
application boundaries such as repositories, renderers, cache stores,
middleware, and test doubles.

```gb
interface CacheStore {
    func get(string key): any;
    func set(string key, any value, int ttl): void;
    func delete(string key): void;
}
```

Interfaces work well with dependency injection:

```gb
class CachedUsers {
    CacheStore cache;

    func CachedUsers(CacheStore cache) {
        this.cache = cache;
    }
}
```

An interface name is also a value. It prints as `<interface CacheStore>`,
compares equal to the same interface (including one reached through an import),
and can be passed to reflection such as `reflect.interfaceMethods(CacheStore)`.

### Default method implementations

An interface method with a body is a **default implementation**.
Classes that implement the interface and don't override the method
inherit the body as-is. Classes that override get their own.

```gb
import io;

interface Greetable {
    string name;
    func greet(): string {
        return "hello, " + this.name;
    }
    func loudName(): string;
}

class User implements Greetable {
    func User(string n) {
        this.name = n;
    }
    func loudName(): string {
        return this.name.upper();
    }
    /* greet inherited from Greetable */
}

class Loud implements Greetable {
    func Loud(string n) {
        this.name = n;
    }
    func greet(): string {
        return "HELLO, " + this.name;
    }
    func loudName(): string {
        return this.name.upper();
    }
}

io.println(User("ada").greet());   /* "hello, ada" */
io.println(Loud("ada").greet());   /* "HELLO, ada" */
```

Defaults are inherited through the interface hierarchy: a class or enum that
implements a sub-interface also gets the defaults of every ancestor interface,
in the same module or across modules. A sub-interface's own default replaces
its parent's, including when a class lists both interfaces:

<!-- doctest:run -->
```gb
import io;

interface Named {
    func name(): string {
        return "named";
    }
    func hi(): string {
        return "hi " + this.name();
    }
}

interface Titled extends Named {
    func name(): string {
        return "titled";
    }
}

class Person implements Titled {}

class Both implements Named, Titled {}

io.println(Person().hi());
io.println(Both().hi());
```

```text
hi titled
hi titled
```

An inherited default behaves as a method of the class that implements the
interface. Parameter and return type errors raised by it, and its stack frames,
name that class (`Person.name`, not `Titled.name`), whether the interface is
declared in the same module or imported. A subclass that inherits the default
from its parent reports it under the parent, as with any inherited method.
This holds however the default is reached: a direct call, named arguments, a
method value (`let f = person.hi;`) or `reflect.method`, and through any chain
of modules, such as a class extending an imported class that implements an
interface from a third module. A default the class inherits from its own
interfaces takes precedence over a method of the same name on an imported
parent class, as it does for a parent in the same module. An enum's own methods
and the defaults it inherits are reported under the enum the same way
(`Mode.typed`).

A default can supply any magic method: an operator, cast, subscript,
`__get`/`__set`/`__call`, `__invoke` (the instance is then `callable`),
`__enter`/`__exit`, `__iter` or `__next`/`__done`, `__serialize` or
`__clone`. The runtime finds it wherever the interface is declared, for the
implementing class, its subclasses, and classes that inherit it through an
imported parent.

`geblang check` and the compile step check the arguments of a call to a
default as they do for any method: arity, argument types, named and optional
arguments, with a generic interface's type parameters bound through the
implements clause. This applies on the implementing class, on a subclass, and
through a variable typed as the interface, where a call is checked against the
methods and defaults the interface and its parents declare.

An interface may declare several default overloads of one name. A class or
enum implementing it inherits the whole set, and each call, named-argument
call or method value selects an overload by its arguments, as for a class's
own overloads. A class or enum method of that name replaces every inherited
overload, and a sub-interface default of that name replaces all of its
parent's:

<!-- doctest:run -->
```gb
import io;

interface Fancy {
    func pick(int a): string {
        return "int ${a}";
    }
    func pick(string a): string {
        return "str ${a}";
    }
}

class Deco implements Fancy {}

enum Mode implements Fancy {
    On
}

io.println(Deco().pick(1));
io.println(Mode.On.pick(a: "x"));
```

```text
int 1
str x
```

A default runs in the scope of the module that declares the interface, not
the module of the implementing class: it reads and writes that module's
globals and calls its functions, classes and imports, on both runtimes.

A class or enum that gives a generic interface its types implements the methods
with those types: for `interface Holder<T> { func put(T value): void; }`, a
`class Ints implements Holder<int>` declares `func put(int value): void`.

A generic interface's default sees the interface's type parameters, bound
through the implementing class's implements clause and any interface extends
clauses in between (`class IntT implements Titled<int>` with
`interface Titled<A> extends Holder<A>` binds `Holder`'s `T` to `int`); see
[casts to type parameters](03-types.md#runtime-return-checks) for how
an unbound parameter (a raw implementer) behaves.

### Interface properties

An interface can declare property requirements as bare field
declarations. Every implementing class automatically gains those
fields - no need to redeclare them in the class body.

```gb
interface Greetable {
    string name;          /* every implementer has `name` */
    int age;              /* and `age` */
    func greet(): string {
        return this.name + " is " + (this.age as string);
    }
}

class User implements Greetable {
    func User(string n, int a) {
        this.name = n;    /* set the inherited field */
        this.age = a;
    }
}
```

Fields are inherited through the interface hierarchy like defaults: a
class implementing `interface Titled extends Named` also gains the
fields `Named` declares, in the same module or across modules, and
`reflect.fields` lists them.

An interface-provided field is an ordinary field of the class: code
outside the class can read and write it (`user.name = "Ada"`), compound
assignment works (`user.age += 1`), and writes are checked against the
declared type, both at runtime and by `geblang check`. A method the
class declares with the same name still cannot be assigned.

When a class implements multiple interfaces that declare the same
field name, anywhere in their hierarchies, the runtime keeps one field
as long as the declared types match. Conflicting types are a
compile-time error (`class C inherits field tag from A (string) and B
(int) with conflicting types`), reported by `geblang check` as well. A
field the class declares itself replaces the interface's.

### Multi-interface defaults: the diamond

When `class C implements A, B` and **both** `A` and `B` provide a
default body for a method of the same name, `C` must override the
method explicitly. Inheriting one of the two defaults silently
would be ambiguous, so the class is rejected (an enum the same way),
and `geblang check` reports it, including when the interfaces are
declared in another module:

```gb
interface A {
    func foo(): string {
        return "A";
    }
}

interface B {
    func foo(): string {
        return "B";
    }
}

class C implements A, B {}              /* error: ambiguous default for foo() */

class C implements A, B {
    func foo(): string {   /* OK */
        return "C";
    }
}
```

The rule only fires for **conflicting defaults**. If only one of
the interfaces provides a default and the other declares the same
signature without a body, `C` inherits the default unambiguously.
Defaults inherited from parent interfaces follow the same rule: if
`Left` and `Right` both extend `Named` and each adds its own default
`side()`, a class implementing both must override `side()`. A default
both reach from the shared `Named` is not a conflict, nor are the
overloads one interface declares, and when one interface extends the
other, the more specific default wins.

## Decorators

Decorators are `@`-prefixed annotations applied to classes, functions,
methods, or fields. They come in two flavours depending on where you
put them, and the two flavours are doing very different things. This
section explains both.

### Behavioural decorators on functions, methods, and classes

A decorator applied to a `func` or `class` declaration whose name
resolves to a function in scope **wraps the target**. The target value
is passed to the decorator at definition time, and the decorator's
return value replaces it. Use this to add cross-cutting behaviour like
logging, caching, retry, or timing. A function brought in with
`from module import name` counts as in scope, so a module of reusable
aspects can be shared across a codebase (`from aspects import retry;` then
`@retry(3)`). A dotted name such as `@aspects.retry` is always metadata.
The name must match the function (or its import alias) exactly, case
included, just like a call: `@Post` beside a function named `post` is
metadata, not a call to `post`.

A module-qualified decorator is never applied, even when the module does
export a function by that name. With `import aspects;`, `@aspects.retry` on a
function, method, constructor or class leaves the declaration exactly as
written on both runtimes; reflection still reads the decorator under its full
name `aspects.retry`. To apply the function, import it by name with
`from aspects import retry;` and write `@retry`. Because the qualified form of
a real decorator is almost always a mistake, `geblang check` reports it as a
`warning[decorator]` when the module exports a function of that name whose
first parameter can take the decorated target (untyped, `any`, `callable` or
`func`). A function whose first parameter takes something else, such as
`func Get(string path)` used as `@routes.Get("/")`, is treated as a
deliberate annotation and is not reported.

<!-- doctest:run -->
```gb
import io;

func logCalls(callable fn): callable {
    return func(any ... args): any {
        io.println("calling with ${args}");
        return fn(...args);
    };
}

@logCalls
func greet(string name): string {
    return "hi, " + name;
}

io.println(greet("Ada"));
```

```text
calling with ["Ada"]
hi, Ada
```

Calling `greet("Ada")` invokes the wrapped value: the log line prints
first, then the underlying body runs. Multiple decorators stack in
source order. The topmost decorator wraps the inner wrapped value
last.

The same rule applies to **class decorators**. A class decorator
receives the class value at definition time and decides what to
return. Two useful shapes:

<!-- doctest:run -->
```gb
import io;
import reflect;

/* Register-in-place. Side effect, return the class unchanged. */
dict<string, any> services = {};

func service(any cls): any {
    services[reflect.className(cls)] = cls;
    return cls;
}

@service
class Auth {}

/* Wrap. Return a callable that becomes the new constructor. */
func audited(any cls): any {
    return func(any ... args): any {
        io.println("constructing ${reflect.className(cls)}");
        return cls(...args);
    };
}

@audited
class Order {
    string id;

    func Order(string id) {
        this.id = id;
    }
}

io.println(services.keys());
io.println(Order("A-1").id);
```

```text
["Auth"]
constructing Order
A-1
```

Inside a wrap closure, calling the captured `cls(args)` constructs
the original class without re-triggering the decorator chain, so
the body can pre/post-process around construction without
recursing.

**Typed delegation.** A wrap closure may return an instance of a
*different* class than the decorated one. The runtime stamps the
returned instance so it still satisfies `instanceof` against the
original class name:

```gb
import io;

class JsonRepository {
    string conn;

    func JsonRepository(string conn) {
        this.conn = conn;
    }

    func find(string id): string {
        return "user " + id;
    }
}

func storage(any cls): any {
    return func(string conn): any { return JsonRepository(conn); };
}

@storage
class UserRepository {
    func UserRepository(string conn) {}
}

let ur = UserRepository("postgres://...");
io.println(ur instanceof UserRepository);  /* true */
io.println(ur instanceof JsonRepository);  /* true */
io.println(ur.find("ada"));                /* user ada: JsonRepository's find runs */
```

The instance is structurally a JsonRepository (its methods + fields)
but typed as both. Useful when one declared type fronts an
implementation that gets chosen by a decorator at definition time
(swap-by-config, ORM proxies, test stubs).

A decorator may also return its target unchanged, for example one that only
records the target somewhere. That leaves the declaration exactly as written, in
every position (function, method, static method, constructor, class), whether
the decorator is declared in the same file or imported with `from`.

A callable decorator on a **constructor** wraps the constructor body, not the
whole construction. The decorator receives the original constructor at class
definition time and returns a wrapper. Each construction calls the wrapper with
the arguments as bound to the constructor (named arguments in parameter order,
defaults filled in); calling the original from the wrapper runs the body on the
new instance. The wrapper's return value is ignored: construction always yields
the instance, so a wrapper that never calls the original leaves the fields at
their defaults. The automatic parent constructor (for a constructor that does not
call `parent(...)` itself) runs before the wrapper. The wrapper also runs when the
constructor is reached through `parent(...)`, from a subclass that inherits it,
through a class value, or from another module. `@immutable`, field locks and
error classes apply after the wrapper returns. Overload selection, the automatic
and inherited constructor searches, and `parseAs` all use the constructor's
declared signature, not the wrapper's: a decorated `func Base(int b)` still
requires an argument, so it is skipped when an ancestor constructor is called
without arguments.

<!-- doctest:run -->
```gb
import io;

func traced(callable ctor): callable {
    return func(any ... args): any {
        io.println("constructing with ${args}");
        return ctor(...args);
    };
}

class Base {
    func Base() {
        io.println("Base()");
    }
}

class Point extends Base {
    int x;
    int y;

    @traced
    func Point(int x, int y = 0) {
        this.x = x;
        this.y = y;
    }
}

Point p = Point(y: 2, x: 1);
io.println("${p.x} ${p.y}");
```

```text
Base()
constructing with [1, 2]
1 2
```

A decorated method overrides by its declared parameter types, not its wrapper's.
An override of `m()` decorated with a `func(any ...args)` forwarding wrapper
replaces the parent's `m()`, so a call on the subclass runs the wrapper rather
than failing as an ambiguous overload.

Enum methods take decorators the same way as class methods, with `this` bound
to the receiving variant inside the original body; see
[Enum methods](#enum-methods).

### When decorators run

Decorators run when execution reaches the declaration they decorate, in source
order with the file's other top-level statements. They see every variable
initialised above the declaration, and a variable declared below it is not yet
declared (`"name" is not declared`). The same order holds when a module runs on
import.

A top-level function is still hoisted: it can be called, or used as a value,
before its declaration. Until execution reaches the declaration, those calls and
values use the undecorated function; from then on the name refers to the
decorated function. A function value taken before the declaration stays
undecorated.

A class is not hoisted. When execution reaches it, its static initialisers and
member decorators run interleaved in declaration order, then the class
decorators run last and receive the finished class, statics included. The
class name is bound once its class decorators have run, so a class decorator
that refers to the class by name raises `"Name" is not declared`; use the class
value it receives. Instance field decorators do not run at declaration time;
they run when an instance initialises the field and when the field is written.

An enum is not hoisted either. Its method decorators run in declaration order
when execution reaches the enum, and the enum name is bound after them, so a
method decorator that refers to the enum by name raises `"Name" is not declared`.

Each decorator runs once per declaration. Calls into a module from other
modules, async tasks and concurrent request handlers reuse the decorated
results; they never run the module's decorators again.

<!-- doctest:run -->
```gb
import io;

list<string> registered = [];

func register(any target, string label): any {
    registered.push(label);
    return target;
}

@register("Users")
class Users {
    @register("Users.list")
    func list(): string {
        return "all users";
    }
}

io.println(registered);
io.println(Users().list());
```

```text
["Users.list", "Users"]
all users
```

<!-- doctest:run -->
```gb
import io;

string prefix = "/api";
list<string> routes = [];

func route(any target, string path): any {
    routes.push(prefix + path);
    return target;
}

func shout(any target): any {
    return func(): string { return target() + "!"; };
}

io.println(hello());

@route("/hello")
@shout
func hello(): string {
    return "hello";
}

io.println(hello());
io.println(routes);
```

```text
hello
hello!
["/api/hello"]
```

### Annotation-only (metadata) decorators

A decorator whose name does **not** resolve to a function in scope is
treated as **pure metadata**. The runtime does not execute it. The
name and any arguments are recorded on the target so reflection can
read them back. This is the form frameworks use to drive
configuration-by-annotation:

```gb
@Get("/users/{id}")
@Summary("Fetch one user")
func getUser(string id): string {
    return id;
}
```

`@Get` and `@Summary` are not functions; nothing happens at definition
time. A web framework reads them later via
`reflect.decorators(getUser)`.

Dotted names like `@Assert.email` or `@Foo.bar.baz` are valid and
parse as a single composite identifier. The dot is part of the name,
so dispatch is by exact string match. Use this to group related
annotations under a common prefix.

### Field-level decorators

A field decorator whose name resolves to a function in scope is a
**write barrier**: it runs on every assignment to that field
(including the constructor's first write), transforms the incoming
value, and the transformed value is what gets stored. Use them for
normalisation, validation, formatting, audit.

The barrier also runs on the field's initialiser, literal or computed,
each time an instance is created, in member order with the class's other
initialisers (a parent's fields first). `@upper string code = "eu";` starts
as `"EU"`. A field without an initialiser holds `null` and the barrier does
not run until its first write.

```gb
import io;

func upper(string v): string {
    return v.upper();
}

func minLen(int min, string v): string {
    if (v.length() < min) {
        throw RuntimeError("too short");
    }
    return v;
}

class User {
    @minLen(2)
    @upper
    string name;
    func User(string n) {
        this.name = n;
    }
}

let u = User("ada");
io.println(u.name);  /* "ADA" - @upper ran on the constructor write */

u.name = "x";        /* throws RuntimeError("too short") */
```

The decorator's last parameter is the value being assigned. Any
earlier parameters come from the decorator's literal args
(`@minLen(2)` passes `2` to `min`). Decorators stack bottom-up:
the one closest to the field declaration runs first, and each
transform's output feeds the next.

An assignment used as a value yields what was stored, after the
decorators ran: `let s = (u.name = "bob");` gives `"BOB"`, and the same
holds for compound assignment (`u.count += 1`) and prefix `++`/`--`.
Postfix `++`/`--` yields the value stored before the change. Static
fields behave the same way.

If a field decorator cannot accept the call (for example a missing
argument, `labelled missing argument label`, or a parameter type
mismatch, a `TypeError`) or throws, the assignment raises that error
as it is, with its own error type, exactly as calling the decorator
directly would. As with any call, a missing argument is reported before
the type of an argument that was passed.

A callable decorator on a static field is a write barrier in the same way.
It runs on the field's initialiser, literal or computed, in member order with
the class's other static initialisers and member decorators, and on every
later write: plain and compound assignment (`Config.level += 1`), writes from
static or instance methods, through a subclass (`Child.level = 2`), through a
class held in an `any` value, and from other modules. The decorator resolves
in the module that declares the field, and its errors raise at the write as
above. A static field with no initialiser keeps `null` until its first write.

```gb
import io;

func clamp(int v): int {
    return v > 10 ? 10 : v;
}

class Config {
    @clamp static int level = 50;
}

io.println(Config.level);  /* 10 */
Config.level = 3;
Config.level += 20;
io.println(Config.level);  /* 10 */
```

A field decorator whose name does **not** resolve to a function is
treated as **pure metadata**: the runtime never executes it, but
frameworks read it back via reflection to drive
configuration-by-annotation. This is the form used by libraries
for validation rules, serialisation filters, OpenAPI
hints, and similar concerns:

```gb
class CreateUserDTO {
    @Assert.email
    string email;

    @Assert.minLength(2)
    @Assert.maxLength(64)
    string name;
}
```

Here `@Assert.email` doesn't resolve to a function called `Assert.email`
in scope, so it stays metadata; `reflect.fields(CreateUserDTO)` returns
each field's decorator list as `{name, args, namedArgs, ...}` dicts.

**Resolution rule.** When the runtime sees `@foo` on a field, it
looks up `foo` in scope by its exact name (case included).
Callable -> write barrier. Unresolved ->
metadata only. The same name can mean different things in different
scopes; that's fine.

**Decorator arguments.** Literal values (strings, ints, floats,
decimals, bools, null, and negative numbers such as `-1`), literal list /
dict / set composites built from those, and the type and function arguments
described in [Type and function arguments](#type-and-function-arguments).
Any other argument, such as a call (`@scaled(boom())`), an index
(`@scaled(xs[3])`), arithmetic, an interpolated string or a spread, is a
compile-time error in every decorator position (class, method, static method,
field, static field, parameter, destructor and function), reported by both
runtimes and `geblang check` at the argument's position before any code runs.

```gb
class Item {
    @Assert.range(1, 100)
    @Groups("read", "write", "admin")
    int quantity;
}
```

`@Assert.range(1, 100)` to metadata `{name: "Assert.range", args: [1, 100]}`.
`@Groups("read", "write", "admin")` to metadata
`{name: "Groups", args: ["read", "write", "admin"]}`.

### Parameter-level decorators

Parameter decorators are **metadata-only**. They never run, never
wrap the value, never alter the call. They sit on the parameter
and `reflect.parameters(target)` surfaces them so frameworks can
read them back.

```gb
class DbConn {
    string url;

    func DbConn(@Param("db.url") string url) {
        this.url = url;
    }
}

@Get("/users/{id}")
func show(@PathParam("id") string id, @QueryParam("limit") int limit = 10, @Header("X-Api-Key") string apiKey = ""): string {
    return id;
}
```

Same arg rules as field decorators: literals, literal list/dict/set
composites, and type and function arguments.

Reflection:

```gb
import io;
import reflect;

for (p in reflect.parameters(show)) {
    if ((p as dict<string, any>).contains("decorators")) {
        for (d in p["decorators"] as list<any>) {
            io.println((d as dict<string, any>)["name"]);
        }
    }
}
/* PathParam, QueryParam, Header */
```

The `decorators` key is only present on parameters that carry at
least one. The dict per decorator has the same shape as
`reflect.decorators(target)` returns: `name`, `args`, `namedArgs`,
`target` (`"parameter"`), `position`, `overload`, `line`, `column`.

Parameter decorators work on constructor parameters, method
parameters, free-function parameters, and lambda parameters - one
rule, every parameter list.

### Reading decorator metadata

| Call | Returns |
| --- | --- |
| `reflect.decorators(target)` | List of decorator dicts with keys `name`, `args`, `namedArgs`, `target` (`"class"`, `"function"`, `"field"`, `"parameter"`, ...), `position`, `overload`, `line` and `column`. |
| `reflect.hasDecorator(target, name)` | Bool. `true` when at least one decorator with that name is present. |
| `reflect.decorator(target, name)` | First decorator dict with that name, or `null`. |
| `reflect.fields(class)` | List of field dicts; each has a `decorators` key when at least one annotation is present. |

`target` is either a class value, a function/method value, or a class
instance (in which case the call delegates to the instance's class).
Names match exactly, case included: `@Assert.email` is the name
`"Assert.email"`, not `"Assert"` with a sub-key, and
`reflect.hasDecorator(target, "get")` is `false` for `@Get`.

### Type and function arguments

A decorator argument can also name a type or be a function:

- a class, interface or enum, written bare (`User`), module-qualified
  (`models.User`) or brought in with `from ... import`;
- a function literal or arrow function (`(int n) => n * 2`).

Reflection returns the type value or a callable in `args` and `namedArgs`,
including inside list and dict arguments:

```gb
import io;
import reflect;

class User {}

@Route(schema: User, retry: (int attempt) => attempt * 1000)
func show(string id): void {}

let route = reflect.decorators(show)[0];
io.println(route["namedArgs"]["schema"]);                       # <class User>
io.println((route["namedArgs"]["retry"] as callable)(3));       # 3000
```

A behavioural decorator receives the type or callable as an ordinary
argument.

The arguments resolve in the scope of the module that declares the
decorated item, so they can use that module's classes, functions and
imports but not local variables. A name that is also a type parameter of the
decorated item means the class, interface or enum. The rules:

- A name must refer to a class, interface or enum. Any other name is an
  error when the decorator is read (`argument LIMIT must be a literal, a
  type, or a function`).
- Type and function arguments are only allowed on module-level
  declarations and their members (classes, their methods, fields and
  parameters, interface parameters, and top-level functions). On a function
  declared inside another function they are a compile-time error.
- A set literal cannot hold them.
- Invalid arguments raise an error when their decorator metadata is read,
  including through field, parameter, constructor and interface reflection.
- Native transpilation (`--native`) does not support these arguments yet;
  use the bundled VM build.

### Built-in decorator: `@abstract`

`@abstract` marks a class or method as not directly instantiable.
A class is abstract when **either**:

- the class itself is decorated `@abstract`, or
- it has (or inherits) a method decorated `@abstract` with no
  concrete override in any more-derived class.

Direct construction of an abstract class throws `RuntimeError`.

```gb
@abstract
class Repository {
    func describe(): string {
        return "repo";
    }
}

class Storage {
    @abstract
    func read(string key): string {
        return "";
    }
}

class MemoryStorage extends Storage {
    func read(string key): string {
        return "...";
    }
}

Repository();       /* throws: cannot instantiate abstract class Repository */
Storage();          /* throws: cannot instantiate Storage: abstract method
                       Storage.read is not implemented */

MemoryStorage();    /* OK - read() is overridden */
```

Method bodies on `@abstract` methods are still parsed (Geblang has no
`abstract` keyword) and they execute if a concrete subclass calls
`parent.read(key)` against them, so it's reasonable to put a sensible
default or an explicit throw in there.

## Magic Methods

Magic methods are ordinary methods with reserved names. They let a class opt
into dynamic property access, callable object behavior, and operator
overloading. Keep them focused: a class should only implement the magic methods
that match its public role.

## Dynamic Access And Method Dispatch

Use `__get`, `__set`, and `__call` for dynamic objects such as records, proxies,
configuration wrappers, or framework adapters.

```gb
class Bag {
    dict<string, any> values;

    func Bag() {
        this.values = {};
    }

    func __get(string name): any {
        if (this.values.hasKey(name)) {
            return this.values[name];
        }
        return null;
    }

    func __set(string name, any value): void {
        this.values[name] = value;
    }

    func __call(string name, list<any> args): any {
        return {"method": name, "args": args};
    }
}
```

A declared field or a real method always wins: `__get`, `__set` and `__call`
run only for names the class does not define, and a method inherited from a
parent or an interface default counts as defined, even when that parent or
interface is imported from another module. Static access has the same
hooks: `static func __getStatic(string name)`, `__setStatic(string name, any
value)` and `__callStatic(string name, list<any> args)` handle `Class.name`,
`Class.name = value` and `Class.name(...)` for undeclared static members.

`__call` and `__callStatic` come in three forms. Declare any of them as
overloads of the same hook:

<!-- doctest:run -->
```gb
import io;

class Finder {
    /* positional arguments only */
    func __call(string name, list<any> args): any {
        return "${name} ${args}";
    }

    /* named arguments only */
    func __call(string name, dict<string, any> named): any {
        return "${name} ${named}";
    }

    /* both */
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

`static func __callStatic` takes the same three forms. A call is routed by its
shape:

- Positional arguments only go to `(name, args)`. When only the three-parameter
  form is declared, it receives an empty `named` dict.
- Named arguments only, including a dict spread such as `...{"limit": 5}`, go
  to `(name, named)`, or to `(name, args, named)` with an empty `args` list when
  only that form is declared.
- Positional and named arguments together go to `(name, args, named)`.

The `named` dict holds the names in call order; the keys of a spread dict
arrive sorted by name. Passing the same name twice raises `RuntimeError` (for
example `Finder.find parameter limit passed more than once`).

Only a hook whose last parameter is declared as a `dict` type receives named
arguments. When no declared form accepts them, including a hook typed as
`__call(string name, any args)`, the call raises a `RuntimeError` such as
`Bag.find is handled by __call, which does not accept named arguments; declare
__call(string name, list<any> args, dict<string, any> named) to accept them`.

These hooks belong to the class, wherever it is used. They are inherited by
subclasses, including a subclass declared in a different module from its
parent, and they apply to an instance or class imported from another module
exactly as they do inside the module that defines it. Two classes with the
same name in different modules each use their own hooks.

Dynamic access is useful at framework boundaries, but normal declared fields and
methods should be preferred for domain code because they are easier to type
check and document.

### Subscript access (`__index`, `__setIndex`)

`__get`/`__set` handle dot access (`obj.name`). To make a class usable with
`[]` subscript syntax (like a dict or list), implement `__index` for reads and
`__setIndex` for writes:

```gb
import io;

class Headers {
    dict<string, string> values;

    func Headers() {
        this.values = {};
    }

    func __index(string key): ?string {
        return this.values.get(key);
    }

    func __setIndex(string key, string value): void {
        this.values.set(key, value);
    }
}

let h = Headers();
h["Content-Type"] = "application/json";
io.println(h["Content-Type"]);   # application/json
io.println(h["missing"]);        # null
```

A class without `__index` is not subscriptable (`obj[key]` raises "not
indexable"), so subscript behaviour is fully opt-in.

Implement `__contains(key)` to support the `in` membership operator
(`key in obj`). For a full dict-like object, implement the `maps.DictInterface`
stdlib interface (`__index` + `keys`, optional `__setIndex`) and inherit
`contains`/`get`/`values`/`length`/`isEmpty` and `__contains` as defaults (see
the utilities chapter).

## Callable Objects

Implement `__invoke` when an object should be usable like a function. This is
useful for middleware, guards, predicates, command handlers, and strategy
objects that need constructor state.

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

let shout = Prefixer("hello ");
io.println(shout("Ada"));
```

Callable objects can be passed to parameters typed as `callable`.

## Operator Overloading

Operator methods customize how instances interact with operators:

- equality: `__eq(other)` (never called for `== null` / `!= null`, which
  compare with null directly)
- ordering: `__lt(other)`, `__lte(other)`, `__gt(other)`, `__gte(other)`;
  defining `__lt` (or `__gt`) also lets instances be sorted and ranked by
  `sort()`, `sorted()`, `sortBy`, `minBy`, `maxBy`, `topK`, `bottomK`,
  `topBy`, `binarySearch`, `lowerBound`, `upperBound`, and `collections.sort`
- arithmetic: `__add`, `__sub`, `__mul`, `__div`, `__intdiv`, `__mod`,
  `__pow`
- bitwise: `__bitand`, `__bitor`, `__bitxor`, `__lshift`, `__rshift`
- prefix: `__not`, `__neg`, `__bitnot`

Example:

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
```

An instance nested in a list, dict, or set compares the same way it does at top
level: two containers are equal when their instance elements are equal field by
field (or by `__eq` when the class defines one), not by object identity. So
`[Money(500)] == [Money(500)]` is `true`.

Field-by-field equality requires the same class declaration: an instance of a
class `Money` from one module never equals an instance of a different class
that is also named `Money` but declared in another module, even with equal
fields. The same class reached through an alias or a `from` import is one
class.

Values that contain themselves compare without looping forever: an object is
always equal to itself, and two cyclic structures are equal when they have the
same shape and field values. A class that defines `__eq` is still asked, even
when an object is compared with itself.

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

io.println(ring() == ring());   # true
```

Operator methods should return the type users expect from the operator.
Comparison and equality methods must return `bool`; arithmetic methods should
usually return the same domain type.

Defining a single ordering dunder is enough for all four comparison
operators. Missing operators are derived: `a > b` falls back to
`b.__lt(a)` (and `a < b` to `b.__gt(a)`), while `a <= b` and `a >= b`
fall back to the negated strict comparison. With only `__lt` on `Money`
above, `<`, `>`, `<=`, and `>=` all work. A defined dunder always wins
over a derived one.

## Cast Overloading

A class can control how its instances respond to `as TYPE` casts by
defining a cast dunder for each target primitive:

- `__string(): string` for `as string`
- `__int(): int` for `as int`
- `__float(): float` for `as float`
- `__bool(): bool` for `as bool`
- `__decimal(): decimal` for `as decimal`
- `__bytes(): bytes` for `as bytes`

Each dunder must declare the matching return type. The semantic
analyzer rejects mismatches at compile time, and the runtime checks
the actual returned value as a defensive backstop.

```gb
import io;

class Money {
    int cents;

    func Money(int cents) {
        this.cents = cents;
    }

    func __string(): string {
        return "$" + (this.cents as string);
    }

    func __int(): int {
        return this.cents;
    }

    func __bool(): bool {
        return this.cents != 0;
    }
}

let m = Money(550);
io.println(m as string);   # $550
io.println(m as int);      # 550
io.println(m as bool);     # true
io.println(Money(0) as bool);  # false
```

When the class does not define a dunder for the target primitive, the
default cast logic runs (errors when the conversion is undefined for
the receiver's type).

`__string` also drives implicit string rendering: an instance that
defines it is rendered through `__string` by string interpolation
(`"${m}"`), `io.println`, and `io.print`, not only by an explicit
`as string` cast. A class without `__string` falls back to the default
inspection form (`<ClassName>`).

An enum honours the same cast dunders, declared on the enum or inherited
from an interface default: `Mode.On as int` calls `__int`, and `__string`
renders the variant in casts, interpolation, `io.println` and `io.print`.
An enum without one keeps the default (`Mode.On`, or a cast error).
Operator and comparison dunders (`__eq`, `__lt`, `__add`, ...) do not
apply to enums: variants keep their built-in equality and are not ordered.
Cast dunders on enums and interfaces must declare the matching return type
like those on classes.

```gb
let m = Money(550);
io.println(m);           # $550
io.println("paid ${m}"); # paid $550
```

## Copy Hook (`__clone`)

`clone.deep(v)` and `deepCopy()` on a list, dict or set copy every object they
reach. A class can finish its copies by declaring `__clone`, in one of two
forms:

- `func __clone(): void`
- `func __clone(ClassName original): void`, which also receives the object the
  copy was made from

The hook runs on the copy: `this` is the new object, and its fields already
hold deep copies. Use it to reset identity, renumber, reopen a resource or
refuse the copy.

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

The rules:

- The hook runs once for every copied object, after the whole value has been
  copied. An object reached twice (an alias or a cycle) is copied once and
  finished once.
- Objects are finished children first: an object's hook runs after the hooks
  of the objects it holds. Lists are walked in order, dict entries in insertion
  order, set elements and instance fields in name order. An object that the
  copy only reaches through a closure is finished last.
- The hook is an ordinary method. A subclass inherits its parent's hook, and an
  interface default `__clone` counts too. Overriding replaces the parent's hook;
  call `parent.__clone()` (passing `original` if the parent takes it) to run it
  as well.
- Inside the hook the copy is writable even when its class is `@immutable` or
  a field is set-once, as in a constructor. Once the hook returns the copy is
  frozen and its set-once fields are locked again.
- Throwing from `__clone` refuses the copy: the exception propagates out of
  `clone.deep` or `deepCopy()` and the copy is discarded. Hooks that already
  ran are not undone.
- A hook may call `clone.deep` itself. That copy is separate, with its own
  hooks.
- Only `clone.deep` and `deepCopy()` run hooks. A `const` parameter, a
  `store.Store` snapshot and the per-request copies a server makes do not.

`geblang check` reports a `__clone` that is static, returns something other
than `void`, takes another parameter, or is declared in both forms in one class.

A copy of an object whose class has a destructor is destroyed like a
constructed one, so both the original and the copy run the destructor. A class
that owns a resource such as a file or a connection should reopen it in
`__clone`, or throw to refuse the copy; otherwise both destructors close the
same handle.

```gb
class Connection {
    int handle;

    func Connection(string url) {
        this.handle = open(url);
    }

    func __clone(): void {
        throw RuntimeError("Connection cannot be copied");
    }

    func ~Connection() {
        close(this.handle);
    }
}
```

## Destructors

A class can declare a destructor with the `func ~ClassName()` syntax. The
destructor takes no arguments and is called when an instance reaches the end
of its lifetime - either at program exit (the runtime sweeps every
destructor-bearing instance that hasn't already been destroyed) or via an
explicit `del x;` statement. Destructors are end-of-lifetime hooks; they are
**not** tied to `with`-blocks, which serve a separate purpose (see *Context
Managers* below).

```gb
import io;

class LogFile {
    string path;
    io.FileHandle fd;

    func LogFile(string path) {
        this.path = path;
        this.fd = io.open(path, "r");
    }

    func ~LogFile() {
        io.close(this.fd);
        io.println("closed " + this.path);
    }
}

let f = LogFile("data.txt");
/* ... use f ... */
/* At program exit (or when `del f;` runs), ~LogFile fires. */
```

Destructors are inherited in the same way as constructors, but run in the
opposite order, from the object's own class upwards:

- A class that declares no destructor runs its nearest ancestor's.
- After a class's own destructor, its parent's runs automatically.
- An explicit `parent()` in a destructor runs the parent's at that point instead
  of afterwards. It takes no arguments. As in a constructor, writing the call
  anywhere in the destructor's own body turns the automatic one off, even in a
  branch that does not run.
- A `parent()` inside a nested function or closure does not turn the automatic
  call off. Calling that function runs the parent's destructor, which then runs
  again automatically, so write `parent()` in the destructor's own body.
- `parent` in a nested function or closure always means the parent of the class
  it is written in, whatever calls it.

The rules apply at every level and to parents imported from another module:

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

Output:

```text
ending
session ended
connection closed
logged
```

A destructor that throws does not stop the parent's from running automatically.
When more than one of an object's destructors throws, `del` and `parent()`
raise the first error and the others are written to stderr.

After the exit sweep, the runtime closes the native handles the program left
open, such as files, sockets, database transactions and connections. This is
best effort on both runtimes: a close that fails there is ignored and never
changes the program's output or exit status. Close a handle yourself when its
close result matters.

A copy made by `clone.deep` or `deepCopy()` is destroyed the same way as a
constructed instance; see [Copy Hook](#copy-hook---clone) for classes that own
a resource.

Where an object was made decides how long it lives without a `del`:

- By the program, a module, an `async` function, a generator, a callback or a
  server started with `{"shareHandler": true}`: until the program exits. A
  long-running program should `del` such objects when it is done with them.
- By an isolated server request or connection, or a `sys.onSignal` handler:
  until that request, connection or handler call has finished. A task, a stream
  callback or a WebSocket callback that a handler returns continues its request,
  so the handler's objects are destroyed once, after the callback and any task
  it returns have finished.
- By another task that such a request started: until the request has finished,
  or until the task has, whichever is later.
- By a generator or callback of such a request that runs after the request has
  finished: until the program exits.

At the program-exit sweep, destructors fire in reverse-creation order (LIFO)
so younger instances - which may depend on older ones - clean up first.
Destructor exceptions are logged to stderr but never abort the sweep; every
remaining instance still gets a chance to run.

A destructor that calls `sys.exit(code)` during the sweep sets the program's
exit status without printing an error, and the remaining destructors still
run. When several do, the last one to run wins. A program that already ended
with a non-zero status (a failing `sys.exit`, a non-zero `main` result or an
uncaught error) keeps that status. A destructor run by `del` exits at once,
like any other call to `sys.exit`. When a request's objects are destroyed, a
destructor's `sys.exit` is logged to stderr like any other destructor error; the
request's response is still sent and the server keeps running.

### Explicit destruction with `del`

Use `del x;` to retire a binding mid-script. The runtime invokes the
destructor (if the class declares one) immediately and removes the binding
from the surrounding scope:

```gb
let f = FileHandle("data.txt");
useFile(f);
del f;          /* ~FileHandle fires here. */
io.println("file already closed");
```

`del` only accepts an identifier - `del a.b;` and `del a[0];` are parse
errors. A function can `del` a variable it captured; the other functions that
share the variable then find it undeclared.

After `del x`, the static analyzer rejects subsequent references to
`x` in the same control-flow path with `use of destroyed binding "x"`. A
fresh `let x = ...;` re-introduces the name with a new lifetime. A `del` inside
a closure or nested function counts when that function runs, so the surrounding
code can go on using the variable.

Destructors that throw during a sweep print the error to stderr but do not
crash the sweep.

### Releasing objects early

An object whose class has a destructor is kept in memory until its destructor
has run, wherever it was made: in a function, a task, a generator or a callback.
In an isolated server request that is the end of the request. Everywhere else it
is the end of the program, so a worker, scheduler or loop that makes many such
objects keeps growing unless it deletes them. Objects without a destructor are
freed as soon as nothing uses them.

Delete the object when the function is done with it. `defer`, or `del` in a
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
io.println("next");
```

```text
batch released
3
next
```

### Decorated destructors

A destructor takes decorators like a method. A behavioural decorator receives
the destructor and returns its replacement, which is what runs at `del` or at
the exit sweep; it is applied once, when the class declaration runs, in member
order with the static initialisers and the other member decorators.
`reflect.method(classOrInstance, "~ClassName")` returns the class's own
destructor, with its doc comment and decorators: bound to the instance when
given one, or taking the instance as its first argument when given the class.
Calling it runs the destructor (through its decorators) without marking the
instance destroyed, so it still runs again at `del` or at exit.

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

## Iterator Protocol (`__iter`, `__done`, `__next`)

A class becomes usable in `for (x in obj)` by implementing the iterator
protocol. Two methods drive each step:

- `__done(): bool` returns `true` when iteration is exhausted.
- `__next()` returns the next value (called only when `__done()` is
  `false`).

A class that exposes both `__done` and `__next` directly is its own
iterator. To make a class iterable without making it the iterator
itself, also implement `__iter()` which returns the iterator (often a
fresh instance, or `this` after resetting internal state):

```gb
import io;

class Range {
    int from;
    int to;
    int cur;

    func Range(int from, int to) {
        this.from = from;
        this.to = to;
        this.cur = from;
    }

    func __iter(): Range {
        this.cur = this.from;
        return this;
    }

    func __done(): bool {
        return this.cur >= this.to;
    }

    func __next(): int {
        int v = this.cur;
        this.cur = this.cur + 1;
        return v;
    }
}

for (n in Range(2, 5)) {
    io.println(n);
}
/* 2
 * 3
 * 4
 */
```

The loop calls `__iter()` once at the start to obtain the iterator,
then alternates `__done()` and `__next()` until `__done()` returns
`true`. `__iter()` can return any class instance that exposes
`__done`/`__next`; this lets a single iterable produce fresh
iterators for nested or repeated traversal.

When a class has no `__iter()` but does expose `__next`/`__done`, the
instance itself is used as the iterator. Useful for one-shot
iterators that should not be restarted.

User-defined iterables compose with `iterable<T>` parameters and slot
straight into the generator/list/dict iteration paths.

## Context Managers (`with`, `__enter`, `__exit`)

The `with` statement runs the magic methods `__enter()` and `__exit()`
on the bound resource. It is a scoped-cleanup construct, distinct from the
destructor lifecycle.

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
        io.println("commit " + this.label);
    }
}

with (tx = Transaction("write")) {
    io.println("inside " + tx.label);
}
/* Output:
 *   begin write
 *   inside write
 *   commit write
 */
```

Two forms are accepted: `with (expr) { ... }` discards the value;
`with (name = expr) { ... }` binds the result of `__enter()` (or the
expression itself when `__enter()` is undefined) to `name`. At block exit
- normal completion, exception, `return`, `break`, or `continue` - the
runtime invokes `__exit()` if defined; otherwise the block exits as a
no-op. The class destructor is **not** called at this point; it fires later
via the lifetime mechanism described above.

If you want both - per-block cleanup AND end-of-lifetime cleanup - declare
both methods.

## Serialisation: `__serialize` And `__deserialize`

Class instances serialise out of the box. `json.stringify`, `yaml.stringify`,
and `toml.stringify` accept an instance and dump its **public** fields:

- Fields whose name does not start with `_` are emitted.
- Fields beginning with `_` or `__` are treated as private and skipped.

No opt-in is needed for plain data classes.

```gb
import json;
import io;

class Point {
    int x;
    int y;
    int _secret;
    func Point(int x, int y) {
        this.x = x;
        this.y = y;
        this._secret = 99;
    }
}

io.println(json.stringify(Point(3, 4)));
/* {"x":3,"y":4} - _secret is omitted. */
```

A class can replace the default by implementing `__serialize()`. The return
value is itself serialised by the stringify call, so any dict/list/scalar shape
works:

```gb
class Tagged {
    string kind;
    string label;
    func Tagged(string kind, string label) {
        this.kind = kind;
        this.label = label;
    }
    func __serialize(): dict {
        return {"kind": this.kind, "label": this.label, "v": 1};
    }
}
```

The symmetric `parseAs(text, ClassRef)` reconstructs an instance:

```gb
import io;
import json;

let p = json.parseAs("{\"x\": 3, \"y\": 4}", Point);
io.println(p.x);
io.println(p.y);
```

`parseAs` first looks for a static `__deserialize(dict)` factory on the
target class. When present it is called with the parsed value:

```gb
class Tagged {
    string kind;
    string label;
    func Tagged(string kind, string label) {
        this.kind = kind;
        this.label = label;
    }
    static func __deserialize(dict d): Tagged {
        return Tagged(d["kind"], d["label"]);
    }
}
```

When no `__deserialize` exists, `parseAs` matches the dict keys to the
parameter names of the class's first constructor, exactly as declared
(`userId` reads the key `userId`), and calls the constructor. A parameter
whose key is absent takes its default value, and a variadic parameter takes
the elements of a list under its name (none when the key is absent). A
missing parameter with no default raises a runtime error, even when the
parameter is nullable:

```gb
import io;
import json;

class Endpoint {
    string host;
    int port;
    func Endpoint(string host, int port = 8080) {
        this.host = host;
        this.port = port;
    }
}

let e = json.parseAs("{\"host\": \"example.com\"}", Endpoint);
io.println(e.port); # 8080
```

The same machinery applies to `yaml.parseAs`, `toml.parseAs`, and
`xml.parseAs`.

## Enums

```gb
enum Color {
    Red,
    Green,
    Blue
}

enum Result {
    Ok(string),
    Err(string)
}

let color = Color.Red;
let result = Result.Ok("saved");
```

Enums support equality, `instanceof`, and match destructuring.

A variant with a payload, named without a call, is its constructor function. It
can be stored, passed to a function, or used as a callback:

```gb
import io;

let ok = Result.Ok;
io.println(ok("saved"));                # Result.Ok(saved)
io.println(["a", "b"].map(Result.Err)); # [Result.Err(a), Result.Err(b)]
```

A variant is a dict key or set member by value: equal variants are the same
key, so sets deduplicate them and dict lookups find them whichever expression
produced the variant. A variant with a payload keys by its payload too, so
`Result.Ok("a")` and `Result.Ok("b")` are different keys. Equality and keys
follow the enum's declaration: the same enum reached through an alias or a
`from` import is the same key, while a same-named enum declared in another
module is a different one.

```gb
let colors = {Color.Red, Color.Red, Color.Blue};
io.println(colors.length());            # 2

dict<Color, int> votes = {};
votes[Color.Red] = 1;
votes[Color.Red] = 2;
io.println(votes.length());             # 1
```

Enums are a good fit for closed sets and tagged results:

```gb
enum SaveResult {
    Saved(string),
    Duplicate(string),
    Failed(string)
}

let result = SaveResult.Duplicate("email");
let message = match (result) {
    case SaveResult.Saved(string id) => "saved " + id;
    case SaveResult.Duplicate(string field) => "duplicate " + field;
    case SaveResult.Failed(string error) => error;
};
```

### Backed enums

An enum can be backed by a distinct scalar value. Backing types are limited to
`string` and `int`, and every case in a backed enum must declare a unique
literal value:

Cases may be separated by commas or semicolons; both forms are accepted.

```gb
enum Status: string {
    Active = "active",
    Closed = "closed"
}

Status.Active.value;      # "active"
Status.from("active");    # Status.Active
Status.tryFrom("x");      # null
```

`from(value)` returns the matching variant or throws when no variant has that
backing value. `tryFrom(value)` returns the matching variant or `null`. The
argument type must match the enum backing type. A variant can have associated
data or a backing value, not both.

```gb
enum Code: int {
    Ok = 200,
    NotFound = 404
}

Code.NotFound.value;   # 404
Code.from(200);        # Code.Ok
```

`json.stringify` and the other data-format writers encode a backed variant as
its backing value and an unbacked one as its case name, and `parseAs` reads
those values back into enum-typed fields (1.49.0). A variant carrying data
cannot be encoded. See the *Enums* part of the data formats chapter.

### Enum methods

An enum may declare instance methods, callable on any variant. The body is the
variant list, then a single `;`, then the method declarations:

```gb
enum Status {
    Active,
    Suspended,
    Closed(string);

    func isTerminal(): bool {
        return match (this) {
            case Status.Closed(string r) => true;
            default => false;
        };
    }

    func describe(): string {
        return match (this) {
            case Status.Active    => "active";
            case Status.Suspended => "suspended";
            case Status.Closed(string r) => "closed: " + r;
        };
    }
}

let s = Status.Closed("fraud");
s.isTerminal();   # true
s.describe();     # "closed: fraud"
```

Inside a method `this` is the receiving variant, typed as the enum. Per-variant
behaviour is expressed with `match (this)` in one body; there is no per-variant
override. A method may call sibling methods on `this`. Methods sit beside the
existing data access: associated values and a backed scalar are read first, so a
method never shadows them. A method named like a built-in variant accessor
(`variant`, `fields`, and `value` on backed enums) is a compile error.

`geblang check` checks calls on enum values like calls on class instances:
a method the enum neither declares nor inherits from an interface default is
reported, and arguments are checked against the method's or default's
parameters, for enums declared in the same module or imported.

Enum methods take named arguments like class methods
(`s.resize(size: 3)`), and `reflect.method(variant, "name")` returns the method
bound to that variant, or `null` when the enum has no such method. Reading a
method without calling it (`let f = s.describe;`) gives the same bound function,
for own methods and inherited interface defaults alike; it can be stored, passed
to other functions and modules, and called later.

Enum methods take decorators and doc comments exactly like class methods. A
decorator that names a function in scope wraps the method: inside the wrapper,
`next(...)` runs the original body with `this` bound to the receiving variant.
Any other decorator is metadata that `reflect.decorators` reads back from the
method value. Decorators run once, in member order, when execution reaches the
enum declaration, and a decorated `async` method still returns one Task. Enums
have no static methods, so `static` is not allowed in an enum body.

<!-- doctest:run -->
```gb
import io;
import reflect;

func plusOne(any next): any {
    return func(int x): int { return next(x) + 1; };
}

enum Level {
    Low,
    High;

    /** The level's weight added to x. */
    @plusOne
    @Route("/levels")
    func lift(int x): int {
        return x + (this.variant == "Low" ? 1 : 10);
    }
}

io.println(Level.Low.lift(1));
io.println(Level.High.lift(1));
let lift = Level.High.lift;
io.println(lift(5));
io.println(reflect.decorators(lift)[1]["name"]);
```

```text
3
12
16
Route
```

Enums remain immutable value types. A method cannot mutate the receiver; the bare
`enum Name { A, B }` form is unchanged.

### Enums and interfaces

An enum may implement one or more interfaces with `implements`, mirroring the
class form (there is no `extends` for enums). Every interface method must be
satisfied by a declared enum method of matching arity, or the program is
rejected; an interface default applies when the enum leaves a method
unimplemented. That includes defaults of an imported interface and of its
ancestors, in any module; inside such a default `this` is the variant, and
stack frames name the enum (`Status.describe`). A conforming enum value flows into an interface-typed slot, and
interface-typed dispatch lands on the enum's method:

```gb
interface Describable {
    func describe(): string;
}

enum Status implements Describable {
    Active,
    Closed(string);

    func describe(): string {
        return match (this) {
            case Status.Active => "active";
            case Status.Closed(string r) => "closed: " + r;
        };
    }
}

Describable d = Status.Active;
d.describe();                       # "active"
Status.Active instanceof Describable;  # true
```

A generic interface takes its type arguments from the enum's implements
clause, as for a class. `enum Digit implements Holder<int>` is a
`Holder<int>`: a `Holder<string>` declaration, parameter, return or cast
rejects it, `instanceof` and match patterns compare the arguments, and
`geblang check` reports the contradiction when it is visible. Inside an
inherited interface default, `T` is bound to `int`. A raw
`implements Holder` leaves the argument unbound and is accepted anywhere:

```gb
interface Holder<T> {
    func get(): T;

    func twice(): list<T> {
        return [this.get(), this.get()];
    }
}

enum Digit implements Holder<int> {
    One;

    func get(): int {
        return 1;
    }
}

Digit.One.twice();                   # [1, 1]
Digit.One instanceof Holder<int>;    # true
Digit.One instanceof Holder<string>; # false
```

### Enum static surface

The enum type itself provides these lookups:

- `EnumName.values()` returns a `list` of the simple (nullary) variants, in
  declaration order.
- `EnumName.fromName(s)` resolves a variant by its exact name and returns
  `?Variant`: the matching variant, or `null` when no variant has that name.
  The match is case-sensitive.
- Backed enums additionally expose `EnumName.from(value)` and
  `EnumName.tryFrom(value)` lookup by backing value.

```
enum Status { Active, Suspended, Closed }

Status.values();              # [Status.Active, Status.Suspended, Status.Closed]
Status.fromName("Suspended"); # Status.Suspended
Status.fromName("unknown");   # null
Status.fromName("active");    # null (case-sensitive)
```

Tagged variants are excluded from both: a bare name cannot construct a variant
that carries fields, so `values()` lists only the nullary variants and
`fromName` resolves only their names. Because `fromName` returns `?Variant`, a
caller can supply a fallback at the call site without catching an error:

```
Status s = Status.fromName(input) ?? Status.Active;
```

Apart from `values`, `fromName`, and backed-enum `from` / `tryFrom`, the enum
surface is instance methods and interface implementation only.
