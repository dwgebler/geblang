# Generics

<!-- docsite:split-from 03-types.md -->

A generic function or class works with any type, and still knows which type it
is working with. Write one when you would otherwise copy the same code for `int`
and for `string`, or fall back on `any` and lose the checks.

Start with the first two sections, which are all you need for most code. The
rest answers particular questions:

| You want to | See |
|---|---|
| Write one function that works for many types | [Your first generic function](#your-first-generic-function) |
| Write a container or wrapper class | [Your first generic class](#your-first-generic-class) |
| Know when to write `<int>` in a call | [Type inference](#type-inference) |
| Accept only types that have certain methods | [Constraints](#constraints) |
| Test against `T`, or create a `T` | [Using T inside generic code](#using-t-inside-generic-code) |
| Know when a wrong type is caught | [When T is checked](#when-t-is-checked) |
| Understand why `Box<Dog>` is not a `Box<Animal>` | [Invariance](#invariance) |
| Pass a `list<Dog>` where a `list<Animal>` is expected | [Typed collections](#covariance-for-built-in-collections) |

<a id="generics"></a>

## Your first generic function

Suppose you want the first item of a list, or `null` if the list is empty. With
`any` you can write it once, but the caller gets back a value of unknown type:

```gb
func first(list items): any {
    return items.length() > 0 ? items[0] : null;
}
```

A **type parameter** keeps the connection between what goes in and what comes
out. It is a name in angle brackets after the function's name, and it stands for
a type that is chosen at each call:

<!-- doctest:run -->
```gb
import io;

func first<T>(list<T> items): ?T {
    return items.length() > 0 ? items[0] : null;
}

?string name = first(["Ada", "Grace"]);    # T is string
?int number = first([10, 20]);             # T is int
io.println(name);
io.println(number);
```

```text
Ada
10
```

Read `first<T>(list<T> items): ?T` as "for any type `T`, take a list of `T` and
return a `T` or null". Geblang works out `T` from the argument, so
`string wrong = first([10, 20]);` is an error, which the `any` version could not
tell you.

<a id="container-types"></a>

Functions that work through a collection follow the same pattern. This one is
called with `sumBy(orders, func(Order o): int { return o.amount; })`:

```gb
func sumBy<T>(list<T> items, func selector): int {
    int total = 0;
    for (item in items) {
        total = total + selector(item);
    }
    return total;
}
```

## Your first generic class

A class can have type parameters too. You choose the type when you create an
object, and the whole object then sticks to it:

<!-- doctest:run -->
```gb
import io;

class Basket<T> {
    list<T> items = [];

    func add(T item): void {
        this.items.push(item);
    }

    func last(): T {
        return this.items[-1];
    }
}

let words = Basket<string>();
words.add("apple");
io.println(words.last().upper());

any input = 42;                  # a value from outside the program
try {
    words.add(input);
} catch (TypeError e) {
    io.println(e.message);
}
```

```text
APPLE
Basket.add expects string for parameter 'item', got int
```

`T` can be used wherever a type goes: in fields, parameters, return types and
local variables. A class may have several parameters, as in `class Pair<A, B>`.

### Generics on methods and interfaces

A single method can have type parameters of its own, whether or not its class is
generic. An interface can be generic as well:

```gb
class Converter {
    func to<T>(string raw): T {
        return raw as T;
    }
}

interface Container<T> {
    func get(): T;
    func set(T value): void;
}
```

You call the method with `Converter().to<int>("42")`, and implement the
interface with `class Shelf implements Container<string>`. A field that the
interface asks for gets the type argument as well: see [interface
properties](06a-inheritance-interfaces.md#interface-properties).

## Type inference

You rarely write the type for a function, because the arguments show it. Any
expression will do, including another call: with `func ident<T>(T x): T`,
`ident(getOne())` takes `T` from the result of `getOne()`.

For a class, write it when the constructor's arguments do not show it.
`Basket()` above has no arguments, so you need `Basket<string>()`.

**The expected type does not count for a function.** With `func make<T>(): T`,
`User u = make();` leaves `T` unknown, and you have to write `make<User>()`.
`geblang check` reports a call that can never settle a `T` that the function
[uses as a value](#type-parameters-as-values):
`type parameter T of make cannot be inferred; pass a type argument`.

**Inside other types.** An inferred `T` can sit at any depth. With
`func wrapList<T>(T x): Box<list<T>>`, the call `wrapList(p)` returns a
`Box<list<Point>>` and passes the return check. The same holds for parameters
(`func takes<T>(T x, Box<list<T>> b)`), generator yields, fields, methods,
static methods and constructors, in any module. An inferred `T` matches whatever
the value has in its place, so only the shape around it is checked: a
`Box<set<Point>>` is still refused where `Box<list<T>>` is declared. With an
explicit type argument (`wrapList<Point>(p)`) the full type is checked.

## Names of type parameters

`T`, `K`, `V` and `Item` are typical names. A type parameter cannot have the
name of a built-in type, in upper or lower case. `class Box<string>` and
`func f<Int>(...)` do not compile:
`cannot use built-in type name "string" as a type parameter name`.

It may share its name with a class, interface, enum or alias, whether declared
in the same file or imported. The parameter wins inside its function, class,
interface or method. Everywhere else the other type keeps its meaning:

<!-- doctest:run -->
```gb
import io;

type Item = int;

func wrap<Item>(Item value): list<Item> {
    return [value];      # Item is the type parameter
}

Item count = 3;          # Item is int
io.println(wrap("a"));
io.println(count);
```

```text
["a"]
3
```

If you need both types in one place, rename the parameter. The exact rules:

- The parameter wins in every use: `list<Item>`, `instanceof`, casts,
  `Item.type`, and `Item` as a value. In `class Repo<Item>`, `Item(...)` and
  `Item.create()` use the class that `Item` stands for.
- Two things keep their own meaning: a variable, parameter or function of that
  name inside the generic code, and the class's type parameters in a `static`
  method, where they are not bound.
- A value typed by the parameter may go where the class of that name, or a type
  that class fits, is expected, as in `Shape s = item;` where `Item` implements
  `Shape`. It is checked when the line runs, and an object that does not fit is
  a `TypeError`.
- At the `geblang repl` prompt this holds within one entry. An alias from an
  earlier entry still hides a type parameter of the same name.

## Constraints

Some generic code needs to do more than hold a value: it has to call a method on
it. Put `implements` and an interface after the type parameter. Only types that
implement the interface are then accepted, and you can call its methods:

<!-- doctest:run -->
```gb
import io;

interface Printable {
    func print(): string;
}

class Invoice implements Printable {
    func print(): string {
        return "invoice 17";
    }
}

func show<T implements Printable>(T item): string {
    return "[" + item.print() + "]";
}

io.println(show(Invoice()));
```

```text
[invoice 17]
```

Without the constraint, nobody checks that `T` has the method. The program starts,
and a call with a type that lacks it raises `RuntimeError`
(`unknown method int.print`).

**More than one type.** `|` means the type must satisfy at least one, and `&`
means it must satisfy all:

```gb
func move<T implements Swimmer | Runner>(T item): void {}              # either

func persist<T implements Printable & Persistable>(T item): void {}    # both
```

`<T implements Printable, Persistable>` is a shorthand for `&`, and
`geblang fmt` rewrites it to `&`.

**Primitives and classes.** A constraint does not have to be an interface. A
primitive name (`string`, `int`, `float`, `bool`, `decimal`, `bytes`) accepts
exactly that type. A class name accepts the class and its subclasses. For these
you may leave out the word `implements`: `<T string | int>` is the same as
`<T implements string | int>`, on functions and classes. `geblang fmt` writes
the longer form.

<!-- doctest:run -->
```gb
import io;

class Holder<T implements string | int> {
    T value;
    func Holder(T value) {
        this.value = value;
    }
}

io.println(Holder(7).value);
try {
    Holder(true);
} catch (TypeError e) {
    io.println(e.message);
}
```

```text
7
type bool does not satisfy constraint string|int for type parameter T
```

## Using T inside generic code

In some languages type parameters exist only for the compiler and are gone when
the program runs. In Geblang they are **reified**: the running program knows
what each `T` stands for, which is called its **binding**. Your code can use
that.

### Reified type bindings

You can test a value against `T`:

<!-- doctest:run -->
```gb
import io;

func assertIs<T>(any value): bool {
    return value instanceof T;
}

io.println(assertIs<string>("hello"));
io.println(assertIs<int>("hello"));
```

```text
true
false
```

The parameter is `any value` on purpose. With `T value`, the `int` call would be
refused before the body ran, since a parameter of type `T` accepts only a `T`.

In a method, `T` is the type the object was created with. After
`let b = Basket<string>();`, `value instanceof T` in any method of `b` tests for
`string`.

**Which class counts.** With `T` bound to a class, interface or enum, the test
is exact about modules, like any
[`instanceof`](03b-unions-casts.md#classes-with-the-same-name). It matches the
declaration that the caller's type argument names, and its subclasses or
implementers, however the caller reached it: directly, through an import alias,
a `from` import or a type alias. A type of the same name from another module
does not match. This holds inside larger types too, such as `list<T>`, `T[]`,
`?T`, `T | int` and `dict<string, T>`.

**A type argument means what it means to the caller.** `lib.isT<Point>(p)` tests
against the caller's `Point`, and `lib.Box<Point>(p)` binds `T` to it, even when
`lib` declares or imports its own `Point`. Types written inside `Box` itself
keep their meaning in `lib`.

### Type parameters as values

You can use `T` wherever a class can be used as a value: call it to create an
object, or hand it to `json.parseAs` or `reflect`:

```gb
import json;

class User {
    int id = 0;
    string name = "";
}

func decode<T>(string body): T {
    return json.parseAs(body, T);
}

func make<T>(): T {
    return T();
}

let u = decode<User>("{\"id\": 1, \"name\": \"Mara\"}");   # a checked User
let blank = make<User>();
```

`T` must be bound, by an explicit type argument (`decode<User>(...)`) or by an
argument whose parameter type mentions `T`. What you get depends on the binding:

| Binding | `T` as a value |
|---------|----------------|
| A class (`User`) | The class, exactly as writing `User`. |
| A generic class (`Box<int>`) | The class with its type arguments, shown as `<class Box<int>>`. |
| An interface or enum (`Shape`, `Color`) | The interface or enum, exactly as writing `Shape`. Calling `T()` raises a `TypeError`. |
| A generic interface (`Holder<int>`) | The plain interface, exactly as writing `Holder`, so `T == Holder` is `true`. Calling `T()` raises a `TypeError`. |
| A built-in type (`int`, `string`) | The same `Type` value as writing `int`. |
| A collection, union or nullable type (`list`, `list<User>`, `dict`, `set`, `int \| string`, `?User`) | A `TypeError` naming `T` and its binding. A bare `list`, `dict` or `set`, written or inferred from an argument such as `[1]`, counts as a collection. |
| Unbound | A `TypeError` naming `T`; pass a type argument. |

A generic class keeps its arguments wherever the value is used:

- `json.parseAs(body, T)` with `T` bound to `Box<int>` builds a `Box<int>` and
  refuses a field that is not an `int`. Nested fields typed `T` are filled in as
  the bound class.
- `T(...)` makes the same checks as `Box<int>(...)`.
- It equals only the same class with the same arguments, so `T == Box` is
  `false` when `T` is `Box<int>`.

<a id="reified-generics-on-user-defined-classes"></a>

### Inspecting type bindings

`reflect.typeBindings(instance)` returns a dict from each type parameter's name
to the type it stands for. This is how a framework or a serializer finds out
what a container holds:

<!-- doctest:run -->
```gb
import io;
import reflect;

class Pair<A, B> {
    A first;
    B second;
    func Pair(A first, B second) {
        this.first = first;
        this.second = second;
    }
}

func twice<T>(T v): Pair<T, T> {
    return Pair(v, v);
}

let p = Pair<string, int>("age", 36);
io.println(reflect.typeBindings(p));
io.println(reflect.typeBindings(p)["A"]);
io.println(reflect.typeBindings(twice("hello")));
io.println(typeof(p) == Pair);
```

```text
{"A": "string", "B": "int"}
string
{"A": "string", "B": "string"}
true
```

The third line shows that bindings carry over to objects a generic function
builds, whether `T` was inferred or written. A bound class is reported with its
module, unless it is declared in the program's entry file. `typeof` gives the
class without its arguments. When you want `typeof` as a function that you can
pass around, use `reflect.typeOf(value)`.

### Generics across function boundaries

**Calling another generic function.** A generic function or method can pass a
value of its own type `T` to another one. `geblang check` compares the two
constraints and reports the call when no value can meet both. Otherwise the
constraint is checked for the actual type when the call runs.

**Lambdas.** A lambda in the body of a generic function shares its `T`, and so
does a generic function that you mention by name and pass as a value: it takes
the binding at the moment you mention it. The types stay checked even when a
library function makes the call:

```gb
import collections;

interface Scored {
    func score(): int;
}

func topBy<T implements Scored>(list<T> items): T {
    # called with a list<Player>, T is Player inside the lambda too
    return collections.maxBy(items, func(T x): int { return x.score(); });
}
```

If the code around the lambda has no binding for `T`, for example because the
lambda left the place it was created in and is called later from somewhere else,
the parameter accepts any value.

## When T is checked

Writing the type makes it a rule. A mismatch that shows in the source is
reported before the program runs, and any other raises a `TypeError` when the
value arrives.

### Enforcement of explicit type arguments

When you write the type arguments of a constructor or function call, they
replace the type parameters everywhere in the signature (as in Kotlin, Swift,
Rust and C#), and arguments that do not fit are refused:

<!-- doctest:run -->
```gb
import io;

class Box<T> {
    T value;
    func Box(T value) {
        this.value = value;
    }
}

any input = 42;
try {
    Box<string>(input);
} catch (TypeError e) {
    io.println(e.message);
}
```

```text
Box expects string for parameter 'value', got int
```

`Box<string>(42)`, with the number in plain sight, is reported as
`error[semantic]` by `geblang check`, and by `geblang run`, `test` and `build`
before anything runs. Likewise, with `func id<T>(T value): T`, `id<int>("hi")`
is a type error. Error messages name the type that `T` stands for, also in
nested types such as `list<int>`. To accept any value and test it yourself,
declare the parameter `any`.

- **Subtypes pass.** `Pen<Animal>(Dog())` is fine.
- **Without type arguments** the type comes from the values: `Box(42)` makes `T`
  an `int`.
- **A declared type counts as explicit** when the constructor call of the same
  class stands directly after it: `Box<int> x = Box("text")` is checked exactly
  like `Box<int>("text")` and is refused. The declared type also wins over
  inference for the recorded binding. A `let` without a type leaves it to
  inference.
- **Numbers convert.** An `int` for a `T` that is `float` or `decimal` becomes
  that type, as it does [for any
  parameter](03-types.md#passing-an-int-where-a-decimal-or-float-is-expected).
- **Overloaded constructors.** The type arguments help to choose. With both
  `Box(T value)` and `Box(int value)`, `Box<string>(42)` is not ambiguous: `T`
  is `string`, which rules out the first, so `Box(int value)` runs. They only
  break ties. With a single candidate, you still get the error for the parameter
  that does not fit.

**Default values are checked too.** Give a parameter of type `T` a default only
when it fits every type the class is used with. With
`func Range(T low, T step = 1)`, `Range<float>(start)` stores two `float` values
even when `start` is an `int`, but
`Range<string>("a")` raises
`Range expects string for parameter 'step', got int as its default value`.

### Methods, subclasses and results

**Methods.** A method parameter typed `T` is checked against the type of the
object, as `Basket.add` was above. A method's own type parameters
(`func tag<U>(U label)`) are chosen per call as usual.

**Subclasses.** With `class IntBox extends Box<int>`, every `IntBox` has `T`
bound to `int`, so an inherited `put("nope")` throws. Each class sees its own
type parameters, even when the names are the same. The `extends` clause says
what the parent's stand for:

<!-- doctest:run -->
```gb
import io;

class Box<T> {
    list<T> values = [] as list<T>;

    func put(T value): void {
        this.values.push(value);
    }

    func holds(any value): bool {
        return value instanceof T;    # list<int> for a ListBox<int>
    }
}

class ListBox<T> extends Box<list<T>> {
    func isElement(any value): bool {
        return value instanceof T;    # int for a ListBox<int>
    }
}

let box = ListBox<int>();
box.put([1, 2]);
io.println("${box.values} ${box.holds([3])} ${box.isElement(3)}");
```

```text
[[1, 2]] true true
```

**What `geblang check` can follow.** It knows the types of an object's own and
inherited methods, imported classes included, so passing a known `string` where
`T` is `int` is a static error. A value whose type is unknown is checked when
the method runs. The checker also follows results: a method that returns `T`,
`?T`, `list<T>` or the generic class itself gives that type with the object's
own type filled in. After `let b = Shop<Product>().add(Product("KB-01"));`,
where `add` returns the shop, `b.add("KB-03")` is rejected as
`Shop.add expects Product for parameter 'item', got string`.

This covers chained calls, inherited, static and imported methods, an untyped
`let` that holds the result (unless the program assigns to that name again),
typed declarations, and fields typed `T` read or written through the result. A
result that you use as an argument, or assign to a typed target, is still
accepted when a value of its declared type might fit, such as a subclass.

**Returns, local variables and casts** that mention `T` are checked against its
type as well, except in an object created without a type. See
[Checks on a type parameter](03b-unions-casts.md#checks-on-a-type-parameter).

**`instanceof` with type arguments** is true when the class matches and the
arguments match exactly. A `Box<string>` is a `Box<string>` and a plain `Box`,
but not a `Box<int>`.

## Invariance

A `Dog` is an `Animal`, but a `Box<Dog>` is not a `Box<Animal>`. If it were, a
function that takes a `Box<Animal>` could put a `Cat` into your box of dogs. So
generic classes are **invariant**: the type arguments must be the same, not
merely related.

```gb
class Animal {}

class Dog extends Animal {}

class Box<T> {
    func Box() {}
}

Box<Animal> b = Box<Dog>();    # error: cannot assign Box<Dog> to Box<Animal> b

func consume(Box<Animal> b): void {}

consume(Box<Dog>());           # error: consume expects Box<Animal> for argument 1, got Box<Dog>; generic class type arguments are invariant
```

`geblang check` and the compiler report these. If the types are not visible in
the source, the call is refused when it runs. A `Box()` created without type
arguments is accepted, and takes its binding from the parameter's type at that
point.

### Generic interfaces

Interfaces are invariant too. The type argument comes from the `implements`
clause of the class:

```gb
interface Holder<T> {
    func get(): T;
}

class IntHolder implements Holder<int> {
    func get(): int {
        return 1;
    }
}

Holder<string> h = IntHolder();         # error: cannot assign IntHolder to Holder<string> h

IntHolder() instanceof Holder<int>;     # true
IntHolder() instanceof Holder<string>;  # false
```

- This applies to declarations, parameters, returns, fields, casts, `instanceof`
  and match type patterns. The class may implement `Holder<int>` directly,
  through a parent class, or through an interface
  (`interface Titled<A> extends Holder<A>`), in any module. Aliases such as
  `type TextHolder = Holder<string>` are checked the same way.
- `geblang check` reports a contradiction that it can see. It follows interfaces
  and their implementers into other source modules, whether you write the
  interface with its module (`gh.Holder<string>`), through an import alias or a
  `from` import, and whether the binding comes from an imported class, a local
  class, or a local interface that extends an imported one. A constructor call
  on an imported class (`gh.IntHolder()`) counts as that class.
- A raw implementer (`class Raw<T> implements Holder<T>`, created as `Raw()`) is
  accepted for every argument, like any [raw
  object](03b-unions-casts.md#classes-created-without-type-arguments).
- Elements of a collection follow the rule as well. A `list<Holder<int>>` (or a
  `dict`, `set`, `Holder<int>[]` or nested type) accepts classes, subclasses,
  enums and implementers through another interface that bind `int`, and raw
  implementers. It refuses an element that binds something else.
  `list<Holder<any>>` accepts any `Holder`.

## Covariance for built-in collections

`list<T>`, `set<T>` and `dict<K, V>` are more flexible than your own generic
classes. They are **covariant**: a `list<Dog>` is accepted where a
`list<Animal>` is expected, and any list is accepted as `list<any>`.

This is safe because the list remembers what it holds. Every write is checked
against that, not against the type of the variable you write through. So a
function that receives your `list<Dog>` as a `list<Animal>` can read it, but
cannot add a `Cat`:

<!-- doctest:run -->
```gb
import io;

class Animal {}

class Dog extends Animal {}

class Cat extends Animal {}

func addCat(list<Animal> xs): void {
    io.println("got ${xs.length()} animal");
    xs.push(Cat());
}

list<Dog> dogs = [Dog()];
try {
    addCat(dogs);
} catch (TypeError e) {
    io.println(e.message);
}
```

```text
got 1 animal
cannot push Cat to list<Dog>
```

An unrelated element type is refused, by `geblang check` and at run time.
Numbers in a collection never convert, although a single `int` does: a
`list<int>` is neither a `list<float>` nor a `list<string>`.

### Writing to a typed collection

The checked writes are `push`, `append`, `insert`, `prepend`, `unshift`, `fill`,
`extend`, index assignment, `list.set`, dict keys and values (`dict.set` and
`dict.insert` included) and `set.add`. A value passes if it is of the element
type, a subclass, or implements the element's interface. `null` may go into a
`list<?int>` or a `dict<string, ?int>`, but not into a `list<int>`.

When `geblang check` knows both the collection's type and the value's type, it
reports the mismatch before the program runs, and so do `geblang run` and
`test`:

```gb
list<string> names = ["a"];
names[0] = 1;          # error: cannot assign int to list<string>
dict<string, int> ages = {};
ages[2] = 30;          # error: cannot use int key in dict<string, int>
list<float> samples = [1.0f];
samples[0] = 2;        # error: cannot assign int to list<float>
samples.push(2);       # error: cannot use int as list<float>.push element of samples
samples.push(2.0f);    # ok
list<int | float> mixed = [];
mixed.push(2);         # ok: int is a member of the union
```

This covers variables, parameters, fields, nested elements, exported variables
of another module, compound assignment, `??=`, and each branch of `?:` and `??`.
An `int`, literal or not, is not accepted for a `float` or `decimal` element,
including `?float` and a union without `int`, such as `string | float`. A value
typed `any`, or a collection in an untyped `let`, is left to the runtime check.

### Collections inside collections

When the elements are collections themselves, the whole nested type is checked.
A `list<list<int>>` (or a `dict<string, list<int>>`, `set<list<int>>`,
`list<list<list<int>>>`) accepts:

- a collection whose own element type fits, such as a `list<int>`;
- a collection with no recorded type, such as a literal held in an `any`, if its
  contents fit at every depth. It then takes on the element type, so later
  writes to it are checked, whichever variable you use.

Anything else throws: a `list<string>`, a `list<any>` (even one that holds only
`int` values), or an untyped `[1, "s"]`. The message names only the outer kind:

<!-- doctest:run -->
```gb
import io;

list<list<int>> grid = [[1]];
any words = ["s"];
try {
    grid.push(words);
} catch (TypeError e) {
    io.println(e.message);
}

any row = [2, 3];
grid.push(row);        # row is now a list<int>
try {
    row.push("x");
} catch (TypeError e) {
    io.println(e.message);
}
```

```text
cannot push list to list<list<int>>
cannot push string to list<int>
```

Inner collections keep their type as well: a row that you read back out of
`grid`, even into an `any`, still refuses a `string`.

### Collections in generic code

**Fields.** In `class Box<T> { T item; }`, a `Box<list<Point>>` stores its list
as a `list<Point>`, so a later `box.item.push(other)` is checked against
`Point`. So does a `Box<list<T>>` built in generic code where `T` is `Point`.
This holds for dicts, sets and nested collections, for inherited fields, and for
classes from another module.

**Local variables.** A local whose type mentions a type parameter (`list<T>`,
`dict<string, T>`, `set<T>`, `T[]`, `list<list<T>>`) is checked against the
bound type, and remembers it. In `func wrap<T>(T x)` called as `wrap<Point>(p)`,
`list<T> xs = [x]` becomes a `list<Point>`. A later `xs.push(other)` raises
`cannot push Other to list<Point>`, and assigning a list that holds an `Other`
raises
`type error: cannot assign list to list<T> (list<Point>) (element at index 0 is Other)`.
This applies in functions, methods, static methods, constructors, closures,
generators and loop variables, and to generics from another module. If `T`
cannot be inferred, the local is not checked.

## Generic type parameters and built-in collections

A plain `[1, 2, 3]` in a `let` is just a list. It gets a recorded element type
when it passes through a typed declaration or parameter. Nested collections
inside it get one too. You can see the difference:

<!-- doctest:run -->
```gb
import io;
import reflect;

list<int> xs = [1, 2, 3];
io.println(reflect.typeBindings(xs));
io.println(xs instanceof list<string>);

let raw = [1, 2, 3];
io.println(reflect.typeBindings(raw));
io.println(raw instanceof list<int>);        # looks at each element
io.println(raw instanceof list<string>);

io.println(typeof(xs));                      # never list<int>
```

```text
{"T": "int"}
false
{}
true
false
list
```

`reflect.typeBindings` gives `{"K": "...", "V": "..."}` for a `dict<K, V>` and
`{"T": "..."}` for a `set<T>`. It reports the element type without its `?`, so a
`list<?int>` reports `int`. There is no `Type<T>` expression.

**How `instanceof` decides.** With a recorded type, it compares types. Without
one, it looks at the elements:

- Everything fits `any`: every list is a `list<any>`, and every `dict<K, V>` is
  a `dict<K, any>`.
- For a union, each element, or the recorded type, must match one of its
  members: `[1, "f", true] instanceof list<string | bool | int>` and
  `xs instanceof list<int | string>` are both true.
- A `list<int>` is a `list<?int>`, but a `list<?int>` is not a `list<int>`.
- Classes, interfaces and enums are compared by module, with or without a
  recorded type. After `from shapes import Point as P`, a `list<P>` matches
  `list<shapes.Point>` and `list<P>`, but not `list<Point>` if your module
  declares its own `Point`. A list without a recorded type passes when every
  element is an instance of the named class or a subclass. Nested, nullable and
  union element types follow the same rule.

**At a typed parameter or variable**, both the kind and every element are
checked, and the message names the first element that does not fit. The same
check runs when you [declare or reassign a typed
variable](03b-unions-casts.md#runtime-checks-on-typed-variables):

<!-- doctest:run -->
```gb
import io;

func sumInts(list<int> items): int {
    int total = 0;
    for (item in items) {
        total = total + item;
    }
    return total;
}

any words = ["a", "b"];
io.println(sumInts([1, 2, 3]));
try {
    sumInts(words);
} catch (TypeError e) {
    io.println(e.message);
}
try {
    list<int> bad = words;
} catch (TypeError e) {
    io.println(e.message);
}
```

```text
6
sumInts expects list<int> for parameter 'items', got list (element at index 0 is string)
type error: cannot assign list to list<int> (element at index 0 is string)
```

If you want a message of your own, inspect the elements before the call. A
mismatch visible in the source, such as `sumInts(["a", "b"])`, is reported
before the program runs.

**Cost.** The first check of a collection looks at every element. After that the
recorded type is enough, so passing it to another compatible typed parameter
takes no scan.

**Mixed lists stay mixed.** The recorded type belongs to the collection, not to
the variable. Passing it as a wider type, or holding it in an `any`, changes
nothing. A `list<any>` that happens to hold only `int` values can be passed to a
`list<int>` parameter, but it stays a `list<any>`. You can add a string later,
and the next `list<int>` call refuses it. Such a list is scanned at every call.
See [collection semantics](stdlib/08-collections.md) for nested writes and
copies.
