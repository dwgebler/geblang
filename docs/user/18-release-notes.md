# Release Notes

## 1.56.0

### Added

- `encoding.decodeText` and `encoding.encodeText` convert between strings and
  bytes in a named character set, such as `windows-1252`, `shift_jis` or
  `utf-16le`.
- `html.parse` accepts bytes. It takes the character set from a byte order mark,
  the `contentType` option, a `<meta>` declaration or the bytes themselves, and
  `charset()` on a node names the one used.
- `html.Node` has `kind`, `data`, `childNodes`, `outerHtml`, `matches`, `closest`,
  `nextSibling`, `previousSibling`, `nextNode` and `previousNode`.
- `Page.goto` in `browser` returns the document's address, status and headers
  after redirects, or `null` when nothing was requested. It returned `null`
  before.

### Changed

- `Response.text()`, and `read()` on a streamed response, decode the body with the
  character set declared in `Content-Type`. They always read UTF-8 before. A
  server that declares the wrong character set now gives wrong text; `bytes()`
  still holds what it sent. Bytes that are invalid in the declared character set
  become U+FFFD.
- `Response.text()` removes a byte order mark from the start of a received body.
- Two `html.Node` values are equal when they are the same node of one parsed
  document, and work as dict keys and set members. No two were equal before, even
  for the same node.

### Fixed

- `url` converts international host names to the form DNS uses, such as
  `xn--b-eha.de`. They came out percent-encoded, in an address nothing could
  resolve. A name that cannot be converted raises `ValueError`.
- `html()` on a `<script>`, `<style>` or other element whose contents are not
  markup returns the contents as written. It escaped `<`, `>`, `&` and quotes in
  them, which broke JSON and code read from a page.

## 1.55.3

### Fixed

- `geblang install` finds an exact version whether or not its tag starts with `v`,
  in `geblang.yaml` and on the command line. `v1.4.0` failed when the package was
  tagged `1.4.0`, and the other way round. `latest` already accepted both.
- `geblang check` reports wrong arguments in calls on an object that a function
  returned, such as `let box = make(); box.size("text");`, when the function always
  constructs its declared class. It reported only unknown methods, and nothing
  at all when a function in the checked file returned an imported class.

## 1.55.2

### Added

- `crypt.jwtSign` takes `typ`, the token type written to the header, for tokens
  such as `at+jwt` and `logout+jwt`. It defaults to `JWT`.

### Fixed

- An `http.Client` or `http.CookieJar` created while serving a request works in
  later requests. Every use after the first request failed with
  `client handle not found`. They now live as long as the program keeps them. See
  [Request-scoped handles](stdlib/14-http-net.md#request-scoped-handles).
- The same for a logger created while serving a request, which failed with
  `unknown logger handle`.
- `CookieJar.clear()` also clears the jar for the clients that use it. They went
  on sending the old cookies.
- Changing a client with `setDefaultHeader` while another task or request used it
  could end the whole program with `concurrent map writes`. All client setters are
  now safe to call at any time.
- `crypt.jwtSign` writes a valid token header for any `kid`. One with control
  characters could give a token that no one can verify.

## 1.55.1

### Added

- `crypt.jwtSign`, `crypt.jwtVerify` and `crypt.jwtVerifyDetailed` support
  `PS256`, `PS384` and `PS512`. An RSA key accepts them by default; list the
  algorithms you want in `allowedAlgs`, or declare `alg` in the JWK, to narrow it.
- `crypt.verifyCertChain` takes `allowCritical`, a list of OIDs of critical
  extensions of the leaf certificate that your program has checked itself. TPM
  attestation certificates need it. See
  [Verifying a certificate chain](stdlib/12-security.md#verifying-a-certificate-chain).
- `crypt.sha384`.

### Changed

- **Breaking:** JWT functions require RSA keys of 2048 to 8192 bits, as
  `crypt.sign` and `crypt.verify` do. With another size `jwtSign` raises
  `ValueError`, `jwtVerify` returns `null` and `jwtVerifyDetailed` gives the new
  reason `weak_key`. Replace shorter keys, for example with
  `crypt.generateRsaKey()`.

### Fixed

- `string.format` formats an `int` of any size. An `int` beyond 64 bits gave wrong
  digits with `%x` and raised an error with `%d`; without the VM (`--disable-vm`),
  many smaller ones did too. `%s` now accepts every `int`.
- `crypt.asn1Decode` raises an error for data nested more than 512 levels deep,
  as the JSON and XML parsers do. Very deep data ended the whole program with a
  stack overflow that `catch` could not stop.
- The JWT verify functions refuse a token with a `crit` header, which the JWT
  standard requires, instead of ignoring it. `jwtVerifyDetailed` gives the new
  reason `unsupported_critical_header`.
- `crypt.jweDecrypt` throws for a token with a `crit` or `zip` header. It ignored
  both, and returned the data of a `zip` token still compressed.
- A JWK with `"alg": "none"` no longer makes the JWT verify functions accept
  unsigned tokens. Only `none` in `allowedAlgs` does.
- The JWT verify functions skip a JWK whose `use` is not `sig`, and one whose
  `alg` does not fit its `kty`.
- When keys of a JWK set share a `kid`, the first one that fits the token's `alg`
  is used, instead of the first one of any type.

## 1.55.0

### Added

- `crypt.sign(alg, privateKey, data, opts)` and
  `crypt.verify(alg, key, data, signature, opts)` sign and check raw data with
  ECDSA, RSA (PKCS#1 v1.5 and PSS) or Ed25519, for WebAuthn, webhooks and signed
  files. The key to verify with is a public key or certificate PEM, or a JWK
  dict. A wrong signature returns `false`; an unusable key or argument raises
  `ValueError`. See
  [Signing and verifying raw data](stdlib/12-security.md#signing-and-verifying-raw-data).
- `geblang resolve --from <file> --entry <file> <module>` prints the file that an
  import in one file loads when the program starts from another. `--explain`
  marks a file found in the importing file's own package as `own package`.
- The bytecode cache is limited to 512 MB. Past that, the entries written longest
  ago are removed, from any `geblang` build. `GEBLANG_CACHE_LIMIT_MB` sets
  another limit, or `off` for none, and `geblang cache stats` prints it.
- `geblang cache clean` also removes the standard library copies that other
  Geblang builds extracted into your cache folder (`stdlib-<version>-<hash>`),
  and prints each one. An older Geblang that is still running could lose its
  standard library files, so stop it first.
- Restricted mode: `--restrict pure` runs a program without files, network,
  processes, environment variables or host details. Denied functions and imports
  throw `PermissionError`. `--grant <group>` gives back `fs`, `stdin`, `net`,
  `process`, `env` or `host-info`. `stdin` covers reading standard input and
  prompts without giving access to files. It works with `geblang run`, `-m`, `repl`, `test`,
  `check` (which reports denied imports and calls) and `build` (which puts it in
  the binary); `serve` and `worker` refuse it. It limits which functions a
  program can call. It is not by itself a safe way to run hostile code. See
  [Restricted mode](17a-security.md#restricted-mode).
- A `restrict:` block with `preset: pure` in `geblang.yaml`, or
  `GEBLANG_RESTRICT=pure`, turns restricted mode on without the flag. Neither
  can turn it off or grant anything.
- `sys.restricted()` returns whether the program runs in restricted mode.
- Resource limits, with or without restricted mode: `--max-time`, `--max-cpu`,
  `--max-memory` and `--max-output` end a program with exit code 120, 121, 122 or
  123 and one line that names the limit. The program cannot catch this.
  `--max-tasks` limits the tasks running at once, and `--max-depth` and
  `--max-value` lower the fixed limits on nested calls and single values. They
  work with `geblang run`, `-m`, `repl`, `test` and `build`, and as `limits:` in
  the `restrict:` block of `geblang.yaml`; the lowest value counts. The memory
  limit is best effort. See
  [Resource limits](17a-security.md#resource-limits).
- `LimitError`, a `RuntimeError`, is thrown by `await` when a task could not start
  because `--max-tasks` was reached.

### Changed

- **Breaking:** constructing a generic class with written type arguments converts and
  checks every value it takes, whether the class is named directly
  (`Reading<float>(n)`) or reached through `parent(...)` in a class that
  `extends Reading<float>`. With `class Reading<T>` and
  `func Reading(T first, T second = 7)`, three things change:
  - `Reading<float>(n)` holds the float `3` where `geblang run` kept the `int` `3`,
    and a `T` of `decimal` likewise. This covers `int` variables, an `any` holding an
    `int`, named and spread arguments and defaults such as `second`. `--disable-vm`
    already did this for the direct form. To keep an `int`, write `Reading<int>`.
  - `parent(n)` into `extends Reading<float>` passes a float, and `T` is `float` in
    the constructor, as are the objects it makes with `T`. `T` used to be `int` with
    `geblang run`. A value that does not fit, such as a string or a `list<int>` for
    `list<T>`, is now the `TypeError` that `Reading<float>(...)` raises. Extend
    `Reading` with the type that you pass.
  - A default that does not fit the written type raises `TypeError`:
    `Reading<string>("a")` ran with `second` holding `7`. Pass that argument, or give
    the class a default that fits every type it is used with.

  Literals passed by position (`Reading<float>(3)`) were converted before, and
  `Reading("a")` without written type arguments does not change.
  `parent(...)` also skips a constructor overload whose `T` cannot take the value,
  as the direct form does, where it used to fail with "ambiguous overload".
- **Breaking:** a program in which one module name stands for two different files
  stops with an error that names both files and the modules importing them.
  Whichever file loaded first used to be used for every import. `geblang check`
  and `geblang build` report it before the program runs, also for an import
  inside a function. Rename one of the modules, or give yours a name of its own
  by importing it with your package's name in front: with `name: app` in
  `geblang.yaml`, `import app.auth.codec;` loads `src/auth/codec.gb`. See
  [One name, one file](07-modules-packages.md#one-name-one-file).
- **Breaking:** an import of a package's own name, written inside that package, finds
  the package's own module first. A file of the same name in the application used
  to be loaded instead, so an application could replace a dependency's module by
  accident or on purpose. If you relied on that, change the dependency itself,
  for example by pointing `dependencies` at a modified copy with `path`.
- **Breaking:** an import inside a function searches the folder of the file it is
  written in first, as an import at the top of that file does. It used to search
  only from the program's entry file, so it could fail, or load another file,
  where `geblang check` and `geblang build` found the right one. If such an
  import now loads a different file, import the one you want by its full name.
- **Breaking:** an import written in a package fetched into `vendor/` cannot load a
  file from the package's folder through a link that leads outside it, whether it
  names the module `auth.secret` or just `secret`, and whether the file or a
  folder is the link. Replace the link with the file or folder. Links that stay
  inside the package, `path` dependencies and workspace members are not affected.
- **Breaking:** `geblang worker` refuses the restricted mode and limit options
  (`--restrict`, `--grant`, `--max-time`, `--max-cpu`, `--max-memory`,
  `--max-output`, `--max-tasks`, `--max-depth` and `--max-value`), which it does
  not support. It used to pass them to the program. If your worker has an option
  of one of these names, write it after `--`:
  `geblang worker --entry app.worker -- --max-time 3600`. Everything after the
  first `--` goes to the program, and the `--` itself no longer does.
- In the default runtime, calls that name arguments, spread a list or dict, write
  type arguments or choose between overloads take less time than in 1.54.0, most of
  them about half. Each call in the program remembers which overload the kinds of
  arguments it has met choose, for as long as the program runs. Other calls take
  about the same time as before, with these exceptions, which take 5 to 15%
  longer: `parent` calls with written type arguments, a new lambda passed to an
  imported function, and a list literal passed to a method inherited from an
  imported generic class.
- In the default runtime, assigning a module variable takes 15 to 35 nanoseconds
  longer once a program has started a task. While tasks or a server run, so does
  assigning a captured local variable that does not hold an `int`, by about 18
  nanoseconds. Isolated servers whose requests share a list, dict or object, for
  example through a channel, handle about 7% fewer requests per second when the
  handlers mostly work on collections.
- **Breaking:** in the default runtime, once a program has started a task or a server
  with `shareHandler: true`, each module variable is one variable shared by the
  program, its tasks and the shared callbacks. An assignment is seen at once
  everywhere, the latest one wins, and what a task assigned counts even if it is
  cancelled or never finishes. Each task and shared handler used to work on a
  copy that was written back when it finished. `--disable-vm` already behaved like
  this. If a task needs a value that others cannot change, pass it as an argument
  or copy it to a local variable inside the task. `n = n + 1` in two tasks at once
  can lose an update, so count with `async.atomic`. Isolated requests keep their
  own copies, which the tasks they start share. See
  [Sharing mutable state safely](09-async-generators.md#sharing-mutable-state-safely).

### Fixed

- A program no longer crashes when a task and other code use the same captured
  local variable while its value changes type. The whole process could end with
  `unexpected fault address`, which `catch` cannot stop.
- A task can use a module variable that is declared after the task started. In
  the default runtime it failed as undeclared.
- Overlapping calls from tasks into one imported module see each other's
  assignments to its variables. In the default runtime the call that finished
  last could undo the other's.
- A `watch.start` callback that runs while the program changes the same list, dict
  or object no longer races with it.
- Isolated requests that hold the same list, dict, set or object can change it at
  the same time. They reach one through a channel, the result of a task, a
  generator or a `log.custom` handler, and so can the program beside them. The
  process could end with `concurrent map writes`, or a read could return a wrong
  value. This covers `http.serve`, `http.listen`, `web` routes, streams,
  WebSockets and `net.serve`. From the first time such a value is passed, each
  list, dict and object operation in a program with an isolated server or a
  signal handler takes a lock, as it does while tasks run.
- A `sys.onSignal` handler that runs while the program changes a list, dict or set
  no longer ends the process in the default runtime.
- A request spec can change while `http.fetchAll`, `http.fetchStream` and the
  client's batch methods are still sending it.
- A loop over a set visits the elements present when it started, also when a task
  changes the set. It could yield `null`, or fail with an internal error. The
  same holds for the set methods `map`, `filter`, `any` and `all`, also when their
  own callback changes the set.
- Converting a dict to a string, `yaml`, `toml` or `csv`, comparing it in a test
  assertion, or spreading it into a call no longer fails when a task removes a
  key meanwhile.
- A list or dict method such as `mapValues` whose callback starts a task that
  changes the same collection no longer ends the process.
- The list methods `zipWith`, `binarySearch`, `lowerBound`, `upperBound`,
  `differenceBy`, `intersectionBy`, `difference`, `intersection`, `unique`,
  `uniqueBy`, `frequencies`, `mode`, `groupBy`, `partition`, `takeWhile`,
  `dropWhile`, `findLast` and `topBy` use the elements present when the call
  started, also when a callback, `__lt`, `__gt` or `__eq` changes the list. They
  could end the program with an internal error. The same holds for these
  functions in `collections`.
- `filter` and `sortBy` no longer end the program when their callback removes
  elements from the same list. A `sortBy` callback should still not change the list
  it sorts: the sorted elements are written over it.
- `io.readLines(handle, maxBytes)` applies the limit to standard input. It was
  ignored there, and is now an `IOError` past it, as for `io.readAll`.
- `geblang build` bundles the same files a run loads when two folders hold a
  module of the same short name. It could bundle a different one.
- The editor finds a module beside the open file before one of the same name in
  a workspace folder, as the runtimes do, and the debugger searches the script's
  folder first.
- A class reached through a type alias, such as `facade.Request`, is checked
  against the class it names. When another imported module, or the file itself,
  had a class, interface or enum of the same name, valid calls and field reads
  could be refused by `geblang check` and before a run. Mistakes in calls on such
  a class are now reported even when the file does not import its module.
- `geblang check`, and the checks before a run, compare constructor calls through
  an exported type alias with the constructors of its class, as they do for the
  class itself. `facade.Request("x", 4)` used to fail only when it ran.
- With `--disable-vm`, an overloaded call that expects an `iterable`, a
  `callable`, a `float` or a `decimal` accepts an overload that returns a
  collection or iterator class, an object with `__invoke`, or an `int`. It failed
  with "no matching overload". An overload that returns `any`, or declares no
  return type, now answers a typed call when no other overload fits.
- Methods that differ only by return type are chosen by the type the call
  expects, as functions are: `User u = repo.load(1);` and
  `Order o = repo.load(1);` run different overloads. This covers instance,
  static, inherited, imported, interface-typed, enum and `__invoke` calls, method
  values, and named and spread arguments. The default runtime raised "ambiguous
  overload" and `--disable-vm` always ran the first one. A class can also
  implement an interface that declares such overloads, and a subclass can
  override each of them. See
  [Overloads that differ by return type](06-classes-interfaces.md#overloads-that-differ-by-return-type).
- **Breaking**, with `--disable-vm` only: a method call that fits several overloads
  differing only by return type, in a place that expects no type or a type that
  none of them returns, raises "ambiguous overload", as the default runtime does.
  It ran the first overload, and so did the default runtime up to 1.54.0 when the
  program held a `parent` call of that kind, or a static one with named
  arguments. Assign the result to a typed variable. When a type is expected and
  the first overload would also fit it, the one that returns exactly that type
  now runs instead.
- **Breaking**, with `--disable-vm` only: an enum method called with named or spread
  arguments, and a hook or operator method such as `__call`, `__index` or `__add`,
  raises "ambiguous overload" when several overloads fit the arguments equally
  well. It ran the first one, where the default runtime raises. Remove one of the
  overloads, or for an enum method or `__call` assign the result to a typed
  variable. An `__index`, `__setIndex` or `__contains` error no longer begins with
  "uncaught RuntimeError:" in the default runtime.
- **Breaking:** with `k(int): A`, `k(int): B` and `k(float): B`, `B b = m.k(1)` runs
  `k(int): B`. The default runtime ran `k(float)`, because the other two tied.
  Pass `1.0f` to run that one.
- **Breaking:** a call with named arguments, or with a dict spread into them, on a
  class whose parent is imported runs the subclass's own overload when that class
  declares several with the same parameters and one returns the expected type. The
  default runtime ran a parent overload that also accepts the arguments. A parent
  overload taking an `int` as it is still comes before one that would widen it.
- **Breaking:** with `k(int): Sub` and `k(float): Base`, `Base b = k(v)` runs `k(int)`
  for an `int`, because that overload takes the argument as it is. It ran
  `k(float)` with `--disable-vm`, and in the default runtime when `v` was passed by
  name or `Sub` came from another module. Pass a `float` to run that one.
- **Breaking:** an argument whose type is a class from another module fits an overload
  for its parent class or interface as well as one for `any` or for the class
  itself, so with `f(shapes.Shape)` and `f(any)`, calling `f` with a
  `shapes.Circle` raises "ambiguous overload". That is the rule for classes of
  one file, and `--disable-vm` already followed it here. The default runtime ran
  the overload it could match without reading the other module. A cast does not
  help: drop the `any` overload, or give one of the two another name. See
  [Function overloading](05-functions-callables.md#function-overloading).
- An integer literal that several overloads take equally well, such as `k(int)`
  and `k(any)`, runs an overload taking a `float` or a `decimal` when there is one.
  This now also covers calls with named arguments, constructors with
  `--disable-vm`, and overloads that are split between a class and its imported
  parent. These calls raised "ambiguous overload" on one runtime or both. A
  variable of type `int` is still ambiguous.
- **Breaking**, in the default runtime: an overload of the class itself that takes an
  `int` argument by converting it runs before one of an imported parent, also when
  the call holds an integer literal. With `k(float, any)` in a class and
  `k(float, float)` in its imported parent, `o.k(n, 1)` ran the parent's overload
  while `o.k(n, n)`, a class of one file and `--disable-vm` ran the class's own.
  If you need the parent's version there, give one of the two another name.
- **Breaking**, in the default runtime: a constructor called with named arguments is
  the one that has those names. With `Span(float length, int start)` and
  `Span(int end, int length)`, `Span(length: n, start: n)` ran the second one for an
  `int`, with the values in the wrong parameters, or raised "ambiguous overload"
  for other pairs. This covers imported classes, a class held in a variable,
  `parent(length: n, start: n)` and dict spreads. If a program relied on the other
  constructor, name its parameters.
- **Breaking**, in the default runtime: the same holds for methods, static methods and
  `parent` calls. With `cut(float length, int start)` and
  `cut(int end, int length)`, `o.cut(length: n, start: n)` could run the second one
  for an `int`, with the values in the wrong parameters, or raise "ambiguous
  overload" or "no matching overload". This also covers `any` and `?.` receivers,
  interface and enum methods, method and static method values, objects with
  `__invoke`, async, generator and decorated methods, written type arguments, names
  mixed with positions, defaults, variadics and dict spreads. A dict key that no
  parameter takes is ignored there too. If a program relied on the other overload,
  name its parameters.
- **Breaking:** `parent.method(...args)` expands the list or dict, as `parent(...args)`
  and every other call do. The default runtime passed the whole list as one
  argument, so an override such as `func log(any... xs) { parent.log(...xs); }`
  logged one list, and both runtimes refused the call before it ran when the
  parent's parameters had types. To pass the list itself, drop the `...`.
- **Breaking**, in the default runtime: such a call chooses its overload as the same call
  without the spread does. With `m(T x, int b)` and `m(any x, any b)` in `Box<T>`, and
  a class that extends `Box<Round>`, `parent.m(shape, ...[1])` raises "ambiguous
  overload", as `parent.m(shape, 1)` and `--disable-vm` already did. It ran the `any`
  overload. Give one of the two overloads another name.
- A dict spread reaches a static method that a class inherits from an imported
  parent: `Child.make(...{"width": 2})`. The default runtime raised "cannot use
  named arguments with spread".
- `parent.method()` finds a default method that the parent class takes from an
  interface of another module, with positional, named and spread arguments. It was
  refused as "unknown parent method" before the program ran, or failed with that
  error in the default runtime when a class above was imported too.
- **Breaking**, in the default runtime: a dict spread ignores the keys that no
  parameter takes for overloaded methods, enum methods, static methods, `parent`
  calls and constructors too, also when some overloads come from an imported
  parent, as it does for a single function and with `--disable-vm`. Such calls
  mostly failed with "no matching overload". Some lost a key that a parameter does
  take, so that `size(...{"width": 2, "height": 3, "extra": 1})` left `height` at
  its default, or ran an overload that uses fewer of the keys; they now run the
  overload that uses the most. A `parent` call to a single method raises a
  `TypeError` when a spread value has the wrong type. To keep an old result, take
  the key out of the dict.
- "no matching overload" and "ambiguous overload" for a `parent.method()` call name
  the parent class in the default runtime, as they do with `--disable-vm`, and no
  longer begin with "uncaught RuntimeError:" when the parent is imported.
- A call to an overloaded function or method with written type arguments, such as
  `label<int>(1, v)`, chooses the overload by the value of `v` when `v` is an
  `any`, also when the function, method or static method is imported or called
  through a variable. The default runtime could commit to an overload that refused
  the value, or raise "no matching overload" where one of them took the arguments,
  and handed other such programs to the slower evaluator. When the chosen overload
  refuses an argument because of the written type, the error is a `TypeError` that
  names the parameter.
- **Breaking**, in the default runtime: written type arguments apply to spread
  arguments and to `parent` calls: `label<string>(...[1, 2])` and
  `parent.label<string>(1)` raise "expects string for parameter 'a', got int", as
  they do with `--disable-vm`. They were ignored, and `${T}` printed the type of
  the value. Correct the type argument, or leave it out.
- **Breaking**, in the default runtime: a written `float` or `decimal` converts an `int`
  in every call to a method, static method or function value, as with
  `--disable-vm`: `Meter.scale<float>(n)` passes a `float`. Such calls raised
  "no matching overload", or kept the `int` when the argument was spread or the
  member came from a parent or an imported class. To keep the `int`, write
  `Meter.scale<int>(n)`.
- **Breaking**, in the default runtime: for methods, static methods and function
  values too, the values choose the overload before the written type arguments do,
  which only settle a tie. With `k<T>(T)` and `k<T>(float)`, `o.k<string>(n)`
  raises that `TypeError` for an `int`, as a function call and `--disable-vm` do.
  It ran `k<T>(float)`, which would widen the `int`. Pass a `float` to run that
  one, or correct the type argument.
- `crypt.jwtVerify` and `crypt.jwtVerifyDetailed` refuse a JWK whose RSA exponent
  is out of range, as `crypt.verify` does. An exponent over 64 bits used to be cut
  to its low 64 bits. Every RSA key size that worked still does.
- `geblang check` and the editor report an import inside a function, method or
  block that names a module that cannot be found, in the checked file and in the
  modules it imports. Only `geblang build`, or running that code, found it
  before. For a module that may be missing, import it in a `try` with a `catch`,
  which is not reported.
- **Breaking**, in the default runtime: a variable declared `list`, `dict` or `set`
  without element types refuses a value of another kind that arrives through `any`:
  `list rows = value;` with `any value = 5;` raises "TypeError: type error: cannot
  assign int to list", as `list<int>` and `--disable-vm` already did. It kept the
  value. This covers assignments, `?list`, unions, aliases, and loop, module and
  captured variables. Convert the value first, or declare the variable `any`.
- **Breaking**, with `--disable-vm` only: `any[]` refuses a value that is not a list, as
  a variable, field, parameter and return type, as `list<any>` and the default
  runtime already did.
- **Breaking**, in the default runtime: with `k(float)` and `k(int, int = 2)`,
  `o.k(1)` on a variable of the class type runs `k(int, int = 2)`, as `o.k(n)`, a
  function call and `--disable-vm` do. It ran `k(float)`. An overload taking
  `int ...` is chosen in the same way, and a call that several overloads fit
  equally well, such as `k(decimal)` and `k(float, int = 2)`, raises "ambiguous
  overload". Write `o.k(1.0f)` for the float overload.
- **Breaking**, in the default runtime: a call with named arguments chooses between a
  class's overloads and those of its imported parent as a positional call does. With
  `k(float)` in the class and `k(int)` in the parent, `o.k(a: n)` runs `k(int)` for
  an `int`; it ran `k(float)`. When several of the class's own overloads fit
  equally well, the call raises "ambiguous overload", or converts an integer
  literal as described above, and no longer runs one of the parent's. A static or
  `parent` call with an integer literal follows the same rule, with and without
  names. Pass a `float` to run the float overload.
- **Breaking** with `--disable-vm`: a static or `parent` call with an integer
  literal runs the `float` or `decimal` overload when no overload that takes the
  literal as an `int` returns a type that fits. With `make(int): Shape` and
  `make(float): Circle`, `Circle c = Maker.make(1);` failed after running the `int`
  overload. The default runtime and plain functions already worked this way. Assign
  the literal to an `int` variable first to run the `int` overload. The
  overloads of an imported parent count too, on both runtimes: one of them can now
  be the overload that fits.
- The same rule covers a class held in a variable (`Kind.make(1)`), and a literal in
  a written-out spread (`Maker.make(...[1])`, `Maker.make(...{"size": 1})`) of a
  static or `parent` call. These raised a `TypeError` for the result of the `int`
  overload.
- **Breaking:** a call through a stored function or method, an imported function or an
  object with `__invoke`, and a call with a spread, choose between overloads by the
  expected type as a direct call to a function does, on both runtimes and for
  variables as well as literals. With `make(int): string` and `make(float): decimal`,
  `decimal d = f(n);` failed after running the `int` overload when `f` holds `make`;
  it now runs the `float` one. This also changes a program that worked: when the
  `int` overload is declared to return `Shape` and the call expects a `Circle`, the
  `float` overload that returns `Circle` runs, even if the `Shape` happened to be a
  `Circle`. To keep the `int` overload, declare its return type as `Circle`, or
  store the result as a `Shape` and cast it: `Shape s = f(n); Circle c = s as Circle;`.
- An overloaded call written as an argument beside a spread gets the type of its
  parameter, as it does without the spread. `take(make(1), ...rest)` failed with
  "ambiguous overload" or a `TypeError` when only one `make` returns what `take`
  expects; that one now runs. This covers functions, constructors, static methods and
  `parent` calls of the same file, and named arguments after a spread on both runtimes.
  - **Breaking:** one kind of program ran before and gives another result. With
    `class R extends Box<Round>`, where `Box<T>` takes a `T`, `parent(size(1), ...rest)`
    ran `size(int): Shape` and passed the `Shape` unchecked. It now runs
    `size(float): Round`. To run the `int` overload, declare it to return `Round`.
    Storing the `Shape` in a variable first does not help: the constructor now
    refuses a `Shape`.
- **Breaking:** an overload that takes the arguments as they are runs before one that
  converts an `int` to `float` or `decimal`, in every kind of call, as long as its
  return type may be the expected one: `any`, a subclass, a nullable type, or `int`
  where a `float` or `decimal` is expected. With `half(int): int` and
  `half(float): float`, `float x = half(n);` was refused as ambiguous and now runs
  `half(int)`. Three groups of programs give another result with `geblang run`:
  - Calls to such a function of the same file with an `any` that holds an `int`,
    `half(v)`, or with named arguments, `half(id: n)` and `half(id: 1)`. They ran
    `half(float)`.
  - Files in which `geblang run --vm-strict` of 1.54 reports an error, such as
    "ambiguous overload", because `geblang run` then used the evaluator for the whole
    file. In these, calls to such functions through a variable, an import or a spread
    ran `half(float)` too, also where the `int` overload returns `any`.
  - The group in the next note.

  With `--disable-vm`, all calls to functions, imported functions and stored
  functions change. To run the `float` overload, pass a float: `half(n as float)`.
- **Breaking:** the same holds when the `int` overload returns a subclass that is
  imported. With `from lib import Shape, Circle;`, `make(int): Circle` and
  `make(float): Shape`, `Shape s = make(n);` runs `make(int)`, as it did for classes
  of the same file; it ran `make(float)`. A static or `parent` call with an integer
  literal, `Maker.make(1)`, changes in the same way. Pass a float to run the other
  overload.
- **Breaking**, in the default runtime: a static call with named arguments never leaves
  out a name that was written. With `size(float a, int b = 2)` and
  `size(float a, float c = 1.0f)`, `Box.size(c: n, a: n)` raised "ambiguous
  overload", and it could run an inherited overload that takes `int ...` and has no
  `c`. It runs the overload that has the names. If a program relied on the other
  one, name its parameters.
- `Maker.make(-1)` and `Maker.make(ok ? 1 : 2)` choose an overload as
  `Maker.make(1)` does. With a further overload for another type, such as
  `make(string)`, they could run one whose return type does not fit.
- A function whose parameter type is a type alias can be called above its
  declaration, and can have `@memoize`. With `type Item = int;`, a call such as
  `square(3)` was refused with "square expects Item for parameter 'n', got int",
  or for `@memoize` with the name `__memo_impl_square`.
- An exported alias of a built-in error class, such as `export type Fault =
  RuntimeError;`, can be constructed, extended and used as a value, through the
  module or a from-import. It passed `geblang check` but failed with "module ... has
  no export Fault" when run. The same holds for an alias of a native type that a
  function builds, such as `datetime.Instant`, `url.URL` or `random.Generator`.
- With `--disable-vm`, a class can extend an alias of a built-in error class.
- **Breaking:** a type parameter that shares its name with a type alias is now
  the type parameter inside its function, class, interface or method, on both
  runtimes and in `geblang check`. It was taken for the alias, so with
  `type Item = int;`, `func wrap<Item>(Item v)` refused a string. A program that
  relied on the alias there changes: with `type Item = float;`, `wrap(1)` passes
  the int `1`, not `1.0`. Rename the type parameter to use the alias inside the
  generic code.
- **Breaking:** the same holds for a type parameter that shares its name with a
  class, interface or enum, declared in the file or imported:

  ```gb
  class Item { static func create(): string { return "the class"; } }
  class Order { static func create(): string { return "an order"; } }
  class Repo<Item> { func make(): string { return Item.create(); } }

  io.println(Repo<Order>().make());    # was "the class", now "an order"
  ```

  This covers `Item(...)`, `Item.create()`, `"${Item}"`, `Item.type`, `instanceof`,
  `match` cases and types such as `list<Item>`. `v instanceof list<Item>` could give
  the wrong answer before, and `list<Item>` in an imported module refused correct
  values with a `TypeError`. Using `Item` as a value raises an error when nothing is
  bound to it or when it is bound to a type such as `int`. If you meant the class,
  rename the type parameter: `class Repo<T>`.
  In the arguments of a decorator, such as `@Meta(Item)` on a method of
  `Repo<Item>`, the name still means the class.
  For the same reason a generic interface method `func put<Item>(Item v)` is not
  implemented by `func put(Item v)`, which takes only the class.
- **Breaking:** each class of a hierarchy sees its own type parameters. When a
  subclass used a name of its parent for another type, the parent's code took the
  subclass's meaning:

  ```gb
  class Box<T> { func put(T v): string { return "ok"; } }
  class ListBox<T> extends Box<list<T>> { }

  ListBox<int>().put([2]);    # was "Box.put expects int for parameter 'v', got list<int>"
  ```

  In `Box`, `T` is now `list<int>`, and in `ListBox` it is `int`. This covers
  parameters, returns, variables, `instanceof`, `match`, casts, `"${T}"` and `T()` in
  methods, constructors, field defaults and lambdas. A subclass's parameter no longer
  hides a class, interface, enum or alias that the parent uses by that name either.
  Programs whose classes use different names, or one name for the same type, behave
  as before. Otherwise, check code that relied on the old result. In the example,
  `put(v)` with an `any v` that holds `2` ran and now needs a list, and `"${T}"` in
  `Box` gave `int` and now raises a `TypeError`, as for any parameter bound to a list.
- When the arguments leave a choice, the overload that returns exactly the expected
  type runs, `?` included, for functions as for methods and in `geblang check`. With
  `find(int): User` and `find(int): Admin`, where `Admin` extends `User`,
  `User u = find(1);` was refused as ambiguous for a function. With `?User` and
  `User`, or `?int` and `int`, every form of call was ambiguous. The same goes for
  collections and generic classes, such as `list<User>` and `list<Admin>`, for the
  result of an `async` overload and for functions declared inside a function.

## 1.54.1

### Security

- `crypt.jwtVerify` and `crypt.jwtVerifyDetailed` refuse Ed25519 public keys
  for which anyone can write a valid signature (the curve's small-order
  points), in JWK and PEM form. The token fails with `bad_signature`, as for a
  key that is not on the curve. A program was exposed only if it trusted such
  a key.

### Fixed

- Channels keep their messages in order when an unrelated task is cancelled.
  A cancellation anywhere in the program could make a waiting receiver get a
  later message before an earlier one, or `null` from a closed channel that
  still held messages.
- A `send` that is waiting when its channel is closed no longer hangs, and no
  longer fails after its message was delivered.
- `trySend`, `tryRecv` and a `select` with a default no longer miss a task that
  is already waiting on the other side.
- A `select` no longer loses a message it was handed when one of its other
  channels is closed at the same moment.
- A value of an imported class is accepted where its imported parent class or
  interface is expected: function, method, static method and constructor
  arguments, defaults, overloads, return values and typed variables. Such
  calls failed with `expects m.Base for parameter 'x', got m.Child` or
  `no matching overload`. This covers parents in a third module, aliases, and
  imported enums and error classes.
- In one file, a value typed as an enum, a child interface or a built-in error
  is accepted where its interface, parent interface or `Error` is expected.
- An imported type whose name is a built-in type in other capitals (`Range`,
  `List`, `Decimal`) works like any other class after
  `from lib import Range;`. Its subclasses were refused, and on the VM a
  `Decimal` variable took an integer.
- On the VM, a type parameter with the name of a class, interface, enum or
  built-in error (`func hold<Item>(Item u)` beside `class Item`) is checked by
  the actual value. A typed variable took any object, a method call could run
  the other class's method, and `instanceof` could give the wrong answer. If
  the name was imported, a `list<Item>` refused every element.
- On the VM, storing an object in a variable of an unrelated imported type or
  `iterable` is a `TypeError`, as on the evaluator. The object was accepted
  when its class had an imported parent or, for `iterable`, was imported.
- An overload that returns a subclass of the expected type is found on both
  runtimes.
- On the VM, a call with `any` arguments picks the overload by the actual
  values, also with named and default arguments, for functions, static methods,
  constructors and parent calls, and with spread arguments for functions and
  constructors. It could settle on an overload that refused the value, or stop
  with `ambiguous overload`.
- A class or enum can implement a generic interface with the types it gives in its
  clause: `class Ints implements Holds<int>` with `func put(int v)` for the
  interface's `func put(T v)`, or `class Lists<K> implements Holds<list<K>>` with
  `func put(list<K> v)`. It was refused with `missing compatible method` unless both
  wrote the same name.
- On the VM, a type alias in an `extends` or `implements` clause, such as
  `extends Box<Num>` with `type Num = int;`, stands for its type. Methods and
  fields of the parent refused every value (`expects Num for parameter 'v', got
  int`), and `instanceof Box<int>` was false.

## 1.54.0

### Added

- `geblang serve app.gb` runs a file that exports `handle(http.Request): http.Response`
  as a production web server: concurrent requests, HTTPS from certificate
  files, a self-signed certificate or automatic ACME certificates,
  HTTP-to-HTTPS redirects, request and connection limits, and an optional
  `serverOptions()` export for `http.listen` options. On Ctrl+C or SIGTERM it
  stops every listener at once, lets running requests finish for up to five
  seconds, closes the rest (WebSockets included) and calls the entry's
  `shutdown()` once every handler has returned.
- `geblang serve <folder>` serves a folder of pages like a PHP document root:
  each `.gb` file is a page, other files are sent as they are, a folder
  redirects to its trailing-slash path, and `_404.gb` / `_error.gb` answer
  unknown paths and errors. Paths starting with `_` or `.`, page sources and
  project manifests (`geblang.yaml`, `geblang.yml`, `geblang.json`,
  `geblang.lock`) are never served. Symbolic links, and junctions on
  Windows, are followed only while they stay inside the folder, and a path
  through a link cycle answers 404.
- `geblang serve --dev` reloads when a source file or an embedded file
  changes. It checks the change first, including calls into changed
  modules and embedded files that do not exist yet, and keeps the running
  version serving until the error is fixed. Each reload gets the launch
  flags and the current `geblang.yaml` permissions.
- `geblang build --serve` builds an entry file or a folder of pages into a
  standalone server binary that takes the same flags, except `--dev`. A
  folder build bundles linked folders inside it and keeps folders so they
  still redirect.
- `geblang serve` and `geblang build --serve` apply the `permissions` block
  of a trusted `geblang.yaml`, as `geblang run` and `geblang build` do.
- `web.headerPolicy(app, policy)` sets response headers that `web.handle`
  adds after all middleware, to every response that lacks them: a default
  set plus path-prefix and route entries merged over it (`null` removes a
  header), headers sent only on https requests, a `{nonce}` placeholder that
  becomes a fresh per-request nonce exposed as the request's `_cspNonce`, and
  a per-request `_headerPolicy: false` switch for `before` middleware.
- `web.handle(app, request)` and `router.handle(router, request)` accept an
  `http.Request` and then return an `http.Response`, so a server handler can be
  typed with both. A request `dict` still returns a `dict`. Subclasses of
  `http.Request` are accepted, and `geblang check` reports an object of an
  unrelated class. When the argument is a union, the result covers each member.
  This is a behaviour change: a program that passes an
  `http.Request | dict<string, any>` value and uses the result as a `dict` is
  now rejected before it runs. Cast the argument to say which one it is:
  `web.handle(app, request as dict<string, any>)`.
- An `async` function can be used wherever a built-in or standard library
  module runs your function: server handlers, `web` routes and middleware,
  `http.stream` and WebSocket callbacks, `net.serve`, `geblang serve` pages,
  signal and file watchers, job and message handlers, job retry delays,
  `async.tasks`, `async.scope`, `async.rate`, timers, `store.update`, archive
  and vector store filters, LLM and MCP tools, MCP `authenticate`, `onProgress` and
  `onLog` hooks, console bodies, `ffi.callback` and the `handle` method of
  a `log.custom` handler.
  The caller waits for the task and uses its result; a task that fails counts
  as the function throwing. A client used to get `<Task>` or an empty body in
  most of these cases, and a message was acknowledged before its handler
  finished. A task that returns another task is waited for to the end.
- A class can implement a standard library contract with `async` methods: a
  vector store or embedder given to `rag`, an LLM client given to
  `llm.conversation`, an MCP client transport, a session store given to the
  `web` auth and flash helpers, a stream or `jsonl` target, or a message queue.
  The library waits for each method.
- `geblang serve` waits for an `async` `serverOptions()` and `shutdown()`.
  An `async` `serverOptions()` used to stop the server from starting.
- `geblang test` waits for an `async` test method, for `async` `setup`,
  `teardown`, `setupClass` and `teardownClass` hooks, and for an `async`
  callable given to `assertThrows` or `assertThrowsOf`. A failing `async`
  test used to be reported as passed.
- `async.call(fn, ...args)` calls a function and returns its final value. An
  `async` function's body runs in the calling task instead of a new one, and
  named arguments are passed on.
- `tasks.resolve(value)` in `async.tasks` gives the final value of a callback's
  result: it waits for a task, and for a task that one returns, and passes any
  other value through.
- `profiler.beginCapture(options)` and `profiler.endCapture()` record the
  database statements and outgoing HTTP requests the current task makes:
  one dict per call with the SQL and parameters or the method, URL and
  status, the start time on the `time.monotonicNs()` clock (`startNs`), the
  duration, rows affected or read, and any error. Captures nest, can be
  limited to `db` or `http`, keep at most 1000 events and are never shared
  between concurrently running tasks. `profiler.captureDepth()` returns how
  many captures are active on the current task.
- Stack frames carry the module and source file of their code.
  `errors.frames(e)` dicts gain `module` and `file` keys, `errors.Frame` gains
  `module()` and `file()`, and a rendered trace shows a frame from an imported
  module as `at parse (views.gb:12)`. The `<top level>` frame reports the
  module whose top-level code is running, so an error caught in an imported
  module's `init` block ends at that module's file. Entry-script frames still
  show `(line N)`, and a built binary reports paths inside its bundle.
- `geblang check` warns (`ambient-type`) when a built-in type from a module is
  used without an import, such as `Request` for `http.Request`, and says what
  to write instead. The code still runs, but `geblang check --strict` now fails
  for a file that does this. Import the module and write `http.Request`, or use
  `from http import Request;`.
- `geblang check` reports an unknown method on the result of a call when the
  result's type is certain: a built-in type, an object a built-in module
  returns, or an instance from a function that only returns new objects of the
  class it declares. `words.map((w) => w.trim()).size()`,
  `datetime.nowInstant().toIso()` and `pathlib.of("a").nope()` are errors, also
  when the result is held in a `let`. `geblang run`, `build` and `test` report
  them before the program starts; they used to fail when the call ran.
- The language server has a quick fix for that warning, which writes the
  qualified name and adds the import when it is missing. Completion, signature
  help and hover also recognise an aliased, imported or renamed built-in type.
- Editor completion lists the methods of function parameters, loop variables,
  `case` bindings and values with a nullable or generic type, and the members
  of a built-in module imported under an alias (`import http as h;`). Signature
  help and hover work through the alias too.
- New `semver` module: `compare`, `satisfies` and `isValid` compare version
  strings, and `sys.version()` returns the running Geblang version. `semver` is
  now a reserved module name.
- The manual explains how to support several Geblang versions: checking for a
  function, class or module, providing a missing function, and comparing
  versions.

### Changed

- Breaking: `json.stringify` and `json.write` write integers beyond 64 bits as
  JSON numbers instead of strings, and a JWT claim is signed the same way. Send
  such a value as a string if its reader holds numbers as 64-bit floats.
- Breaking: `yaml.parse` keeps the written text of an unquoted date or timestamp:
  `2026-01-01` is the string `2026-01-01`. It used to be rewritten as
  `2026-01-01T00:00:00Z`, also in `config` files. `yaml.parseAs` still fills a
  `datetime.Instant` field from it, and now accepts the same forms quoted.
- Breaking: a YAML integer of any size is an exact `int`. Beyond 64 bits it used to
  become a `float`, or text when it had more than about 300 digits, and one from
  2^63 to 2^64-1 failed the parse. More than 10000 digits is a `ParseError`.
  `yaml.stringify` writes such an `int` as a plain number instead of quoted
  text.
- `yaml.reader` and `yaml.stream` read scalars exactly as `yaml.parse` does.
  They read `017` as 17, `.inf` and `!!binary` data as text, and accepted a
  value that did not fit its tag.
- Breaking: a mapping or sequence used as a YAML mapping key (`? [a, b]`) is a
  `ParseError`. It used to become the key `""`, so a second one was reported as
  a duplicate or replaced the first.
- One YAML document may expand at most 8 MiB of mapping keys and long integers
  and 64 MiB of other text through aliases, and one TOML document only so many keys and tables nested
  deeper than 8 levels. Beyond that the document is a `ParseError`.

### Fixed

- A constant stays frozen inside an isolated server request. A handler could
  change its own copy of a `const` list, dict, set or object, where the program
  gets an error, and the change was lost when the request ended. Use `let`, or
  `.copy()`, for a value a request changes. As elsewhere, `const` protects the
  value itself, not the lists or objects inside it. Values frozen with the
  `freeze` module and `@immutable` objects stay frozen there too.
- A destructuring pattern that holds anything but plain names is a syntax error.
  `let {name: n} = d;` used to declare both names and leave `n` null, and
  `let {int a} = d;` or `let [a, , b] = xs;` ignored what they did not know.
- `form()` on a `web.http` request leaves out a field that cannot be decoded
  instead of throwing, so bad client input no longer fails the handler.
- A closure or nested function can `del` a variable it captured while the code
  around it still uses the variable, as in `defer func(): void { del r; }();`.
  The use was refused with `use of destroyed binding`.
- A type alias that refers to itself, such as `type Tree = int | list<Tree>;`,
  is an error at the alias. It used to run or check forever with growing memory.
- `tasks.map` and `tasks.forEach` with `concurrency` start only that many tasks.
  They used to start one for every item, which took over 1 GB for 16,000 items.
  Cancelling the caller now stops them too.
- `web.session.regenerate` and `web.auth.login` use a `regenerate` or `clear`
  method the session store inherits. A store class that extends another used to
  keep the record of the old session id.
- `web.session` and `web.auth` run a store's `async` methods, and `web.router`
  an `async` handler or middleware, in the calling task.
- On the VM, a decorated function that called itself, directly or through a
  helper, a callback, a task or a generator, skipped its decorator after the
  first call, so a caching decorator on a recursive function did nothing.
  Every call by name now runs the decorator, as on the evaluator.
- On the VM, decorators on operator hooks (`__add`, `__eq`, `__neg` and the
  others), on `__get`, `__set`, `__getStatic`, `__setStatic` and
  `__callStatic`, and on a parent's method called with `parent.method()` were
  skipped. They now run.
- On the VM, calling an `async` function with a spread argument, as in
  `f(...args)`, returned its result instead of a task, and calling a generator
  function that way failed. A generator method called with `parent.method()`
  and an `async` or generator operator hook had the same faults.
- A task or timer that keeps starting its successor, such as a
  `setTimeout` callback that sets the next timeout, no longer stops silently
  after a few thousand rounds, and its memory stays flat. The call that
  started a task counts towards the call depth only while it is running or
  waiting. Recursion through `await` still ends with a `FatalError` at the
  limit.
- Generators that are stepped a few times and dropped in a tight loop, without
  a `for-in` loop or `close()`, are reclaimed as the loop runs, also when they
  walk other generators, however deeply nested. Memory used to grow until the
  process was killed.
- An `await`, a channel operation or a lock in a generator body stops with
  `CancelledError` when the task that is stepping or closing the generator is
  cancelled. The generator used to run on, and the task with it.
- Starting a generator is faster on the VM: about three times, or about twice
  while a task is running.
- Destructors run after a call-depth `FatalError` on the VM, for local and
  imported classes, in programs and in request handlers. Each one used to fail
  with the same error and print the whole trace. A destructor failure now folds
  repeated trace lines.
- `reflect.module("math")` for a built-in module prints as `<module math>` on
  the VM, which used to print an empty name, and `dir` on it lists the module's
  members on the evaluator, which used to list none.
- `reflect.module` accepts a name held in a variable, as `reflect.function` and
  `reflect.class` do; only a literal name used to compile. A name bound to
  something else is reported as such, on both runtimes.
- On the VM, a callable from `reflect.method`, `reflect.staticMethod` or
  `reflect.function` is accepted wherever a built-in module takes a function:
  `http.listen` and `http.serve` handlers and `onError`, `http.stream`,
  `net.serve`, WebSocket handlers, `sys.onSignal`, `watch.start` and
  `async.run`. They used to reject it as not a function.
- A method used as a server handler (`http.listen(addr, obj.handle)`,
  `http.serve`, `net.serve`) is isolated per request like any other handler:
  each request works on its own copy of the object and of module variables.
  On the VM requests used to share, and could mix up, the program's own state,
  and so did overloaded and `reflect.method` handlers on both runtimes. Pass
  `{"shareHandler": true}` if a server relied on that sharing. A method passed
  to `sys.onSignal` is isolated on the VM too, as documented.
- An overloaded function can be used as a stream or WebSocket callback, a
  server handler (`http.listen`, `http.serve`, `net.serve`) and in
  `async.run` on the evaluator. It was rejected, or the client got an empty
  body. Each call picks the overload the server can call: one taking the
  request dict if there is one, otherwise one taking `http.Request`; a form
  that takes no arguments is passed over. A handler
  typed with a union such as `http.Request|int` receives the object too.
- A `web` route or middleware registered before the server started works on
  each isolated request's own copy of the variables it captures and of the
  object it is a method of. On the VM such requests shared them, as they did on
  the evaluator for overloaded methods, and an overloaded route also shared
  module variables on the VM.
- On the VM, each isolated request has its own copy of the state a decorator
  keeps, for functions, methods, statics and enum methods, as on the evaluator.
  A counting or caching decorator used to share it between requests and with
  the program. Keep state that must outlast a request in a `store.Store`, or
  use `shareHandler`.
- On the VM, `import` and `from ... import` inside a server handler give the
  isolated request its own copy of the module's exported constants, and a module
  first imported by a request is no longer kept for later ones. An object or
  closure in an exported `const` could be shared between requests that way.
- The same isolation covers an object with `__invoke` used as a route or
  middleware, which kept its fields between requests on both runtimes, and, on
  the VM, an enum's method or a `reflect.staticMethod` callable used as a route,
  middleware, `http.stream` or WebSocket callback. With `shareHandler`, an
  enum's method no longer loses changes to its module's variables.
- On the evaluator, an object with several `__invoke` forms that is called as a
  function or passed as a callback uses the form that takes the arguments. Only
  the first was tried.
- On the VM, a shared handler sees the module variables that an overloaded or
  decorated `web` route changed as soon as `web.handle` returns.
- On the evaluator, a decorated `web` route or server handler receives the
  `Request` or `Response` object its own parameters declare, whatever the
  decorator's wrapper declares.
- A built-in called from an isolated request uses that request's variables
  for the objects it creates or renders: `db` row mapping (constructors and
  `__deserialize`), `__serialize` and `__string` in `http.jsonResponse`,
  `http.postJson`, `log` and `io.stderrPrintln`, and the methods it calls on
  loggers and stream handlers. On the VM these ran on the program's variables,
  which concurrent requests shared.
- `serde.stringify` and `withJson` on a request builder use an object's
  `__serialize`. They sent its fields.
- An object with `__invoke` used as a `web` route or middleware receives the
  request and response in the form that method declares. It always received
  dicts, so a parameter typed `http.Request` failed.
- `async.run` with an async method, also a static, overloaded, decorated or
  `reflect.method` one, runs it as that task: awaiting it gives the method's
  result and cancelling it stops the method. It could give another task, and
  on the VM the method kept running after a cancel.
- Cancelling a decorated async function stops its body when the decorator's
  wrapper is itself `async`. The body used to run to the end.
- On the VM, `async.run` with a nested, overloaded or decorated async function
  from another module runs it as that task, so awaiting it gives the result. On
  the evaluator, `async.run` with a decorated async function that returns a task
  gives that task's value, as calling the function does.
- On the VM, a method called on an object by another module sees and changes the
  current module variables of the object's own module. If a function changed a
  variable and then passed the object on, the method read the old value and its
  own changes were lost. The same applies to operators, casts, `__get`, `__call`,
  `__serialize` and the other special methods, static methods and hooks,
  constructors run by `json.parseAs`, destructors, and callbacks, including when
  the call goes through a task, a generator or a decorated function. A callback
  made by another module's async function shares the variables of code that is
  still running, so each sees what the other sets.
- On the VM, a callback that calls the module that is running it again no longer
  loses changes to module variables, as in nested `tasks.retry` calls. The outer
  callback's older value overwrote what the inner one set.
- On the VM, the stack trace of an error in such nested calls lists each call
  once, with its line. It could repeat a caller, add a call that had not
  started, or leave out the line number.
- On the VM, a stack trace no longer leaves out the function that passed an
  overloaded callback to `map` or `defer`, repeats a call at the call depth
  limit, or stops at the destructor of an imported class.
- On the VM, a deferred call that throws and catches an error of its own no
  longer replaces or loses the error that was leaving the function.
- Every form of deferred call evaluates its receiver and arguments once, at the
  `defer` statement, and an error there is raised there, on both runtimes. Some
  forms used to be evaluated when the function ended, evaluated twice or
  refused to compile: constructions, overloaded functions, function literals
  passed as arguments, `defer (obj.field)(args)` and `defer obj?.method()`,
  which now defers nothing when `obj` is null.
- Deferred calls in a module's `init` block run when the block ends. The
  evaluator ran them when the importing function ended.
- A call evaluates named arguments in the order they are written. The VM used
  the order of the parameters.
- `del` works on a variable captured by a function literal, which failed to
  run on the VM. After `del` of a captured or module variable, every use of it
  fails as undeclared; the VM read `null` or kept the old value.
- On the VM, a constructor called with a spread reports arguments that do not
  fit as a direct call does, and one that takes no arguments ignores the
  unknown keys of a spread dict.
- `geblang fmt --clean` keeps the parentheses in `(this.test)(value)`, which
  calls the function held in the field rather than a method.
- On the VM, a `reflect.staticMethod` callable accepts named arguments that skip
  a parameter with a default, as `reflect.method` and `async.call` do. It failed
  with `missing argument`.
- On the VM, methods of a module's own objects can be called by another module
  while the first one is still loading, and `del` there runs destructors. The
  call failed with `module ... is not loaded`.
- On the VM, a `DataFrame.filterFn` callback can change module variables. The
  changes were lost.
- On the VM, a module variable set by a task while a generator waits at a
  `yield` reaches the code that uses the generator. The value was lost.
- On the VM, a generator sees and changes the current module variables of the
  code that steps or closes it, in every module and wherever the generator was
  created. It read the values from the time it was created, and changes made by
  the generator or its cleanup were lost.
- On the VM, the function given to `collections.lazyMap` or `lazyFilter` sees
  and changes its module's current variables when another module uses the
  result. Its changes were lost.
- A generator closed while it is running a step ends at its next `yield`, and
  an error from its cleanup reaches the code that made the step. The step could
  return the next value or lose the error at random.
- When one task closes a generator that another task is stepping, the cleanup
  finishes before that step returns. It could run at the same time as the rest
  of the program.
- With `--disable-vm`, every evaluation of a generator expression kept about a
  kilobyte of memory until the program ended.
- With `--disable-vm`, a generator dropped inside a `for-in` loop over another
  generator no longer runs that generator's cleanup at an arbitrary moment, and
  a comprehension left early raises an error from its generator's cleanup.
- On the VM, a decorated async function called through another module inside an
  async function returns a task. It ran at once and returned its plain result.
- On the VM, a module can call a static method on a class value from the entry
  script, a `__callStatic` hook inherited from another module, and an inherited
  generic static method with explicit type arguments. They were reported as an
  unknown class or method.
- `async.call` and `async.run` recognise a decorated static async method, and
  `async.call` runs a nested async function in the calling task when another
  module makes the call. On the VM these ran in a separate task.
- `messaging` consumers no longer hang when the stop check throws after a
  message arrives or the interrupt callback throws; the queue is closed and the
  error reaches the caller. The stop check is not called again once the consumer
  is stopping.
- On the VM, a named argument equal to a parameter's default keeps its own type.
  `f(n: 1)` could be reported as ambiguous when another form had a `decimal`
  parameter defaulting to `1.0`, and `f(n: 1.0)` was accepted for an `int`
  parameter defaulting to `1`.
- On the VM, a named `int` argument to overloaded nested functions picks the
  `int` form over a `decimal` or `float` form. It was reported as ambiguous.
- On the VM, a server handler, stream callback or `web` route can construct a
  built-in class through a value or an exported alias, as in
  `export type Response = http.Response;` then `facade.Response("no", 401)`. It
  failed with `is not callable`, so the request got a 500.
- On the VM, a module that takes a method value such as `x.handle` from an
  object of an entry-script class calls the overload the arguments fit; it
  always used the first one. Reflection in a module on an entry-script class
  no longer describes the module's own class of the same name.
- On the VM, a method from `reflect.method` called with named arguments uses
  the default of a parameter left out in the middle. It threw
  `missing argument`.
- Destructors are inherited, as constructors are. A subclass without one runs
  its nearest ancestor's, and a subclass with one runs its own and then its
  parent's; an explicit `parent()` in a destructor chooses when the parent's
  runs. A parent's destructor used to be ignored for objects of a subclass, and
  `parent()` in a destructor did nothing. **Behaviour change:** remove code in a
  subclass's destructor that repeats its parent's cleanup.
- A `parent(...)` call inside a `with` block, an interpolated string or a
  destructuring turns off the automatic parent constructor call on the
  evaluator too; the parent's constructor ran twice. On the VM, `parent(...)`
  and `parent.method()` work inside a closure or arrow function. They failed
  with `local is undefined`. On the evaluator, `parent` in a closure means the
  parent of the class it is written in; it was taken from the class of the
  method that called the closure.
- An error is matched by the class its module declares, not by its class name.
  `catch (NotFound e)` no longer catches a `NotFound` declared in another
  module, and `instanceof`, `as`, typed parameters, variables, collections,
  overloads and `test.assertThrowsOf` compare the same way. A class of your
  own named like a built-in error, such as `ParseError`, is separate from the
  built-in one. Subclasses, import aliases and re-exported names still match.
  A program that relied on catching another module's class by its name alone
  must name that class or a parent of both.
- A `match` pattern for an enum case, a generic `instanceof` target such as
  `Box<int>`, and an `implements` constraint no longer accept a same-named
  type of another module.
- `match` and `instanceof` on an enum case find the enum when it is written
  through a type alias, or through an import alias that is also the name of
  another module.
- An object from a built-in module, such as an `html.Node`, is no longer
  accepted as a class you declare with the same name. When a value is rejected
  for a type of the same name, the message says `built-in ParseError` for the
  built-in one.
- Overloads that take classes or enums of the same name from different modules,
  or from the file itself and an import, are told apart when they are nested
  functions on the VM, or callbacks such as `map`'s on the evaluator. The call
  was reported as ambiguous.
- On the VM, a nested overloaded function that takes a generic class or
  interface accepts an object whose class inherits or implements it, such as an
  `IntBox extends Box<int>` for a `Box<int>` parameter. The call failed with
  `no matching overload`.
- Destructors run at the same time on the VM and the evaluator. On the VM, an
  object made at the top level of an imported module was destroyed as soon as
  the import finished; on the evaluator, an object kept by a server with
  `{"shareHandler": true}` was destroyed when the request that made it ended.
  Both now live until the program exits.
- Objects made in an `async` function or a generator are destroyed at program
  exit, or when their isolated server request ends. Their destructors never ran.
  **Behaviour change:** such an object now stays in memory until then, as one
  made in a plain function always has. A long-running program that makes many
  objects with destructors in tasks should `del` them; see "Releasing objects
  early" in the classes chapter.
- An isolated request's objects are destroyed after the task, stream callback or
  WebSocket callback its handler returned has finished, not before. A callback
  could find an object its handler had opened already closed.
  On the VM this includes a handler from another module, as `geblang serve`
  uses.
- On the evaluator, a server no longer keeps memory for every isolated request
  that maps database rows onto a class.
- `http.wait` returns once a stop has completed. It returned as soon as the
  server stopped accepting connections, so a program could exit and cut off the
  replies that `http.shutdown` was waiting for. During a shutdown, `http.close`
  now ends the remaining requests, and a second `http.shutdown` waits for the
  first, up to its own deadline.
- A server request, WebSocket callback or signal handler waits for a pool
  connection that another one's transaction holds. It could fail with `would
  wait forever`.
- On the VM, an object made by a module whose import failed keeps its methods,
  and its destructor runs at program exit. Calling a method reported that the
  module is not loaded.
- Objects made by a generator that runs on after its server request has finished
  are destroyed at program exit. Their destructors never ran.
- A `sys.exit` in a destructor that runs at the end of an isolated request or
  connection is logged and the response is still sent. On the VM the client got a
  500 response.
- On the VM, an overloaded static method used as a server handler, `web` route
  or in `async.run` picks its overload like any other function.
- On the VM, an isolated server handler sees module variables that changed
  after the function that started the server returned. It used to keep the
  values from that moment.
- On the VM, the callback of an `http.stream` or `websocket.upgrade` response
  created before the server started works on each request's own copy of module
  variables, unless the server shares its handler. It used to change the
  program's.
- A returned subclass of `http.Response` is sent as a response. The client
  used to get its printed form, such as `<NotFound>`, with status 200.
- A type always belongs to the module it was declared with, also when a file
  imports another module under that module's name, as in
  `import web.http as http;`. A parameter, field, return type, cast,
  collection element, overload, `instanceof` or `match` that used an exported
  `type` alias, or a bare name such as `Request`, could mean the other
  module's type there. The VM and the evaluator now agree.
- A type parameter constraint such as `<T implements shapes.Shape>` compares
  types by their module and accepts a `type` alias. A class of the same name
  from another module satisfied it, an alias never did, and the evaluator
  rejected subclasses of an imported class.
- `value as T` in a generic function or class of another module casts to the
  type argument also when that module has a class of the same name. It raised
  `cannot cast`. Overloaded nested functions that take `T` and that class are
  no longer ambiguous.
- On the VM, overloaded nested functions choose by the same rules as top-level
  ones. An error, a `datetime.Instant` and a function argument were rejected
  with `no matching overload`.
- A class that implements or extends a type through a name another module
  exports for it, such as `export type Mail = inner.Mail;`, is accepted where
  that type is expected.
- `geblang check` reports a wrong argument to an imported function or a method
  when the type of another argument is only known at run time. It used to skip
  the whole call.
- On the VM, module variables written by the `http.stream` function of a
  shared handler, or by a shared server started inside a task or while a
  module loads, are kept. They used to be lost.
- On the VM, a module variable set by a task is kept when the generator or
  top-level module code that started the task has already finished, or finishes
  at the same moment. The value was lost, and at the same moment the program
  could also crash.
- `clone.deep` and `deepCopy()` bind a copied `reflect.method` value to the
  copied object, as they do for `obj.method`. Calling the copy used to change
  the original. A `store.Store` copies what it holds in the same way, so keep
  such a method outside the store if it must act on the original object.
- On the VM, a server handler that returns a dict with a function under
  `"stream"` or `"websocket"` has that function called. The client used to get
  an empty body with no error.
- On the VM, a method used as a `web` route or middleware receives the
  `Request` or `Response` object its parameters declare. It used to receive
  the plain dict and fail.
- On the VM, looking up a name with `reflect` no longer finds a module that only
  another function's body imports.
- `instanceof` and `match` with a union or intersection tell apart classes that
  share a name: `x instanceof (two.C | int)` was true for a `C` from any module.
  A class imported under another name (`from two import C as D;`) now matches in
  a union, where it never did.
- Every spelling of a built-in type now names the same type: `http.Response`,
  `h.Response` after `import http as h;`, an imported or renamed `Response`,
  and the bare name. Mixing them was rejected in some assignments, collection
  elements, generic arguments and interface methods, and differed between the
  VM and the evaluator.
- A web handler whose parameter is typed with a renamed import, such as
  `from http import Request as Rq;`, receives the request object. It used to
  receive the plain dict and answer 500.
- Two overloads that differ only in how they spell a built-in type, such as
  `f(Request)` and `f(http.Request)`, are reported as duplicates before the
  program runs. Calling them used to be ambiguous.
- `list<log.LogInterface>` and lists of the other built-in interfaces accept
  their implementers on the VM.
- A class or enum that implements an interface from another module, or a
  built-in one such as `log.LogInterface`, must now have its methods: a
  missing method, or one with a different number of parameters, is an error in
  `geblang check` and before the program runs. Before, only the evaluator
  rejected it and other runs continued.
- A type imported with `from ... import` inside a function, method or block
  can be used as a type there. Before, `K k = K();` after
  `from shapes import Circle as K;` in a function was an
  `unknown type "K"` error.
- A built-in object type can be from-imported: `from io import IOStream;` or
  `from io import IOStream as Out;`. `geblang check` accepted this before, but
  running the program failed with "IOStream is not exported".
- A nested function cannot be reassigned from a sibling declared before it.
  On the VM such a write replaced the later function; both runtimes and
  `geblang check` now reject it with `cannot assign to constant`.
- A type parameter bound to a class, interface or enum whose declaration
  has not run yet, in the same module or in a module still loading, raises
  `"Name" is not declared` when used as a value, constructed or read with
  `.type`, as reading the type directly does. The VM used to return the
  type early.
- An alias used as a YAML mapping key gives the text of the scalar it stands
  for: after `a: &k foo`, `*k : x` sets `foo`. It used to set a key named after
  the anchor, `k`.
- Small hostile YAML, TOML and JSON Lines input could use minutes of CPU or
  gigabytes of memory. A YAML scalar behind many aliases is converted once: a
  270 KB file with a long number and 24,000 aliases took 50 seconds. Deep TOML
  tables could take over 1 GB for a 1 MB document. `jsonl.reader` no longer
  copies the whole line for every read of a source that returns a few bytes at
  a time.
- A YAML merge key (`<<`) accepts an alias to a sequence of mappings and
  merges it like the same sequence written inline. Such merges count
  against the alias expansion limit.
- On the VM, a `web.before`, `web.after` or route callback run by
  `web.handle` reads and writes the module variables of the request that
  calls it, as on the evaluator: an isolated server request keeps its own
  copy, and a shared handler or a direct call updates the program's
  variables. Before, isolated requests saw each other's writes and the
  program never saw them. These callbacks also run faster.
- A request's first use of an imported module no longer takes longer the more
  the module exports: a request copies an exported variable when it first uses
  it, and never copies functions, classes or enums. One exported list, dict or
  overloaded function used to make every request copy all of the module's
  exports.
- On the VM, a server handler, shared or not, and its stream and WebSocket
  callbacks no longer read the decorated-method state of the code that
  started the server while that code keeps running. A request arriving
  during a decorated method call could see that call's receiver. Decorated
  classes and functions declared after a server starts no longer race with
  requests already running.
- Streamed, file and WebSocket responses pass through `web.use` and `web.after`
  middleware that takes an `http.Response`. They used to arrive empty. An
  `http.Response` built from such a response keeps it through `withHeader` and
  `withStatus`, and so does `web.http.responseFrom`.
- A module imported under a name that belongs to another import, such as
  `import http as nh;` beside `import web.http as http;`, no longer changes
  which class a type means in casts, field writes and other type checks. The
  VM could accept the wrong class and reject the right one, also when a field
  belonged to a class from another file.
- `geblang check` picks between forms of a built-in function by argument type
  as well as by count where one form takes a built-in class, and rejects a
  number, string or collection passed where only that class is accepted.
- A stored function called from a task no longer disturbs the code that stored
  it while that code keeps running. Calls with named arguments or through
  `defer`, and calls to an enum method or to one from `reflect.staticMethod`,
  could do so on the VM; calls to a method or destructor from `reflect.method`
  on a class or enum could on both runtimes. They could crash, raise unrelated
  errors or return a wrong result.
- On the VM, the stack trace of an error thrown by a module's function that
  was passed back into the same module keeps the line of the call.
- `geblang test` gives each test file only the launch flags plus the
  `permissions` grants of its own project's `geblang.yaml`. A grant from one
  file's manifest used to stay on for the files run after it in the same
  process.
- `geblang build` bundles every imported module, including one imported only
  inside a function, method or block, and an error in such a module, or an
  import there of a module that cannot be found, now fails the build as it
  does at top level. Before, such a module was left out and the binary
  loaded a same-named file from the directory it was launched in, or failed.
  A built binary now loads source modules only from its bundle, never from
  the working directory or `GEBLANG_PATH`.
- `ext.load` in a built binary uses only the `extensions:` section of the
  `geblang.yaml` it was built from, which `geblang build` now stores in the
  binary. Before, it read a `geblang.yaml` found in the directory the binary
  was launched in.
- `geblang check`, both runtimes, the REPL and the debugger now accept the same
  programs. These were refused by some or all of them although they are correct:
  - an imported module that returns, assigns or stores its class as a type it
    implements through another module or an exported alias;
  - a type written through an import alias that is also another module's path,
    such as `import web.http as http;`, passed to or received from a module;
  - a class that implements or extends an alias of a generic type with
    arguments, such as `type IntBox = Box<int>;`, used as `Box<int>`;
  - a variadic function called with any other count than its declared
    parameters where the result has a declared type, as in
    `int n = sum(1, 2, 3);`;
  - an overloaded call with a declared result type where one overload takes the
    argument exactly and another by widening it, or where one takes an
    unrelated built-in error, as in `string s = num(1);`;
  - a type parameter passed on to another generic function whose constraint its
    own constraint meets, including in a generic method and a function that
    calls itself.
- `geblang check` reads a type of a module imported inside a function from that
  module. Before, a class of the same name in another imported module was used,
  so an existing method was reported as missing.
- A type alias may name an alias declared later in the file. Before, `null` or
  the target's values were refused, on one runtime or on both.
- In the REPL a class can extend or implement a type of a module imported on an
  earlier line, and an alias declared on an earlier line can be used as a type.
- The debugger checks calls into imported modules before it starts the program,
  as `geblang run` does.
- `query()` and `queryParam(name)` on a `web.http` `Request` or `Context` read
  the query string of a request that came from a server. They were always empty
  there, while requests from `web.http.request` and `web.testing` had their
  values. All of them now follow `http.Request.query(name)`: the first value
  of a repeated key is kept (it was the last), a key without `=` has the
  value `""`, and a pair that cannot be decoded is left out instead of raising
  an error.
- `geblang fmt` formats exported destructuring (`export let {name, age} = d;`,
  `export let a, b = [1, 2];`, `export const [a, b] = c;`) and every other
  statement written after `export`. It reported a formatter bug or added a
  second semicolon.
- `db` row mapping (`mapTo`, `as`, `queryOne(Class, ...)`) fills a `set<T>`
  field from a column holding a JSON array. It refused every value.

## Older releases

Changes in 1.44.0 to 1.53.3 are in the
[release notes archive](https://github.com/dwgebler/geblang/blob/main/docs/user/18-release-notes-archive.md).
