# Release Notes Archive

Release notes for versions 1.40.0 through 1.46.0, kept for history. Earlier
versions are in the repository's git history. These are not part of the
published documentation site. For current
releases see the [release notes](18-release-notes.md).

## 1.46.0

### Added

- Inside generic code a type parameter can be used anywhere a class reference
  is accepted: `json.parseAs(body, T)` (and the yaml, toml and xml forms),
  `T(...)`, `reflect` functions, equality and dict keys. A binding to a generic
  class keeps its type arguments, so `T` bound to `Box<int>` builds and checks a
  `Box<int>`. A collection, union, nullable or missing binding raises a
  `TypeError` naming `T`.
- `geblang check` reports a call that can never bind a type parameter the
  function uses as a value, such as `make()` for `func make<T>(): T { return T(); }`.
- `sys.appInfo()` returns the application's `name` and `version`, the Geblang
  `runtime` version, and the bundled dependency `packages`. A built binary
  reports its own manifest; otherwise name and version come from the nearest
  `geblang.yaml`.
- The `web.session` stores take an optional `cookieName` (default `geb_sid`)
  for the session-id cookie, on both the factory functions and the store
  classes, and expose it as `store.cookieName`.

### Changed

- A built binary whose `main` takes arguments passes every argument to the
  application, including `--help`, `--version` and `--`, so an application's
  own options no longer need `-- --help`. The runtime's flags are
  `--geblang-help`, `--geblang-version` and `--geblang-notices`, recognised as
  the first argument. A binary whose `main` takes no arguments still answers
  `--help`, `-h`, `--version` and `--notices`.

### Fixed

- `reflect.className` returns an interface's declared name (it returned
  `"interface"`), and `reflect.location` returns an interface's
  `{module, line, column}` (it returned `null`), for local and imported
  interfaces on both runtimes. Older bytecode caches are rebuilt.
- Errors escaping a catch body on the VM run its finally block, including
  rethrows and failures from called code. Older bytecode caches are rebuilt.

- On the bytecode VM, explicit type arguments on a generic function with no
  parameters (`make<User>()`) are now bound inside the function; before, `T`
  was left unbound there and the arguments carried over into the next call,
  where they could bind the wrong type.
- A call with explicit type arguments is a complete operand for prefix
  operators, `await`, and arithmetic, shift and comparison operators:
  `await load<User>()`, `-f<int>(x)` and `1 + f<int>(x)` parse as calls. Before,
  `await` rejected them and the other operators read the `<` as a comparison.
- Calling a value that is not callable raises `x is not callable`, naming the
  callee, on both backends and for deferred calls too. The bytecode VM used to
  report `unknown method int.__invoke`, and a deferred call on the evaluator
  named the callee `<precomputed>`.
- When an exported `main` raises an uncaught error, the trace's `<top level>`
  frame shows the line `main` is declared on, under `geblang run` and in built
  binaries alike. Before, it showed a line from runtime-generated code that
  differed between the two.

### Documentation

- Reference signatures with optional arguments are listed as separate typed
  forms, such as `trim()` and `trim(string chars)`, instead of the `[chars]`
  bracket notation, which read like a list argument.

## 1.45.0

### Added

- `test.patch(classOrObject, methodName, replacement)` replaces an instance
  method for the current `@test` method. Patching a class covers every instance
  and inheriting subclass; patching one object covers only that object. The
  replacement receives the receiver followed by the call's arguments and runs
  for every call form, across modules, in place of the whole method including
  its decorators. Patches roll back after each test method;
  `test.restore(classOrObject, methodName)` removes one early and
  `test.restoreAll()` clears them with the mocks.

### Changed

- Faster starts with a warm bytecode cache. A cached imported module now
  loads without its source being parsed: the cache entry stores its resolved
  type signatures, its exported type aliases and fingerprints of the modules it
  read aliases from, and editing any of those files still invalidates it. Type
  aliases are read once per process rather than once per importing module, and
  stdlib directory listings are reused. A program that loads a 79-module web
  framework starts in about 0.07s instead of 0.17s. Binaries built with
  `geblang build` get the same parse-free loading from their bundled bytecode,
  and start about twice as fast. Existing cache entries are rebuilt on the
  first run after upgrading.

### Fixed

- On the bytecode VM, assigning to a field the class does not declare, or to a
  method, was silently accepted: an undeclared name became an ad-hoc field and
  a method kept its original body. It now throws `RuntimeError`
  (`unknown field Class.name`) as the evaluator always has. Classes with
  `__set` still receive undeclared writes.
- `geblang check` reports assignments to undeclared fields and to methods when
  the receiver's class is known (`Svc has no field nope`,
  `Svc.greet is a method and cannot be assigned`), including members inherited
  from a parent class in another module.

### Documentation

- The classes chapter explains that instances only have declared fields, how
  to design classes so behaviour can be swapped (interfaces, subclasses,
  `callable` fields), and when tests should use `test.patch` instead.

## 1.44.0

### Added

- Decorator arguments can name a class, interface or enum (bare, qualified or
  from-imported) or be a function literal or arrow function:
  `@Route(schema: User, retry: (int n) => n * 1000)`. Reflection returns the
  type value or callable, and behavioural decorators receive it as an argument.
  They resolve in the declaring module and are allowed on module-level
  declarations and their members.
- `Connection.queryOne(sql, args...)` runs a query and returns its first row, or
  `null`, closing the cursor before it returns.
- String validation predicates: `isDigits()`, `isAlpha()`, `isAlphanumeric()`,
  `isLower()`, `isUpper()`, `isAscii()` (ASCII-only character classes),
  `isHex()`, `isUuid()`, `isEmail()`, `isUrl()` (absolute, with scheme and
  host) and `isUtf8()`. All but `isUtf8()` are `false` for the empty string.
- `b.isUtf8()` on `bytes` reports whether `toString()` would succeed.
- String layout helpers: `words()`, `snakeCase()`, `camelCase()`, `kebabCase()`,
  `slugify()`, `center(width[, pad])` and `wrap(width)`.
- `isBetween(lo, hi)` on `int`, `float` and `decimal`; `gcd`, `lcm`, `digits`,
  `isPowerOfTwo` and `bitCount` on `int`; `isCloseTo(other, relTol, absTol)` on
  `float`.
- `b.startsWith`, `b.endsWith` and `b.indexOf` on `bytes`, taking bytes or one
  byte value like `b.contains`.
- Set comparisons `isSubsetOf`, `isSupersetOf`, `isDisjointFrom` and
  `symmetricDifference`, and set `filter`, `map`, `any` and `all`.
- Dict `filter`, `any` and `all` (callbacks take key and value), `mapValues`,
  `pick`, `omit` and `invert`.
- Named arguments on methods of strings, numbers, lists, dicts, sets, bytes and
  ranges, and on methods of native classes such as `db.Connection`, bound by the
  documented parameter names: `s.padStart(width: 5, pad: "0")`. On a receiver
  whose type is known at compile time the call compiles to a plain positional
  call. Several built-in method parameters were renamed for consistency before
  becoming nameable: `pad`, `needle`, `count`, `key`, `target`, `transform` and
  `combine`.
- A named argument that skips an optional parameter of a native function or
  built-in method fills it with its documented default
  (`datetime.make(2024, 1, 2, second: 5)`); this was a "missing argument" error.
- `process.run(cmd, args, opts)` accepts the documented options dict with `cwd`,
  `env` and `timeoutMs`.

### Fixed

- `list.sort(null)`, `list.sorted(null)` and `collections.sorted(xs, null)` sort
  in natural order; a `null` comparator threw "value is not callable".
- `db.begin(conn, null)` and `Connection.begin(null)` start a transaction without
  a deadline; a `null` timeout was rejected.
- `stats.chiSquareTest(observed, [])` treats an empty expected list as uniform,
  the same as leaving it out.
- On the VM, a deferred method call on a list, string or other built-in value
  ignored argument names and passed the values in source order.
- Editor hover no longer shows `toDecimal(places = 0)`; leaving `places` out keeps
  full precision, while `0` rounds to a whole number.

- `s.padStart(n)` and `s.padEnd(n)` return a string longer than `n` unchanged;
  they had cut it to `n` characters. A multi-character pad now repeats from its
  first character (`"x".padStart(4, "ab")` is `"abax"`), and a pad containing
  non-ASCII characters no longer produces invalid text on the VM or a
  different result on the evaluator.
- Reflection from imported code resolves entry-script decorator arguments and
  interface metadata in the entry script, including inherited methods.
- `Rows.first()`, `get(i)` and `isEmpty()` on a cursor that has not been stepped
  now read the whole result and close the cursor, returning the connection to
  the pool. Before, the cursor stayed open, so a later statement on an in-memory
  SQLite database (one connection) waited forever.
- The editor catalog types `sys.getenv` as `?string`; it returns `null` for an
  unset variable.
- The editor catalog types `db.migrate` and `Connection.migrate` as taking a
  list of `{id, sql}` dicts and returning the applied and skipped ids; it listed
  a `list<string>` argument and a `void` result. The database reference now
  documents migrations.
- `geblang fmt` keeps a dict, list or argument list broken across lines when one
  of its entries is a closure with a multi-line body; it had pulled the entries
  up onto the opening line. Closure bodies and broken arguments inside a broken
  method chain segment are now indented one level past the segment.
- `geblang fmt` keeps a collection that was broken across lines in an
  assignment statement (`x = {...}`, `out["k"] = [...]`, `y += [...]`) broken,
  and breaks an over-wide assigned call or collection, as it already did for
  `let` and `return`; it had joined them onto one line. An over-wide call with
  no arguments is no longer split as `trim(` and `)` on separate lines.
- `geblang fmt` keeps a list, dict or set broken across lines when it sits
  inside a cast (`{...} as dict<string, any>`), an operator such as `??` or
  `&&`, a ternary branch, or before a method call (`[...].length()`); it had
  joined them onto one line.
- `geblang install <url>` adds or replaces only that dependency in
  `geblang.yaml`. It had rewritten the whole file, dropping comments and keys it
  did not recognise and adding empty `workspace`, `package` and `permissions`
  blocks.
- An enum used as a value now equals itself under `==`, `is` and
  `assertEquals`, and equals the `typeof` of its variants. It compared unequal
  to itself on both runtimes.
- On the VM, `reflect.method(SomeClass, name)` finds a method inherited from a
  parent class in another module; it returned `null`. On the evaluator,
  `reflect.staticMethod` finds an inherited static method; it returned `null`.
- Field, parameter, constructor and interface reflection report invalid
  decorator arguments instead of silently omitting them. Interface parameter
  decorator references resolve in their declaring module.

### Documentation

- The database reference has a pool sizing and concurrency guide: what holds a
  connection, pool defaults, sizing `maxOpenConns` from the database's limits,
  deadlines that include the pool wait, reading `stats()` and SQLite limits.
  The HTTP reference explains how server concurrency limits and queues relate
  to database pools.

## 1.43.0

### Added

- Generator comprehensions: `(x * 2 for x in xs if x > 0)` builds a lazy
  `generator` with the same `for` and `if` clauses as list comprehensions. The
  first source is evaluated, and checked to be iterable, where the
  comprehension is written; later sources, filters and the body run as values
  are read.
- Arrow functions: `(int n) => n * 2`, `(a, b) => { ... }`, `() => value` and
  `async (int n) => ...`. A parameter may leave out its type when the arrow is
  passed to a callback method of a list with a known element type (`map`,
  `filter`, `sortBy`, `reduce` and the rest); the type is filled in before the
  program runs and checked at run time. Elsewhere an untyped parameter is an
  error naming the parameter. In the REPL, variables from earlier lines keep
  their declared or inferred types for this.
- `trim`, `trimStart` and `trimEnd` take an optional set of characters to
  remove instead of whitespace: `"/docs/api/".trim("/")` is `"docs/api"`.
- `upper(n)` and `lower(n)` change the case of the first `n` characters, or the
  last `-n` when `n` is negative: `"geblang".upper(1)` is `"Geblang"`.
- `geblang check` reports a built-in method called with an argument count it
  does not accept, such as `text.substring()` or `xs.length(1)`, when the
  receiver's type is known.
- `geblang check` warns (`discarded-task`) when `async.sleep`, `async.all`,
  `async.race` or `async.timeout` is called without `await`, which silently
  does not wait.

### Changed

- Decimals print in a shorter default form: up to 10 places with trailing zeros
  dropped and at least one place kept, so `12.5` prints `12.5` and `7 / 7`
  prints `1.0` instead of `12.5000000000` and `1.0000000000`. This applies to
  printing, interpolation, `as string`, `toString()`, JSON, YAML, TOML,
  MessagePack and CSV output. `toString(n)` and `format(n)` still give exactly
  `n` places, and `secureRandom` draws are unaffected.
- A generator declared `generator<T>` or `iterable<T>` checks every value it
  yields against `T`. A mismatch raises a `TypeError` such as `words expects
  string yield, got int` when the value is produced, and `geblang check`
  reports mismatches it can see statically. An `int` literal yielded from a
  `generator<float>` or `generator<decimal>` widens, as it does for `return`.
  Previously yields were not checked at all.
- A predicate passed to `filter`, `find`, `findLast`, `any`, `all`, `count`,
  `partition`, `takeWhile`, `dropWhile`, `indexBy`, a callable `search`, or
  `collections.lazyFilter` must return `bool`; any other result raises a
  `TypeError` naming the method. Previously the two runtimes treated such
  results differently (`all` could return `true` on one and `false` on the
  other).
- A built binary's `--version` (and the header of `--help`) lists the app's
  name and version, then the Geblang runtime version and each bundled
  dependency package with its version, one per line. `--help` notes that
  `-- --help` shows the application's own options.
- `geblang fmt` keeps a function literal on one line only when its body is a
  single `return` that fits the width; any other body is expanded onto its own
  lines, like `if`, loop and function bodies.
- `geblang fmt` keeps columns the author aligned: consecutive declarations,
  assignments, match arms, enum backing values, and the values of a multi-line
  dict or named-argument list that were lined up stay lined up, with the
  padding recomputed so the result is the same on every run. Other extra
  spacing is still reduced to one space.
- `geblang fmt` keeps the spacing before an end-of-line comment, so comments
  aligned in a column stay aligned (`--clean` still uses one space).
- `geblang fmt` leaves a field decorator on the field's line when it was
  written there (`@immutable string id;`).
- `geblang fmt` keeps a call's leading arguments on the call line when only
  the last argument is a multi-line collection (`f(a, {` ... `});`) instead of
  putting every argument on its own line.
- `geblang fmt` writes an empty class or interface body as `{}` instead of
  splitting it over two lines.

### Fixed

- Declaring a function, variable, parameter or loop variable named `embed` is
  reported as a load error, since the name is reserved for the compile-time
  builtin. A function named `embed` used to be accepted while every call to it
  went to the builtin instead.
- `instanceof` honours nullable element types: a `list<?int>` holding `null`
  satisfies `instanceof list<?int>` and no longer satisfies `instanceof
  list<int>`, the reverse of before. The same applies to sets and dict values.
- A class, interface or enum that extends or implements a module-qualified
  type (`extends test.Test`, `implements rag.Embedder`) without importing the
  module is reported by `geblang check` and both runtimes. The VM used to
  accept it while the evaluator failed with "parent class is not declared".
- A call to a built-in module function with the wrong number of arguments is
  now rejected before the program runs on both runtimes and by `geblang
  check`; previously only the VM rejected it. Several built-in signatures were
  corrected so that every argument count the function accepts is allowed:
  `random.next`, `random.float`, `random.bool`, `random.choice` and
  `random.shuffle` take an optional generator first, `watch.wait(path,
  timeoutMs)` no longer needs a snapshot argument, `collections.range(end)`
  starts at 0, `cli.password()` and `cli.secret()` take an optional prompt,
  and `errors.new(class)` takes an optional message. `profiler.delta` rejects
  extra arguments.
- A local variable typed with a union alias (`type Id = int | string;
  Id x = 5;`) accepts any branch of the union; `geblang check` and both
  runtimes rejected it with "cannot assign int to Id x". Reassigning a
  union-typed local or parameter is now also checked by `geblang check`.
- List, set and dict comprehensions iterate classes that implement `__iter` or
  `__next`/`__done` on the evaluator (`--disable-vm`) too; they failed with
  "comprehension cannot iterate over". On the VM, a module can iterate an
  instance of a caller-defined subclass that inherits `__iter` from one of the
  module's classes; it failed with "unknown class".
- An `iterable<T>` parameter, return type or variable accepts anything a
  `for-in` loop accepts: lists, sets, ranges, dicts, strings, streams and
  classes with `__iter` or `__next`/`__done`, as well as generators.
  Previously it accepted only generators, and the VM reported the type as
  `generator<T>`. Elements of an eager collection are checked against `T`.
- A runtime error inside a generator body, such as a division by zero, reaches
  the consumer's `catch` with its own message on `geblang run` and in built
  binaries. Previously `e.message` held the whole rendered report, starting
  "uncaught RuntimeError:" and followed by a stack trace.
- A bare `return;` inside a generator ends it early instead of failing
  `geblang check`, `run` and `test` with "cannot return null". Returning a
  value from a generator is reported as an error, since the value was
  silently dropped.
- A function whose only `yield` is inside a `with` block is now a generator
  on the evaluator (`--disable-vm`) too, and a `yield` inside a `select` case
  or `default` makes a function a generator on both runtimes. Previously these
  failed with "yield can only be used inside a generator function".
- A generator that iterates another generator (a function, method, static
  method, interface default, closure or recursive call) now gets that
  generator's values on `geblang run` and in built binaries. Previously the
  inner generator's values were yielded straight out of the outer one, and the
  loop then failed with `null is not iterable`.
- `difference`, `intersection`, `differenceBy`, `intersectionBy`,
  `frequencies` and `mode` treat values of different types as different:
  `["1"].difference([1])` keeps `"1"`, where it used to match the int `1`.
- A closure created inside a comprehension, such as
  `[async.run(() => work(n)) for n in xs]`, captures the item it was created
  for on the VM, as on the evaluator. The VM gave every closure the last item.
- `geblang check` reports arguments passed to a class that declares no
  constructor (`class Money { int cents = 0; }` then `Money(5)`), which both
  runtimes reject.
- `geblang check` reports a wrong argument count on a method, imported
  function or imported constructor call even when an argument is typed `any`,
  and on assertions inherited from `test.Test` (such as
  `this.assertTrue(ok, "message")`). A test class's own helper methods are now
  checked too; previously extending `test.Test` switched these checks off.
- `list.clear(...)` rejects arguments, like `dict.clear`; it used to ignore
  them.
- The manual and editor hover describe `containsBy(value, keyFn)` and
  `indexBy(predicate)` (index of the first match, or `-1`) as they behave, and
  no longer list `take`, `lazyMap` and `lazyFilter` as list methods (they are
  `collections` functions). Editor signatures also show the optional `end` of
  `substring` and `slice`, the optional count of `replace` and the precision of
  `string.toDecimal`, and `topBy` takes the selector before the count.
- `geblang check` now examines every expression: ternaries, string
  interpolation, comprehensions, match subjects, guards and arms, `if`,
  `else if` and `while` conditions, `for` iterables, `with` and `select`
  statements, casts, `await`, ranges, spreads, pipes, parameter and field
  defaults, and interface default methods were previously skipped, so a
  misspelled method there was only caught when the code ran.
- `async.rate.throttle` measures its window with the monotonic clock, so a
  wall-clock correction can no longer make a call after the window return the
  cached result.
- On the VM, calling a function value stored in another module's exported
  variable (`export let f = func(...) {...};` then `mod.f(...)`) now works,
  with positional, named and spread arguments; it previously failed with
  "is not callable". An exported callable object (`__invoke`) can now be called
  the same way on the evaluator.
- `geblang check` now checks the returned expression in a function or function
  literal that has no declared return type; it was previously skipped.
- `geblang build --native` now supports `list.sorted(comparator)`, with a
  less-than or three-way comparator, including arrow functions.
- `geblang build --native` now builds a function literal that has no return
  type but returns a value; it previously produced a Go compile error.
- Web response middleware (`use` / `after`) now also runs on the `404` for a
  path no route matches, so its headers apply to missing pages and it can
  replace the response. Previously that `404` skipped all response middleware.
- A built binary uses only the standard library bundled inside it. It
  previously also searched `GEBLANG_STDLIB`, the binary's own directory, and
  the current directory and its parents for a `stdlib` folder, so running it
  from inside a Geblang checkout could change how its modules resolved.
- A module in a bundled dependency package keeps its package-qualified name
  even when it declares a short one (`module i18n;` in package `webkit` is
  `webkit.i18n`), as it does when run from source. Previously such a module
  could be rejected at start-up as shadowing a built-in module name.
- Passing a named argument to a method on a list, string, dict or other
  built-in value now raises the same error on both runtimes ("named arguments
  are only supported for Geblang functions and methods"); the VM previously
  reported a different message.
- Editor completion and hover now show `list.reduce(fn, initial)` with its
  arguments in the order the runtimes take them; they previously listed the
  initial value first.
- `geblang fmt` no longer deletes a comment inside a function literal that
  sits in a multi-line list, dict or argument list.
- `geblang fmt` keeps comments inside multi-line method chains, operator
  chains, collections, argument lists and match arms next to the code they
  follow, and keeps a comment after an opening brace on that line. Previously
  they were moved after the statement or into the body. When statements that
  shared a line are split, the line's comment stays with the last of them.
- `geblang fmt` keeps blank lines between comments and between a comment and
  the code after it, and keeps a comment that ends a class, interface, enum,
  function or block body inside that body instead of moving it after the
  closing brace.
- `geblang fmt` keeps comments between enum variants and after decorators in
  place.
- `geblang fmt` keeps parentheses written around any expression, including
  inside string interpolation. Previously it dropped them around literals,
  names, calls and other simple expressions, so `(2.5).round()` became
  `2.5.round()`.
- `geblang fmt` keeps a method chain the author split across lines when the
  chain includes index steps (`resp["headers"]["Set-Cookie"]` then
  `.split(";")[0]` on the next line); it previously flattened such chains.
- `geblang fmt` keeps a typed static field as written (`static int n = 0;`)
  instead of rewriting it to `static let int n = 0;`.
- `geblang fmt` no longer changes the text inside a block comment; spaces in
  `/* ... */` are kept as written.
- `geblang fmt` output is now stable when run twice: a call, chain or list
  element that follows a multi-line function literal is no longer moved onto
  a new line by the second run.

## 1.42.3

### Fixed

- On the VM, calling a bound method value (`let m = obj.hit; m();`) or a
  `reflect.method` handle now keeps the method's writes to module globals.
  Previously the writes were silently lost when the method belonged to the
  entry script, or to a module whose state was held further up the call (as in
  a `geblang build` binary), so a counter or cache updated this way never
  changed. Handlers that run isolated per request still keep their writes
  per request.
- On the VM, module-global assignments made inside an async task
  (`async.run`), an `async func` or async method, or a generator are now kept.
  Previously every such write was lost, so a counter bumped in a task was
  unchanged after `await`. Writes land when the task or generator finishes,
  so they are visible after `await` or once a generator is exhausted.
- On the VM, a dict spread in a deferred call (`defer f(...opts)`) now works for
  functions, methods and closures, ignoring keys the callee does not declare,
  as a direct call does. Previously it failed with "spread argument must be a
  list" after the function body had run.
- On the VM, named arguments and dict spreads now reach a method a class
  inherits from a class in another module (`class Sub extends lib.Base`,
  `Sub().go(b: 2, a: 1)`), and a dict spread into a function value from
  another module ignores undeclared keys. Previously these failed with
  "unknown method" or "has no parameter".
- On the VM, a spread into `io.println`, `io.print`, `io.stdoutWrite` or
  `sys.exit` is now checked like any other call. Previously
  `io.println(...["x"])` printed the list itself and `io.println(...5)` did
  not fail.
- A failing deferred call to a built-in function now keeps its error class
  (an `IOError` stays catchable as `IOError`), has no extra message prefix,
  and is reported at the `defer` statement's line on both runtimes.
- `sys.exit(code)` now runs pending deferred calls in every active function,
  innermost first, before exiting, on both runtimes. Previously the VM ran
  none, and `defer sys.exit(...)` did nothing on the VM. A deferred call that
  exits again replaces the code; one that throws replaces the exit with that
  error.
- Calling a method value with the wrong arguments now reports the method as
  `Class.member` on both runtimes, for arity, missing, unknown and repeated
  arguments, as type mismatches already did. On the VM the argument counts in
  the message no longer include the bound receiver (`expects at most 2
  arguments, got 3` instead of `3 ... got 4`).
- On the VM, spreading arguments into an overloaded function, constructor or
  static method (`pick(...xs)`, `Point(...opts)`, `Shape.make(...args)`),
  including one imported from another module or called from a `defer`, now
  selects the overload once the spread is expanded, as the evaluator does. A
  dict spread prefers the overload that drops the fewest unknown keys.
  Previously the VM rejected these calls ("cannot use spread with overloaded
  function").
- A spread call to an overloaded function is no longer rejected by type
  checking when its result is assigned to a typed variable or returned from a
  typed function (`string r = pick(...xs);`); only the return type is checked
  there, since the overload is chosen at run time.
- On the VM, a deferred constructor call (`defer Report(...)`) now works,
  with positional, named and spread arguments. Previously it failed to compile
  with "defer: unknown bytecode function".
- On the VM, calling a class value with the wrong arguments (`let make = Point;
  make();`) now raises an error whose message is just the failure, instead of
  one that contained a rendered `uncaught ...` trace.

## 1.42.2

### Added

- `net.ipSet(entries)` returns a thread-safe `net.IpSet` of IPs and CIDR
  prefixes (`add` with optional expiry, `remove`, `contains`, `size`,
  `clear`) with near constant-time lookups.
- New `ipBlocklist` option on `http.serve`, `http.listen` and `net.serve`
  takes a `net.IpSet` and drops blocked clients when they connect, before TLS
  or HTTP parsing, and again per request (using the resolved client IP behind
  `trustedProxies`).
- `re.set(patterns)` compiles many patterns into one `RegexSet` that scans
  text once; `match(text)` returns the index of the matching pattern or -1.

### Security

- `net.serve` no longer stops accepting connections after an accept error. A
  connection flood that exhausted the process's file descriptors used to stop
  the listener for good; it now backs off and keeps accepting.
- `net.serve` now closes each connection when its handler returns or throws.
  Previously a connection stayed open unless the handler closed it, so a
  client that made the handler throw leaked a file descriptor.
- Server WebSockets now have keepalive and timeouts. The server pings every 25
  seconds, a read that sees no message or pong for 60 seconds raises
  `TimeoutError`, and a send that cannot complete in 10 seconds raises
  `TimeoutError`. Previously a silent client, or one that stopped reading,
  held its handler (and any `maxConcurrent` slot) forever. Tune them with the
  new `webSocketPingIntervalMs`, `webSocketIdleTimeoutMs` and
  `webSocketWriteTimeoutMs` server options; `0` disables one.
- A WebSocket handler error is no longer sent to the client as the close
  reason. The client sees `internal error` and the error is logged to stderr.
- `http.serve` / `http.listen` now limit request bodies to 10 MiB by default
  (`maxBodyBytes`; `0` still means unlimited). Previously the default was
  unlimited and the whole body was buffered in memory.
- A request now takes its `maxConcurrent` slot after its body has arrived, so
  slow uploads can no longer occupy every slot.
- New `writeTimeoutMs` server option (default 60000): a response that makes no
  progress for that long is abandoned and the connection closed, so a client
  that stops reading cannot hold a handler and its slot forever.
- HTTP client calls now time out after 30 seconds by default (`TimeoutError`)
  and reject response bodies over 64 MiB with `IOError`. Previously a stalled
  upstream could hang a caller forever and any response size was buffered.
  Set `timeoutMs` / the new `maxResponseBytes` option on `requestWithOptions`,
  `http.newClient` or `Client.request` to change them (`0` removes the limit).
  `requestStream` keeps streaming bodies unlimited; its default timeout covers
  only connecting and the response headers.
- `llm` providers accept a `timeoutMs` option for non-streaming calls,
  defaulting to ten minutes so long generations are not cut off by the new
  30 second client default.
- `compress.gunzip`, `archive.zipRead` and `archive.tarGzRead` now stop at
  256 MiB of decompressed output by default and raise `IOError`, so a small
  compressed "bomb" cannot exhaust memory. A new optional `maxBytes` argument
  raises or (with `0`) removes the limit.
- `StreamResponse.read()` no longer holds a process-wide lock while waiting
  for data, so a stream stalled on a slow server no longer blocks every other
  response stream. `close()` from another task ends a blocked `read()` with
  `IOError`, and a streamed line over 1 MiB raises `IOError`.
- An internal runtime failure inside an async task, generator, `net.serve`
  connection, or signal, file-watch or browser callback no longer terminates
  the whole process. It surfaces as a `RuntimeError` ("internal error: ...")
  to the code awaiting that task, or is logged for callbacks.
- `readAll` and `readLines` on socket streams (`net.serve`, `net.dial`,
  `sockets`) now stop at 64 MiB in total and raise `IOError`, so a peer that
  never closes cannot exhaust memory. A new optional `maxBytes` argument
  changes the cap (`0` removes it). Files and other streams are unaffected.
  The stdout and stderr of an `ssh` session get the same line and total caps.
- Line reads on network streams (`readLine`, `readLines` and line iteration on
  `net.serve` / `net.dial` / `sockets` connections) now raise `IOError` for a
  line over 1 MiB, so a peer that never sends a newline cannot exhaust memory.

### Changed

- Passing an engine-built dict (an HTTP request, a header map) to a
  `dict<string, any>` parameter no longer rescans its keys on every call, and
  type checks for built-in types skip the type-alias lookup. Server request
  handling spends about 40% less time on runtime type checks.
- Serving a request allocates less: the per-request evaluator no longer builds
  state it immediately replaces with its parent's, and copied dicts are sized
  up front (about 7% fewer bytes allocated per request).
- VM callbacks such as server handlers reuse their worker VMs across garbage
  collections and share their call sequences, cutting a further 14% of the
  bytes allocated per request.

### Fixed

- `net.serve` now logs handler errors to stderr. Previously they were
  silently dropped.
- Editor completion and hover for `http.Client` and `http.CookieJar` now list
  the methods that exist. The `Client` entry described methods it does not
  have (`put`, `delete`, `send`, `close` and others), gave `request` the wrong
  signature, and omitted `requestAsync`, `fetchAll`, `setTimeout` and others;
  `CookieJar` listed `cookiesFor` / `setCookie` instead of `cookies` /
  `setCookies`.
- An error raised inside a string interpolation (`"${...}"`) now reports the
  line the expression is on, in uncaught traces, `e.stackTrace()` and debug
  output. Previously it often reported line 1, and the VM and the evaluator
  could disagree.
- Classes returned by native modules, `re.Pattern`, `pcre.Pattern`, and the
  new `re.RegexSet` and `net.IpSet`, can now be used as type annotations,
  parameter and return types, and with `instanceof`. Previously an annotation
  such as `re.Pattern p = re.compile("a")` failed with "re has no exported
  type Pattern".
- On the VM, native handles opened while serving a request or connection
  (`http.serve` / `http.listen` / `net.serve` handlers, WebSocket handlers,
  and tasks they start) are now closed when the request ends, as they already
  were on the evaluator. Previously they stayed open until the program
  exited, so a handler that forgot to close a socket or file leaked it on
  every request. Open long-lived resources outside the handler. On the VM, a
  `shareHandler` handler's module-variable writes now become visible to other
  requests when its call returns.
- On the VM, network failures raised by native methods (`Client.get`,
  `Builder.send`, `StreamResponse.read` and similar) are now `IOError` /
  `TimeoutError` / `TlsError`, as on the evaluator. Previously the VM raised
  `RuntimeError`, so `catch (IOError e)` missed them.
- On the VM, a server handler that throws or faults is now logged as one line,
  `http.serve: handler error: <Class>: <message>`, as on the evaluator and as
  documented. Previously the VM logged the full rendered trace under a second
  `RuntimeError` prefix. The `debug` server option renders the same uncaught
  error on both backends.
- With `--disable-vm` (and `geblang test --runtime=evaluator`), native handles
  now work across async tasks the same way as on the VM. Previously a task
  could not close or use a WebSocket, socket, trace span or other handle that
  its parent opened (closing a WebSocket from a task left the reader blocked
  forever), the parent could not use a handle a task opened, and a task's own
  connection could take the place of the parent's, so `sendText` from a task
  could deliver the message to the wrong peer.
- With `--disable-vm`, `metrics` and `trace` calls made inside async tasks and
  HTTP request handlers now show up in `metrics.snapshot()`,
  `metrics.toPrometheus()` and `trace.snapshot()`. Previously they were
  dropped.
- `geblang test --method name` now runs only the named methods on the VM, the
  default test runtime. Previously the filter applied only with
  `--runtime=evaluator`, and the VM ran every test method. The same fix
  applies to the `methods` option of `test.run`.
- WebSocket connection failures now always raise `IOError`, as other network
  failures do. Previously a peer disconnect, a message over the size limit, a
  failed handshake, use of a closed connection and a second `close()` raised
  `RuntimeError`, while a read ended by a local `close()` raised `IOError`. Code
  that caught `RuntimeError` to detect a disconnect should catch `IOError`.

## 1.42.1

### Security

- `http.serve` and `http.listen` now time out slow clients: 10 seconds to
  send request headers, 60 seconds to send the request body, and 120 seconds
  idle on a keep-alive connection. Previously there was no limit, so a client
  that stalled mid-body held a `maxConcurrent` slot indefinitely. A body that
  times out is answered with 408. Change the limits with the new
  `readHeaderTimeoutMs`, `readBodyTimeoutMs` and `idleTimeoutMs` options
  (`0` disables one); raise `readBodyTimeoutMs` for uploads that take longer
  than a minute. Handler run time, streamed responses, server-sent events and
  WebSockets are not affected.
- WebSocket servers now reject a message larger than 1 MiB by default.
  Previously a client could send a message of any size, which was read into
  memory in full. An oversize message closes the connection with status 1009
  and the handler's read raises an error. Change the limit with the new
  `maxWebSocketMessageBytes` server option (`0` disables it).

### Fixed

- `geblang fmt` keeps a blank line between the `module` / `import` lines and
  a following `const`, `let` or other statement, as it already did before a
  function or class. It was dropped, including above a doc comment.
- The compiler and `geblang check` reject repeated local declarations in one
  scope, matching the evaluator. Nested shadowing and rebinding after `del`
  remain valid; a `catch` body may shadow its catch variable, as a function
  body may shadow a parameter.
- `reflect.location` preserves the declaring module and position for function
  literals, closures, and own or inherited method values across module
  boundaries. Imported method values also resolve against the correct module
  when a local class has the same name.

- A caught error inside `finally` or a context manager's `__exit` no longer
  consumes the original exception being propagated by the bytecode VM. A new
  uncaught cleanup error and an explicit return still replace the original,
  matching the evaluator.
- On the bytecode VM, `if (x % n == 0)` on an `int` local no longer fails
  with "mod-jump fast path requires int local" when a closure has captured
  `x` or its value is outside the 64-bit range.
- On the bytecode VM, appending a string literal to a `string` local
  (`s += "..."`) works when a closure has captured `s`, including a closure
  created after earlier appends.
- On the bytecode VM, the dynamic hooks `__get`, `__set`, `__call`,
  `__getStatic`, `__setStatic` and `__callStatic` now run for a class defined
  in another module, for a subclass whose parent is in another module, and
  for an instance used from a module other than its own. Previously `__get`
  failed with "has no field", `__set` wrote a plain field instead, and a
  local class with the same name as an imported one could have its hook
  called for the imported instance. `__index`, `__setIndex` and `__string`
  inherited within another module are also found.
- `Class.name(...)` on a class that defines `__callStatic` is no longer
  rejected as "has no method" before the program runs.
- On the bytecode VM, `reflect.decorators`, `reflect.hasDecorator` and
  `reflect.decorator` accept any function value: a function passed as an
  argument or stored in a variable, a function literal, a closure, or an
  overload set. They previously failed with "expects reflect target, got
  func". Frameworks that read decorators from handler values are affected.

### Performance

- Adding two ints, a cast to the type a value already has, and `length()` on
  a short string take shorter paths on the bytecode VM. A loop that sums
  method results runs about 20% faster.
- An `int` local combined with an integer literal (`n - 1`, `n + 1`,
  `if (n < 2)`) runs as a single bytecode VM step. Recursive functions of
  that shape run about 20% faster.
- Release binaries are linked with 64-byte function alignment, which keeps
  the bytecode VM's main loop from slowing down by about 5% depending on
  where the linker happened to place it.
- Dict literals whose string-literal keys are all different skip the
  duplicate-key check while they are built.
- Casting an int to a string (`n as string`) formats the value directly on
  the bytecode VM; loops that build keys or labels this way run about 10%
  faster.
- `re` and `pcre` functions no longer build an error label on every call;
  a tight matching loop runs about 5% faster.
- The first garbage collection is deferred until the heap reaches about
  64 MB, so short programs that allocate many small values spend less time
  collecting (about 10% on a dict-building loop). Setting `GOGC` or
  `GOMEMLIMIT` turns this off. `profiler` and `profile.memStats` heap figures
  are unchanged by it.

## 1.42.0

### Standard library

- `async.waitAny(tasks, timeoutMs)` waits for a completion index without cancelling
  tasks or consuming their results.
- New `jobs` module supplies SQL queues, renewable fenced claims, bounded
  workers, durable UTC schedules, attempt history and explicit migration.
  `geblang worker --entry app.worker` runs an application-owned bootstrap.
- Broker handles offer optional managed consumption with cooperative stop and
  acknowledgement after successful handlers, while preserving existing APIs.
- A job worker survives transient store errors with backoff
  (`maxStoreFailures`, default 10), fails a job whose retry policy cannot be
  evaluated instead of stopping, and records work that returns normally during
  shutdown as completed. `Scheduler.revision(id)` returns the stored revision.
- Opening a new SQLite file from several processes at once no longer fails
  with `SQLITE_BUSY`; the first open waits for the journal-mode switch.
- `Store.update` passes the callback a deep copy of the current value, so a
  callback that mutates its argument no longer defeats the compare-and-set.
- `cron.nextAfter` and `nextN` accept `dayMatch: "and"` in an options dictionary.
- `db.Connection.driver()` reports the normalized SQL dialect, and transaction
  `begin(timeoutMs, opts)` can select an explicit isolation level.

- `image` gains drawing. `Image` has `line`, `rect`, `circle`, `ellipse`,
  `arc`, `polygon`, `paste` and `text`, all anti-aliased, plus `getPixel`,
  `setPixel` and `fill`. Drawing methods modify the image in place and
  return it, so calls chain; styles are passed as an options dict
  (`{"fill": "#3366ff", "color": "black", "width": 2}`).
- Colors are strings: `#rgb`, `#rgba`, `#rrggbb`, `#rrggbbaa` or a color
  name. `image.rgba(r, g, b, a)` builds one from channel values.
- `image.blank(w, h, fill)` takes an optional fill color. New transforms
  `flipH()`, `flipV()` and `copy()` return a new image.
- Text rendering needs no font file: `regular`, `bold`, `italic` and
  `mono` faces are built in. `image.loadFont(path)` and
  `image.loadFontBytes(data)` load TrueType / OpenType fonts, and
  `image.measureText(text, opts)` returns the size text would occupy.
- New `barcode` module: `barcode.qr(data, opts)` and
  `barcode.encode(data, {"format": ...})` return an `image.Image`.
  Formats: `qr`, `datamatrix`, `aztec`, `pdf417`, `code128`, `code39`,
  `code93`, `codabar`, `ean13`, `ean8`, `upca` and `itf`, with scale,
  exact size, quiet-zone margin, color and error-correction options.
  `barcode.formats()` lists them.
- Drawing on a loaded image keeps the exact color of semi-transparent
  pixels.

### Language

- A member is a constructor only when its name matches the class name
  exactly. A method differing only by case (`box()` on class `Box`) is
  now an ordinary method; previously it joined the constructor overloads
  and calls failed with "ambiguous overload". A class that declared its
  constructor in a different case from the class name must rename it to
  match.

### Fixes

- Native class constructors and inherited methods work through module bridges.
- Native bound methods retain their receiver in callbacks. Inherited reflected
  methods and callable alias checks behave consistently across runtimes.
- `store.Store.update` isolates mutable callback snapshots before compare-and-set,
  preventing endless retries when callbacks mutate nested collections.
- Evaluator async tasks share broker handle ownership with their parent.

- On the bytecode VM, an error raised by a native function behind a
  standard library class (for example `image.blank(4, 4).rotate(45)`)
  now reports its real message instead of "module ... has no export ...".
- A subclass calling `parent(...)` on a class from another module reaches
  the constructor when that class also has a method named like the class
  in a different case.

## 1.41.4

### Performance

- Dictionaries avoid an extra allocation when passed, returned or stored
  inside another collection. Typed and frozen views retain their existing
  sharing behavior.

- Dict literals whose keys are all string literals (`{"a": i, "b": i + 1}`)
  build about 25% faster and allocate about half as many objects: keys are
  prepared at compile time and small dicts take one allocation instead of
  two.
- `length()`, `isEmpty()`, `get(key)` and `contains(x)` on strings, lists,
  dicts, sets and bytes run inline on the bytecode VM, other method calls
  with no arguments on those types no longer allocate, and a cast to the
  type a value already has (`x as int` on an int) skips the conversion. A
  loop of such calls runs about twice as fast.
- On the bytecode VM, `length()`, `isEmpty()`, `get(key)` and `contains(x)`
  called on a variable read the receiver directly instead of pushing it
  first: about 8% faster on a loop of such calls.
- Repeated casts to primitive types run faster on the bytecode VM while
  preserving aliases and generic bindings.
- The tree-walking evaluator does integer arithmetic, `++` and `--` without
  allocating while values fit in 64 bits, and skips re-resolving a cast's
  type when the value already has it: about twice as fast on method-heavy
  loops, 30% on dict literals and 20 to 30% on integer loops.
- Bytecode caches from earlier versions are recompiled on first run.

- Evaluator local scopes skip mutex operations until captured, reducing
  method-call, dictionary-literal and numeric-loop overhead. Captured scopes
  and shared module/session state retain synchronization.

### Fixes

- Closures returning a captured generic type now use that binding on the VM,
  including closures returned by inherited generic methods. Incorrect
  return values still raise `TypeError`.
- Named nested functions retain enclosing generic bindings on the evaluator.
  Generic function bodies also keep their type parameters during analysis.
- A captured generic type inside a collection or union in a closure's
  signature (`func(): list<T>`, `func(list<T> xs)`, `dict<U, T>`, `T[]`,
  `list<T> | string`) now uses the enclosing binding on both runtimes;
  valid values were rejected before.
- Function literal parameters now check collection element types on the
  bytecode VM (`func(list<int> xs)` given `["x"]` raises `TypeError`), as
  named functions and the tree-walking evaluator already did.
- A generic function nested inside an imported module's function no longer
  rejects arguments for its own type parameters on the bytecode VM.
- On the tree-walking evaluator, a function declared `func f<T>(T c): T[]`
  called with an explicit binding (`f<int>(1)`) no longer rejects its
  return value.
- A bound type parameter is now checked at every depth on both runtimes:
  `func wrap<T>(any x): list<T>` called as `wrap<int>("x")`, or
  `Box<int>.items()` returning `list<T>`, raises `TypeError`. Element types of
  generic collections were previously unchecked. Bindings inferred only from
  arguments are still not enforced.
- `int n = id(5);` and `return id(5);` from a function returning `int` no
  longer fail `geblang check` and startup with `no matching overload` when
  `id` infers its type argument. Explicit type arguments that name a common
  parent (`both<Animal>(dog, cat)`) are no longer reported as conflicting, and
  an `any` argument in a typed context is left to the runtime check.
- Function and class values print the same on both runtimes: `<func name>`,
  `<func>` for a function literal and `<class Name>`. The bytecode VM printed
  `<closure name>`, `<bytecode class module.Name>` and
  `<overloaded func name>` for a single function from another module.
- A return `TypeError` from a method called through a bound method value
  names `Class.method` on the tree-walking evaluator, as on the VM.
- An interface can be used as a value on the bytecode VM (`let s = Shape;`),
  as on the tree-walking evaluator; interface values compare equal to the same
  interface across modules.
- On the bytecode VM, a function name used as a value must match the declared
  case: `Helper` no longer resolves to a function `helper`.
- Parameter `TypeError` messages and `reflect.parameters` types spell the
  declared type the same way on both runtimes: aliases resolved, `int[]` kept
  as written and `dict<string, int>` with its spacing. A union parameter no
  longer reports an element detail on the bytecode VM.
- Typed variables are checked at runtime when the compiler cannot prove the
  value's type: `string s = raw(5)` where `raw` returns `any` raises
  `TypeError` on both runtimes, as do reassignment (`s = raw(5)`, `i += x`),
  reassigning a typed parameter and typed loop variables
  (`for (string n in raw([1]))`). Previously only collection declarations
  were checked. Values the compiler can prove are not re-checked.
- A built-in error such as `RuntimeError` or `TimeoutError` is accepted by a
  parameter or variable typed with a built-in ancestor (`Error`, `IOError`) on
  both runtimes. It was rejected, which also broke `async.retry` and
  `async.any` once typed variables were checked.
- Reassigning an integer literal to a `float` or `decimal` variable
  (`f = 5`) stores a `float` or `decimal`, as the declaration form does; it
  stored an `int` before.
- A declaration using a type parameter (`list<T> y = [x]` inside a generic
  function or method) no longer raises `TypeError` for valid values. Type
  parameters in variable declarations are not checked at runtime.
- A closure or nested function inside a generic function or method no longer
  rejects valid values when the enclosing type parameter is unbound, in
  returns, parameters and declarations. Bound type parameters are still
  enforced.
- A failed `int[]` declaration names `int[]` on the bytecode VM, as on the
  tree-walking evaluator; it said `list<int>`.
- An expression inside `${...}` that fails to parse is reported as a
  compile-time error on both runtimes. It previously failed at runtime,
  printed a partial value (`${x )}`) or crashed the bytecode compiler (an
  unparenthesised function literal, whose return-type `:` starts a format
  spec).

- Self-referential lists and dictionaries passed to stateful native
  functions, including `store.Store.set`, no longer overflow the VM's stack.
  Shared entries and callbacks nested inside cycles remain usable.
- Socket and task callbacks no longer read or consume the parent VM's
  pending generic bindings while it constructs another value.
- Explicit generic calls such as `identity<int>(17)` are checked using the
  bound signature when a declaration or callback expects an `int` result.

- Calling a string, list, dict, set or bytes method with the wrong number of
  arguments gave a message without the receiver type on the bytecode VM
  (`contains expects one argument`); it now names it, as the tree-walking
  evaluator does (`string.contains expects one argument`). `isEmpty` with
  arguments no longer reports itself as `length`.
- `dict.clear(...)` with arguments was silently accepted on the bytecode VM;
  it now raises `dict.clear expects no arguments` on both runtimes.
- `-1 * x` where `x` is the smallest int (-9223372036854775808) returned
  -9223372036854775808 on the bytecode VM instead of 9223372036854775808.
- `get(i)` on a list, string or bytes with an out-of-range index threw a
  `ValueError` on the tree-walking evaluator but returned `null` on the
  bytecode VM. Both now return `null`; indexing with `x[i]` still throws.
- Calling a method a value does not have now reads `unknown method
  <type>.<name>` on both runtimes; the bytecode VM said `null has no method
  length` or `closure does not have method x` instead.
- On the tree-walking evaluator, unary `-`, `~`, `++` and `--` rejected ints
  returned by built-in methods (for example `-s.length()` raised
  `- expects numeric value, got int`), as did `math.abs` and `.abs()` of a
  negated one. They now work as on the bytecode VM.

## 1.41.3

### Added

- `reflect.parameters` and `reflect.constructors` entries gain `class` and
  `elementClass`: the class a parameter's type names (`Widget`, `?Widget`,
  `geo.Widget`, `Box<int>`), and the element class of `list<T>`, `set<T>`
  or `T[]`, resolved in the module that declares the function. Import
  aliases, `from` imports and unexported classes resolve even when the
  caller is another module, so code that binds or documents typed
  parameters no longer has to look a type up by its string.
- `reflect.fields` entries gain the same `class` and `elementClass`, and
  `reflect.fields(cls, inherited: true)` lists inherited fields after the
  class's own, nearest ancestor first, each tagged with `declaringClass`.
  The default result is unchanged apart from the two new keys.
- `reflect.returnClass(fn)` returns `{class, elementClass}` for a function's
  declared return type, resolved the same way.
- `reflect.class("module.Class")` finds a class by its module's canonical
  name, exported or not, even from a module that never imported it.
- `reflect.parentClass(cls)` returns the parent class itself, resolved in the
  child's module, or `null` for no parent or a built-in parent such as
  `Error`.
- `xml.parseAs` maps elements onto class fields: child elements and
  attributes fill same-named fields converted to their declared types,
  nested elements fill class fields and repeated elements fill lists.
  `xml.stringify` accepts a class instance and writes it in the same shape,
  so the two round-trip. Previously `xml.parseAs` left every field `null`.

### Performance

- Building a string with repeated `s = s + x` (or `+=`, or interpolation)
  was quadratic on both runtimes: every append copied the whole string.
  Appends now reuse spare buffer capacity, so such loops are linear; 50,000
  appends went from 3.2s to 31ms.
- Deleting dict keys no longer shifts the key order on every delete:
  removing 40,000 keys went from 527ms to 62ms. Iteration order is unchanged.
- Calling methods on strings, lists, dicts, sets and bytes is about 40%
  faster, and dict literals about 30% faster.
- `reflect.fields` caches each class's field metadata: an inherited lookup is
  about 2.4x faster and allocates about 80% less. Each call still returns
  fresh dicts.
- Smaller savings: field writes on classes without field decorators,
  checked casts, string-key dict lookups for keys over 32 bytes, startup (the
  HTML sanitiser policy is built on first use), and the memory held by idle
  cross-module worker VMs.
- Programs that call between modules or hand callbacks to native functions
  at a high rate, such as HTTP servers, do less work per call. A pooled
  worker reuses its copy of top-level values that have not changed instead
  of recopying them, per-request runtime state is created only when used,
  and decorator tables are shared instead of copied. On a small JSON HTTP
  endpoint this served 15 to 20% more requests per second, with about a
  third lower p99 latency and about 18% lower peak memory.
- The deployment guide now gives measured `GOGC` / `GOMEMLIMIT` trade-offs
  for HTTP servers.

### Fixes

- `re.compile` and `pcre.compile` kept every compiled pattern for the life of
  the process, so a program compiling patterns repeatedly grew without bound
  (about 210 bytes per compile). A pattern is now freed with its `Pattern`
  value.
- `json.parseAs`, `yaml.parseAs` and `toml.parseAs` left every inherited
  field `null` when the target was a subclass. Inherited fields, including
  those declared in another module, are now filled and type-checked like
  the class's own.
- `http.jsonResponse`, `http.postJson` and structured log fields rejected
  class instances with `json.stringify does not support X`. They now encode
  exactly as `json.stringify` does: public fields, inherited included, or
  the `__serialize()` result. Output for other values is unchanged.
- `json.stringify` escaped `<`, `>` and `&` in the string fields of class
  instances (`\u003cb\u003e`) but not in dicts, lists or plain strings.
  Instance fields are now written as-is too.
- On the bytecode VM, `reflect.returnType` dropped type arguments
  (`list` for `list<int>`, `?Box` for `?Box<int>`) on functions, lambdas,
  methods and static methods. It now reports the full type, as the
  evaluator always did.
- On the bytecode VM, `reflect.class` with a name string whose prefix is an
  import alias (`let n = "geo.Widget"; reflect.class(n)`) returned `null`;
  it now resolves to the aliased module's export, as on the evaluator.
- A bare `reflect.class("Widget")` that several modules could satisfy picked
  the last-declared class on the evaluator and an arbitrary one on the
  bytecode VM. Both now look in the calling module, then the entry script,
  then the other modules in alphabetical order.
- `parseAs` resolved a nested field's class by its bare name, so a field
  typed `geo.Widget` could be filled with another module's `Widget`. Nested
  fields now use the class the declaring module names.

## 1.41.2

### Fixes

- A module-qualified type annotation naming a class, interface or enum that
  its module declares without `export` (`lib.Box` in a parameter, a local or
  a `type` alias) was rejected with `lib has no exported type Box` by
  `geblang check`, `geblang run`, `geblang test` and `geblang build`, a
  regression in 1.41.1. Such types are accepted again; calling or importing
  an unexported name (`lib.Box()`, `from lib import Box`) is still an error.

## 1.41.1

### Added

- `secureRandom.randomInts(s, count, min, max)` draws `count` unbiased ints
  in `[min, max]` as one audited draw: one nonce and one audit-log entry whose
  output is the whole list, which `replay` reproduces. A round that needs many
  values (a reel feature placing 150 symbols, say) pays the per-draw cost of
  building and logging a message once instead of for every value.
- `geblang run --go-profile <cpu.pprof>` (or `GEBLANG_GO_PROFILE`) profiles
  the engine itself: it writes Go's CPU profile, and lock-contention and heap
  profiles beside it, when the program exits, for `go tool pprof`. Where
  `--profile` shows which Geblang code is slow, this shows time going to
  garbage collection, memory or contention between workers.

### Performance

- A call into another module's code (a method on an object from another
  module, a constructor, a module function) runs on a pooled VM, and handing
  it back cleared the VM's whole stack, locals and frame capacity, about
  90 KB, however little the call used. It now clears only what the call
  wrote. Cross-module-heavy code runs faster, most of all on several
  workers at once, where the clearing saturated memory bandwidth: a slot
  simulation on 6 workers ran 67% faster.

### Fixes

- `geblang check` (and the language server) treated every top-level
  declaration as exported, so `lib.Helper()` passed the check when `Helper`
  lacked `export`, and both runtimes then failed with `module lib has no
  export Helper`. The checker now counts only `export` declarations, for
  members, `from` imports and qualified types alike.
- On the evaluator, a method overriding a parent class's method from another
  module no longer becomes a second overload when it names a parameter type
  through the import alias (`base.State` in the subclass, `State` in the
  parent's module). Calls to it failed with `ambiguous overload`; the
  bytecode VM already treated it as the override.

## 1.41.0

### Added

- Opt-in project workspaces: list packages with `workspace.members` and
  reference them explicitly with `workspace: true` dependencies. Existing
  package layouts, source paths, imports and path/Git dependencies remain
  supported.
- `geblang install --workspace` installs member and transitive dependencies,
  retaining each package's vendor directory and lockfile.
- `geblang resolve` reports an import's source file or built-in provider.
  `--explain` shows candidate paths and manifests, `--from` chooses the lookup
  context, and `--strict` opts into failure on competing providers.

### Fixes

- Dependencies are traversed in alphabetical key order. Previously, an
  ambiguous import could select different providers on repeated lookups.
- Import-check diagnostics include the underlying resolution error, including
  workspace configuration problems.
- Database `Rows` no longer accumulate for the life of the process. Every
  query result stayed registered with its cached rows until the program
  exited, closed or not, so a long-running server's memory grew with each
  query (about 14 KB each for a small select). A `Rows` value that is
  closed, read to the end or no longer referenced is now freed, and one
  dropped part-way through is closed and returns its connection to the pool.
- A failed checked collection cast now says what failed and where, on both
  runtimes: `cannot cast dict to dict<string, any>: key 0 is int, not
  string`, or `: ["stats"][2] is string, not int` for a nested element.
  It previously said only `cannot cast dict to dict<string, any>`.

## 1.40.4

### Fixes

- On the VM, an interface that extends an interface from a module imported
  under an alias (`import lib.base as basemod;` then
  `interface Contract extends basemod.Contract {}`) lost that parent when used
  from other modules. A class implementing it did not match the parent in
  `instanceof`, and casting it to the parent failed with `cannot cast`. The
  evaluator was not affected.
- On the VM, `reflect.interfaceParents` returns bare parent names for a
  qualified parent, as the evaluator does.
- On the VM, `reflect.interfaceParents`, `reflect.interfaceMethods` and
  `reflect.doc` accept an interface imported from another module instead of
  failing with `expects interface, got interface`.

## 1.40.3

### Performance

- Recovers most of the performance lost in 1.40.1. Releasing references held
  by popped values and returned call frames no longer clears memory in bulk on
  every instruction, and values that hold no reference skip the release, so
  call-heavy and arithmetic code is close to 1.40.0 speed again. Memory is
  still released as in 1.40.1.
- JSON encoding runs its cycle and nesting-depth checks only on lists,
  dictionaries and objects and compares ancestors by identity directly,
  recovering most of the encoding time added in 1.40.1. The checks themselves
  are unchanged.
- Casts to `string`, `int`, `decimal`, `float` and `bool` of values other than
  objects and errors take a direct path, removing the per-cast overhead added
  in 1.40.1. Results and errors are unchanged.

## 1.40.2

### Fixes

- Regression in 1.40.1: on the evaluator, a qualified type in a cast (such as
  `value as cfg.Weights`) resolved its module alias from the most recent import
  of that alias anywhere in the program instead of from its own module's
  import. When two modules imported different modules under the same alias,
  the cast failed with `cannot cast`. The VM was not affected.

## 1.40.1

### Added

- `string.byteLength()` counts stored UTF-8 bytes without a bytes conversion.
- `cli.promptDecimal` shares nullable typed-prompt validation, defaults and
  cancellation with `promptInt`, using exact decimal parsing.
- `money.sum` totals same-currency values in integer minor units; empty input
  requires an explicit currency.
- `json.write(value, stream)` writes incrementally, retries short writes and
  leaves the borrowed stream open and unflushed. Formatting matches stringify.
- Optional `MemoryCacheStore(ttl, capacity)` capacity enables LRU eviction and
  expiry reclamation while preserving shared state and JSON snapshot isolation.
- LSP completion/signature help and VS Code snippets cover the added APIs;
  primitive method signature help now uses the shared method catalog.
- The bytecode VM runs non-literal parameter defaults, instance field defaults
  and static initializers, which previously required the evaluator. Defaults
  run on every call or new instance and see earlier parameters, captured
  variables and `this` (parameters) or the declaring module (fields).

### Fixes

- Imported ancestor fields retain literal defaults even without constructors.
  Mutable collection defaults remain independent between instances.
- Computed parameter defaults are type-checked like supplied arguments; the
  evaluator previously accepted a value of the wrong type.
- Errors inside a parameter default are reported from the called function;
  errors inside a field default are reported under the class name followed by
  the line that created the instance.
- Traces after a call returns report the caller's line instead of the last
  line run inside the callee.
- Reading a global before its declaration runs reports `"name" is not declared`
  on the VM, matching the evaluator.
- `geblang check` type-checks a parameter default against the names in scope
  at that point, not against the parameter itself.
- An exception raised while importing a module keeps its class and message on
  both backends and can be caught around the `import`; traces show the module
  as `<module NAME>`. The evaluator previously replaced it with a generic
  import error and the VM wrapped runtime faults twice. `sys.exit` during an
  import now exits on the evaluator too, and module rejections read
  `module NAME: ...` on both backends.
- A class without a constructor runs the nearest ancestor constructor that
  takes no arguments, including through intermediate classes without
  constructors and across modules. Previously such classes skipped the parent
  constructor, and the VM skipped it for an empty child constructor whose
  parent was in another module.
- Traces for an automatic parent constructor call include the child
  constructor's frame on both backends.
- Release dead VM operand/local references after returns and exception unwinding,
  preserving escaped closure cells. Evaluator call/defer frames also release
  completed environments and arguments. Trim unusually large idle worker stacks.
- JSON encoding rejects mixed-key dictionaries and cyclic values with catchable
  errors. Parsing and encoding limit container nesting to 512 levels.
- Native router state is locked on the shared app rather than a callback
  evaluator, fixing races between async registration and dispatch.
- Unpaired JSON Unicode surrogates no longer swallow the next escape.
- Checked casts retain nested collection and reified class arguments, including
  nullable list shorthand, aliases, inherited generic bases and module identity.
  A same-named class from a different module no longer satisfies a checked cast.
- Explicit generic arguments survive imported and stored function calls, named
  and spread calls, async/generator workers and executable decorator forwarding.
  Overload selection uses each candidate's declared type parameters. Failed
  spread expansion cannot bind the next call accidentally.
- Isolated request snapshots preserve class/interface declaring-module identity
  and generic parent arguments. Raw native stream handles retain qualified
  casts consistently across both runtimes.

### Performance

- Escaped JSON tokens grow their own buffers instead of reserving the remainder
  of the document. Encoder pools clear references and discard oversized buffers.
- Compact dictionaries allocate storage for their actual small-object size;
  spilled dictionaries release their compact storage. JSON builds small objects
  at their final size.
- Dictionary key checks use mutation-aware shared metadata; `any` collection
  elements need no repeated structural walks. Concrete element checks remain.
- Native route dispatch captures append-only index/middleware prefixes under an
  app lock and uses precompiled path segments, preserving first-match order and
  the parameter dictionary's existing key order.
- Character indexing reuses immutable ASCII values and single-character Unicode
  metadata. Small JSON strings from large documents own their storage.

## 1.40.0

### Added

- Source stdlib `money` supplies immutable currency values backed by arbitrary-size
  integer minor units. Exact construction, currency-checked arithmetic, explicit
  rounding, total-preserving allocation and exact JSON serialization share the
  existing locale currency data.
- `locale.currencyInfo(code)` returns a canonical currency code and its standard
  fraction digits.
- `geblang test --jobs N` runs files in isolated worker processes. Output remains
  in discovery order, failures are aggregated, and the default is one worker.

### Performance

- String-key dictionary reads avoid allocating an encoded key, including
  indexing, membership, primitive methods and native option lookups.
- Test preparation validates the merged source and generated runner in one
  semantic pass. Files without selected tests still receive validation.

- Embedded source stdlib resolution reuses the executable's content digest
  within a process, retaining version/content cache invalidation.

### Fixes

- Unclosed declaration and control-flow bodies report a syntax error at EOF.
- Method values inherited through a local subclass of an imported ancestor
  resolve to the ancestor's module before magic property fallback.
- Bound method values accept named arguments and omitted defaults, including
  methods inherited from another module.
- Omitted collection defaults are fresh for each named call; explicitly supplied
  collections retain their identity even when equal to a declared default.
- Variadic method calls check each element's type, including the receiver's
  concrete generic bindings in direct and stored-method calls.
- Local descendants acquire concrete type bindings from imported ancestors even
  when the descendant has no type parameters of its own.
- Parallel workers use the divergence ledger selected for the parent invocation.
