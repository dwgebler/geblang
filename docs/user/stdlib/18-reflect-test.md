# Reflection and testing

This page is the function reference for two modules. `reflect` lets a program look
at its own functions, classes and types; for an introduction with examples, read
[Reflection](../17-reflection.md). `test` provides assertions and test classes; for
how to write and run tests, read [Testing](../10-testing.md).

| You want to | See |
|---|---|
| Read a function's, class's or enum's details | [Reflect](#reflect) |
| Find where something was declared | [Source locations](#source-locations-106) |
| Check a value or an error in a test | [Test assertions](#test-assertions) |
| Skip a test | [Skipping tests](#skipping-tests) |
| Replace a library function during a test | [Mocking stdlib functions](#mocking-stdlib-functions) |
| Replace a method during a test | [Patching methods](#patching-methods) |

## Reflect

Import `reflect` for runtime metadata:

- decorators: `decorators`, `hasDecorator`, `decorator`
- functions: `function`, `functionName`, `parameters`, `returnType`, `returnClass`, `doc`, `docs`
- type names: `resolveClass`, `resolveEnum`
- classes: `class`, `fields`, `methods`, `staticMethods`, `parent`,
  `parentClass`, `isBuiltin`, `interfaces`, `constructors`, `typeBindings`
- generics: `typeParameters`, `parentType`
- interfaces: `interface`, `interfaceMethods`, `interfaceParents`
- enums: `enumCases`, `enumBacking`
- modules: `module`, `exports`
- method lookup: `method`, `staticMethod`
- values: `typeOf`

`reflect.function(name)` returns `null` for a missing export. If the requested
export exists but is a class or another non-function value, it raises an error
that includes the name you supplied, such as
`reflect.function "http.Request" is class, not function`. Import aliases and
names held in variables follow the same rule.

Docblocks use `##` line comments or `/** ... */` block comments immediately
before the declaration they describe. They are attached to functions, classes,
interfaces, enums, methods, static methods, constructors, and interface method
signatures.

Use `reflect.doc(value)` to read the raw docblock for a reflected value. It
returns the doc text as a string, or `null` when the target has no docblock.
Use `reflect.docs(value)` when tooling needs a structured dictionary:
`text`, `summary`, `body`, and `lines`.

For methods, first obtain the method handle with `reflect.method()` or
`reflect.staticMethod()`. Interface method docs are exposed in the dictionaries
returned by `reflect.interfaceMethods()`.

```gb
import io;
import reflect;

## Handles the user index route.
@route("GET", "/users")
func index(): string {
    return "users";
}

io.println(reflect.hasDecorator(index, "route"));
io.println(reflect.parameters(index));
io.println(reflect.doc(index));
io.println(reflect.docs(index)["summary"]);
```

```gb
import io;
import reflect;

/**
 * User-facing controller.
 * Routes are discovered by metadata.
 */
class UserController {
    ## Lists visible users.
    func list(): string {
        return "users";
    }
}

## Implemented by values with a display name.
interface Named {
    ## Returns the display name.
    func name(): string;
}

io.println(reflect.doc(UserController));
io.println(reflect.doc(reflect.method(UserController, "list")));
io.println(reflect.doc(Named));
io.println(reflect.interfaceMethods(Named)[0]["doc"]);
```

Frameworks should prefer reflection over custom syntax when discovering routes,
middleware, services, and metadata.

### Source locations (1.0.6)

`reflect.location(target)` returns a dict `{module, line, column}` for any
function, class, interface, enum, enum variant, or instance, or `null` when the target carries no recorded
location (native builtins). Useful for diagnostics, code-generation, and
framework error messages that want to point back at the user's source.

<!-- doctest:run -->
```gb
import io;
import reflect;

func handler(): string {
    return "ok";
}

class Service {
    int id;
    func Service(int id) {
        this.id = id;
    }
}

io.println(reflect.location(handler));
io.println(reflect.location(Service));
io.println(reflect.location(Service(1)));
```

Run as a file on its own, this prints the declaration lines of `handler` and
`Service`; an instance reports its class's location:

```text
{"column": 1, "line": 4, "module": ""}
{"column": 1, "line": 8, "module": ""}
{"column": 1, "line": 8, "module": ""}
```

The `module` field is the canonical module name as imported (empty for the
entry script).

### Resolving type names (1.49.0)

`reflect.resolveClass(scope, typeName)` resolves a class name as it is
written in the module that declares `scope`, and returns the class or `null`.
`scope` is a function, method (bound, unbound or static), class or instance;
an instance and an inherited method use the module that declares their class
or method. `typeName` may be:

- a bare name declared in that module or `from`-imported there (`Job` after
  `from tasks import Task as Job`);
- qualified by an import name of that module (`t.Task` after
  `import app.tasks as t`);
- qualified by a module's canonical name (`app.tasks.Task`), which resolves
  from any scope.

`typeName` must be a plain name: anything with type syntax, such as
`CursorPage<t.Task>`, `?t.Task` or `list<t.Task>`, returns `null`, as do
primitives, interfaces, enums and names that do not resolve. A built-in class
or a native function as `scope` has no declaring module and also gives `null`.
A `scope` of any other kind, or a non-string `typeName`, raises an error.

This is the lookup `reflect.parameters` and `reflect.returnClass` use, made
available for names taken apart from a type string, such as the type
arguments of a generic return type. Code in another module cannot use
`reflect.class("t.Task")` for this, because the alias `t` belongs to the
module that wrote it:

```gb
import io;
import reflect;
import app.tasks as t;
from app.repository import CursorPage;

func listTasks(): CursorPage<t.Task> {
    return CursorPage<t.Task>();
}

let returned = reflect.returnType(listTasks) as string;   # CursorPage<t.Task>
let open = returned.indexOf("<");
let argument = returned.substring(open + 1, returned.length() - 1);
io.println(reflect.resolveClass(listTasks, argument) == t.Task);   # true
io.println(reflect.resolveClass(listTasks, returned));             # null
```

`reflect.resolveEnum(scope, typeName)` resolves an enum name with the same
scopes and name forms, and returns the enum or `null`. Type syntax, classes,
interfaces and unknown names give `null`.

Both see a class or enum only once its declaration has run, the point from
which a plain reference to it works. Called earlier, from top-level code or a
function it calls, including a module's top-level code while the module is
being imported, they return `null` for a class or enum declared further down
the same file. A module's declarations have all run by the time an importer
can use it.

### Generic declarations (1.49.0)

`reflect.typeParameters(target)` returns the type-parameter names declared by
a class or interface, in declared order (`class Pair<V, K>` gives
`["V", "K"]`), or `[]` for a non-generic declaration. An instance answers for
its class. Constraints are not included. Any other value raises.

`reflect.parentType(class)` returns the extends clause as written in the
class's module, type arguments included (`repository.CursorPage<Item>`), or
`null` when the class has no parent. An instance answers for its class. Pass
the base name and the type arguments to `reflect.resolveClass` with the class
as scope to resolve them in the declaring module. An interface or any other
non-class value raises.

### Enum declarations (1.49.0)

`reflect.enumCases(enum)` lists the variants in declared order as dicts with
`name`, `value` (the backing value, `null` for an enum that is not backed) and
`fields` (the payload types as written, `[]` without a payload).
`reflect.enumBacking(enum)` returns `"int"` or `"string"` for a backed enum and
`null` otherwise. Both accept a variant in place of its enum; any other value
raises.

## Test

Import `test` for class-based tests. Test cases are ordinary classes that
extend `test.Test`; methods decorated with `@test` are discovered by
`test.run()`. This means test code uses the same class, decorator, module, and
visibility rules as application code.

- class: `Test`
- function: `run`

Optional lifecycle hooks are called when present:

- `setupClass()` once before the selected tests in the class
- `teardownClass()` once after the selected tests in the class
- `setup()` before each selected test method
- `teardown()` after each selected test method

Each test method runs on a newly constructed instance, so fields set by one
test are not seen by another; `setupClass` and `teardownClass` run on their
own instance and share state with the tests through `static` fields (see
[Testing](../10-testing.md#setup-and-teardown)).

Use `@tag("name")` to group tests and pass `{"tags": ["name"]}` to `test.run`
to run only matching methods.

`test.run` also selects tests by name. Patterns are case-insensitive and
accept `*` and `?` wildcards:

- `"methods"`: method-name patterns, such as `["login*"]`.
- `"filter"`: patterns matched against `Class.method`, such as
  `["User*.login*"]`. A pattern without a dot matches the class name or the
  method name. A test runs when any filter matches it.

The options combine: a test must match a tag (when `tags` is given), a method
pattern (when `methods` is given) and a filter (when `filter` is given). The
class name is that of the class passed to `test.run`, including for
inherited tests. When the options select nothing, the class is not
constructed and `setupClass` does not run. A malformed pattern, such as
`"["`, throws.

```gb
import io;
import test;

class MathTest extends test.Test {
    int value = 0;

    func setup(): void {
        this.value = 2;
    }

    @tag("fast")
    @test
    func addition(): void {
        this.assertEquals(4, this.value + 2);
        this.assertTrue(this.value > 0);
    }

    @test
    func collections(): void {
        this.assertContains(["red", "green"], "red");
        this.assertContains({"name": "Ada"}, "name");
        this.assertNotEmpty(["ok"]);
    }
}

let result = test.run(MathTest);
io.println(result["total"]);
io.println(result["passed"]);
io.println(result["failed"]);

let fast = test.run(MathTest, {"tags": ["fast"]});
io.println(fast["total"]);
```

`test.run()` accepts any class that extends `test.Test`, including one
imported from another module and a local subclass of one; its methods run in
the order described in [Which classes and methods run](../10-testing.md#which-classes-and-methods-run).

`test.run()` returns a dictionary:

- `total`: number of selected test methods
- `passed`: number that completed without throwing
- `failed`: number that threw an assertion or runtime error
- `skipped`: number that were skipped (see below)
- `failures`: list of failure strings, prefixed with the test method name
- `tests`: one dict for each test, with `name`, `passed`, and `message` when it failed
  or was skipped; `skipped` is `true` for a skipped test

Each row of a [`@cases` table](../10-testing.md#data-driven-tests) counts as a test.

## Skipping Tests

A test can be skipped so it counts as neither passed nor failed (and does not
affect the exit code). Two mechanisms:

- `this.skip(reason)` skips at runtime. Use it for conditional skips, e.g. an
  integration test that needs an environment variable or service. Calling it
  aborts the current test method immediately. Call it before any work you want
  to avoid (and outside a `try`/`catch`, which would intercept the signal).
- The `@Skip` (or `@Skip("reason")`) decorator skips a method unconditionally,
  for temporarily disabling a test without deleting it.

```gb
@test
func needsDatabase(): void {
    if (sys.getenv("DATABASE_URL") == null) {
        this.skip("DATABASE_URL not set");
    }
    /* ... real assertions run only when the env var is present ... */
}

@test
@Skip("flaky, see issue 123")
func underInvestigation(): void {
    this.fail();   /* never runs */
}
```

The `geblang test` summary reports skips separately, e.g.
`tests: total=8 failed=0 passed=6 skipped=2`, and `--format verbose` prints a
`SKIP <name>: <reason>` line.

## Test Assertions

The base `test.Test` class provides assertion methods. Assertions throw on
failure, and the test runner records the thrown error as a failed test.

| Method | Meaning |
| --- | --- |
| `equal(actual, expected)` | Legacy equality assertion; kept for concise tests |
| `assertEquals(expected, actual)` | Deep equality for primitives, lists, dicts, sets, enum variants, and object fields |
| `assertEqual(expected, actual)` | Singular alias for `assertEquals` |
| `assertNotEquals(expected, actual)` | Fails when values are deeply equal |
| `assertNotEqual(expected, actual)` | Singular alias for `assertNotEquals` |
| `isTrue(value)` | Legacy boolean true assertion |
| `assertTrue(value)` | Fails unless `value` is `true` |
| `isFalse(value)` | Legacy boolean false assertion |
| `assertFalse(value)` | Fails unless `value` is `false` |
| `assertNull(value)` | Fails unless `value` is `null` |
| `notNull(value)` | Legacy non-null assertion |
| `assertNotNull(value)` | Fails when `value` is `null` |
| `assertContains(haystack, needle)` | String substring, bytes subsequence/byte, list item, dict key, or set member |
| `assertNotContains(haystack, needle)` | Inverse of `assertContains` |
| `assertEmpty(value)` | Empty string, bytes, list, dict, set, range, or `null` |
| `assertNotEmpty(value)` | Inverse of `assertEmpty` |
| `assertGreaterThan(expected, actual)` | Ordered numeric or string comparison |
| `assertGreaterThanOrEqual(expected, actual)` | Ordered numeric or string comparison |
| `assertLessThan(expected, actual)` | Ordered numeric or string comparison |
| `assertLessThanOrEqual(expected, actual)` | Ordered numeric or string comparison |
| `assertThrows(callable)` / `assertThrows(callable, substring)` | Fails unless the no-arg callable raises; the optional `substring` must appear in the thrown error's `Class: message` text (for example `ValueError: bad value`), never its stack trace |
| `assertThrowsOf(callable, classOrName)` / `assertThrowsOf(callable, classOrName, substring)` | Fails unless the no-arg callable raises an error whose class matches (walking the parent chain); pass either a class value or a class name string |
| `fail()` / `fail(message)` | Fails immediately |

Every assertion also takes an optional last `string message`, shown before the
failure: `this.assertEquals(5, total, "row 3")` fails with
`row 3: expected 5, got 4`. In `assertThrows` and `assertThrowsOf` it follows the
substring.

A failed assertion raises `AssertionError`, which extends `Error` but not
`RuntimeError`.

Prefer the `assert...` names in new tests. The shorter legacy names remain
available because older examples and small scripts use them.

```gb
import test;

class UserTest extends test.Test {
    @test
    func profileShape(): void {
        let user = {"name": "Ada", "roles": ["admin", "editor"]};

        this.assertEquals("Ada", user["name"]);
        this.assertContains(user, "roles");
        this.assertContains(user["roles"], "admin");
        this.assertNotContains(user["roles"], "guest");
        this.assertGreaterThan(1, user["roles"].length());
    }
}
```

### Asserting on raised errors

`assertThrows` covers the common case: the callable must raise,
and an optional substring must appear in the error message.

```gb
import test;
import bytes;

class DecoderTest extends test.Test {
    @test
    func emptyInputRaises(): void {
        this.assertThrows(func(): void {
            bytes.fromHex("");
        });
    }

    @test
    func badNibbleMentionsByteOffset(): void {
        this.assertThrows(func(): void {
            bytes.fromHex("zz");
        }, "invalid byte");
    }
}
```

`assertThrowsOf` adds a class check on top. The second argument is
either a class value (a user-defined class, an imported one such as
`errors.QuotaError`, or a built-in error class such as `ValueError`)
or a class name as a string (`"PermissionError"`). The check walks
the parent chain, including parents declared in another module. The
optional third argument is a substring that must appear in the error
message:

```gb
import test;
import ffi;

class CustomError extends RuntimeError {
    func CustomError(string msg) {
        parent(msg);
    }
}

class ThrowsTest extends test.Test {
    @test
    func builtinClassByName(): void {
        /* Built-in errors can also be referenced by name string. */
        this.assertThrowsOf(func(): void {
            ffi.dlopen("/etc/blocked.so");
        }, "PermissionError");
    }

    @test
    func builtinClassWithMessage(): void {
        /* Class + substring narrows the contract further. */
        this.assertThrowsOf(func(): void {
            ffi.dlopen("/etc/blocked.so");
        }, "PermissionError", "not in permissions.ffi.libraries");
    }

    @test
    func userClassByReference(): void {
        /* User classes are referenced as values. */
        this.assertThrowsOf(func(): void {
            throw CustomError("kaboom");
        }, CustomError);
    }

    @test
    func parentClassMatchesSubclass(): void {
        /* The check walks the parent chain like a catch clause:
         * CustomError extends RuntimeError, so RuntimeError matches. */
        this.assertThrowsOf(func(): void {
            throw CustomError("kaboom");
        }, "RuntimeError");
    }
}
```

When the assertion fails, the message names both the expected
and the actual class, so the diff is obvious:

```
expected TypeError, got RuntimeError: RuntimeError: ...
```

`testing.assertions` is a source module with string assertion helpers:

- `contains(text, needle)`
- `startsWith(text, prefix)`
- `endsWith(text, suffix)`
- `isBlank(text)`

These helpers return booleans and are useful in application code or custom
assertions. In tests, combine them with `this.assertTrue(...)` when you want
the runner to record a failure:

```gb
import testing.assertions as assert;
import test;

class MessageTest extends test.Test {
    @test
    func greeting(): void {
        this.assertTrue(assert.contains("hello Ada", "Ada"));
        this.assertTrue(assert.startsWith("Geblang", "Geb"));
    }
}
```

## Mocking stdlib functions

`test.mock(moduleName, dict)` swaps stdlib functions for the
duration of the current `@test` method. The runner snapshots
patches before each method and restores them after, so mocks
from one test never leak into the next.

<!-- doctest:check -->
```gb
import test;
import datetime;
import crypt;

func generateToken(string user): string {
    let payload = {"user": user, "issuedAt": datetime.nowUnix()};
    return crypt.jwtSign(payload, "test-only-secret", {"alg": "HS256"});
}

class TokenTest extends test.Test {
    @test
    func usesFrozenClock(): void {
        test.mock("datetime", {"nowUnix": func(): int { return 1_700_000_000; }});
        let token = generateToken("ada");
        /* Token now embeds the mocked timestamp deterministically. */
        let payload = crypt.jwtVerify(token, "test-only-secret");
        this.assertEquals(1700000000, payload["issuedAt"]);
    }
}
```

Patch multiple functions on the same module in one call:

```gb
test.mock("http", {
    "get":  func(string url): dict<string, any> { return {"status": 200, "body": "{\"ok\":true}"}; },
    "post": func(string url, any body): dict<string, any> { return {"status": 201}; },
});
```

Manual cleanup helpers are available when you need to assert
both "with the mock" and "after the mock" behaviour in a single
method:

| Helper | Effect |
|--------|--------|
| `test.mock(module, dict)` | Install patches; auto-restored at method end. |
| `test.restore(module, fname)` | Remove a single patch immediately. |
| `test.restoreAll()` | Remove every patch immediately. |

Patches dispatch through whichever engine is active (evaluator
or VM); a mock installed inside an `@test` method is visible to
all subsequent stdlib calls in that method, including nested
function calls and calls made inside imported modules. Mocking a
name that is not a native module function (a typo such as
`"nowUnixx"`) throws a `ValueError`.

Notes:

- The patched callable receives positional arguments only. Named
  argument forms aren't supported in v1; the underlying stdlib
  surface generally doesn't use them.
- `test.mock` patches calls made from Geblang code. It doesn't
  intercept a native function calling another natively.
- For your own classes, prefer constructor injection, or use
  `test.patch` (below) when the object is created out of reach.

## Patching methods

`test.patch(target, methodName, replacement)` replaces an instance
method for the rest of the current `@test` method. `target` is a class,
which patches the method for every instance of that class and its
subclasses, or one object, which patches only that object. The
replacement receives the receiver first, then the call's arguments.

Reach for it when the code under test can't be restructured. Where you
can, prefer passing a fake through an interface or a `callable` field
(see [Classes](../06-classes-interfaces.md#classes)): a patch ties the
test to the method's name and to how the code calls it internally.

```gb
import test;
import datetime;

class Clock {
    func now(): int {
        return datetime.nowUnix();
    }
    func stamp(string label): string {
        return "${label}@${this.now()}";
    }
}

class ClockTest extends test.Test {
    @test
    func freezesEveryClock(): void {
        test.patch(Clock, "now", (Clock self) => 1_700_000_000);
        this.assertEquals("built@1700000000", Clock().stamp("built"));
    }

    @test
    func freezesOneClock(): void {
        let frozen = Clock();
        test.patch(frozen, "now", (Clock self) => 0);
        this.assertEquals(0, frozen.now());
        this.assertNotEquals(0, Clock().now());
    }
}
```

A patch applies to every call that would run the method: direct calls,
calls through `this` inside other methods, bound method values,
callbacks, named and spread arguments, operator and conversion methods
such as `__add` and `__string`, and calls made inside other modules,
including a class imported from another module. It replaces the whole
method, so decorators on the original do not run.

Patches follow normal dispatch:

- Patching a parent class also covers subclasses that inherit the
  method. A subclass that overrides the method keeps its own version,
  but its `parent.method()` call reaches the patched parent.
- Patching a subclass leaves the parent class unchanged.
- Patching one object affects calls on that object only, not
  `parent.method()` calls inside its class.

The runner restores patches after each test method, including ones
made in `setup`. `test.restore(target, methodName)` removes one patch
early and `test.restoreAll()` removes every patch and mock. Patches
made outside a test method last until the test file finishes.

`test.patch` throws `ValueError` when the class has no such instance
method, or when the method is static, a field, a constructor, `async`
or a generator. It throws `TypeError` when the replacement is not
callable or cannot accept the receiver plus each overload's arguments.
A replacement for an overloaded method handles every overload, so give
it parameters that accept all of them, such as `any`.

