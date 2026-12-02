# Errors

## Throwing

Only objects extending `Error` can be thrown.

```gb
throw RuntimeError("failed");
```

Throw errors when the caller can reasonably recover or report a domain-specific
failure. Use return values for ordinary negative results such as "not found"
when absence is expected.

## Catching

```gb
try {
    risky();
} catch (IOError e) {
    io.println("io failed: " + e.message);
} catch (Error e) {
    io.println("unexpected: " + e.message);
} finally {
    cleanup();
}
```

`finally` runs after the `try`/`catch` path completes, including when a catch
body rethrows its error, throws a replacement error or calls code that fails. If cleanup handles its own
error, the original escaping exception still propagates. The same applies to a
context manager's `__exit`. An uncaught cleanup error replaces the original.

A return from `finally` replaces a pending return or exception. Breaking or
continuing a loop inside a `try` does not leave that `try`; its finalizer runs
when execution actually exits the protected scope.

Catch clauses are checked in order. Put specific error classes before broader
base classes. `catch (Error e)` acts as a catch-all for any throwable error.
An untyped `catch { ... }` block also catches everything but does not bind the
error value.

The error variable belongs to its `catch` clause, so each clause may use the
same name. The clause body is a nested scope: it may declare a variable with
the error variable's name, which hides the caught error for the rest of the
body. See [Scope and shadowing](02-syntax-basics.md#scope-and-shadowing).

Geblang converts recoverable host/runtime failures into language-level
exceptions. For example, file and network failures such as a missing file,
connection refusal, or trying to bind a port that is already in use are raised
as `IOError` and can be caught. Unrecoverable interpreter and bytecode integrity
failures still abort execution because they indicate an implementation or
corrupt-program problem rather than an application error.

Two `IOError` subclasses let you branch on the kind of network failure:
`TimeoutError` (a request or dial deadline was exceeded) and `TlsError` (TLS
handshake or certificate verification failed). Because they extend `IOError`,
`catch (IOError e)` still catches both; catch them specifically to, for example,
retry on a timeout but fail fast on a bad certificate:

```gb
try {
    let r = http.get(url);
} catch (TimeoutError e) {
    /* the request timed out - retry */
} catch (TlsError e) {
    /* untrusted endpoint - do not retry */
} catch (IOError e) {
    /* other connection failure (refused, DNS, reset) */
}
```

`CancelledError`, a `RuntimeError` subclass, is raised when an async task is
cancelled: inside the task at the `await` it is waiting in, and to anyone who
awaits the cancelled task. See
[Cancellation](09-async-generators.md#cancellation).

```gb
import io;
import net;

let listener = net.listenTcp("127.0.0.1:0");
let addr = net.localAddr(listener);

try {
    let other = net.listenTcp(addr);
    net.close(other);
} catch (IOError e) {
    io.println("could not bind: " + e.message);
} finally {
    net.close(listener);
}
```

## Custom Error Classes

Define application error classes by extending `Error` or any built-in error
subclass:

```gb
class AppError extends Error {}

class NetworkError extends RuntimeError {}

try {
    throw AppError("something failed");
} catch (NetworkError e) {
    io.println("network: " + e.message);
} catch (AppError e) {
    io.println("app: " + e.message);
} catch (Error e) {
    io.println("other: " + e.message);
}
```

An error class that declares no constructor of its own takes an optional
string message, positionally or as `message:`. This holds whether or not the
class or its ancestors declare fields (they keep their defaults) and whether
its parent is declared in the same module or imported from another:

```gb
throw AppError();                       # no message
throw AppError("connection refused");   # with message
throw AppError(message: "timed out");   # named
```

Passing more than one argument is an error: `geblang check` and the compiler
report it at a direct call, and a call through a class value or with spread
arguments raises a `RuntimeError` (`AppError expects zero or one argument`).
An error class that declares a constructor takes that constructor's
parameters instead.

Caught error values expose `class` and `message` fields:

```gb
} catch (AppError e) {
    io.println(e.class + ": " + e.message);
}
```

Error class inheritance is fully hierarchical. A class extending `RuntimeError`
is also caught by `catch (Error e)`:

```gb
class DatabaseError extends RuntimeError {}

class QueryError extends DatabaseError {}

try {
    throw QueryError("syntax error near SELECT");
} catch (DatabaseError e) {
    io.println("db problem: " + e.message);
}
```

### Custom fields on error classes

Error classes can declare fields and a constructor. The constructor calls
`parent(msg)` to set the error message and then sets any custom fields on
`this`:

```gb
class HttpError extends RuntimeError {
    int code;
    func HttpError(int code, string msg) {
        parent(msg);
        this.code = code;
    }
}

try {
    throw HttpError(404, "page not found");
} catch (HttpError e) {
    io.println(e.code as string);    # 404
    io.println(e.message);           # page not found
}
```

Custom fields are accessible on the caught error by name just like `message`
and `class`.

An error class that declares no constructor runs the nearest ancestor
constructor that takes no arguments, as other classes do, and still takes the
optional message described above. A message passed there replaces one the
ancestor constructor set with `parent(msg)`:

```gb
class AppError extends Error {
    int code = 500;
    func AppError() {
        parent("application failure");
    }
}

class StartupError extends AppError {}

io.println(StartupError().message);            # application failure
io.println(StartupError("no config").message); # no config
io.println(StartupError("no config").code);    # 500
```

## Built-In Error Classes

| Class | Parent | Description |
|-------|--------|-------------|
| `Error` | none | Base class for all catchable errors |
| `RuntimeError` | `Error` | General runtime failures |
| `TypeError` | `Error` | Runtime type mismatches, including operands, casts, typed boundaries, and index types |
| `ValueError` | `Error` | Invalid values, including malformed conversions and out-of-range indices |
| `IOError` | `Error` | File, network and operating-system failures, including a process that cannot be started |
| `TimeoutError` | `IOError` | An operation passed its time limit, such as an HTTP client call |
| `TlsError` | `IOError` | A TLS handshake or certificate failure |
| `ParseError` | `Error` | Parsing failures |
| `MatchError` | `Error` | Non-exhaustive match |
| `AssertionError` | `Error` | Failed `assert(...)` or `test.Test` assertion |
| `ImmutableError` | `Error` | Mutation of a frozen value (whole-class `@immutable`, `@dataclass(frozen: true)`, or a set-once field after construction) |
| `PermissionError` | `Error` | A capability the program was not granted, such as FFI or process control without its `--allow-*` flag |
| `CancelledError` | `RuntimeError` | Awaiting, or running inside, a task that was cancelled |
| `FatalError` | none | Unrecoverable fault; never caught |

A `catch` clause matches the named class and everything under it, so
`catch (IOError e)` also catches `TimeoutError` and `TlsError`.

## Catchable Errors vs FatalError

Errors come in two tiers:

- **Catchable `Error`** (and every class above it - `RuntimeError`,
  `IOError`, `ValueError`, `TypeError`, `AssertionError`, plus your own
  error classes). This includes *implicit* runtime faults: division by
  zero, index out of range, key-not-found, conversion failures like
  `"abc".toInt()`, and null access. They are caught by `try`/`catch`
  the same way by `geblang run`, `geblang test` and `geblang build`
  binaries.

```gb
try {
    let n = userInput.toInt();   # may fault on bad input
} catch (Error e) {
    io.println("not a number: ${e.message}");
}
```

- **`FatalError`** is its own tier - it is *not* an `Error`
  (`x instanceof Error` is false) and **no `try`/`catch` intercepts it,
  not even `catch (any e)`**. It always unwinds to the top and
  terminates the program. It is reserved for unrecoverable conditions:
  raise one with `throw FatalError("message")` when continuing would be
  meaningless. Stack-overflow (exceeding the maximum call depth) is also
  a `FatalError`.

```gb
if (configMissing) {
    throw FatalError("config not found; cannot start");
}
```

If the runtime itself fails while running an async task, a generator, or a
signal, file-watch or server callback, that failure is raised as a
`RuntimeError` whose message starts with `internal error:` in the code that
awaits or consumes it, instead of stopping the whole program. Please report
such errors; they indicate an interpreter bug.

## The `assert` Builtin

`assert(cond)` and `assert(cond, message)` are top-level builtins that
throw `AssertionError` when `cond` is `false`. They are the idiomatic
way to express "this must be true at this point in the program" - both
for debugging help and for shipped runtime invariants.

```gb
func transfer(int amount, Account from, Account to): void {
    assert(amount > 0, "amount must be positive");
    assert(from.balance >= amount, "insufficient funds");
    from.balance = from.balance - amount;
    to.balance   = to.balance + amount;
}
```

The condition must be a `bool`, like every other Geblang condition.
When the optional `message` is omitted, the thrown error includes the
source text of the condition expression so failures are
self-describing:

```gb
assert(1 == 2);
# AssertionError: assertion failed: (1 == 2)
```

`AssertionError` is a direct subclass of `Error`, sibling to
`RuntimeError`, so it is catchable both specifically and generically:

```gb
try {
    assert(invariantHolds());
} catch (AssertionError e) {
    log.error("invariant violated: " + e.message);
}
```

### Disabling at runtime

Both `geblang <script>` and `geblang build` accept a `--no-assert`
flag that removes every `assert(...)` call at compile time. With
the flag set, **the condition and the message are not evaluated**, so
the call has truly zero runtime cost (and any side effects inside the
arguments are lost - assertions should never have side effects).

```sh
geblang --no-assert myapp.gb
geblang build --entry app.main --out app --no-assert
```

`geblang test` always runs assertions; the flag is intentionally not
honoured there.

## The `errors` Module

<!-- doctest:check -->
```gb
import errors;
import io;

class AppError extends Error {}

# Check error class hierarchy
let err = AppError("bad input");
io.println(errors.class(err));            # AppError
io.println(errors.message(err));          # bad input
io.println(errors.is(err, "Error"));      # true
io.println(errors.is(err, "TypeError"));  # false

# Create an error from a class name string
let dyn = errors.new("AppError", "dynamic");

# Wrap an error with additional context
let wrapped = errors.wrap(err, "request failed");
io.println(wrapped.message);  # request failed: bad input
```

`errors.is` performs a full hierarchy-aware check. It traverses user-defined
class chains as well as the built-in error hierarchy.

### Structured stack traces

Caught errors keep stack information. Use `errors.stackTrace(e)` or
`e.stackTrace()` to get an `errors.StackTrace` value instead of parsing the
formatted uncaught-error text yourself:

```gb
import errors;
import io;

func inner(): void {
    throw RuntimeError("boom");
}

func outer(): void {
    inner();
}

try {
    outer();
} catch (RuntimeError e) {
    let frames = e.stackTrace();
    let first = frames.first();

    io.println(errors.hasStackTrace(e)); # true
    io.println(frames.length() > 0);     # true
    io.println(first.function());        # inner
    io.println(first.line() > 0);        # true
}
```

`errors.StackTrace` methods:

| Method | Returns | Description |
|--------|---------|-------------|
| `frames()` | `list<errors.Frame>` | Structured frame values |
| `length()` | `int` | Number of frames |
| `first()` | `errors.Frame|null` | Innermost frame, or `null` when empty |
| `toList()` | `list<dict>` | Plain dictionaries with `function` and `line` |
| `toString()` | `string` | Original formatted stack text |

`errors.Frame` methods:

| Method | Returns | Description |
|--------|---------|-------------|
| `function()` | `string` | Function name, or `<top level>` |
| `line()` | `int` | Source line when available, otherwise `0` |
| `toDict()` | `dict` | `{function, line}` |
| `toString()` | `string` | Human-readable single frame |

Method frames are qualified with their declaring class as `Class.method`
(an inherited method reports the class that declared it, not the subclass
instance). Plain functions report their bare name.

For dictionary-oriented code, `errors.frames(e)` is shorthand for
`errors.stackTrace(e).toList()`.

## Runtime Failures

Runtime type mismatches raise `TypeError`. A supported conversion with invalid
content and an out-of-range collection index raise `ValueError`. Other runtime
faults, including division by zero and unknown fields, raise `RuntimeError`.
These classes are siblings under `Error`, so use `catch (Error e)` for broad
recovery and a specific class when handling one failure category.

An argument of the wrong type for a function, constructor, method, or static
method with a single signature raises `TypeError` naming the parameter
(`User expects string for parameter 'name', got int`). When several overloads
exist and none fits, the call raises `RuntimeError` (`no matching overload for
User`). A value declared `any` is checked when the call runs, so a mismatch
there is a catchable `TypeError` rather than a compile error. Parse,
semantic, and startup failures are reported directly
because the script has not reached a recoverable runtime point;
stack-overflow and other unrecoverable conditions surface as
`FatalError`, which `try`/`catch` never intercepts.

## Stack Traces

An error that escapes to the top level prints a classed header followed
by one line per stack frame, identically on the evaluator and the
bytecode VM:

```
uncaught ValueError: x too big: 7
  at inner (line 6)
  at middle (line 12)
  at <top level> (line 15)
```

Frames are innermost first. The innermost frame shows the line where the
error happened; every caller frame shows the line of its call site; the
final `<top level>` frame shows where top-level code entered the chain.
Runtime faults use the same shape with their error class. Method
frames are qualified as `Class.method`, anonymous functions render as
`<closure>`, and a deep tail-recursive run collapses into a single
`at f (line 8) [x1000]` entry instead of a thousand identical lines.

A decorated call is labelled after the decorated function, however many
decorators it has. The outermost wrapper frame reads as the call would
(`Box.m` for a method, `m` for a function); the inner wrapper frames and the
original body read `m`. A decorator that returns a named function keeps that
name, qualified by the class for a method (`Box.relay`). A class decorator's
wrapper stays `<closure>`.

Caught errors expose the same information through `errors.StackTrace` and
`errors.Frame`, which is more stable for logging, testing, and tooling than
parsing the displayed uncaught-error output. Failing `geblang test` methods
report the same trace beneath the `FAIL` line.

When you convert low-level failures into domain errors, preserve the useful
message:

```gb
func loadProfile(string path): dict<string, any> {
    try {
        return json.parse(io.readText(path));
    } catch (Error e) {
        throw RuntimeError("could not load profile " + path + ": " + e.message);
    }
}
```
