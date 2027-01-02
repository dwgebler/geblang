# Classes

A class describes one kind of thing your program works with: the values it holds
and what it can do. Write one when several values belong together, such as a
user's name and email, or when values and the functions that use them always
travel as a pair.

This chapter starts with a first class and builds up. Four more chapters cover
what you can add later:

- [Inheritance and interfaces](06a-inheritance-interfaces.md): building one
  class on another, and describing what several classes have in common.
- [Decorators](06b-decorators.md): `@` annotations that add behaviour or
  information to a declaration.
- [Special methods](06c-special-methods.md): making your objects work with `+`,
  `==`, `[]`, `for`, `with` and `as`, plus copying and cleanup.
- [Enums](06d-enums.md): types with a fixed set of values.

| You want to | Use |
|---|---|
| Group values with the functions that use them | [A class](#your-first-class) |
| Give fields types and starting values | [Fields](#fields) |
| Keep a value or function on the class itself | [Static members](#static-members) |
| Stop objects changing after they are built | [`@immutable`](#immutable-classes) |
| Get a constructor, equality and printing for free | [`@dataclass`](#data-classes) |
| Accept different arguments under one name | [Overloading](#method-overloading) |
| Swap one behaviour for another, in a test or in use | [Changing what an object does](#changing-what-an-object-does) |
| Pass a class around and construct it later | [Classes as values](#classes-as-values) |

<a id="classes-1"></a>

## Your first class

<!-- doctest:run -->
```gb
import io;

class User {
    string name;
    string email;

    func User(string name, string email) {
        this.name = name;
        this.email = email;
    }

    func label(): string {
        return "${this.name} <${this.email}>";
    }
}

let ada = User("Ada", "ada@example.com");
io.println(ada.label());
ada.name = "Ada L.";
io.println(ada.name);
```

```text
Ada <ada@example.com>
Ada L.
```

- **Fields** (`name` and `email`) are the values each object holds. Declare them
  at the top of the class, so that every object has the same known shape.
- **The constructor** is the method named after the class. It runs when you call
  the class, `User(...)`, and there is no `new`. What you get back is an
  **instance** of the class.
- **Methods** are functions that belong to an instance. Inside one, `this` is
  the instance it was called on.

The constructor's name must match the class name exactly. A method whose name
differs by case, such as `box()` on a class `Box`, is an ordinary method.

Keep constructors to setting up a valid object. When building one needs parsing,
I/O or a fallback, write a [static method](#static-members) or a module function
with a name that says so, such as `Config.fromFile(path)`.

## Fields

### A field keeps its type

A field accepts only values of its declared type, however the value gets there.
Here the wrong type hides in an `any` variable until the program runs:

<!-- doctest:run -->
```gb
import io;

class Account {
    int balance = 0;
}

let account = Account();
any amount = "lots";
try {
    account.balance = amount;
} catch (TypeError e) {
    io.println(e.message);
}
```

```text
cannot assign string to int field Account.balance
```

The check covers assignment inside and outside the class, constructors, default
values, static fields, `reflect.setField` and `parseAs`.

- **`null`** is accepted only by a nullable field, such as `?string`.
- **Type aliases** are resolved: with `type Cash = decimal;`, a `Cash balance;`
  field accepts a decimal.
- **A generic field** of type `T` is checked against the type the instance was
  made with, so `Box<int>` accepts only `int`. The elements of a field such as
  `list<T>` are checked too. The message gives the declared type, then what it
  stands for: `cannot assign string to T (int) field Box.value`, or
  `cannot assign list to list<T> (list<int>) field Box.items (element at index 0 is string)`.

**Before the program runs**, `geblang check` and the compiler report a wrong
value whose type is already known, such as `account.balance = "lots"`. Values
typed `any` are checked when the write happens.

They also use the declared return type of a function or method you call.
`account.balance = loadAccount()` is an error when `loadAccount` returns an
`Account`, and so is `int n = box.give()` when `give` returns a `Box`. This
applies to:

- a field written through a variable, `this`, the class itself or a
  module-qualified name;
- a field's default value, even in a class that is never constructed;
- a typed local variable, and a declared return.

A result that might still fit is left for run time: a parent-class result for a
variable of the subclass type, an interface result, a nullable result for a
nullable target, and a call whose result depends on a decorator, `async`, a
generic parameter or an `any` return.

### Default values

Write `= value` after a field to give it a starting value. It can be any
expression, and it runs again for each new instance, so two objects never share
one list by accident:

<!-- doctest:run -->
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

io.println(Ticket().id);
io.println(Ticket().id);
```

```text
1
2
```

Defaults run before the constructor's body, and a parent class's defaults run
first. A default can call functions and read module variables, because it is
evaluated where the class is declared, but it cannot use `this`. If one throws,
the error is reported under the class name, followed by the line that created
the instance.

### Fields with no value yet

A field without a default holds `null` until something assigns it, whatever its
type says. An `int` field is no exception: it reads as `null`, not `0`, and
arithmetic on it fails.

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

So choose one of three things for every field: give it a default
(`int hits = 0;`), assign it in the constructor, or declare it nullable
(`?int best;`) when "not set yet" means something. Nothing checks at run time
that a constructor filled its fields in.

`geblang check` helps with one case. It warns when a field whose type is a
class, interface or enum has no default and no constructor sets it with
`this.<field> = ...`:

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

The warning comes only from `geblang check`, not from `geblang run` or
`geblang test`. It looks at the constructors of the class and of parents in the
same file. It leaves out:

- primitive fields such as `int`, and generic `T` fields;
- a class with no constructor at all, its own or a parent's, which is taken to
  be a data class that `parseAs`, `rows.as(Class)` or a similar mapper fills in;
- a class with a class decorator, or whose parent is in another module.

### Declaring a parent's field again

A subclass can declare a field its parent already has, with another type or
another starting value. The subclass's declaration then replaces the parent's for
objects of the subclass:

<!-- doctest:run -->
```gb
import io;

class Event {
    any kind = 5;
}

class Charge extends Event {
    string kind = "charge";
}

io.println(Event().kind);
io.println(Charge().kind);
```

```text
5
charge
```

- **The starting value** is the subclass's. Without one the field starts as
  `null`. The parent's default is not evaluated.
- **The type** is the subclass's. A parent constructor or method that assigns a
  value of another type throws `TypeError`.
- **Field decorators** are the subclass's too. Those on the parent's field do not
  run.

An interface that asks for a field the class already inherits does not declare it
again. The field keeps the parent's starting value, decorators and `@immutable`.
Its values must fit the type the interface gives:

<!-- doctest:run -->
```gb
import io;

interface Labelled {
    string label;
}

class Item {
    string label = "item";
}

class Product extends Item implements Labelled {}

io.println(Product().label);
```

```text
item
```

### Names a field can have

A field of a class or an interface can have any name, including reserved words
such as `type`, `parent` and `class`. Variables and parameters cannot use
reserved words.

<!-- doctest:run -->
```gb
import io;

class Event {
    string type = "payment";
    ?string parent = null;
}

class Ping {}

let event = Event();
event.parent = "evt_1";
io.println("${event.type} ${event.parent}");
io.println(Ping().type);
io.println(typeof(event));
```

```text
payment evt_1
Ping
Event
```

`.type` normally gives the [type of a value](17-reflection.md), as it does for
`Ping()` above. When the class has a field named `type`, it gives the field. Use
`typeof(value)` to get the type of any value. `Event.type` is always the type,
so a static field cannot be named `type`.

### Only declared fields exist

You cannot add a field to an object by assigning to it. That catches spelling
mistakes:

<!-- doctest:run -->
```gb
import io;

class User {
    string name = "Ada";
}

any user = User();
try {
    user.nickname = "ace";
} catch (RuntimeError e) {
    io.println(e.message);
}
```

```text
User has no field nickname
```

Reading an unknown name, or using a compound assignment or `++` on it, throws
the same error. When the type of the variable is known, `geblang check` reports
the mistake first, and knows the members inherited from a parent in another
module. A class that should accept any name can define [`__get` and
`__set`](06c-special-methods.md#dynamic-access-and-method-dispatch).

## Static members

A static member belongs to the class, not to any one instance. Use one for a
constant, a value shared by all instances, or a function that needs no instance:

<!-- doctest:run -->
```gb
import io;

class Counter {
    static const LIMIT = 10;
    static let count = 0;
    static int errors = 0;

    static func tick(): int {
        Counter.count = Counter.count + 1;
        return Counter.count;
    }
}

Counter.tick();
Counter.tick();
Counter.errors = 5;
io.println("${Counter.count} of ${Counter.LIMIT}, ${Counter.errors} errors");
```

```text
2 of 10, 5 errors
```

- `static const` is a value that never changes.
- `static let` is a field any code can change, with no declared type.
- `static int`, or any other type, is a changeable field that keeps its type.
- `static func` is a method you call on the class. It has no `this`.

Always write the class name, even inside the class. There is no shorthand for
the current class.

**Through an instance**, reading, assigning or calling a static member throws a
`RuntimeError` that tells you what to write:

| You wrote | The message |
|---|---|
| `Counter().count` | `Counter.count is a static field; read it as Counter.count` |
| `Counter().count = 1` | `Counter.count is a static field; assign it as Counter.count` |
| `Counter().tick()` | `Counter.tick is a static method; call it as Counter.tick` |

When the variable has a declared class type (`Counter c = Counter();`),
`geblang check` reports the same message as an error for reads, assignments,
compound assignments and static method calls. `run`, `test` and `build` then
reject the program before it starts. Statics inherited from a class in another
module are included. It says nothing when a known subclass redeclares the name
as an instance member, because an instance of that subclass reads its own. A
class that defines `__get`, `__set` or `__call` receives these names through
that method first.

**There is one set of values for the whole program.** Every later read sees a
write, wherever the writing code is and however it was reached: another module,
named or spread arguments, `parent(...)`, a decorated member, a method value,
`reflect.method`, an interface default, an enum method, an async or generator
method, or a callback run by a native function such as `list.map`.

### How static values are set up

The starting value of a static can be any expression. It runs once, when the
program reaches the class, and is checked against the declared type. Statics are
set in the order you wrote them. While that happens the class name already
works, in the expression and in any function it calls, so one static can use an
earlier one, call a static method or construct the class.

Order matters when a static uses a later one:

<!-- doctest:run -->
```gb
import io;

func base(): int {
    return 6;
}

class Limits {
    static int low = base();
    static int high = Limits.low + Limits.step;   # step is a literal: ready
    static int step = 4;
    static any early = Limits.late;               # late is computed: not ready
    static int late = base() * 2;
}

io.println(Limits.high);
io.println(Limits.early);
```

```text
10
null
```

A static set to a literal (a number, string, boolean, `null`, an embedded file,
or an empty list, set or dict) has its value from the start. A computed one
reads as `null` until its turn, and storing that `null` in a static whose type
is not nullable raises a `TypeError`.

Outside the class body, the class name works only after the whole declaration,
with its class decorators, has run.

## Immutable classes

An object that cannot change is easier to share: no other code can alter it
behind your back. Put `@immutable` above the class, and each instance is frozen
when its constructor returns. You can still read its fields, but assigning to
one raises `ImmutableError`. To "change" one, build a new one, usually in a
method whose name starts with `with`:

<!-- doctest:run -->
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

    func withX(int x): Point {
        return Point(x, this.y);
    }
}

Point p = Point(3, 4);
Point moved = p.withX(99);
io.println("${p.x} ${moved.x}");
try {
    p.x = 5;
} catch (ImmutableError e) {
    io.println("cannot change a Point");
}
```

```text
3 99
cannot change a Point
```

**Subclasses are immutable too**, even when the parent is in another module. A
subclass constructor sets its own fields and calls `parent(...)` as usual. When
it returns, every field is frozen, its own and inherited.

**Deep copies stay frozen.** `clone.deep(p)`, `deepCopy()` on a collection that
holds the instance, and a `store.Store` snapshot all give a frozen copy, with
set-once fields locked. A [`__clone`
hook](06c-special-methods.md#copy-hook---clone) may still assign them while it
finishes the copy. See [clone](stdlib/20-utilities.md#clone---deep-copies).

The `freeze` module does the same for values that are not classes: see its
documentation for `freeze.shallow`, `freeze.deep`, `freeze.isFrozen`, `.copy()`
and how `const` freezes a collection.

### Set-once fields

To lock one field and leave the rest free, put `@immutable` on the field. The
constructor may write it, more than once if it needs to, and it is locked when
construction ends:

```gb
class User {
    @immutable string id;   # set once, then locked
    string name;            # can change

    func User(string id, string name) {
        this.id = id;
        this.name = name;
    }
}

let u = User("u1", "Ada");
u.name = "Ada L.";          # ok
u.id = "u2";                # throws ImmutableError
```

It cannot have a default value: `@immutable int x = 5;` is a compile error,
because the constructor must set it.

**Inherited set-once fields** are locked too:

- When the parent has a constructor, the field is locked as soon as that
  constructor returns, so the subclass's constructor cannot change it after
  `parent(...)`.
- When the parent has none, the subclass's constructor may set the field, and it
  is locked when construction ends.
- A class without any constructor locks its set-once fields, its own and
  inherited, as soon as the object exists. `parseAs` and `rows.as(Class)` still
  fill them in.
- When a subclass [declares the field
  again](#declaring-a-parents-field-again), only its own declaration counts. Without
  `@immutable` there, the field can change.

## Data classes

Many classes only hold values, and need the same few methods each time.
`@dataclass` writes those for you from the declared fields:

<!-- doctest:run -->
```gb
import io;

@dataclass
class Point {
    int x;
    int y = 0;
}

let p = Point(1, 2);
io.println(p);
io.println(p == Point(1, 2));
io.println(p.with({"y": 9}));
io.println(Point(5));
```

```text
Point(x=1, y=2)
true
Point(x=1, y=9)
Point(x=5, y=0)
```

You get:

- a constructor that takes the fields in the order you declared them, where a
  field with a default is optional;
- equality that compares every field (`__eq`);
- readable printing (`__string`);
- `with(...)`, which returns a new instance with the named fields replaced and
  leaves the original alone.

A member you write yourself takes the place of the generated one, whether it is
the constructor, `__eq`, `__string` or `with`.

`@dataclass` uses the class's own fields and is meant for flat classes. A data
class that extends another class must declare its own constructor.

### Frozen data classes

`@dataclass(frozen: true)` also freezes each instance, exactly as `@immutable`
does. The result behaves like a plain value, so you can use it as a dict key or
in a set, where two instances with equal fields are the same key:

<!-- doctest:run -->
```gb
import io;

@dataclass(frozen: true)
class Money {
    int cents;
}

let prices = {Money(100), Money(100), Money(200)};
io.println(prices.length());
io.println(prices.contains(Money(100)));
io.println(Money(500).with({"cents": 250}));
```

```text
2
true
Money(cents=250)
```

Only frozen instances are matched by value. An instance that can change is
matched by identity, so that changing it cannot break the dict that holds it.
The key includes the class, so a class of the same name in another module gives
a different key.

## Method overloading

A class may have several methods, or several constructors, with the same name.
They must differ in the number or types of their parameters, and each call runs
the one that fits its arguments best:

<!-- doctest:run -->
```gb
import io;

class Printer {
    string prefix;

    func Printer() {
        this.prefix = "";
    }

    func Printer(string prefix) {
        this.prefix = prefix;
    }

    func print(string s): void {
        io.println("${this.prefix}string: ${s}");
    }

    func print(int n): void {
        io.println("${this.prefix}int: ${n}");
    }

    func print(string label, int n): void {
        io.println("${this.prefix}${label}: ${n}");
    }
}

let p = Printer();
p.print("hello");
p.print(42);
Printer("> ").print("count", 7);
```

```text
string: hello
int: 42
> count: 7
```

**Argument names count too.** With constructors `Span(float length, int start)`
and `Span(int end, int length)`, `Span(length: 3, start: 1)` runs the first, the
only one with both names, although `Span(3, 1)` runs the second.

**When nothing fits**, or several fit equally well, you get a type error at run
time that names the method and the arguments passed.

**Subclasses inherit overloads.** A subclass sees its own overloads plus every
parent overload it does not override, so overriding one leaves the others
callable. See [Inherited
overloads](06a-inheritance-interfaces.md#inherited-overloads).

### Overloads that differ by return type

Overloads may even have the same parameters and differ only in what they return.
The type your code expects then picks one:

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

This works for methods, static methods, interface methods, enum methods and
`__invoke`. The expected type comes from a typed variable, a typed parameter or
a declared return type. Without one, as in `source.read(7);`,
`let row = source.read(7);` or `any row = source.read(7);`, overloads that
differ only by return type raise "ambiguous overload". The same goes for enum
methods and hook methods such as `__call`. An operator or index hook (`__add`,
`__index`) never uses the expected type.

The choice is made in this order:

1. The arguments choose, as for any overloaded call.
2. When several overloads accept them, the one declared on the most-derived
   class wins (the class furthest from the root of the inheritance chain).
3. When that class declares several, the one whose return type is closest to the
   expected type wins. The same type is closest, `?` included: `User u = ...`
   picks `find(int): User` over `find(int): ?User`, and `?User u = ...` picks
   the other. An overload that returns `?User` still answers a `User` variable
   when nothing closer fits. Two that are equally close are ambiguous.

**Integer literals.** A literal is not yet an `int` in a static call on a class
of the same file, or in a `parent` call, so the expected type can decide more.
Take `make(int): Shape` and `make(float): Circle`, where `Circle` extends
`Shape`:

- `Circle c = Maker.make(1);` runs the `float` overload, as a call to a plain
  function does. So do `Maker.make(size: 1)`, a call through a class held in a
  variable, and a literal in a written-out spread, `Maker.make(...[1])`.
- A variable of type `int` runs the `int` overload, and the assignment then
  raises `TypeError`.
- The overloads of an imported parent take part in the same way.

A method taken as a value, such as `let make = Maker.make;`, and an object with
`__invoke` are called as functions are: see [Function
overloading](05-functions-callables.md#function-overloading).

### Method values of overloaded methods

You can take a method as a value and call it later. If its name is overloaded,
the value carries all the overloads, and each call picks one just as a direct
call would. With the `Printer` above:

```gb
let show = p.print;
show("hello");           # string: hello
show(42);                # int: 42
show("count", 7);        # count: 7
show(n: 5);              # int: 5
```

That covers own and inherited overloads (also from a parent in another module),
the most-derived rule, named arguments, spreads and defaults. It does not matter
how the value is reached: from a variable or field, by a native callback such as
`list.map` or `sortBy`, in another module, or through `reflect.method` and
`reflect.staticMethod`. Static methods (`Class.make`) and overloaded enum
methods behave the same way.

**Errors.** A call that no overload accepts raises
`no matching overload for Printer.print`, like a direct call. The value of a
method with one declaration reports that method's own error, such as
`Printer.only expects int for parameter 'n', got string` for a single
`func only(int n)`.

`geblang check` finds those errors early when the value is in a local declared
with `let`, `const` or `func` and never reassigned:
`let show = p.print; show(true);`. A value passed as an argument, stored in a
field or collection, or held in an `any` local is checked only when called.

**Identity and reflection.** Each read of an instance method makes a new value,
so `p.print is p.print` is `false`, while a stored value is identical to itself.
Reads of the same static overloads are identical (`Shape.make is Shape.make`).
`typeof` gives `func`, and the value prints as `<func print>`. Reflection
describes the first overload, as it does for an overloaded top-level function,
except `reflect.location`, which is `null`. See [Reflection](17-reflection.md).

## Changing what an object does

You cannot replace a method on a class or an object. A method is not a field, so
`user.label = () => "x"` throws `User has no field label` and the method stays
as it was; `geblang check` reports it when the class is known. When a behaviour
needs to vary, make that part of the design:

- **Depend on an [interface](06a-inheritance-interfaces.md#interfaces)** and
  pass the implementation in, so a test can pass a fake.
- **Use a subclass** that [overrides](06a-inheritance-interfaces.md#inheritance)
  the method.
- **Keep a function in a field** when the behaviour itself is what varies:

<!-- doctest:run -->
```gb
import io;
import random;

class Dice {
    callable roll;

    func Dice() {
        this.roll = () => random.intRange(1, 7);
    }
}

let dice = Dice();
dice.roll = () => 6;   # a test wants the same answer every time
io.println((dice.roll)());
```

```text
6
```

The brackets in `(dice.roll)()` read the field first, then call what it holds.

Tests have one exception.
[`test.patch`](stdlib/18-reflect-test.md#patching-methods) replaces an instance
method on a class or on one object, and the runner puts it back after each test.
Use it for code you cannot restructure, such as a class that creates its own
collaborators. Prefer the designs above when you can: a patch ties the test to
the method's name and to how the code calls it internally.

## Classes as values

A class is itself a value. You can keep it in a variable or a list, pass it to a
function, and construct it later:

<!-- doctest:run -->
```gb
import io;

class Circle {
    int size;

    func Circle(int size = 1) {
        this.size = size;
    }

    static func unit(): Circle {
        return Circle();
    }
}

any shape = Circle;
io.println(shape(size: 4).size);
io.println(shape.unit().size);
```

```text
4
1
```

Calling the variable does exactly what calling the class by name does, with
named arguments, defaults, overloads and dict spread, whether the class is
declared here or imported. The variable also reaches the class's static methods
and fields, inherited ones included.

A class is not an instance of itself. Passing `Circle` where a `Circle`, or a
parent class or interface, is expected raises a `TypeError` that ends "got
class", and `geblang check` reports it for a class of the same module. Declare a
parameter that takes classes as `any` or as a type parameter.

## When a class can be used

You can call a function above the line that declares it, but a class or an enum
exists only once the program reaches its declaration. Code above it may mention
the class inside a function, as long as that function is not called too early:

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

Before the declaration has run:

- constructing the class, using it as a value, or reading, writing or calling a
  static member throws this `RuntimeError`;
- `instanceof` against the class is `false`;
- an interface's name used as a value, or its `.type`, throws the same error
  (`"Shape" is not declared`), while type annotations, `implements`, casts and
  `instanceof` against the interface already work.

The top level of an imported module follows the same rules. `extends` and
`implements` may name something declared further down: see [Extending a class
declared later](06a-inheritance-interfaces.md#extending-a-class-declared-later).
