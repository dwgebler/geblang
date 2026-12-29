# Tasks and async

A task lets your program do several things at once. You start a slow job, carry
on with something else, and collect the result when you need it. Use tasks to
fetch several pages together, to read files while you calculate, or to spread
heavy work over every CPU core.

Two related chapters follow this one:
[Channels and shared state](09a-channels-shared-state.md) covers tasks that work
together, and [Generators](09b-generators.md) covers producing a sequence one
value at a time.

Here is where to look for a particular job:

| You want to | Use |
|---|---|
| Run a function in the background and get its result later | [`async func` and `await`](#your-first-task) |
| Wait for several tasks, or for the first of them | [`async.all` and `async.race`](#waiting-for-several-tasks) |
| Give up on something slow | [`async.timeout`](#timeouts) |
| Stop a task | [`task.cancel()`](#cancellation) |
| Run a group that succeeds or fails together | [`async.scope`](#tasks-that-belong-together-asyncscope) |
| Run a function over a whole list, a few at a time | [`async.tasks`](#ready-made-helpers-asynctasks) |
| Read files or call services without waiting for each in turn | [Async I/O](#async-io) |
| Pass values from one task to another | [Channels](09a-channels-shared-state.md#channels) |
| Change the same data from several tasks | [Sharing mutable state safely](09a-channels-shared-state.md#sharing-mutable-state-safely) |
| Loop over values as they are produced | [Generators](09b-generators.md) |

<a id="async-functions"></a>

## Your first task

Put `async` in front of `func`, and calling the function starts it and returns
at once. What you get back is a **task**: a receipt for a result that may not
exist yet. `await` hands in the receipt and waits for the result.

<!-- doctest:run -->
```gb
import async;
import io;

async func fetchReport(): string {
    await async.sleep(100);   # stands in for slow work
    return "report ready";
}

let task = fetchReport();     # starts now, and does not wait
io.println("started the report");
io.println("doing something else");
io.println(await task);       # waits here
```

```text
started the report
doing something else
report ready
```

Starting a task never holds up the code that started it. Your program waits
only where it says `await`, or `task.await()`, which does the same thing.

<a id="doing-work-while-a-task-runs"></a>

### Start early, await late

The gap between starting a task and awaiting it is where you gain time. Awaiting
straight away is valid, but leaves no gap, so nothing overlaps:

```gb
let report = await fetchReport();   # waits before doing anything else
```

With two independent jobs, start both before you await either. Each job here
takes 100 milliseconds, and so does the pair:

```gb
let salesTask = fetchSales();
let stockTask = fetchStock();       # both are now running

let sales = await salesTask;
let stock = await stockTask;
```

When the second job needs the result of the first, await in between. The work
cannot overlap, and code that says so is clearer than code that pretends
otherwise:

```gb
let config = await readConfig();
let template = await readTemplateFor(config);
```

### A task is an ordinary value

You can keep a task in a variable, put it in a list, pass it to a function or
await it much later:

```gb
func awaitAll(list<Task<string>> tasks): list<string> {
    list<string> results = [];
    for (task in tasks) {
        results.push(await task);
    }
    return results;
}
```

The return type you declare describes the result, and the call gives a `Task` of
that type. So with `async func double(int x): int`:

- `Task<int> task = double(21);` is correct.
- `int n = double(21);` is rejected by `geblang check`, because `n` would be the
  receipt. Await it instead.
- `Task<string> task = double(21);` is rejected too, because the result is an
  `int`.

To look at a task without waiting, ask whether it has finished with
`task.done()` or `async.done(task)`. That suits a progress display:

```gb
let task = fetchReport();
while (!async.done(task)) {
    io.print(".");
    await async.sleep(25);
}
io.println(async.await(task));   # another spelling of `await task`
```

<a id="async-module"></a>

### Running an ordinary function as a task

`async.run` turns any function that takes no arguments into a task. Use it when
the function is not `async`, or to run a few lines without naming them:

<!-- doctest:run -->
```gb
import async;
import io;

let worker = async.run(func(): int { return 42; });
io.println(await worker);
```

```text
42
```

### Async methods

Methods can be `async` as well. A static method is written `static async func`:

<!-- doctest:run -->
```gb
import async;
import io;

class Rates {
    async func refresh(): int {
        return 1;
    }
    static async func fetch(string code): decimal {
        return code == "GBP" ? 1.0 : 1.17;
    }
}

let pending = [Rates.fetch(code) for code in ["GBP", "EUR"]];
io.println(await async.all(pending));
io.println(await Rates().refresh());
```

```text
[1.0, 1.17]
1
```

A call returns a `Task` however you reach the method: on an instance, through
`this`, inherited, as a method stored in a variable, or on a class from another
module. Enum methods can be `async` too. An async call made inside another async
function also returns a `Task`, so async code can start several jobs at once.

### What runs where

Tasks run in parallel, on as many CPU cores as are free, so they speed up
calculations as well as waiting. They are light: the runtime shares many tasks
between a few operating-system threads (they are Go goroutines), and starting
thousands is normal.

A call that blocks, such as a file read or `time.sleep`, pauses only the task
that made it. You do not have to avoid blocking calls inside a task.

Server request handlers, and callbacks such as those given to `watch.start`, run
in the same way as tasks. So the rules in
[Sharing mutable state safely](09a-channels-shared-state.md#sharing-mutable-state-safely) apply to them even
if you never write `async` yourself.

<a id="capturing-the-loop-variable"></a>

### Starting tasks in a loop

Each pass of a `for-in` loop has its own loop variable, and so does each item of
a comprehension. A task started there keeps the value it was started with:

<!-- doctest:run -->
```gb
import async;
import io;

let tasks = [async.run(() => n * n) for n in [2, 3, 4]];
io.println(await async.all(tasks));
```

```text
[4, 9, 16]
```

A C-style `for` loop has a single counter for the whole loop, so a task that
reads the counter may see a later value. Copy it first:

```gb
for (let i = 1; i <= 3; i += 1) {
    let n = i;
    async.run(func(): int { return n; });   # each task sees its own n
}
```

The [`async.tasks` helpers](#ready-made-helpers-asynctasks) take care of this for
you.

<a id="combining-tasks"></a>

## Waiting for several tasks

| Call | Finishes when | Gives you | The other tasks |
|---|---|---|---|
| `async.all(tasks)` | all have finished, or one fails | their results, in the order you listed them | cancelled as soon as one fails |
| `async.race(tasks)` | the first one finishes | its result, or its error if it failed | cancelled |
| `async.waitAny(tasks, timeoutMs)` | the first one finishes, or time runs out | its position in the list, or `-1` | left running |

`async.all` and `async.race` return a task themselves, so you await them.

<!-- doctest:run -->
```gb
import async;
import io;

async func after(int ms, string name): string {
    await async.sleep(ms);
    return name;
}

io.println(await async.all([after(60, "A"), after(20, "B")]));
io.println(await async.race([after(400, "slow"), after(20, "fast")]));
```

```text
["A", "B"]
fast
```

`B` finished first, but `async.all` keeps your order. If any task fails, the
task from `async.all` fails at once with that first error, whatever the failed
task's position in the list.

### Timeouts

`async.timeout(task, ms)` gives a task a deadline. When the deadline passes, the
task is cancelled and awaiting the wrapper raises `TimeoutError`, which is a kind
of `IOError`:

<!-- doctest:run -->
```gb
import async;
import io;

async func slow(): string {
    await async.sleep(5000);
    return "never";
}

try {
    io.println(await async.timeout(slow(), 50));
} catch (TimeoutError e) {
    io.println("gave up waiting");
}
```

```text
gave up waiting
```

### Waiting without cancellation

`async.waitAny` is for code that supervises long-running tasks: it wakes when
something finishes, and keeps its own deadlines for a heartbeat or a shutdown.
It blocks the caller and returns the position of a finished task, counted from
zero, or `-1` when the timeout passes first.

It only watches. It cancels nothing and collects no results, so you must still
await every task and deal with its failure.

- The timeout is in milliseconds and cannot be negative. Zero checks once,
  without waiting.
- An empty list waits for the timeout and nothing else.
- It accepts at most 65535 tasks.

<a id="error-handling-in-tasks"></a>

## When a task fails

An error thrown inside a task waits with the result. It is raised again where
you await the task, so you handle it there with an ordinary `try`:

<!-- doctest:run -->
```gb
import io;

async func loadRequired(string path): string {
    if (!io.exists(path)) {
        throw IOError("missing file: " + path);
    }
    return io.readText(path);
}

let task = loadRequired("no-such-file.json");

try {
    io.println(await task);
} catch (IOError e) {
    io.println("could not load settings: " + e.message);
}
```

```text
could not load settings: missing file: no-such-file.json
```

You can start work early and still deal with its failure at the point where the
result matters. The other side of that: a task nobody awaits fails in silence.

Two cases behave differently:

- **`FatalError`** is raised again in the same way, from `await`,
  `task.await()`, `async.all`, `async.race` or a helper such as `tasks.map`, but
  no `catch` stops it. The program ends with one report, whose trace runs from
  the task to the line that awaited it.
- **`sys.exit`** inside an async function, or in anything it calls, does not end
  the program. It fails the task with a `RuntimeError`, "async function attempted
  to exit with code N", which is raised where the task is awaited. If the task is
  never awaited, the exit is lost. To end the program because of async work,
  return a status and call `sys.exit` in the synchronous code that awaits it.

### Cancellation

Cancel a task you no longer need with `task.cancel()` or `async.cancel(task)`.
From outside, the task is over at once: `task.cancelled` is `true`, and awaiting
it raises `CancelledError` ("task cancelled", a kind of `RuntimeError`).

Inside the task, cancellation is a request it notices when it next waits. The
`await` it is stopped at raises `CancelledError`, and so does every later one.
The task then unwinds through its `catch`, `finally` and `defer` blocks, so it
can release whatever it holds.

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

```text
true
stopped: task cancelled
```

The example uses a [channel](09a-channels-shared-state.md#channels) to hear when the cleanup is done, because
`cancel()` does not wait for it. A program that ends stops tasks that are still
unwinding, so have the task report back when its cleanup matters.

Points to know:

- **Code that never waits cannot be interrupted.** A long calculation runs to
  its end. Add `await async.sleep(0)` between its steps to give cancellation a
  place to act.
- **Any `await` counts**, even one on a plain value that is not a task.
  `async.await` counts too, as do channel `send` and `recv`, a `for` loop over a
  channel, and `select`.
- **Tasks it started keep running**, unless they belong to the same
  [scope](#tasks-that-belong-together-asyncscope).
- **`async.all`, `async.race`, `async.timeout` and scopes** cancel the tasks they
  no longer need in exactly this way.
- **An `await` inside a generator** belongs to the task that is taking a value
  from the generator, or closing it, at that moment, whichever task started it.
  If that task is cancelled, the `CancelledError` unwinds the generator first and
  then reaches the code that asked for the value.

<a id="structured-concurrency-asyncscope"></a>

## Tasks that belong together: `async.scope`

Suppose a page needs the current user and their recent orders. You can fetch
both at once, so the page takes as long as the slower fetch instead of the two
added together. But the page needs both: if one fails, the other is wasted work. With separate tasks you would have to wait for them all, notice a failure
and stop the rest yourself.

`async.scope` does that for you. You give it a function, and it hands that
function a group to start tasks in:

<!-- doctest:run -->
```gb
import async;
import async.scope as ascope;
import io;

func fetchUser(int id): string {
    await async.sleep(20);
    return "user ${id}";
}

func fetchOrders(int id): list<string> {
    await async.sleep(20);
    return ["order 7", "order 9"];
}

let page = ascope.scope(func(any group): dict<string, any> {
    let user = group.spawn(func(): string { return fetchUser(1); });
    let orders = group.spawn(func(): list<string> { return fetchOrders(1); });
    return {"user": async.await(user), "orders": async.await(orders)};
});
io.println(page["user"]);
io.println(page["orders"]);
```

```text
user 1
["order 7", "order 9"]
```

When `scope` returns normally, every task started in the group has finished; none
is left running behind your back. If the function or any of its tasks throws, the
scope cancels the rest and throws the first error, so one `try` around the whole
group is enough. It does not wait for the [cancelled](#cancellation) tasks to finish
their cleanup:

<!-- doctest:run -->
```gb
import async;
import async.scope as ascope;
import io;

func fetchUser(int id): string {
    if (id == 2) {
        throw IOError("user 2 is unavailable");
    }
    await async.sleep(20);
    return "user ${id}";
}

try {
    let users = ascope.scope(func(any group): list<string> {
        let a = group.spawn(func(): string { return fetchUser(1); });
        let b = group.spawn(func(): string { return fetchUser(2); });
        return [async.await(a), async.await(b)];
    });
    io.println(users);
} catch (Error e) {
    io.println("fetch failed: " + e.message);
}
```

```text
fetch failed: user 2 is unavailable
```

`group.spawn(fn)` starts a task, the same kind `async.run` gives you.
`group.cancel()` asks every task in the group to stop. As always, a task that
never waits [runs to its end](#cancellation).

### Which one do I use?

- **`async.scope`** when parallel tasks form one piece of work, and a failure in
  one should stop the rest: the fetches behind one page, several files read
  together, a batch where every result is needed.
- **`async.run`**, with `await` or `async.all`, for tasks you manage one by one,
  and for background work meant to outlive the current call, such as warming a
  cache or sending a metric.

This choice matters more in a server than in a script. A Geblang server is one
long-lived process: a task started during a request keeps running after the
response has gone, until it finishes. If you come from PHP, where everything is
discarded after each request, a scope gives you back that tidiness for a block of
parallel work.

How much a request shares with others depends on the server. A handler passed
directly to `http.serve`, `http.listen` or `net.serve` gets its own copy of the
state it captured for each request. Router and framework applications share one
set of application objects, so that services and connection pools persist. Values
those applications change need a `store.Store` or another
[safe way to share](09a-channels-shared-state.md#sharing-mutable-state-safely).

<a id="high-level-task-helpers-asynctasks"></a>

## Ready-made helpers: `async.tasks`

Most parallel work follows a few patterns: do this to every item, try again if it
fails, run these three things together. `async.tasks` provides them, so you do
not have to manage the tasks yourself.

These helpers wait for the work and return the results, so there is nothing to
await:

<!-- doctest:run -->
```gb
import async;
import async.tasks as tasks;
import io;

func fetch(int id): string {
    await async.sleep(10);
    return "page ${id}";
}

# Every item, at most two at a time.
io.println(tasks.map([1, 2, 3], func(int id): string { return fetch(id); }, {"concurrency": 2}));

# Different jobs at once, collected by name.
let data = tasks.parallel({
    "home": func(): string { return fetch(1); },
    "about": func(): string { return fetch(2); },
});
io.println(data["about"]);

# Up to five attempts, waiting longer between them each time.
let attempts = 0;
let result = tasks.retry(func(): string {
    attempts += 1;
    if (attempts < 3) {
        throw IOError("not yet");
    }
    return "worked on attempt ${attempts}";
}, {"attempts": 5, "delayMs": 5});
io.println(result);
```

```text
["page 1", "page 2", "page 3"]
page 2
worked on attempt 3
```

| Helper | What it does |
|---|---|
| `tasks.map(items, fn, opts?)` | Runs `fn` on every item at once and returns the results in the order of the items. `opts.concurrency` (an int) limits how many run together; without it there is no limit. The first error is thrown and the rest are cancelled. |
| `tasks.forEach(items, fn, opts?)` | The same, when you do not need results. Returns `null`. |
| `tasks.parallel(fns)` | Runs a list or dict of functions that take no arguments. A list gives results in order; a dict gives a dict with the same keys. |
| `tasks.retry(fn, opts?)` | Calls `fn` until it succeeds or runs out of attempts, waiting longer after each failure (exponential backoff). The options are below. |
| `tasks.settle(tasks)` | Waits for every task, failed or not, and returns one dict for each: `{"ok": true, "value": ...}` or `{"ok": false, "error": ...}`. |
| `tasks.any(tasks)` | Returns the result of the first task, in list order, that succeeds. Throws if they all fail. |

The options of `tasks.retry`:

| Option | Default | Meaning |
|---|---|---|
| `attempts` | `3` | How many times to try. |
| `delayMs` | `0` | The wait after the first failure. |
| `factor` | `2.0` | How much longer each wait is than the one before. |
| `maxDelayMs` | `0` | The longest wait; `0` means no limit. |
| `jitter` | `false` | Varies the waits, so that many clients do not all retry together. |
| `retryIf` | | `retryIf(error): bool` decides whether an error is worth another try. |

<a id="concurrent-io-shape"></a>

## Async I/O

Waiting for files and networks is where tasks help most, and the standard library
has task-returning versions of the usual operations. Use them instead of wrapping
the ordinary calls in an `async func` of your own:

- `async.io`: reading and writing files and handles.
- `async.http`: HTTP requests.
- `async.net`: TCP and UDP sockets.
- `async.stream`: reading JSON, YAML, XML and CSV as a stream.

Each call starts its work in a task and returns the task:

```gb
import async.io as aio;
import io;

let configTask = aio.readText("config/app.json");
let templateTask = aio.readText("templates/page.html");

io.println("both reads have started");

let config = await configTask;
let page = await templateTask;
```

Here a server and its client run in one program. The server waits in its own
task, which leaves the main code free to connect to it:

<!-- doctest:run -->
```gb
import async;
import async.net as anet;
import bytes;
import io;
import net;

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

```text
pong
ping
```

See [Async I/O](stdlib/06-async-io.md) for every function.

## Where to go next

- [Channels and shared state](09a-channels-shared-state.md): passing values
  between tasks, and changing the same data from several.
- [Async](stdlib/05-async.md): every function in the `async` modules, with timers
  and rate limiting.
- [Async I/O](stdlib/06-async-io.md): files, HTTP, sockets and streams.
- [Web development](11-web-development.md): what requests share, and what they do
  not.
