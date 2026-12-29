# Async

This page lists what the `async` modules offer. If tasks are new to you, read
[Tasks and async](../09-async-generators.md) first; it explains the ideas from the
beginning. In short: calling an `async func` starts it at once and returns a
`Task<T>`, `await` gives you its result, and `async.run` turns an ordinary function
into a task. Tasks run in parallel.

| You want to | Use |
|---|---|
| Start work and collect it later | [Starting tasks](#starting-tasks) |
| Wait for several tasks | [Combining tasks](#combining-tasks) |
| Set a time limit, or stop a task | [Timeouts](#timeouts), [Cancellation](#cancellation) |
| Run something later, or again and again | [Timer, Ticker, Interval](#scheduling-timer-ticker-interval) |
| Limit how often something happens | [`async.rate`](#asyncrate) |
| Wait until calls stop coming | [Debounced task results](#debounced-task-results) |
| Start tasks that succeed or fail together | [`async.scope`](#structured-concurrency-asyncscope) |
| Process a list a few items at a time | [`async.tasks`](#high-level-task-combinators-asynctasks) |
| Read files or call services | [Async I/O submodules](#async-io-submodules) |
| Share data between tasks | [`store.Store`](#sharing-state-safely-storestore), [locks, atomics and channels](#concurrency-primitives) |

## Starting tasks

```gb
import async;

async func fetchUser(int id): dict {
    await async.sleep(10);   # simulate I/O
    return {"id": id, "name": "Alice"};
}

let task = fetchUser(1);       # starts immediately; returns Task<dict>
let user = await task;         # wait for result
```

`async.run(callable)` wraps any callable as a task:

```gb
let task = async.run(func(): string { return "done"; });
let result = await task;
```

`async.call(fn, ...args)` calls a function and returns its final value. An
`async` function's body then runs in the calling task instead of a new one, so
anything tied to the current task, such as `sys.goroutineId()` or a
`profiler.beginCapture`, still applies inside it. A plain function is called
as usual, and a task it returns is waited for. An object with an `__invoke`
method works too. Tasks the function starts itself are separate as always.

```gb
async func load(int id, bool fresh = false): string {
    await async.sleep(10);
    return "user ${id} ${fresh}";
}

let a = async.call(load, 1);                 # "user 1 false"
let b = async.call(load, 2, fresh: true);    # "user 2 true"
let c = async.call(load, ...{"id": 3});      # "user 3 false"
```

Use it in code that receives a function and must stay in its own task while
running it. To start work that runs alongside yours, call the `async` function
directly or use `async.run`.

Built-ins that run a function for you, such as `http.listen` with a handler or
`web.get` with a route, accept an `async` function as well. They wait for its
task and use the result; see
[Async functions as callbacks](#async-functions-as-callbacks).

## Concurrency: start first, await later

The whole point of tasks is to overlap work. Do not immediately `await` every
task:

```gb
import async.io as aio;   # task-returning file I/O (see "Async I/O submodules")

# Good - both I/O operations run in parallel
let configTask = aio.readText("config/app.json");
let pageTask   = aio.readText("templates/page.html");

let config = await configTask;
let page   = await pageTask;

# Bad - sequential despite async
let slowConfig = await aio.readText("config/app.json");
let slowPage   = await aio.readText("templates/page.html");
```

## Checking task status

```gb
let done = async.done(task);   # bool - true if the task has finished
```

Use `async.done` to poll rather than block, for example in a progress loop
with `sys.sleep`.

## Combining tasks

`async.all([tasks])` waits for every input task to complete and returns the
results as an ordered list. If any task fails, the rest are cancelled and the
first error is re-thrown when the result is awaited.

```gb
let pages = await async.all([fetchPage(1), fetchPage(2), fetchPage(3)]);
io.println("got " + (pages.length() as string) + " pages");
```

`async.race([tasks])` returns the value of the first task to finish. The
remaining tasks are cancelled.

```gb
let winner = await async.race([primary(), backup()]);
```

## Timeouts

`async.timeout(task, ms)` wraps a task with a millisecond deadline. If the
inner task does not complete in time it is cancelled and the wrapper task
re-throws a `TimeoutError` ("async.timeout: task did not complete within Nms"),
an `IOError` subclass, when the wrapper is awaited. The error propagates out of the script unless
caught further up.

```gb
let response = await async.timeout(ahttp.get(url), 2000);
```

## Cancellation

A task can be cancelled with `async.cancel(task)` or `task.cancel()`. After
cancellation, `task.cancelled` is `true` and awaiting the task raises
`CancelledError` ("task cancelled", a `RuntimeError` subclass). Inside the
task, the `await` it is blocked in, and any later one, raises the same error,
so its `catch`, `finally` and `defer` blocks run. Code that never awaits runs
to completion; await between steps of long work so cancellation can stop it.
See [Cancellation](../09-async-generators.md#cancellation).

```gb
let job = async.run(func(): int {
    await async.sleep(1000);
    return 1;
});

job.cancel();
io.println(job.cancelled);    # true
```

## Sleeping

```gb
await async.sleep(1000);          # pause for 1 second inside an async func
async.sleep(500);                 # returns a Task<null>; await it to pause
```

`async.sleep` is non-blocking. It pauses only the current task for the given
number of milliseconds; other tasks keep running.

## Scheduling: Timer, Ticker, Interval

For callback-style scheduling (fire-once or repeating), import
`time.scheduler`. The classes wrap async tasks with cancellation:

Scheduling fragment: provide `func refreshConfig(): void` from your
application. Observe the timer with `await t.wait()`; call `t.cancel()` first
if it should not fire, and handle `CancelledError` from that wait. For the
repeating handles, call `stop()` and then await
`wait()` so shutdown observes completion and callback failures.

```gb
import time.scheduler as sched;
import io;

# Fire once after 500ms; cancellable.
let t = sched.Timer(500, func(): void {
    io.println("done");
});

# Fire every 1s until stopped.
let ticker = sched.Ticker(1000, func(): void {
    io.println("tick");
});
# ...
ticker.stop();

# Run the callback immediately, then every interval.
let poll = sched.Interval(60000, refreshConfig);
poll.stop();
```

`sched.setTimeout(ms, fn)` and `sched.setInterval(ms, fn)` are aliases that
match JavaScript naming for callers more familiar with that vocabulary.

| Method | Type | Description |
|--------|------|-------------|
| `Timer.cancel()` | void | Prevents the callback from firing if it has not yet run. |
| `Timer.didFire()` | bool | True after the callback runs; false if cancelled in time. |
| `Timer.wait()` | Task | Resolves once the timer fires or is cancelled. |
| `Ticker.stop()` | void | Halts further ticks; an in-flight tick still completes. |
| `Ticker.ticks()` | int | How many times the callback has run so far. |
| `Ticker.wait()` | Task | Resolves once the ticker is stopped. |

## Error handling in tasks

If a task throws, `await` re-throws the same error:

```gb
try {
    let result = await riskyTask;
} catch (Error e) {
    io.println("task failed: " + e.message);
}
```

## Async functions as callbacks

A server handler, `web` route or middleware, stream or WebSocket callback,
socket server, signal or watch callback, job or message handler, and a tool
for `llm` or `mcp` can be an `async` function or method:

```gb
import async;
import http;
import io;

async func handle(http.Request request): http.Response {
    await async.sleep(5);
    return http.response("hello from " + request.path);
}

let server = http.listen("127.0.0.1:0", handle);
io.println(http.get("http://" + http.serverAddr(server) + "/tea").text());
http.close(server);
```

```text
hello from /tea
```

The caller waits for the task before it goes on: the response is sent, the
stream closed or the message acknowledged only when the task has finished. If
the task fails, it is as if the function had thrown. A plain function that
returns a task is treated the same way, and so is a task that returns another
task. To give your own callback parameters this behaviour, wrap the call,
`tasks.resolve(callback(value))`, or use `async.call(callback, value)` to run
an `async` callback in your own task.

Functions passed to collection methods such as `list.map` are different: they
give back exactly what your function returns, so mapping with an `async`
function yields a list of tasks. Use
[`async.tasks.map`](#high-level-task-combinators-asynctasks) to get the
results.

## Structured concurrency: `async.scope`

Import the `async.scope` module (aliased below as `ascope`) and call
`ascope.scope(body)`. It runs `body` with a fresh `TaskGroup` and
guarantees that every child task spawned inside the body is awaited
before the call returns. If the body throws, or any child task
throws, the remaining children are cancelled and the first error is
rethrown after the drain completes. Cancellation is cooperative: a
cancelled task stops at its next `await` (or other cancellable wait),
while code that never waits runs on until it does.

Fragment: supply `func fetchUser(int id): dict<string, any>` from your
application. Both fetches belong to the scope and finish before it returns.

```gb
import async;
import async.scope as ascope;

let users = ascope.scope(func(any group): list<dict<string, any>> {
    let a = group.spawn(func(): dict<string, any> { return fetchUser(1); });
    let b = group.spawn(func(): dict<string, any> { return fetchUser(2); });
    return [async.await(a), async.await(b)];
});
```

The group exposes two methods directly:

- `group.spawn(callable fn)` - starts `fn` as a new task and returns
  the `Task` value. Throws if the group has already been cancelled.
- `group.cancel()` - flags the group cancelled and signals every
  in-flight child.

Spawned tasks are no different from those returned by `async.run` - use
`async.await(task)` to read their result and `async.done(task)` to
poll. The benefit of running them under a group is the
scope-bounded lifetime: nothing leaks past `async.scope` returning.

Use `async.scope` when fan-out work must complete together: parallel
fetches in a request handler, concurrent file reads, building a batch
of results where any single failure should cancel the rest. For
fire-and-forget background tasks, stick to `async.run`.

## Async I/O submodules

The `async.io`, `async.http`, `async.net`, and `async.stream` source modules
wrap the corresponding native modules so every call returns a task. This
allows them to be started concurrently and awaited later.

See [Async I/O](06-async-io.md) for complete signatures, awaited result
values, and runnable examples.

### `async.io`

[File and directory operations](06-async-io.md#asyncio).

### `async.http`

[HTTP requests and response parsing](06-async-io.md#asynchttp).

### `async.net`

[TCP/UDP socket operations](06-async-io.md#asyncnet), including the
`writeTo(conn, data, address)` argument order.

### `async.stream`

[Streaming parser tasks and readers](06-async-io.md#asyncstream).

### `async.rate`

Rate-limit and debounce wrappers for callable values:

```gb
import async.rate as rate;
import io;

let emit = rate.throttle(func(string m): void {
    io.println(m);
}, 200);
emit("a");
emit("b");
emit("c");               # calls inside the 200ms window reuse the last result
```

| Function | Returns | Description |
|----------|---------|-------------|
| `rate.throttle(fn, ms)` | `func` | Calls `fn` at most once per `ms` ms; returns the cached last result for calls inside the window. |
| `rate.debounce(fn, ms)` | `func` | Each wrapper call returns a `Task<any>`. After `ms` milliseconds, the current call invokes `fn` and resolves to its return value; a superseded pending call resolves to `null`. |

#### Debounced task results

Keep and await the task returned by a debounced call to observe the callback's
result or failure. Awaiting the call that runs gives the value returned by
`fn`; a `void` callback gives `null`. A callback can also return `null`
explicitly, so a null result alone does not identify a superseded call.

Superseding a pending call skips its callback, but its task still waits for
its delay before resolving to `null`. It does not cancel a callback that has
already started. Calls made after an earlier task has completed can each run
and return their own results:

<!-- doctest:run -->
```gb
import async;
import async.rate as rate;
import io;

let normalize = rate.debounce(func(string text): string { return text.trim().upper(); }, 25);

let pending = normalize(" hello ");
io.println(async.await(pending));
io.println(async.await(normalize(" world ")));

let notify = rate.debounce(func(): void {}, 0);
io.println(async.await(notify()));

let fail = rate.debounce(func(): void {
    throw ValueError("callback failed");
}, 0);
try {
    async.await(fail());
} catch (Error error) {
    io.println(error.message);
}
```

```text
HELLO
WORLD
null
callback failed
```

## High-level task combinators: `async.tasks`

The `async.tasks` source module bundles common fan-out patterns so you
don't have to wire up the task plumbing by hand. Pair it with the
language-level `async` chapter (chapter 09), which covers `async func`,
`await`, and `Task<T>` in depth.

```gb
import async;
import async.tasks as tasks;
```

| Function | Description |
|----------|-------------|
| `tasks.map(items, fn, opts?)` | Run `fn` over each item concurrently; results in input order. `opts.concurrency` caps parallelism (0 = unbounded): that many tasks take the items in turn, so a long list costs no more tasks than the limit, and one task runs several items. Cancelling the caller stops them. Fail-fast: the first error cancels the rest, and no item that has not started yet runs after it. |
| `tasks.forEach(items, fn, opts?)` | Like `map` but for side effects; returns `null`. |
| `tasks.retry(fn, opts?)` | Call `fn` with exponential-backoff retry. `opts`: `attempts` (3), `delayMs` (0), `factor` (2.0), `maxDelayMs` (0 = uncapped), `jitter` (false), `retryIf` (callable). |
| `tasks.resolve(value)` | The final value of a callback's result: waits for a task, and for a task it returns; any other value is returned unchanged. |
| `tasks.settle(tasks)` | Await every task without fail-fast; per task `{"ok": true, "value": ...}` or `{"ok": false, "error": ...}`. |
| `tasks.any(tasks)` | Return the first task, in list order, that succeeds; throws if every task fails. |
| `tasks.parallel(fns)` | Run a list or dict of zero-arg callables concurrently. A list yields ordered results; a dict yields a same-keyed result dict. |

```gb
# Concurrent map with a parallelism cap of 4.
let bodies = tasks.map(urls, func(any u): any {
    return aio.readText(u as string);   # await happens inside the wrapped task
}, {"concurrency": 4});

# Retry a flaky call with backoff.
let result = tasks.retry(func(): any { return fetch(); }, {
    "attempts": 5,
    "delayMs": 100,
    "jitter": true,
});
```

## Concurrency primitives

For coordinating tasks, three source modules provide
the low-level building blocks. Reach for these only when a `Store`
(below) or a channel doesn't fit; most code is better served by sharing
state through a `store.Store`.

### `async.sync` - locks and wait groups

```gb
import async.sync as sync;
```

| Class | Surface |
|-------|---------|
| `Mutex()` | `lock()`, `unlock()`, `tryLock()`. Mutual exclusion; not re-entrant. |
| `RWMutex()` | `lock()` / `unlock()` (writer, exclusive), `rLock()` / `rUnlock()` (reader, shared), plus `tryLock()` / `tryRLock()`. |
| `Semaphore(permits)` | `acquire()`, `release()`, `tryAcquire()`. Up to `permits` holders at once. A task cancelled while waiting in `acquire()` stops with `CancelledError` and does not take a permit. |
| `WaitGroup()` | `add(delta)`, `done()`, `wait()`. Block until the counter reaches zero. |

`Mutex.lock`, `RWMutex.lock`/`rLock` and `WaitGroup.wait` observe task
cancellation while blocked and raise `CancelledError`. A cancelled lock
attempt does not acquire the lock later. Cancelling a wait-group wait leaves
its counter unchanged; the tasks responsible for its work must still call
`done`. Outside a task, these operations wait normally. Always release a
successfully acquired lock with `defer` or `finally`.

```gb
let wg = sync.WaitGroup();
for (let int i = 0; i < 10; i++) {
    wg.add(1);
    async.run(func(): void {
        try {} finally { /* work */
            wg.done();
        }
    });
}
wg.wait();   # blocks until all ten finish
```

### `async.atomic` - lock-free cells

```gb
import async.atomic as atomic;
```

`AtomicInt(initial = 0)` is a sequentially-consistent int64 cell with
`load()`, `store(value)`, `add(delta)` (returns the new value), and
`compareAndSwap(old, next)`. `AtomicBool(initial = false)` is the same
shape for a flag (`load`, `store`, `compareAndSwap`), handy for
one-shot signals like closed / cancelled.

```gb
let counter = atomic.AtomicInt(0);
counter.add(1);
io.println(counter.load());   # 1
```

### `async.channel` - typed message passing

```gb
import async.channel as ch;
```

`Channel<T>(buffer = 0)` is a typed channel. `send(value)` and
`recv()` block; with a positive buffer, sends are non-blocking until
the buffer fills. `close()` halts further sends, after which recvs
drain the buffer then return `null`. Also: `trySend(value)` /
`tryRecv()` (non-blocking), and `isClosed()`. A channel iterates with
`for-in`, ending when it is closed and drained.

`send`, `recv`, `for-in` over a channel and `select` are cancellation points:
a cancelled task raises `CancelledError` there, without taking or handing over
a value, and before any closed-channel result. `trySend` and `tryRecv` are not
cancellation points. See
[Cancellation and channels](../09a-channels-shared-state.md#cancellation-and-channels).

```gb
let c = ch.Channel<int>(8);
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

### `async.token`

`async.token()` is a builtin that returns a fresh, uncompleted `Task`
used purely as a cancellation signal (it never resolves on its own).
The `time.scheduler` Timer / Ticker classes use it internally; reach
for it directly when you need a shared stop signal that several tasks
can poll with `async.done(token)`.

## Task values and properties

A task value exposes two read-only properties:

```gb
let t = compute();
if (t.done) {
    io.println("already finished");
}
if (t.cancelled) {
    io.println("was cancelled");
}
```

These are equivalent to `async.done(t)` and inspecting the cancellation state
set by `async.cancel(t)` / `t.cancel()`.

## Sharing state safely: `store.Store`

Tasks and server request handlers run concurrently with each other.
Each single operation on a shared `dict`, `list` or `set`, and each instance
field read or write, is safe while they run, but a sequence of them is not
atomic: two tasks running `hits[k] = (hits.get(k) ?? 0) + 1` at once can lose
an update. Put shared mutable state behind a primitive built for concurrency,
or hold an `async.sync` lock around the whole sequence (see
[Sharing mutable state safely](../09a-channels-shared-state.md#sharing-mutable-state-safely)).

`store.Store` is that primitive: a thread-safe key-value store. Every operation
is serialised internally, and values are deep-copied in and out, so a stored
value is an isolated snapshot that a caller cannot mutate behind the store's
back. Values are copied the same way as `clone.deep`: a stored function or
closure gets its own copy of the local variables it captured, while module
variables stay shared. Copies keep their frozen state. A deeply frozen value
(`freeze.deep`) can never change, so it is stored and returned by reference
instead of being copied, which makes sharing a large read-only structure cheap.

Fragment: provide `makePool()` for your application. Its result is evaluated
before `getOrSet`; the store chooses which already-created value to retain,
rather than calling a lazy factory.

```gb
import store;

let s = store.Store();

s.set("config", {"theme": "dark"});   # deep-copied in
let cfg = s.get("config");            # deep-copied out (null if absent)

s.incr("requests");                   # atomic counter; missing key starts at 0
s.incr("bytes", 1024);                # add an explicit amount

# Atomic get-or-set: stores the default only if the key is absent.
let conn = s.getOrSet("pool", makePool());

# Atomic read-modify-write. `fn` receives the current value (null if absent)
# and its result is stored, retrying if another task changed the key first.
# Do NOT touch this same key non-atomically inside `fn`.
s.update("tally", func(any old): any { return (old == null ? 0 : old as int) + 1; });
```

Full surface: `get`, `set`, `has`, `delete`, `clear`, `len`, `keys`, `values`,
`incr(key, delta = 1)`, `getOrSet(key, value)`,
`compareAndSet(key, expected, next)` (null matches an absent key), and
`update(key, fn)`. `keys()` / `values()` return snapshots in a deterministic
order.

Rule of thumb: each task / request runs with its own local variables; share
infrastructure (database pools, caches) through their own handles, and reach
for a `Store` whenever you need a shared mutable map. Do not share a plain
container across concurrent tasks.

There is also a lower-level functional API (`store.new()`, `store.get(h, key)`,
...) that the `Store` class wraps; prefer the class.

## Non-cancelling completion waits

`async.waitAny(tasks, timeoutMs)` waits for any task and returns its index, or -1
on timeout. It does not cancel pending tasks or consume successes/failures;
callers still own and must await each task. Zero timeout checks immediately;
an empty list waits only for the timeout. At most 65535 tasks are accepted.
