# Unions, casts and type checks

<!-- docsite:split-from 03-types.md -->

Sometimes one type is not enough. A function may take a number or a name, a
value may arrive as text when you need an `int`, or you may hold an `any` and
have to find out what it is. This chapter covers the tools for that, and then
says exactly when Geblang checks a type and what happens if the check fails.

| You want to | Use |
|---|---|
| Find out what a value is | [`instanceof`](#casts-and-type-checks), or [`typeof` for an exact match](#exact-types-with-typeof) |
| Turn a value into another type | [`as`](#casts-and-type-checks) |
| Convert text that may be invalid | [`toIntOrNull` and friends](#text-that-may-be-invalid) |
| Accept one of several types | [Union types](#union-types) |
| Require several interfaces at once | [Intersections](#intersections) |
| Know what is checked, and when | [Runtime return checks](#runtime-return-checks) and [runtime checks on typed variables](#runtime-checks-on-typed-variables) |
| Know what `as T` does in a generic class | [Checks on a type parameter](#checks-on-a-type-parameter) |

## Casts and type checks

`value instanceof T` asks whether a value is of a type. `value as T` gives you
the value as that type, converting it if there is a sensible conversion, and
throws if there is none:

<!-- doctest:run -->
```gb
import io;

func describe(any value): string {
    if (value instanceof int) {
        return "the number ${value + 1} comes next";
    }
    return "text: " + (value as string);
}

io.println(describe(41));
io.println(describe("hello"));
io.println(("42" as int) + 1);

try {
    io.println("abc" as int);
} catch (ValueError e) {
    io.println(e.message);
}
```

```text
the number 42 comes next
text: hello
43
invalid integer literal "abc"
```

Inside the `if`, `value` already counts as an `int`, so no cast is needed there.
See [Narrowing and assignment](03-types.md#narrowing-and-assignment).

`instanceof` also accepts subclasses of a class, and classes that implement an
interface.

**Nullable targets.** `v instanceof any` is true for every value, including
`null`. `v instanceof ?T` is true when `v` is `null` or `v instanceof T` is
true. This holds for every kind of `T`: primitives, classes, interfaces, enums,
generic types such as `?list<int>`, unions and aliases. Match type patterns
(`case ?int n`) follow the same rule. Elements keep their own rule, so
`[null] instanceof list<int>` is false.

<!-- doctest:run -->
```gb
import io;

class P {}

io.println(null instanceof any);
io.println(null instanceof ?int);
io.println(5 instanceof ?int);
io.println("x" instanceof ?int);
io.println(P() instanceof ?P);
io.println(null instanceof P);
```

```text
true
true
true
false
true
false
```

### Exact types with typeof

`typeof(value)` gives the type itself, and `value.type` is a shorter way to
write it for values without a field named `type`. Compare it with a type name, a class name or a string. Unlike
`instanceof`, it is an exact match, so a subclass is not equal to its parent:

<!-- doctest:run -->
```gb
import io;

class User {}

class Admin extends User {}

let admin = Admin();
io.println(typeof(admin) == Admin);
io.println(typeof(admin) == "Admin");
io.println(admin.type == User);
io.println(admin instanceof User);
io.println("x".type == string);
io.println(string.type);
io.println(typeof(typeof("x")));
```

```text
true
true
false
true
true
string
Type
```

The names of primitive types (`string`, `int`, `bool`, `decimal` and so on) and
of classes can be used directly as values in these comparisons.

**A `Type` is not a string.** `"got a " + typeof(u)` is an error. Interpolate
it, or convert it with `as string`:

```gb
import io;

io.println("got a ${typeof(u)}");  # "got a User"
io.println(typeof(u) as string);   # "User"
```

### Classes with the same name

Two modules may each declare a class called `Config`. The two tools then differ:

- `typeof` compares **names**. `typeof(x) == Config` is true for any class
  called `Config`, whichever module it came from.
- `instanceof` compares the **declaration**. It finds the class or interface
  that the name on its right means in your file, and looks for that one among
  the value's class, parents and interfaces. `x instanceof a.Config` is false
  for an instance of `b.Config`.

So use `instanceof` to tell them apart. Comparing the classes themselves works
too (`a.Config == b.Config` is false), and `reflect.location(SomeClass)` tells
you which module declares a class.

**Error messages.** When a value is refused and its class or enum has the same
name as the declared type, the `TypeError` shows both modules:
`collect expects set<a.Role> return, got set<b.Role>`. This applies to returns,
yields, parameters, field writes, typed variables and casts, including the
element that a collection cast blames:
`cannot cast list to list<Part>: [0] is lib.Part, not Part`. Types declared in
the program you run have no module in front. Under `geblang -m app` the first
module is itself imported, so its types read `app.Part`.

### Checked collection and class casts

`as` checks the whole type, including the elements of a collection, however
deep, and the type arguments of a generic class. It does not convert elements:

<!-- doctest:run -->
```gb
import io;

any words = ["bad"];
try {
    let numbers = words as list<int>;
} catch (TypeError e) {
    io.println(e.message);
}
```

```text
cannot cast list to list<int>: [0] is string, not int
```

Casting a `Box<string>` to `Box<int>` raises `TypeError` in the same way. A
successful cast of an object gives you the same object, not a copy.

**Reading list types.** `T[]` is the same type as `list<T>` wherever you write
it, including in `instanceof` and explicit type arguments:
`[1] instanceof int[]` is true, and so is `isType<int[]>([1, 2])` for a generic
`isType<T>`.

| Type | Means |
|---|---|
| `?int[]` | a list of `int`, or `null` |
| `list<?int>` | a list whose elements may be `null` |
| `int[][]` | `list<list<int>>`; each `[]` adds a level, so `int[][][]` is `list<list<list<int>>>` |
| `?int[][]` | a list of `int[]`, or `null` |
| `Box<int>[]` | `list<Box<int>>` |

**Which class counts.** A class is identified by its name and the module that
declares it. An import alias or a re-export is still the same class, while an
unrelated class of the same name does not satisfy a cast. If you use the
qualified name of a factory function as a type, it means the class that the
function declares it returns, so a module that wraps a class in a function keeps
working.

Every other runtime type check uses the same rule: parameters, typed variables,
and writes into typed lists, sets and dicts (`push`, index and key assignment).
A class, interface or enum value is accepted only when the declared type, from
the module that declares it, is the value's type, one of its parent classes, or
an interface it implements (including that interface's parents). A
`list<b.Named>` refuses an object that implements `a.Named`, although both
interfaces are called `Named`. The rule follows the value: a list created as
`list<Named>` in one module keeps checking that module's `Named` after you pass
it to another.

**Types from built-in modules**, such as `datetime.Instant`, `errors.StackTrace`
and `io.FileHandle`, match under any import alias. After
`import datetime as dt;`, `dt.Instant`, `list<dt.Instant>` and
`now instanceof dt.Instant` accept the values that `datetime` returns, in every
module.

### Conversion methods

`value as type` is the usual way to convert. Primitives also have methods for it
(`toInt`, `toDecimal`, `toFloat`, `toString`, `toBool`). They do the same thing,
read well at the end of a chain, and two of them offer more control:

- `toDecimal(places)` rounds while converting: `math.pi().toDecimal(4)` is
  `3.1416`. Without an argument it is a plain cast.
- `toInt(base)` on a string reads the text in that base: `"ff".toInt(16)` is
  `255`.

Where the methods and `as` differ:

| Value | `as` | Method |
|---|---|---|
| `null` | `null as string` is `"null"` | raises `RuntimeError` |
| A list, dict, set or range | `as string` gives its text; other targets raise `TypeError` (`cannot cast list to int`) | the same: `[1, 2].toString()` is `"[1, 2]"`, as is `"${value}"`, and `toInt()` raises `TypeError` |
| A function, method value or type value (`int`) | `as string` gives its text | every conversion method raises `RuntimeError` (`unknown method func.toInt`) |

### Text that may be invalid

`"abc".toInt()` throws a `ValueError`. When invalid text is an ordinary case,
such as user input, you do not need a `try`. `toIntOrNull(base)`,
`toDecimalOrNull()` and `toFloatOrNull()` return `null` if the text cannot be
read:

<!-- doctest:run -->
```gb
import io;

for (text in ["42", "no"]) {
    io.println(text.toIntOrNull() ?? "not a number");
}
io.println("ff".toIntOrNull(16));
```

```text
42
not a number
255
```

- Without a base, they accept what `toInt()` accepts, including the prefixes
  `0x`, `0o` and `0b`, and `_` between digits. A base must be from 2 to 36.
- A mistake in the call still raises an error: `"12".toIntOrNull(1)` raises
  `ValueError`.
- `toDecimalOrNull()` and `toFloatOrNull()` read the same syntax, with the same
  precision, as `toDecimal()` and `toFloat()`.
- They tell you only that the text is a number, not that the number makes sense
  for your program.

To test without converting, ask the string:

- `isInt()` is true exactly when `toInt()` would succeed (signs, `0b`, `0o` and
  `0x`, and `_` separators included).
- `isDecimal()` is true exactly when `toDecimal()` would succeed.
- `isNumeric()` is true when either of those is.

Strings have checks for other formats too: kinds of ASCII character (`isDigits`,
`isAlpha`, `isAlphanumeric`, `isLower`, `isUpper`, `isAscii`), `isHex`,
`isUuid`, `isEmail`, `isUrl` and `isUtf8`. The [text
reference](stdlib/09-text.md#validation) has the exact rules. For rounding and
`clamp`, see [Numeric methods](03-types.md#numeric-methods).

## Union types

A union lists the types a value may have, with `|` between them. The value must
match at least one:

<!-- doctest:run -->
```gb
import io;

func find(int | string id): string {
    if (id instanceof string) {
        return "looking for the name " + id;
    }
    return "looking for number ${id}";
}

io.println(find(42));
io.println(find("ada"));
```

```text
looking for number 42
looking for the name ada
```

Test the value with `instanceof` to find out which branch you have. Inside the
test a variable counts as that type, so you can assign it to a variable of that
type without a cast. If the code that uses the value accepts any of the branches,
or `any`, you need no test.

**With null.** `?int | string` accepts an `int`, a `string` or `null`. It does
not matter whether you put the `?` on the whole union or on one of its members:

```gb
func parseAge(?int | string raw): int {
    if (raw == null) {
        return 0;
    }
    if (raw instanceof int) {
        return raw as int;
    }
    return (raw as string).toInt();
}
```

**As a return type.** The body must produce one of the types, and the caller
finds out which. This function returns an error as a value instead of throwing
it:

```gb
class NotFoundError extends Error {}

func lookup(string key): User | NotFoundError {
    let row = db.findByKey(key);
    if (row == null) {
        return NotFoundError("no user with key " + key);
    }
    return User.fromRow(row);
}
```

**For a variable or field.** Write the union directly or through a
[type alias](03-types.md#type-aliases). Every assignment is checked:

```gb
type IntOrString = int | string;

int | string code = 5;
IntOrString id = 5;
id = "a-17";          # ok: string branch
# id = 1.5;           # error: cannot assign decimal to int | string id
```

### When the value does not fit

If the compiler can see that a value cannot fit, as in `find(true)`, that is a
static error. The program does not start, so a `try` around the call cannot
catch it. A value whose type is not known in advance, because it comes through
`any`, is checked when the call runs, and raises a `TypeError` that you can
catch:

<!-- doctest:run -->
```gb
import io;

func find(int | string id): string {
    return "${id}";
}

any input = true;
try {
    find(input);
} catch (TypeError e) {
    io.println(e.message);
}
```

```text
find expects int | string for parameter 'id', got bool
```

**Other modules and methods.** The same check before running applies to union
parameters of methods, and of functions, constructors and methods imported from
another source module. It covers positional and named arguments, nullable
unions, and an alias (`type Key = int | string`) declared in the other module.
For example, `geblang check` and the compile step reject `lib.maybe(key: true)`
as `lib.maybe expects int | string for parameter 'key', got bool`.

**Passing a union on.** You can hand a union value to a function that accepts at
least one of its branches. The receiver checks the actual value when it runs.
The call is a static error only if no branch could match:

<!-- doctest:run -->
```gb
import io;

func double(int n): int {
    return n * 2;
}

func twice(int | string v): int {
    return double(v);
}

io.println(twice(21));
try {
    twice("x");
} catch (TypeError e) {
    io.println(e.message);
}
```

```text
42
double expects int for parameter 'n', got string
```

**A missing argument is reported first.** When a call through a dynamic value
(an `any` variable, a function value, a field decorator) both leaves out a
required argument and passes one of the wrong type, the error is about the
missing one. With `func two(string label, int v)`, the call `two(5)` raises
`two missing argument v`, not a `TypeError` for `label`.

### Intersections

`&` is the opposite of `|`: the value must match every type in the list. Its
main use is to require several interfaces at once, in a parameter or return
type:

```gb
func sortKey(Comparable & Hashable k): string {
    return "${k}";
}
```

An argument fits when its type satisfies every member: a class that implements
both interfaces, or a subclass of one. Passing a `Version` that implements only
`Comparable` is reported before the program runs:
`sortKey expects Comparable & Hashable for parameter 'k', got Version`. An
`any`, or a type the checker cannot see, is checked when the call runs. All this
covers functions, methods, constructors, methods of a generic class, and the
same things from another source module, positional or named, as well as an alias
of an intersection and a nullable alias (`?Key`, which also accepts `null`).

`instanceof` and match type patterns work the same way.
`v instanceof Comparable & Hashable`, or `v instanceof Key` after
`type Key = Comparable & Hashable`, is true when `v` matches every member, and
`?Key` also matches `null`. Inside `if (v instanceof Key)`, `geblang check` does
not narrow `v` to one member. It leaves `v` unchecked, so you can use it as any
of them.

### Grouping with parentheses

`&` binds tighter than `|`, so `A & B | int` means `(A & B) | int`, in
`instanceof` too. Write `A & (B | int)` for the other meaning. The return type
of a function type takes everything after its `:`, so `func(int): int | string`
returns `int | string`. To make a function type one member of a union, put it in
parentheses or give it an alias:

<!-- doctest:run -->
```gb
import io;

type IntFn = func(int): int;

func describe((func(int): int) | string op): string {
    return op instanceof string ? op : "a function";
}

func describeAlias(IntFn | string op): string {
    return op instanceof string ? op : "a function";
}

io.println(describe((int n) => n + 1));
io.println(describeAlias("label"));
```

```text
a function
label
```

A `[]` after a group, or a `?` before it, applies to the whole group:
`(int | string)[]` is a list whose elements are `int` or `string`, and
`?(int | string)[]` is that list or `null`. Error messages and reflection show
parentheses only where they are needed: `IntFn | string` appears as
`(func(int): int) | string`, and `(int | string) | bool` as
`int | string | bool`.

## Runtime return checks

A return type is a promise to the caller, and it is checked by the same rules as
a parameter. This covers primitives, collections and their elements, classes,
interfaces, enums, `func`, unions and nullable types. Only `void` and `any` are
not checked. A mismatch that the compiler cannot see raises a `TypeError`:

```gb
interface Shape {
    func area(): int;
}

class Dog {
    func Dog() {}
}

func ids(list raw): list<int> {
    return raw;
}

func first(list items): Shape {
    return items[0];
}

ids(["a"]);       # TypeError: ids expects list<int> return, got list<string>
first([Dog()]);   # TypeError: first expects Shape return, got Dog
```

**No `return` reached.** A function that runs off its end returns `null`, which
fails a return type such as `Dog` or `int`.

**No return type written.** A function, method or function literal without one
returns a dynamic value. You may pass its result to any parameter, assign it to
any typed variable, or return it from any typed function, with no error from the
compiler or `geblang check`. The place that receives it checks the actual value
at run time. `: void` is different: passing that result to a typed parameter is
an error.

```gb
func count() {
    return 5;
}

func word() {
    return "w";
}

func double(int n): int {
    return n * 2;
}

double(count());  # 10
double(word());   # TypeError: double expects int for parameter 'n', got string
```

## Runtime checks on typed variables

A typed variable holds only values of its type, however they reach it. The check
happens at the declaration, at every reassignment (compound ones such as `+=`
included), and for a typed loop variable on each pass. A parameter is a typed
variable too, so reassigning it in the body is checked.

You will mostly meet this with values that come through `any`: an `any`
parameter, variable or field, an element of a `list<any>`, a call that returns
`any`, or one of these as a branch of `?:` or `??`. `geblang check` and the
compiler accept them, and the check happens when the value is written:

```gb
func raw(any x): any {
    return x;
}

string s = raw(5);              # TypeError: type error: cannot assign int to string
string t = "a";
t = raw(5);                     # TypeError: type error: cannot assign int to string
for (string n in raw([1])) {}   # TypeError: type error: cannot assign int to string
```

A value the compiler can already prove right is not checked again: a literal,
arithmetic on typed operands, a typed local, a constructor call, a call to a
function with a declared return type, or an `int` range in a loop.

**Collections without element types.** A plain `list`, `dict` or `set` accepts
any elements but still refuses another kind of value: `list rows = raw(5)`
raises `cannot assign int to list`. The same goes for `?list`, a union and an
alias.

**Numbers.** An `int` converts to a `float` or `decimal` variable's type on
reassignment, as it does at the declaration. `float f = 1.0f; f = 5;` stores a
`float`, and so does `float f = raw(5)`. A `decimal` is not a `float`, so
`float f = raw(1.5)` raises a `TypeError`. See
[Passing an int where a decimal or float is expected](03-types.md#passing-an-int-where-a-decimal-or-float-is-expected).

**Not checked at run time.** Untyped variables (`let x = ...`) and variadic
parameters.

**Branches of `?:` and `??`.** `geblang check` reads each branch on its own,
wherever the value is written: a reassignment (including `??=`, a field, a union
or nullable variable, and a `let` whose type was inferred), or an argument to a
function, constructor, method or built-in. A branch that cannot fit is an error
even when the other one fits. A branch typed `any` is left to the runtime check:

```gb
func pick(bool on, ?string maybe): string {
    string s = "a";
    s = on ? "b" : "c";  # ok
    # s = on ? 5 : "c";  # error: cannot assign int to string s
    # s = maybe ?? 4;    # error: cannot assign int to string s
    return s;
}
```

## Checks on a type parameter

This section is about [generic](03a-generics.md) code. A type that mentions a
type parameter, such as `T` or `list<T>`, is checked against the type that `T`
stands for.

**Returns.** A return type that mentions `T` is checked against the binding: the
object's (`Box<string>`), the type argument of the call (`first<string>(...)`),
or, for a closure, that of the function around it. It works at any depth, so
`list<T>`, `dict<string, T>`, `T[]` and `list<T> | string` check each element.
The error names the bound type. `Box<int>().get("s")` with `func get(any v): T`
raises `Box.get expects int return, got string`, and the same holds for
interface defaults and closures. Two cases are not checked:

- A `T` that a function call inferred only from its arguments is not enforced,
  and an unbound `T` accepts any value.
- Generator functions have no return check. Their [yielded
  values](09b-generators.md#the-type-of-the-values) are checked instead.

**Local variables.** A type parameter in a variable's type (`T x`, `?T x`,
`list<T> xs`) is checked whenever you assign to the variable. In a method of a
`Box<decimal>`, `T held = "s";` is a `TypeError` and `T held = 2;` stores the
`decimal` `2.0`. A method's own type parameter hides one of its class with the
same name, and a closure sees the binding of the code that defines it. A `T`
without a binding accepts any value, but the rest of the type is still checked,
so `list<T> xs` must hold a list.

### Classes created without type arguments

If you create a generic object without saying what `T` is, and nothing shows it,
the object is **raw**: its `T` has no binding. That turns the checks on `T` off
for that object. Inside it, a cast to `T` or `?T` returns the value unchanged, and
so does a cast of a list to `list<T>`. `v instanceof T` is true for anything
except `null`:

<!-- doctest:run -->
```gb
import io;

class Box<T> {
    func accepts(any v): bool {
        return v instanceof T;
    }
}

io.println(Box().accepts("text"));
io.println(Box().accepts(null));
io.println(Box<int>().accepts("text"));
```

```text
true
false
false
```

`v instanceof ?T` in a raw object is true for every value. The rule for casts
covers methods, constructors, static methods and closures declared in the class.

**What binds `T`:** explicit type arguments (`Box<int>()`), a typed declaration
or parameter (`Box<int> b = Box();`), constructor parameters typed `T`, or a
subclass's `extends` clause. Calling a method never binds it, so a raw object
stays raw. Once `T` is bound, casts to it raise an error for a value that does
not fit: `TypeError`, or `ValueError` for text that is not a number.

**Raw subclasses.** A subclass may rename the parameter, as in
`class Named<X> extends Box<X>`. Created raw, it leaves the `T` of `Box` unbound
too. `Named<int>()` binds it to `int` through every level, in the same module or
across modules.

**Functions are strict.** A function's or method's own type parameter is chosen
at each call, and without one there is nothing to check against. So in
`func cast<T>(any v): T`, casting to `T` raises `TypeError` if the call gave no
type argument, and `instanceof T` is false. Accepting any value there would hide
the missing argument.

**Interfaces.** A default method of a generic interface sees the interface's own
type parameters, bound through the `implements` clause of the class:

| Class | `T` of `Holder<T>` in its default methods |
|---|---|
| `class IntHolder implements Holder<int>` | `int` |
| `class Raw<T> implements Holder<T>`, created as `Raw<int>()` | `int` |
| `class Cell<Z> implements Holder<Z>`, created as `Cell<int>()` | `int` |
| The same classes created as `Raw()` or `Cell()` | unbound, so casts and `instanceof` behave as in a raw object |

A failing cast names the bound type (`cannot cast Item to int`). Defaults
declared in another module follow the same rules.

An interface's `extends` clause passes the types on. With
`interface Titled<A> extends Holder<A>`, `class IntT implements Titled<int>`
binds the `T` of `Holder` to `int`, and the defaults of `Holder` check
parameters, returns, casts and `instanceof` exactly as for
`implements Holder<int>`. This holds through renamed parameters, longer chains,
several parents (`interface Both<X, Y> extends Holder<X>, Named<Y>`), aliases
(`type IntHolder = Holder<int>; interface Fixed extends IntHolder {}`) and
modules. `class Raw implements Titled {}` leaves `T` unbound.
