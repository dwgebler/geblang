# Tooling and examples

One program, `geblang`, runs, checks, tests, formats, documents and builds your
code. This chapter lists its commands and explains those that have no chapter of
their own.

## Command reference

Every `geblang` command, with where it is documented. `geblang help <command>`
(or `geblang <command> --help`) prints each command's flags.

| Command | Purpose | Documented in |
|---------|---------|---------------|
| `geblang <script.gb>`, `geblang run` | Run a script; runtime flags such as `--disable-vm`, `--vm-strict`, `--allow-ffi`, `--restrict`, `--max-time`, `--profile` | [Running Scripts](01-getting-started.md#running-scripts) |
| `geblang -m <module>` | Run a module's exported `main()` | [Module Invocation](#module-invocation) |
| `geblang repl` | Interactive session | [REPL](01-getting-started.md#repl) |
| `geblang check` | Parse, type-check and lint without running | [Static Checks](#static-checks) |
| `geblang test` | Discover and run `*_test.gb` files | [Testing](10-testing.md) |
| `geblang fmt` | Format source files | [Formatting and runtime options](#formatting-and-runtime-options) |
| `geblang doc` | Extract API documentation from doc comments | [Source API Documentation](#source-api-documentation) |
| `geblang build` | Bundle a project into a standalone executable | [Bundling](13-bundling.md#running-geblang-build) |
| `geblang init` | Create a `geblang.yaml` manifest | [Package Manifest](07a-packages.md#package-manifest) |
| `geblang install` | Install a package or all manifest dependencies | [Dependencies](07a-packages.md#dependencies) |
| `geblang resolve` | Show how a module name resolves | [Explain module resolution](07a-packages.md#explain-module-resolution) |
| `geblang bind` | Generate an FFI wrapper module from a manifest | [Generating bindings](stdlib/22-ffi.md#generating-bindings-geblang-bind) |
| `geblang worker` | Run a durable job worker | [Worker entry points](#worker-entry-points) |
| `geblang lsp`, `geblang dap` | Language server and debug adapter | [IDE server transports](#ide-server-transports) |
| `geblang doctor` | Report toolchain and environment problems | [Cache And Diagnostics](01-getting-started.md#cache-and-diagnostics) |
| `geblang cache clean`, `geblang cache stats` | Manage the bytecode cache | [Cache And Diagnostics](01-getting-started.md#cache-and-diagnostics) |
| `geblang completion bash` | Print a bash completion script | [Shell Completion](#shell-completion) |
| `geblang licenses` | Print third-party notices | [Third-Party Notices](#third-party-notices) |
| `geblang --version`, `geblang help` | Version and help | [Command Help](#command-help) |

## Formatting and runtime options

`geblang fmt <file-or-dir> [...]` formats files in place. A directory formats
every `.gb` file under it at any depth, skipping `vendor/` and hidden
directories such as `.git` unless you name them directly. `--check` changes
nothing: it lists the files that are not formatted and exits 1 if there are
any, for CI. `--clean` drops redundant parentheses and flattens multi-line
chains; `--strip-comments` removes comments. Use `--stdin` (or `-`) to read
source from stdin and write formatted source to stdout, without file
arguments:

```sh
geblang fmt src/
geblang fmt --check .
geblang fmt --clean src/main.gb
geblang fmt --strip-comments --stdin < src/main.gb
```

`--vm` is an alias of `--vm-strict`: both require VM execution instead of
falling back to the evaluator. See `geblang help run` for runtime options.

## IDE server transports

`geblang lsp` starts the language server and `geblang dap` starts the debug
adapter. Both use stdin/stdout by default. Both accept these TCP options:

| Option | Effect |
|--------|--------|
| `--tcp` | Listen on `127.0.0.1` and print the bound address to stdout. |
| `--port N` | Bind port N; `0` (the default) chooses an available port. Implies `--tcp`. |
| `--host <addr>` | Bind this host instead of `127.0.0.1`. Implies `--tcp`. Must be a concrete interface address. |

```sh
geblang lsp --tcp
geblang dap --host 127.0.0.1 --port 4711
```

Each server accepts one client connection. TCP clients are unauthenticated;
the debug adapter can evaluate code. Bind another interface only deliberately,
using a trusted interface or tunnel. IPv6 addresses are printed as `[host]:port`.
Wildcard hosts that listen on every interface (`0.0.0.0`, `::`, `[::]` and other
unspecified forms) are rejected with exit status 2; pass the address of the
interface you intend to expose instead.

On every transport the servers accept only `Content-Length` and
`Content-Type` header lines, each up to 4 KiB, and message bodies up to 64
MiB; any other header ends the session, so a web page cannot send them
requests through a browser. A frame the server cannot read (a disallowed
header, a body shorter than its `Content-Length`, or a body that is not JSON)
ends the session with the reason on stderr, prefixed `lsp:` or `dap:`, and
exit status 1. End of input between messages exits with status 0, and so
does a client resetting a TCP connection.

The VS Code extension uses TCP when launching the servers through WSL from
Windows. Its `geblang.serverHost` setting defaults to `127.0.0.1`, using WSL
localhost forwarding. If forwarding is disabled, set it to the WSL interface
address reachable from Windows. The extension refuses to launch the servers when
the setting is empty or a wildcard address. Verify the connection from Windows
after changing the setting.

## Command-Line Tools

Use `cli.parseArgs` for a script's options, or the `cli.command` builders
when you want generated help text; see
[choosing an argument parser](stdlib/13-cli.md#choosing-an-argument-parser):

```gb
import cli;
import sys;

let parsed = cli.parseArgs(sys.args(), {
    "name": {"type": "string", "required": true},
    "verbose": {"type": "bool", "short": "v"},
});

let password = cli.password("Password: ");
```

`cli.command` provides source classes for command/option structure.

## Source API Documentation

Use `geblang doc` to generate API reference material from Geblang source
without executing the program:

```sh
geblang doc examples/api_docs.gb
geblang doc --format json examples/api_docs.gb
geblang doc --out build/api.md src
```

The command parses `.gb` files, reads docblocks, and emits declarations for
functions, classes, interfaces, type aliases, and enums. It also includes
decorator metadata, generic parameters, inheritance, class fields, class
methods, static methods, and interface method signatures.

When a file contains `export`, only exported declarations are included. This
matches package documentation expectations: private helpers can keep docblocks
for maintainers without appearing in public API output. In scripts or examples
with no `export` statements, all top-level documentable declarations are
included.

Doc comments immediately before `export` are attached to the exported symbol,
so this is valid API documentation syntax:

```gb
## Lists users for an API endpoint.
@route("GET", "/users")
export func listUsers(): list<string> {
    return ["Ada"];
}
```

Use JSON output for editor integrations, framework discovery tools, or custom
documentation pipelines. Use Markdown output when you want a quick reference
file that can be checked into project docs or converted by another site
generator.

## Static Checks

Use `geblang check` in editors and CI to validate code without executing it:

```sh
geblang check src/
geblang check --json src/
geblang check --no-lint src/
geblang check --strict src/
geblang check --restrict pure src/
```

The checker parses files, runs semantic analysis, validates imports through the
normal module resolver, verifies declared module names resolve back to their
files, reports duplicate module declarations across a checked directory, and
reports lint warnings such as unused imports and unreachable statements.

With `--restrict pure` (and `--grant <group>`), or when `geblang.yaml` or
`GEBLANG_RESTRICT` asks for [restricted mode](17a-security.md#restricted-mode),
it also reports denied imports, calls and `embed(...)` as errors.

An import named only inside a reflection lookup counts as used. That covers
a string literal such as `reflect.function("shapes.area")`, and a lookup whose
name is computed, such as `reflect.function(name)`, when the file spells out a
`"shapes.member"` string somewhere: the import is used if any qualified string
literal in the file starts with its name.

Some imports are needed only for their effect of loading a module, for example
so a framework that scans loaded classes can find the classes it declares.
Nothing in the importing file names them, so `check` reports them as unused.
Put an `@allowUnusedImports` tag in the file's leading doc block to turn off
the unused-import warning for that file:

```gb
/**
 * Wires the application's controllers and handlers.
 * @allowUnusedImports
 */
import io;

io.println("controllers loaded");
```

The tag counts only at the start of a doc line in a `/** ... */` block before
the file's first statement. It affects only unused-import warnings in that
file; every other check and lint rule still runs, and so does the warning in
every other file.

It also performs cross-module symbol resolution: a `module.member` access or
`from module import name` is an error when the module does not export that
name. This works for both built-in modules and your own modules across a
multi-file project, so a typo like `io.foobar()` or an outdated API call is
caught before you run anything:

```sh
$ geblang check app.gb
app.gb:2:4: error[import]: io has no exported member foobar
```

Member checks resolve relative to each file and follow local scope, so a local
variable that shadows a module name (for example a list called `errors`) is not
mistaken for the module.

The same resolution covers methods on your own classes: calling a method that
does not exist on a typed instance's class - across its parent chain and
implemented interfaces, including classes imported from other modules and the
classes of standard library modules written in Geblang, such as
`sockets.Listener`, `strings.StringBuilder` and `cli.widgets.ProgressBar` - is
an error:

```sh
$ geblang check app.gb
app.gb:6:3: error[semantic]: Circle has no method bogus
```

The method check is conservative to avoid false positives: it stays silent when
the receiver's type is not a statically known class, when the class (or any
ancestor) defines `__call`, when the class carries decorators that may inject
members, or when any part of the hierarchy cannot be resolved.

Calling a method on a method that was not called, such as
`box.addr.split(":")` where `addr` is a method, is an error under the same
conditions: `box.addr` is a `func` value, whose only method is `__invoke`
(`box.addr.__invoke()` calls it). Write `box.addr().split(":")`.

Calls into your own modules are checked against the called function's or
constructor's parameters - `mod.f(...)`, `mod.Class(...)` and names brought in
with `from mod import f`:

```sh
$ geblang check app.gb
app.gb:4:18: error[semantic]: prices.format expects decimal for parameter 'amount', got float
```

A function or constructor with several overloads reports
`no matching overload for prices.format: got (float)` instead.

This check is conservative too. A parameter typed with one of the other
module's classes or interfaces is checked only when the calling file can name
that type (through `import prices` or a `from` import); otherwise it accepts
anything. Aliases declared in the other module are expanded. It skips calls with
spread arguments, arguments whose type isn't statically known (or is
`any`), variadic functions, generic parameters, decorated functions and classes,
and subclasses that inherit their constructor. An `int` is accepted for a
`float` or `decimal` parameter, as at run time.

Argument checks apply to a call wherever it appears, not only as a statement
on its own: a `let` or assignment initialiser, another call's argument, a
`return` value, a condition, a `${...}` interpolation, a method or constructor
argument and a closure body are all checked the same way, and each diagnostic
points at the offending argument's line and column. That includes the element
and type-argument cases the compiler cannot see on its own, such as passing a
`list<int>` where `list<string>` is expected or a `Box<int>` where
`Box<string>` is expected:

```sh
$ geblang check app.gb
app.gb:9:11: error[semantic]: f expects Box<string> for argument 1, got Box<int>; generic class type arguments are invariant
```

Arguments to your own functions and constructors are checked as method
arguments are: a `typeof` result, an enum variant, a class or function passed
by name, or a field whose type the parameter cannot take is an error.

```sh
$ geblang check app.gb
app.gb:5:6: error[semantic]: take expects string for parameter 's', got Type
```

Calls to nested functions, declared inside a function or block, are checked
the same way, including calls to a sibling declared later in the block: a
wrong argument count, an unknown named argument or a wrong-typed argument is
an error. Decorated nested functions are not checked, since the decorator can
replace the signature.

For an overloaded function, such an argument that no overload can take is
an error:

```sh
$ geblang check app.gb
app.gb:9:1: error[semantic]: no matching overload for take: got (Type)
```

These checks also run inside class method and constructor bodies, not just
top-level and free-function code. Inside a method, `this` is typed as the
enclosing class, so member access and argument types on `this.field` and on
typed locals are validated, and a `return` expression is checked against the
method's declared return type.

Calling a method on `this` that the class does not have is a warning, not an
error, because a subclass may provide it. It catches mistyped assertions in test
classes too:

```sh
$ geblang check math_test.gb
math_test.gb:6:14: warning[semantic]: MathTest has no method assertEqauls; declare it @abstract if only subclasses define it
```

When only subclasses define the method, declare it
[`@abstract`](06b-decorators.md#abstract) on the class, or write
`(this as any).step()`. The arguments of a method that does exist are validated.

Reading or writing a field that the class does not declare is reported in the same
way:

```sh
$ geblang check app.gb
app.gb:4:35: warning[semantic]: A has no field warned; declare it in the class if only subclasses define it
app.gb:7:14: error[semantic]: A has no field wrong
```

It is an error when the value is certainly of that class, such as `let a = A();`, and
for enum and built-in values. It is a warning on `this`, and on a parameter or any
other variable that could hold a subclass. Nothing is reported when a subclass that
the file can reach declares the field, or when the class has a `__get` method (`__set`
for a write). The program still starts, and throws when it reaches the line.

Calls on an object that a function returned are checked too. When every
`return` in the function constructs the declared class, as in
`func make(): Box { return Box(); }`, both the method name and the arguments are
checked. The class may be one the checked file imports. Calls are not checked when
the function itself is imported and its own file imports the class. Any other
function may return a subclass with more methods or parameters, so give the
variable a type to have its calls checked:

```gb
Shape shape = pick();
```

A typo on a built-in type's method - for example `"x".fooBar()` or
`(42).nope()` - is also an error, checked against the authoritative
built-in method set for each type:

```sh
$ geblang check app.gb
app.gb:1:5: error[semantic]: string has no method fooBar
```

So is calling a built-in method with an argument count it does not accept,
when the receiver's type is known:

```sh
$ geblang check app.gb
app.gb:2:10: error[semantic]: string.substring does not accept 0 argument(s); expected substring(start, [end])
```

A method called on the name of a built-in type or function, such as
`datetime.Instant.now()` or `math.sqrt.round()`, is an error: these have no
static methods. So is a method that an object from a built-in module does not
have, for `db.Connection`, `db.Transaction`, `db.Statement`, `db.Rows`,
`http.Request`, `http.Response`, `net.IpSet`, `re.Pattern`, `re.RegexSet`,
`pcre.Pattern` and the objects of `process` and the HTTP client:

```sh
$ geblang check app.gb
app.gb:3:28: error[semantic]: datetime.Instant has no method now
app.gb:5:6: error[semantic]: db.Connection has no method fetch
```

A program with one of these calls still starts, and throws when it reaches the
call.

The result of a call is checked too, written as a chain or held in a `let` that
is never reassigned, when its type is certain:

- a built-in type returned by a built-in method, such as
  `words.map((w) => w.length()).size()` or `prices.keys().size()`;
- a built-in type or object returned by a built-in module, such as
  `datetime.nowInstant().toIso()`;
- a built-in type a function or static method declares to return, or a method
  called on an object created in place, such as `Tag().text().toUpper()`;
- a built-in type a method declares to return, such as `this.totals().size()`, unless a
  subclass that the file can reach returns something else;
- a class instance from a function whose every `return` calls that class's
  constructor directly, such as `pathlib.of("a.txt").nope()`.

```sh
$ geblang check app.gb
app.gb:2:36: error[semantic]: list has no method size
```

A function that declares a class may return a subclass, so any other class
result is not reported: after `func pick(): Shape { return Circle(); }`,
`pick().radius()` is accepted and runs. Results of decorated, `async` and
generic functions, unions, and calls with named or spread arguments are not
checked either.

A receiver typed `any` is checked only when the program runs. These checks
apply wherever the call appears, including conditions, ternaries, string
interpolation, comprehensions, match arms, and closures.

The argument count of a call to a method, an imported function, or an
imported constructor is checked even when an argument is typed `any`: an `any`
argument picks its overload when the program runs, but no overload takes the
wrong number of arguments. The assertions a test class inherits from
`test.Test` are checked the same way, so `this.assertTrue(ok, "message")` is
reported (use `this.fail(message)` for a failure message).

A call to a built-in module function is checked against the types of its
parameters when an argument's type is known: a literal, a typed variable or
field, or a call with a declared return type. The call is an error when no
form of the function accepts it, and the program does not run on either
runtime:

```sh
$ geblang check app.gb
app.gb:4:4: error[semantic]: io.readText expects string for parameter 'path', got int
```

Numbers convert where the function converts them, so an `int` or `decimal`
passes for a `float` parameter, and `null` passes for a parameter with a
default. An argument typed `any`, an argument whose type is not known, and a
parameter typed as a built-in class such as a database connection are checked
when the program runs. Named arguments are matched by name. Calls through a
`from` import or a function value are checked when the program runs.

Resource handles (see "Resource Handles" in the standard library index) are
checked wherever their type is known:

- the result of a native that returns a handle, such as `io.open`, passed to a
  native, function, method or constructor parameter, either directly or
  through a `let` variable, or assigned to a typed variable;
- a call to a function in another module whose declared return type is a
  handle, assigned to a typed variable;
- a variable, parameter or field declared with a handle type.

```sh
$ geblang check app.gb
app.gb:8:10: error[semantic]: takesInt expects int for parameter 'n', got io.FileHandle
```

Other call results are checked by their declared or documented type: a
built-in module function such as `json.stringify` (also through a `from`
import), a method on a built-in class such as `re.Pattern`, a built-in method
such as `"abc".upper()`, and a function or method in your code or another
module. Such a result is an error when it is assigned to a typed variable or
field, returned from a function with a declared return type, or passed to a
function, method, constructor or native parameter that cannot take it:

```sh
$ geblang check app.gb
app.gb:5:18: error[semantic]: cannot assign string to int count
app.gb:6:10: error[semantic]: takesInt expects int for parameter 'n', got string
```

A native documented as `void` returns `null`. A nullable result, such as the
`?string` from `re.find`, is accepted where its type without the `?` is, as a
nullable variable is, and raises `TypeError` when the program runs if it is
`null`. A result typed `any`, a native whose result depends on more than its
argument count, and a `let` bound to a call stay untyped. These, and any value
that arrives through `any`, are checked when the program runs, and a mismatch
raises `TypeError`.

Passing arguments to a class that declares no constructor is an error too,
since both runtimes reject it. This covers a subclass of a class in another
module and an imported constructor-less subclass. The check stays silent when
a built-in ancestor such as an error class may take the arguments, when an
ancestor cannot be resolved from source, and for decorated classes such as
dataclasses.

Calling a function that is not defined - not a top-level function,
imported name, class constructor, in-scope variable, or built-in - is an
error as well:

```sh
$ geblang check app.gb
app.gb:1:1: error[semantic]: unknown function "notAThing"
app.gb: error[type]: line 1:1: unknown bytecode function notAThing
```

`geblang run` stops on the same error before the program starts, giving its
position the way compile errors do; an error inside an imported module is
prefixed with `module NAME:`.

```sh
$ geblang run app.gb
line 1:1: unknown function "notAThing"
```

A bare type name in an annotation - parameter, return, field, variable, generic
argument, nullable, union, catch clause, or `as` cast - that resolves to no
known type (primitive, declared class, interface, enum, type alias, in-scope
generic type param, or built-in error class) is an error, at both check and
compile time, so a typo in a type hint is caught before you run:

```sh
$ geblang check app.gb
app.gb:1:8: error[semantic]: unknown type "Reqeust" in parameter req of function handle
```

A module-qualified type name (`mod.TypeName`) whose module is a resolved import
but does not export that name is also flagged, by `geblang check`:

```sh
$ geblang check app.gb
app.gb:8:13: error[type]: image has no exported type NopeType
```

Checking a file also checks the project modules it imports, directly or
through other modules, because running the file loads them. This includes an
`import` inside a function, method or block, which loads when that code runs.
Such an import of a module that cannot be found is an error at that import, in
the checked file and in the project modules it imports, although the program
runs until it reaches it. Inside a `try` body that has a `catch` it is not
reported, so a program can look for an optional module that way.
An error inside an imported module (a parse error, an inheritance cycle, a
wrong-kind `extends`, a method that does not exist) is reported at its own file and line, once even when
several checked files import that module, and makes `check` exit non-zero.
An imported module's own imports resolve as they do when the program runs:
from the module's directory, then the importing file's search paths, so a
module in `lib/` can `import lib.other` when the entry file sits above `lib/`.
When an imported module does not parse, only its parse errors are reported:
uses of that module in the importing file are not checked against the partial
parse, so no misleading follow-on errors appear. Only errors are reported for
imported modules; their warnings appear when you check those files
themselves. A circular import between project modules is an error at the
import that closes the cycle; an `import` inside a function never closes a
cycle, because it loads lazily:

```sh
$ geblang check main.gb
cb.gb:2:1: error[import]: circular import detected for ca (ca -> cb -> ca)
```

Standard library modules are not descended into. The modules of package
dependencies (path, git or workspace dependencies in `geblang.yaml`) are not
analyzed, but a dependency module the checked file reaches through its imports
that does not parse is reported at its own file and line, because running the
file would fail on it. A same-module test file (`module X;` in `x_test.gb`)
whose module does not parse reports that module's parse errors instead of
checking the test against nothing.

The language server reports the same parse failures in the importing file, at
the import that reaches the broken module, worded as the runtime error a lazy
import raises (`parse module NAME: FILE:LINE:COL: MESSAGE`).

`--no-lint` hides the warnings of the lint rules and keeps every error: parse,
semantic, import and module layout. JSON output includes `severity`, `rule`, `file`,
`line`, `column`, and `message` fields so tools can route errors and warnings
separately.

### What an error means versus a warning

`geblang check` follows one contract so its result lines up with the rest of
the toolchain:

- An **error** is code both execution backends reject. Anything `geblang
  check` reports as an error also fails `geblang test`, `geblang run`, and
  `geblang build`. Fix errors before running anything.
- A **warning** is advisory and never changes whether code runs. By default a
  warning does not affect the exit code; pass `--strict` to make warnings exit
  non-zero in CI.

One warning rule bridges the two execution backends. Geblang runs on a
bytecode VM (`geblang run`, `geblang test`, `geblang build`) and keeps a
tree-walking evaluator as a compatibility path (`--disable-vm`,
`geblang test --runtime=evaluator`). When a construct runs on the evaluator
but the bytecode VM cannot build it yet, `geblang check` reports a
`vm-unsupported` warning instead of an error:

```sh
$ geblang check app.gb
app.gb: warning[vm-unsupported]: bytecode compiler does not support <construct> yet
```

The code is valid and runs under the evaluator, so this is not an error.
`geblang run` and binaries from `geblang build` fall back to the evaluator for
it automatically (`geblang build` prints a warning; `geblang run --vm-strict`
fails instead of falling back). Its tests need
`geblang test --runtime=evaluator` (or a documented `# @vm-divergence`
annotation), because `geblang test` does not fall back.

Every **error** is rejected by both backends before any code runs. The
evaluator runs the same static checks as the bytecode compiler when it loads
the entry file and each imported module, so a type error in a function that is
never called (`takesInt("s")` against `func takesInt(int x)`) stops
`--disable-vm` and `geblang test --runtime=evaluator` with the same message and
position as `geblang run`. An imported module is checked once and the result is
kept in the bytecode cache, so later runs on either backend skip the work.

A `match` over an enum that omits a variant and has no `default` is reported as
`match-nonexhaustive`, naming the missing variants:

```sh
$ geblang check app.gb
app.gb:5:12: warning[match-nonexhaustive]: match on enum 'Color' is not exhaustive: missing Blue (add the missing case(s) or a 'default:' case)
```

It is a warning, not an error: the code still runs and throws `MatchError` only
if an unhandled value reaches the match. See chapter 4 for the exhaustiveness
rules (guards do not count as covering a variant).

Calling `async.sleep`, `async.all`, `async.race` or `async.timeout` as a
statement without `await` is reported as `discarded-task`. Each returns a task
whose only purpose is to be waited on, so dropping it means the program does
not wait at all:

```sh
$ geblang check app.gb
app.gb:4:7: warning[discarded-task]: async.sleep(...) returns a task that is never awaited, so nothing waits for it; write await async.sleep(...)
```

Starting work with `async.run(...)`, or calling an `async` function, without
`await` is not reported: that is the fire-and-forget form, and the task still
runs.

A module-qualified decorator on a function, method or class that names a
decorator-shaped function of that module is reported as `decorator`, because
the qualified form is metadata and never calls the function (see chapter 6):

```sh
$ geblang check app.gb
app.gb:3:1: warning[decorator]: @aspects.logged is metadata only and never calls aspects.logged; use `from aspects import logged` and @logged to apply it
```

A built-in type from a module, such as `Request`, used without importing it is
reported as `ambient-type`. The message says what to write for the imports the
file already has:

```sh
$ geblang check app.gb
app.gb:3:13: warning[ambient-type]: Request is http.Request; add 'import http;' and write http.Request
```

The code still runs, but `--strict` fails on it. Editors using the language
server offer the change as a quick fix. A class, alias, import or type
parameter of your own with that name anywhere in the file turns the warning off
for the name (see [Selective imports](07-modules-packages.md#selective-imports)).

## Bare Builtins

These functions are available without an import, on both execution backends:

| Builtin | Purpose |
|---------|---------|
| `typeof(value)` | The value's type, as a type value. See [Reflection](17-reflection.md). |
| `range(start, end[, step])`, `range(n)` | An inclusive list of integers: `range(0, 3)` is `[0, 1, 2, 3]`; `range(n)` is `range(0, n)`. See [Control flow](04-control-flow.md). |
| `zrange(start, end[, step])`, `zrange(n)` | The exclusive form: `zrange(0, 3)` is `[0, 1, 2]`; `zrange(n)` starts at 0. |
| `assert(condition[, message])` | Raise `AssertionError` when `condition` is false. See [Errors](08-errors.md#the-assert-builtin). |
| `parent(args)` | Call the parent class's constructor from a constructor. See [Classes](06-classes-interfaces.md). |
| `dir(value)` | The sorted list of member names on a value: methods, plus fields and statics on a class, variants on an enum. See [Reflection](17-reflection.md#dir-the-lightweight-companion). |
| `dump(value)` | A type-annotated debug string for a value. |
| `embed(path)` | Read a file at compile time into a string or bytes constant. See [Compile-Time File Embedding](13-bundling.md#compile-time-file-embedding). |

```gb
import io;

io.println(dir([1, 2, 3]));   # ["all", "any", "append", ...]
io.println(dump({"a": 1}));   # dict{string("a"): int(1)}
io.println(dump([1, "x"]));   # list[int(1), string("x")]
```

A call of `typeof`, `range`, `zrange`, `assert`, `dir` or `dump` always runs the builtin,
even where your program has a function, closure or imported function with that name.
`geblang check` warns about such a call. Choose another name, or import the function with
`as`. Methods and members of a module, such as `chart.range(3)` or `shapes.dump(s)`, are
not affected. The name `embed` is reserved: declaring or importing it is an error.

`dir()` with no argument lists the names in the current scope and is available
only in the REPL/evaluator.


## Module Invocation

Executable modules export `main(args)` or a parameterless `main()` and can be
launched with `-m`:

```sh
geblang -m app.cli --name Ada
geblang -m http.server 8080
```

This is useful for source-stdlib utilities and package-local tools because it
uses normal module resolution instead of requiring a wrapper file.

## Documentation Website

The reference manual website is generated from `docs/user/*.md`, configured
source API documentation roots, and curated runnable examples from
`docs/examples/`:

```sh
make docs
```

Static HTML is written to `docs/site/`. Open `docs/site/index.html` in a
browser or serve the directory with any static file server. By default,
`make docs` also parses `stdlib/` and adds generated API pages under
`docs/site/api/`. It also parses structured file docblocks from
`docs/examples/**/*.gb` and adds example source pages under
`docs/site/examples/`.

Every generated page has a search box in the navigation bar (press `/` to focus
it). The search index is built into the output directory alongside the pages,
so search works offline and when the files are opened straight from disk, with
results linking to the matching section.

Override the generated API inputs when building project-local docs:

```sh
make docs DOCS_API_SRC="src examples/api_docs.gb"
```

Override the examples tree when building docs for another project:

```sh
make docs DOCS_EXAMPLES_SRC="docs/examples"
```

## Command Help

Use top-level help to list commands:

```sh
geblang --help
geblang help
```

Every command also supports local help with usage examples:

```sh
geblang test --help
geblang check --help
geblang build --help
```

## Shell Completion

Enable bash tab-completion for subcommands:

```sh
source <(geblang completion bash)
```

Add that line to `~/.bashrc` to make it permanent. With completion
enabled, `geblang li<tab>` completes to `geblang licenses`; the first
argument completes against the subcommand list and later arguments
complete filenames. Regenerate after upgrading so the command list
stays current.

## Third-Party Notices

`geblang licenses` prints the assembled third-party attribution text.
On an interactive terminal it pages the output through `$PAGER` (falling
back to `less -R`, then `more`); when piped or redirected it writes
plain text, so `geblang licenses > NOTICES.txt` works unchanged. Use
`--no-pager` to force plain output on a terminal.

## Standalone Executables

Use `geblang build` to package a Geblang application as a self-contained
binary that needs no Geblang installation on the target machine:

```sh
geblang build --entry myapp.main --out ./dist/myapp [<package-dir>]
```

The output binary embeds all source modules and precompiled bytecode. See the
[Bundling chapter](13-bundling.md) for the full package layout, how bundling
works, and complete examples.

## Docker Binary Build

Build a distributable binary and bundled stdlib through Docker:

```sh
make docker-build
```

The target writes:

```text
build/geblang
build/stdlib/
```

This build path only requires Docker and `make` on the host. It is intended for
reproducible binary builds and release packaging. Local development can use
`make build` instead.

To build both the binary and the VS Code extension together:

```sh
make compose-build
```

To build only the VS Code extension:

```sh
make vscode-build
```

See [VS Code Extension](14-vscode-extension.md) for full installation and usage
details.

## Example Scripts

Useful examples:

```sh
geblang examples/core.gb
geblang examples/functions.gb
geblang examples/classes.gb
geblang examples/generics.gb
geblang examples/generators.gb
geblang examples/collections_module.gb
geblang examples/api_docs.gb
geblang examples/markdown.gb
geblang examples/async/file.gb
geblang examples/async/io.gb
geblang examples/async/http.gb
geblang examples/async/sockets.gb
geblang examples/async/streams.gb
geblang examples/async/network_engine.gb
geblang examples/source_web_router.gb
geblang examples/web_decorators.gb
geblang examples/expense_tracker/src/main.gb
```

`examples/http_server.gb` starts a blocking HTTP server on
`127.0.0.1:8080`.

## Project Commands

```sh
make build
make test
make docs
make docker-build
make clean
```

Use `geblang init --name package.name` to create a package manifest.

## Claude Code Skill

The toolchain ships a Claude Code skill that equips Claude to author and operate
Geblang: the language idioms and gotchas, the standard-library surface, and the
`geblang` CLI (run, test, check, fmt, build, doc). It is bundled at
`.claude/skills/geblang/` as a top-level `SKILL.md` plus reference files for the
language, the stdlib (every module, with signature cards for the most used),
the toolchain, and complete recipes for common tasks. Every example in it runs
on both backends in the toolchain's test suite, and it links each topic to its
page in this manual. The same content on one page is
[Geblang for AI agents](AGENTS.md).

Claude Code discovers it automatically as a project skill when you open a
checkout of the toolchain repository. To make it available in any project, copy
it into your user skills directory:

```sh
cp -r .claude/skills/geblang ~/.claude/skills/geblang
```

The skill directs Claude to check the installed toolchain first (`geblang
--version`, `geblang help`, `geblang doc`, `dir(module)`) and this manual second,
rather than guessing, so it stays accurate against your installed version.

## Worker entry points

`geblang worker --entry app.worker` resolves an application module and calls its
exported `main(list<string> args): int`. Build its Queue/Worker/Scheduler there
and return `jobs.cli(worker, scheduler, args)`. The same module can be bundled
with `geblang build --entry app.worker --out worker-app .`. Worker arguments
include `--once`, `--max-jobs N`, `--queue NAME`, `--job NAME`, `--concurrency N`,
`--scheduler-only`, `stats --format json`, and `dlq list|retry|purge`. The bootstrap
owns configuration; no database is inferred by the command.

Options that `geblang worker` does not know go to the program. When the program
has an option of the same name as one of Geblang's, such as `--max-time` or
`--grant`, write it after `--`, which is not passed on itself:

```sh
geblang worker --entry app.worker -- --max-time 3600
```

See the
[jobs reference](stdlib/40-jobs.md) for migration and shutdown semantics.
