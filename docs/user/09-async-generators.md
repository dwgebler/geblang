# Async and generators

## Async Functions

Async functions use `async func`. Calling one starts it and returns a `Task`.
The call itself does not block; the program only waits when it reaches `await`
or `task.await()`.

```gb
import io;

async func double(int x): int {
    return x * 2;
}

let task = double(21);
io.println("calculation has started");
io.println(await task);
```

The declared return type describes the awaited value; the call itself is a
`Task` of that type. `Task<int> task = double(21);` is valid, and `geblang check`
rejects `int n = double(21);` (await it instead) and a `Task<string>` for an
`int` result. An async function containing `yield` is a generator, not a task:
calling it returns a `generator` that runs its body lazily as values are taken,
and the body may `await`. This holds for async methods, static methods, enum
methods, function literals and decorated async functions too.

Each task runs independently of the code that started it, in parallel on any
available CPU core; the runtime schedules many tasks over a small pool of
operating-system threads (Go goroutines). A blocking call, such as a file read
or `time.sleep`, pauses only its own task. Server request handlers and
callbacks such as `watch.start` handlers run the same way, so the
[shared-state rules](#sharing-mutable-state-safely) below apply to them too.

Tasks can also be inspected:

```gb
import io;

io.println(task.done());
io.println(task.await());
```

### Async methods

Methods can be async too. Calling one starts it and returns a `Task`, however
the method is reached: on an instance, through `this`, inherited, as a bound
method value, or on a class from another module. A static method is written
`static async func`:

```gb
import async;

class Rates {
    async func refresh(): int {
        return 1;
    }
    static async func fetch(string code): decimal {
        return code == "GBP" ? 1.0 : 1.17;
    }
}

let pending = [Rates.fetch(code) for code in ["GBP", "EUR"]];
let rates = await async.all(pending);
```

Enum methods can be async as well (`async func` inside the enum's method
block); calling one on a variant returns a `Task`.

An async call made inside another async function or method also returns a
`Task`, so fan-out inside async code runs concurrently.

## Async Module

```gb
import async;
import io;

let worker = async.run(func(): int { return 42; });

io.println(async.await(worker));
await async.sleep(100);
```

`async.done(task)` reports completion.

### Combining tasks

`async.all([tasks])` returns a new task that completes when every input task
has completed. The result is a list of values in the original order. If any
input fails, the returned task fails immediately with the first error and the
remaining tasks are cancelled.

```gb
import async;
import io;

let pageA = async.run(func(): string {
    await async.sleep(40);
    return "A";
});
let pageB = async.run(func(): string {
    await async.sleep(60);
    return "B";
});

let pages = await async.all([pageA, pageB]);
io.println(pages[0]);  # "A"
io.println(pages[1]);  # "B"
```

`async.race([tasks])` returns a task that completes with the first finisher's
value. The rest are cancelled.

```gb
import async;
import io;

let fast = async.run(func(): string {
    await async.sleep(20);
    return "fast";
});
let slow = async.run(func(): string {
    await async.sleep(200);
    return "slow";
});

io.println(await async.race([fast, slow]));  # "fast"
```

For fan-out that must complete as a unit (all-or-nothing, with the rest
cancelled on the first failure), see Structured Concurrency below.

### Timeouts

`async.timeout(task, ms)` wraps a task with a deadline. If the task does not
complete within the given milliseconds, the wrapping task fails with a
`TimeoutError` (an `IOError` subclass) and the inner task is cancelled.

```gb
import async;

let slow = async.run(func(): string {
    await async.sleep(500);
    return "never";
});

# Awaiting the timeout wrapper raises TimeoutError when the deadline expires:
let result = await async.timeout(slow, 50);   # TimeoutError after 50ms
```

### Cancellation

A task can be cancelled explicitly with `async.cancel(task)` or `task.cancel()`.
Cancelling completes the task at once with a `CancelledError` ("task
cancelled", a `RuntimeError` subclass), so any pending or later `await` of it
raises that error. Use `task.cancelled` to check the state without awaiting.

Inside the cancelled task, the `await` it is blocked in raises
`CancelledError`, and so does every later `await` it reaches, including an
`await` (or `async.await`) of a plain value that is not a task. The body unwinds
through its `catch`, `finally` and `defer` blocks, so it can release what it
holds. Work that never awaits, such as a long calculation, runs until it
finishes; await something (`await async.sleep(0)`) between steps to give
cancellation a place to stop it. Tasks that the cancelled task started keep
running unless they belong to the same scope (see below).

An `await` in a generator body counts as one in the task that is stepping or
closing the generator at that moment, whichever task started it. When that task
is cancelled, the `CancelledError` unwinds the generator first and then reaches
the code that asked for the value.

Channel `send` and `recv`, a `for` loop over a channel, and `select` are
cancellation points as well; see [Channels](#channels).

`cancel()` does not wait for the task's cleanup, and a program that ends stops
tasks that are still unwinding. When the cleanup matters, have the task report
when it is done:

<!-- doctest:run -->
```gb
import async;
import async.channel as ch;
import io;

let report = ch.Channel<string>(1);
let job = async.run(func(): int {
    try {
        await async.sleep(1000);
        return 1;
    } catch (CancelledError e) {
        report.trySend("stopped: ${e.message}");
        return 0;
    }
});

job.cancel();
io.println(job.cancelled);
io.println(report.recv());
```

Output:

```text
true
stopped: task cancelled
```

`async.all`, `async.race`, `async.timeout` and scopes cancel the tasks they
no longer need, which stops those tasks in the same way: `async.all` cancels
the others as soon as one fails, whatever its position in the list.

## Structured Concurrency (`async.scope`)

`async.run` starts a task and hands you a handle; awaiting it is then your job,
and the task keeps running even if the function that
started it has already returned. That flexibility is useful, but when you fan
work out it leaves three questions open: who waits for all of it, what happens
if one task fails, and what stops a task from outliving the work it was meant
for?

`async.scope(body)` answers all three. It runs `body` with a task group and
guarantees that every task spawned inside is awaited before the scope returns
(nothing leaks past it), and that if the body or any child task throws, the
remaining children are cancelled and the first error is rethrown. The tasks
belong to the block:

Fragment: supply `fetchUser(int id)` from your application. It may return any
user value or throw; `scope` waits for the two calls and propagates failures.

```gb
import async;
import async.scope as ascope;

let users = ascope.scope(func(any group): list<any> {
    let a = group.spawn(func(): any { return fetchUser(1); });
    let b = group.spawn(func(): any { return fetchUser(2); });
    return [async.await(a), async.await(b)];
});
# Both fetches have finished here. If either threw, the other was cancelled
# and the error propagated out of scope() - no half-finished state, nothing
# still running in the background.
```

Because the first failure is rethrown out of `scope()`, you handle it with an
ordinary `try`/`catch` around the call - no per-task error plumbing:

```gb
try {
    let users = ascope.scope(func(any group): list<any> {
        let a = group.spawn(func(): any { return fetchUser(1); });
        let b = group.spawn(func(): any { return fetchUser(2); });
        return [async.await(a), async.await(b)];
    });
    render(users);
} catch (RuntimeError e) {
    # Reached as soon as either fetch fails; the other task has already been
    # cancelled. e carries the first error that occurred.
    io.println("fetch failed: " + e.message);
}
```

`group.spawn(fn)` starts a task (the same `Task` you get from `async.run`) and
`group.cancel()` signals every child. Cancellation is cooperative: a task that
never checks its cancel signal runs to completion.

### Which one do I use?

- Reach for `async.scope` when a set of parallel tasks must finish together as a
  unit and a failure in one should stop the rest: parallel fetches in a request
  handler, concurrent file reads, assembling a batch of results where any single
  failure should abort the others. The scope makes sure they all complete (or all
  stop) before you continue, and that none keep running afterward.
- Reach for plain `async.run` (with `async.await` / `async.all`) for tasks you
  manage individually, or for genuine fire-and-forget background work meant to
  outlive the current call (warming a cache, emitting a metric).

To make the request-handler case concrete: say a page needs the current user,
their recent orders, and some recommendations. In PHP you would fetch the three
one after another, each call blocking, so the handler takes as long as the three
added together. Fetching them in parallel makes the handler as slow as the
single slowest call instead - but you still cannot render the page until all
three have arrived, and if any one fails there is no page to build, so the other
two are wasted work. "Execute as a unit" is exactly that: `async.scope` starts
the three together, hands you every result once they are all in, and cancels the
rest the moment one fails.

Coming from PHP, this is worth pinning down. A handler passed directly to
`http.serve`, `http.listen`, or `net.serve` gets an isolated copy of its
captured state for each request. Router and framework applications instead
share their application graph so services and connection pools persist; shared
mutable values must use `store.Store` or another concurrency-safe handle. PHP
discards the whole process state after every request, but a Geblang server is
long-lived, so a task you spawn keeps running until it
finishes. `async.scope` gives a block of parallel work the tidy "everything is
done when this returns" guarantee: wait for the tasks, stop them all if one
fails, and never let them outlive the scope.

## High-Level Task Helpers (`async.tasks`)

`async.tasks` is a thin layer over the async core for callers who would rather
hand off a function and some data than wire up tasks, channels, and semaphores
by hand. Import it with an alias:

Import syntax only: add these imports to code that uses the listed modules.
This block by itself performs no work.

```gb
import async.tasks as task;
```

- `task.map(items, fn, opts?)` runs `fn` over each item concurrently and returns
  the results in input order. `opts.concurrency` (an int) caps how many run at
  once; omit it for unbounded parallelism. It fails fast: the first error is
  rethrown and the remaining tasks are cancelled.
- `task.forEach(items, fn, opts?)` is `map` for side effects; it returns null.
- `task.retry(fn, opts?)` calls `fn`, retrying on error with exponential
  backoff. `opts`: `attempts` (default 3), `delayMs` (0), `factor` (2.0),
  `maxDelayMs` (0 = uncapped), `jitter` (false), and `retryIf(error): bool` to
  decide whether a given error is retryable.
- `task.settle(tasks)` awaits every task without failing fast, returning one
  dict per task: `{"ok": true, "value": ...}` or `{"ok": false, "error": ...}`.
- `task.any(tasks)` returns the result of the first task, in list order, that
  succeeds, and throws if every task fails.
- `task.parallel(fns)` runs a list or dict of zero-argument callables at once; a
  list returns results in order, a dict returns a result dict with the same keys.

Fragments: provide `list<string> urls`, `int id`, and the application
functions `fetch`, `loadUser` and `loadOrders`. The three calls illustrate
separate task helpers.

```gb
import async.tasks as task;

let bodies = task.map(urls, func(string u): string { return fetch(u); }, {"concurrency": 8});

let user = task.retry(func(): any { return loadUser(id); }, {"attempts": 5, "delayMs": 100});

let data = task.parallel({
    "user": func(): any { return loadUser(1); },
    "orders": func(): any { return loadOrders(1); },
});
```

### Capturing the loop variable

Each pass of a `for-in` loop has its own loop variable, so tasks spawned in the
loop each see their own value:

```gb
import async;

for (i in 1..3) {
    async.run(func(): int { return i; });   # each task sees its own i
}
```

A C-style `for` loop has one counter for the whole loop, so tasks that read it
may see a later value. Copy it into a local in the body instead:

```gb
import async;

for (let i = 1; i <= 3; i += 1) {
    let n = i;
    async.run(func(): int { return n; });   # each task sees its own value
}
```

A comprehension also binds its variable afresh for each item:

```gb
import async;
import io;

let tasks = [async.run(() => n * n) for n in [2, 3, 4]];
io.println(await async.all(tasks));   # [4, 9, 16]
```

The `async.tasks` helpers handle this for you too; the note matters only when
you spawn tasks in a C-style `for` loop by hand.

## Doing Work While A Task Runs

A common mistake is to start a task and immediately await it. That is valid, but
it gives the program no opportunity to do useful work concurrently.

This version blocks straight away:

```gb
let result = await fetchReport();
io.println(result);
```

This version starts the work, continues with local work, then waits only when
the result is actually needed:

```gb
import async;
import io;

async func fetchReport(): string {
    await async.sleep(100);
    return "report ready";
}

let reportTask = fetchReport();

io.println("started report");
io.println("loading local config");
io.println("rendering progress indicator");

let report = await reportTask;
io.println(report);
```

For polling-style workflows, use `async.done`:

```gb
import async;
import io;

async func background(): string {
    await async.sleep(150);
    return "background result";
}

let task = background();

while (!async.done(task)) {
    io.println("tick");
    await async.sleep(25);
}

io.println(async.await(task));
```

The important rule is that a task value is just a value. Store it in a variable,
put it in a list, pass it to another function, or await it later.

```gb
func awaitAll(list<Task<string>> tasks): list<string> {
    list<string> results = [];
    for (task in tasks) {
        results.push(await task);
    }
    return results;
}
```

## Concurrent I/O Shape

Async is most useful around I/O, timers, HTTP calls, sockets, and work that can
run independently. Prefer the async stdlib wrappers for I/O instead of writing
your own `async func` around synchronous calls:

```gb
import async.io as aio;
import io;

let configTask = aio.readText("config/app.json");
let templateTask = aio.readText("templates/page.html");

io.println("both reads have started");

let config = await configTask;
let page = await templateTask;
```

If the second operation depends on the first result, await between them:

```gb
let config = await readConfig();
let template = await readTemplateFor(config);
```

That sequential form is clearer and avoids pretending dependent work is
parallel.

Async modules currently include:

- `async.io`: file and handle reads/writes.
- `async.http`: HTTP client calls.
- `async.net`: TCP/UDP socket operations.
- `async.stream`: JSON, YAML, XML, and CSV streaming parser work.

These APIs return `Task` values: each call starts the I/O in its own task, and
`await` returns the result. See [Async I/O](stdlib/06-async-io.md) for
signatures.

Example socket workflow:

```gb
import async;
import async.net as anet;
import bytes;
import net;
import io;

let listener = await anet.listenTcp("127.0.0.1:0");
let address = net.localAddr(listener);

let server = async.run(func(): string {
    let conn = await anet.accept(listener);
    let message = await anet.read(conn, 4);
    await anet.write(conn, "pong");
    await anet.close(conn);
    return bytes.toString(message);
});

let client = await anet.connectTcp(address);
await anet.write(client, "ping");
io.println(bytes.toString(await anet.read(client, 4)));
io.println(await server);
```

## Error Handling In Tasks

Errors thrown inside an async task are re-raised when the task is awaited:

```gb
import io;

async func loadRequired(string path): string {
    if (!io.exists(path)) {
        throw IOError("missing file: " + path);
    }
    return io.readText(path);
}

let task = loadRequired("settings.json");

try {
    io.println(await task);
} catch (IOError e) {
    io.println("could not load settings: " + e.message);
}
```

Use this pattern to start work early, then handle the failure at the point where
the result becomes necessary.

A `FatalError` inside a task is re-raised the same way, from `await`,
`task.await()`, `async.all`, `async.race` or a helper such as `tasks.map`, and
no `catch` intercepts it. The program ends with a single report whose trace
runs from the task's frames to the line that awaited it.

`sys.exit` inside an async function, or in anything it calls, does not end the
program. It fails the task with a `RuntimeError` whose message is
`async function attempted to exit with code N`, raised where the task is
awaited like any other task error. A task that is never awaited drops it. To
end the program from async work, return a status and call `sys.exit` from the
synchronous code that awaits it. A generator body is not a task: `sys.exit`
there ends the program as usual.

## Generators

Generator functions use `yield` and return lazy `generator` values:

```gb
import io;

func numbers(): generator<int> {
    yield 1;
    yield 2;
    yield 3;
}

for (n in numbers()) {
    io.println(n);
}
```

For a one-line transform of a source, a generator comprehension such as
`(x * 2 for x in xs if x > 0)` builds the same kind of value (see
[Control flow](04-control-flow.md)).

The element type in `generator<T>` (or `iterable<T>`) is checked for every
value the generator yields, just as a return type is checked for the value a
function returns. Yielding a value of the wrong type raises a `TypeError` at
the point the value is produced; values yielded before it have already been
delivered. `geblang check` reports the mismatch when it can see it statically.
An `int` literal widens to `float` or `decimal`, and `generator<any>` or a bare
`generator` leaves yields unchecked:

```gb
import io;

func words(list raw): generator<string> {
    for (x in raw) {
        yield x;
    }
}

for (w in words(["a", 1])) {   # prints a, then raises
    io.println(w);             # TypeError: words expects string yield, got int
}
```

When the element type mentions a type parameter, the message shows the
declared type followed by its binding: a `func each<T>(list raw):
generator<T>` called as `each<string>([1])` raises
`each expects T (string) yield, got int`.

A bare `return;` ends a generator early; `finally` blocks and `with` cleanup
still run. A generator cannot return a value, because the consumer never
sees it, so `geblang check` rejects `return value;` inside one:

```gb
func upTo(int limit): generator<int> {
    for (n in [1, 2, 3, 4]) {
        if (n > limit) {
            return;
        }
        yield n;
    }
}
```

Any function whose body contains `yield` is a generator, including a `yield`
inside `if`, loops, `try`, `match`, `with` or `select`.

Function literals can be generators:

```gb
let upTo = func(int max): generator<int> {
    for (let int i = 1; i <= max; i++) {
        yield i;
    }
};
```

### Manual stepping

Generators can be stepped by hand instead of (or mixed with) `for-in`.
`next()` advances and returns the next value, or `null` once
the generator is exhausted; `done()` reports exhaustion without
consuming a value (it peeks ahead, and the peeked value is returned by
the following `next()`); `close()` ends iteration early and releases
the producer:

```gb
let g = numbers();
while (!g.done()) {
    io.println(g.next());
}

let h = upTo(10);
let first = h.next();     # take one by hand...
for (n in h) {            # ...then hand the rest to for-in
    io.println(n);
}
h.close();
```

For generators of nullable elements, prefer `done()` over checking
`next()` for `null`.

## Iterable Parameters

Use `iterable<T>` when an API accepts anything a `for-in` loop can walk:
generators, lists, sets, ranges, dicts, strings, streams, and classes that
implement the iterator protocol:

```gb
func sum(iterable<int> values): int {
    int total = 0;
    for (n in values) {
        total += n;
    }
    return total;
}

sum([1, 2, 3]);        # 6
sum(1..4);             # 10
sum(numbers());        # 6
```

For an eager collection, every element is checked against `T` at the call,
as for a `list<T>` parameter: a list of strings passed as `iterable<int>` is
a `TypeError`, and `geblang check` reports it when it can see the types. A
range satisfies `iterable<int>`, a string `iterable<string>`, and a dict
yields `[key, value]` pairs. Generators and user-defined iterables are lazy,
so their values are checked as they are produced, if at all; `generator<T>`
accepts only generators.

`v instanceof iterable`, a `case iterable it` match pattern and `v as
iterable` accept exactly the values an `iterable` parameter accepts, so a
check on an `any` value narrows it for a `for-in` loop:

```gb
func count(any v): int {
    int n = 0;
    if (v instanceof iterable) {
        for (x in v) {
            n += 1;
        }
    }
    return n;
}

count([1, 2, 3]);      # 3
count(7);              # 0
```

`instanceof iterable<T>` also checks the elements of an eager collection
against `T`; a generator or user-defined iterable is not walked.

Generators are lazy. Breaking out of a `for-in` loop closes the producer so
unbounded streams do not continue running.

A generator body reads module variables as they are when each value is
requested, like an ordinary function call, and an assignment it makes is
visible to the consumer as soon as the value it yields next arrives:

```gb
import io;

int limit = 1;

func window(): generator<int> {
    yield limit;
    yield limit;
}

let w = window();
limit = 5;
io.println(w.next());   # 5
limit = 6;
io.println(w.next());   # 6
```

```gb
import io;

func lines(list<string> paths): generator<string> {
    for (path in paths) {
        for (line in io.readText(path).split("\n")) {
            yield line;
        }
    }
}

for (line in lines(["a.log", "b.log"])) {
    if (line.contains("ERROR")) {
        io.println(line);
        break;
    }
}
```

A generator body only runs while its consumer is waiting for a value, so its
output never interleaves with the consumer's. Its `finally` blocks, `with`
cleanup and deferred calls run before the consumer continues: when the
consumer asks for the value after the last one, and when the generator is
closed. A `for-in` loop closes its generator when it is left early by
`break`, `return`, a thrown error or `sys.exit`, and `close()` does the same.
A `catch` in the generator does not see the close. A generator that is
neither finished nor closed never runs its cleanup; once nothing refers to it,
its memory is reclaimed without running any more of its body. A generator that
its own body can reach, such as one kept in a field of the object whose method
it is, holds on to itself: call `close()` when you stop before its end:

```gb
import io;

func numbered(): generator<int> {
    defer io.println("cleanup");
    yield 1;
    yield 2;
}

for (n in numbered()) {
    io.println(n);
    break;
}
io.println("after");
# prints 1, then cleanup, then after
```

The generator's cleanup behaves like a `finally` block at the point where the
generator is closed. If it throws, the error is raised by the `close()` call,
or where the `for-in` loop is left; it replaces a pending error, `return` or
`sys.exit` and a surrounding `try` can catch it. If it calls `sys.exit`, the
program exits with that code. A `FatalError` leaving the loop closes nothing.

A generator closed while it is running a step, by a function it calls or by
another task, ends at its next `yield`. Its cleanup finishes before that step
returns, and an error from the cleanup is raised where the step was made.

```gb
import io;

func guarded(): generator<int> {
    try {
        yield 1;
    } finally {
        throw IOError("flush failed");
    }
}

try {
    for (n in guarded()) {
        break;
    }
} catch (IOError e) {
    io.println(e.message);   # flush failed
}
```

Generators and async solve different problems. Generators avoid building a full
collection before iteration. Async tasks allow other work to continue while a
result is pending. For a large remote dataset, an API should usually combine
both ideas: fetch or read chunks asynchronously, then yield records lazily.

## Channels

Typed message-passing between tasks. `import async.channel`
exposes the `Channel<T>` class.

```gb
import async;
import async.channel as ch;
import io;

let c = ch.Channel<int>(0);   # 0 = unbuffered handoff
async.run(func(): void {
    for (let int i = 0; i < 5; i++) {
        c.send(i);
    }
    c.close();
});
for (v in c) {
    io.println(v);
}
```

Constructor: `Channel<T>(buffer = 0)`. With `buffer = 0` send blocks
until a receiver is ready (synchronous handoff); a positive buffer
lets up to that many values sit pending before sends block.

| Method | Returns | Description |
|--------|---------|-------------|
| `send(value)` | `void` | Sends value; blocks if the buffer is full. Throws on send-after-close. |
| `recv()` | `?T` | Receives the next value; blocks until one is available. Returns `null` once the channel is closed and drained. |
| `trySend(value)` | `bool` | Non-blocking send. Returns `true` if completed, `false` if it would have blocked. Throws on send-after-close. |
| `tryRecv()` | `?T` | Non-blocking receive. Returns the next value or `null` if none is immediately available. Pair with `isClosed()` to distinguish "no value pending" from "closed and drained". |
| `close()` | `void` | Halts further sends and lets recvs drain to the end. Double-close throws. |
| `isClosed()` | `bool` | Reports closed state. Cheap atomic load. |

Channels implement the iterator protocol, so `for (x in channel)`
blocks on each recv and exits when the channel is closed and
drained. This is the idiomatic consumer pattern:

```gb
for (msg in incoming) {
    handle(msg);
}
```

### Cancellation and channels

`send`, `recv`, a `for` loop over a channel and `select` (with or without
`default`) are cancellation points. A task blocked in one of them raises
`CancelledError` when it is cancelled. A task that has already been cancelled
raises `CancelledError` before it sends or receives anything, even when the
operation could complete at once.

Cancellation always wins over a value: a cancelled task never takes a value
from a channel and never hands one over, so no value is lost. If the task is
cancelled before another task sends, the value stays in the channel for the
next receiver. Cancellation is also checked before a closed channel, so in a
cancelled task `recv()` on a closed channel raises `CancelledError` rather than
returning `null`, and `send()` raises `CancelledError` rather than the
send-after-close error.

Cancelling a task has no effect on the other tasks that use a channel. Their
messages still arrive in the order they were sent, and `close()` still lets
receivers take every message sent before it.

`trySend` and `tryRecv` never raise `CancelledError`. Cleanup code in a
cancelled task, such as a `catch (CancelledError e)` block that reports back,
can still use `trySend` on a buffered channel:

```gb
import async;
import async.channel as ch;
import io;

let jobs = ch.Channel<int>(0);
let report = ch.Channel<string>(1);
let worker = async.run(func(): void {
    try {
        for (job in jobs) {
            io.println("job ${job}");
        }
    } catch (CancelledError e) {
        report.trySend("worker stopped");
    }
});
worker.cancel();
io.println(report.recv());   # worker stopped
```

A `send` that is blocked when its channel is closed still delivers its value
to a later receiver; `close()` does not wait for it. A blocked `select` send
case raises the send-after-close error instead.

### Typical patterns

**Producer / consumer**: producer task closes the channel when
done; consumer's `for-in` exits naturally.

**Fan-in to one consumer**: many producers share one channel;
close it from a coordinator once a WaitGroup observes the
producers are done.

Fragment: implement `produceInto(c)` and `consume(v)` for your application.
Each producer must finish sending before returning; use `finally` to mark it
done if it can throw.

```gb
import async;
import async.channel as ch;
import async.sync as sync;

let c = ch.Channel<int>(16);
let wg = sync.WaitGroup();
for (let int p = 0; p < 5; p++) {
    wg.add(1);
    async.run(func(): void {
        produceInto(c);
        wg.done();
    });
}
async.run(func(): void {
    wg.wait();
    c.close();
});

for (v in c) {
    consume(v);
}
```

**Non-blocking poll**: use `tryRecv()` when you want to check for
work without blocking. Pair with `isClosed()` to decide whether to
keep polling.

### Sending null on a channel

`recv()` returns `null` once a channel is closed and empty. If you send
real `null` values, consumers cannot distinguish them from the
end-of-channel signal. Either avoid sending null or wrap your
values in a small dict / class.

### `select` statement

`select` waits on multiple channel operations at once and runs
the case whose op becomes ready first. Cases are recv-with-
binding, recv-discard, send, plus an optional `default`.

```gb
select {
    case let v = c1.recv(): {
        handleC1(v);
    }
    case let s = c2.recv(): {
        handleC2(s);
    }
    case c3.send(payload): {
        sentToC3();
    }
    default: {
        nothingReady();
    }
}
```

The case head must be `c.recv()` (with or without a `let` binding)
or `c.send(value)`. The binding is scoped to the case body and
holds the received value (or `null` if the channel was
closed-drained at the moment of dispatch).

`default` makes the select opportunistic: if no other case can
fire immediately, the default body runs. Without `default`,
select blocks until at least one case is ready.

When several cases are simultaneously ready, the chosen one is
pseudo-random (Go's `reflect.Select` semantics) so producers and
consumers cannot starve each other through ordering.

## Synchronisation Primitives

Tasks spawned via `async.run` run in parallel, so when multiple tasks
coordinate over shared state the standard synchronisation primitives apply:
locks, wait groups and atomic values. They live in two sub-modules,
`async.sync` and `async.atomic`.

### `async.sync`: locks, semaphores, wait groups

```gb
import async.sync as sync;

let m = sync.Mutex();
m.lock();
try {
    # protected section
} finally {
    m.unlock();
}
```

| Class | Methods | Description |
|-------|---------|-------------|
| `Mutex` | `lock`, `unlock`, `tryLock` | Mutual-exclusion lock. `tryLock()` returns `false` instead of blocking when the lock is held. |
| `RWMutex` | `lock`, `unlock`, `tryLock`, `rLock`, `rUnlock`, `tryRLock` | Reader-writer lock. Many readers may coexist; writers are exclusive. |
| `Semaphore` | `acquire`, `release`, `tryAcquire` | Counted concurrency guard. Constructor: `Semaphore(permits)`; permits must be at least 1. |
| `WaitGroup` | `add(delta)`, `done`, `wait` | Counter for "this many tasks are running"; `wait()` blocks until the counter hits zero. |

`lock`, `rLock`, `acquire` and `wait` are cancellation points. In a task that
has been cancelled they raise `CancelledError` without taking the lock or
permit, even when one is free, and a task cancelled while it waits stops
waiting. The `try` variants never raise `CancelledError`.

### `async.atomic`: lock-free cells

```gb
import async.atomic as atomic;

let counter = atomic.AtomicInt(0);
counter.add(1);
if (counter.compareAndSwap(1, 42)) {
    /* succeeded */
}
```

| Class | Methods | Description |
|-------|---------|-------------|
| `AtomicInt` | `load`, `store(v)`, `add(delta)`, `compareAndSwap(old, new)` | Sequentially consistent int64. `add` returns the new value; `delta` may be negative. |
| `AtomicBool` | `load`, `store(v)`, `compareAndSwap(old, new)` | Sequentially consistent bool. Common for one-shot flags. |

### Typical patterns

**Counting completed tasks**:

<!-- doctest:run -->
```gb
import async;
import async.atomic as atomic;
import async.sync as sync;
import io;

let total = atomic.AtomicInt(0);

func doWork(int item): void {
    total.add(item);
}

let wg = sync.WaitGroup();
for (int i = 1; i <= 10; i++) {
    let item = i;   # a fresh binding for each task
    wg.add(1);
    async.run(func(): void {
        try {
            doWork(item);
        } finally {
            wg.done();
        }
    });
}
wg.wait();
io.println(total.load());
```

```text
55
```

**Bounded concurrency**:

Fragment: supply `urls` and `fetch(string url)`. Keep the returned tasks and
await them before leaving the owning operation, or put this loop inside a task
scope.

```gb
import async;
import async.sync as sync;

let throttle = sync.Semaphore(10);   # at most 10 in flight
for (url in urls) {
    let target = url;   # a fresh binding for each task
    async.run(func(): void {
        throttle.acquire();
        try {
            fetch(target);
        } finally {
            throttle.release();
        }
    });
}
```

**Lock-free counter**:

```gb
import async.atomic as atomic;
import io;
let hits = atomic.AtomicInt(0);
# in many tasks:
hits.add(1);
# later:
io.println(hits.load());
```

### Sharing mutable state safely

Because tasks run in parallel, two tasks (or a task and the main
flow) that touch the **same mutable value** at the same time race, as in any
threaded language. While tasks run, each single operation on a list, dict or
set (a read, write, removal or iteration) and each instance field read or write
is safe, but a sequence of them is not atomic: concurrent `c.n = c.n + 1`
updates can be lost, and an index read after a `length()` check can find the
list shorter. For lists this covers indexing, `for` loops, the list methods,
`in`, slicing, spreading, comparison, string conversion and the `json`, `yaml`,
`toml`, `csv`, `xml` and `msgpack` encoders; hold a lock around any other
library call that reads a list another task may be changing.

```gb
# WRONG: many tasks mutating one shared object with no synchronisation.
import async;

class Counter {
    int n = 0;

    func bump(): void {
        this.n = this.n + 1;
    }
}

let c = Counter();
for (let int i = 0; i < 100; i++) {
    async.run(func(): void {   # data race on c.n
        c.bump();
    });
}
```

Class static fields are the exception: each read and each write of a static
is safe from concurrent tasks (the static binding itself; a list or object held
in a static follows the rules above). A read-modify-write such as
`Counter.made = Counter.made + 1`, `Counter.made += 1` or `Counter.made++` is
still two separate steps, so concurrent updates can be lost; guard it with a
lock or use an atomic when the count must be exact.

**Variables** follow one rule from the moment the program starts its first
task, or a server with a [shared handler](11-web-development.md#isolated-and-shared-handlers).
Every module variable, and every local variable that a task's closure
captures, is one variable shared by all the code that can reach it:

- An assignment is seen at once by the program, by every task and by every call
  running in that module, and the latest assignment wins.
- What a task assigned counts even if the task fails, is cancelled or never
  finishes.
- A task can use a module variable declared after the task started, once the
  declaration has run.

```gb
import async;
import async.channel as ch;
import io;

string status = "waiting";
let started = ch.Channel<int>(0);
let resume = ch.Channel<int>(0);

let worker = async.run(func(): string {
    status = "working";
    started.send(1);
    resume.recv();
    return status;
});
started.recv();
io.println(status);          # the task is still running
status = "stop";
resume.send(1);
io.println(await worker);
```

Output:

```text
working
stop
```

Each read and each assignment is safe, also when the value changes type.
`n = n + 1`, `n += 1` and `n++` read and then assign, so two tasks doing this at
once can lose an update: count with an atomic or under a lock. The rule is about
the variable; a list, dict or object it holds follows the rules above. To give a
task a value of its own, pass it as an argument or copy it to a local variable
inside the task.

An [isolated request](11-web-development.md#isolated-and-shared-handlers) has its
own copies of the module variables. The tasks it starts share those copies, never
the program's variables or another request's.

Make shared access explicit with the tools above:

- **A lock** around the critical section:

  Fragment: reuse the `Counter` instance `c` from the preceding example.
  Every task accessing that counter must use this same mutex.

  ```gb
  import async.sync as sync;
  import async;
  let m = sync.Mutex();
  async.run(func(): void {
      m.lock();
      try {
          c.bump();
      } finally {
          m.unlock();
      }
  });
  ```

- **An atomic** cell for a single counter or flag (`atomic.AtomicInt`).
- **A channel** to hand values to one owning task instead of sharing the
  object (`async.channel`).
- **A `store.Store`** for shared mutable key-value state. It is a thread-safe
  map that serialises every access and deep-copies values in and out, with
  atomic `incr`, `getOrSet`, `compareAndSet`, and `update(key, fn)`. Reach for
  it instead of guarding a plain dict by hand:

  ```gb
  import store;
  import async;
  let s = store.Store();
  async.run(func(): void {   # atomic, no lost updates
      s.incr("done");
  });
  ```

The concurrency primitives themselves - `async.channel`, `async.sync`,
and `async.atomic` - are safe to share across tasks; that is their
purpose. The rule applies to ordinary objects you create.

If a task only needs its own copy, pass the data in as an argument rather
than closing over a shared variable, so each task works on independent
state.

The same rule covers whole-object operations: serialising
(`json.stringify(obj)`), reflecting over, or otherwise reading all of an
object's fields while another task mutates it is a read-while-write race.
Take the lock (or hand the object to a single owning task) around those
reads too, not just around individual field writes.

### Patterns for shared lists and objects

Three shapes cover most shared state. In each, every task that touches the
shared value goes through the same lock or the same owning task.

**Keep the list behind a lock, and hand out copies.** Wrap the list in a class
whose methods take a `sync.Mutex`, and give callers a copy taken under the
lock. Pass that copy, never the shared list, to a library call such as a
database insert, a file write or an HTTP request; it then cannot change while
the call reads it:

<!-- doctest:run -->
```gb
import async;
import async.sync as sync;
import io;

class EventLog {
    list<string> events = [];
    sync.Mutex guard;

    func EventLog() {
        this.guard = sync.Mutex();
    }

    func add(string event): void {
        this.guard.lock();
        try {
            this.events.push(event);
        } finally {
            this.guard.unlock();
        }
    }

    # Copy the pending events and empty the log in one locked step.
    func drain(): list<string> {
        this.guard.lock();
        try {
            let batch = this.events.copy();
            this.events.clear();
            return batch;
        } finally {
            this.guard.unlock();
        }
    }
}

let auditLog = EventLog();
list<Task<int>> writers = [];
for (int i = 0; i < 4; i++) {
    let id = i;   # a fresh binding for each task
    writers.push(async.run(func(): int {
        for (int j = 0; j < 25; j++) {
            auditLog.add("writer ${id} event ${j}");
        }
        return 25;
    }));
}
for (task in writers) {
    async.await(task);
}

let batch = auditLog.drain();
io.println(batch.length());
io.println(auditLog.drain().length());
```

```text
100
0
```

**Make a check-then-change one step.** A `contains` followed by a `push` is two
operations, so two tasks can both pass the check. Hold the lock across both:

<!-- doctest:run -->
```gb
import async;
import async.sync as sync;
import io;

class TagSet {
    list<string> tags = [];
    sync.Mutex guard;

    func TagSet() {
        this.guard = sync.Mutex();
    }

    # The check and the push must happen as one step, or two tasks can both add.
    func addOnce(string tag): bool {
        this.guard.lock();
        try {
            if (this.tags.contains(tag)) {
                return false;
            }
            this.tags.push(tag);
            return true;
        } finally {
            this.guard.unlock();
        }
    }
}

let seen = TagSet();
list<Task<int>> tasks = [];
for (int i = 0; i < 8; i++) {
    tasks.push(async.run(func(): int {
        int added = 0;
        for (tag in ["red", "green", "blue"]) {
            if (seen.addOnce(tag)) {
                added = added + 1;
            }
        }
        return added;
    }));
}
int total = 0;
for (task in tasks) {
    total = total + async.await(task);
}
io.println(total);
io.println(seen.tags.sorted());
```

```text
3
["blue", "green", "red"]
```

**Give the list one owner.** Instead of sharing the list, let one task own it
and have the others send it values through a channel. Only the owner reads or
changes the list, so it needs no lock; the result comes back when the owner's
task finishes:

<!-- doctest:run -->
```gb
import async;
import async.channel as ch;
import io;

let inbox = ch.Channel<string>(16);

# Only this task touches `received`, so it needs no lock.
let owner = async.run(func(): list<string> {
    list<string> received = [];
    for (message in inbox) {
        received.push(message);
    }
    return received;
});

list<Task<int>> senders = [];
for (int i = 0; i < 3; i++) {
    let id = i;
    senders.push(async.run(func(): int {
        for (int j = 0; j < 10; j++) {
            inbox.send("sender ${id} message ${j}");
        }
        return 10;
    }));
}
for (task in senders) {
    async.await(task);
}
inbox.close();

let all = async.await(owner);
io.println(all.length());
```

```text
30
```

For counters and flags, use `atomic.AtomicInt` / `atomic.AtomicBool`; for
shared key-value state, use a `store.Store`. Both are shown above.

### Waiting without cancellation

`async.waitAny(tasks, timeoutMs)` blocks until a task completes and returns its
zero-based index, or -1 after a nonnegative millisecond timeout. A zero timeout
checks immediately. At most 65535 tasks are accepted. An empty list waits only for the timeout. It neither cancels
siblings nor consumes results: the owner must still await every task and handle
its failure. This supports supervisors that wake on completion while retaining
independent heartbeat or shutdown deadlines.
