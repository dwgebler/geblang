# Generators

<!-- docsite:split-from 09-async-generators.md -->

A generator is a function that produces a sequence one value at a time, so you can
loop over something large, or endless, without building it all first.

## A first generator

An ordinary function returns once. A generator hands over values one by one with
`yield`, and pauses after each until the next is wanted:

<!-- doctest:run -->
```gb
import io;

func numbers(): generator<int> {
    io.println("  making 1");
    yield 1;
    io.println("  making 2");
    yield 2;
}

for (n in numbers()) {
    io.println("got ${n}");
}
```

```text
  making 1
got 1
  making 2
got 2
```

The two sides take turns. Calling `numbers()` runs none of its body: it returns a
`generator` value, and the body moves forward only while the loop is waiting for
a value. The two never run at the same moment, so their output cannot mix. Values
are made when needed and never pile up, which has two benefits.

**You can stop early without wasted work**, even in an endless sequence:

<!-- doctest:run -->
```gb
import io;

func powersOfTwo(): generator<int> {
    int n = 1;
    while (true) {
        yield n;
        n *= 2;
    }
}

for (n in powersOfTwo()) {
    if (n > 20) {
        break;
    }
    io.println(n);
}
```

```text
1
2
4
8
16
```

**You can work through a lot of data without holding it all.** This reads the
files one after another, and never opens the second if the first has what you
want:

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

### Writing a generator

Any function with a `yield` in its body is a generator, wherever the `yield` is:
inside `if`, a loop, `try`, `match`, `with` or `select`. A function literal can be
one too:

```gb
let upTo = func(int max): generator<int> {
    for (let int i = 1; i <= max; i++) {
        yield i;
    }
};
```

For a simple change to another sequence, a generator comprehension is shorter:
`(x * 2 for x in xs if x > 0)`. See [Control flow](04-control-flow.md).

**Finishing early.** A bare `return;` ends the sequence. `finally` blocks and
`with` cleanup still run. A generator cannot return a value, because the code
looping over it would never see it; `geblang check` rejects `return value;`
inside one.

<!-- doctest:run -->
```gb
import io;

func upTo(int limit): generator<int> {
    for (n in [1, 2, 3, 4]) {
        if (n > limit) {
            return;
        }
        yield n;
    }
}

io.println([n for n in upTo(2)]);
```

```text
[1, 2]
```

**Ending the program.** A generator body is not a task, so `sys.exit` inside one
ends the program as usual.

### The type of the values

Every value is checked against the `T` in `generator<T>` (or `iterable<T>`), as a
return value is checked against its return type. The error comes when the wrong
value is produced, so the values before it have already arrived:

<!-- doctest:run -->
```gb
import io;

func words(list raw): generator<string> {
    for (x in raw) {
        yield x;
    }
}

try {
    for (w in words(["a", 1])) {
        io.println(w);
    }
} catch (TypeError e) {
    io.println(e.message);
}
```

```text
a
words expects string yield, got int
```

`geblang check` reports the mismatch before you run the program when it can see
it. A whole-number literal is accepted for `float` or `decimal`. Declare
`generator<any>`, or just `generator`, to yield anything.

In a generic function the message shows the declared type and what it stands for:
a `func each<T>(list raw): generator<T>` called as `each<string>([1])` raises
`each expects T (string) yield, got int`.

<a id="manual-stepping"></a>

### Taking values by hand

A `for` loop is the usual way to use a generator. You can also take values
yourself, or mix the two:

<!-- doctest:run -->
```gb
import io;

func countTo(int max): generator<int> {
    for (n in 1..max) {
        yield n;
    }
}

let g = countTo(4);
io.println("first: ${g.next()}");
for (n in g) {
    io.println(n);
}
io.println(g.done());
```

```text
first: 1
2
3
4
true
```

| Method | What it does |
|---|---|
| `next()` | Returns the next value, or `null` when there are no more. |
| `done()` | Whether the sequence has ended. It looks one value ahead, and the following `next()` returns that value. |
| `close()` | Ends the sequence now and runs the generator's cleanup. |

If a generator can yield `null`, test `done()` instead of looking for `null`.

<a id="iterable-parameters"></a>

### Accepting any sequence: `iterable`

Declare a parameter as `iterable<T>` to accept anything a `for` loop can walk:
generators, lists, sets, ranges, dicts, strings, streams, and classes that
implement the iterator protocol.

<!-- doctest:run -->
```gb
import io;

func sum(iterable<int> values): int {
    int total = 0;
    for (n in values) {
        total += n;
    }
    return total;
}

func squares(): generator<int> {
    yield 1;
    yield 4;
}

io.println(sum([1, 2, 3]));
io.println(sum(1..4));
io.println(sum(squares()));
```

```text
6
10
5
```

A `generator<T>` parameter accepts only generators.

**What is checked.** A collection already holds its values, so each is checked
against `T` when you make the call, as for a `list<T>` parameter. Passing a list
of strings as `iterable<int>` is a `TypeError`, and `geblang check` reports it
when it can see the types. Generators and your own iterable classes have not made
their values yet, so those are checked as they are produced, if at all. A range
counts as `iterable<int>` and a string as `iterable<string>`; a dict gives
`[key, value]` pairs.

**Testing a value.** `v instanceof iterable`, a `case iterable it` match pattern
and `v as iterable` accept exactly what an `iterable` parameter accepts. After the
test, you can loop over an `any` value:

<!-- doctest:run -->
```gb
import io;

func count(any v): int {
    int n = 0;
    if (v instanceof iterable) {
        for (x in v) {
            n += 1;
        }
    }
    return n;
}

io.println(count([1, 2, 3]));
io.println(count(7));
```

```text
3
0
```

`instanceof iterable<T>` checks the elements of a collection against `T` as well.
It does not walk a generator or one of your own iterables.

### Variables inside a generator

A generator reads module variables when each value is requested, not when it is
created, just as a function call would:

<!-- doctest:run -->
```gb
import io;

int limit = 1;

func window(): generator<int> {
    yield limit;
    yield limit;
}

let w = window();
limit = 5;
io.println(w.next());
limit = 6;
io.println(w.next());
```

```text
5
6
```

It works the other way too: when the generator assigns to a module variable, your
code sees the change as soon as the next value arrives.

### Cleaning up

A generator may hold something open while it is paused, such as a file. When you
leave a `for` loop early, by `break`, `return`, a thrown error or `sys.exit`, the
loop closes the generator. Its `finally` blocks, `with` cleanup and deferred calls
run before your code continues:

<!-- doctest:run -->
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
```

```text
1
cleanup
after
```

Cleanup also runs when you ask for the value after the last one, and when you
call `close()`.

**When you step by hand, call `close()` if you stop before the end.** A generator
that is neither finished nor closed never runs its cleanup. Its memory is
normally reclaimed once nothing refers to it, but no more of its body runs. One
that its own body can reach, such as a generator kept in a field of the object
whose method it is, keeps itself alive, so closing it matters there too.

The remaining details matter only when cleanup itself does something unusual:

- Closing acts like a `finally` at the point where the generator paused. A
  `catch` in the generator does not see it.
- If the cleanup throws, the error comes out of the `close()` call, or out of the
  `for` loop you are leaving. It replaces an error, `return` or `sys.exit`
  already on its way, and a `try` around the loop can catch it.
- If the cleanup calls `sys.exit`, the program ends with that code.
- A `FatalError` leaving the loop closes nothing.
- A generator can be closed while it is in the middle of a step, by a function it
  calls or by another task. It then ends at its next `yield`. Its cleanup
  finishes before that step returns, and an error from the cleanup is raised
  where the step was made.

<!-- doctest:run -->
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
    io.println(e.message);
}
```

```text
flush failed
```

## Using both together

Generators and tasks solve different problems. A generator saves you from
building a whole collection before you can use it. A task lets other work continue
while a result is on its way.

A large remote dataset often needs both: fetch it in chunks, without holding
everything up, and yield the records one at a time. An `async func` that contains
`yield` does this. Calling it gives a `generator`, not a task. The body still runs
only as values are taken, and it may `await`:

<!-- doctest:run -->
```gb
import async;
import io;

async func fetchPage(int page): list<string> {
    await async.sleep(5);   # stands in for a request
    return page > 2 ? [] : ["record ${page}a", "record ${page}b"];
}

async func records(): generator<string> {
    int page = 1;
    while (true) {
        let batch = await fetchPage(page);
        if (batch.isEmpty()) {
            return;
        }
        for (record in batch) {
            yield record;
        }
        page += 1;
    }
}

for (record in records()) {
    io.println(record);
}
```

```text
record 1a
record 1b
record 2a
record 2b
```

The same is true of async methods, static methods, enum methods, function
literals and decorated async functions that contain `yield`.
