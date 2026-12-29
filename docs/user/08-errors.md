# Errors

When something goes wrong, Geblang code throws an error. The error stops the current
work and travels up through the callers until one of them catches it. If nobody
does, the program ends and prints the error with a stack trace.

| You want to | See |
|---|---|
| Report a problem | [Throwing](#throwing) |
| Handle a problem and carry on | [Catching](#catching) |
| Know which error to catch | [Built-in error classes](#built-in-error-classes) |
| Define an error of your own | [Custom error classes](#custom-error-classes) |
| Check something that should always be true | [`assert`](#the-assert-builtin) |
| Read where an error came from | [Stack traces](#stack-traces) |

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

`finally` also runs when the protected code calls `sys.exit`, which no `catch`
clause intercepts; the program then exits with that code (see
[Defer](04-control-flow.md#defer)).

Deferred calls (see [Defer](04-control-flow.md#defer)) differ from `finally`
when they throw: every deferred call of the function still runs, and an error
already leaving the function, or a `sys.exit` in progress, wins over the
deferred calls' errors. With nothing in flight, the first error a deferred
call threw is raised once they have all run.

Catch clauses are checked in order. Put specific error classes before broader
base classes. `catch (Error e)` acts as a catch-all for any throwable error.
An untyped `catch { ... }` block also catches everything but does not bind the
error value. `catch (any e)` (or `catch (?any e)`) catches exactly what an
untyped catch does and binds the error; as a later clause it catches whatever
the earlier clauses did not.

A catch type can also be an interface. The clause catches an error whose class
implements that interface, directly, through a parent class or through an
interface that extends it, exactly as `instanceof` decides, including
interfaces and error classes declared in other modules. A union type such as
`catch (IOError | TimeoutError e)` catches an error matching any of its arms.
Built-in errors such as `ValueError` implement no user interface, so an
interface clause never catches them.

<!-- doctest:run -->
```gb
import io;

interface Retryable {
    func attempts(): int;
}

class BusyError extends RuntimeError implements Retryable {
    func attempts(): int {
        return 3;
    }
}

func handle(Error e): string {
    try {
        throw e;
    } catch (Retryable r) {
        return "retry " + (r.attempts() as string) + " times";
    } catch (Error other) {
        return "give up on " + other.class;
    }
}

io.println(handle(BusyError("busy")));
io.println(handle(ValueError("bad")));
```

```text
retry 3 times
give up on ValueError
```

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
import http;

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
import io;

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

An error's message comes from exactly two places:

1. **The optional message of a class without its own constructor.** An error
   class that declares no constructor (a built-in one such as `RuntimeError`,
   or your own) takes one optional message, positionally or as `message:`,
   however it is called: by name, through a class value, with spread or dict
   spread arguments, from another module, and whether or not the class or its
   ancestors declare fields (they keep their defaults).
2. **`parent(msg)` in a constructor.** A constructor sets its error's message
   by passing it to `parent(...)`. When the parent is an error class without
   its own constructor, `parent(msg)`, `parent(message: msg)` and a spread
   such as `parent(...args)` take that class's optional message, exactly as
   constructing the class with the same arguments would.

```gb
throw AppError();                       # no message
throw AppError("connection refused");   # with message
throw AppError(message: "timed out");   # named
```

Nothing else sets the message. An error class that declares a constructor
takes that constructor's parameters, and a string argument the constructor
does not pass to `parent(...)` is not the message.

Wherever the optional message is taken, the same checks apply:

- More than one argument raises a `RuntimeError` (`AppError expects zero or
  one argument`); `geblang check` and the compiler report it at a direct call.
- A name other than `message` raises `AppError has no parameter name`.
- The message must be a string: any other value, including `null`, raises a
  `RuntimeError` (`AppError message must be string`) before any inherited
  constructor runs. `geblang check` reports it when the argument's type is
  known not to be a string.

Caught error values expose `class` and `message` fields:

```gb
import io;

class AppError extends Error {}

try {
    throw AppError("config missing");
} catch (AppError e) {
    io.println(e.class + ": " + e.message);   # AppError: config missing
}
```

Error class inheritance is fully hierarchical. A class extending `RuntimeError`
is also caught by `catch (Error e)`:

```gb
import io;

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
import io;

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

### Methods and other class members

An error class is an ordinary class. Constructing it gives an instance of that
class which also carries the error's message and, once thrown, its stack
trace. Its methods, fields, interfaces and their default methods, static
methods, overloads, named arguments, magic methods such as `__string`,
`@immutable`, and destructors behave as they do for any class: inside the
class, through a subclass, from another module, and on an error that was
thrown and caught.

<!-- doctest:run -->
```gb
import io;

class QuotaError extends RuntimeError {
    int limit;

    func QuotaError(int limit) {
        parent("quota exceeded");
        this.limit = limit;
    }

    func hint(): string {
        return this.message + " (limit " + (this.limit as string) + ")";
    }
}

try {
    throw QuotaError(10);
} catch (QuotaError e) {
    e.limit = 20;
    io.println(e.hint());          # quota exceeded (limit 20)
    let hint = e.hint;
    io.println(hint());            # quota exceeded (limit 20)
}
```

```text
quota exceeded (limit 20)
quota exceeded (limit 20)
```

Every error also has the methods `getMessage()`, `getClass()`,
`stackTrace()`, `frames()` and `hasStackTrace()`; an error class that declares
a method of the same name overrides it. `class`, `name` and `message` read the
error's class name and message and cannot be assigned.

These built-in methods behave like the methods of other built-in values, on
`Error` itself and on any class that extends a built-in error, in this module
or another: they take list spread only (a dict spread raises `spread argument
must be a list`), reject named arguments, and can be taken as method values
(`let read = e.getMessage;`) or called in a `defer`. An override declared by a
user class takes the arguments its declaration allows.

A `catch` clause binds the same instance that was thrown, so a handler that
changes a field and rethrows passes the change on, and the rethrown error
keeps the stack trace of its first throw, wherever it is thrown again: in a
callback, a dunder, a generator or task body, a decorated function or another
module. Reflection, `dir`, `json.stringify`
and the other functions that accept an instance treat an error instance the
same way.

An error class that declares no constructor runs the nearest ancestor
constructor that takes no arguments, as other classes do, and still takes the
optional message described above. Those ancestor constructors run first, so a
message passed there replaces one an ancestor constructor set with
`parent(msg)`. The same holds when a subclass constructor reaches the class
through `parent(msg)`:

```gb
import io;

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

class ConfigError extends StartupError {
    func ConfigError(string file) {
        parent("cannot read " + file);         # AppError() runs first
    }
}

io.println(ConfigError("app.yaml").message);   # cannot read app.yaml
```

## Built-In Error Classes

| Class | Parent | Description |
|-------|--------|-------------|
| `Error` | none | Base class for all catchable errors |
| `RuntimeError` | `Error` | General runtime failures |
| `TypeError` | `Error` | Runtime type mismatches, including operands, casts, typed boundaries, and index types |
| `ValueError` | `Error` | Invalid values, including malformed conversions and out-of-range indices |
| `MissingFieldError` | `ValueError` | `json.parseAs` input omits required fields; `e.fields` lists their paths |
| `IOError` | `Error` | File, network and operating-system failures, including a process that cannot be started |
| `TimeoutError` | `IOError` | An operation passed its time limit, such as an HTTP client call |
| `TlsError` | `IOError` | A TLS handshake or certificate failure |
| `LimitError` | `RuntimeError` | A task could not start because [`--max-tasks`](17a-security.md#resource-limits) was reached |
| `ParseError` | `RuntimeError` | Malformed input to a data-format parser such as `json.parse`; `e.line`, `e.column` and `e.offset` give the position |
| `MatchError` | `Error` | Non-exhaustive match |
| `AssertionError` | `Error` | Failed `assert(...)` or `test.Test` assertion |
| `ImmutableError` | `Error` | Mutation of a frozen value (whole-class `@immutable`, `@dataclass(frozen: true)`, or a set-once field after construction) |
| `PermissionError` | `Error` | A capability the program was not granted, such as FFI or process control without its `--allow-*` flag |
| `CancelledError` | `RuntimeError` | Awaiting, or running inside, a task that was cancelled |
| `FatalError` | none | Unrecoverable fault; never caught |

A `catch` clause matches the named class and everything under it, so
`catch (IOError e)` also catches `TimeoutError` and `TlsError`.

The class is the one its module declares, whatever name you import it under. Two
modules that each declare `NotFound` declare two classes: `catch (users.NotFound e)`
does not catch `orders.NotFound`. A class you declare with the name of a built-in
error, such as `ParseError`, hides the built-in one in that module and is a
separate class. Catch `Error`, or a shared parent, to handle both.

Each built-in error class is also a value, like a class you declare. You can
store it, pass it to a function in this or another module, return it, compare
it with `==` and `is`, and use it as a set member or dict key.
`reflect.class("RuntimeError")` returns the same value. Calling a stored
class constructs the error with the same message rules as calling it by name:
one optional message, positionally, as `message:`, or from a list or dict
spread.

```gb
import io;
import reflect;

func build(any cls, string message): any {
    return cls(message);
}

any cls = TimeoutError;
any e = build(cls, "too slow");
io.println(typeof(e));                                # TimeoutError
io.println(e instanceof IOError);                     # true
io.println(cls == reflect.class("TimeoutError"));     # true
io.println(cls(...{"message": "late"}).message);      # late
```

Like a declared class, a class value is not a function: pass it where `any`
is expected rather than `callable`, and wrap it in a function to use it as a
`map` callback.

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
import io;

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
  meaningless. Stack-overflow (exceeding the maximum call depth of 10000
  nested calls, or the lower `--max-depth`) is also a `FatalError`. Every call counts toward the
  limit, including a call in `return` position, a method, constructor or
  `__string` call, a function declared inside another function, a
  callback a builtin makes, a call into another module, and calls made by
  an awaited task or a generator body, which continue the depth of the
  call that started them while that call is running or waiting for them. A
  task that starts another and ends does not add to the depth, so a timer
  that sets itself again can run for ever. In an HTTP server handler, a
  `FatalError` fails that request with status 500 and the server keeps
  running.

A `FatalError` also skips cleanup on its way out: `finally` blocks, `with`
cleanup (`__exit`), deferred calls and the cleanup of generators that an
interrupted `for-in` loop was walking do not run. Destructors still run at
the end of the program:

```gb
import io;

func work(): void {
    defer io.println("never printed");
    try {
        throw FatalError("stop");
    } finally {
        io.println("never printed either");
    }
}

work();   # prints only the uncaught FatalError and its trace
```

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

The condition must be a `bool`, like every other Geblang condition; any
other value raises `TypeError` ("assert condition must be bool, got
int"), not `AssertionError`. When the optional `message` is omitted, the thrown error includes the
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
class chains as well as the built-in error hierarchy. The name is text:
`"NotFound"` matches a class of that name from any module, and
`"users.NotFound"` only the one module `users` declares. Use `instanceof` to test
for a class itself.

`errors.wrap` returns a new error of the same class with the context prefixed
to its message. It keeps the class's ancestry, so `catch` clauses and
`instanceof` match it as they match the original, and an instance of a user
error class is copied with its fields. The wrapped error has no stack trace
until it is thrown.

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

`errors.StackTrace` and `errors.Frame` are types, so they can annotate
variables, parameters, fields and collections
(`errors.StackTrace trace = e.stackTrace();`,
`list<errors.Frame> frames = trace.frames();`).

`errors.StackTrace` methods:

| Method | Returns | Description |
|--------|---------|-------------|
| `frames()` | `list<errors.Frame>` | Structured frame values |
| `length()` | `int` | Number of frames |
| `first()` | `errors.Frame|null` | Innermost frame, or `null` when empty |
| `toList()` | `list<dict>` | Plain dictionaries with `function`, `line`, `module` and `file` |
| `toString()` | `string` | Original formatted stack text |

`errors.Frame` methods:

| Method | Returns | Description |
|--------|---------|-------------|
| `function()` | `string` | Function name, or `<top level>` |
| `line()` | `int` | Source line when available, otherwise `0` |
| `module()` | `string|null` | Module that declares the frame's code, or `null` when unknown |
| `file()` | `string|null` | Source file of the frame's code, or `null` when unknown |
| `toDict()` | `dict` | `{function, line, module, file}` |
| `toString()` | `string` | Human-readable single frame |

Method frames are qualified with their declaring class as `Class.method`
(an inherited method reports the class that declared it, not the subclass
instance). Plain functions report their bare name.

A frame's module is the canonical name of the module that declares its code,
as imported. A frame of the entry script reports the script's `module X;`
name, or `""` when it declares none. Its file is the module's source path as
the runtime resolved it, relative to the working directory when it lies
inside it; a built binary reports paths inside its bundle
(`src/app/views.gb`, `stdlib/...`). The final
`<top level>` frame reports the module whose top-level code is running: the
entry script, or an imported module while its body or `init` block runs. A
frame recovered from formatted text reports `null` for both. An inherited method, a callback and a decorator wrapper report the
module that declares them, not the caller's.

List, set and dict comprehensions and spread literals run in the frame that
contains them: they add no frame of their own, and the enclosing frame reports
the line inside the comprehension. A generator comprehension runs lazily, so
it appears as a `<closure>` frame like any other generator.

A fault inside a generator or async task body lists the body's frames
followed by the frames of the code that resumed it: the `for` loop,
comprehension, `next()` call or `await`, at that line.

The same holds for a dunder the runtime calls for you: `__string` during
interpolation, a cast or printing, `__lt` while sorting, `__index`, `__iter`
and `__next` in a `for` loop, and `__serialize` or `__deserialize` during JSON
conversion. A fault inside one lists the dunder's frame, then the function
whose expression triggered it and every caller above, whether the class is
local, imported, or inherited from an imported class.

An error caught inside an imported module lists the same frames as one caught
in the importing file: the module's frames, then every caller in the importing
code up to its `<top level>` frame at the call line. This holds for
functions, methods, static methods and constructors, called through the module
name, a `from` import, a function value or a callback.

The caller frames are the same wherever the error is caught: inside a
decorated function or method (the body reports the bare name and the outermost
wrapper the decorated name, as when the error propagates), inside a callback
passed to `map`, `filter` or another higher-order method, inside a dunder the
runtime calls for you, or inside an imported parent constructor reached
through `parent()` or a subclass that declares no constructor.

A fault raised by top-level code outside any function carries a single
`<top level>` frame at the faulting line, so `errors.hasStackTrace(e)` is
`true` and `e.stackTrace().toString()` is `  at <top level> (line N)`. Such
an error keeps that trace when it is rethrown later. An error value that was
created but never thrown has no trace.

`geblang test` calls each test method, `setup` and `teardown` from its runner,
so an error caught inside one ends with a `<top level>` frame at the runner's
call line, the same line an uncaught failure in that method reports.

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
A frame whose code lives in an imported module names that module's file
with the line, and a frame of the entry script shows only the line:

```
uncaught ValueError: too big
  at Base.run (lib/util.gb:6)
  at boom (lib/util.gb:15)
  at go (line 6)
  at <top level> (line 15)
```

A module whose top-level code fails while it is imported adds an
`at <module lib.util> (lib/util.gb:N)` frame at the failing line.
When a statement spans several lines, a runtime fault reports the line of
the faulting operator or sub-expression, not the statement's first line:

```
func ratio(any z): any {
    return 1 +
        10 / z;              # a division by zero reports this line
}
```

A multi-line call reports the line of its opening parenthesis, and each
step of a chained call (`.next()` on its own line) reports its own line.
A comprehension's `for` clause reports the clause's line when its source
cannot be iterated or destructured.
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
import io;
import json;

func loadProfile(string path): dict<string, any> {
    try {
        return json.parse(io.readText(path));
    } catch (Error e) {
        throw RuntimeError("could not load profile " + path + ": " + e.message);
    }
}
```
