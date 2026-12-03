# Release Notes Archive

Release notes for versions 1.44.0 through 1.47.1, kept for history. Earlier
versions are in the repository's git history. These are not part of the
published documentation site. For current
releases see the [release notes](18-release-notes.md).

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
