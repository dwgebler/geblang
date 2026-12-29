# Collection modules

<!-- docsite:nav-after 08-collections.md -->
<!-- docsite:split-from 08-collections.md -->

The [built-in lists, dicts and sets](08-collections.md) cover most programs. The
modules on this page add helper functions, special-purpose containers and
sequences that produce values only when you ask for them.

| You want to | Use |
|---|---|
| Count or measure a collection | [`length`, `isEmpty` and `count`](#counting-collections) |
| Call grouping, sorting and graph algorithms as functions | [`collections`](#collections-module) |
| Add and remove at both ends quickly | [`deque.Deque`](#dequedequet-160) |
| Always take the most urgent item next | [`priorityq.PriorityQueue`](#priorityqpriorityqueuet-160) |
| Keep recent results and drop old ones | [`lrucache.LruCache`](#lrucachelrucachek-v-160) |
| Chain steps over a large or endless sequence | [`seq.Stream`](#seqstreamt-190) |
| Read older code that uses `streams.of` | [`streams`](#streams-module-106) |

## Counting Collections

Use `length()` to get the size of a built-in collection:

```gb
import io;

list<int> nums = [1, 2, 3];
set<int> ids = {1, 2, 2, 3};
dict<string, int> scores = {"ada": 10, "grace": 12};

io.println(nums.length());   # 3
io.println(ids.length());    # 3 (duplicates removed)
io.println(scores.length()); # 2
```

Use `isEmpty()` for emptiness checks. It communicates intent better than
comparing `length()` to zero:

```gb
if (scores.isEmpty()) {
    io.println("no scores yet");
}
```

On lists, `count(fn)` means "count matching elements", not "return the total
size":

```gb
list<int> nums = [1, 2, 3, 4, 5, 6];
io.println(nums.length()); # 6
io.println(nums.count(func(int n): bool { return n % 2 == 0; })); # 3
```

The `collections` module also provides `collections.length(value)` and
`collections.isEmpty(value)` helpers when writing generic collection-oriented
code. Both accept a list, dict, set, string or bytes value; a string counts
characters and bytes count bytes. `collections.contains(collection, value)`
checks list or set membership, dict key presence, a substring, or a byte
subsequence (the needle must then be bytes).

## `collections` Module

Import `collections` for higher-level algorithms over any collection type.

Size and membership:

- `length(value)`, `isEmpty(value)`, `contains(value, needle)`

Transformations:

- `map`, `filter`, `reduce`, `flatMap`, `scan`, `enumerate`
- `reverse`, `sort`, `sorted`, `join`
- `flatten`, `unique`, `uniqueBy`, `groupBy`
- `chunk`, `windowed`, `partition`
- `takeWhile`, `dropWhile`

Searching:

- `find`, `findLast`, `any`, `all`, `indexBy`, `containsBy`
- `binarySearch`, `lowerBound`, `upperBound`

Ranking and statistics:

- `minBy`, `maxBy`, `sortBy`, `topBy`, `topK`, `bottomK`
- `sumBy`, `averageBy`, `frequencies`, `mode`

Set-style helpers:

- `difference`, `intersection`
- `differenceBy`, `intersectionBy`
- `zip`, `zipWith`, `unzip`

Graph and tree algorithms:

- `bfs(graph, start)` - breadth-first traversal; returns visited nodes in BFS order
- `dfs(graph, start)` - depth-first traversal; returns visited nodes in DFS order
- `topologicalSort(graph)` - Kahn's algorithm; returns nodes in topological order or errors on cycle
- `shortestPath(graph, start, end)` - unweighted BFS shortest path; returns node list or `null`

`graph` is a `dict` mapping each node to its list of neighbors (adjacency list).
Each function also has a dictionary method form with the graph argument
omitted, such as `graph.bfs(start)`.

<!-- doctest:run -->
```gb
import collections;
import io;

let graph = {
    "a": ["b", "c"],
    "b": ["d"],
    "c": ["d"],
    "d": [],
};

io.println("${collections.bfs(graph, "a")}");              # ["a", "b", "c", "d"]
io.println("${collections.dfs(graph, "a")}");              # ["a", "b", "d", "c"]
io.println("${collections.topologicalSort(graph)}");       # ["a", "b", "c", "d"]
io.println("${collections.shortestPath(graph, "a", "d")}"); # ["a", "b", "d"]
io.println(graph.bfs("a") == collections.bfs(graph, "a"));
io.println(graph.dfs("a") == collections.dfs(graph, "a"));
io.println(graph.topologicalSort() == collections.topologicalSort(graph));
io.println(graph.shortestPath("a", "d") == collections.shortestPath(graph, "a", "d"));
io.println(graph.shortestPath("d", "a"));
```

```text
["a", "b", "c", "d"]
["a", "b", "d", "c"]
["a", "b", "c", "d"]
["a", "b", "d"]
true
true
true
true
null
```

Lazy helpers:

- `range(start, end, step)` - lazy, exclusive end (the eager builtins are the
  inclusive `range` and the exclusive `zrange`; see chapter 4)
- `take(iterable, count)`
- `lazyMap`, `lazyFilter`

```gb
import collections;
import io;

let users = [
    {"name": "Ada", "score": 10},
    {"name": "Grace", "score": 12},
];

let top = collections.maxBy(users, func(dict<string, any> user): int { return user["score"]; });

io.println(top["name"]);  # Grace
```

Range iteration:

```gb
for (i in collections.range(0, 5, 1)) {
    io.println(i);
}
```

## `deque.Deque<T>` (1.6.0)

A double-ended queue with amortised O(1) push / pop at both ends.
Backed by a ring buffer that doubles in capacity when full.

For concurrent use, see [Sharing mutable collections](08-collections.md#sharing-mutable-collections).

```gb
import deque;
import io;

let d = deque.Deque<int>();
d.pushBack(1);
d.pushBack(2);
d.pushBack(3);
d.pushFront(0);
io.println(d.popFront());   # 0
io.println(d.popBack());    # 3
io.println(d.toList());     # [1, 2]
```

### Operations

| Method | Returns | Complexity | Description |
|--------|---------|------------|-------------|
| `pushFront(value)` | `void` | Amortised O(1) | Insert at the front. |
| `pushBack(value)` | `void` | Amortised O(1) | Insert at the back. |
| `popFront()` | `T` | O(1) | Remove and return the front element. Throws `ValueError` on empty. |
| `popBack()` | `T` | O(1) | Remove and return the back element. Throws `ValueError` on empty. |
| `peekFront()` | `T` | O(1) | Return the front element without removing it. Throws `ValueError` on empty. |
| `peekBack()` | `T` | O(1) | Return the back element without removing it. Throws `ValueError` on empty. |
| `get(i)` | `T` | O(1) | Element at logical position `i` (0 = front; negative counts from the back). Throws `ValueError` on out-of-range. |
| `length()` | `int` | O(1) | Number of elements currently in the deque. |
| `isEmpty()` | `bool` | O(1) | True when the deque holds no elements. |
| `clear()` | `void` | O(cap) | Discard every element. |
| `toList()` | `list<T>` | O(n) | Snapshot in front-to-back order. |

The deque implements the iterator protocol so it slots into
`for` loops directly:

```gb
let d = deque.Deque<string>();
d.pushBack("a");
d.pushBack("b");
d.pushBack("c");
for (s in d) {
    io.println(s);   # a, b, c
}
```

Mutating the deque during iteration is not supported (the cursor
is shared with the deque); snapshot with `toList()` first if you
need that pattern.

### Common patterns

**FIFO queue**: `pushBack` to enqueue, `popFront` to dequeue.
**LIFO stack**: `pushBack` to push, `popBack` to pop.
**Sliding window**: `pushBack` new elements, `popFront` to drop
the oldest when the window is full.

```gb
import deque;
import io;

# Last-N rolling buffer
let recent = deque.Deque<int>();
let windowSize = 3;
for (int v in [10, 20, 30, 40, 50]) {
    recent.pushBack(v);
    if (recent.length() > windowSize) {
        recent.popFront();
    }
}
io.println(recent.toList());   # [30, 40, 50]
```

## `priorityq.PriorityQueue<T>` (1.6.0)

A binary min-heap-backed priority queue. The smallest-by-order
element is always at the head; `pop()` and `peek()` return it.

For concurrent use, see [Sharing mutable collections](08-collections.md#sharing-mutable-collections).

```gb
import priorityq;
import io;

let q = priorityq.PriorityQueue<int>();
q.push(3);
q.push(1);
q.push(2);
io.println(q.pop());   # 1
io.println(q.pop());   # 2
io.println(q.pop());   # 3
```

Without a comparator, elements are ordered by Geblang's `<`
operator (works for `int`, `float`, `decimal`, `string`). For
custom types or reverse order, pass a comparator
`func(T, T): int` that returns `< 0`, `0`, or `> 0`:

```gb
let highestFirst = priorityq.PriorityQueue<int>(func(int a, int b): int { return b - a; });
highestFirst.push(1);
highestFirst.push(7);
highestFirst.push(3);
io.println(highestFirst.pop());   # 7

class Job {
    string name;
    int priority;
    func Job(string name, int priority) {
        this.name = name;
        this.priority = priority;
    }
}

let byPriority = priorityq.PriorityQueue<Job>(
    func(Job a, Job b): int { return a.priority - b.priority; }
);
```

### Operations

| Method | Returns | Complexity | Description |
|--------|---------|------------|-------------|
| `push(value)` | `void` | O(log n) | Inserts value and re-heapifies. |
| `pop()` | `T` | O(log n) | Removes and returns the smallest element. Throws `ValueError` on empty. |
| `peek()` | `T` | O(1) | Returns the smallest element without removing it. Throws `ValueError` on empty. |
| `length()` | `int` | O(1) | Number of elements currently in the queue. |
| `isEmpty()` | `bool` | O(1) | True when the queue holds no elements. |
| `pushPop(value)` | `T` | O(log n) | Single-pass push-then-pop. Cheaper than separate calls when the inserted value would immediately become the new head; common in top-K and merge-K patterns. |
| `drain()` | `list<T>` | O(n log n) | Pops every element in priority order and returns them as a sorted list, leaving the queue empty. |
| `clear()` | `void` | O(1) | Discards every element without yielding them. |

### Common patterns

**Top-K largest values**: keep a min-heap of size K. For each
incoming value, `pushPop` it; when the queue size exceeds K, the
result is the new minimum being displaced. Total cost
O(n log K) instead of O(n log n).

```gb
import priorityq;
import io;

func topK<T>(list<T> values, int k): list<T> {
    let q = priorityq.PriorityQueue<T>();
    for (v in values) {
        if (q.length() < k) {
            q.push(v);
        } else if (v > q.peek()) {
            q.pushPop(v);
        }
    }
    return q.drain();
}

io.println(topK([5, 2, 9, 1, 7, 3, 8, 4, 6], 3));   # [7, 8, 9]
```

**Heap-sort** is a one-liner: push everything, then `drain()`.

## `lrucache.LruCache<K, V>` (1.6.0)

A least-recently-used cache backed by a doubly-linked list and a
dict for O(1) `get`, `put`, and eviction. Optional time-to-live
expires entries lazily on access.

For concurrent use, see [Sharing mutable collections](08-collections.md#sharing-mutable-collections).

```gb
import lrucache;
import io;

let c = lrucache.LruCache<string, int>(100);   # capacity = 100
c.put("a", 1);
c.put("b", 2);
io.println(c.get("a"));    # 1 - now most recent

let withTtl = lrucache.LruCache<string, int>(100, 60);   # 60s expiry
```

`get(key)` returns `null` on a miss (or on a hit whose entry has
expired). Pair with `has(key)` when you need to distinguish a
stored-null value from an absent key, but note `has` does NOT
bump the entry to most-recent.

### Operations

| Method | Returns | Complexity | Description |
|--------|---------|------------|-------------|
| `get(key)` | `?V` | O(1) | Returns the value and bumps to most-recent. Null on miss or expired. |
| `put(key, value)` | `void` | O(1) | Stores value. Updates and bumps if present; evicts the LRU when at capacity. |
| `delete(key)` | `bool` | O(1) | Removes the entry. True if a removal happened, false if absent. |
| `has(key)` | `bool` | O(1) | Membership check. Does NOT bump LRU order. Drops expired entries lazily. |
| `length()` | `int` | O(1) | Number of entries currently held. |
| `capacity()` | `int` | O(1) | Configured maximum entry count. |
| `isEmpty()` | `bool` | O(1) | True when the cache is empty. |
| `clear()` | `void` | O(n) | Discards every entry. Stats counters are preserved. |
| `keys()` | `list<K>` | O(n) | MRU-to-LRU order. Does not affect access ordering. |
| `values()` | `list<V>` | O(n) | MRU-to-LRU order. Does not affect access ordering. |
| `stats()` | `dict<string, int>` | O(1) | Lifetime counters: `{hits, misses, evictions, expirations}`. |

### TTL behaviour

The `ttlSeconds` constructor argument sets a uniform expiry for
every entry. Expiry is checked lazily: a `get` on an expired
entry counts as a miss, increments the `expirations` counter,
and drops the entry from the cache. A `has` on an expired entry
returns `false` and likewise drops it. No background scan walks
the cache; entries only leave on access or on capacity-eviction.

### Common patterns

**Memoising an expensive call**:

Fragment: provide `func doExpensiveWork(string input): int`. The wrapper
caches successful results by input and returns the cached value on later
calls.

```gb
import lrucache;

let memo = lrucache.LruCache<string, int>(1000);

func expensive(string input): int {
    let cached = memo.get(input);
    if (cached != null) {
        return cached;
    }
    let result = doExpensiveWork(input);
    memo.put(input, result);
    return result;
}
```

**Tuning capacity from stats**:

```gb
let s = memo.stats();
let ratio = (s["hits"] as float) / ((s["hits"] + s["misses"]) as float);
log.info("cache hit ratio: " + (ratio as string));
```

## `seq.Stream<T>` (1.9.0)

> This is the successor to the earlier [`streams.Stream`](#streams-module-106);
> prefer `seq.Stream` for new code.

`seq.stream(source)` wraps any iterable (list, set, range, or
generator) in a lazy, single-use fluent pipeline. Intermediate
operations such as `map`, `filter`, and `take` build a generator chain
without consuming input. A terminal operation pulls values through that
chain without intermediate lists. `sorted` and `sortedBy` are exceptions:
they immediately consume and buffer all upstream values. Use lazy transforms
and bounded terminal operations for huge or infinite sources; sorting needs
finite input.

```gb
import seq;

let total = seq.stream([1, 2, 3, 4, 5, 6])
    .filter(func(any n): bool { return (n as int) % 2 == 0; })
    .map(func(any n): any { return (n as int) * (n as int); })
    .sum();                       # 56, no intermediate lists

# Short-circuits: first() pulls a single element from a million-long range.
let firstDoubled = seq.stream(1..1000000)
    .map(func(any n): any { return (n as int) * 2; })
    .first();                     # 2
```

A stream is consumed by its terminal operation; build a new stream
(or reuse the source) to iterate again. `seq.Stream(source)` is the
constructor behind `seq.stream`.

**Intermediate** (lazy, return a new `Stream`): `map(fn)`,
`filter(fn)`, `flatMap(fn)`, `take(n)`, `drop(n)`, `takeWhile(fn)`,
`dropWhile(fn)`, `distinct()`, `peek(fn)`.

**Buffering** (immediately consume input, return a new `Stream`):
`sorted(compare?)`, `sortedBy(keySelector, descending?)`. Upstream callbacks
run during the sorting call, before a later terminal operation:

<!-- doctest:run -->
```gb
import io;
import seq;

let pipeline = seq.stream([3, 1]).peek(func(any value): void {
    io.println(value);
});
let ordered = pipeline.sorted();
io.println("sorting complete");
io.println(ordered.toList());
```

```text
3
1
sorting complete
[1, 3]
```

**Terminal** (consume the pipeline): `toList()`, `toSet()`,
`forEach(fn)`, `count()`, `reduce(initial, fn)`, `first()`,
`firstOr(fallback)`, `find(fn)`, `any(fn)`, `all(fn)`, `none(fn)`,
`sum()`, `min(compare?)`, `max(compare?)`, `join(separator)`.

`sorted`, `min`, and `max` take an optional comparator: omit it for
natural order, or pass a less-than predicate `(a, b) -> bool` or a
three-way comparator `(a, b) -> int`.

This is the lazy counterpart to the eager `collections` module and the
built-in list methods: reach for a `seq.Stream` when you are chaining
several transformations, working with a large or unbounded source, or
want to stop early.

## `streams` Module (1.0.6)

`streams.Stream` wraps any iterable (list, set, generator, range, or
another class with the 1.0.6 iterator protocol) in a fluent,
lazy-by-default pipeline. Intermediate ops return a new Stream that
pulls values on demand; terminal ops drive the pipeline and produce
a value.

> See also the newer [`seq.Stream`](#seqstreamt-190) (1.9.0), a wider
> fluent pipeline with more operations (`flatMap`, `distinct`, `sorted`,
> `min` / `max`, `join`, and short-circuiting terminals).

| Intermediate (returns Stream) | Effect |
| --- | --- |
| `map(fn)` | Apply `fn` to every value |
| `filter(fn)` | Keep values where `fn(x)` is true |
| `take(n)` | Yield at most the first `n` values |

| Terminal (drives the pipeline) | Result |
| --- | --- |
| `toList()` | `list<any>` of all values |
| `toSet()` | `set<any>` of all values (duplicates collapse) |
| `count()` | Number of values |
| `first()` | First value or `null` when empty |
| `reduce(initial, fn)` | Left fold using `fn(acc, value)` |
| `forEach(fn)` | Invoke `fn(value)` for each value |
| `anyMatch(fn)` | True when any value satisfies `fn` |
| `allMatch(fn)` | True when every value satisfies `fn` (vacuously true for empty) |

`streams.of(source)` builds a Stream. Streams implement `__iter()` so
they slot into `for-in` loops and `iterable<T>` parameters without
materialising.

```gb
import streams;
import collections;
import io;

let sumOfSquares = streams.of([1, 2, 3, 4, 5])
    .map(func(int x): int { return x * x; })
    .reduce(0, func(int a, int b): int { return a + b; });
io.println(sumOfSquares);  # 55

let firstThreeMultiplesOf7 = streams.of(collections.range(1, 100))
    .filter(func(int x): bool { return x % 7 == 0; })
    .take(3)
    .toList();
io.println(firstThreeMultiplesOf7);  # [7, 14, 21]
```

For loops that need an element index, see [control flow](../04-control-flow.md).
