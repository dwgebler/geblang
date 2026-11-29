# Release Notes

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

Older releases (1.20.0 through 1.41.4) are archived: see the
[release notes archive](https://github.com/dwgebler/geblang/blob/main/docs/user/18-release-notes-archive.md).
