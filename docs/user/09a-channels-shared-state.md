# Channels and shared state

<!-- docsite:split-from 09-async-generators.md -->

Tasks that work together have to share something: a list of jobs, a running
total, a result. There are two ways to do it safely. Pass values through a
[channel](#channels), so that only one task has each value at a time, or
[protect the data](#sharing-mutable-state-safely) that several tasks change. This
chapter assumes you have read [Tasks and async](09-async-generators.md).

| You want to | Use |
|---|---|
| Hand work or results from one task to another | [A channel](#channels) |
| Wait for whichever of several channels is ready first | [`select`](#waiting-on-several-channels-select) |
| Keep a shared count or a flag | [`async.atomic`](#counters-and-flags-asyncatomic) |
| Share values looked up by key | [`store.Store`](#shared-keys-and-values-storestore) |
| Make several steps count as one | [A lock](#locks-asyncsync) |
| Limit how many tasks do something at once | [A semaphore](#locks-asyncsync) |

## Channels

A channel is a queue between tasks: some put values in, others take them out. It
lets tasks work together without touching each other's variables.

<!-- doctest:run -->
```gb
import async;
import async.channel as ch;
import io;

let orders = ch.Channel<string>();

async.run(func(): void {
    for (item in ["tea", "toast", "jam"]) {
        orders.send(item);
    }
    orders.close();          # no more to come
});

for (item in orders) {       # ends when the channel is closed and empty
    io.println("serving ${item}");
}
```

```text
serving tea
serving toast
serving jam
```

The sender closes the channel when it has finished, and the `for` loop then ends
by itself. This is the usual way to read a channel.

<a id="typical-patterns"></a>
<a id="sending-null-on-a-channel"></a>

### How long a sender waits

`Channel<T>(buffer = 0)` takes the number of values that may sit in the queue:

- With `0`, a sender waits until someone takes the value. Sender and receiver
  meet at that moment.
- With a larger number, a sender carries on until that many values are waiting,
  and then waits for space. This evens out short bursts.

### Channel methods

| Method | Returns | Description |
|--------|---------|-------------|
| `send(value)` | `void` | Sends a value, waiting while the buffer is full. Throws if the channel is closed. |
| `recv()` | `?T` | Takes the next value, waiting until there is one. Returns `null` once the channel is closed and empty. |
| `trySend(value)` | `bool` | Sends only if it can do so without waiting, and says whether it did. Throws if the channel is closed. |
| `tryRecv()` | `?T` | Takes a value if one is ready, otherwise returns `null`. |
| `close()` | `void` | Stops further sends. Values already sent can still be received. Closing twice throws. |
| `isClosed()` | `bool` | Whether the channel is closed. Cheap to call. |

Use `tryRecv()` to check for work and get on with something else if there is
none. Its `null` can mean "nothing yet" or "closed and empty"; `isClosed()` tells
you which.

`recv()` has a similar ambiguity if you send real `null` values, because `null`
is also its end signal. Avoid sending `null`, or wrap your values in a small dict
or class.

If a `send` is already waiting when the channel is closed, `close()` does not
wait for it, and its value still reaches a later receiver.

### Several senders, one receiver

With several senders, none of them can close the channel, because the others may
still be sending. Let a separate task close it when they are all done. A
`WaitGroup` counts them: `add` before each one starts, `done` when it finishes,
and `wait` until none are left.

<!-- doctest:run -->
```gb
import async;
import async.channel as ch;
import async.sync as sync;
import io;

let results = ch.Channel<int>(16);
let senders = sync.WaitGroup();

for (n in 1..5) {
    senders.add(1);
    async.run(func(): void {
        try {
            results.send(n * 10);
        } finally {
            senders.done();      # even if the work throws
        }
    });
}
async.run(func(): void {
    senders.wait();
    results.close();
});

int total = 0;
for (value in results) {
    total += value;
}
io.println(total);
```

```text
150
```

<a id="select-statement"></a>

### Waiting on several channels: `select`

`select` waits on several channel operations and runs the case that is ready
first:

<!-- doctest:run -->
```gb
import async;
import async.channel as ch;
import io;

let messages = ch.Channel<string>();
let quit = ch.Channel<bool>();

async.run(func(): void {
    messages.send("hello");
    messages.send("goodbye");
    quit.send(true);
});

bool running = true;
while (running) {
    select {
        case let text = messages.recv(): {
            io.println(text);
        }
        case quit.recv(): {
            io.println("stopping");
            running = false;
        }
    }
}
```

```text
hello
goodbye
stopping
```

A case can receive into a variable, receive and ignore the value, or send with
`case channel.send(value)`. No other expression is allowed there. The variable
exists only inside its case, and is `null` if the channel was closed and empty.

Add a `default` case to avoid waiting: it runs when nothing else is ready.
Without one, `select` waits.

```gb
select {
    case results.send(value): {
        io.println("sent");
    }
    default: {
        io.println("nobody is ready");
    }
}
```

When several cases are ready together, `select` picks one pseudo-randomly. A busy
channel therefore cannot starve the others.

### Cancellation and channels

A task waiting on a channel can be [cancelled](09-async-generators.md#cancellation). `send`, `recv`, a
`for` loop over a channel and `select` (with or without `default`) all raise
`CancelledError` in a cancelled task. If the task was cancelled before it got
there, they raise it straight away, even when the operation could have completed.

**No value is lost.** A cancelled task never takes a value and never hands one
over. If it is cancelled before another task sends, the value stays for the next
receiver.

**Other tasks are not affected.** Their messages arrive in the order they were
sent, and `close()` still lets receivers take everything sent before it.

**Cancellation is noticed before a closed channel.** In a cancelled task, `recv()`
on a closed channel raises `CancelledError` rather than returning `null`, and
`send()` raises it rather than the error for a closed channel.

`trySend` and `tryRecv` never raise `CancelledError`, so cleanup code in a
cancelled task can still report back over a buffered channel:

<!-- doctest:run -->
```gb
import async;
import async.channel as ch;
import io;

let jobs = ch.Channel<int>();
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
io.println(report.recv());
```

```text
worker stopped
```

One difference to remember: a `send` case waiting in a `select` when its channel
is closed raises the error for a closed channel. A plain waiting `send` delivers
its value, as described above.

## Sharing mutable state safely

Tasks run at the same time, so two of them can reach for the same value at the
same moment. This section explains what can go wrong, and how to choose a remedy.

### What goes wrong

`counter.n = counter.n + 1` looks like one step. It is two: read the value, then
write the new one. Two tasks can both read `5`, and both write `6`:

```gb
# WRONG: updates can be lost.
import async;

class Counter {
    int n = 0;

    func bump(): void {
        this.n = this.n + 1;
    }
}

let c = Counter();
for (let int i = 0; i < 100; i++) {
    async.run(func(): void {
        c.bump();
    });
}
```

After a hundred calls, `c.n` may be less than 100. Nothing crashes and no error
appears; the number is simply wrong now and then. The same happens with
`c.n += 1` and `c.n++`, and with any "check, then change", such as adding an item
only if a list does not contain it.

The rule to remember: **each single step is safe, but a sequence of steps is
not.** Reading a field, writing a field or pushing to a list is one step. If
another task must not get in between two steps, you have to say so.

<a id="synchronisation-primitives"></a>

### Choosing a remedy

| You are sharing | Use |
|---|---|
| Nothing; the task needs its own copy | An argument, or a local variable inside the task |
| A number or a yes/no flag | An [atomic](#counters-and-flags-asyncatomic) |
| Values looked up by key | A [`store.Store`](#shared-keys-and-values-storestore) |
| A list or object, changed in several steps | A [lock](#locks-asyncsync) around the steps |
| A stream of values | A [channel](#channels), with one task owning the data |

The first row is the best one when it fits. State that is not shared needs no
protection. The tools themselves, meaning channels, locks, atomics and stores,
are made to be shared by tasks.

<a id="asyncatomic-lock-free-cells"></a>

### Counters and flags: `async.atomic`

An atomic does its whole read-and-write in one step that nothing can interrupt:

<!-- doctest:run -->
```gb
import async;
import async.atomic as atomic;
import io;

let hits = atomic.AtomicInt(0);
let tasks = [async.run(() => hits.add(1)) for n in 1..100];
await async.all(tasks);
io.println(hits.load());
```

```text
100
```

| Class | Methods | Description |
|-------|---------|-------------|
| `AtomicInt` | `load`, `store(v)`, `add(delta)`, `compareAndSwap(old, new)` | A 64-bit whole number. `add` returns the new value, and `delta` may be negative. |
| `AtomicBool` | `load`, `store(v)`, `compareAndSwap(old, new)` | A flag, often one that is set once. |

`compareAndSwap(old, new)` changes the value only if it is still `old`, and says
whether it did. It lets one task out of many win:

```gb
if (started.compareAndSwap(false, true)) {
    io.println("first one here");
}
```

Both classes are lock-free and sequentially consistent: every task sees the
changes in the same order.

### Shared keys and values: `store.Store`

A `store.Store` is a dict made for sharing. It handles one operation at a time
and copies values in and out, so nobody can change a stored value by accident.
`incr`, `getOrSet`, `compareAndSet` and `update(key, fn)` each do their whole job
in one step. Prefer it to guarding a plain dict yourself:

<!-- doctest:run -->
```gb
import async;
import io;
import store;

let counts = store.Store();
let words = ["tea", "jam", "tea", "tea"];
await async.all([async.run(() => counts.incr(word)) for word in words]);
io.println(counts.get("tea"));
```

```text
3
```

[Sharing state safely](stdlib/05-async.md#sharing-state-safely-storestore)
describes the rest of its methods.

<a id="asyncsync-locks-semaphores-wait-groups"></a>
<a id="typical-patterns-1"></a>

### Locks: `async.sync`

A lock (a `Mutex`, for "mutual exclusion") makes several steps count as one. Only
one task can hold it; the others wait their turn. Always unlock in `finally`, so
that an error cannot leave it locked for good:

<!-- doctest:run -->
```gb
import async;
import async.sync as sync;
import io;

class Counter {
    int n = 0;
    sync.Mutex guard;

    func Counter() {
        this.guard = sync.Mutex();
    }

    func bump(): void {
        this.guard.lock();
        try {
            this.n = this.n + 1;
        } finally {
            this.guard.unlock();
        }
    }
}

let c = Counter();
await async.all([async.run(() => c.bump()) for n in 1..100]);
io.println(c.n);
```

```text
100
```

A lock protects only what goes through it. Every task that uses the value must
take the same lock, **including tasks that only read it**, whenever a read covers
more than one step. Turning a whole object into JSON, or reflecting over its
fields, is such a read.

| Class | Methods | Description |
|-------|---------|-------------|
| `Mutex` | `lock`, `unlock`, `tryLock` | One holder at a time. `tryLock()` returns `false` instead of waiting. |
| `RWMutex` | `lock`, `unlock`, `tryLock`, `rLock`, `rUnlock`, `tryRLock` | Many readers together, or one writer alone. For data read often and changed rarely. |
| `Semaphore` | `acquire`, `release`, `tryAcquire` | A limited number of holders: `Semaphore(permits)`, at least 1. |
| `WaitGroup` | `add(delta)`, `done`, `wait` | Counts running tasks. `wait()` waits until the count is zero. |

`lock`, `rLock`, `acquire` and `wait` are places where a task can be
[cancelled](09-async-generators.md#cancellation). A cancelled task raises `CancelledError` there and
does not take the lock or permit, even if one is free. A task cancelled while it
waits stops waiting. The `try` methods never raise `CancelledError`.

**Limiting how many run at once.** A semaphore is a lock with several places.
Here three tasks at most fetch at the same time:

<!-- doctest:run -->
```gb
import async;
import async.sync as sync;
import io;

let places = sync.Semaphore(3);

func fetch(int id): int {
    await async.sleep(5);
    return id;
}

let tasks = [];
for (id in 1..10) {
    tasks.push(async.run(func(): int {
        places.acquire();
        try {
            return fetch(id);
        } finally {
            places.release();
        }
    }));
}
io.println((await async.all(tasks)).length());
```

```text
10
```

`tasks.map` with `{"concurrency": 3}` does the same with less code. Keep the
tasks and await them, as here, or start them in a
[scope](09-async-generators.md#tasks-that-belong-together-asyncscope).

**Waiting for a batch.** A `WaitGroup` tells you when a set of tasks has finished
without collecting their results:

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

let running = sync.WaitGroup();
for (item in 1..10) {
    running.add(1);
    async.run(func(): void {
        try {
            doWork(item);
        } finally {
            running.done();
        }
    });
}
running.wait();
io.println(total.load());
```

```text
55
```

### Patterns for shared lists and objects

Three shapes cover most shared state. In each, every task that touches the shared
value goes through the same lock or the same owning task.

**Keep the list behind a lock, and hand out copies.** Wrap the list in a class
whose methods take the lock, and give callers a copy. Pass that copy, never the
shared list, to a library call such as a database insert, a file write or an HTTP
request. The copy cannot change while the call reads it:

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
for (id in 1..4) {
    writers.push(async.run(func(): int {
        for (n in 1..25) {
            auditLog.add("writer ${id} event ${n}");
        }
        return 25;
    }));
}
await async.all(writers);

let batch = auditLog.drain();
io.println(batch.length());
io.println(auditLog.drain().length());
```

```text
100
0
```

**Make a check and its change one step.** A `contains` followed by a `push` is
two steps, so two tasks can both pass the check. Hold the lock across both:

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
for (n in 1..8) {
    tasks.push(async.run(func(): int {
        int added = 0;
        for (tag in ["red", "green", "blue"]) {
            if (seen.addOnce(tag)) {
                added += 1;
            }
        }
        return added;
    }));
}
int total = 0;
for (added in await async.all(tasks)) {
    total += added;
}
io.println(total);
io.println(seen.tags.sorted());
```

```text
3
["blue", "green", "red"]
```

Eight tasks each tried to add three tags, and each tag was added once.

**Give the list one owner.** Let one task own the list, and have the others send
it values through a channel. Only the owner reads or changes the list, so it
needs no lock. The result comes back when the owner's task finishes:

<!-- doctest:run -->
```gb
import async;
import async.channel as ch;
import io;

let inbox = ch.Channel<string>(16);

let owner = async.run(func(): list<string> {
    list<string> received = [];      # only this task touches it
    for (message in inbox) {
        received.push(message);
    }
    return received;
});

list<Task<int>> senders = [];
for (id in 1..3) {
    senders.push(async.run(func(): int {
        for (n in 1..10) {
            inbox.send("sender ${id} message ${n}");
        }
        return 10;
    }));
}
await async.all(senders);
inbox.close();

io.println((await owner).length());
```

```text
30
```

### Exactly what is safe

The rule was that each single step is safe and a sequence is not. In detail:

**Lists, dicts and sets.** One read, write, removal or loop is safe while other
tasks run. For lists that covers indexing, `for` loops, the list methods, `in`,
slicing, spreading, comparison, conversion to a string, and the `json`, `yaml`,
`toml`, `csv`, `xml` and `msgpack` encoders. Hold a lock around any other library
call that reads a list another task may be changing. An index can still be out of
range after a `length()` check, because the list may have shrunk in between.

**Object fields.** Reading or writing one field is safe. Reading all of an
object's fields, as `json.stringify(object)` does, is not a single step.

**Static fields.** Reading or writing a class's static field is safe too.
`Counter.made += 1`, `Counter.made++` and `Counter.made = Counter.made + 1` are
still two steps, so use a lock or an atomic when the count must be exact. A list
or object held in a static field follows the rules above.

**Variables.** A module variable, or a local variable captured by a task's
function, is one variable shared by all the code that can reach it:

- An assignment is seen at once by the program, by every task and by every call
  running in that module. The latest assignment wins.
- What a task assigned stays assigned if the task fails, is cancelled or never
  finishes.
- A task can use a module variable declared after the task started, once the
  declaration has run.

Each read and each assignment is safe, even when the value changes type.
`n = n + 1`, `n += 1` and `n++` are two steps, as before. This is about the
variable; a list, dict or object it holds follows its own rules above.

These rules for variables hold from the moment the program starts its first task,
or a server with a
[shared handler](11a-requests-state.md#isolated-and-shared-handlers). Here a task
and the main program take turns with one variable:

<!-- doctest:run -->
```gb
import async;
import async.channel as ch;
import io;

string status = "waiting";
let started = ch.Channel<int>();
let resume = ch.Channel<int>();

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

```text
working
stop
```

**Requests.** An
[isolated request](11a-requests-state.md#isolated-and-shared-handlers) has its own
copies of the module variables. Tasks it starts share those copies, never the
program's own variables or another request's.
