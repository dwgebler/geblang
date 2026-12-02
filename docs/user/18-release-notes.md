# Release Notes

## 1.48.0

### Added

- HTTP request options accept boolean `followRedirects` (default `true`). Set
  it to `false` to receive the first redirect's status, headers and body
  without requesting its destination. Request options override client
  defaults.
- New `maxConnections` option for `http.serve` / `http.listen` caps open TCP
  connections. A connection over the cap waits in the listen backlog until an
  open connection closes. The default is 0 (unlimited).
- `sockets.serve(host, port, handler, opts)` accepts the `net.serve` options
  (`maxConcurrent`, `queueSize`, `onOverload`, `ipBlocklist`). New
  `idleTimeoutMs` option for `net.serve` / `sockets.serve`: a read or write
  that makes no progress for that long raises `TimeoutError`. It is off by
  default.
- `websocket.connect(url, headers, opts)` and `web.websocket` `connect(url,
  opts)` / `connectWithHeaders(url, headers, opts)` take client limits.
  `maxMessageBytes` defaults to 1 MiB; this is a behaviour change, since
  larger messages used to be accepted. `writeTimeoutMs` defaults to 10000.
  `idleTimeoutMs` and `pingIntervalMs` are off by default.
- New `store.regenerate(response, data, options, request?)` on
  FileSessionStore, RedisSessionStore and DatabaseSessionStore saves under a
  new session id and atomically deletes the previous record.
- New `session.regenerate(store, response, data, options, request?)` rotates
  the session id for any store. On a store without `regenerate` it calls
  `clear` and then `save`.
- db: rows can be mapped onto classes. `rows.mapTo(User)` returns a list of
  instances, `rows.as(User)` returns a cursor view whose `row()`, `first()`,
  `get()`, `all()` and `for-in` yield instances, and `queryOne(User, sql,
  args...)` returns the first row as an instance or `null`. This works on
  `Connection`, `Transaction` and `Statement`.
- db: `Transaction.queryOne` and `Statement.queryOne` return the first row (or
  `null`) and release the cursor immediately, like `Connection.queryOne`.
- db: a column such as `created_at` maps to a field `createdAt`. An exact
  field name also matches and is tried first, `@Column("name")` overrides
  both, and unknown columns are ignored. A missing column for a non-nullable
  field without a default throws `ValueError` naming the class, the field and
  the columns tried.
- db: mapped values convert to the declared field types: int, float, exact
  decimal, bool (including 0/1 and true/false text), string, bytes,
  `datetime.Instant` (from driver timestamps, ISO text and Unix seconds),
  backed enums by value, plain enums by name, nullable types, and lists, dicts
  and classes from JSON text columns. A value that cannot convert throws
  `TypeError` naming the column and the field.
- db: mapped instances are built the same way as `json.parseAs`, using
  `__deserialize` when the class defines it. Classes declared in other modules
  and inherited fields are supported.
- parseAs spreads a list into a variadic constructor parameter, and uses no
  elements when the key is absent.
- `web.session.SessionStore` is a documented interface (`load`, `save`,
  `regenerate`, `clear`) implemented by every built-in session store.
- `web.session.memorySessionStore(ttl, maxSessions, cookieName,
  sweepIntervalSeconds)` keeps sessions in process memory, safe across
  concurrent requests, with TTL expiry, periodic sweeping, `sweep()` and
  `size()`, and oldest-first eviction at `maxSessions` (default 10000);
  sessions are not shared between processes.
- `web.session.cookieSessionStore(keys, ttl, cookieName, maxBytes)` keeps the
  whole session in an AES-256-GCM encrypted cookie with the expiry inside; a
  list of 32-byte keys supports rotation, and a session over `maxBytes`
  (default 4096) raises `ValueError` instead of being truncated.
- `web.session.storeFromConfig(config)` builds a file, memory, Redis, database
  or cookie session store from a `{driver, ...}` dictionary and rejects
  unknown drivers and options with a `ValueError` naming them.

- Destructors can carry decorators (`@d func ~C() {}`). They run in member
  order, wrap the destructor called at `del` and at exit, are kept by
  `geblang fmt`, and are reported by `reflect.method(classOrInstance, "~C")`.

- `++` and `--`, prefix and postfix, work on instance fields, static fields
  (including inherited and imported ones) and list or dict elements, with the
  same rules, decorators, magic hooks and errors as `+= 1` / `-= 1`. The
  receiver and index are evaluated once.

- Enum methods accept decorators and doc comments like class methods. A
  callable decorator wraps the method, and inside the wrapper `next(...)` runs
  the original body with `this` bound to the receiving variant, for direct
  calls, named arguments, method values, `reflect.method`, interface dispatch,
  async methods (still one Task), generator methods and imported enums.
  Metadata decorators are readable with `reflect.decorators`. Enum method
  decorators run once, in member order, when execution reaches the enum.

### Changed

- database row dicts now keep the result-column (SELECT) order on every query
  path and driver, so `row.keys()` matches `rows.columns()`. Before, keys came
  back sorted alphabetically. When two columns share a name, the row has one
  key, in the first column's position, holding the last column's value.
- a handler error's stack trace and source excerpt are sent in the 500
  response body only when the server sets `debug: true`. `GEBLANG_DEBUG` now
  writes the full trace to the server's stderr only and never to clients.
- `http.serve` / `http.listen` now take a `maxConcurrent` slot before reading
  the request body. The cap now also bounds how many request bodies are
  buffered at once. A slow upload holds its slot for at most
  `readBodyTimeoutMs`.
- Streamed responses (`http.stream`, `web.sse.streaming`) now apply
  `writeTimeoutMs` to each write and flush. A client that stops reading makes
  `streamWrite` / `streamFlush` raise `TimeoutError` instead of pinning the
  handler. Pauses between writes are not limited.
- The HTTP client keeps only `Accept`, `Accept-Language`, `Content-Type`,
  `Referer` and `User-Agent` once a redirect leaves the original host or port,
  or goes from https to http. `Authorization`, `Cookie`, `Proxy-Authorization`
  and custom headers are not forwarded. Same-origin redirects and
  `followRedirects: false` are unchanged.
- `tls.autoCert` without `autoCertCacheDir` now refuses to start when there is
  no per-user cache directory, instead of storing ACME keys in a shared
  temporary directory.
- web.session: session cookies now default to `HttpOnly` and `SameSite=Lax`
  (alongside `Path=/` and `Max-Age=<ttl>`). Explicit `httpOnly`, `sameSite`,
  `secure`, `path`, `domain` and `maxAge` options still win, and the options
  dict passed in is no longer modified. Behaviour change.
- Decorator names now resolve by exact case on the bytecode VM, matching the
  evaluator and call sites: `@Post` beside a function `post` stays metadata
  instead of failing with "no matching overload"; this applies in every
  decorator position and to imported and aliased decorators.
- The default `readBodyTimeoutMs` for `http.serve` / `http.listen` is now
  15000 (was 60000), limiting how long a slow uploader can hold a concurrency
  slot; raise it for long uploads.
- web.session stores now keep the session id across saves:
  `store.save(response, data, options, request)` overwrites the record behind
  the request's id in place, so parallel requests carrying the same cookie
  keep the session. A new id is issued only when there is no live record
  behind the id: no cookie, an unknown id, or an expired session.
- `auth.login` now rotates the session id through `session.regenerate`, so a
  pre-login session id never survives sign-in. `auth.logout` deletes the
  record, and the next save starts a new id.
- `reflect.decorators(target, name)`, `reflect.hasDecorator` and
  `reflect.decorator` now match decorator names exactly, case included.
  `reflect.hasDecorator(f, "get")` is now false for `@Get`.
- top-level function decorators now run in source order with the module's
  other top-level statements, so a decorator can read module variables
  declared above the function. The function itself is still hoisted; calls and
  function values taken before its declaration use the undecorated function.
- a function passed into another module and handed back (returned, read back
  from where that module stored it, or found in a returned list or dict) is
  the original function: `is` holds on both sides and reflection sees the
  original. Calls still run in the declaring module.

- Behaviour change: a subclass inherits every parent method overload it does
  not override. An override replaces only the parent overload with the same
  parameter signature; the others stay callable through the subclass, a
  parent-typed value, named arguments, spreads and `reflect.method`, across
  modules too. Static methods follow the same rule.
- Behaviour change: when overloads declared on different classes of a
  hierarchy all accept a call, the most-derived class's overload is chosen
  instead of raising "ambiguous overload". Two matching overloads of the same
  class are still ambiguous.
- Inside a generic class created without type arguments, including a raw
  subclass such as `class Sub<T> extends Box<T>`, `v as T`, `v as ?T` and
  `v as list<T>` return the value unchanged instead of raising
  `cannot cast X to T`, and `v instanceof T` is true for any non-null value.
  Bound class type parameters and generic function or method type parameters
  still check.
- Interface default methods resolve the interface's type parameters through
  the implementing class: with a raw implementer `v as T` behaves like `any`;
  a bound implementer checks and names the bound type
  (`cannot cast P to int`), including for defaults declared in another module.
- Interface default methods are inherited through the whole interface
  hierarchy. A sub-interface's own default replaces its parent's; conflicting
  defaults from unrelated interfaces still require an override.
- A class or interface may extend or implement one declared later in the same
  module on both runtimes. Using a class before its own declaration still
  raises "not declared".
- A class can extend, and a class, interface or enum can implement, a type
  named through a type alias (same-module, imported, from-imported, or an
  alias of an alias). An alias of a parameterized class carries its type
  arguments, and `reflect.parent` / `reflect.interfaces` report the target.
- `v instanceof any` is true for every value, including null, and
  `v instanceof ?T` is true when `v` is null or `v instanceof T`, for
  primitive, class, interface, enum, generic, union, alias and type-parameter
  targets. Match type patterns such as `case ?int n` follow the same rule.
- Match type patterns (`case T n`) and list-pattern element types
  (`case [T a]`) resolve type aliases and keep `?` and type arguments, the same
  as `instanceof`.
- A nullable alias of a union or intersection (`type MaybeNum = ?Num;` with
  `type Num = int | float;`) accepts null wherever it is used, including through
  alias chains and imported aliases. Its expanded type is shown as
  `?int | ?float` in error messages and reflection, and `reflect.fields`
  reports `nullable: true` for such fields.
- Interface type arguments pass through interface `extends` clauses: with
  `interface Titled<A> extends Holder<A>`, `class C implements Titled<int>`
  binds `Holder`'s `T` to `int` for inherited defaults, through aliases,
  several parent interfaces and imported interfaces.
- Fields declared on a parent interface are added to classes that implement a
  sub-interface, in the same module or across modules, and appear in
  `reflect.fields`. Conflicting field types anywhere in the interface hierarchy
  are a compile-time error, also reported by `geblang check`.
- A failing return check names the bound type
  (`Box.get expects int return, got string`) for generic class methods,
  interface defaults, closures and generic functions called with type
  arguments. An unbound `T` is still shown as `T`.
- `geblang check` also checks the project modules a file imports, directly or
  transitively, and reports their errors at their own file and line, once per
  module. Circular imports between project modules are reported at the import
  that closes the cycle. Stdlib modules and package dependencies are not
  descended into.

- A generic interface type such as `Holder<string>` checks its type
  arguments against the implementing class's `implements` clause, through
  parent classes, interface `extends` clauses, aliases and module boundaries,
  at declarations, parameters, returns, fields and casts. A raw implementer is
  accepted. `instanceof`, match type patterns and `geblang check` agree.
- Inside a class body, static initialisers and member decorators run in
  declaration order on both runtimes, and the class decorator runs last with
  the finished class. The class name is bound only after its decorators run.
- `reflect.method(instance, name)` returns a function on both runtimes: it
  renders as `<func name>`, has typeof `func`, takes named arguments, and
  `reflect.doc` and `reflect.parameters` report the method.
- The bytecode cache directory is keyed by the `geblang` binary's build ID as
  well as its version, so a different build recompiles instead of loading
  bytecode another build produced. `geblang cache clean` removes all of them.
- `reflect.method(Class, name)` returns a callable unbound method that takes
  the receiver as its first argument (positional or named arguments after it),
  dispatches on the receiver, and raises a `TypeError` for a receiver of the
  wrong class. `reflect.function("name")` returns the function itself,
  rendered as `<func name>`.
- `geblang check` checks call arguments wherever a call appears (initialisers,
  arguments of other calls, returns, conditions, `${...}` interpolation,
  constructor arguments, closures) and reports each mismatch at the argument's
  line and column. It also compares generic interface type arguments across
  modules, and types constructor calls and enum variants from other modules.
- An enum implementing a generic interface (`enum E implements Holder<int>`)
  keeps its type arguments: declarations, parameters, returns, casts,
  `instanceof` and match patterns compare them like a class, and inherited
  interface defaults see `T` bound.
- A callable decorator on a static field is a write barrier: it runs on the
  field's initialiser (in member order) and on every later write, including
  compound assignment, writes from methods, through subclasses and from other
  modules. Metadata decorators are unchanged.
- `reflect.location` of a function, method, static method or destructor whose
  decorator returns a new callable reports where that callable was written, on
  both runtimes and across modules.
- `geblang check` checks method existence, arity and argument types on
  receivers typed with module-qualified, aliased or from-imported class names,
  including methods inherited from classes in other modules. A call whose
  arguments fit no overload is reported as an argument mismatch, once.
- The evaluator (`--disable-vm`, `geblang test --runtime=evaluator`) rejects
  statically known errors before running, such as a type error in a function
  that is never called, with the same message and position as the VM, for the
  entry file and every imported module.
- A decorator argument must be a literal, a literal list/dict/set, a type or a
  function. Anything else (for example `@scaled(boom())` or `@scaled(xs[3])`)
  is a compile-time error in every decorator position, on both runtimes and in
  `geblang check`; field decorators no longer drop such arguments silently on
  the VM.
- A module-qualified decorator (`@mod.name`) is metadata only and is never
  applied. `geblang check` warns (`warning[decorator]`) when it names a
  decorator function of that module; import the function with `from` to apply
  it.
- `geblang check` reports a function or method result that can never fit the
  typed target it is written to (a field, field initialiser, typed local or
  declared return), within one module or across modules, and a field
  initialiser whose value does not fit the declared type. A mismatch is
  reported once even when the statement spans several lines.
- `reflect.location` of an overloaded function is `null` on both runtimes, and
  `reflect.function` and `reflect.class` match names case-sensitively on the
  VM.
- `geblang build --native` (experimental): lists and dicts are shared by
  reference exactly as in the interpreter, so a mutation through an
  assignment, parameter, return value, field, closure capture or collection
  element is visible through every other name. A typed list or dict used where
  a wider element type is declared shares the same collection, and writes
  through the wider name keep the original element type.
- Test assertions (`assertEquals`, `assertTrue`, `fail`, `assertThrows`,
  `assertThrowsOf` and the other `test.Test` assertions) raise `AssertionError`
  instead of `RuntimeError`. `AssertionError` extends `Error` but not
  `RuntimeError`, so a `catch (RuntimeError e)` around an assertion no longer
  hides a failing test, and `assertThrowsOf(fn, "RuntimeError")` no longer
  accepts a failed assertion inside `fn`. Wrong-argument usage errors are still
  `RuntimeError`.
- `geblang check` warns (`swallowed-assertion`) when a test assertion sits
  inside a `try` whose catch clause would also catch `AssertionError`.
- Imports are loaded before a module's or script's top-level code runs,
  wherever the import appears, so a module that fails to load stops the
  program before any top-level output on both runtimes.
- `geblang build` fails with the module name and position, and writes no
  binary, when a bundled module has a static error.
- `reflect.location` is null for an overloaded method or static method,
  however it is reached, as for overloaded top-level functions.
- Calling any method on null, including `toString`, `toInt`, `toBool` and the
  other conversion methods, raises `RuntimeError`
  `cannot call method NAME on null` on both runtimes; use `x as string` or `?.`
  when a value may be null.
- Method values and static method values of an overloaded method
  (`let f = obj.m;`, `let g = Cls.s;`) select the overload on each call like a
  direct call, including inherited and cross-module overloads, named
  arguments, spreads, defaults, callbacks such as `list.map`, and values from
  `reflect.method` / `reflect.staticMethod`. Previously they bound only the
  first overload. `reflect.parameters` and `reflect.returnType` describe the
  first overload.
- `geblang check` reports a static field or method used through a typed
  instance, with the same message the runtimes raise.
- `geblang run` and `geblang test` include the line and column on
  static-analysis errors (`line L:C: ...`, prefixed with `module NAME:` for an
  imported module).
- Exported module variables are live bindings: reading `module.name`, an
  aliased module, or a name brought in with `from module import name` returns
  the exporting module's current value on both runtimes, in cached runs and in
  built binaries, instead of the value at import time. Exported collections
  keep their identity until the module reassigns them.
- A decorated function always applies the wrapper's own parameter types after
  its declared signature matches, on both runtimes, including for overloads,
  method values, `reflect.method`, static methods and imported functions.
  Previously the evaluator skipped this check.
- `reflect.decorators`, `hasDecorator` and `decorator` on an overloaded method
  or static method report only the first overload's decorators, however the
  value is obtained, matching `reflect.parameters`.
- Postfix `x++` evaluates to the old value on both runtimes (the evaluator
  returned the new value), and prefix `++x` / `--x` are supported.
- `geblang check` warns (`unset-field`) when a class with a constructor has a
  non-nullable class, interface or enum field with no initialiser that no
  constructor assigns, and reports `++` or `--` on something that is not a
  variable, field or index as an error.
- Reassigning a `const` is a compile error on both runtimes and in
  `geblang check` (`cannot assign to constant "k"`), for `=`, every compound
  assignment, `++`/`--` and destructuring assignment, in every scope.
  Previously the VM silently allowed the write.
- Reassigning a name brought in by `from module import name` (plain or `as`
  alias) is a compile error on both runtimes and in `geblang check`
  (`cannot assign to imported name "name"`). A from-imported list, dict, set
  or instance is the exporting module's own object: mutating it through the
  imported name updates the module's value. Previously the evaluator froze
  imported objects and the VM let the importer rebind the name.
- Compound assignment (`+=`, `??=` and the other `op=` forms) on a field,
  static field or list/dict element evaluates the receiver and the index once.
- An assignment, compound assignment or prefix `++`/`--` used as a value
  yields the value actually stored in a field with a callable decorator (after
  the decorator ran) on both runtimes.
- Callable decorators on instance fields also run on the field's initialiser,
  literal or computed, each time an instance is created, as decorators on
  static fields already did.
- A decorator may return a named nested function or a bound method value on
  the VM, as it already could on the evaluator.
- Names bound by a const destructuring (`const [a, b] = ...`,
  `const {x} = ...`, `const a, b = ...`) are constants: reassigning one in any
  form is a compile error on both runtimes and in `geblang check`, and their
  values are frozen like a plain `const`. `geblang fmt` keeps the `const`.
- Writing, compound-assigning or incrementing a member a module does not
  export reports `m has no exported member x`, the same error as reading it,
  on both runtimes and in `geblang check`.
- A static-analysis error inside an imported module shows its line and column
  on both runtimes (`module NAME: line L:C: ...`).
- `export` on a destructuring declaration exports every bound name (list, dict
  and bare forms). Exported `let` names read live like other exported
  variables; `export const` names stay constant and frozen.
- A top-level destructured name that repeats an existing top-level declaration
  is a compile error (`"a" is already declared in this scope`) on both runtimes
  and in `geblang check`.
- `geblang check` and the compile step check named-argument method calls,
  static and instance, against every overload in the class chain, including
  ones inherited from other modules. A call with an unknown parameter name, a
  missing argument, or argument types no overload accepts reports
  `no matching overload for Class.method: got (name: type, ...)` at the call;
  an argument typed `any` is checked by name only.
- Calling a decorated `async` function or method returns one Task that
  resolves to the wrapper's result on both runtimes, for functions, methods,
  static methods, nested functions, method values, `reflect.method` values and
  imported callables. Inside a wrapper, `next(x)` gives the original body's
  plain value, so `return next(x) + 1;` works; `await next(x)` still works. A
  wrapper that returns a value without calling `next` gives a Task resolving to
  that value. Previously the evaluator returned the wrapper's raw result and
  passed a Task as `next(x)`.
- `geblang check` and the compile step check named arguments in calls to
  functions and constructors imported from another source module
  (`mod.f(x: 1)`, aliased modules, `from`-imported names), and the fixed
  parameters of named calls to variadic functions and methods. A call no
  overload binds by name reports `no matching overload for mod.f: got
  (name: type, ...)` before the program runs; arguments typed `any` are checked
  by name only.
- Uncaught-error traces label every frame of a decorated call after the
  decorated function, however many decorators are stacked: the outermost
  wrapper reads as the call would (`Class.m` for a method, `m` for a function)
  and inner wrappers and the original body read `m`, on both runtimes,
  including statics, enum methods, async callables and imported members.
- `geblang check` and the compile step check arguments against union,
  nullable union and alias-of-union parameter types, positional or named, for
  method calls and for functions, constructors and methods imported from
  another module.
- `geblang check` and the compile step check static method calls on a class
  imported from another module (`C.make(...)` after `from m import C`,
  `m.C.make(...)`, aliased modules), including statics inherited across
  modules and calls to a static the class does not declare.
- Method calls, static method calls, calls to methods inherited from an
  imported class, and object construction are faster on the VM (roughly 15 to
  40% in micro-benchmarks).
- A type alias, class, interface or enum can no longer use a built-in type
  name (string, int, float, decimal, bool, bytes, list, dict, set, range,
  void, any, null, callable, func, function, iterable, generator), and neither
  can a type parameter. Such a declaration is a compile error at the name, for
  example `cannot use built-in type name "string" as a type alias name`.
  Previously `type string = decimal;` silently changed what `string` meant.
  Type alias and type parameter names are checked in any letter case; class,
  interface and enum names such as `Range` or `String` are still allowed.
- Method calls through `this` or a variable typed as a class from the same
  module, calls to single-overload static methods, repeated calls to plain
  methods, and `instanceof` tests against a class, interface or enum from the
  same module are faster on the VM (roughly 40 to 55% in micro-benchmarks).
- An integer literal reached through `?:`, `??` or a match arm converts to a
  `float` or `decimal` parameter, return, field or declaration exactly like a
  bare literal on both runtimes, including methods called through `this`,
  inherited methods, `any` receivers, named arguments and overload selection.
- Extending or implementing a class or interface that another module does not
  export, directly or through an exported type alias, is rejected on both
  runtimes and by `geblang check` (`parent class "mod.Hidden" is not
  declared`).
- A class, interface or enum named like a built-in type in another letter case
  (such as `Set`, `Null` or `Callable`) is matched only by its own instances,
  and built-in values only by the lower-case name, in `instanceof`,
  parameters, returns, fields, casts, collections and match patterns, on both
  runtimes. Classes named `Null`, `Any` or `Void` can be used as types.
- Compiling the same program always produces byte-identical bytecode, and
  interface default methods are attached in source order.
- Faster startup when bytecode is not yet cached: each imported module is
  parsed once for cross-module analysis instead of once per importer, and
  module path resolution, stdlib path discovery and `geblang.yaml` parsing are
  cached for the life of a `run`, `test`, `check` or `build` command (a large
  framework import cold-starts about 2x faster; the REPL and editor tooling
  still see new files immediately).
- Typed collection parameters, returns and casts are cheaper: a dict built by
  native code no longer has its keys re-sorted on every check, and
  `list<any>`, `set<any>`, `dict<any, any>` and `dict<string, any>` no longer
  check each element. Results and error messages are unchanged.
- Reading an exported variable that its module only sets during
  initialization costs the same as reading an exported const; variables the
  module reassigns later are still read live.
- Calls into imported modules are faster on the VM (an `alias.fn(...)` call or
  a method call on an imported class instance costs about 15 to 25% less),
  calling a function or closure stored in a variable is about 2x faster, and
  calling a same-module method stored as a value is about 4 to 5x faster.
- `instanceof iterable`, `instanceof iterable<T>`, `case iterable` match
  patterns and `as iterable` accept exactly the values an `iterable` parameter
  accepts (lists, sets, dicts, strings, ranges, generators and classes with
  `__iter` or `__next`), on both runtimes.
- `web.session` `MemorySessionStore` and `web.cache` `MemoryCacheStore`
  (including the bounded cache) time expiry and sweeps on the monotonic clock,
  so a system clock adjustment no longer lengthens or shortens a session or
  cache entry. The Redis, file, database and cookie stores keep Unix-time
  expiry.
- `reflect.methods` lists enum method names, including adopted interface
  defaults, with their declared spelling instead of in lower case, and accepts
  an enum variant, listing its enum's methods.
- Calls into another module are much faster on the VM: a caller now reuses a
  worker for each module it calls and passes arguments without boxing.
  `alias.fn(...)` calls are about 3x faster; method calls on imported
  instances, methods inherited from an imported class, interface defaults,
  static methods and function or closure values from another module are about
  2.5 to 5x faster. A module function that writes a module global no longer
  makes the next call recopy all of that module's globals.
- Object construction is faster on the VM (per-class facts such as the class
  value, abstractness, field initialiser plan and single-constructor match are
  computed once): about 25% for a simple class.
- `dir()` reports class and instance member names with their declared
  spelling instead of in lower case; `dir(Enum)` lists the variants, `values`,
  `fromName` (plus `from` and `tryFrom` on a backed enum) and the methods, and
  `dir(variant)` lists `variant`, `fields` (plus `value`) and the methods.
- `reflect.method(Enum, name)` returns the method unbound: it takes a variant
  of that enum first, then the method's arguments.
- Bytecode caches from earlier builds are recompiled automatically.

### Fixed

- On the evaluator, a subclass method whose parameter names a class or
  interface through another module's exported `type` alias now overrides the
  parent method, as it already did on the VM. Calls to it no longer fail with
  "ambiguous overload".
- `geblang test` reports semantic errors in a test file, such as using `io` or
  `sys` without importing it. The test runner's own imports previously hid
  them, so a file `geblang check` rejected could still pass.
- `io.stdout()` and `io.stderr()` handles write to the program's original
  streams. Redirecting stdout or stderr to such a handle while already
  redirected no longer crashes the process with a stack overflow; output sent
  to it reaches the terminal.
- `geblang check` and the runtimes accept native-function arguments typed by a
  generic type parameter again (`math.abs(x)` with `T x`); the static argument
  check had rejected them.
- An async (non-generator) call is typed as `Task` of its declared return
  type: `Task<int> t = work(1);` is accepted, including for overloads, while
  `int x = work(1);` and a `Task<string>` for an `int` result are reported by
  `geblang check`.
- On the VM, test classes run `setup`, `teardown`, `setupClass` and
  `teardownClass` hooks inherited from a base class in another module, as on
  the evaluator.
- `math.min`, `math.max` and `math.clamp` accept strings in static checking,
  as they always did at runtime; `net.joinHostPort` accepts an int port
  (0-65535).
- Handle-taking `io` functions still accept a `streams.IOStream` in place of
  its handle, but `io.print` / `io.println` print the stream object itself on
  every runtime. `io.close(stream)` on a `streams.IOStream` marks it closed,
  so a later `stream.close()` does nothing.
- `datetime.fromUnixMillis` no longer overflows past the year 2262; every
  int64 millisecond value, including negative ones, maps to the correct
  instant.
- Decimal database parameters bind as their exact decimal text instead of
  being rounded to 10 places; a repeating decimal such as `1 / 3` is rounded
  to 20 fractional digits.
- The placeholder binder no longer applies MySQL backslash escapes inside
  backtick identifiers, ignores a PostgreSQL `$` that continues an identifier
  or has no closing tag, and treats `E'...'` as an escape string only when `E`
  stands alone, so placeholders after these constructs bind correctly.
- JWT `exp` / `nbf` checks no longer overflow with a leeway on extreme claims,
  and fractional NumericDates never widen the valid window (`exp` rounds down,
  `nbf` rounds up).
- `crypt.passwordHash` raises `ValueError` when `cost` is given without an
  `algorithm`; pass `"algorithm": "bcrypt"` to use a bcrypt cost.
- Archive entry names with a component ending in `.` or a space, containing
  `:`, or naming a Windows device (`CON`, `PRN`, `AUX`, `NUL`, `COM1`-`COM9`,
  `LPT1`-`LPT9`, with or without an extension) report `safeName` false and are
  refused by `archive.extract` and the streaming writer on every platform.
- A cancelled task raises `CancelledError` at an `await` (or `async.await`) of
  a plain non-task value too, so a loop of such awaits stops.
- `jobs` workers claim due work with an indexed `run_at_ms` range lookup
  again; the clock-rollback-safe check for immediate and zero-delay retry jobs
  runs only when nothing is due.
- `geblang lsp` and `geblang dap` reject wildcard `--host` values (`0.0.0.0`,
  `::` and other unspecified forms) and ask for a concrete interface address.
- `geblang build --native` (experimental) supports `json.stringify` with the
  `indent` and `sortKeys` options.
- Cancelling a task interrupts `Mutex.lock`, `RWMutex.lock` / `rlock` and
  `WaitGroup.wait` with `CancelledError`. An abandoned lock wait never
  acquires the lock later, and cancelling a group wait preserves its count.
- `metrics.toPrometheus` raises `ValueError` identifying an invalid metric
  name without changing stored data or emitting malformed exposition.
- Undefined functions produce one source-located diagnostic. Single-signature
  generic argument errors explain invariance and show expected and actual
  types. Nested-call argument errors name the rejecting outer function.
- Primitive method calls validate statically known callback signatures and
  argument types, including callback/initial-value order for `reduce`.
- Reflection errors for a non-function export include its requested name on
  both runtimes, including import aliases and names read from variables.
- Union parameters contextually type integer literals: prefer `int` when
  accepted, otherwise use the sole `float` or `decimal` alternative. When both
  are possible, use an explicit cast. Integer variables retain their type.
- Behind `trustedProxies`, an `X-Forwarded-For` / `-Proto` / `-Host` header
  sent on several lines is read as one comma-separated list, so a
  client-supplied first line cannot hide the address a proxy appended.
- `web.sse` treats CRLF, CR and LF all as line breaks in `data` bodies and
  comments, so every line becomes its own field. An event name or `id`
  containing CR or LF throws `ValueError`.
- A dotted decorator name such as `@Tag.mark` is always metadata on the VM
  too; previously it could call a static method of the same name.
- `geblang check` no longer counts a decorator whose case differs from an
  imported name as a use of that import, so the unused-import warning now
  reports it.
- Session store `clear` also deletes any session id set earlier on the same
  response.
- `json.parseAs`, `yaml.parseAs` and `toml.parseAs` on the VM now use a
  constructor parameter's default when its key is absent, matching the
  evaluator. Previously they failed with `missing field`.
- parseAs now matches keys to constructor parameters by their declared names
  on the VM (`userId` reads `userId`), and a default can refer to earlier
  parameters on both runtimes.
- Db row mapping (`Rows.as`, `mapTo`, `queryOne(Class, ...)`) needs columns
  only for required constructor parameters. A defaulted constructor parameter
  with no column takes its default.
- Db row mapping reads class metadata once per class, so repeated
  `queryOne(Class, ...)` calls are faster, and mapping is safe from concurrent
  tasks and request handlers.
- A decorator that returns its target unchanged now works on the bytecode VM
  in every position (function, method, static method, constructor, class),
  including when the decorator is imported with `from m import f` or an alias.
- Class and member decorators now run on the bytecode VM when the class
  declaration is reached, in source order with top-level variable
  initialisers, also when a module runs on import. They can read module
  variables declared above the class, as on the evaluator.
- The bytecode VM now raises the catchable `"Name" is not declared` error when
  code reaches a class or enum before its declaration has run (construction,
  static member access, use as a value), matching the evaluator; `instanceof`
  against such a class is `false`.
- A subclass override decorated with a forwarding wrapper such as `func(any
  ...args)` now replaces the parent method on the evaluator instead of failing
  with `ambiguous overload`, matching the VM.
- A module's decorators now run once per declaration on the VM; calls into the
  module from other modules, async tasks and concurrent request handlers reuse
  the decorated results instead of running the decorators again.
- `reflect.class` given a value that is not a class, instance or name string
  now raises `reflect.class expects class, instance, or name string, got
  <type>` on both runtimes.
- A decorated top-level function used as a value now calls the decorated
  function on the VM, matching the evaluator.
- a method of a generic class whose parameter or return type names a generic
  class through an import alias, such as `bx.Box<T>`, now accepts the matching
  instance once `T` is bound, on both backends. A same-named class from
  another module is still rejected.
- a class value from the entry file passed to a parent constructor, a parent
  method or a decorated function in another module keeps its identity.
  `reflect.fields` and decorator reflection there now see the right class.
- Calling an inherited overload through a parent-typed variable or parameter
  no longer fails with a TypeError on the VM, and `geblang check` no longer
  reports "no matching overload" for a call an inherited overload accepts.
  Inherited overload errors name the receiver's class on both runtimes.
- On the VM, an imported class that extends a class from another module now
  inherits default methods from a cross-module interface it implements.
- Implementing an imported class or extending an imported interface, directly
  or through an alias, raises "is not an interface" / "is not a class" on the
  VM as it did on the evaluator, and `geblang check` reports it statically.
- On the evaluator, calling methods on a raw generic instance no longer binds
  its type parameter; `reflect.typeBindings` stays `{}` as on the VM.
- A subclass that renames an inherited type parameter
  (`class Sub<X> extends Box<X>`) leaves the parent's parameter unbound when
  created raw and binds it through every level when given type arguments.
- A class or interface whose `extends` chain loops back on itself, including
  through a type alias, is rejected before the program runs with
  `inheritance cycle: A -> B -> A`. Previously the VM and `geblang check` could
  hang.
- Errors and stack frames raised inside an interface default method inherited
  from another module name the implementing class rather than the interface.
- Interface defaults reach classes across chains of several modules (a class
  extending an imported class that implements an interface from a third
  module) on the VM, through method calls, named arguments, method values and
  `reflect.method`. A class's own interface defaults take precedence over a
  method on an imported parent class.
- Method values of inherited interface defaults (`let f = obj.method;`) work on
  the VM.
- Fields from imported interfaces are type-checked on write and listed by
  `reflect.fields` on the VM.
- On the evaluator, errors and stack frames from enum methods and the
  interface defaults an enum inherits name the enum (`Mode.typed`).
- On the evaluator, a class extending one declared later in the module no
  longer runs the later class's static initialisers and method decorators
  early; they run in source order, as on the VM.
- On the evaluator, `extends` and `implements` clauses may name a type alias
  of a class or interface declared later in the module.
- Fields an interface declares, directly, through interface `extends` or from
  an imported interface, can be assigned from outside the class, including
  compound assignment. Writes are type-checked at run time and by
  `geblang check`.
- Enums can call default methods of imported interfaces and their ancestors
  from any module, with named arguments; stack frames inside the default name
  the enum. `reflect.method(variant, name)` returns the method bound to that
  variant.
- Reading a method off an enum variant without calling it
  (`let f = Status.Active.describe;`) gives a function bound to that variant,
  for own methods and inherited interface defaults.
- On the VM, calling a method on an enum variant declared in the main script
  from inside an imported module no longer runs the wrong function.
- `v instanceof A & B` and an intersection alias are true when the value
  satisfies every member, including nullable aliases, mixed unions and imported
  aliases. Match type patterns agree, and `geblang check` no longer reports a
  false error after narrowing to an intersection.
- `geblang check` resolves a generic class's type arguments through `extends`
  clauses, so `Box<int> b = Pair<string, int>()` with
  `class Pair<A, B> extends Box<B>` is accepted and `Box<string>` is rejected.
- `clone.deep` of an interface keeps its source location, default methods and
  fields.
- `geblang build --native` (experimental): type aliases used as generic type
  arguments (`list<Id>`, `dict<Name, Id>`, `Id[]`) are resolved; an alias of a
  union or intersection used as a type argument reports a diagnostic instead of
  failing in the Go build.
- Static initialisers can refer to their own class by name on both runtimes:
  earlier statics are visible, literal statics hold their value from the
  start, and computed statics read as null until their initialiser runs.
- A field decorator that cannot accept its arguments, or throws, raises its
  own error and error type on both runtimes, with a single stack frame.
- `reflect.function("name")` and `reflect.method(Class, name)` are callable on
  the VM, and `reflect.function(value)` accepts user functions there.
- An enum value can be cast to an interface it implements, including a parent
  interface, on both runtimes, and a default returning `list<T>` works on
  enums.
- `geblang check` no longer rejects a class whose local interface extends an
  imported generic interface as unrelated to that interface.
- Diagnostics for expressions inside `${...}` interpolation point at their real
  source column.
- `geblang build --native` (experimental): list and dict literals take the
  declared element type, so `list<any> xs = [1, 2]`, `list<int | float>` and
  union aliases such as `list<Num>` build and run, including nested literals,
  arguments, returns, assignments and field defaults.
- Collection element checks honour generic interface arguments:
  `list<Holder<int>>` (and dict, set, `T[]` and nested shapes) accepts
  classes, subclasses, extending-interface implementers and enums that bind
  `int`, rejects ones that bind another argument, and accepts raw implementers.
- A generic interface imported with `from ... import` (plain or aliased) is no
  longer wrongly rejected by the VM's compile-time argument, return, field and
  declaration checks.
- `reflect.location` works on cached modules and built binaries; it returned
  null there for functions and classes reached by name.
- Calling a method from `reflect.method` or `reflect.staticMethod` with bad
  arguments raises the same errors as calling the method value: a
  per-parameter `TypeError`, `Class.m missing argument x`, or
  `Class.m expects at most N arguments, got M`.
- `geblang build --native` (experimental): an existing typed list or dict can
  be passed where a wider element type such as `list<any>` or
  `dict<string, any>` is declared, as an argument or a typed local's initial
  value, when the receiving name is only read. Other such uses get a build
  diagnostic instead of a Go compile failure.
- Negative number decorator arguments such as `@range(-1, 5)` work on the
  evaluator as well as the VM.
- A call that both omits a required argument and passes a mistyped one,
  including a field decorator write or a call through `any`, reports the
  missing argument on both runtimes.
- Generic interfaces imported with `from m import Holder as RH` keep their
  type arguments: `RH<int>` rejects a class implementing `RH<string>` on the
  VM, and `instanceof RH<string>` and `match` cases on aliased generic
  interfaces match on both runtimes.
- Zero-argument `dir()` in a script runs on the evaluator fallback and is
  reported by `geblang check` as a `vm-unsupported` warning instead of a
  compile error.
- An enum implementing a generic interface with default methods no longer
  fails with an unbound `list<T>` return error on the evaluator fallback path.
- `geblang build --native` (experimental): static fields are supported,
  including reads, writes and compound assignment from methods, static
  methods, functions, closures and other modules, inherited statics, and the
  interpreter's declaration order. List mutation through a parameter or a call
  result, negative list indexes, and arguments to functions in other modules
  build. Forms the native build cannot reproduce faithfully are build
  diagnostics.
- Reading, assigning or calling a static member through an instance gives the
  same error on both runtimes, naming the form to use:
  `Config.level is a static field; read it as Config.level`.
- `list.removeAt` with an out-of-range index reports `list index out of range`
  on both runtimes, and non-int index errors from `removeAt` and `insert` read
  `index must be int, got <type>`.
- `geblang check` reports a line and column for every semantic error,
  including reassignment type mismatches, duplicate overloads, missing
  interface methods and failed generic constraints.
- `geblang build --native` (experimental): a missing typed dict key reads as
  null, and classes, interfaces and enums imported from another module build.
- On the VM, static field writes are no longer lost when the writing code runs
  through a decorated member, a generator or async method, a deferred call, a
  callback run by a native function such as `list.map`, or, across modules,
  through named arguments or a `parent()` constructor or method chain.
- On the VM, `assertThrows` and `assertThrowsOf` run their callable when the
  test class extends a `test.Test` subclass imported from another module.
- Calling a method that a built-in type does not have reports
  `unknown method TYPE.NAME` on both runtimes whatever the argument count, and
  reading a missing member of a built-in value as a field reports
  `TYPE has no field NAME`.
- On the evaluator, calling an overloaded enum method positionally selects the
  matching overload.
- Values returned by `reflect.method` accept named arguments for overloaded
  methods and can be passed to native callbacks such as `list.map`.
- Static method calls on a subclass find overloads it inherits from a parent
  class declared in another module.
- `toString()` works on lists, dicts, sets and ranges on both runtimes and
  returns the same text as `as string`.
- `string.matchesRegex`, `splitRegex` and `replaceRegex`, `list.concat`,
  `list.chunk` and `list.windowed` raise the same method-named argument errors
  on both runtimes (for example `string.matchesRegex expects a string
  pattern`).
- A static call that matches no overload, where some overloads come from a
  parent class in another module, raises `no matching overload for
  Class.name` on both runtimes, and `reflect.staticMethod` of an overloaded
  static renders as `<func name>` on both.
- `++` and `--` on a decimal or float variable work on the evaluator, and
  `geblang fmt` keeps the space in `- -x`.
- On the VM, writes a module's own functions made to that module's globals are
  no longer lost between calls (string-literal appends such as
  `label += "b"`, and `++`/`--` used as a statement).
- On the evaluator, `from m import items` no longer freezes the module's own
  list or instance, so the module's later mutations work.
- Reading, writing, compound-assigning or incrementing an instance field that
  does not exist raises `C has no field x` on both runtimes.
- When no inherited static overload accepts the arguments, the error names the
  class the call went through (`no matching overload for B.s`), including
  through a class held in `any`, static method values and
  `reflect.staticMethod`.
- On the VM, reading a name after writing it through `__set` calls `__get`
  instead of failing with `has no field`.
- A method decorator that returns a bound method value keeps that method's own
  receiver as `this`, and the decorated method's body still sees the instance
  it was called on, on both runtimes.
- Overloaded static methods inherited from a class in another module work
  through every call form on a local subclass (direct, through `any`, named
  arguments, spread, static method values and `reflect.staticMethod`); a
  failed selection names the class the call was made on, once, with the
  method's declared case.
- Functions, methods and closures may refer to names bound by a top-level
  destructuring declared later in the file, as with a plain `let`.
- A method decorator that returns a bound method value passes the decorated
  call's instance to the original method body when the wrapper is async or a
  generator, or calls the body from an async function or generator it starts,
  including across modules.
- A named-argument static call that neither a class's own overload nor one
  inherited from a class in another module accepts reports
  `no matching overload for <Class>.<method>` on the VM, as on the evaluator.
- Awaiting an async function or method whose decorator returns an async
  wrapper (a bound method, closure, nested function or static method, from any
  module) gives the wrapper's final value on the VM instead of a nested Task.
- Calling a `reflect.method` value of an async method returns a single Task on
  the evaluator, so awaiting it gives the method's value.
- A named-argument call to a static method compiles and runs when only an
  overload inherited from a class in another module accepts the names.
- Inside the wrapper of a decorated nested async function, `next(x)` returns
  the body's value on the VM instead of a Task.
- Assigning an overloaded decorated async function's call to a `Task` variable
  no longer reports "no matching overload" on the evaluator.
- On the evaluator, calling a generator or async enum method no longer gives
  its variant as `this` to the next call, such as a bound method value.
- `reflect.function` accepts a method reflected with `reflect.method` on the
  VM, as on the evaluator, and rejects any other value with
  `reflect.function expects function, got <type>` on both runtimes.
- A module imported under two names (`import shapes; import shapes as geo;`)
  names itself in call errors the way the call was written, on both runtimes.
- Async methods with two or more stacked decorators imported from other
  modules keep their receiver on the VM instead of failing with
  `method receiver is not available`.
- On the evaluator, `reflect.method` and `reflect.staticMethod` values of a
  decorated method call through the decorator chain like a direct call, and
  `reflect.parameters` and `reflect.returnType` report the declared signature.
- A wrong argument type passed to a decorated method, static or enum method
  raises a `TypeError` naming the member (`C.two expects string for parameter
  'label', got int`) on both runtimes.
- On the VM, a method call compiled before a subclass declared later in the
  same file that overrides the method ran the base class method instead of
  the override. This had been the case since 1.0.4.
- A method, static or constructor call compiled before a later overload in the
  same class body picked the wrong overload on the VM, or failed with a type
  error; an integer literal passed to a method where a subclass declared later
  adds an int overload now selects that overload.
- Constructors, static methods and parent methods declared after the code that
  calls them, including calls with named arguments, compile and select the
  right overload on both runtimes, and calling a generic function before its
  declaration no longer fails with `expects T`.
- A class named like a built-in type in another case, such as `Set` or
  `List`, is accepted as a parameter, return, field, collection element and
  cast type on the VM.
- A method wrapped by an async decorator from another module, called by many
  tasks at once, no longer sometimes runs against another task's instance, and
  the related data race is fixed.
- A decorated method's original body kept by an imported decorator and later
  called from an async task with no receiver no longer picks up the receiver
  of an unrelated decorated call, and a cross-module function reached through a
  callback from an async task no longer runs with another call's state.
- On the VM, an integer literal passed to a float or decimal parameter widens
  when a module calls a method on an instance of an importing module's
  subclass, an inherited interface default, or a static method inherited from
  another module, and named arguments to such methods bind by name instead of
  by position.
- `reflect.methods` and `dir` on the VM list the interface defaults a class,
  instance or enum adopts, including defaults from interfaces in other modules.
- On the VM, a function or closure handed out during a decorated method call
  and later called from an async task no longer runs with that method call's
  receiver.
- On the VM, a decorated method's original body kept by a decorator and called
  from inside an unrelated decorated method's call no longer runs with that
  other call's instance as `this`; it throws for want of a receiver, as on the
  evaluator. A decorated method called from inside another decorated method's
  call runs its original body with its own instance.
- Calling a missing method on a class that extends `test.Test` reports
  `unknown method Class.name` on the VM instead of `unknown class Test`, and a
  missing method called with named arguments reports `unknown method` on the
  evaluator too.
- A call that reaches `__call` or `__callStatic` with named arguments raises
  the same error on both runtimes:
  `X.name is handled by __call, which does not accept named arguments`.
  Previously the VM dropped the names from a static call.
- A callable decorator on a constructor wraps construction on the VM as it
  already did on the evaluator: the wrapper receives the bound arguments,
  calling the original runs the constructor body, and construction still
  returns the instance. The automatic parent constructor runs before the
  wrapper, and a decorated constructor that calls `parent(...)` itself no
  longer also runs the parent's no-argument constructor on the evaluator.
- Editor completion and hover show the correct result types for
  `reflect.methods`, `reflect.staticMethods`, `reflect.interfaces`,
  `reflect.interfaceParents` and `reflect.parent`, and `reflect.exports` as
  taking a module value.
- A class's own `__call` no longer shadows a method inherited from an imported
  parent class or an imported interface default on the VM.
- An integer literal passed to a function value now widens to a `float` or
  `decimal` parameter on the VM, as a direct call does, including imported
  functions and overload sets held in variables.
- A module-global assignment made before a throw is kept on the VM however the
  call was dispatched.
- Interface defaults and methods inherited from imported parents can be called
  from async tasks and generators on the VM.
- A parent constructor reached through `parent(...)` runs its own automatic
  parent constructor on the evaluator, as on the VM; a user-defined error
  subclass also runs its parent's no-argument constructor.
- Decorated constructor overloads are chosen by their declared signature on
  the evaluator (also in `parseAs`), so they are no longer reported as
  ambiguous and a decorated constructor that needs arguments is skipped by the
  automatic parent search.
- Reading and writing class static fields from concurrent tasks is no longer
  a data race on the evaluator. A read-modify-write such as `+= 1` is still not
  atomic.
- An interface default method inherited from another module runs in that
  module's scope on the evaluator, as on the VM: it reads and writes that
  module's globals and calls its functions and imports.
- Fixed a data race when the main script defined or decorated classes while
  other threads were calling its functions, for example from server handlers.
- An error class that declares no constructor runs the nearest ancestor
  constructor that takes no arguments, on both runtimes, and keeps the fields
  its ancestors declare. Its optional message (positional or `message:`)
  replaces one the ancestor set with `parent(msg)`, also when the class is
  constructed from another module on the VM.
- A class that extends an error class from another module, directly or
  through several modules, is an error class on the VM too: it can be thrown,
  caught by any ancestor and checked with `instanceof`, and keeps inherited
  fields and messages.
- An error class without its own constructor accepts the optional message,
  positionally or as `message:`, even when it or an ancestor declares fields.
- Passing more than one argument to an error class without its own
  constructor raises `X expects zero or one argument` on both runtimes; the
  evaluator used to ignore the extra arguments.

## 1.47.1

### Added

- `io.isReadable(path)` and `io.isWritable(path)` report whether the current
  process can read or write a path, using the operating system's access check.
  They return `false` for missing paths instead of raising. `pathlib.Path` gains
  matching `isReadable()` and `isWritable()` methods.

### Fixed

- Static checking recognizes locally declared descendants of a qualified
  imported parent when cross-module class information is unavailable.
- Immediate jobs and zero-delay or manual retries remain ready when the database
  clock moves backward. Workers no longer finish draining with that work left
  pending; delayed work keeps its schedule and ready-job age stays nonnegative.
- LSP and DAP TCP servers bind to loopback by default. `--host` selects another
  interface explicitly. CLI help now lists their TCP options, all formatter
  options and the `--vm` alias.
- The `io` handle functions accept a `streams.IOStream` (for example from
  `streams.memory()`) in place of its handle, and the `streams` helpers
  (`readAll`, `copy`, `copyN`, `limit`, `buffer`, `tee`) accept native `io`
  handles. Other values raise `TypeError` instead of an internal reflection
  error.
- `geblang check` warns when `this.x(...)` names a field rather than a method;
  call the stored value with `(this.x)(...)`.
- `geblang check` no longer reports an import as unused when it is reached only
  through a `reflect.function`, `reflect.class` or `reflect.module` name lookup.
- On the VM, `reflect.function` and `reflect.class` with a name containing
  more than one dot (`"web.http.Request"`) no longer fail to compile: a
  function lookup returns `null` and a canonical class name resolves, as on the
  evaluator.
- Editor completion describes the low-level `async.sync`, `async.atomic` and
  `async.channel` handle functions instead of labelling them internal.
- `geblang help` lists every help topic, including `worker`, `resolve`, `bind`
  and the new `licenses` topic (`geblang licenses --help`), and the build
  summary line points to `geblang help build` for the full option list.
- `pathlib.Path.isFile()` is true only for regular files. Devices, sockets and
  FIFOs were previously reported as files.
- `schema.validate` and `schema.validator` enforce `minimum`, `maximum`,
  `minLength`, `maxLength`, `minItems`, `maxItems` and `nullable`, as
  documented. These keywords were previously ignored, so values outside the
  bounds passed validation. Every violation is now reported with its path.
- An error thrown by a callback that a native function invokes, such as a
  `web.handle` route handler, is traced through every caller on the VM, as on
  the evaluator. The VM previously reported only the callback's own frame.
- A return-type `TypeError` is reported from inside the returning function, at
  its `return` statement, on both backends. The evaluator previously started
  the trace at the caller.
- `geblang fmt` gives the same result when run twice on a call whose argument
  indexes or reads a member of a call taking a function literal, such as
  `f("x", g(func(): void { ... })[0])`. The second run previously split the
  outer call one argument per line.
- An integer literal passed to a `float` or `decimal` parameter is typed by the
  parameter on the VM for every call shape, as on the evaluator: closure
  values, named arguments, and functions, constructors, methods, static
  methods, method values and `parent` calls into another module. The VM
  previously rejected the `int` for most of these.
- `parent(...)` and `parent.method(...)` accept named arguments when the parent
  class is in another module. The VM previously rejected them at compile time.
- An integer literal outside float range is an error where a `float` is
  expected (`integer literal ... is too large for float`) instead of silently
  becoming infinity. Literals within range still round to the nearest float.
- Database queries keep their dialect's syntax when placeholders are bound:
  PostgreSQL `::` casts work (they were rewritten into placeholders, so even
  `select '7'::int` failed), PostgreSQL dollar-quoted strings and MySQL `#`
  comments are left alone, and a string ending in a backslash, such as
  `'C:\'`, no longer hides the placeholders after it on SQLite and
  PostgreSQL.
- `crypt.jwtVerify` (and `jwtVerifyRS256` / `jwtVerifyES256`) reject a
  token that has expired (`exp`) or is not yet valid (`nbf`), returning
  `null` as for a bad signature. Previously only the signature was checked.
  `opts.leewaySeconds` allows for clock skew and `opts.now` fixes the clock
  in tests.
- Database rows convert by column type: `numeric`/`decimal` columns are
  `decimal` (they were strings on PostgreSQL and MySQL), PostgreSQL `bytea`
  is `bytes` (it was a string), date and timestamp columns are
  `datetime.Instant` with their fractional seconds (they were strings), and
  SQLite `BOOLEAN` columns are `bool`. MySQL booleans remain `int`. A
  `datetime.Instant` can be passed as a query parameter.
- An `Instant` used as text (interpolation, `as string`, printing,
  templates) is its RFC 3339 form, and a `Duration` its `toString()` form;
  values inside a printed list or dict keep the inspection form.
  `json`/`yaml`/`toml.stringify` write an `Instant` as RFC 3339 (they
  rejected it), and `parseAs` reads one back into an `Instant` field.
- `datetime.Instant` and `datetime.Duration` keep fractions of a second
  down to the nanosecond: an RFC 3339 string with a fraction keeps it, the
  new `datetime.fromUnixMillis` and `fromUnixNanos` build sub-second
  instants, and `diff`, `add`, `sub` and comparisons are exact.
  `toUnixMillis()`/`toUnixNanos()` include the fraction, and `toString()`
  shows it when present. Whole-second values behave and print as before.
- A process that cannot be started (missing executable, missing working
  directory) raises `IOError` from `sys.run`, `sys.start`, `process.run`,
  `proc.spawn` and `ext.load`; it raised `RuntimeError`.
- A task cancelled while waiting in `Semaphore.acquire()` stops with
  `CancelledError`; it kept waiting and later took the permit, so the
  permit leaked. `async.tasks.map` with a `concurrency` cap no longer starts
  queued items after one has failed.
- `json.stringify`, `yaml.stringify` and `toml.stringify` write dict keys in
  insertion order, nested dicts included; they sorted them alphabetically.
  Pass `{"sortKeys": true}` for the previous sorted output. Every JSON
  producer follows the same order, including HTTP JSON responses and log
  fields.
- `json.stringify(value, {"indent": 2})` pretty-prints JSON (a space count
  from 0 to 16, or an indent string such as `"\t"`).
- `io.lock(handle, "shared")` works again: the optional lock mode
  (`"exclusive"` or `"shared"`), and the optional headers argument of
  `http.get`, `http.post` and `http.postJson`, were rejected by built-in
  argument checking. `file.File.lock` and `tryLock` now take the mode too.
- `reflect.parameters`, `reflect.returnClass` and `reflect.fields` resolve a
  class from a built-in module, such as `http.Request`, in their `class` and
  `elementClass` entries; they reported `null`. Code that treats every
  non-null `class` as a user-declared class should check the new
  `reflect.isBuiltin(cls)`, which is `true` for runtime-provided classes.
- On the VM, `reflect.fields` reports `hasDefault: true` for a field with an
  initial value (it always reported `false`), and a built-in class's field
  entries carry `doc` and `decorators` like every other class.
- On the VM, `reflect.parentClass` returns a parent exported by a built-in
  module, such as `test.Test`; it returned `null` there while the evaluator
  returned the class.
- `geblang test` runs every test class in a file that descends from
  `test.Test`, including subclasses of another test class in the same file
  or in an imported module. It previously ran only classes written
  `extends test.Test` and silently skipped the rest.
- `@test` methods run in declaration order (own methods, then inherited
  ones); the order was previously unspecified and could vary between runs.
- On the VM, `test.run` accepts a test class imported from another module
  (it raised `class index out of range`) and runs the tests a class inherits
  from a parent in another module.
- `crypt.passwordHash` defaults to argon2id; pass `{"algorithm": "bcrypt"}`
  for bcrypt. `passwordVerify` still accepts both, so stored bcrypt hashes
  keep working. bcrypt (`passwordHash` and `bcryptHash`) raises `ValueError`
  for a password over 72 bytes instead of failing with an untyped error.
- Archive entries from `archive.zipRead`, `tarRead`, `tarGzRead` and the
  streaming `ArchiveEntry` carry `safeName`, `false` for a name that
  `archive.extract` would reject (traversal, absolute, drive-letter or
  backslash paths).
- SMTP refuses to send over an unencrypted connection by default: if the
  server offers no STARTTLS (or TLS is turned off), `smtp.send` raises an
  error before authenticating or sending. Loopback hosts are exempt; set
  `requireTLS: false` or `transport.withRequireTLS(false)` to opt out.
- `markdown.renderHtml` is safe for untrusted input by default: raw HTML is
  escaped and `javascript:`, `vbscript:`, `file:` and non-image `data:` URLs
  are dropped. Pass `{"unsafe": true}` for the previous behaviour, which
  rendered raw HTML and every URL as written.
- Loggers have a minimum level: `{"level": "info"}` as the last argument of
  `log.stdout`, `log.stderr`, `log.file`, `log.toStream` and `log.custom`
  (and a `level` option for `log.syslog`), plus `logger.setLevel(name)` and
  `logger.level()`. The default stays `debug`. `GEBLANG_LOG_LEVEL` filters
  the logger-less `log.info(...)` shorthand.
- `pathlib.Path` converts to its path text in interpolation and
  `as string`; it previously rendered as `<Path>`.
- A built-in method named without a call is a value bound to its receiver:
  `let find = xs.indexOf;` then `find(2)`, for strings, numbers, lists,
  dicts, sets and bytes, with named arguments and the receiver's later
  changes visible. It was previously an error, worded differently on each
  runtime.
- Built-in object kinds can be named as types: `io.IOStream`,
  `io.IOBuffer`, `io.IOCapture`, `json.JsonReader`, `yaml.YamlReader`,
  `xml.XmlReader`, `csv.CsvReader` and `log.Logger` work in annotations,
  parameters, fields, `instanceof` and casts. They previously could only be
  held as `any`.
- Web routing picks the most specific matching route instead of the first
  one registered: a fixed segment beats a `:parameter` at the first segment
  where routes differ, so `/users/me` is no longer shadowed by an earlier
  `/users/:id`. A path served only for other methods answers `405` with an
  `Allow` header instead of `404`.
- Each `@test` method runs on a new instance of its class, so state set by
  one test no longer carries into the next. `setupClass` and
  `teardownClass` run on their own instance; share state they prepare
  through `static` fields.
- `dotenv.apply` and `dotenv.loadAndApply` no longer overwrite environment
  variables that are already set, so real environment variables win over a
  `.env` file. To layer files, load the most specific one first.
- `crypt.jwtVerifyDetailed(token, key, opts)` runs the same checks and
  returns `{valid, payload, reason}`, with a reason code such as `expired`,
  `bad_signature` or `algorithm_not_allowed`, so an application can tell
  why a token was rejected.
- `log.stdout()`, `log.stderr()`, `log.file()`, `log.toStream()`,
  `log.custom()` and `log.syslog()` return a `Logger` object with
  `info`/`warn`/`error`/`debug`/`close` methods; editor completion already
  offered them, but they returned an `int` handle and the calls failed. The
  `log.info(logger, ...)` functions accept the object. Code that declared a
  logger as `int` should declare it as `any`.
- Editor completion no longer offers `Store` methods on `store.new()` or
  `StringBuilder` methods on `strbuilder.new()`, the low-level handles behind
  `store.Store` and `strings.StringBuilder`.
- With PostgreSQL, a list query parameter binds as an array
  (`where id = any(:ids)`, `tags ??| :keys`); elements must all be ints,
  strings, floats, decimals or bools. MySQL and SQLite reject list
  parameters with an error that suggests one placeholder per element.
- `??` in a database query sends a literal `?`, so PostgreSQL's JSONB
  operators can be written as `??`, `??|` and `??&` alongside placeholders.
- A `decimal` in template data reaches the template as its printed text. It
  previously arrived as a JSON number type, which printed the same but made
  `printf` produce `%!f(json.Number=...)` and numeric comparisons fail with a
  type error; format or compare decimals in Geblang before rendering.
- `list.lastIndexOf(value)` returns the last index of `value`, or `-1`. Editor
  completion offered it before it existed.
- Editor completion offers `string.codePointAt` under its real name; it
  offered a misspelled `codepointAt`.
- A cancelled task stops at its next `await`, which raises the new
  `CancelledError` (a `RuntimeError` subclass) inside it so its `catch`,
  `finally` and `defer` blocks run. Awaiting a cancelled task raises
  `CancelledError` too, where it previously raised a plain `RuntimeError`.
  Previously cancellation only marked the task finished and its body ran on.
- `async.all` fails as soon as any task fails and cancels the others; it
  previously waited for the tasks in list order, so a slow task before the
  failing one ran to completion. A scope now does the same, and also
  catches errors that are not `RuntimeError`s (such as `ValueError`) from its
  body and tasks, which previously escaped without cancelling or awaiting
  the other tasks.
- `geblang check`, `run`, `test` and `build` reject a call to a built-in
  module function whose argument type cannot match the parameter, such as
  `io.readText(5)` or `math.sqrt("x")`, on both runtimes. Arguments typed
  `any` are still checked when the program runs.
- `async.net.writeTo(conn, data, address)` sends the datagram. It previously
  passed the data as the address, so every call failed.
- `math.sum`, `math.mean` and `stats.range` document that they accept sets,
  `collections.reverse` strings, `net.joinHostPort` a string port, and
  `net.write` and `net.writeTo` string data, as they always did; editor
  signatures show these types.
- `io.stdoutWrite` requires a string on the VM, as on the evaluator and as
  `io.stderrWrite` already did; the VM previously wrote the value's text form.
- `assertThrows` and `assertThrowsOf` match their substring against the
  thrown error's `Class: message` text on the VM, as on the evaluator; the VM
  also matched stack frame names, so `assertThrows(f, "closure")` could pass.
  A failed assertion reports that text without a stack trace on both
  backends.
- `geblang check` checks the expressions inside an assignment target, so
  `Point(1).x = 2` reports the constructor-arity error instead of failing only
  at run time.
- A subclass of an `@immutable` class is now frozen too, once its own
  constructor returns, including when the parent is declared in another
  module. Previously only instances of the decorated class itself were frozen.
- Every built-in module function can be used as a value, not only pure ones:
  `let open = db.open;`, `sys.onSignal`, `io.println`, `collections.groupBy`.
  Built-in class exports are values on the VM too (`http.Response`), and
  `from http import Request` imports the class rather than a function on the
  VM. Calling a built-in function value accepts named arguments and runs a
  callback on the calling runtime, exactly like a direct call.
  `reflect.function("db.open")` and the like resolve every built-in function,
  not only pure ones.
- Editor completion after `module.` offers a project module's exported
  members, including exported names that start with `_`. It previously
  offered private functions and constants that `geblang check` rejects and
  hid exported names starting with `_`.
- `datetime.sleep(ms)` runs on the VM. A program calling it previously fell
  back to the evaluator, and `geblang test` reported a VM gap.
- `instanceof` understands the `T[]` list syntax. `[1] instanceof int[]` was
  always false, including for variables declared `int[]`, and
  `x instanceof SomeClass[]` tested the list as a single `SomeClass`.
- A type parameter bound to `T[]` matches lists on both backends:
  `isType<int[]>([1, 2])` is true. The evaluator previously returned false
  where the VM returned true.
- Type parameters inside a composite `instanceof` target are substituted on
  the VM, so `value instanceof list<T>`, `T[]`, `T | string` and
  `dict<string, T>` match the bound type. They previously never matched.
- A `[]` suffix keeps its element's type arguments: `Box<int>[]` and
  `list<int>[]` mean `list<Box<int>>` and `list<list<int>>` in parameters,
  returns, fields, locals, casts and `instanceof`. They were previously read
  as `list<int>`, and `geblang check` rejected valid `Box<int>[]` values.
- A `[]` suffix on an alias or type parameter whose target is a list,
  nullable or union type wraps that type instead of merging into it.
  With `type Ints = int[];`, `Ints[]` now means `list<int[]>` rather than
  `int[]`, and `MaybeInt[]` for `type MaybeInt = ?int;` accepts null
  elements. This applies to every place a type is written, including aliases
  imported from another module.
- On the VM, `instanceof` with a module-qualified or generic class as a
  collection element, such as `list<shapes.Circle>` or
  `dict<string, Box<int>>`, matches the elements as the evaluator does. It
  was previously always false.
- A failed cast to `T[]` reports the target as `list<T>` on both backends.
- Older bytecode caches are rebuilt.

## 1.47.0

### Added

- `geblang check` honours an `@allowUnusedImports` tag in a file's leading doc
  block: unused-import warnings are not reported for that file, for imports
  needed only to load a module. Other checks still run, and editors show the
  same result.
- An exported type alias whose target is a class, interface or enum can be
  used as that type: `facade.Widget(...)` constructs the aliased class, static
  methods and enum variants are reached through it, and `from facade import
  Widget` binds the type. Aliases of other types stay type-only.

### Changed

- Typed lists, sets and dicts retain their concrete backing types across
  covariant references and `any` aliases. Writes must satisfy that backing
  type, including nested collection writes. Compatible concrete typed
  boundaries reuse validated metadata instead of rescanning all elements;
  explicitly dynamic `any` collections remain mixed-type and still scan at
  dynamic-to-specific boundaries. A rejected call does not leave earlier
  arguments newly constrained. Older bytecode caches are rebuilt.

- Parameters, typed declarations and writes into typed lists, sets and dicts
  now check a class, interface or enum by the module that declares it, as
  `instanceof` and casts already did. A same-named type from another module
  is rejected, so a `list<b.Named>` no longer accepts an object implementing
  `a.Named`. A facade that re-exports a class as an empty subclass
  (`export class Client extends inner.Client {}`) defines a separate type, and
  objects created as `inner.Client` no longer pass where `Client` is declared;
  re-export it with `export type Client = inner.Client;` instead.
- When a value is rejected because its type only shares a name with the
  expected one, the `TypeError` names both modules: `label expects
  shipping.Address for parameter 'to', got billing.Address`.

### Fixed

- Const lambda parameters on the VM use the same shallow-copy/freeze rules as
  named functions. Mutating such a parameter previously succeeded on the VM
  while the evaluator rejected it.

- Generic argument errors name the bound expected type, such as `int` or
  `list<int>`, on both runtimes. Nested collection details identify the actual
  offending element. A single generic-method mismatch reports `TypeError`
  consistently instead of a VM-only overload error.

- `==`, `!=`, `assertEquals`, `contains` and `indexOf` no longer crash the
  process on values that contain themselves, such as an object whose field
  points back to it or a list that holds itself. The same object is equal to
  itself, cyclic values with the same shape are equal, and a class's own
  `__eq` is still called.
- A subclass of a class imported from another module is accepted where its
  parent type is expected: by a parameter typed with the qualified parent
  name (`func take(shapes.Node n)`) and by a field the parent class declares.
  Both were rejected as type errors before the program ran.
- `web.http.Request.form()` and `formValue()` now return the text fields of
  a `multipart/form-data` body. They returned nothing, so `verifyCsrf`
  rejected every upload form that sent its token as a `_csrf` field.
- Certificates from `crypt.generateSelfSignedCert` and
  `crypt.signCertificate` are valid from five minutes before issuance. They
  started at the instant of issue, so a verifier with a slightly slower clock
  rejected them as expired. A new `notBefore` option sets the start time.
- An enum implementing an interface imported from another module now matches
  that interface in parameters, typed collections and `instanceof`; it was
  rejected on the default runtime and, under `--disable-vm`, matched any
  same-named interface.
- An enum is accepted where a parent of an interface it implements is
  expected.
- `geblang check` types `Color.Red` as `Color`, so assigning or passing an
  enum variant where another type is expected is reported before the program
  runs.

Older releases (1.40.0 through 1.46.0) are archived: see the
[release notes archive](https://github.com/dwgebler/geblang/blob/main/docs/user/18-release-notes-archive.md).
