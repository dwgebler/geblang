# Inheritance and interfaces

<!-- docsite:split-from 06-classes-interfaces.md -->

Two classes often have something in common. **Inheritance** builds one class on
top of another, so the new class starts with everything the first one has. An
**interface** is a named list of methods that a class promises to provide, so
that code can work with any class that keeps the promise.

| You want to | Use |
|---|---|
| Make a more specific version of a class | [Inheritance](#inheritance) |
| Set up the parent's part of an object | [`parent(...)`](#calling-the-parents-constructor) |
| Be told when an override no longer overrides anything | [`@override`](#override) |
| Accept any class that can do a certain job | [Interfaces](#interfaces) |
| Share a method body between unrelated classes | [Default methods](#default-method-implementations) |
| Extend a class from another file | [Cross-module inheritance](#cross-module-inheritance) |
| Know what an override may return | [Override return types](#override-return-types) |

If a class only needs to *use* another, you need neither. Keep the other object
in a field, and pass it to the constructor. This is called composition, and it
is usually the better choice unless the new class truly is a special kind of the
old one:

```gb
class UserService {
    UserRepository repo;

    func UserService(UserRepository repo) {
        this.repo = repo;
    }
}
```

## Inheritance

`extends` names the class to build on, called the **parent**. The new class has
all the parent's fields and methods. It can add its own, and it can replace, or
**override**, a method by declaring one with the same name:

<!-- doctest:run -->
```gb
import io;

class Animal {
    string name;

    func Animal(string name) {
        this.name = name;
    }

    func speak(): string {
        return this.name + " makes a sound";
    }

    func sleep(): string {
        return this.name + " sleeps";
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

let rex = Dog("Rex");
io.println(rex.speak());
io.println(rex.sleep());
io.println(rex instanceof Animal);
```

```text
Rex makes a sound, then barks
Rex sleeps
true
```

`parent(...)` runs the parent's constructor, and `parent.speak()` runs the
parent's version of a method you have overridden.

A class has one parent at most. To give a class several roles, use
[interfaces](#interfaces); to share a service between classes, use composition.

### Calling the parent's constructor

If the parent's constructor needs arguments, call `parent(...)` with them, as
`Dog` does. If it needs none, you can leave the call out, and it runs before
your constructor's body:

<!-- doctest:run -->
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
        io.println("count is already ${this.count}");
    }
}

Child();
```

```text
count is already 1
```

The exact rules:

- **An explicit call replaces the automatic one**, so the parent's constructor
  runs once. A call inside a nested function or closure does not count.
- **Every level follows the rule.** If `S` extends `P`, `P` extends `G`, and
  only `S()` calls `parent()`, the order is `G()`, `P()`, then the rest of
  `S()`.
- **A class with no constructor** runs the nearest ancestor constructor that can
  be called without arguments, passing over ancestors that have none either. The
  same search happens when a child's constructor, or `parent()` with no
  arguments, reaches a parent without a constructor. A constructor that needs
  arguments is never called automatically.
- **Arguments for a parent that has no constructor** raise a `RuntimeError`
  (`Base constructor expects no arguments`). An error class is the exception: it
  takes its optional message there. See [Errors](08-errors.md).
- **Any way of passing arguments works** that works when calling the parent by
  name, including list and dict spread (`parent(...args)`,
  `parent(...options)`), for a parent declared here, imported or built in. A
  spread counts as the arguments it expands to, so spreading an empty list
  passes none. `parent.method(...)` expands spreads too, and chooses an overload
  from the values they hold.

**A generic parent.** In a class that `extends Reading<float>`, `parent(...)`
does what `Reading<float>(...)` does: `T` is `float` inside the constructor, an
`int` argument is converted, and a value of another type is a `TypeError`.

<!-- doctest:run -->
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

Celsius(20);
Reading<float>(20);
```

```text
float float
float float
```

The same holds through a generic class in between, for the automatic call and
for default values. With a parameter `T second = 7`, `second` is the float `7`,
and in a class that `extends Reading<string>` leaving it out is a `TypeError`.

## @override

Suppose you override `speak`, and someone later renames `speak` in the parent.
Your method still compiles, but nothing calls it any more. Put `@override` above
the method to have that reported:

```gb
class Dog extends Animal {
    @override
    func speak(): string {
        return "woof";
    }
}
```

It is a compile-time error if no ancestor class and no implemented interface
declares a method of that name. An interface's default method counts.

`@override` checks only the name, and it is skipped when the parent cannot be
seen, for example when it is imported from a module the analyzer cannot resolve.
Every override, marked or not, must also keep a [compatible return
type](#override-return-types).

## Interfaces

A function that sends an alert should not care whether it goes by email or text
message. An interface says what it does need, and the class declares with
`implements` that it provides it:

<!-- doctest:run -->
```gb
import io;

interface Sender {
    func send(string to, string text): string;
}

class EmailSender implements Sender {
    func send(string to, string text): string {
        return "email to ${to}: ${text}";
    }
}

class FakeSender implements Sender {
    func send(string to, string text): string {
        return "nothing sent";
    }
}

class Alerts {
    Sender sender;

    func Alerts(Sender sender) {
        this.sender = sender;
    }

    func diskFull(): string {
        return this.sender.send("ops", "disk full");
    }
}

io.println(Alerts(EmailSender()).diskFull());
io.println(Alerts(FakeSender()).diskFull());
```

```text
email to ops: disk full
nothing sent
```

`Alerts` works with anything that implements `Sender`, and a test can hand it a
fake. Interfaces suit the edges of an application in general: repositories,
renderers, cache stores, middleware and test doubles.

**Implementing is always explicit.** A class satisfies an interface only by
declaring `implements`, never by happening to have the right methods.

**Every method must be there.** A class or enum that declares `implements` must
have each method the interface requires, whether it declares it, inherits it, or
takes an interface [default](#default-method-implementations). A missing one is
an error before the program runs, for `@abstract` classes too. For an interface
from another module, or a built-in one such as `log.LogInterface`, the method's
name and number of parameters are checked.

**A generic interface** gives its types to the methods. For
`interface Holder<T> { func put(T value): void; }`, a
`class Ints implements Holder<int>` declares `func put(int value): void`.

### Several interfaces at once

A class can implement several interfaces, and an interface can extend several
others. One parent class for shared code and many interfaces for roles is how
you model what other languages do with multiple inheritance:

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

class Note implements Printable, Serializable {
    func print(): string {
        return "note";
    }

    func serialize(): string {
        return "{\"type\":\"note\"}";
    }
}
```

An interface's name is also a value. It prints as `<interface Printable>`,
equals the same interface reached through an import, and can be passed to
reflection, as in `reflect.interfaceMethods(Printable)`.

### Default method implementations

An interface method may have a body. Classes that do not declare the method
themselves get that one, so a shared behaviour is written once:

<!-- doctest:run -->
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
    func User(string name) {
        this.name = name;
    }

    func loudName(): string {
        return this.name.upper();
    }
}

class Captain implements Greetable {
    func Captain(string name) {
        this.name = name;
    }

    func greet(): string {
        return "Captain " + this.name;
    }

    func loudName(): string {
        return this.name.upper();
    }
}

io.println(User("ada").greet());
io.println(Captain("ada").greet());
```

```text
hello, ada
Captain ada
```

**Extended interfaces pass their defaults on**, within a module or across
modules. A sub-interface's own default replaces its parent's, even when a class
lists both:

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

**A default can be overloaded.** A class or enum inherits the whole set, and
each call, named-argument call or method value picks one by its arguments. A
method of that name in the class or enum replaces every inherited overload, and
a sub-interface default of that name replaces all of its parent's:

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

**A default can be a [special method](06c-special-methods.md)**: an operator,
cast, subscript, `__get`/`__set`/`__call`, `__invoke` (the instance is then
`callable`), `__enter`/`__exit`, `__iter` or `__next`/`__done`, `__serialize` or
`__clone`. It works wherever the interface is declared, for the implementing
class, its subclasses, and classes that inherit it through an imported parent.

**Where it runs.** A default runs in the module that declares the interface, not
in the module of the class. It reads and writes that module's variables and
calls its functions, classes and imports.

**In error messages** a default counts as a method of the class that implements
the interface: parameter and return type errors and stack frames say
`Person.name`, not `Titled.name`. A subclass that inherits it from its parent
reports it under the parent, as with any inherited method, and an enum reports
its own methods and its defaults under the enum (`Mode.typed`). This holds for
direct calls, named arguments, method values (`let f = person.hi;`) and
`reflect.method`, and through any chain of modules.

**Which method wins.** A default from the class's own interfaces takes
precedence over a method of the same name on its parent class, in the same
module or imported.

**What is checked.** `geblang check` and the compile step check calls to a
default as they do for any method: number of arguments, types, named and
optional arguments. This applies on the implementing class, on a subclass, and
through a variable typed as the interface, where a call is checked against the
methods and defaults that the interface and its parents declare.

**In a generic interface**, the default sees the types the class chose, through
any interfaces in between. With `interface Titled<A> extends Holder<A>`, a
`class IntT implements Titled<int>` makes `Holder`'s `T` an `int`. For a class
that gives no type, see [casts to type
parameters](03b-unions-casts.md#runtime-return-checks).

### Interface properties

An interface can also require fields, as `Greetable` does with `string name;`.
Every implementing class gets those fields without declaring them again:

```gb
interface Aged {
    string name;
    int age;

    func describe(): string {
        return "${this.name} is ${this.age}";
    }
}

class Member implements Aged {
    func Member(string name, int age) {
        this.name = name;    # this field comes from the interface
        this.age = age;
    }
}
```

They are ordinary fields of the class. Outside code can read and write them
(`member.name = "Ada"`), compound assignment works (`member.age += 1`), and
writes are checked against the declared type, both by `geblang check` and at run
time. A method that the class declares with the same name still cannot be
assigned.

- Fields pass through extended interfaces as defaults do, within a module or
  across modules, and `reflect.fields` lists them.
- In a generic interface, the field has the type the class chose, through any
  interfaces in between: with `interface Keyed<T> { T key; }`, a
  `class User implements Keyed<string>` has a `string key`. `reflect.fields`
  reports that type too.
- A field that the class declares itself replaces the interface's.
- When several interfaces declare the same field, anywhere in their hierarchies,
  the class has one field, as long as the types match. If they differ, you get a
  compile-time error, which `geblang check` reports as well:
  `class C inherits field tag from A (string) and B (int) with conflicting types`.

<a id="multi-interface-defaults-the-diamond"></a>

### When two interfaces have the same default

If a class implements two interfaces that each have a body for the same method,
neither is the obvious choice. The class must declare the method itself:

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

# error: class Unclear inherits multiple defaults for foo from A and B; class must override
class Unclear implements A, B {}

class Clear implements A, B {
    func foo(): string {           # OK
        return "C";
    }
}
```

An enum is rejected in the same way, and `geblang check` reports it even when
the interfaces are in another module. Defaults inherited from parent interfaces
count: if `Left` and `Right` both extend `Named` and each adds its own default
`side()`, a class that implements both must override `side()`.

These are not conflicts:

- one interface has a default, and the other declares the same signature without
  a body: the class gets the default;
- both interfaces inherit one default from the same parent;
- one interface extends the other: the more specific default wins;
- a single interface declares several overloads.

## Cross-module inheritance

A parent class can come from another file. Save this as `shapes.gb`:

<!-- doctest:file shapes.gb -->
```gb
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

A file beside it can name the parent through the module, or bring the name in
with `from`. Both give the subclass full access to inherited fields and methods:

<!-- doctest:run -->
```gb
import io;
import shapes;
from shapes import Shape;

class Circle extends shapes.Shape {
    float radius;

    func Circle(float radius) {
        parent("red");
        this.radius = radius;
    }

    func area(): float {
        return 3.0f * this.radius * this.radius;
    }
}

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

io.println("${Circle(2.0f).color} ${Circle(2.0f).area()}");
io.println("${Square(2.0f).color} ${Square(2.0f).area()}");
```

```text
red 12
blue 4
```

**A type alias can be the parent too.** A module can pass a class on under its
own name with `export type Shape = shapes.Shape;`. That module and its importers
can then write `extends Shape` or `extends facade.Shape`, and the subclass
extends the aliased class itself. Interface aliases work in the same way after
`implements` and in an interface's `extends`; see [Type
aliases](03-types.md#type-aliases). `geblang check` follows the alias, with any
type arguments it binds, so calls to inherited methods are checked as usual.

**The kind must match.** `extends` on a class must name a class, and
`implements` an interface, whether written directly, through an import or
through an alias. Otherwise the declaration raises a `RuntimeError` when it runs
(`"shapes.Shape" is not an interface`, `"shapes.Drawable" is not a class`), and
`geblang check` reports the same error when it can find the imported module.

**Two classes with one name stay separate.** `x instanceof shapes.Shape` matches
instances of that exact `Shape` and its subclasses, never a class or interface
of the same name from another module. An enum value matches its own enum and
every interface it implements, with their parents, by the same rule. Parameters
and typed collections check types in this way too; see
[Types](03b-unions-casts.md#checked-collection-and-class-casts). `typeof`
compares by name only, so use `instanceof` to tell such types apart.

### Extending a class declared later

`extends` and `implements` are linked across the whole module, so a class can
name a parent or interface declared further down, and an interface can extend a
later one:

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

The name can also be a type alias of such a declaration, wherever the module
declares the alias: `type Base = Root; class Mid extends Base {}` may come above
`class Root`.

Linking ahead does not run the later class early. You still [cannot use
it](06-classes-interfaces.md#when-a-class-can-be-used) before its own
declaration. Its static values and method decorators run when the program
reaches it, so the static values of a module are always set in source order.

**Loops are rejected.** A class that extends itself, classes that extend each
other (directly or through a type alias), and interfaces that extend each other
in a loop stop the program before it runs. The error names the loop,
`inheritance cycle: A -> B -> A`, and `geblang check` reports it too.

## Override return types

Code that holds a `Shelter` and calls `adopt()` relies on the return type that
`Shelter` declares. An override may therefore return something more specific,
but nothing the caller does not expect:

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

An override may return:

- the same type, or a subclass or implementer of it (`Dog` for `Animal`);
- the non-null form of a nullable type (`int` for `?int`);
- one member of a union, or a narrower union (`int` for `int|string`);
- anything, when the parent returns `any` or `void` or declares no type, because
  callers of a `void` method ignore its result.

Everything else is a compile-time error, reported by `geblang check` and by
`geblang run`, `test` and `build` before the program starts:

```text
error[semantic]: method Child.value returns string but overrides Base.value, which returns int
```

So under a parent with a declared type, an override cannot return `any`, leave
its return type off or add `?`. Nor can `int` override `decimal` or `float`,
because return values are never converted; typed callables follow the same rule.

**Which methods.** The rule covers instance and static methods, parents and
interfaces from other modules, an interface's default methods, and methods
inherited through an ancestor that implements the interface. A class that
implements an interface method directly follows it too. For a generic parent the
type arguments are filled in first: `IntBox extends Box<int>` may return `int`
for `Box`'s `?T`.

**Exceptions.** Some methods are not compared, because what a call gives back is
not simply the declared type:

- a method with a decorator that resolves to a function, which may replace the
  method;
- `async` and generator methods;
- methods with their own type parameters;
- methods of a class that has class-level decorators.

Decorators that only record information, such as `@override` and `@deprecated`,
do not exempt a method.

## Inherited overloads

A class can have [several methods with one
name](06-classes-interfaces.md#method-overloading). When a subclass declares a
method with the same name and the same parameter types as one of them, it
replaces that one. The others stay available:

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

When the parent has several overloads with those parameter types, which differ
only by return type, the subclass method replaces all of them. Declare each one
you want to keep.

The rest of this section gives the exact rules.

### Which overload runs

- **All overloads take part**: the class's own and those of every ancestor, in
  this module or others. It works the same through the subclass's type, a
  variable or parameter of the parent type, an `any` value, named arguments,
  spreads and `reflect.method(instance, name)`.
- **The most-derived class wins** when several overloads accept a call. A
  subclass's `format(any)` takes `format("x")` even though the parent declares
  `format(string)`. Two overloads of one class that both accept a call are still
  ambiguous.
- **`parent.method(...)`** chooses among the parent's overloads, so it can reach
  one that the subclass overrides.
- **Static methods** follow the same rules. Constructors do not: see [Calling
  the parent's constructor](#calling-the-parents-constructor).
- **A method value** such as `let f = loud.format;` stands for the whole set, so
  `f(...)` chooses exactly as `loud.format(...)` would. See [Method values of
  overloaded
  methods](06-classes-interfaces.md#method-values-of-overloaded-methods).
  `reflect.methods(Class)` still lists only the class's own methods.

### Integers and overloads

- When no overload accepts the arguments as given, one that accepts them after
  converting integers to `float` or `decimal` runs. The most-derived class comes
  first, whether the integers are literals or variables and whichever module the
  class is in. If overloads of that class tie, a call with an integer literal
  runs the one that needs the fewest literal conversions.
- When several overloads take an integer literal as given and none is preferred,
  such as `k(int)` and `k(any)` in one class, the literal converts in the same
  way: `k(float)` runs for `o.k(1)` and `o.k(a: 1)`, wherever in the chain it is
  declared. Without such an overload, or with a variable of type `int`, the call
  raises "ambiguous overload".

### When no overload fits

A call that no overload in the chain accepts fails with "no matching overload",
in `geblang check` and at run time.

- **The error names the class you called it on**
  (`no matching overload for SameChild.pick`), even when every overload is
  inherited. For a static method that is the class named in the call:
  `Child.make(...)`, a class held in `any`, a static method value or
  `reflect.staticMethod(Child, "make")`. This includes overloads inherited from
  a class in another module, and the method is named as it was declared,
  whatever case the lookup used.
- **If the subclass overrides every parent overload**, only its own are
  candidates. A single override that rejects an argument gives the precise
  error: `Child.only expects int for parameter 'x', got string`.
- **Named arguments** follow the same rules. When the class declares one
  overload and an ancestor in another module declares another, a call that
  neither accepts reports `no matching overload`, not the parameter error of
  either. A named call that only an inherited overload accepts runs it:
  `Child.pick(x: 1)` works when the ancestor declares `pick(int x)` and `Child`
  declares `pick(bool flag)`.
- **Before the program runs**, `geblang check` and the compile step reject a
  named call, static or instance, when no overload in the chain has those
  parameter names or accepts the argument types. An argument typed `any` is
  checked by name only, and by type when the call runs.
- **Static calls on an imported class** are checked in the same way, by position
  and by name, including statics it inherits from further modules. This covers
  `Counter.add(...)` after `from counters import Counter`,
  `counters.Counter.add(...)` and an aliased module. A name that the class does
  not declare is reported as `counters.Counter has no method nope`. Nothing is
  reported for a decorated static, a class with `__callStatic` or a class-level
  decorator, or a class whose ancestors cannot be resolved.
