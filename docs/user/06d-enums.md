# Enums

<!-- docsite:split-from 06-classes-interfaces.md -->

An enum is a type with a fixed list of possible values, called **variants**. Use
one when a value must be one of a few known choices, such as an order's status,
so that a misspelt or unexpected value is caught instead of passed along. A
variant can also carry data, which makes enums a good way to return "it worked,
here is the result" or "it failed, here is why".

| You want to | Use |
|---|---|
| Name a fixed set of choices | [A simple enum](#your-first-enum) |
| Attach data to a choice | [Variants that carry data](#variants-that-carry-data) |
| Store each choice as a string or number | [Backed enums](#backed-enums) |
| List the choices, or find one by name | [Lookups](#enum-static-surface) |
| Give the choices behaviour | [Enum methods](#enum-methods) |
| Use an enum where an interface is expected | [Enums and interfaces](#enums-and-interfaces) |

<a id="enums-1"></a>

## Your first enum

<!-- doctest:run -->
```gb
import io;

enum Color {
    Red,
    Green,
    Blue
}

func hex(Color c): string {
    return match (c) {
        case Color.Red => "#f00";
        case Color.Green => "#0f0";
        case Color.Blue => "#00f";
    };
}

let color = Color.Red;
io.println(color);
io.println(color == Color.Red);
io.println(color instanceof Color);
io.println(hex(color));
```

```text
Color.Red
true
true
#f00
```

You compare variants with `==`, test the type with `instanceof`, and choose
between them with [`match`](04-control-flow.md). Variants never change once
made.

**As dict keys and in sets**, equal variants are the same key, whichever
expression produced them:

<!-- doctest:run -->
```gb
import io;

enum Color {
    Red,
    Blue
}

let colors = {Color.Red, Color.Red, Color.Blue};
io.println(colors.length());

dict<Color, int> votes = {};
votes[Color.Red] = 1;
votes[Color.Red] = 2;
io.println(votes);
```

```text
2
{Color.Red: 2}
```

Equality and keys go by the enum's declaration. One enum reached through an
alias or a `from` import is still the same, while an enum of the same name in
another module is different.

An enum exists only once the program reaches its declaration, as a class does:
see [When a class can be
used](06-classes-interfaces.md#when-a-class-can-be-used).

## Variants that carry data

List types in brackets after a variant to make it hold values, its **payload**.
A `match` then takes them out again:

<!-- doctest:run -->
```gb
import io;

enum SaveResult {
    Saved(string),
    Duplicate(string),
    Failed(string)
}

func describe(SaveResult result): string {
    return match (result) {
        case SaveResult.Saved(string id) => "saved " + id;
        case SaveResult.Duplicate(string field) => "duplicate " + field;
        case SaveResult.Failed(string error) => error;
    };
}

io.println(describe(SaveResult.Duplicate("email")));
io.println(["a", "b"].map(SaveResult.Failed));
```

```text
duplicate email
[SaveResult.Failed(a), SaveResult.Failed(b)]
```

As the last line shows, such a variant named without a call is a function that
makes it. You can store it (`let failed = SaveResult.Failed;`), pass it on, or
use it as a callback.

The payload is part of the value, so as dict keys `SaveResult.Saved("a")` and
`SaveResult.Saved("b")` are different.

## Backed enums

When variants are stored in a database or sent to another system, give each one
a fixed `string` or `int` value:

<!-- doctest:run -->
```gb
import io;

enum Status: string {
    Active = "active",
    Closed = "closed"
}

enum Code: int {
    Ok = 200,
    NotFound = 404
}

io.println(Status.Active.value);
io.println(Status.from("active"));
io.println(Status.tryFrom("x"));
io.println(Code.from(404));
```

```text
active
Status.Active
null
Code.NotFound
```

`from(value)` gives the matching variant and throws when there is none.
`tryFrom(value)` gives `null` instead.

- The backing type must be `string` or `int`, and the argument to `from` and
  `tryFrom` must be of that type.
- Every case needs its own literal value, and no two may be the same.
- A variant has a payload or a backing value, not both.
- Cases may be separated by commas or semicolons.

**In JSON and other formats**, `json.stringify` and the other writers encode a
backed variant as its value and an unbacked one as its name. `parseAs` reads
them back into fields typed as the enum (1.49.0). A variant that carries data
cannot be encoded. See [Data formats](stdlib/07-data-formats.md#enums-1490).

<a id="enum-static-surface"></a>

## Listing variants and finding them by name

<!-- doctest:run -->
```gb
import io;

enum Status {
    Active,
    Suspended,
    Closed
}

io.println(Status.values());
io.println(Status.fromName("Suspended"));
io.println(Status.fromName("active"));

let input = "unknown";
Status s = Status.fromName(input) ?? Status.Active;
io.println(s);
```

```text
[Status.Active, Status.Suspended, Status.Closed]
Status.Suspended
null
Status.Active
```

| Call | Returns |
|---|---|
| `EnumName.values()` | The variants, in the order you declared them. |
| `EnumName.fromName(s)` | The variant with exactly that name, case included, or `null`. |
| `EnumName.from(value)`, `EnumName.tryFrom(value)` | For [backed enums](#backed-enums), the variant with that value. |

`values()` and `fromName` leave out variants that carry data, because a name
alone cannot supply the data. Apart from making a variant, these four are the
only things you can call on the enum itself; everything else belongs to its
variants.

## Enum methods

Put a `;` after the last variant, then declare methods. Inside a method, `this`
is the variant it was called on:

<!-- doctest:run -->
```gb
import io;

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
            case Status.Active => "active";
            case Status.Suspended => "suspended";
            case Status.Closed(string r) => "closed: " + r;
        };
    }
}

let s = Status.Closed("fraud");
io.println(s.isTerminal());
io.println(s.describe());
```

```text
true
closed: fraud
```

One body serves every variant, so use `match (this)` where they differ. A method
can call other methods on `this`, but cannot change it. Enums have no static
methods, and `static` is not allowed in an enum body.

- **Reserved names.** Every variant has the built-in members `variant` (its
  name) and `fields`, and a backed one has `value`. A method with one of those
  names is a compile error. Payload and backing values are always read first, so
  a method never hides them.
- **Arguments.** Methods take named arguments as class methods do
  (`s.resize(size: 3)`).
- **Checks.** `geblang check` reports a method the enum neither declares nor
  inherits from an interface default, and checks arguments against the
  parameters, for enums in this module or imported.
- **Methods as values.** `let f = s.describe;` gives a function bound to that
  variant, for its own methods and inherited defaults. You can store it, pass it
  to other functions and modules, and call it later.
  `reflect.method(variant, "name")` returns the same, or `null` when there is no
  such method.

**Decorators and doc comments** work as on class methods. A
[decorator](06b-decorators.md) that names a function in scope wraps the method,
and its `next(...)` runs the original with `this` bound to the variant. Any
other is metadata, which `reflect.decorators` reads from the method value.
Decorators run once, in member order, when the program reaches the enum. A
decorated `async` method still returns one task.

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
let lift = Level.High.lift;
io.println(lift(5));
io.println(reflect.decorators(lift)[1]["name"]);
```

```text
3
16
Route
```

## Enums and interfaces

An enum can implement one or more
[interfaces](06a-inheritance-interfaces.md#interfaces), and can then be used
wherever one of them is expected. Enums cannot use `extends`.

<!-- doctest:run -->
```gb
import io;

interface Describable {
    func describe(): string;

    func shout(): string {
        return this.describe().upper() + "!";
    }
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

Describable d = Status.Closed("fraud");
io.println(d.describe());
io.println(d.shout());
io.println(Status.Active instanceof Describable);
```

```text
closed: fraud
CLOSED: FRAUD!
true
```

Every interface method needs an enum method with the same number of parameters,
or the program is rejected. A method the enum leaves out can come from an
interface
[default](06a-inheritance-interfaces.md#default-method-implementations),
including one from an imported interface or its ancestors in any module. Inside
the default `this` is the variant, and stack frames name the enum
(`Status.describe`).

**A generic interface** takes its types from the `implements` clause, as for a
class:

<!-- doctest:run -->
```gb
import io;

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

io.println(Digit.One.twice());
io.println(Digit.One instanceof Holder<int>);
io.println(Digit.One instanceof Holder<string>);
```

```text
[1, 1]
true
false
```

`Digit` is a `Holder<int>`, and inside an inherited default `T` is `int`. A
variable, parameter, return type or cast of `Holder<string>` rejects it,
`instanceof` and match patterns compare the types, and `geblang check` reports
the contradiction when it can see it. An enum that says only `implements Holder`
names no type, and is accepted for any.
