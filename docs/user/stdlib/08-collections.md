# Collections

<!-- docsite:nav-after 00-index.md -->

## Choosing a collection or stream

| Surface | Use it for |
|---------|------------|
| Built-in `list`, `dict`, and `set` | In-memory data and direct collection operations. List transforms such as `map` and `filter` produce their results immediately. |
| `collections` functions | Algorithms called as functions, including graph traversal and lazy iterable helpers. |
| `seq.Stream<T>` via `seq.stream(source)` | New fluent pipelines over iterable values. Most transforms are lazy; `sorted` and `sortedBy` immediately consume and buffer their input. Build a fresh pipeline for another traversal. |
| `streams.Stream` via `streams.of(source)` | The earlier iterable pipeline API, with a smaller set of operations. Reuse depends on whether its underlying source is reusable; a generator source can be consumed. |
| `streams.IOStream` via `streams.open` or `streams.memory` | Reading and writing text or bytes through an I/O handle. This is an I/O abstraction, separate from the two value-pipeline classes. |

For new value pipelines, prefer [`seq.Stream`](#seqstreamt-190). For file,
buffer, and socket I/O, see the [stream protocol](01-io.md#stream-protocol-streams-module).

## Counting Collections

Use `length()` to get the size of a built-in collection:

```gb
import io;

list<int> nums = [1, 2, 3];
set<int> ids = {1, 2, 2, 3};
dict<string, int> scores = {"ada": 10, "grace": 12};

io.println(nums.length());   # 3 elements
io.println(ids.length());    # 3 unique elements
io.println(scores.length()); # 2 key/value entries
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

## Built-In List Methods

Lists are mutable, ordered sequences with reference semantics: assigning a list
to another variable, passing it to a function, or storing it in a field shares
the same underlying list. In-place mutations are visible through every
reference. Assigning a new list to a variable rebinds only that variable:
after `let z = x; x = [];`, `z` still holds the original list. Use an in-place
method such as `x.clear()` to change the list every reference sees.

Mutation methods work in place (1.16.0):

- **In-place methods returning the receiver** mutate the list and return it,
  so calls chain and aliases see the change. These are `push`, `pop`,
  `prepend`, `unshift`, `insert`, `fill`, `removeAt`, `remove`, `reverse`,
  `sort`, and `sortBy`. Growth methods amortise like a dynamic array: a `push`
  loop is O(1) per element.
- **In-place methods returning `null`**: `set`, `append`, `extend`, and
  `clear`, plus index assignment (`xs[0] = v`).
- **Copy-and-return methods** allocate a new list and leave the receiver
  unchanged: `reversed`, `sorted`, `copy`, `deepCopy`, `concat`, `slice`,
  `map`, `filter`, and the other transforms. Use `xs.copy().sortBy(...)`
  when you need a sorted copy keyed by a selector.

All in-place mutators raise `ImmutableError` on a frozen list.

Generic annotations such as `list<int>` are checked when values cross typed
declarations, calls, returns and casts. The first validation establishes a
backing type shared by all aliases, including aliases held in `any`. Mutators
check incoming values against that type and raise `TypeError` on mismatch.
Nested concrete collections receive the same protection.

Covariant passing remains supported: a `list<Dog>` can be passed as
`list<Animal>`, but inserting a Cat through the Animal reference raises
`TypeError`. Wider annotations do not replace the backing type;
`reflect.typeBindings` reports that original type. `copy`, `deepCopy`, `sorted`,
`reversed`, `slice` and frozen snapshots preserve it. Transforms that can change
element types, such as `map` and `concat`, produce unconstrained collections.

The initial validation scans the contents. Later compatible boundaries compare
type metadata, independent of the collection's length. Explicitly dynamic
collections remain dynamic: `list<any>` accepts mixed values, and passing it
as `list<int>` validates its current contents without restricting later writes.
Such dynamic-to-specific boundaries retain content scans, including when a
nested collection remains dynamic.

A protected nested collection only accepts children that can retain its
required type. For example, inserting a `list<any>` into an established
`list<list<int>>` raises `TypeError`, even if the child's current values are
integers. An untyped child containing integers can be validated and bound on
insertion instead.

### Inspection

| Method | Returns | Description |
|--------|---------|-------------|
| `length()` | `int` | Number of elements |
| `isEmpty()` | `bool` | `true` when the list has no elements |
| `get(index)` | `?T` | Element at `index` (negative = from end), or `null` when out of range |
| `first()` | `T\|null` | First element, or `null` if empty |
| `last()` | `T\|null` | Last element, or `null` if empty |
| `contains(value)` | `bool` | `true` when `value` is in the list |
| `indexOf(value)` | `int` | First index of `value`, or `-1` if absent |
| `lastIndexOf(value)` | `int` | Last index of `value`, or `-1` if absent |
| `toList()` | `list<T>` | The receiver itself; mutations through the result affect the original list |
| `search(value)` | `list<int>` | Every index whose element equals `value`, or where the callable `value` returns true |
| `searchPattern(pattern)` | `list<int>` | Every index whose string element matches `pattern` |

```gb
import io;

list<int> a = [10, 20, 30, 40, 50];
io.println(a.length());     # 5
io.println(a.isEmpty());    # false
io.println(a.get(0));       # 10
io.println(a.get(-1));      # 50
io.println(a.first());      # 10
io.println(a.last());       # 50
io.println(a.contains(30)); # true
io.println(a.indexOf(30));  # 2
io.println([1, 2, 1].lastIndexOf(1)); # 2
```

`contains`, `indexOf`, `lastIndexOf`, `search`, `remove`, `unique`,
`uniqueBy`, `containsBy`, `dict.search`, `collections.contains` and the `in`
operator compare with `==`: an object whose class defines `__eq` is compared
through it. `__eq` is called on the stored element (on the left operand for
`in`) in list order; `contains`, `indexOf`, `lastIndexOf` (which scans from the
end) and `in` stop at the first match. An error thrown by `__eq` propagates to
the caller.

`search` returns *all* matching indices (the "find every" counterpart to
`indexOf`), and accepts a predicate as well as a value:

```gb
io.println([1, 0, 1, 0, 1].search(1));                      # [0, 2, 4]
io.println([3, 8, 1, 9].search(func(int n): bool { return n > 4; }));  # [1, 3]
io.println(["foo", "bar", "baz"].searchPattern("^ba"));     # [1, 2]
```

### Slicing

`slice(int start)` and `slice(int start, int end)` extract a sub-list by index.  Negative indices count from
the end.  The original list is not modified.

```gb
import io;

list<int> a = [1, 2, 3, 4, 5];
io.println(a.slice(1, 3));  # [2, 3]
io.println(a.slice(2));     # [3, 4, 5]
io.println(a.slice(-2));    # [4, 5]
io.println(a.slice(1, -1)); # [2, 3, 4]
```

Lists and strings also support Python-style slicing syntax. The bounds
are exclusive on the right:

```gb
list<int> a = [1, 2, 3, 4, 5];
io.println(a[1:3]);  # [2, 3]
io.println(a[:3]);   # [1, 2, 3]
io.println(a[2:]);   # [3, 4, 5]
io.println(a[:]);    # [1, 2, 3, 4, 5]
io.println("hello"[1:4]); # ell
```

A third bound is the step: `x[start:end:step]`. A negative step walks
backwards, so `x[::-1]` reverses (on both lists and strings):

```gb
list<int> a = [1, 2, 3, 4, 5];
io.println(a[::2]);    # [1, 3, 5]   (every second element)
io.println(a[::-1]);   # [5, 4, 3, 2, 1]   (reversed)
io.println(a[1:5:2]);  # [2, 4]
io.println("geblang"[::-1]); # gnalbeg
```

### Mutation

**In-place** (mutate the receiver, return `null`):

| Method | Returns | Description |
|--------|---------|-------------|
| `set(index, value)` | `null` | Replace element at `index`. Equivalent to `xs[index] = value` |
| `append(value)` | `null` | Append `value` to the end. Amortised O(1); aliases share the growth |
| `extend(other)` | `null` | Append every element of `other` |
| `clear()` | `null` | Empty the list |

**In-place, returning the receiver** (1.16.0):

| Method | Returns | Description |
|--------|---------|-------------|
| `push(value)` | `list<T>` | Append `value`; returns the same list |
| `fill(value, count)` | `list<T>` | Append `count` copies of `value`; returns the same list (`count` must be `>= 0`) |
| `pop()` | `list<T>` | Remove the last element (no-op when empty) |
| `shift()` | `list<T>` | Remove the first element (no-op when empty) (1.35.0) |
| `prepend(value)` | `list<T>` | Insert `value` at the front |
| `unshift(value)` | `list<T>` | Alias for `prepend` |
| `insert(index, value)` | `list<T>` | Insert `value` before `index` |
| `removeAt(index)` | `list<T>` | Remove the element at `index`; an index past either end throws `list index out of range` |
| `remove(value)` | `list<T>` | Remove the first occurrence of `value`; no-op if absent |

**In-place, returning the removed element** (1.35.0):

| Method | Returns | Description |
|--------|---------|-------------|
| `takeFirst()` | `T` | Remove and return the first element; `ValueError` when empty |
| `takeLast()` | `T` | Remove and return the last element; `ValueError` when empty |
| `takeAt(index)` | `T` | Remove and return the element at `index` (negative counts from the end); out-of-range is an error |

Use these when you need the value, and `pop()` / `shift()` / `removeAt()` when
you want the list back for chaining. All of them raise `ImmutableError` on a
frozen list.

```gb
list<string> queue = ["a", "b", "c"];
string next = queue.takeFirst();   # "a"; queue is ["b", "c"]
string tail = queue.takeLast();    # "c"; queue is ["b"]
```

**Copy-and-return** (allocate a new list; receiver unchanged):

| Method | Returns | Description |
|--------|---------|-------------|
| `copy()` | `list<T>` | New list with the same elements (shallow copy) |
| `deepCopy()` | `list<T>` | New list with nested containers and objects cloned recursively |
| `reversed()` | `list<T>` | New list with elements in reverse order |
| `sorted()` | `list<T>` | Sorted copy |
| `sorted(func compare)` | `list<T>` | Sorted copy using `compare` |

```gb
import io;

list<string> words = ["a", "b", "c"];

# In-place: mutates and returns null.
words.append("d");
io.println(words);          # ["a", "b", "c", "d"]
words.extend(["e", "f"]);
io.println(words);          # ["a", "b", "c", "d", "e", "f"]
words.set(0, "z");
io.println(words);          # ["z", "b", "c", "d", "e", "f"]

# push mutates in place and returns the receiver, so it chains.
let same = words.push("g");
io.println(words);          # ["z", "b", "c", "d", "e", "f", "g"]
io.println(same);           # ["z", "b", "c", "d", "e", "f", "g"] (alias of words)
words.push("h").push("i");
io.println(words.length()); # 9

# Aliases see in-place mutations.
let alias = words;
words.append("X");
io.println(alias.last());   # X

# Copy first when you need to keep the original.
let snapshot = ["a", "b"];
let extendedCopy = snapshot.copy().push("c");
io.println(snapshot);       # ["a", "b"]
io.println(extendedCopy);   # ["a", "b", "c"]

# clear empties the list (and every alias of it).
words.clear();
io.println(words);          # []
```

### Ordering And Transformation

| Method | Returns | Description |
|--------|---------|-------------|
| `reverse()` | `list<T>` | Reverse in place; returns the receiver |
| `reversed()` | `list<T>` | New reversed list; receiver unchanged |
| `sort()` | `list<T>` | Sort in place in natural order; returns the receiver |
| `sort(func compare)` | `list<T>` | Sort in place with `(a,b)->bool` less-than or `(a,b)->int` comparator (`null` means natural order); returns the receiver |
| `sorted()` | `list<T>` | Sorted copy; receiver unchanged |
| `sorted(func compare)` | `list<T>` | Sorted copy using `compare` (same forms as `sort`); receiver unchanged |
| `sortBy(func key)` | `list<T>` | Sort in place by the `key` function; returns the receiver |
| `sortBy(func key, bool descending)` | `list<T>` | Same, descending when `descending` is `true` |
| `binarySearch(value)` | `int` | Index of `value` in a sorted list, or -1 |
| `binarySearchBy(key, target)` | `int` | Index whose `key` equals `target` in a list sorted by it, or -1 |
| `concat(other)` | `list<T>` | New list with `other` appended |
| `join(separator)` | `string` | Elements joined into a string with `separator` |
| `flatten()` | `list<any>` | Flatten one level of nesting |
| `unique()` | `list<T>` | New list with duplicate values removed |
| `difference(other)` | `list<T>` | New list of elements not present in `other`; preserves receiver order and duplicates |
| `intersection(other)` | `list<T>` | New list of elements also present in `other`; preserves receiver order and duplicates |

`difference` and `intersection` take another list and leave both inputs
unchanged. They test membership rather than subtracting duplicate counts.
Elements match exactly when `==` says they are equal: `1`, `1.0` and
`1.0 as float` match, `NaN` matches nothing, and a class instance is compared
with its class's `__eq` (declared, inherited or an interface default) or,
without one, by class and field values. `frequencies`, `mode`, `differenceBy`
and `intersectionBy` use the same matching. Elements whose class defines
`__eq` are compared one by one, so large lists of them are slower than lists
of plain values.
`toList()` returns an alias; use `copy()` for a shallow snapshot.

<!-- doctest:run -->
```gb
import io;

list<int> values = [3, 1, 3, 2];
io.println(values.difference([2]));
io.println(values.intersection([3, 2]));
let alias = values.toList();
alias.push(4);
io.println(values);
```

```text
[3, 1, 3]
[3, 3, 2]
[3, 1, 3, 2, 4]
```

```gb
import io;

list<int> a = [3, 1, 4, 1, 5, 9, 2, 6];
io.println(a.reverse());        # [6, 2, 9, 5, 1, 4, 1, 3]
io.println(a.sorted());         # [1, 1, 2, 3, 4, 5, 6, 9]
io.println(a.unique());         # [6, 2, 9, 5, 1, 4, 3]  (a was reversed in place above)

list<string> words = ["hello", "world", "foo"];
io.println(words.join(", "));   # hello, world, foo
io.println(words.join(""));     # helloworldfoo

list<int> b = [1, 2, 3];
list<int> c = [4, 5, 6];
io.println(b.concat(c));        # [1, 2, 3, 4, 5, 6]

let nested = [[1, 2], [3, [4, 5]]];
io.println(nested.flatten());   # [1, 2, 3, [4, 5]]  (one level)
```

`sort` and `sorted` accept an optional callback. It may be either a
**less-than predicate** `func(a, b): bool` (returns `true` when `a` sorts
before `b`) or a **three-way comparator** `func(a, b): int` (negative when
`a` sorts before `b`, like `string.compare`). Without a callback, the natural
order is used (numeric ascending, lexicographic for strings). The sort is
stable.

```gb
import io;

list<int> nums = [3, 1, 4, 1, 5];

# Less-than predicate, descending: "a comes before b when a is larger".
io.println(nums.sorted(func(int a, int b): bool { return a > b; }));  # [5, 4, 3, 1, 1]

# Three-way comparator: pass string.compare straight in.
list<string> names = ["banana", "apple", "cherry"];
io.println(names.sort(string.compare));   # ["apple", "banana", "cherry"]

# Equivalent descending: sort ascending, then reverse (or names[::-1]).
io.println(nums.sorted().reverse());      # [5, 4, 3, 1, 1]
```

For key-driven sorting prefer `sortBy(selector)`: it computes each key once
per element rather than on every comparison. Pass `true` as a second argument
to sort descending.

```gb
import io;

list<dict<string, any>> users = [
    {"name": "Grace", "age": 85},
    {"name": "Ada", "age": 36},
];
let byAge = users.sortBy(func(dict<string, any> u): any { return u["age"]; });
io.println(byAge[0]["name"]);                 # Ada

let oldest = users.sortBy(func(dict<string, any> u): any { return u["age"]; }, true);
io.println(oldest[0]["name"]);                # Grace
```

To search a sorted list, `binarySearch(value)` returns the index of `value`
(or -1), and `binarySearchBy(selector, targetKey)` does the same for a list
sorted by a key. `lowerBound(value)` / `upperBound(value)` give insertion
points.

### Functional Operations

| Method | Returns | Description |
|--------|---------|-------------|
| `map(transform)` | `list<U>` | Apply `transform` to each element; collect results |
| `filter(predicate)` | `list<T>` | Keep elements for which `predicate` returns `true` |
| `reduce(combine, initial)` | `U` | Fold elements left to right with `combine(acc, element)` |
| `find(predicate)` | `T\|null` | First element matching `predicate`, or `null` |
| `findLast(predicate)` | `T\|null` | Last element matching `predicate`, or `null` |
| `any(predicate)` | `bool` | `true` when at least one element matches `predicate` |
| `all(predicate)` | `bool` | `true` when every element matches `predicate` |
| `count(predicate)` | `int` | Count of elements matching `predicate` |
| `enumerate()` | `list<list<any>>` | Pair each element with its index: `[[0, x0], [1, x1], ...]` |
| `flatMap(transform)` | `list<U>` | Map each element to a list, then concatenate (`transform` must return a list) |
| `takeWhile(predicate)` | `list<T>` | Leading elements while `predicate` holds; stops at the first failure |
| `dropWhile(predicate)` | `list<T>` | Remaining elements after the leading run where `predicate` holds |
| `scan(initial, combine)` | `list<U>` | Running fold: `initial` followed by each successive accumulation |

A predicate (the `fn` passed to `filter`, `find`, `findLast`, `any`, `all`,
`count`, `partition`, `takeWhile`, `dropWhile`, `indexBy`, or a callable
`search`) must return `bool`. Any other result raises a `TypeError` naming the
method, for example `list.all predicate must return bool, got int`.

```gb
import io;

list<int> nums = [1, 2, 3, 4, 5, 6];

let doubled = nums.map(func(int x): int { return x * 2; });
io.println(doubled);  # [2, 4, 6, 8, 10, 12]

let evens = nums.filter(func(int x): bool { return x % 2 == 0; });
io.println(evens);    # [2, 4, 6]

let sum = nums.reduce(func(int acc, int x): int { return acc + x; }, 0);
io.println(sum);      # 21

let first_even = nums.find(func(int x): bool { return x % 2 == 0; });
io.println(first_even); # 2

io.println(nums.any(func(int x): bool { return x > 5; }));  # true
io.println(nums.all(func(int x): bool { return x > 0; }));  # true
io.println(nums.count(func(int x): bool { return x % 2 == 0; })); # 3

let pairs = nums.flatMap(func(int x): list<int> { return [x, x * x]; });
io.println(pairs);  # [1, 1, 2, 4, 3, 9, 4, 16, 5, 25, 6, 36]

io.println(nums.takeWhile(func(int x): bool { return x < 4; }));  # [1, 2, 3]
io.println(nums.dropWhile(func(int x): bool { return x < 4; }));  # [4, 5, 6]

let running = nums.scan(0, func(int acc, int x): int { return acc + x; });
io.println(running);  # [0, 1, 3, 6, 10, 15, 21]

# enumerate pairs each element with its index, for indexed iteration:
for (i, v in ["a", "b", "c"].enumerate()) {
    io.println("${i}: ${v}");   # 0: a / 1: b / 2: c
}
```

### Fold argument order

The callback always receives `(accumulator, element)`, but its position in
the call differs between APIs:

| Surface | Call order |
|---------|------------|
| List method | `values.reduce(fn, initial)` |
| `collections` function | `collections.reduce(values, fn, initial)` |
| `streams.Stream` | `streams.of(values).reduce(initial, fn)` |
| `seq.Stream` | `seq.stream(values).reduce(initial, fn)` |

All four fold left to right and return `initial` for empty input. Here each
call computes `10 - 1 - 2 - 3`:

<!-- doctest:run -->
```gb
import collections;
import io;
import seq;
import streams;

func subtract(int accumulator, int value): int {
    return accumulator - value;
}

list<int> values = [1, 2, 3];
io.println(values.reduce(subtract, 10));
io.println(collections.reduce(values, subtract, 10));
io.println(streams.of(values).reduce(10, subtract));
io.println(seq.stream(values).reduce(10, subtract));

list<int> empty = [];
io.println(empty.reduce(subtract, 10));
io.println(collections.reduce(empty, subtract, 10));
io.println(streams.of(empty).reduce(10, subtract));
io.println(seq.stream(empty).reduce(10, subtract));
```

```text
4
4
4
4
10
10
10
10
```

### Keyed Functional Helpers

These methods take a key/predicate function and operate on lists directly. Each
is also available as a top-level helper in the `collections` module (e.g.
`collections.sortBy(xs, fn)`); the instance form and the module form are
interchangeable.

| Method | Returns | Description |
|--------|---------|-------------|
| `sortBy(func key)` | `list<T>` | Sort in place by the key `key` returns for each element; returns the receiver |
| `sortBy(func key, bool descending)` | `list<T>` | Same, descending when `descending` is `true` |
| `minBy(key)` | `T\|null` | Element with the smallest key; `null` if empty |
| `maxBy(key)` | `T\|null` | Element with the largest key; `null` if empty |
| `topBy(key, k)` | `list<T>` | Top `k` elements by key (descending) |
| `topK(k)` | `list<T>` | Top `k` elements by natural ordering |
| `bottomK(k)` | `list<T>` | Bottom `k` elements by natural ordering |
| `sumBy(key)` | `int\|decimal\|float` | Sum of the numeric key for each element: `float` if any key is a float; otherwise the exact sum, as `int` when it is whole (so `1.5` + `1.5` gives `3`, and an empty list gives `0`) and `decimal` when it is not |
| `averageBy(key)` | `decimal\|null` | Exact decimal mean of the numeric key, also for a whole mean or a float key (taken at its shortest decimal spelling, as `as decimal` reads it); `null` if empty |
| `frequencies()` | `dict<any, int>` | Count of each distinct value, keyed in the order each value is first seen |
| `mode()` | `T\|null` | Most-frequent element |
| `uniqueBy(key)` | `list<T>` | Remove duplicates compared by `key(element)` (keeps first) |
| `indexBy(predicate)` | `int` | Index of the first element for which `predicate` returns `true`; `-1` if none |
| `containsBy(value, key)` | `bool` | `true` when `key(element) == value` for any element |
| `differenceBy(other, key)` | `list<T>` | Elements whose key isn't in `other`'s keys |
| `intersectionBy(other, key)` | `list<T>` | Elements whose key is in both lists |
| `zipWith(other, combine)` | `list<U>` | Pairwise combine via `combine(a, b)` |
| `binarySearch(value)` | `int` | Index of `value` in a sorted list; `-1` if absent |
| `lowerBound(value)` | `int` | First insertion index keeping a sorted list sorted |
| `upperBound(value)` | `int` | Last insertion index keeping a sorted list sorted |

`take`, `lazyMap`, and `lazyFilter` exist only in module form:
`collections.take(xs, n)`, `collections.lazyMap(xs, fn)`, and
`collections.lazyFilter(xs, fn)`, and all three produce a generator.

```gb
import io;

list<dict<string, any>> users = [
    {"name": "Ada", "age": 36},
    {"name": "Grace", "age": 85},
    {"name": "Alan", "age": 41},
];

let oldest = users.maxBy(func(dict<string, any> u): int { return u["age"] as int; });
io.println(oldest["name"]);   # Grace

let by_age = users.sortBy(func(dict<string, any> u): int { return u["age"] as int; });
io.println(by_age[0]["name"]); # Ada
```

### Grouping, Chunking, And Partitioning

| Method | Returns | Description |
|--------|---------|-------------|
| `groupBy(key)` | `dict<string, list<T>>` | Group elements by the key returned by `key`; keys follow the order each is first returned |
| `chunk(size)` | `list<list<T>>` | Split into non-overlapping sub-lists of at most `size` elements |
| `partition(predicate)` | `list<list<T>>` | `[[matching], [not-matching]]` |
| `windowed(size, step=1)` | `list<list<T>>` | Overlapping sliding windows of `size` (full windows only) |
| `zip(other)` | `list<list<any>>` | Pair elements with a second list |
| `unzip()` | `list<list<any>>` | Inverse of `zip`: a list of pairs becomes `[firsts, seconds]` |

```gb
import io;

list<string> names = ["Ada", "Alan", "Bob", "Alice"];
let by_letter = names.groupBy(func(string s): string { return s.substring(0, 1); });
io.println(by_letter["A"]);  # ["Ada", "Alan", "Alice"]
io.println(by_letter["B"]);  # ["Bob"]

list<int> nums = [1, 2, 3, 4, 5];
io.println(nums.chunk(2));   # [[1, 2], [3, 4], [5]]

let parts = nums.partition(func(int x): bool { return x % 2 == 0; });
io.println(parts[0]);  # [2, 4]
io.println(parts[1]);  # [1, 3, 5]

list<string> letters = ["a", "b", "c"];
io.println(nums.slice(0, 3).zip(letters)); # [[1, "a"], [2, "b"], [3, "c"]]

io.println(nums.windowed(2));     # [[1, 2], [2, 3], [3, 4], [4, 5]]
io.println(nums.windowed(2, 2));  # [[1, 2], [3, 4]]

let zipped = nums.slice(0, 3).zip(letters);
io.println(zipped.unzip());       # [[1, 2, 3], ["a", "b", "c"]]
```

---

## Built-In Dict Methods

Dictionaries are mutable, key-value stores. Any value can be a key, and set
elements follow the same rules:

- Scalars (`null`, `bool`, `int`, `decimal`, `float`, `string`, `bytes`) key by
  type and value. The type is part of the key, so `1`, `1.0` and
  `1.0 as float` are three different keys even though `==` calls them equal.
- Lists, dicts, sets, ranges and enum values key by their contents, taken when
  the entry is stored. Mutating a list after using it as a key does not move
  the entry: it is still found with a list equal to the old contents.
- An `@immutable` instance keys by its class and field values. The class is
  identified with its module, so two classes of the same name in different
  modules never share a key.
- Any other instance keys by identity: only that same object finds the entry,
  not another instance with equal fields.
- Functions, classes and modules key by identity.
- A list, dict, enum value or `@immutable` instance that contains itself
  cannot be a key or set element; see below.

<!-- doctest:run -->
```gb
import io;

class Point {
    int x;
    func Point(int x) {
        this.x = x;
    }
}

dict<any, string> d = {};
d[1] = "int";
d[1.0] = "decimal";
io.println(d.length());

list<int> key = [1, 2];
d[key] = "list";
key.push(3);
io.println(d.get([1, 2]));

Point p = Point(1);
d[p] = "point";
io.println(d.get(p));
io.println(d.get(Point(1)));
```

```text
2
list
point
null
```

### Inspection

| Method | Returns | Description |
|--------|---------|-------------|
| `length()` | `int` | Number of entries |
| `isEmpty()` | `bool` | `true` when the dict has no entries |
| `hasKey(key)` | `bool` | `true` when `key` exists |
| `contains(key)` | `bool` | Alias for `hasKey` |
| `keys()` | `list<K>` | All keys as a list |
| `values()` | `list<V>` | All values as a list |
| `items()` | `list<list<any>>` | All entries as `[key, value]` pairs |
| `entries()` | `list<list<any>>` | Alias for `items` |
| `search(value)` | `list<K>` | Keys whose value equals `value`, or where the callable `value` (over the value) returns true |
| `searchPattern(pattern)` | `list<K>` | Keys whose string value matches `pattern` |
| `copy()` | `dict<K, V>` | New dict with the same entries (shallow copy; preserves insertion order) |
| `deepCopy()` | `dict<K, V>` | New dict with nested containers and objects cloned recursively |

```gb
import io;

dict<string, int> d = {"a": 1, "b": 2, "c": 3};
io.println(d.length());      # 3
io.println(d.isEmpty());     # false
io.println(d.hasKey("a"));   # true
io.println(d.hasKey("z"));   # false
io.println(d.keys());        # ["a", "b", "c"]
io.println(d.values());      # [1, 2, 3]
io.println(d.items());       # [["a", 1], ["b", 2], ["c", 3]]
```

### Mutation

| Method | Returns | Description |
|--------|---------|-------------|
| `set(key, value)` | `null` | Insert or update an entry |
| `insert(key, value)` | `null` | Alias for `set` |
| `get(key)` | `V\|null` | Retrieve value by key, or `null` if absent |
| `delete(key)` | `null` | Remove an entry in place; no-op if key is absent |
| `remove(key)` | `null` | Alias for `delete` |
| `clear()` | `null` | Empty the dict in place |

All mutators write to the receiver in place; aliases of the same dict see
the change. On a frozen dict every mutation raises `ImmutableError`.

```gb
import io;

dict<string, int> d = {"x": 10};
d.set("y", 20);
io.println(d.get("y"));  # 20
d.delete("x");
io.println(d.hasKey("x")); # false
d.clear();
io.println(d.length()); # 0
```

### Combining

`merge(other)` returns a **new** dict containing all entries from both dicts.
When a key exists in both, the value from `other` wins.

```gb
import io;

dict<string, int> a = {"x": 1, "y": 2};
dict<string, int> b = {"y": 99, "z": 3};
let c = a.merge(b);
io.println(c["x"]);  # 1
io.println(c["y"]);  # 99  (b wins)
io.println(c["z"]);  # 3
```

### Selecting And Transforming

| Method | Returns | Description |
|--------|---------|-------------|
| `filter(predicate)` | `dict<K, V>` | Entries where `predicate(key, value)` returns `true` |
| `mapValues(transform)` | `dict<K, U>` | Same keys, each value replaced by `transform(value)` |
| `any(predicate)` | `bool` | `true` if `predicate(key, value)` is `true` for some entry |
| `all(predicate)` | `bool` | `true` if `predicate(key, value)` is `true` for every entry |
| `pick(keys)` | `dict<K, V>` | Only the listed keys; keys not in the dict are skipped |
| `omit(keys)` | `dict<K, V>` | Every entry except the listed keys |
| `invert()` | `dict<V, K>` | Values become keys; a duplicate value throws `ValueError` |

Each returns a new dict and keeps insertion order. `filter`, `any` and `all`
callbacks must return `bool`, like the list versions.

```gb
import io;

dict<string, int> stock = {"apple": 3, "pear": 0, "plum": 7};
io.println(stock.filter((string k, int v) => v > 0));  # {"apple": 3, "plum": 7}
io.println(stock.mapValues((int v) => v * 2));        # {"apple": 6, "pear": 0, "plum": 14}
io.println(stock.any((string k, int v) => v == 0));   # true
io.println(stock.pick(["plum", "kiwi"]));             # {"plum": 7}
io.println(stock.omit(["pear"]));                     # {"apple": 3, "plum": 7}
io.println({"a": 1, "b": 2}.invert());                # {1: "a", 2: "b"}
```

### Graph methods

An adjacency dictionary maps node keys to lists of neighboring nodes. These
methods read the graph without changing it:

| Method | Returns | Description |
|--------|---------|-------------|
| `bfs(start)` | `list<K>` | Nodes reachable from `start`, in breadth-first order |
| `dfs(start)` | `list<K>` | Nodes reachable from `start`, in depth-first order |
| `shortestPath(start, end)` | `list<K>\|null` | Shortest unweighted path, including both endpoints; `null` when unreachable |
| `topologicalSort()` | `list<K>` | Topological ordering; raises an error if the graph contains a cycle |

These are the method forms of the [graph functions](#collections-module).
Neighbor-list order determines traversal order when several nodes are reachable.

---

## Built-In Set Methods

Sets are unordered collections of unique values. Membership uses the same
rules as [dict keys](#built-in-dict-methods).

A list, dict, enum value or `@immutable` instance that contains itself, directly
or through nested values, cannot be a set element or dict key: adding or storing
one raises `ValueError: cannot use a value that contains itself as a dict key or
set element`. Looking one up with `contains`, `get` or `in` finds nothing.

An empty `{}` on its own is an empty dict. Declared with a set type, it is an
empty set of that element type, in a variable, a parameter default or a class
field:

```gb
set<string> tags = {};          # empty set; only strings may be added

func f(set<int> seen = {}): int {
    return seen.length();
}
```

### Inspection

| Method | Returns | Description |
|--------|---------|-------------|
| `length()` | `int` | Number of elements |
| `isEmpty()` | `bool` | `true` when the set has no elements |
| `contains(value)` | `bool` | `true` when `value` is a member |
| `copy()` | `set<T>` | New set with the same elements (shallow copy) |
| `deepCopy()` | `set<T>` | New set with nested containers and objects cloned recursively |
| `toList()` | `list<T>` | Members as a list |

```gb
import io;

set<string> s = {"apple", "banana", "cherry"};
io.println(s.length());           # 3
io.println(s.contains("apple"));  # true
io.println(s.contains("grape"));  # false
```

### Mutation

| Method | Returns | Description |
|--------|---------|-------------|
| `add(value)` | `set<T>` | Add `value` in place; returns the receiver (1.16.0) |
| `remove(value)` | `set<T>` | Remove `value` in place; returns the receiver (1.16.0) |

```gb
import io;

set<int> s = {1, 2, 3};
let s2 = s.add(4);
io.println(s2.contains(4));  # true
let s3 = s2.remove(2);
io.println(s3.contains(2));  # false
```

### Set Algebra

| Method | Returns | Description |
|--------|---------|-------------|
| `union(other)` | `set<T>` | Elements in either set |
| `intersection(other)` | `set<T>` | Elements in both sets |
| `difference(other)` | `set<T>` | Elements in this set but not in `other` |
| `symmetricDifference(other)` | `set<T>` | Elements in exactly one of the two sets |
| `isSubsetOf(other)` | `bool` | `true` if every element is also in `other` |
| `isSupersetOf(other)` | `bool` | `true` if every element of `other` is in this set |
| `isDisjointFrom(other)` | `bool` | `true` if the sets share no element |
| `toList()` | `list<T>` | Elements as a list (order not guaranteed) |

```gb
import io;

set<int> a = {1, 2, 3, 4};
set<int> b = {3, 4, 5, 6};

io.println(a.union(b));        # set{1, 2, 3, 4, 5, 6}
io.println(a.intersection(b)); # set{3, 4}
io.println(a.difference(b));   # set{1, 2}
io.println(b.difference(a));   # set{5, 6}

let members = a.union(b).toList();
io.println(a.symmetricDifference(b));  # set{1, 2, 5, 6}
io.println({3, 4}.isSubsetOf(a));      # true
io.println(a.isDisjointFrom({7, 8}));  # true
```

### Callbacks

| Method | Returns | Description |
|--------|---------|-------------|
| `filter(predicate)` | `set<T>` | Elements where `predicate(value)` returns `true` |
| `map(transform)` | `set<U>` | Set of `transform(value)` results; equal results collapse into one |
| `any(predicate)` | `bool` | `true` if `predicate(value)` is `true` for some element |
| `all(predicate)` | `bool` | `true` if `predicate(value)` is `true` for every element |

Callbacks see elements in the same order as `toList()`, and predicates must
return `bool`.

```gb
import io;

set<int> nums = {1, 2, 3, 4};
io.println(nums.filter((int n) => n % 2 == 0));  # set{2, 4}
io.println(nums.map((int n) => n % 2));          # set{0, 1}
io.println(nums.all((int n) => n > 0));          # true
```

### Conversion between list and set

`list as set<T>` and `set as list<T>` are explicit casts. The list-to-set
direction deduplicates (first occurrence wins); the set-to-list direction
materializes the elements in unspecified order (sets are unordered by design,
so sort if you need a deterministic result).

```gb
list<int> xs = [1, 1, 2, 3, 3, 2];
let unique = xs as set<int>;        # {1, 2, 3}
io.println(unique.length);          # 3

set<string> s = {"apple", "banana", "cherry"};
let names = s as list<string>;      # length 3; order unspecified
```

These casts mirror `set.toList()` going the other way, and de-duplicating a
list previously required `let s = {}; for (x in xs) s = s.add(x);` or
`xs.uniqueBy(x => x)`. *New in 1.0.2.*

---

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

## Values that contain themselves

A list, dict, set or instance may hold itself, directly or through other
values. `==`, `assertEquals`, `contains`, `indexOf` and the list set
operations still finish: two such values are equal when they have the same
shape and contents, and a difference anywhere makes them unequal.

Printing such a value marks the point where it repeats instead of recursing:
a list met again inside itself prints as `[...]`, a dict as `{...}` and a set
as `set{...}`. This applies to `io.println`, string interpolation, `as string`
and error messages. `dump` prints `list[...]`, `dict{...}` or `ClassName{...}`.
Only a value that contains itself is marked; one that appears twice side by
side prints in full both times.

Values nested more than 100,000 levels deep (a list holding a list holding a
list, or a long chain of objects) are walked only that far. Past the limit,
`==`, `contains`, `indexOf` and the other comparisons, using the value as a
dict key or set element, `deepCopy`, `clone.deep`, `freeze.deep` and storing
it in a `store.Store` raise `maximum nesting depth exceeded`; printing it
marks the cut like a repeat (`[...]`); `assertEquals` and
`store.compareAndSet` treat it as unequal, and `freeze.isFrozen` as not
frozen.

<!-- doctest:run -->
```gb
import io;

list<any> l = [1, "a"];
l.push(l);
io.println(l);
io.println(dump(l));

list<int> shared = [1];
io.println([shared, shared]);
```

```text
[1, "a", [...]]
list[int(1), string("a"), list[...]]
[[1], [1]]
```

## Sharing mutable collections

`deque.Deque`, `lrucache.LruCache`, and `priorityq.PriorityQueue` do not
synchronize access to their mutable fields. Keep each instance local to one
task or request, or give one owner exclusive access and communicate with it
through channels. A shared LRU cache also mutates on reads: `get` changes
recency and statistics, and expiry checks can remove entries.

Use [`store.Store`](05-async.md#sharing-state-safely-storestore) for a shared
mutable map across tasks or requests. It copies values in and out and
provides atomic operations such as `incr`, `getOrSet`, and `update`.
Separate `get` and `set` calls do not form an atomic read-modify-write;
use `update` when another task could write between them. Storing a queue or
cache object in a Store does not synchronize accesses through existing
references to that object, and Store does not supply their queue or eviction
policies.

## `deque.Deque<T>` (1.6.0)

A double-ended queue with amortised O(1) push / pop at both ends.
Backed by a ring buffer that doubles in capacity when full.

For concurrent use, see [Sharing mutable collections](#sharing-mutable-collections).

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

## `lrucache.LruCache<K, V>` (1.6.0)

A least-recently-used cache backed by a doubly-linked list and a
dict for O(1) `get`, `put`, and eviction. Optional time-to-live
expires entries lazily on access.

For concurrent use, see [Sharing mutable collections](#sharing-mutable-collections).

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

## `priorityq.PriorityQueue<T>` (1.6.0)

A binary min-heap-backed priority queue. The smallest-by-order
element is always at the head; `pop()` and `peek()` return it.

For concurrent use, see [Sharing mutable collections](#sharing-mutable-collections).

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
