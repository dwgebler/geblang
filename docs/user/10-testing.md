# Testing

Geblang ships a built-in test runner and an assertion framework in the
`test` module. Tests are ordinary Geblang classes that extend `test.Test`
and mark methods with the `@test` decorator. The CLI command `geblang test`
discovers `*_test.gb` files, instantiates each test class, and runs every
`@test` method.

| You want to | See |
|---|---|
| Write a first test | [A first test](#a-first-test) |
| Compare values | [Assertions](#assertions) |
| Check that code throws | [Asserting that code raises](#asserting-that-code-raises) |
| Prepare and clean up around each test | [Setup and teardown](#setup-and-teardown) |
| Replace a function during a test | [Mocking and patching](#mocking-and-patching) |
| Run one test with many inputs | [Data-driven tests](#data-driven-tests) |
| Run only some tests | [Tags and selective runs](#tags-and-selective-runs) |
| Test code that is private to a module | [Testing private module members](#testing-private-module-members) |
| Run tests in CI, or faster | [Running tests in CI](#running-tests-in-ci), [Parallel test files](#parallel-test-files) |

## Which classes and methods run

`geblang test` runs every class declared in a test file that descends from
`test.Test`, directly or through other classes, whether or not it is declared
with `export`. The parent can be in the same
file or imported from another module (`import suites;` then
`class OrderTest extends suites.DatabaseSuite`), so a shared base class can
carry common tests and setup. A base class runs only where it is declared:
an imported base is not run on its own by the files that extend it, while a
base declared in the test file itself is run like any other test class.

A class runs its own `@test` methods in the order they appear in the source,
then the `@test` methods it inherits, in their declaring class's source
order. Each still gets a fresh instance (see
[Setup and teardown](#setup-and-teardown)), so the order is only visible in
output and side effects outside the instance.

A test class may declare its own constructor, with or without `parent()`;
`test.Test` itself declares none, so `parent()` there takes no arguments. The
runner constructs each instance with no arguments.

Tests run on the bytecode VM by default, the same backend `geblang build`
ships, so a test that passes cannot hide a VM-only regression. See "Which
backend runs your tests" below for the runtime flag and the escape hatch for
a documented, temporarily-accepted divergence.

## A first test

```gb
import test;

class CalculatorTest extends test.Test {
    @test
    func adds(): void {
        this.assertEquals(4, 2 + 2);
    }

    @test
    func subtracts(): void {
        this.assertEquals(0, 2 - 2);
    }
}
```

Save as `tests/calculator_test.gb` and run:

```sh
geblang test tests/calculator_test.gb
```

You can pass files, directories or a mix of both. Directory paths are
walked recursively for files matching `*_test.gb`, skipping `vendor/` and
hidden directories unless you name them directly: `geblang test vendor/auth`
runs the tests of an installed package. Paths run in the order given, and a
file reached through two paths runs once:

```sh
geblang test tests/core/ tests/stdlib/web_router_test.gb
```

Each test file is checked like a script before it runs: an error that
`geblang check` or `geblang run` reports, such as a module used without an
import, fails the file.

Every test file runs its top-level code, including a file that declares no
test classes, so a top-level `assert`, throw or `sys.exit` there fails the
file. Only `--class` skips a file: one with no class matching the pattern does
not run at all.

## Parallel test files

Use `--jobs N` to run up to N files concurrently:

```sh
geblang test --jobs 4 tests/
geblang test --jobs 4 --runtime evaluator tests/
```

The default is `--jobs 1`, preserving sequential execution. With a larger
value each file runs in an isolated child process, while methods within
that file remain sequential. `--jobs=N` is also accepted; N must be a
positive integer. The runner never starts more workers than there are files.

Filters, runtime selection, accepted divergences, capability grants, all three
output formats and `--junit` work in parallel mode. Output is buffered per file and
printed in discovery order. The final summary aggregates test totals, failures
and skips. A parse error or terminated worker is reported with its file name;
other files still run and the command exits unsuccessfully. Divergence-ledger
validation happens before any worker starts.

Isolation covers interpreter and process state, including environment-variable
changes and native globals. External resources such as files, ports and
databases remain shared: give independent files their own resources, or use
`--jobs 1` for suites that deliberately coordinate through shared resources.
Parallel workers receive EOF on standard input; use scoped CLI input or
`io.withStdin` in interactive tests. Engine profiling stays with the parent
process; use sequential execution when profiling test execution.

## Temporary files

`geblang test` gives each run its own temporary directory, a
`geblang-test-run-*` directory inside the system temp path, and points the
process temp path at it for the whole run: `TMPDIR` on Linux and macOS, and
`TMP` and `TEMP` as well on Windows. Everything that asks for the temp path
uses it, including `sys.tmpdir()`, `io.tempDir()`, `io.tempFile()` and any child
process a test starts. Parallel workers share their parent's directory.

The directory and everything in it are removed when the run ends, whether the
tests pass, fail, or the file cannot be loaded, so a suite does not leave temp
files behind even when a test forgets to clean up. Files a test writes to the
temp path therefore do not survive into the next `geblang test` run. If a run
is killed before it can clean up, the next `geblang test` run in the same temp
path removes the directory, once it is ten minutes old.

Tests should still remove what they create, because the same file may be run
by other tools. `defer` keeps the clean-up next to the creation and runs even
when an assertion fails:

```gb
import io;
import test;

class ReportTest extends test.Test {
    @test
    func writesReport(): void {
        let dir = io.tempDir("report-*");
        defer io.remove(dir);
        io.writeText(dir + "/report.txt", "ok");
        this.assertTrue(io.exists(dir + "/report.txt"));
    }
}
```

## Assertions

`test.Test` exposes a fluent set of assertion methods. Each raises an
`AssertionError` with a descriptive message on failure; the runner counts
the failure and continues to the next method. `AssertionError` extends
`Error` but not `RuntimeError`, so a `catch (RuntimeError e)` around an
assertion does not hide the failure. Usage errors such as a wrong argument
count are still `RuntimeError`.

| Method | Meaning |
|--------|---------|
| `assertEquals(expected, actual)` | Deep-equal comparison |
| `assertNotEquals(unexpected, actual)` | Inverse |
| `assertTrue(value)` | `value` must be `true` |
| `assertFalse(value)` | `value` must be `false` |
| `assertNull(value)` | `value` must be `null` |
| `assertNotNull(value)` | `value` must not be `null` |
| `assertContains(container, needle)` | String/list/dict/set contains check |
| `assertNotContains(container, needle)` | Inverse |
| `assertEmpty(value)` | Empty string/list/dict/set/range, or `null` |
| `assertNotEmpty(value)` | Inverse |
| `assertGreaterThan(threshold, actual)` | Numeric / string ordering |
| `assertGreaterThanOrEqual(threshold, actual)` | |
| `assertLessThan(threshold, actual)` | |
| `assertLessThanOrEqual(threshold, actual)` | |
| `assertThrows(callable fn)` | `fn` must raise |
| `assertThrows(callable fn, string substring)` | `fn` must raise an error whose message contains `substring` |
| `assertThrowsOf(callable fn, any classOrName)` | `fn` must raise an error of that class |
| `assertThrowsOf(callable fn, any classOrName, string substring)` | Same, and the message must contain `substring` |
| `fail()` | Unconditional failure |
| `fail(string message)` | Unconditional failure with `message` |
| `skip()` | Stop and record the method as skipped, not failed |
| `skip(string reason)` | Same, recording `reason` |

Every assertion takes one more, optional argument: a message shown before the
failure. For `assertThrows` and `assertThrowsOf` it comes after the substring,
which may be `""`:

```gb
this.assertEquals(5, total, "row 3");    # row 3: expected 5, got 4
this.assertThrows(run, "", "empty input");
```

A failed equality names the types when both values print the same, as in
`expected 1 (int), got 1 (string)`. For longer values and text of several lines it
also says where they first differ:

```text
expected {"id": 7, "tags": ["new", "red"], ...}, got {"id": 7, "tags": ["new", "blue"], ...}
  first difference at ["tags"][1]: expected "red", got "blue"
```

Equality uses Geblang's value-equality rules: lists, dicts, sets, and
class instances are compared field by field; enum variants compare on
their name and payload. Numbers compare by exact value across `int`,
`decimal`, and `float`.

A few methods have shorter aliases: `assertEqual` for `assertEquals`,
`assertNotEqual` for `assertNotEquals`, `isTrue` / `isFalse` for
`assertTrue` / `assertFalse`, `notNull` for `assertNotNull`, and
`equal(actual, expected)` (note the argument order: actual first).
Prefer the `assert*` forms in new tests for consistency.

### Asserting that code raises

`assertThrows` takes a zero-argument callable and fails unless it
raises. Any callable works: a function or closure, a bound method, an
object with `__invoke`, or a class, in which case constructing it with no
arguments must raise. A first argument that is not callable is an error,
not a pass. An `async` callable, or one that returns a task, is waited for,
and a task that fails counts as raising. Pass a second string argument to
also require the error message contain a substring. `assertThrowsOf` additionally checks the
error class, walking the parent chain like a `catch` clause. The class
is given as a class value or a name string, so built-in error classes
work without reifying them:

```gb
import test;

func divide(int a, int b): int {
    if (b == 0) {
        throw RuntimeError("division by zero");
    }
    return a // b;
}

class DivideTest extends test.Test {
    @test
    func rejectsZeroDivisor(): void {
        this.assertThrows(func(): int { return divide(1, 0); });
        this.assertThrows(func(): int { return divide(1, 0); }, "by zero");
        this.assertThrowsOf(func(): int { return divide(1, 0); }, "RuntimeError");
        this.assertThrowsOf(func(): int { return divide(1, 0); }, "RuntimeError", "by zero");
    }
}
```

### Keep assertions out of broad catch clauses

A `catch (Error e)`, `catch (AssertionError e)` or untyped `catch` also
catches the assertion's own `AssertionError`, so an assertion inside that
`try` can never fail the test:

```gb
# The fail() is caught by the catch clause: the test passes when it should not.
try {
    parse(input);
    this.fail("expected a parse error");
} catch (Error e) {}
```

Record the outcome inside the `try` and assert after it, or use
`assertThrowsOf`:

```gb
let threw = false;
try {
    parse(input);
} catch (ParseError e) {
    threw = true;
}
this.assertTrue(threw);
```

`geblang check` reports an assertion inside such a `try` as a
`swallowed-assertion` warning.

## Skipping a test

Call `this.skip()` (optionally with a reason) to abandon the current
method without failing it. The runner records it as skipped and moves
on. Statements after `skip` do not run:

```gb
import test;

class PlatformTest extends test.Test {
    @test
    func usesAFeatureNotAlwaysPresent(): void {
        if (!featureAvailable()) {
            this.skip("feature not available on this host");
        }
        this.assertTrue(useFeature());
    }
}
```

Skipped methods appear as `SKIP` in verbose output and are counted
separately in the summary line (see Running tests in CI below).

## Setup and teardown

`test.Test` recognises four optional lifecycle hooks. Override any of them
on your subclass:

```gb
import test;

class DatabaseTest extends test.Test {
    int conn;

    func setupClass(): void {
        # runs once before any @test method on this class
    }

    func setup(): void {
        # runs before every @test method
    }

    func teardown(): void {
        # runs after every @test method, even if it failed
    }

    func teardownClass(): void {
        # runs once after the last @test method
    }

    @test
    func selectsRows(): void {
        # ...
    }
}
```

Every `@test` method runs on a new instance of the class, constructed just
before its `setup`, so fields set by one test are never seen by the next.
Lifecycle hook names are matched case-insensitively: `setUp` also runs as
`setup`. Use the canonical spellings `setup`, `teardown`, `setupClass` and
`teardownClass` consistently.
A `@test` method and any of the four hooks may be `async`. The runner waits
for each one before it moves on, and an assertion or error inside it fails
the test like one in a plain method.
Tests therefore do not depend on the order they run in. `setupClass` and
`teardownClass` run on an instance of their own; to share something they
prepare, such as a connection opened once for the whole class, keep it in a
`static` field:

```gb
import db;
import test;

class SharedConnectionTest extends test.Test {
    static ?db.Connection conn = null;

    func setupClass(): void {
        SharedConnectionTest.conn = db.Connection("sqlite", ":memory:");
    }

    func teardownClass(): void {
        (SharedConnectionTest.conn as db.Connection).close();
    }

    @test
    func queries(): void {
        let conn = SharedConnectionTest.conn as db.Connection;
        this.assertEquals(2, conn.queryOne("select 1 + 1 as n")["n"]);
    }
}
```

A hook that throws fails tests the same way in every output format. A failing
`setup` or `teardown` fails that test (`teardown: ValueError: ...`). A failing
`setupClass` fails every test in the class (`setupClass: ...`). A failing
`teardownClass` fails the class's last passing test
(`FAIL b: teardownClass: ...` in verbose output), or is listed as its own
failed `teardownClass` entry when no test in the class passed, so the
summary counts always match the listed results.

## Tests that call `sys.exit`

A `sys.exit` call inside a test does not end the run. The test fails with a
message naming the exit code, such as `FAIL ExitTest: exits: called sys.exit(3)`,
and the remaining tests in the file and the run still execute, so the run
exits unsuccessfully. This holds for every exit code, including
`sys.exit(0)`, for an exit from code the test calls in another module, from a
lifecycle hook (reported as `teardown: called sys.exit(6)`, for example), and
from a callable passed to `assertThrows` or `assertThrowsOf`, which does not
count as the expected throw. Both runtimes and `--jobs` behave the same way.

A test class whose constructor calls `sys.exit` (its own or one it inherits,
from any module) fails each of its tests with a message such as
`FAIL ServiceTest: connects: constructor: called sys.exit(2)`. When the exit
happens while the runner builds the class's shared instance, every test in the
class fails and `setupClass` and `teardownClass` do not run; when it happens
for one test's own instance, only that test fails. Other classes and files
still run.

A constructor that throws behaves the same way, with the error in the
message: `FAIL ServiceTest: connects: constructor: ValueError: no config`.
A file that fails to parse, import a module or run its top-level code is
reported with its error and counted as one failed test, included in the
summary's `total` and `failed`; the remaining files still run, the summary line
is printed and the run exits unsuccessfully. Output the file printed before it
failed is shown ahead of the error, in every format and with `--jobs`. With
`--format teamcity` the failed file is reported as a failed test named after
the file.

A destructor that calls `sys.exit` while a test file's objects are cleaned up
at the end of the file fails that file with a line such as
`a_test.gb: destructor for Connection called sys.exit(4)`, for any exit code.
The file's test results still count, the file failure is counted as one more
failed test, the other files still run and the run exits unsuccessfully.

## Mocking and patching

The `test` module can swap stdlib functions for the duration of a
single `@test` method. `test.mock(moduleName, replacements)` takes a
module name and a dict mapping function names to replacement
callables; calls to those functions, including from code nested deep
inside the unit under test, see the replacement.

```gb
import test;
import datetime;

class ClockTest extends test.Test {
    @test
    func usesAFixedTime(): void {
        test.mock("datetime", {"nowUnix": func(): int { return 1700000000; }});
        this.assertEquals(1700000000, datetime.nowUnix());
    }
}
```

Patches are scoped to the method that installs them. They roll back
automatically before the next method runs, so one test cannot leak a
mock into another:

```gb
import datetime;

@test
func seesRealTimeAgain(): void {
    # the patch from the previous method is already gone
    this.assertTrue(datetime.nowUnix() > 1_000_000_000);
}
```

Replacement callables receive the real arguments, so a mock can return
different values per input:

```gb
import test;

test.mock("crypt", {"sha256": func(string s): string {
    if (s == "key") {
        return "matched";
    }
    return "default";
}});
```

To clear patches before the method ends, use `test.restore(moduleName,
fname)` to drop a single patch or `test.restoreAll()` to clear every
active patch. Mocking a module or function that was never registered
is harmless: the patch simply sits unused.

`test.patch(target, methodName, replacement)` does the same for a method
of your own classes. Pass a class to patch every instance, or one object
to patch only that object; the replacement receives the receiver first:

```gb
test.patch(Mailer, "send", (Mailer self, Message m) => true);
```

See [Patching methods](stdlib/18-reflect-test.md#patching-methods) for
how patches interact with subclasses, `parent` calls and other modules.

| Function | Meaning |
|----------|---------|
| `test.mock(module, {name: callable, ...})` | Patch one or more functions on a module |
| `test.patch(classOrObject, method, callable)` | Replace an instance method on a class or one object |
| `test.restore(module, name)` | Remove a single mock |
| `test.restore(classOrObject, method)` | Remove a single method patch |
| `test.restoreAll()` | Clear every active mock and method patch |

## Tags and selective runs

Decorate `@test` methods with `@tag("name")` to put them into a category:

```gb
import test;

class WebTest extends test.Test {
    @tag("integration")
    @test
    func talksToAServer(): void {
        # ...
    }

    @test
    func parsesAUrlOffline(): void {
        # ...
    }
}
```

Then on the command line:

```sh
geblang test --tag integration tests/
geblang test --tag integration --tag slow tests/
```

`geblang test` runs only methods that carry at least one of the supplied
tags. Without `--tag` it runs every `@test` method.

To narrow a run further, select tests by name. Name patterns are
case-insensitive, accept `*` and `?` wildcards, and each flag can be
repeated:

- `--class pattern` runs only matching test classes.
- `--method pattern` runs only matching methods.
- `--filter pattern` matches `Class.method`, as in `--filter 'User*.login*'`.
  A pattern without a dot matches either the class or the method name.
  A test runs when any `--filter` matches it.

A pattern without wildcards must match the whole name: `--filter user`
does not select `UserTest`, but `--filter 'user*'` does. The flags combine
with each other and with `--tag`: a test must satisfy each kind of flag
given.

```sh
geblang test --class UserTest --method login tests/user_test.gb
geblang test --filter 'User*.login*' --filter '*.logout' tests/
```

A class with no selected tests is not constructed, so its `setupClass` does
not run. If the filters select no tests at all, the run fails with
`no tests matched the filters`, so a mistyped pattern cannot pass
unnoticed. A malformed pattern, such as `[`, is a usage error (exit
code 2).

## Data-driven tests

`@cases("name")` runs a test once for each row of a table. The name is that of a
method of the class, its own or inherited, static or not, which returns the rows:

```gb
import test;

class LengthTest extends test.Test {
    func lengths(): dict<string, any> {
        return {
            "empty": ["", 0],
            "word": ["abc", 3],
            "accents": ["café", 4],
        };
    }

    @test
    @cases("lengths")
    func countsCharacters(string input, int expected): void {
        this.assertEquals(expected, input.length());
    }
}
```

Each row is a test of its own, with its own instance, `setup` and `teardown`, and
the remaining rows run after one fails:

```text
LengthTest
  PASS countsCharacters[empty]
  PASS countsCharacters[word]
  PASS countsCharacters[accents]
```

| The table | Test names |
|-----------|------------|
| a dict | `countsCharacters[word]`, from the keys |
| a list | `countsCharacters[0]`, `countsCharacters[1]`, ... |

| A row | Fills |
|-------|-------|
| a list | the parameters in order |
| a dict | the parameters of those names; the others need a default |
| any other value | the only parameter |

Put a list or dict that is itself the argument in a list: `[[1, 2]]`.

The table method runs once, after `setupClass`, and may be `async`. If it throws,
returns something else or returns no rows, the test fails. If it calls
`this.skip()`, the test is skipped. `--method`, `--filter` and `--tag` select a test
with all its rows. `geblang check` gives a `test-cases` warning for a table method
that does not exist, for `@cases` without `@test`, and for a test with parameters but
no rows.

For a few values, a loop inside one test also works. Give the assertion a message to
see which row failed; the first failure ends the test:

```gb
for (row in cases) {
    this.assertEquals(row["expected"], (row["input"] as string).length(), "input ${row["input"]}");
}
```

## Verbose output

Pass `--verbose` (or `-v`) to print each test class and method as it
runs, with `PASS` or `FAIL` per case. This is similar to PHPUnit's
testdox format:

```sh
geblang test --verbose tests/
```

```text
FunctoolsTest
  PASS pipeLeftToRight
  PASS pipeIdentityForEmpty
  PASS composeRightToLeft
  SKIP memoizeOnHugeInput: skipped under CI
  FAIL memoizeLruEvictsOldest: expected 4, got 3
tests: total=8 failed=1 passed=6 skipped=1
```

Without `--verbose`, only the failure lines and the summary are
printed.

## Capturing standard streams from a test

Tests that exercise code which writes to stdout, stderr, or reads
from stdin can intercept those streams in-process. The capture
helpers are in-process on both runtimes; they do not touch the real terminal.

<!-- doctest:check -->
```gb
import io;
import test;

func greet(string name): void {
    io.println("Hello, ${name}");
}

class GreetTest extends test.Test {
    @test
    func writesGreeting(): void {
        let capture = io.captureStdout();
        greet("Ada");
        let text = io.toString(capture);
        io.close(capture);
        this.assertTrue(text.contains("Hello, Ada"));
    }
}
```

`io.captureStdout()` and `io.captureStderr()` redirect the named
stream into a memory buffer that you read with `io.toString`. Closing
the capture restores the previous target. For more control, the
lower-level `io.redirectStdout(stream)` / `redirectStderr` /
`redirectStdin` family returns a `restore` callable; pair them with
`defer restore();` when a test temporarily swaps a stream.

See `docs/user/stdlib/01-io.md` (Streams And Capture) for the
complete API and a worked memory-stream example.

## Which backend runs your tests

Geblang has two execution backends: the bytecode VM (used by `geblang run` and
`geblang build`) and the tree-walking evaluator. `geblang test` runs the VM by
default, so the tests gate the same backend a release ships.

A test file the VM cannot run fails loudly, naming the file and the gap, instead
of silently falling back to the evaluator.

To run the whole suite on the evaluator instead, pass `--runtime=evaluator`
(the alias `--disable-vm` also works):

```sh
geblang test --runtime=evaluator tests/
```

### Accepted divergences (escape hatch)

A few constructs behave differently on the two backends by design, or hit a VM
gap that is documented and temporarily accepted. Such a file may opt out of the
VM lane with a comment naming a key:

Annotation syntax only: add this comment to a real test file and record the
same key in its divergence ledger. The elided test body is not a runnable
test.

```gb
# @vm-divergence: example-key
import test;
# ...
```

and a matching row in a `KNOWN_DIVERGENCES.md` ledger placed alongside the tests:

```text
| key | file | reason | date |
|-----|------|--------|------|
| example-key | functions/example_test.gb | reason, one line | 2026-07-06 |
```

An annotated, ledgered file runs on the evaluator (it still runs; it is not
skipped) and the summary reports how many files did so. The runner
cross-validates both directions: an annotation with no ledger row, or a ledger
row whose file lacks the annotation, is an error. Keep the ledger empty whenever
possible; an entry is a promise to fix the gap, not a permanent waiver.

## Running the suite from `make`

If your project uses a Makefile, add:

```makefile
test-lang:
	geblang test tests/                       # VM (default)

test-lang-eval:
	geblang test --runtime=evaluator tests/   # evaluator lane

test: test-lang test-lang-eval
```

## Running tests in CI

`geblang test` exits with code 0 if every test passes, 1 if any test
fails, and 2 on usage errors. The summary line prints
`tests: total=<N> failed=<M> passed=<P> skipped=<S>` on stdout, so CI
scripts can both rely on the exit code and parse the summary if they
need it. Skipped tests do not cause a non-zero exit. When one or more
files ran on the evaluator via an accepted divergence, an
`accepted divergences: <N> file(s) ran on the evaluator` line precedes
the summary.

`--junit <file>` also writes the results as JUnit XML, which GitHub Actions, GitLab,
Jenkins and others can show. It works with every `--format`, with `--jobs` and on both
runtimes, and the file is written whether the tests pass or fail:

```sh
geblang test --jobs 4 --junit build/tests.xml tests/
```

Each test class is a `testsuite`, and each test a `testcase` with its time. A failed
assertion is a `failure`; anything else that was thrown, and a file that could not run,
is an `error`. Directories missing from the path are created.

For JetBrains IDE test runners, `--format teamcity` emits
`##teamcity[...]` service messages instead of the plain summary.

Tests that load native libraries through `ffi` / `clib.*` need the
FFI permission, exactly like `geblang run`:

```sh
geblang test --allow-ffi 'libzstd.so.*' tests/
geblang test --allow-ffi '*' tests/        # allow everything (CI sandbox)
```

Without it, such tests fail with a "could not load native library"
error naming the candidates that were tried.

`geblang test --restrict pure tests/` runs the tests in
[restricted mode](17a-security.md#restricted-mode), also with `--jobs`. `test`
itself stays available, but `test.mock` cannot replace a denied function. When
one run covers several projects, a `restrict:` block in any of them applies to
the whole run.

`--max-time`, `--max-memory` and the other
[resource limits](17a-security.md#resource-limits) stop a run that hangs or
grows without end, and say which test file was running.

## Test layout convention

The reference project structure groups tests by feature area:

```
tests/
  core/            # syntax, control flow, operators
  types/           # narrowing, aliases, optional
  generics/        # generic functions, reified runtime checks
  classes/         # inheritance, interfaces, immutability
  functions/       # closures, overloading, decorators
  async_generators/
  errors/
  regex/
  stdlib/          # one file per stdlib module
  check/           # files that must fail `geblang check`
```

Files under `check/` are not part of the regular `geblang test` run; they
exercise `geblang check`'s static diagnostics. The reference `Makefile`
has a `check-lang` target that drives a script which asserts every file
under `tests/check/` produces a diagnostic while every other test file
checks clean.

## Testing private module members

Module members without `export` are private: importing code cannot see
them. To test them without exporting implementation details, declare the
SAME module name in the test file and place it alongside the module
source. `geblang test` then runs the test file inside the module, so
private functions, classes, constants, and module-level state are
directly visible:

```gb
# users.gb
module app.users;

func normalizeId(string id): string {
    return id.trim().lower();
}

export class User {
    string id;

    func User(string id) {
        this.id = id;
    }
}

export func findUser(string id): ?User {
    return User(normalizeId(id));
}
```

```gb
# users_test.gb
module app.users;
import test;

class NormalizeTest extends test.Test {
    @test
    func trimsAndLowers(): void {
        this.assertEquals("abc", normalizeId("  ABC  "));
    }
}
```

The convention follows Go's same-package tests. The rules:

- The test file name must end in `_test.gb` and declare exactly the
  module name its sibling module file declares.
- The private view exists only under `geblang test`. Everywhere else
  (`run`, `build`, importing code) private members stay private.
- `geblang check` and the editor understand the convention, so private
  references in a same-module test file check clean.
- A test file that declares a module name with no matching module source
  is an error.

Tests without a module declaration keep working as before: they import
the module under test and exercise its exported surface.

## Reified generics in tests

The runtime enforces declared element types for `list<T>`, `set<T>`, and
`dict<K,V>`. A literal with the wrong elements is rejected before the program
runs, so a test checks a value arriving through `any`:

```gb
func raw(any x): any {
    return x;
}

@test
func listRejectsWrongElement(): void {
    let threw = false;
    try {
        list<int> bad = raw([1, "two", 3]);
    } catch (TypeError e) {
        threw = true;
    }
    this.assertTrue(threw);
}
```

These tests act as guards against regressions in the type checker (the
static side) and the reified-generics runtime (the dynamic side).
