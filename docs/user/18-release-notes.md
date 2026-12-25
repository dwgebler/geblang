# Release Notes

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

## 1.53.3

### Added

- A [Security](17a-security.md) chapter lists, by attack, what is protected
  by default, the options that change it and what is left to your program.
- `reflect.reaches` ([Reflection](17-reflection.md)), YAML `<<` merge keys
  ([YAML](stdlib/07-data-formats.md#yaml)), `serverName` in HTTP client `tls`
  dicts ([TLS (HTTPS)](stdlib/14-http-net.md#tls-https)), and JWT `issuer` and
  `audience` checks ([JWT](stdlib/12-security.md#issuer-and-audience)).

### Changed

- Breaking: a repeated YAML mapping key is a `ParseError`, as in JSON and
  TOML; pass `{"allowDuplicateKeys": true}` to keep the last value
  ([Duplicate keys](stdlib/07-data-formats.md#duplicate-keys)).
- Breaking: options and `tls` dicts in the HTTP client and server, `net`,
  `sockets`, `websocket`, `redis`, `smtp`, stomp messaging, `ssh`, `crypt` and
  JWT functions raise `ValueError` for an unknown key instead of ignoring it,
  so a misspelled TLS, JWT or limit option no longer weakens a check
  silently. See [HTTP](stdlib/14-http-net.md#http) and each module's page.
- Breaking: wrong-typed and out-of-range values, and negative timeouts, raise
  `ValueError` in those modules and in `web`, `messaging` (including a
  stomp header with CR, LF or NUL), `db`, `metrics`, `trace`,
  `process`, `net.setDeadline`, `ext.callWithOptions`, `pcre.compile`,
  `browser.launch`, `http.shutdown`, `kafka.read` and database timeouts and
  pool options, where they were ignored or raised `RuntimeError`. `smtp.send`
  raises `IOError` or `TlsError` for network failures.
- Breaking: `geblang check` and compilation reject more code that fails when
  it runs: bad arguments to same-module, overloaded and nested functions,
  constructor-less subclasses and imported generic statics, bad calls on
  Geblang-written standard library classes, a class where an instance is
  expected, unknown methods on nullable values, `Type` value members, unknown
  built-in type statics and `.type` on undeclared names. See
  [Static checks](12-tooling-examples.md#static-checks).
- Breaking: a function declared in a top-level or `init` block is local to
  it on the VM too; using a nested function before its declaration, or
  assigning to its name, is a compile error
  ([Nested functions](05-functions-callables.md#nested-functions)).
- `web.session` cookies get `Secure` for `https` requests; the `crypt` page is
  now titled "Security modules".

### Fixed

- On the VM, an imported module's top level can pass its own classes,
  functions, closures and method values to another module that constructs,
  calls or reflects on them before the import finishes. These calls failed
  with `module <name> is not loaded`; the evaluator already allowed them.
- A `Request` passed to a server or `web` router handler has every declared
  field. A field with no value, such as `routePath` on an `http.listen`
  request, reads `null` and can be assigned; assigning it failed with
  `Request has no field`. Reading `req.query` on a router request without a
  query string gives `null` instead of the `query` method.
- A bare builtin type name such as `Request` keeps meaning the builtin when an
  imported module declares a class of the same name. The checker resolved it
  to the imported class and reported valid code, such as assigning
  `req.routePath` or calling `req.isSecure()`, as an error, which also stopped
  the program from running. The module's own class is still reached as
  `module.Request` or through `from module import Request`.
- HTTP handlers running in the default per-request isolation no longer slow
  down as a program imports more modules. A server importing 300 modules
  handled about 40% fewer requests per second than one importing none; the
  gap is now under 20%.
- `http.shutdown` no longer waits for connections that have not started a
  request. A client holding such a connection open, as browsers and HTTP
  clients often do, could make the drain run out its deadline and throw a
  `TimeoutError` even with no request in flight.
- HTTP: a bound-method handler typed `Request` gets a `Request` on the VM, a
  non-dict `headers` raises `ValueError`, `http.server` answers `404` for `..`
  in a request dict, and `sockets` and `ssh` errors name the called function.
- Tooling: corrected `geblang dap` and `lsp` exit statuses, `geblang fmt`
  comments in empty and one-line bodies, lists and dicts, and editor hover on
  nested function calls. `geblang check` accepts a call as a generic argument,
  statics through a held class and `lib.Num.type`, resolves an imported
  module's imports from its directory and reports a bad call once.
- Nested functions can call later siblings and shadow outer names. The
  evaluator and VM agree on calls on function values, primitives and enums
  (`__invoke`, unknown methods with named arguments), `.type` and `Type`
  members, imported aliases as type arguments, and names used before their
  declaration runs (an enum above `enum Color` compiles again). See
  [Type introspection](17-reflection.md#type-introspection).

### Security

- Parsing: decimal exponents in JSON, XML, YAML and TOML are capped in total,
  and text converts to `decimal` only in plain notation. Each item here is
  described in the [Security](17a-security.md) chapter.
- HTTP servers: a response without `Content-Type` is `text/plain` or
  `application/octet-stream`, with `nosniff`; an encoded `/` or `\`, a literal
  `\` or an encoded dot path segment gets `400`; behind a trusted proxy,
  `X-Forwarded-Proto` and `X-Forwarded-Host` use the rightmost entry.
- Network clients: `blockPrivateNetworks` refuses non-public addresses on
  redirects and through proxies, and `http.get`, `post`, `postJson` and
  `request` take an options dict; `tls` blocks take `minVersion`.
  `http.newClient({"proxyFromEnv": false})` sends requests directly; it still
  used `HTTP_PROXY`/`HTTPS_PROXY`/`NO_PROXY`.
- Files: `web.http.serveFile` takes a `root`; `archive.extract` and
  `path.real` handle Windows junctions; MCP template values and upload and
  mail attachment names carry no path parts or control characters, and the
  Anthropic client strips line breaks from upload names and types.
- crypt: hashes over the cost limits are refused, JWT `allowedAlgs` keeps the
  key-type pin, and empty and PEM HMAC secrets are refused.
- Toolchain: fetched packages and bundle entries stay in their folder;
  `geblang.yaml` `permissions:` cover only the project's files, as
  `geblang doctor` shows; `dap` and `lsp` limit header and body size;
  `GEBLANG_PPROF` refuses wildcard addresses; VM recursion through a nested
  function stops at the call depth limit.

## 1.53.2

### Added

- Message queues gain `nack(message, requeue = true)`: RabbitMQ redelivers or
  dead-letters, SQS makes the message visible again or deletes it, STOMP sends
  `NACK`, and Kafka commits past a rejected message (requeue raises the new
  `messaging.NotSupportedError`). Received messages carry `redelivered` and
  `deliveryCount` where the broker reports them, and `amqp.nack(channel,
  deliveryTag, requeue = true)` is added. A throwing `consume` or
  `consumeUntil` handler now nacks its message with requeue before the error
  propagates. A handler may ack or nack its own message; the loop then leaves
  it settled.
- `amqp.publish` takes a `messageId` option and `amqp.get` returns
  `messageId`. The RabbitMQ and STOMP queue drivers set a random message id on
  publish (STOMP as the `geblang-message-id` header) and report it as the
  received message's `id`, so the id stays the same across redeliveries.
  `StompQueue.publishWithId(payload, messageId)` publishes with an id you
  choose.
- `sys.executable()` returns the absolute path of the running executable: the
  `geblang` binary, or the program binary built by `geblang build`.

### Changed

- The warning for a local named like a stdlib module is gone. `geblang check`
  now warns only when a local typed `any` (or of an unknown type) hides a
  module the file imports and is used like that module (`json.parse(text)` on an `any json` parameter).

- Each pass of a `for-in` loop now has its own loop variable, so a closure
  created in the body keeps the value from its pass: closures made in
  `for (n in [1, 2, 3])` return 1, 2 and 3 instead of 3 each time. C-style
  `for` loops are unchanged.

- `geblang check` reports a condition whose type is a built-in that is never
  `bool` (`if (count)` with an `int`, `while (items)` with a list, `!name`,
  `assert(count)`, a comprehension filter) as an error, so a program containing
  one no longer starts. The right operand of `&&` and `||` is reported as a
  warning. `any`, union and class-typed conditions are not reported.

### Fixed

- `assert` with a condition that is not a `bool` now raises `TypeError`
  ("assert condition must be bool, got int") on both runtimes; the
  evaluator raised `AssertionError` and the VM a `!` error. A non-string
  message reports the same error on both.
- A comprehension `if` filter that is not a `bool` now raises `TypeError` on
  the evaluator, as it does on the VM; the evaluator dropped the element.
- A shadowing declaration whose initializer reads the outer binding of the
  same name, such as `int s = s.length();` where `s` is a `string` parameter,
  no longer fails `geblang check` and `geblang run` with `int has no method
  length`. The initializer sees the outer binding, as both runtimes do.
- A closure assigned to a local variable can call itself through that
  variable, as it already could at the top level. `let fact = func(int n):
  int { ... fact(n - 1) ... };` inside a function failed to compile with
  `unknown bytecode function fact`.
- `profiler.snapshot`, `delta`, `memory`, `peak` and `cpu`, and the
  functional `store` API (`store.new`, `get`, `set`, `incr` and the rest), now
  work on the VM when read as values (`let f = profiler.snapshot;`), imported
  with `from profiler import snapshot`, or called with named arguments.
  `dir(profiler)` and `dir(store)` list these functions on the VM too.
- A number with a huge exponent, such as `1e999999999` in JSON or a string
  cast `as decimal`, could take minutes of CPU. Exponents are now limited to
  -10000..10000 (`ParseError` in parsers, `ValueError` in casts, a compile
  error in source).
- Converting text with more than 10000 digits to a number (`as int`,
  `as decimal`, `toInt`, `isInt`, JSON, YAML and XML parsing) now raises
  instead of taking minutes of CPU; `Request.queryInt` returns `null` for it.
  Source literals are not limited.
- `xml.parse` could exhaust memory or crash on a deeply nested or very large
  document. Whole-document parsing now rejects nesting deeper than 512 levels
  and more than `maxNodes` elements (option, default 1000000) with
  `ParseError`; `xml.reader` and `xml.stream` are unchanged.
- A few kilobytes of deeply nested TOML could take seconds to parse or
  exhaust memory. TOML key paths and nesting deeper than 128 levels are now a
  `ParseError`.
- `image.load` and `image.loadBytes` allocated whatever size an image header
  claimed, so a tiny file could exhaust memory. Images over 50000000 pixels
  now raise `ValueError` before decoding (`opts.maxPixels` changes the
  limit); `image.blank` and `resize` have the same limit.
- `pcre` matches now time out after 2 seconds with `TimeoutError` instead of
  backtracking indefinitely; `pcre.compile(pattern, flags, {"timeoutMs": n})`
  sets a different limit (`0` for none).
- `markdown.renderHtml`, `parse` and `stripText` slowed down sharply on
  deeply nested lists or blockquotes. Nesting beyond 100 levels now raises
  `ValueError` (`renderHtml` takes `opts.maxNesting`).
- Extreme integer arguments crashed the process, even inside `try`:
  `repeat`, `padStart`, `padEnd` and `center` with a width near the int64
  limits, `1 << 9223372036854775807`, `list.windowed` with a huge step, and
  `ndarray` shapes whose element count overflows. They now raise
  `ValueError`. Any remaining internal fault ends the program with
  `uncaught RuntimeError: internal error: ...` and exit code 1.
- Values sized by an integer argument could exhaust memory. `repeat`,
  `padStart`, `padEnd`, `center`, format-spec widths, `template` rendering
  and `ndarray` results over 1 GiB, `list.fill`, `range`, `zrange` and
  `range.toList` results over 67108864 elements, and `<<` and `**` results
  over 67108864 bits now raise `ValueError`.
- `json.parse`, `tryParse`, `validate`, `validateDetailed` and `parseAs` accept
  `maxValues`, making a document with more values a parse error.
  `Request.json()` on `http.serve` / `http.listen` applies the new server
  option `maxBodyValues` (default 1000000, `0` unlimited).
- `http.serve` / `http.listen` write connection-level errors (TLS handshake
  failures and similar) to standard error by default instead of discarding
  them; an `onError` callback still replaces the default.
- `net.serve` and `sockets.serve` accept `maxConnections` (default 10000,
  `0` unlimited); further clients wait to be accepted until a connection
  closes.
- On `http.serve` / `http.listen`, an open WebSocket or stream response no
  longer holds a `maxConcurrent` slot. The new `maxStreams` option (default
  10000, `0` unlimited) caps open WebSockets and streams; one more gets 503.
- `web.cache.MemoryCacheStore` and `memoryCacheStore` default to a capacity of
  10000 entries instead of unlimited. An explicit capacity of `0` is still
  unlimited and now removes expired entries every 1024 writes.
- `http.requestStream` now raises `TimeoutError` when a streamed body sends
  nothing for `idleTimeoutMs` (default 300000), and `nextEvent()` raises
  `IOError` when one event's data exceeds `maxEventBytes` (default 8 MiB).
  `llm` streaming errors keep at most 1 MiB of the server's error body, and
  the `mcp` HTTP client raises `IOError` for a response body over 64 MiB and
  applies a default `timeoutMs` of 300000.
- The `stomp` messaging driver now honours `receive(timeoutMs)`, bounds
  connecting and frame reads with `timeoutMs` (default 30000), and raises
  `IOError` for a frame over `maxFrameBytes` (default 16 MiB) or with more
  than 100 headers.
- `smtp.send` no longer waits forever on a silent server: `timeoutMs`
  (default 30000) bounds connecting and the whole session and raises
  `TimeoutError`, and a server reply over 1 MiB raises `IOError`.
- `redis` replies nested more than 128 arrays deep crashed the program with
  an uncatchable error; they now raise `IOError`, as does a reply line longer
  than 64 KiB.
- `streams.readAll(src, chunk, maxBytes)` raises `IOError` past `maxBytes`
  (default 64 MiB, `0` for no limit). `ssh` `exec(command, opts)` takes
  `maxOutputBytes` (default 64 MiB) and `timeoutMs`. A line read from a child
  process's stdout or stderr longer than 1 MiB raises `IOError`, as on
  network streams.
- Closing a `stomp` queue or topic whose connection had already dropped raised
  `IOError`; it now closes quietly.
- `proc.spawn` returned `stderr` as a raw handle instead of the documented
  `streams.IOStream`, so `p.stderr.readLine()` and the other stream methods
  failed. It is now an `IOStream` (still `null` in pty mode).
- Writing a dict or set from several async tasks, or from a `shareHandler`
  server's concurrent requests or connections (`http.serve`, `http.listen`,
  `net.serve`, `sockets.serve`), could abort the process with
  `concurrent map writes`. Each dict and set operation is now serialised
  while tasks or shared servers run. A read-modify-write sequence still needs
  a lock.
- Changing a list from an async task, a `shareHandler` server's requests or
  connections, or an `http.serve` / `http.listen` `onError` callback while
  other code read or changed the same list could crash with an internal
  error or lose elements. Each list operation is now serialised while tasks,
  shared servers or a server with an `onError` callback run.
- Source nested tens of thousands of levels deep took seconds to parse.
  Expressions and blocks nested more than 1000 levels deep are now a syntax
  error.
- Recursion through `await` or nested generators ignored the call depth limit
  and could exhaust memory and abort the process. A task or generator body
  now continues the depth of the call that started it, so the recursion stops
  with the usual `FatalError`.
- An uncaught error that passed through several `await`s printed each
  repeated frame on its own line under `--runtime=evaluator`; repeated
  frames are now collapsed as they are on the VM.
- Async tasks, generators and callback runs start with much smaller buffers:
  recursion through `await` or generators to the call depth limit peaks at
  about a sixth of the memory it did, and each open stream or parked worker
  costs less.
- With `--disable-vm`, recursion through deeply nested blocks and method calls
  raises the call depth limit error instead of exhausting the process stack,
  and plain recursion to the limit uses about half the memory.
- A caught or stored error thrown again from a callback, a dunder, a generator
  or task body, a decorated function or another module keeps the stack trace of
  its first throw on both runtimes; it no longer gains the rethrow path, and an
  error class instance's trace no longer grows with each rethrow.
- `stackTrace()` on a trace with repeated frames returns the same capped
  expansion and `toString()` output on both runtimes, and an error trace that crosses a `__string` or
  iterator chain is built in linear time.
- An isolated `http` or `net` handler copies a module variable the first time
  the request reads or writes it instead of copying every variable when the
  request starts, so a large variable the handler never uses no longer adds
  time or memory to each request.
- With `--disable-vm`, an isolated handler enforces a module variable's
  declared type on assignment, as the VM does.

## 1.53.1

### Added

- `http.serve` and `http.listen` take `webSocketAllowedOrigins`, a list of
  origins such as `https://app.example.com` whose browser pages may open
  WebSocket connections. Upgrades from the server's own host and from clients
  that send no `Origin` are accepted as before; other origins are still
  refused with 403. A malformed entry raises an error when the server starts.
- `llm.conversation(...).run(input, {"stream": true})` sends each model call
  through `chatStream` and reports reply text and reasoning to `onEvent` as
  `text` and `thinking` events while the tool loop runs. A stream that fails
  partway leaves the history as it was before that turn.

### Fixed

- `yaml.stringify`, `toml.stringify`, `xml.stringify`, `msgpack.encode` and
  template rendering crashed the process on a value that contained itself;
  they now throw a catchable error, as `json.stringify` does, and refuse
  values nested more than 512 levels deep.
- `msgpack.decode` could be made to allocate gigabytes by a few bytes of input
  claiming a huge array or map; lengths are now checked against the input and
  nesting is limited to 512 levels.
- `schema.validate` no longer recurses forever when a schema and the value
  both refer to themselves.
- Comparing, copying, freezing, keying or storing a value nested millions of
  levels deep (such as a very long chain of objects) crashed the process. These
  now raise `maximum nesting depth exceeded` past 100,000 levels, and printing
  such a value marks the cut with `[...]`.
- A `__string` or other special method that re-enters itself thousands of
  levels deep uses less than half the memory it did on the VM.
- A generator stepped with `next()` or `done()` and then dropped without
  `close()` kept its body and its memory forever, so a server that did this per
  request grew until it ran out of memory. Once nothing refers to the
  generator its memory is reclaimed; its cleanup still runs only on `close()`
  or when a `for-in` loop leaves it.
- With `shareHandler: true`, the callback of an `http.stream` response or a
  WebSocket upgrade now shares the handler's state on the evaluator, as it
  already did on the VM. Before, the evaluator ran it on a private copy, so a
  connection joined to a shared list or hub was never seen by the rest of the
  program.
- A server's `onError` callback now shares program state on the evaluator, as
  on the VM, so a counter or buffer it updates is visible to the program.
- `page.route` accepts a function handler on the VM; it used to fail with
  "Page.route: (urlPattern, handler) expected". On both backends the handler
  shares program state, so values it records are visible after the page loads.
- `freeze.deep` no longer crashes the process on a value that refers back to
  itself (two instances that point at each other, a list or dict that
  contains itself); the frozen result keeps the same shape.
- A set or dict copied by `freeze.deep` now finds the instances it holds:
  `freeze.deep({item}).contains(item)` used to be `false`.
- `freeze.deep` now freezes dict keys as it freezes set elements; an instance
  used as a key stayed mutable, so the result was not deeply frozen. Two
  distinct instances that become equal keys once frozen raise `ValueError`
  instead of one being dropped.

## 1.53.0

### Added

- Server requests carry `rawPath`, the path as the client sent it and still
  percent-encoded, beside the decoded and cleaned `path`: `/a/%2e%2e/b` has
  `path` `/b` and `rawPath` `/a/%2e%2e/b`. It is the `rawPath` field of
  `http.Request`, the `rawPath` key of the request dict, and `rawPath()` on
  `web.http`'s `Request` and `Context`. Use it to detect encoded tricks, for
  logging, or to verify signatures over the URL as sent; keep routing and file
  access on `path`.
- `net.IpSet.entries()` lists the unexpired entries, sorted by address.
- A package's `tests/` directory is a module root for code that starts there:
  `tests/fixtures.gb` declares `module tally.tests.fixtures;` and test files,
  test helpers and scripts under `tests/` import it by that name. Programs
  that start in `src/`, and `geblang build`, cannot see it.

### Fixed

- On the VM, calling a module's alias of a native class through the module,
  such as `shop.Reply("denied", 403)` where `shop` declares
  `export type Reply = http.Response;`, raised "is not callable". It now
  constructs the class, as on the evaluator.
- A module that both from-imports a class or enum and exports a type alias for
  it (`from leaf import Widget;` with `export type Widget = leaf.Widget;`) no
  longer makes values built through the alias fail their own type: returning,
  assigning or storing `facade.Widget("a")` or `facade.Shade.Dark` where
  `facade.Widget` or `facade.Shade` is declared was rejected as
  "cannot return facade.Widget from ... returning facade.Widget".

## 1.52.1

### Security

- `geblang -m http.server` no longer serves a file through a symlink that
  resolves outside the served directory; such requests get 404. Symlinks that
  stay inside the directory still work.
- Behind a trusted proxy, an `X-Forwarded-For` entry with a port
  (`198.51.100.7:4711`, `[2001:db8::7]:4711`) was skipped, so `clientIp` came
  from an address further left, which the client controls. Such entries are
  now read as the client address, and an entry that is not an address stops
  the walk at the nearest trusted proxy instead of being skipped. A client
  behind a proxy that appends ports could otherwise get past IP allowlists,
  bans and rate limits.

### Fixed

- `geblang -m http.server` decoded the request path a second time, so a file
  whose name contains `%` (such as `a%41.txt`) could not be served, and a name
  containing `?` was cut short. Directory listings now percent-encode their
  links, so names with spaces, `#` or `%` link correctly.

### Added

- `http.server.handler(root)` returns a request handler that serves files under
  `root`, for use with `http.serve` or `http.listen`.

## 1.52.0

### Changed

- On the bytecode VM, an assignment or `++`/`--` used as a statement no longer
  pushes its value only to discard it. Loops that update counters and
  accumulators run 13 to 20% faster, and many call-heavy loops about 10%
  faster. Cached bytecode from earlier releases is recompiled once.
- A loop condition comparing an int local with an int module variable
  (`for (int i = 0; i < n; i++)` with `n` declared at the top level) is now a
  single VM instruction, making such loops up to 15% faster.
- Calling a function value or closure (`let f = add; f(1, 2)`) enters the
  function directly on the VM, about 20 to 25% faster per call.
- Method calls on objects of the calling module, including bound method values
  and inherited methods, enter the method with fewer checks, 3 to 6% faster.
- Constructing objects through their own or a parent constructor enters the
  constructor with fewer checks, about 4% faster.
- Field defaults are copied into a new object in one step after the class's
  first construction, making construction of objects with many defaulted
  fields up to 20% faster.
- Field reads and writes reuse the field position found at each access site,
  making object construction about 5% faster.
- An `instanceof` check that keeps seeing objects of the same class answers
  without walking the class hierarchy again, about 20% faster.
- Repeated calls to functions and methods of another module enter the callee
  with fewer checks, 4 to 6% faster.

## 1.51.2

### Security

- The bytecode cache moved from `.geblang-cache/` in the working directory to
  a per-user directory (`geblang/bytecode` in the user cache directory, mode
  `0700`). Each entry carries a MAC under a per-user key, bound to the source
  file's real path, and an entry that fails the check is recompiled. Before,
  anyone who could write to a project's directory could plant bytecode that ran
  in place of the source, and a cache copied with a checkout was trusted. A
  shared or foreign-owned cache directory disables caching. `geblang cache
  clean` removes the per-user cache; old `.geblang-cache/` directories are no
  longer read and can be deleted. When the user cache directory is missing or
  unusable, the cache and the extracted standard library use a private
  `geblang-<uid>` directory under the system temp directory; if that is
  unusable too, the standard library goes to a temporary directory removed on
  exit, caching is off, and `geblang doctor` says so.
- A `stdlib/` directory in the working directory or any of its parents no
  longer replaces the standard library, and the embedded standard library is
  extracted only into a directory private to the current user.
- `geblang install` checks out the commit recorded in `geblang.lock` instead of
  whatever the tag or branch points to now; `geblang install --update`
  resolves every dependency again and re-pins it. A `geblang.lock` that cannot
  be parsed, or a locked commit that is not a commit id, stops the install.
- `geblang install` rejects dependency names that could leave `vendor/` (such
  as `../x`) and git URLs starting with `-`, and passes URLs to git after `--`.
- `web.http` `Request.cookies()` keeps the first of two cookies with the same
  name, as `Request.cookie(name)` already did, so an injected later cookie can
  no longer replace the real one.
- `DatabaseCacheStore.set` writes with an upsert, so concurrent writers of one
  key no longer fail on the primary key.
- Behind `trustedProxies`, when every address in `X-Forwarded-For` is a trusted
  proxy, `clientIp` is the leftmost address in the header, or the peer's address
  if none parse. It used to be the first entry unchecked, so a client inside a
  trusted range could set its IP to any text.

### Added

- `db.driver(conn)` returns a connection's driver name (`"sqlite"`,
  `"postgres"` or `"mysql"`), as `Connection.driver()` does.
- `auth.withCsrf` and `forms.withCsrf` take an optional `token`, so a page can
  store the CSRF token it rendered into the form. The token must be one
  `csrfToken` issued for this secret.
- `metrics.get(name, labels)` reads one label set of a labelled metric.
- `ndarray.NDArray`, `ndarray.Series`, the `dataframe`, `html` and `hnsw`
  handle types and `random.Generator` can be named in type annotations.
- The `DatabaseCacheStore` and `DatabaseSessionStore` `install()` methods
  create MySQL-compatible tables on MySQL.

### Changed

- Every native function, method and class in the editor catalog was checked
  against both runtimes. Wrong parameter names, optional parameters, arities
  and result types were corrected, phantom functions and methods that do not
  exist were removed, and imprecise `any` results were narrowed, so hover,
  completion and `geblang check` now match what the code does.
- `process.run` and `process.start` accept a command followed by its arguments
  (`process.run("echo", "a")`), as documented. A call to a function with
  several signatures is typed by the signature its arguments select, so
  `http.request(method, url, body)` is a `Response`.
- The `sys.process*` handle functions are in the editor catalog and checked by
  `geblang check`.
- `geblang check` now types native call results: a built-in module function
  (also through a `from` import) or a method on a built-in class whose result
  cannot go into a typed variable, field, return or parameter is an error, as
  is a `void` native's result in a non-nullable target. Method results, built-in
  method results and calls into other modules passed as arguments are checked
  too. Such code already failed with `TypeError` when the line ran; nullable,
  `any` and `let`-bound results are unchanged.
- `io.writeBytes` through a handle is documented as returning the byte count,
  and `reflect.setField` as returning the instance, as both always did.
- `random.Generator` values report `Generator`, not `Random`.
- The `config.parse` docs no longer list `xml`, which was never supported.

### Fixed

- `as int`, `toInt()` and `math.floor`, `ceil` and `round` converted floats
  beyond the int64 range to `-9223372036854775808`; they now return the exact
  integer, and raise `ValueError` for NaN and infinity.
- `for (any x in items)` failed with `cannot assign int to any x`.
- `metrics.get` read `0` for metrics declared with `counter`, `gauge` or
  `histogram`, `snapshot` left them out, and `reset` kept their values.
- An undeclared label key in a metrics call named the wrong key in its error.
- `reflect.hasDecorator(C, "immutable")` returned false on the VM for an
  `@immutable` class imported from another module, or looked up with
  `reflect.class(name)` or `reflect.classes()`.
- A function returned by a native inside a dict printed as `<func <closure>>`
  on the VM instead of `<func>`.
- Closing a process's stdin twice raised an error.
- On the VM, a deferred single-argument `io` call other than `print` and
  `println` corrupted the caller's pending value.
- Assertions called on a directly constructed `test.Test` failed on the VM.
- `collections.length`, `isEmpty` and `contains` rejected `bytes` on the VM.
- The default `random` generator and `random.Generator` handles raced when
  shared by concurrent tasks.

## 1.51.1

### Added

- `geblang test` accepts several files and directories in one run. They run
  in the order given, a file reached twice runs once, and each path finds its
  own `KNOWN_DIVERGENCES.md`.
- `geblang test --filter pattern` selects tests by `Class.method`, or by a
  class or method name when the pattern has no dot. `--class` and `--method`
  now take patterns too, and `--class` can repeat. Patterns are
  case-insensitive globs with `*` and `?`. A run whose filters select no tests
  fails with `no tests matched the filters`.
- `test.run` takes a `filter` option of `Class.method` patterns, and its
  `methods` option now takes case-insensitive patterns. A class with no
  selected tests is not constructed, so its `setupClass` does not run.

### Changed

- An HTTP handler that returns a resource handle such as an `io.FileHandle`,
  directly or as the response `body`, now gets a `500` with the reason on
  stderr; the body used to be the text `<FileHandle>`. Serve files with
  `web.http.serveFile(path)`.
- PostgreSQL options dicts default `sslmode` to `prefer` instead of
  `disable`, matching `postgres://` URLs. Pass `"sslmode": "disable"` to keep
  plaintext connections.
- The process-control docs state that `--allow-process-control` guards only
  `setuid`, `setgid`, `kill` and `signal`, and is not a sandbox: `sys.run`
  can still run programs such as `kill`.
- Calling a function in another module with a list or dict whose element
  types are scalars (such as `list<int>` or `dict<string, string>`) no longer
  scans the whole collection on every call; a 10,000-element list argument went
  from about 14 seconds to under 0.2 seconds per million calls.
- An overriding method must return a type compatible with the method it
  overrides: the same type, a subclass, the non-null form of a nullable type,
  or a member of a union, and anything when the parent returns `any` or
  `void`. Returning a different type, `any` or no declared type under any other
  typed parent is now a compile-time error reported by `geblang check`, `run`,
  `test` and `build`.
  The rule covers static methods, generic parents, parents and interfaces from
  other modules, and interface default methods.
- A class implementing an interface method may now return the non-null form of
  a nullable return type, or any type for an `any` return.
- Breaking: resource handles are opaque typed values, not `int`. `io.open`
  returns an `io.FileHandle`; `db.open`, `db.begin` and `db.prepare` return
  `db.ConnectionHandle`, `db.TransactionHandle` and `db.StatementHandle`;
  `http.listen` returns `http.ServerHandle` and an `http.stream` handler
  receives an `http.StreamHandle`; `websocket.connect` and a
  `websocket.upgrade` handler give a `websocket.WebSocketHandle`; `web.new`
  returns `web.AppHandle`; `sys.start` returns `sys.ProcessHandle`;
  `net.listenTcp` returns `net.ListenerHandle`, the `net` connect, accept
  and UDP functions return `net.SocketHandle`, and `net.serve` puts a
  `net.NetServerHandle` under `handle`; `watch.start` returns
  `watch.WatcherHandle`; `trace.start` returns `trace.SpanHandle`;
  `ext.load` and `ext.connect` return `ext.ExtensionHandle`; `amqp` and
  `kafka` return `amqp.AmqpConnectionHandle`, `amqp.AmqpChannelHandle`,
  `kafka.KafkaWriterHandle` and `kafka.KafkaReaderHandle`. The `handle` field
  of `file.File`, `streams.IOStream`, `proc.Process`, `sockets.Socket`,
  `sockets.Listener`, the `ssh` and `ffi` classes, and the native `db`,
  `http`, `process`, `onnx` and `browser` classes holds a handle of the
  matching type.
  Migration: replace `int h = io.open(...)` with `io.FileHandle h = ...` or
  `let h = ...`, and do the same for the other handles, including fields,
  parameters, return types and `as int` casts. A handle has no numeric value:
  it cannot be compared with a number, used in arithmetic or cast to `int`.
- Each handle type names its module (`io.FileHandle`) in annotations,
  `instanceof` and casts, and `typeof` reports the bare name (`FileHandle`).
- A native function that takes a handle accepts only its own handle type and
  throws `TypeError` for anything else, for example
  `io.read expects io.FileHandle, got int`. `geblang check`, `run`, `test` and
  `build` report a statically typed mismatch before the program runs:
  `cannot assign io.FileHandle to int h`.
- `net.closeListener` accepts only the handle from `net.serve`. Passing a
  `net.listenTcp` listener was silently ignored and left the listener open;
  it is now a `TypeError`. Close such a listener with `net.close`.
- The `json`, `csv`, `yaml` and `xml` readers, `json.write`, HTTP client
  request bodies and the `cli.withContext` stream options accept an
  `io.FileHandle`. An object is read as a file when its `handle` field holds
  one, whatever its class. An HTTP request body given as a file handle or
  stream wrapper is left open for the caller to close.

### Security

- A number can no longer address an open resource. File, database, server,
  socket, process, WebSocket, extension and other handles were plain `int`
  values taken from one small sequential counter, and every function that
  took a handle accepted any integer. A value from input (a JSON field, a
  query parameter, a YAML or database value, a cast) passed where a handle
  was expected could therefore read, write or close a file, connection or
  process the program had open. Handles are now opaque values that only the
  runtime can create, and an `int` is rejected everywhere a handle is
  expected.
- With `authenticate`, an `mcp` HTTP session answers only requests that
  authenticate to the same value as the request that opened it. Another caller
  holding the `Mcp-Session-Id` could use, cancel requests on, or delete the
  session; it now gets `404`.
- `db.Connection` options dicts pass each value to the driver as a single
  value. A PostgreSQL password or database name containing `key=value` text
  could change the host or port, and a MySQL database name containing `?`
  could add driver parameters such as `allowAllFiles`. The same holds for a
  percent-encoded `?` in a `mysql://` URL database name.
- The file session and file cache stores create their directory with mode
  `0700` and their files with mode `0600`. They were world-readable, and a
  session file is named after its session id, so another local user could
  list the ids and take over sessions. An existing directory is not changed.
- `net.cidrContains` matches an IPv4-mapped IPv6 address (`::ffff:10.0.0.1`)
  against its IPv4 form, as `net.IPSet` already did. An allow or deny check
  built on it could be bypassed by writing an IPv4 address in mapped form.
- YAML aliases may expand to at most 100,000 values per document. A
  300-byte document of nested aliases could otherwise make `yaml.parse` or
  `yaml.reader` exhaust memory and kill the process.
- With FFI disabled, the `ffi` memory and symbol functions (`alloc`,
  `readBytes`, `writeBytes`, `cString`, `structGet`, `bytesView` and the
  rest) throw `PermissionError`. Only `dlopen` was gated, so a script could
  read and write any process memory, including the launch-flag settings,
  without `--allow-ffi`. `sizeOf` and `structSize` stay available.
- `crypt.jwtVerify` pins a public key given as `bytes` to its algorithm
  family, as it already did for a string. A bytes PEM key (for example from
  `io.readBytes`) defaulted to HMAC, so a token signed with the public key as
  the HMAC secret verified, and genuine RS/ES/EdDSA tokens failed. PEM keys
  for `jwtSign` and the other PEM functions may now also be bytes.
- `json.reader`, `csv.reader`, `yaml.reader` and `xml.reader` (and their
  `stream` functions) no longer treat a bare `int` as an open file handle, so
  a number from input can no longer make them read a file the program has
  open. Read files with `io.open(path, "r")`, `streams.open(path)` or
  `file.open(path)`.
- A dict passed to `ext.call` is sent to the extension as a handle only when
  the engine created it from an extension result. Before, a dict with a
  `$ext_handle` key built from data could reference an arbitrary extension
  object, on the evaluator only. A handle's `$ext_handle` entry is now an
  opaque value.
- An HTTP server response with a status outside 100-999 is answered with
  `500` instead of dropping the connection, so a handler that echoes a client
  number as its status can no longer be made to cut connections.
- `smtp.message` and `smtp.send` reject a line break in `replyTo` and in any
  other address, a custom header name that is not a valid field name, and an
  attachment `contentType` that is not a valid media type.
  Either could add headers such as `Bcc` from caller data. Headers are written
  in a fixed order.
- The `redis` client sends each argument's length in bytes. It counted
  characters, so a key or value containing multibyte UTF-8 was misframed, and
  text after it could run as a separate Redis command.
- `messaging.stomp` sends `content-length` in bytes and reads a body with a
  `content-length` in full. A multibyte payload containing a NUL could
  otherwise smuggle a second frame to another destination, and a large body
  could arrive truncated. Connection options containing CR, LF or NUL are
  rejected.
- An HTTP server response whose `body` is an `int` is sent as text. Before, an
  integer equal to the handle of a file the program had open (`io.open`)
  streamed that file to the client. The evaluator did this for any integer,
  so a handler returning a client-supplied number could disclose a file; the
  VM did it only when the value was the handle itself.
- An HTTP client request body that is an `int` is rejected with
  `body must be string, bytes, or IOStream (got int)` instead of being read as
  an open file handle and uploaded. Use `withBodyFile(path)`,
  `io.open(path, "r")`, `streams.open(path)` or `file.open(path)` to send a
  file.

### Fixed

- Handle types work inside other types: `list<io.FileHandle>`,
  `dict<string, db.ConnectionHandle>`, `set<...>`, unions such as
  `io.FileHandle|string`, variadic `io.FileHandle ...handles`, fields and type
  arguments accept handles of their kind, and `instanceof list<io.FileHandle>`
  matches. These were rejected, and unions behaved differently on the VM and
  the evaluator.
- Editor completion, hover and `geblang check` now show the types these functions
  really return: the `uuid` functions return UUID strings, and `uuid.v3` and
  `uuid.v5` take the namespace as a UUID string (check rejected one before);
  `collections.take` returns a generator, `collections.partition` returns
  `[matching, rest]`; `re.find`, `re.match` and their `Pattern` methods,
  `io.readLine`, `io.stdinReadLine`, `crypt.jwtVerify`, `reflect.class`,
  `reflect.interface` and `reflect.location` can return null;
  `errors.stackTrace` returns an `errors.StackTrace`; `io.buffer`, `io.memory`
  and the standard streams return `IOBuffer` / `IOStream`; `IOStream.lines()`
  and `Socket.lines()` return generators; `SSHClient.upload` and `download`
  return the bytes transferred; and `Channel.recv`, `Channel.tryRecv` and
  `Option.orNull` are nullable.
- `errors.StackTrace` and `errors.Frame` can be written as types, for example
  `errors.StackTrace trace = e.stackTrace();`.
- On the VM, a native type written with an import alias of its module
  (`import datetime as dt; dt.Instant now = dt.nowInstant();`) is accepted in
  declarations, parameters, fields, typed collections and `instanceof`. The VM
  rejected it with "cannot assign datetime.Instant to dt.Instant" while the
  evaluator accepted it.
- On the evaluator, `reflect.class`, `reflect.interface`, `reflect.function`,
  `reflect.module` and `reflect.classes` work through an import alias
  (`import reflect as r; r.class("User")`) and as function values
  (`let find = reflect.class;`). They failed with "requires evaluator context"
  or "unknown function", while the VM ran them.
- `geblang check` reports a handle passed to a parameter of another type in
  your own functions, methods and constructors, directly or through a `let`
  (`takesInt(io.open(path, "r"))`), and a function from another module whose
  declared handle return is assigned to another type
  (`int n = helper.openFile(path)`). Both failed only when the program ran.
- An error in an `http.stream` handler is logged to stderr as
  `http.serve: stream handler error: ...`. It was discarded, so a failing
  stream ended with an empty body and no log line.
- A PostgreSQL options-dict password or database name containing a quote,
  backslash or space now authenticates; it was split into separate settings.
- `messaging.sqs` `receive()` returns the message body as it was published.
  It returned the XML-escaped text, so a body containing `&`, `<`, `>` or
  quotes, including any JSON payload, arrived corrupted.
- `yaml.reader` accepts an anchor used by more than one alias, and its last
  event after a failure is the `error` event. Before, a reused anchor was
  reported as a cycle and the reader stopped after the first event without
  delivering the error.
- On the evaluator, `ffi` libraries and permissions now carry into async
  tasks and callbacks: a library opened outside a task can be called inside
  it, and `ffi.dlopen` inside a task honours `--allow-ffi`.
- Errors for interface implementations and duplicate overloads are reported in
  source order. Their order, and so the first error `geblang run` shows, could
  change from run to run and differ between the VM and the evaluator.

## 1.51.0

### Changed

- An `int` value now converts to `float` or `decimal` wherever a single value
  of that type is expected: parameters (including defaults and variadic
  arguments), returns, typed variables, fields, and type parameters bound to
  `float` or `decimal`. Previously only integer literals converted and an `int`
  variable was a `TypeError`. Collection elements stay strict: an `int` pushed
  into a `list<decimal>` is still a `TypeError`, and `list<int>` is still not a
  `list<decimal>`. An overload taking the `int` as-is still wins, a
  `float | decimal` target still needs a cast, and an `int` outside float range
  is rejected rather than becoming infinity. Typed callables follow the same
  rule for parameters: a function taking `decimal` fits `func(int): void`. A
  function returning `int` still does not fit `func(): decimal`, and a method
  returning `int` does not satisfy an interface method declared `float` or
  `decimal`. `geblang build --native` reports a diagnostic for an `int` value
  converted this way; integer literals still convert natively.
- A local declared with a type parameter, such as `T held` or `?T held`, is
  checked against the parameter's binding when it is assigned: in a
  `Box<decimal>` method, `T held = "s";` is now a `TypeError`, and an `int`
  converts to the bound `decimal` or `float`. Such locals were not checked.
- Functions, closures that capture local variables, and bound methods passed
  to list, set, dict and string methods such as `map`, `filter`, `reduce`,
  `sortBy` and `search` run faster on the VM: a capturing closure about six
  times faster, a bound method about twice as fast.
- Calls to built-in methods on strings, lists, dicts and other primitive
  values, such as `list.push`, are faster on the VM.
- Constructing objects is faster on the VM: subclasses that call `parent(...)`
  construct about 14% faster, and a list, dict or set field default the
  constructor replaces from its parameters before anything else runs is no
  longer copied first.
- Objects store their declared fields in a fixed per-class layout on the VM,
  so constructing an object is about 15-20% faster and reading or writing a
  field is cheaper.
- Malformed input to `parse` or `parseAs` in `json`, `yaml`, `toml` or
  `xml`, to `csv.parse` or `csv.parseDict`, to `dataframe.fromJson`, or to a
  request or response `json()` throws `ParseError` with `line`, `column` and `offset`.
  `ParseError` now extends `RuntimeError`, so `catch (RuntimeError e)` still
  catches these failures.
- `llm.openai`: `chat` against `https://api.openai.com` uses the Responses
  API, the only way current OpenAI models accept tools. Requests are stateless
  (`store: false`). A custom `endpoint` keeps Chat Completions; the `api`
  option (`"responses"` or `"chat"`) chooses explicitly.
- Responses API results include `blocks`, the reply's output items. Send them
  back as `{role: "assistant", blocks}` to carry the model's reasoning into
  the next turn; `toolCalls` and `{role: "tool"}` messages still work.
- OpenAI `usage.inputTokens` counts uncached input only; cached input is
  reported as `cacheReadTokens`, and `totalTokens` includes it.
- `llm.anthropic` defaults to API version `2026-10-21`. That version rejects
  `temperature` and `topP`, so the client throws if either is set; set
  `apiVersion: "2023-06-01"` to keep using them.
- Anthropic and Bedrock `chat` results include `blocks`, the reply's content
  blocks. Sending them back as `{role: "assistant", blocks}` keeps signed
  thinking blocks intact across tool turns.
- `llm` HTTP errors raise `llm.LlmError`, a `RuntimeError` subclass with
  `status`, `errorType`, `retryable`, `retryAfterMs`, `requestId` and `body`.
  `catch (RuntimeError e)` still catches them.
- `llm` clients retry 408, 409, 429, 5xx and refused or reset connections,
  twice by default, with exponential backoff that honours `retry-after`. Set
  `maxRetries: 0` to turn this off. Timeouts are not retried.
- `llm` usage always has `inputTokens`, `outputTokens`, `cacheReadTokens`,
  `cacheWriteTokens`, `reasoningTokens`, `totalTokens` and `raw` (the
  provider's usage object). Anthropic cache reads and writes, and OpenAI
  reasoning tokens, are now reported.
- `llm` `chatStream` reads streams as standard server-sent events, with a
  blank line ending each event. A server that separates events with single
  newlines is no longer understood.
- The bundled Claude Code skill and the single-page agent reference
  (`AGENTS.md`) are rewritten for this release. They cover every
  standard-library module, add signature cards for the most used modules and
  recipes for common tasks, link each topic to its manual page, and correct
  error classes and examples that did not work. Their examples now run on both
  backends in the test suite.
- `web.http` cookie helpers (`withCookie`, `withCookieOptions`, `deleteCookie`,
  and the `Response` wrapper's `cookie` / `cookieOptions`) add `SameSite=Lax`
  unless `sameSite` is set, and raise `ValueError` for a name that is not an
  RFC 6265 token, a value containing `;`, `,`, whitespace, `"`, `\` or control
  characters, a `path`, `domain` or `sameSite` containing `;` or control
  characters, or a non-integer `maxAge`. Encode cookie values yourself.
- `web.session.withSession` signs an expiry into the session token (`ttl`,
  default 3600 seconds) and sets the cookie with `Path=/`, `Max-Age`,
  `HttpOnly`, `SameSite=Lax`, and `Secure` when the optional `request` is
  HTTPS. `session` reads an expired token, or one written by an earlier
  release without an expiry, as no session.
- `web.auth` CSRF tokens expire (`ttl`, default two hours) and can be bound to
  a value such as the session id: `csrfToken`, `withCsrf` and `verifyCsrf`
  (and the `web.forms` wrappers) take optional `ttl` and `binding` arguments.
  `verifyCsrf` rejects tokens without an expiry, including ones issued by an
  earlier release.
- `web.middleware.cors` and `corsCredentials` take an optional `maxAge` sent
  as `Access-Control-Max-Age` on preflight answers. `corsCredentials` raises
  `ValueError` for origin `"*"`.

### Added

- `mcp` module: Model Context Protocol servers and clients. A typed function
  becomes a tool with its input schema, description and output schema taken
  from its signature and doc comment; a parameter typed `mcp.Context` reports
  progress, sends log messages and sees cancellation. Servers also offer
  resources, URI templates and prompts, speak the `2026-07-28` and
  `2025-11-25` protocol revisions, and serve over stdio (`serveStdio`) or
  Streamable HTTP (`httpHandler` to mount on a route, `serveHttp`), with
  bearer-token authentication and protected-resource metadata.
  `mcp.connect` connects to a server as a child process or by URL, and
  `client.llmTools()` hands its tools to an `llm` conversation.
- `reflect.functionName(fn)` returns the declared name of a function or
  method, and `null` for an anonymous function.
- `llm` request options translated per provider: `effort`, `thinking`,
  `cache`, `toolChoice`, `stop` and `responseFormat`. An option a provider
  cannot honour throws before the request is sent.
- `llm` `extra` (deep-merged into the request body) and `headers` (extra
  request headers, signed on Bedrock) reach the provider unchanged.
- `llm` `timeoutMs` can be set per call, overriding the client's.
- `llm` `chatStream` returns the same result as `chat` (`toolCalls`, `blocks`,
  thinking, usage), so streaming works with tools. The callback still receives
  text; the new `onEvent` option receives typed events (`text`, `thinking`,
  `tool_input`, `block_start`, `block_stop`, `usage`).
- `llm.bedrock` `chatStream` streams Claude models through
  `InvokeModelWithResponseStream`.
- `llm.bedrock` chats with every Bedrock chat model: Claude models keep the
  Anthropic Messages schema, and other models (Nova, Llama, Mistral, Cohere
  and others) use the Converse API, including tools, cache points, images
  and streaming. The `api` option (`"messages"` or `"converse"`) chooses
  explicitly.
- `llm.bedrock` finds AWS credentials without `accessKey` and `secretKey`:
  environment variables, the shared `~/.aws` files (`AWS_PROFILE` or the
  `profile` option), ECS container credentials and EC2 instance metadata
  (IMDSv2). Temporary credentials are renewed before they expire, and
  `region` falls back to `AWS_REGION`, `AWS_DEFAULT_REGION` and the profile.
- `llm.bedrock` `inferenceProfiles()` lists inference profiles, and an error
  for a bare model id that needs one names the profile ids to use.
- `llm.openai` accepts no `apiKey` with a custom `endpoint`, for local
  OpenAI-compatible servers; no `Authorization` header is sent then.
- `llm.anthropic` `countTokens`, Message Batches (`submitBatch`,
  `batchStatus`, `batchResults`, `cancelBatch`) and the Files API
  (`uploadFile`, `fileInfo`, `listFiles`, `deleteFile`, `downloadFile`).
  Batch requests are translated like `chat`, and batch results come back
  in `chat`'s shape. `llm.bedrock` `countTokens` counts Claude requests.
- `llm` tools with a `type` (server tools such as web search, web fetch and
  code execution, or OpenAI's hosted tools) are sent unchanged. Results
  carry the code execution `container` id, and the `container` option sends
  it back when resuming a `"pause_turn"` reply.
- `llm.tools` derives tool definitions from functions: a JSON Schema from the
  parameter types and defaults, descriptions from the doc comment and its
  `@param` lines, and `@llm.tool(name, description)` to override them (also
  under an import alias).
- `llm.conversation(client, opts).run(input)` runs the model and the tools
  it calls until it is done: arguments are validated and converted to the
  declared types, failures go back to the model as error tool results, and
  `maxTurns`, `stopWhen`, `onEvent` and a `price`/`maxCost` budget control
  the loop. History and usage carry across runs.
- A conversation tool dict can carry a `handler`, a
  `func(dict<string, any> args): any` that receives the validated arguments
  dict unconverted, for tools described only by a JSON Schema.
- `llm.fake` is a scripted `Client` for tests (`llm.textTurn`,
  `llm.toolTurn`) that records every request.
- A `{role: "tool"}` message with `isError: true` is sent as a failed tool
  result (`is_error` on Anthropic, `status: "error"` on Converse).
- `models()` includes `contextWindow` and `maxOutputTokens` where the
  provider's listing has them (Anthropic, and the context window from
  OpenAI-compatible servers that list it).
- `llm` `azure` provider for Azure OpenAI: the v1 API by default, deployment
  paths and Chat Completions with `apiVersion`, and an API key or a
  Microsoft Entra ID token (a string, or a function called per request). Endpoint and key fall back to
  `AZURE_OPENAI_ENDPOINT` and `AZURE_OPENAI_API_KEY`.
- `llm` `gemini` provider for the Gemini API: chat and streaming, function
  tools with thought signatures kept in `blocks`, `toolChoice`,
  `responseFormat`, `effort` and `thinking`, image analysis, embeddings, and
  `models()` with context and output limits.
- `llm` `vertex` provider for Vertex AI: Claude models in the Anthropic
  Messages format (with `countTokens`) and other models through
  `generateContent`. Credentials follow Application Default Credentials
  (service account keys, `authorized_user` files, the gcloud file and the
  metadata server), renewed before they expire.
- `llm.LlmError.errorType` holds Google's error status (such as
  `RESOURCE_EXHAUSTED`).
- `http` `StreamResponse.nextEvent()` reads server-sent events as
  `{event, data, id}`, and `nextAwsEvent()` reads AWS event-stream messages as
  `{headers, payload}`, verifying their checksums.

- Typed callables: a function type can spell out its signature,
  `func(int x, string sep): bool`, anywhere a type goes. Functions, arrows,
  bound methods, `__invoke` objects, stdlib functions and native built-ins
  passed, assigned or returned there are checked against it statically and at
  run time, with `instanceof` and `as` using the same rule. A mismatch names
  the passed function's signature: `got func(string): int`.
- An untyped arrow takes its parameter types from a signature-typed slot in
  the same module: an argument, a typed variable or field, a parameter
  default, a `return`, a collection write and an element of a collection
  literal.
- Parentheses group part of a type: `(func(int): int) | string`,
  `A & (B | int)`, `(int | string)[]`, `?(int | string)[]`. An alias of a
  function type can be a union member (`IntFn | string`); it was read as a
  function returning `int | string`.

### Fixed

- A typed declaration whose dict literal spreads another dict, such as
  `dict<string, int> copy = {...counts};` or `list<dict<string, int>> l = [{...d}];`,
  was rejected as if the spread source were a single value. Each spread source
  is now checked against the declared dict type.
- An untyped arrow passed to a list callback such as `map` or `filter` is
  typed when the element type contains `any`, as in `list<dict<string, any>>`,
  or is a union such as `list<int | string>`. These were rejected with
  "arrow parameter needs a type here".
- `reflect.parameters` and `reflect.returnType` resolve imported type aliases
  the same way on the VM and the evaluator. The evaluator reported a
  `from`-imported alias of a class, interface or enum by its local name, and
  the VM reported an imported alias in a return type unresolved.
- An untyped arrow passed to `reduce`, `scan` or `zipWith` is typed when the
  other argument is passed by name, in either order:
  `xs.reduce(initial: 0, combine: (sum, x) => sum + x)` was rejected.
- The body of an arrow whose parameter types are inferred is now checked before
  the program runs, as it is when the types are written: `geblang check`
  accepted `[1].map((n) => n.upper())` and the error appeared only at run
  time, after earlier statements had run.
- An untyped arrow passed to a list method called on the result of another
  list method is typed: `xs.sorted().map((n) => n * 2)` and
  `xs.filter((n) => n > 1).map((n) => n + 1)` were rejected. List methods that
  return the receiver's elements, such as `filter`, `sorted` and `push`, keep
  the element type, so assigning the result to a list of another type is also
  an error before the program runs.
- `llm` AWS credentials treat an empty `accessKey`, `secretKey` or
  `sessionToken` option as not set, so resolution goes on to the environment,
  shared files and instance roles instead of signing with empty keys.
- On API version `2026-10-21`, Anthropic and Vertex AI clients also throw
  before sending when `extra` sets `temperature`, `top_p` or `top_k`; the
  API answered those with HTTP 400.
- `llm.anthropic` `models()` reads every page of the listing; it returned
  only the first 20 models. Entries now include `createdAt`.
- `llm` no longer throws away a reply that stops partway through a tool call.
  The reply keeps its text, usage and blocks; the call's `arguments` is `{}`
  and `invalidArguments` holds the raw text. A conversation answers such a
  call with an error result instead of running the tool.
- On the VM, an error raised by a native class method kept its class but
  lost fields such as `line` or `fields`.
- A function or lambda passed to a list method such as `map`, `filter` or
  `sortBy` ran several times slower than it should in any module that
  declares a class with methods. It now takes the same fast path as in a
  module without classes.
- `llm.bedrock` signs model ids containing `:` (such as
  `meta.llama3-70b-instruct-v1:0`) and ARNs correctly; AWS rejected their
  signatures.
- `llm.openai` `chatStream` follows `chat`'s API choice: on
  `https://api.openai.com` it streams from the Responses API, which current
  models require for tools.
- `llm.openai` sends `maxTokens` to `https://api.openai.com` as
  `max_completion_tokens` (Chat Completions) or `max_output_tokens`
  (Responses); `max_tokens` failed with HTTP 400 on current models. Custom
  endpoints still receive `max_tokens`.
- OpenAI `chat` results include `refusal` when the model declines.
- `llm` `chatStream` reports usage: Anthropic from its stream events, OpenAI
  on `https://api.openai.com`. It was always zero.
- `geblang test` runs test classes declared with `export`. They were skipped
  without a warning, so a file of exported test classes reported no tests.
- An object whose class, a parent class, or its interface type declares
  `__invoke` is accepted as an argument for a `func`, `function` or `callable`
  parameter. Passing one to a function, constructor or method was rejected at
  compile time and by `geblang check`, though it worked as a variable or field.
  On the VM an overload set with both a `func` parameter and the object's class
  now reports the call as ambiguous, as the evaluator already did.
- On the VM, a call to `io.println`, `io.print` or `io.stdoutWrite` used as a
  value, such as an arrow body `(x) => io.println(x)` or
  `return io.println(x)`, failed with "stack underflow" from its second
  call. It now yields `null`, as on the evaluator.
- An untyped arrow passed to a list method is typed when the list comes from
  a method of a class declared in the same module, such as
  `shelf.add("a").all().map((s) => s.upper())`, including through a `let`
  holding the result and inherited methods. It was rejected.
- An untyped arrow over a field of a generic class instance, such as
  `box.items.map((s) => s.upper())` on a `Box<string>`, takes the field's type
  with the instance's type arguments filled in; it failed at run time with
  "expects T". On a generic class written without type arguments it is now
  an error asking for the type.
- A field initializer of a generic class resolves the class's type parameters
  against the instance being built: a function such as
  `func ident = (T item) => item;` checks its argument against `T`, and
  `5 instanceof T` uses the binding, including in inherited and imported
  ancestors. The evaluator rejected every argument with "expects T"; the VM
  accepted any argument and treated `instanceof T` as true.
- In a type that mixes `&` and `|`, `&` binds tighter on both runtimes, as
  documented: `A & B | int` means `(A & B) | int` for parameters, returns,
  fields, variables, collections, `instanceof`, `match` patterns, aliases and
  generic constraints (`<T implements A & B | C>` now accepts a `C`). The
  evaluator read it as `A & (B | int)`, and a call to such a function imported
  from another module was rejected at compile time.
- A union type at the start of a statement, such as `int | string v = 5;`,
  declares a variable. It was a syntax error.
- In a generic method that declares its own type parameter with the same name
  as its class's, such as `func probe<T>(...)` in `class Holder<T>`, the body's
  `list<T>` locals, `instanceof T`, `Wrap<T>(...)` and closures now use the
  method's `T` under `geblang test --runtime=evaluator` and `--disable-vm`, as
  they already did on the VM.
- `web.middleware.cors` and `corsCredentials` answer a CORS preflight
  (`OPTIONS` with `Access-Control-Request-Method`) with `204` and the CORS
  headers; it got the router's `405` or `404` unless an `OPTIONS` route
  existed.
- `web.session.RedisSessionStore.load` rejects a session-id cookie that is not
  a 64-character lowercase-hex id before building the Redis key, and reads a
  stored value that is not a JSON object as no session instead of throwing.
- `web` routing adds `routePath` to each request: the path the router matched
  on, with no trailing slash (except for `/`). A middleware guard written
  against `routePath` also covers `/admin/` and `/admin//`, which the router
  already matched to `/admin`. The raw `path` is unchanged. It is
  `req.routePath` on `http.Request` and `routePath()` on `web.http`'s
  `Request` and `Context`.

## 1.50.1

### Fixed

- `complex.Complex`, `stats.Distribution`, `strbuilder.StringBuilder`,
  `secureRandom.SecureRandomSession`, `http.StreamResponse`, `onnx.Session`
  and `browser.Browser`/`Context`/`Page` can be used as type annotations;
  before, each was rejected with `has no exported type`.
- The editor catalog now names the `strbuilder` handle `StringBuilder`, its
  runtime type, and types the low-level `websocket` connection as the `int`
  handle it is; `web.websocket.Connection` is the connection class.
- `geblang check` reports a call to a method that `process.Result`,
  `process.Process` or an `http` client object does not have, for example
  `r.ok()` instead of `r.isOk()`. Results of `process.run`, `process.start` and
  the `http` constructors are typed as those classes.
- On the VM, calling a missing method on a native result object reports
  `unknown method Result.ok` instead of the misleading `unknown class Result`.
- A native class type written through an import alias (`p.Result` after
  `import process as p;`) is the same type as `process.Result` in
  `geblang check`.
- `sys.homedir()` follows `HOME` (`USERPROFILE` on Windows), like other tools,
  and falls back to the account's home directory only when it is unset.
- `geblang check` and `geblang fmt` skip `vendor/` and hidden directories when
  walking a directory; naming one directly still includes it. An unknown
  `geblang fmt` option is now an error instead of being read as a file name.
- A bundled binary rebuilt in place removes its previous extraction from the
  temp directory on its next start, instead of leaving it for 30 days. Each
  extraction records the path of the binary that last used it; one still
  locked by a running instance is kept.
- A bare name in a `match` case that holds a value (a constant, variable,
  parameter, static constant or imported constant, as in `case RED` or
  `case report.REQUEST_CHANGES`) now matches by equality like a literal. It was
  previously read as a type name and never matched. Unions and or-pattern
  alternates follow the same rule, so `case RED | GREEN` and
  `case "x" | RED | GREEN` work, and a class used as an alternate after a
  literal (`case "x" | Shape`) now matches its instances.
- A `case` name that is neither a type nor a value, or an enum variant the enum
  does not declare, is now an error in `geblang check`, `run`, `test` and
  `build`. It previously compiled and silently never matched.
- A variant with a payload named without a call (`Result.Ok`) is now its
  constructor function on the VM, as it already was on the evaluator; it
  previously failed with "requires arguments".
- An unknown escape in a double-quoted string, such as `\x1b`, `\u0000` or
  `\d`, is now a compile error that suggests `\u{...}` or `\\`. It was
  previously kept as literal backslash text, so code that looked right was
  silently wrong. Single-quoted strings are unchanged.
- `\0` (NUL) and `\'` now decode as documented; they were previously kept as
  backslash text.
- `\$` is now a literal `$` that never starts an interpolation, so `"\${x}"`
  is the text `${x}`. A `\${...}` in a string that also interpolated
  elsewhere was previously interpolated with a stray backslash.
- A string with a bad escape now reports one error instead of a cascade of
  follow-on parse errors.
- A `?:` condition now narrows its branches when the result is assigned,
  returned, yielded or written to a field, so
  `string base = (xdg != null) ? xdg : "/fallback";` is accepted, and so is
  `(name == null) ? "anonymous" : name`. Both were previously rejected as
  `cannot assign ?string to string`.
- `x is null` and `x is not null` now narrow a nullable variable exactly like
  `x == null` and `x != null`, in `if`/`else`, early-return guards and `?:`.

- `cli.style` now throws `ValueError` for an option it cannot apply: an
  unknown colour, an unknown option key, or a style flag that is not a bool.
  A numeric colour or a misspelt key was previously ignored silently.
- `assertThrows` and `assertThrowsOf` accept a class as the callable on both
  backends, asserting that constructing it throws, and both reject a
  non-callable first argument with the same error. On the VM a non-callable
  or a class previously made the assertion pass without running anything; the
  evaluator rejected classes.
- `geblang check` rejects a non-string message argument to `assertThrows` and
  `assertThrowsOf`, such as `assertThrows(ValueError, fn)` with the arguments
  swapped.
- `cli.style` accepts the documented `"default"` colour for `fg` and `bg`; it
  previously threw.

### Added

- `geblang fmt` accepts directories and formats every `.gb` file under them at
  any depth. `geblang fmt --check` lists unformatted files without changing
  them and exits 1 if there are any.
- `cli.isTerminal(stream)` checks `"stdout"`, `"stderr"` or `"stdin"`; with no
  argument it still checks stderr.
- `cli.parseArgs`, `cli.command` and `args.parse` accept attached short-option
  values (`-cVALUE`, `-n5`, `-c=VALUE`) and grouped short flags (`-vx`,
  `-vcVALUE`). These tokens were previously treated as positional arguments.
- `\e` escape for ESC (code point 27), the same as `\u{1B}`.
- `cli.style` `fg` and `bg` accept a 256-colour palette index (`0`-`255`) or a
  `"#rrggbb"` 24-bit colour, as well as a colour name.

## 1.50.0

### Changed

- Long-running programs return memory sooner. Idle VMs kept for
  cross-module calls are released after about 10 seconds without use, and
  the background memory sweeper now checks every 10 seconds (was 30) with a
  16 MB threshold (was 64), skips checks while the program is busy
  collecting, and sweeps on the first quiet checks after a burst. On a small
  web app, resident memory 30 seconds after a 50-client burst fell from about
  160 MB to about 56 MB.
- The VM pools keep at most 32 idle wrapper VMs per call shape and 128 idle
  workers per module (were 64 and 256).
- Wrapper VMs for cross-module callbacks and decorated calls share one copy
  of their module's code instead of each holding its own. On a small web app,
  peak resident memory fell from about 225 MB to about 180 MB under 50
  clients and from about 162 MB to about 140 MB under 10, with unchanged
  throughput.
- A run without a bytecode cache releases the parsed imports used by its
  static checks once the program's imports have loaded, about 33 MB on a small
  web app. A later import re-reads what it needs.
- The 32 MB heap reservation shrinks to 16 MB when the program starts an HTTP
  server or TCP listener, and is released once the program's live data passes
  64 MB. A small web app's peak resident memory under 50 clients fell from
  about 365 MB to about 312 MB, at 3 to 5% lower throughput at that load;
  `GOGC` and `GOMEMLIMIT` still turn the reservation off.
- Each module keeps one prepared function table instead of two, about 1.8 MB
  less on a small web app.
- Native module signature tables, Markdown renderers and locale data are
  built on first use instead of at startup. The `geblang` binary is about
  11 MB smaller (76 MB to 65 MB), and a hello-world script allocates 0.8 MB
  less at startup and peaks about 1.7 MB lower in resident memory.
- A binary that uses its embedded standard library no longer copies the
  whole library into memory at startup to check its cache, about 600 KB less
  allocated per run.

Older releases (1.44.0 through 1.49.1) are archived: see the
[release notes archive](https://github.com/dwgebler/geblang/blob/main/docs/user/18-release-notes-archive.md).
