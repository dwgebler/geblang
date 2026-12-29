# Utility modules

Small general-purpose modules that do not belong to a larger area. Import each by
its name.

| You want to | Use |
|---|---|
| Stop a list, dict or object from being changed | [`freeze`](#freeze---immutability) |
| Copy a value and everything inside it | [`clone`](#clone---deep-copies) |
| Make your own class behave like a dict | [`maps`](#maps---dict-like-objects) |
| Return a success or a failure without throwing | [`result`](#result---explicit-successfailure-values) |
| Represent a value that may be absent | [`option`](#option---optional-values) |
| Check data against rules you can reuse | [`schema.Validator`](#schemavalidator---reusable-validators) |
| Get random numbers you can repeat | [`random`](#random---deterministic-pseudo-random-number-generation) |
| Combine small functions into larger ones | [`functools`](#functools---functional-composition) |
| Compare version numbers | [`semver`](#semver---version-comparison) |

---

## freeze - Immutability

Import: `import freeze;`

The `freeze` module makes collections and class instances immutable at runtime.
Frozen values raise `ImmutableError` on any mutation attempt. `ImmutableError`
is a subclass of `Error` and is catchable with `try/catch`.

### Functions

| Function | Returns | Description |
|----------|---------|-------------|
| `freeze.shallow(v)` | same type | Returns a frozen copy of `v`. Lists, dicts, sets, and class instances are frozen; nested collections are not. Primitives are returned unchanged. |
| `freeze.deep(v)` | same type | Returns a deeply frozen value: all nested collections and instances are frozen recursively. Collections are copied (keeping insertion order and element types); class instances are frozen in place. |
| `freeze.isFrozen(v)` | `bool` | Returns `true` if `v` is frozen or is a primitive (always immutable). |

`freeze.deep` handles values that refer back to themselves: each value is
frozen or copied once, and a reference back to it lands on the frozen copy,
so a list that contains itself becomes a frozen list that contains itself.
Dict keys are frozen like set elements, so an instance used as a key is frozen
in place too. Two distinct instances that are equal once frozen (two
`Node("a")` keys, for example) would collapse into one key, so `freeze.deep`
raises `ValueError` instead of dropping one.
A frozen instance is a set element or dict key by value, not by identity, so
the copied sets and dicts are keyed again once their contents are frozen:
`freeze.deep({item}).contains(item)` is `true`. A set or dict that is not
part of the frozen value keeps the key an instance had when it was added, so
freeze an instance before adding it to a mutable collection you will search.
An instance that contains itself has no value key, so a frozen set cannot
find it with `contains`, though iterating the set still yields it.

### Sharing frozen values between tasks

A deeply frozen value can never change, so concurrent tasks and server
requests may read the same one without copying or locking. This is the way to
share a large read-only structure, such as a compiled configuration, across
requests: build it once, `freeze.deep` it, and put it in a `store.Store`. The
store hands out deeply frozen values by reference instead of copying them (see
`05-async`).

<!-- doctest:check -->
```gb
import freeze;
import store;

let configuration = {"limits": {"requestsPerMinute": 100}};
let shared = store.Store();
shared.set("rules", freeze.deep(configuration));

# In any request or task: no copy is made.
let rules = shared.get("rules");
```

A value only counts as deeply frozen when everything inside it is frozen or
primitive. A function value inside it (which may capture changing state), or
a `freeze.shallow` value with mutable contents, makes the store copy it as
usual.

### Mutation guards

Once frozen, mutation raises `ImmutableError`:

```gb
import freeze;

let x = [1, 2, 3];
x = freeze.shallow(x);

x[0] = 99;   # throws ImmutableError: cannot modify frozen list
```

`ImmutableError` is catchable:

```gb
import freeze;
import io;

let x = freeze.shallow({"key": "value"});
try {
    x["key"] = "changed";
} catch (ImmutableError e) {
    io.println("caught: " + e.message);
}
```

### `.copy()`: mutable shallow copy

All collection types support a `.copy()` method that returns an unfrozen
shallow copy, even when the original is frozen:

```gb
import freeze;

let frozen = freeze.shallow([1, 2, 3]);
let mutable = frozen.copy();
mutable[0] = 99;   # ok (mutable is a new, unfrozen list)
```

### `const` auto-freeze

Declaring a variable with `const` automatically shallow-freezes collection
values at the point of declaration:

```gb
const config = {"host": "localhost", "port": 8080};
config["host"] = "example.com";   # throws ImmutableError
```

Primitives assigned with `const` are unchanged (they are already immutable).

### `@immutable` class decorator

Apply `@immutable` to a class to freeze every instance after its constructor
returns. Field reads still work; any field assignment raises `ImmutableError`:

```gb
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
p.x = 99;          # throws ImmutableError: cannot modify frozen instance of Point
```

A subclass of an `@immutable` class is immutable too, including when the
parent is declared in another module; see
[Immutable Classes](../06-classes-interfaces.md#immutable-classes).

Use the *wither* pattern to produce modified copies from immutable classes:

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
    func withY(int y): Point {
        return Point(this.x, y);
    }
}

Point a = Point(1, 2);
Point b = a.withX(10);   # new immutable Point(10, 2)
```

---

## clone - Deep Copies

Import: `import clone;`

`.copy()` is shallow: the new container shares the nested containers and
objects of the original, so mutating something nested shows through both.
When you need a fully independent copy, use a deep copy.

| Function / method | Returns | Description |
|-------------------|---------|-------------|
| `clone.deep(v)` | same type | Deep copy of any value. Containers and class instances are cloned recursively; primitives are returned unchanged; resource handles (sockets, files, DB connections) are passed through, not duplicated. |
| `xs.deepCopy()` | same type | Deep-copy method on lists, dicts, and sets - the deep counterpart of `.copy()`. |

```gb
import clone;
import io;

let a = [[1], [2]];
let b = a.deepCopy();
b[0].append(9);
io.println(a);   # [[1], [2]]   (unchanged)
io.println(b);   # [[1, 9], [2]]

class Box {
    int v;
    func Box() {
        this.v = 1;
    }
}

let original = Box();
let copy = clone.deep(original);
copy.v = 99;
io.println(original.v);   # 1   (independent)
```

`clone.deep` accepts any value, including user-defined objects and nested
graphs (self-referential lists and object cycles are handled).

An enum variant's payload values are copied too, so a list or object carried by
`Shape.Circle(xs)` is independent in the copy.

A class can finish its copies with a `__clone` hook, which runs on every
copied object once the whole value is copied, children first; throwing from it
refuses the copy. A copy of an object whose class has a destructor is destroyed
like a constructed one. See
[Copy Hook](../06c-special-methods.md#copy-hook---clone).

A copy of an instance of an error class is still an error of that class: it
keeps its message and fields, matches `instanceof` and `catch` for its
ancestors, and can be thrown.

A method value in the copied graph, such as a field holding `counter.inc` or a
dict entry holding `xs.push`, is bound to the copy of its receiver. Its receiver
is part of what it reaches, so it is copied with the rest of the graph: when the
receiver is also in the graph the method value and the copied object share the
one copy, and a lone `clone.deep(counter.inc)` gets a private copy of `counter`:
calling the copied value advances that private counter, never `counter` itself.
A copied method value never changes the original. Two references to the same
method value stay one value in the copy (`is` holds between them). `store.Store`
snapshots bind method values the same way.

A copied function or closure gets its own copy of the local variables it
captured, while module variables stay shared: they belong to the module, not to
the function value. Closures that captured the same variable still share one
copy of it, so `clone.deep([f, g])` keeps them in step with each other but
separate from the originals. Functions from imported modules behave the same.

An `ndarray` is copied with its own storage, so `set` on the copy never reaches
the original. Arrays that are views of one array and are copied together stay
views of one copied array. A `dataframe.Expr` is copied together with its
literal values. Data frames, series and other values that cannot be changed in
place are shared, which is indistinguishable from a copy.

A copied instance keeps the immutability of the original. The copy of an
instance of an `@immutable` class (or a subclass of one, or an instance frozen
with `freeze.shallow` / `freeze.deep`) is frozen too, and a set-once
`@immutable` field stays locked while the other fields of the copy remain
writable. This holds for `clone.deep`, for `deepCopy()` on a collection that
holds the instance, and for `store.Store` snapshots, including classes declared
in another module. Frozen collections are different: like `.copy()`,
`clone.deep` and `deepCopy()` return an unfrozen list, dict or set.

```gb
import clone;

@immutable
class Point {
    int x;
    func Point(int x) {
        this.x = x;
    }
}

let p = clone.deep(Point(1));
p.x = 2;   # throws ImmutableError
```

---

## maps - Dict-Like Objects

Import: `import maps;`

Implement the `maps.DictInterface` interface to give a class dict-like
behaviour. You provide two abstract methods - `__index(key)` (backs `obj[key]`)
and `keys()` (the key set) - and inherit `contains`, `get(key, default)`,
`values`, `length`, `isEmpty`, and `__contains` (so `key in obj` works) as
default implementations. `get(key, default)` returns the value for `key` or
`default` when absent. `in` and `get` ask `contains`, which looks for the exact
key in `keys()`; a class that changes keys on the way in, as below, overrides
`contains` to change them the same way. For a mutable map, also define
`__setIndex(key, value)` on the class; it is intentionally not part of the
interface, so read-only maps can omit it.

<!-- doctest:run -->
```gb
import maps;
import io;

class CaseInsensitiveHeaders implements maps.DictInterface {
    dict<string, string> store;
    func CaseInsensitiveHeaders() {
        this.store = {};
    }
    func __index(any key): any {
        return this.store.get((key as string).lower());
    }
    func __setIndex(any key, any value): void {
        this.store.set((key as string).lower(), value as string);
    }
    func keys(): list<any> {
        return this.store.keys();
    }
    func contains(any key): bool {
        return this.store.contains((key as string).lower());
    }
}

let h = CaseInsensitiveHeaders();
h["Content-Type"] = "application/json";
io.println(h["content-type"]);
io.println("CONTENT-TYPE" in h);
io.println(h.get("Content-type", "n/a"));
io.println(h.length());
io.println(h.get("missing", "n/a"));
```

Output:

```text
application/json
true
application/json
1
n/a
```

The default methods call only the abstract `keys()` / `__index()` you provide,
so an implementer needs just those two (plus `__setIndex` for writes).

---

## result - Explicit Success/Failure Values

Import: `import result;`

`Result<T,E>` represents either a success value (`ok`) or a failure value
(`err`). Use it when you want to model operations that can fail without
relying on exceptions for control flow.

### Constructors

| Function | Returns | Description |
|----------|---------|-------------|
| `result.ok(value)` | `Result<T,E>` | Wrap a success value |
| `result.err(error)` | `Result<T,E>` | Wrap a failure value |

### Methods

| Method | Returns | Description |
|--------|---------|-------------|
| `isOk()` | `bool` | `true` for success results |
| `isErr()` | `bool` | `true` for error results |
| `unwrap()` | `T` | Return the success value; throws `ValueError` if this is an error |
| `unwrapOr(fallback)` | `T` | Return the success value, or `fallback` if this is an error |
| `unwrapErr()` | `E` | Return the error value; throws `ValueError` if this is a success |

### Example

<!-- doctest:run -->
```gb
import result;
import io;

func divide(int a, int b): result.Result<int, string> {
    if (b == 0) {
        return result.err("division by zero");
    }
    return result.ok(a // b);
}

let r = divide(10, 2);
if (r.isOk()) {
    io.println(r.unwrap());      # 5
} else {
    io.println(r.unwrapErr());
}

io.println(divide(5, 0).unwrapOr(-1));  # -1
```

```text
5
-1
```

Use `Result` at module or service boundaries where callers need to distinguish
success from specific error conditions. For unexpected runtime failures, prefer
`throw`/`catch`.

---

## option - Optional Values

Import: `import option;`

`Option<T>` represents a value that may or may not be present. It makes
absence explicit in the type rather than relying on `null` checks.

### Constructors

| Function | Returns | Description |
|----------|---------|-------------|
| `option.some(value)` | `Option<T>` | Wrap a present value |
| `option.none()` | `Option<T>` | An absent value |
| `option.ofNullable(value)` | `Option<T>` | `some(value)` when non-null, otherwise `none()` |

### Methods

| Method | Returns | Description |
|--------|---------|-------------|
| `isSome()` | `bool` | `true` when a value is present |
| `isNone()` | `bool` | `true` when no value is present |
| `unwrap()` | `T` | Return the value; throws `ValueError` if absent |
| `unwrapOr(fallback)` | `T` | Return the value, or `fallback` if absent |
| `orNull()` | `?T` | Return the value or `null` |

### Example

```gb
import option;
import io;

func findUser(int id): option.Option<string> {
    dict<int, string> names = {1: "Ada", 2: "Grace"};
    return option.ofNullable(names.get(id));
}

let user = findUser(1);
io.println(user.isSome());                    # true
io.println(user.unwrap());                    # Ada
io.println(findUser(99).unwrapOr("unknown")); # unknown
io.println(findUser(99).orNull());            # null
```

`option.ofNullable` is the bridge between code that returns nullable values
and code that consumes `Option`. Use it at the boundary where a nullable result
enters option-aware code.

---

## schema.Validator - Reusable Validators

`schema.validator` wraps a schema dict in a reusable validator object. It is
documented with the rest of schema validation in
[Schema](16-data-stores/04-schema.md#schemavalidator).

---

## random - Deterministic pseudo-random number generation

Import: `import random;`

The `random` module is a seedable PRNG suitable for simulation, sampling,
shuffling, procedural generation, fuzz inputs, and tests where
reproducibility matters. **It is not cryptographically secure**. For
security tokens, session IDs, salts, OTPs, and anything an attacker
shouldn't be able to predict, use the `secrets` module instead (see
[Secure random values](12a-secrets-random.md#secure-random-values)).

### Module-level helpers

These call into a process-wide default generator. Seed it with
`random.seed(n)` for reproducibility.

| Function | Returns | Description |
|----------|---------|-------------|
| `random.seed(n)` | `null` | Reseed the default generator |
| `random.next()` | `int` | Random non-negative int63 |
| `random.intRange(min, max)` | `int` | Uniform int in `[min, max)` |
| `random.float()` | `float` | Uniform float in `[0.0, 1.0)` |
| `random.bool()` | `bool` | Uniform coin flip |
| `random.choice(list)` | element | Random element from a non-empty list |
| `random.shuffle(list)` | `list` | New list with elements in random order; original is unchanged |

```gb
import random;
import io;

random.seed(42);
io.println(random.intRange(1, 7));           # int in 1..6
io.println(random.float());                  # float in 0..1
io.println(random.choice(["red", "green", "blue"]));
io.println(random.shuffle([1, 2, 3, 4, 5]));
```

### Independent generators

For threads, tests, or parallel simulations that must not share state
with the default generator, create dedicated instances with
`random.Generator(seed)`. The same module-level helpers accept the
generator as their first argument:

```gb
import random;
import io;

let rng = random.Generator(99);
io.println(random.intRange(rng, 0, 100));
io.println(random.choice(rng, ["heads", "tails"]));
io.println(random.shuffle(rng, [1, 2, 3]));

# Two generators with the same seed produce the same stream.
let a = random.Generator(7);
let b = random.Generator(7);
io.println(random.next(a) == random.next(b));   # true
```

The default generator and every `random.Generator` are safe to call from
concurrent tasks. Concurrent callers draw from one shared stream, so the order
in which tasks receive values is not deterministic even with a fixed seed; give
each task its own generator when per-task reproducibility matters.

---

## functools - Functional Composition

Import: `import functools;`

Small higher-order helpers for composing and reshaping callables.

### Functions

| Function | Returns | Description |
|----------|---------|-------------|
| `functools.pipe(fns)` | `func` | Returns a function that applies `fns` left-to-right: `pipe([f, g, h])(x)` is `h(g(f(x)))`. An empty list returns the identity function. |
| `functools.compose(fns)` | `func` | Returns a function that applies `fns` right-to-left: `compose([f, g, h])(x)` is `f(g(h(x)))`. |
| `functools.partial(fn, ...bound)` | `func` | Returns a function that calls `fn` with `bound` prepended to its arguments. |
| `functools.memoize(fn, max = 128)` | `func` | Returns an LRU-cached wrapper. Cache keys are derived from the JSON representation of the args, so memoized functions must take JSON-serialisable arguments. |

```gb
import functools;
import io;

let inc    = func(int n): int { return n + 1; };
let double = func(int n): int { return n * 2; };
let square = func(int n): int { return n * n; };

let f = functools.pipe([inc, double, square]);
io.println(f(1));                      # 16, from ((1 + 1) * 2) squared

let add = func(int a, int b): int { return a + b; };
let add10 = functools.partial(add, 10);
io.println(add10(3));                  # 13

int calls = 0;
let expensive = func(int n): int {
    calls = calls + 1;
    return n * n;
};
let fast = functools.memoize(expensive);
fast(5);
fast(5);
fast(5);
io.println(calls);                     # 1 (only the first call ran expensive)
```

`memoize` is best for pure functions of primitive or
collection-of-primitive arguments. For non-serialisable args (instances
of classes, generators, callables) write a thin wrapper that converts
to a key explicitly.

For binding arguments in any position (not just leading), use the native `_` placeholder syntax described in the [Functions and Callables](../05a-closures-callables.md#partial-application) chapter.

---

## semver - Version Comparison

Import: `import semver;` (1.54.0)

Compares version strings by number, following
[Semantic Versioning](https://semver.org).

| Function | Returns | Description |
|----------|---------|-------------|
| `semver.compare(a, b)` | `int` | `-1` when `a` is older than `b`, `0` when they are equal, `1` when `a` is newer. |
| `semver.satisfies(version, range)` | `bool` | Whether `version` meets every condition in `range`. |
| `semver.isValid(version)` | `bool` | Whether `version` can be compared. |

A version is `MAJOR.MINOR.PATCH` with an optional leading `v`, pre-release
(`-rc.1`) and build (`+5`). Missing parts count as zero, so `1.54` is `1.54.0`. A
pre-release is older than its release, and the build is ignored.

A range is one or more conditions separated by spaces, all of which must hold.
Each is a version with one of `=`, `!=`, `<`, `<=`, `>` or `>=` before it; a
version alone means `=`. `^`, `~` and `||` are not supported. Pre-releases follow
the same order, so `1.54.0-rc.1` does not satisfy `>=1.54`.

An invalid version or range raises `ValueError`, except in `isValid`.

<!-- doctest:run -->
```gb
import io;
import semver;

io.println(semver.compare("1.9.0", "1.10.0"));
io.println(semver.compare("1.54.0-rc.1", "1.54"));
io.println(semver.satisfies("1.54.2", ">=1.50 <2.0"));
io.println(semver.isValid("latest"));

list<string> tags = ["v1.10.0", "v1.9.2", "v1.9.10"];
tags.sort((string a, string b) => semver.compare(a, b));
io.println(tags);
```

```text
-1
-1
true
false
["v1.9.2", "v1.9.10", "v1.10.0"]
```
