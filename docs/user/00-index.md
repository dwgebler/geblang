# Geblang Reference Manual

Geblang is a general-purpose scripting language implemented in Go.

Inspired by PHP and Python (and a little bit of Go), Geblang aims to offer the simplicity and ergonomics
of those languages while making static typing, generics, async programming,
runtime metadata and modern tooling part of the core language and standard
developer experience.

To that end, Geblang combines features that will feel familiar to developers
from both ecosystems.

Features inspired by PHP include:

- C-style, curly brace syntax; no significant whitespace
- Single inheritance, multiple interfaces
- A web-first feel, with tooling and standard-library support for HTTP APIs and web apps
- A familiar set of application-focused functionality in the standard library
- Practical request/response, session, routing, database, Redis, mailer and filesystem modules
- Familiar class-based application structure for services, controllers, handlers and domain objects
- Magic methods for callable objects and property access patterns
- Simple deployment for scripts, CLI tools and web applications
- Developer ergonomics aimed at everyday application work

Features inspired by Python include:

- First-class objects for all types
- Built-in dict, list and set types
- Simple module resolution based on source paths
- Aspect-oriented programming with decorators
- Operator overloading via magic/dunder methods
- Clear, readable syntax with low boilerplate
- List and dict comprehensions
- REPL-first exploration and tooling
- Exceptions and custom error classes for structured failure handling
- A batteries-included standard library philosophy
- No private, protected, public modifiers
- Immutability via `freeze` module and `@immutable` decorator for classes

Other features offered by Geblang as core language or first-party tooling include:

- Static typing with type inference, plus the special `any` type for intentionally dynamic values
- Function and method overloading - multiple signatures of the same name, resolved by argument count and type at call time
- Generics with type checking and runtime reflection, including `instanceof T` checks
- Runtime type metadata via `typeof`, type values and reflection APIs
- Native async/await and generators as core syntax, backed by goroutines (tasks run in parallel on the Go scheduler, not a single-threaded event loop)
- Built-in bundling of Geblang programs into distributable binaries containing the interpreter, stdlib,
  application and dependency packages
- First-party LSP, debugger, formatter, linter/static analysis and documentation tooling
- Bundled Visual Studio Code extension for syntax highlighting, stdlib autocomplete and step debugging.
- A language design that keeps PHP/Python-style productivity while making types, metadata, packaging and
  tooling coherent from the start

Compared with TypeScript on Node, Geblang is not a typed layer over another
dynamic runtime: types, generics, reflection metadata, async execution,
decorators, the standard library and bundling are all part of one
language/runtime contract rather than erased at compile time or delegated to a
separate JavaScript platform. See the dedicated comparison below for what that
means in practice for HTTP services.

## Repository

Geblang is open source under the MIT License. The repository is at https://github.com/dwgebler/geblang

## What Geblang Is For

Geblang is designed for:

- Scripts that can grow into maintainable applications
- CLI tools, automation and developer utilities
- HTTP APIs, web apps and practical web services
- Data processing, file transformation and integration jobs
- Things you'd write in PHP or Python but where you want the language benefits of static types
- Applications that want to leverage runtime metadata
- Projects that should be easy to run, test, bundle and deploy

## Philosophy

Geblang aims to offer the same simplicity for developers of languages like PHP and Python while
adding the static guarantees those ecosystems often have to recover later with
community-driven conventions, frameworks or third party static analysis tools. 

Geblang was designed from the start to deliver the web-first benefits of PHP without being
constrained by some of the historical design decisions that have held PHP back. 
Common web, CLI, data, Redis, database, HTTP, socket, Markdown, and serialization tasks are available
out of the box. The goal is to provide enough well-typed building blocks that small applications can
stay small, and larger applications can build clear framework layers on top.

Geblang favors explicitness at module and API boundaries. Imports name the
module being used, user modules export their public surface deliberately, and
type hints document the values an API expects. Dynamic features exist, but they
are intended to work with typed code rather than replace it.

Two disciplines run through the implementation. First, types are real: the
static checks run on the compile path for `run`, `test`, and `build` alike,
reach across module boundaries, and the same type metadata is reified at
runtime for `instanceof`, reflection, and request binding. Second, behavior is
specified twice: every program must produce identical output on the bytecode
VM and the reference evaluator, enforced by a parity suite and a generative
fuzzer. Each backend acts as an executable specification for the other, which
is how a language this young holds its semantics steady from release to
release.

### Coming From PHP

PHP developers will find Geblang's syntax familiar: semicolons, curly braces,
`class`/`extends`/`implements`, `for (x in xs)` loops, `match`, closures, and a rich
built-in standard library. The key differences are:

| Feature              | PHP                                       | Geblang |
|----------------------|-------------------------------------------|---------|
| Static typing        | Optional type hints, enforced at run time; scalars are converted unless `strict_types` is on | Always-on, enforced at declaration and call sites |
| Generics             | Docblock comments only                    | First-class, reified - `func identity<T>(T v): T` works at runtime |
| Null safety          | Typed values need `?T`; untyped accept null | Non-null by default; `?string` opts in to null |
| Null coalescing      | `??` operator, ?-> operator               | `??` and `?.` optional chaining |
| Interfaces           | Checked when the class is loaded          | Checked before the program runs, and at run time |
| Enums                | `enum` with scalar backing                | `enum` with or without associated values, full pattern matching |
| Async/await          | Fibers (PHP 8.1+, manual)                 | First-class `async func`, `await`, `Task<T>` |
| Decorators           | Attributes (PHP 8, metadata only)         | Callable decorators that wrap functions/methods, `reflect` module |
| Module system        | Namespaces and `use`, usually with Composer autoloading | Single `import` with explicit module resolution |
| Type introspection   | `gettype()`, `instanceof`, `get_class()`  | `typeof(x)`, `x instanceof T`, `x.type`, `reflect` module |
| Generics enforcement | Not available                             | `x instanceof T` resolves `T` to its concrete bound type at runtime |
| Bytecode VM          | Zend Engine                               | Embedded Go VM - scripts, APIs, and CLI tools in one binary |
| Distribution         | PHP runtime, or an app embedded with FrankenPHP | `geblang build` produces a self-contained executable |

Geblang has no `public`, `protected`, `private`, or `final` modifiers on
classes and members. Use `export` to choose what a module exposes,
`@immutable` to prevent mutation, and interfaces to define contracts.

### Coming From Python

Python developers will recognise the `import` system, list/dict comprehension
style, `async`/`await`, decorators, and the goal of staying readable at small
scale. The key differences are:

| Feature | Python | Geblang |
|---------|--------|---------|
| Static typing | Optional annotations, checked by a separate tool such as mypy | Built in and enforced, no separate tool needed |
| Type syntax | `T \| None`, `list[T]`, `T \| U` | `?T`, `list<T>`, `T \| U` |
| Null safety | Any variable can hold `None` at run time; a type checker can catch misuse | `null` is only valid where `?type` is declared |
| Generics | Type parameters for checkers; the runtime does not enforce them | Reified - `instanceof T` and `reflect.typeBindings` work at runtime |
| Classes and OO | Duck typing, with abstract base classes and protocols when you want a contract | Formal interfaces, static method signatures, `implements` checked |
| Module imports | Any module-level name can be imported; `_name` marks private by convention | Explicit `import module;`, deliberate export surface |
| Decimal math | `decimal.Decimal` class (import required) | `decimal` is a primitive type; `3.14` is decimal by default |
| Async runtime | `asyncio`, started with `asyncio.run` | `async func`, `await`, and `Task<T>` - runtime managed, no loop setup |
| Decorators | Callable wrappers; metadata is whatever the decorator stores itself | Both callable wrappers and inspectable metadata via `reflect` |
| Type introspection | `type()`, `isinstance()`, `__class__` | `typeof(x)`, `x instanceof T`, `x.type`, consistent everywhere |
| Enums | `enum.Enum` (import, class, `.value` access) | `enum Status: string { Active = "active"; }` - first-class syntax, pattern matching |
| Generators | `yield`, `yield from`, generator expressions | `yield` in functions and closures, `(x for x in xs)` comprehensions, `generator<T>` type hint |
| Distribution | `venv` and `pip`, or a packaging tool such as PyInstaller | `geblang build` embeds interpreter, stdlib, and source into one binary |
| Indentation sensitivity | Required (syntax-level) | Braces (no whitespace sensitivity) |

Python features that Geblang omits include multiple inheritance and
untyped `**kwargs` bags. Typed variadic parameters (`int ...rest`,
collected as a `list<int>`), named arguments, default values, and
list/dict spread at call sites cover the same call shapes with the
types kept intact.

### Coming From TypeScript / Node

TypeScript fixed JavaScript's type problem at compile time, but the
types stop existing the moment the code runs. Geblang keeps them alive
at runtime, and replaces the Node platform underneath with a single
purpose-built runtime. For HTTP-layer services - APIs, gateways,
backends-for-frontends, webhook processors, integration glue - that
trade looks like this:

| Feature | TypeScript / Node | Geblang |
|---------|-------------------|---------|
| Types at runtime | Erased; `as` casts are unchecked assertions | Reified; casts are checked, `instanceof list<int>` works, APIs can validate against real types |
| Parallelism | Single-threaded event loop; worker threads are separate isolates with message passing | Goroutine-backed tasks across all cores; `async.run` is true parallelism with shared typed values |
| Request state | One shared mutable module scope for every in-flight request | Each request gets its own copy of module variables by default, routers included; `shareHandler: true` shares them. A `store.Store` and handles opened at startup are always shared |
| Blocking code | Blocks the event loop; everything must be async-aware | Blocks one goroutine; no function colouring, any code can be awaited |
| Toolchain | Node runs tests and strips types; type checking, formatting and bundling are separate tools. Deno and Bun bundle more of these | One binary: run, test, check, format, LSP, debug, bundle |
| Dependencies | `node_modules`, transitive sprawl, supply-chain surface | Batteries-included stdlib (HTTP server/client with TLS and LetsEncrypt, database, Redis, JSON/YAML/XML/CSV, crypto, templating, queues); packages exist but most services need few or none |
| Type-checked config and data | A schema library such as Zod, which can infer the types from the schema | The type is the schema; reflection-driven binding and validation read the real signatures |
| Deployment | Runtime and `node_modules`, a bundle, or a single-executable build | `geblang build` emits one self-contained executable |
| Web stack | Express/Fastify/Nest, assembled from packages | HTTP server, router, middleware, sessions and templates in the standard library; frameworks build on reflection metadata |

The short version: if a service's job is to terminate HTTP, validate
and transform typed payloads, talk to databases and other services,
and stay up under concurrent load, Geblang gives you the static types
TypeScript promised, enforced at runtime, with true parallelism and a
one-binary deployment - and without a separate schema library or
a `node_modules` tree. TypeScript
remains the right call when you need the browser ecosystem or
code shared between front end and back end; Geblang aims at the server side of that
line.

## Quick Example

```gb
import io;
import collections;

interface Scored {
    func score(): int;
}

@immutable
class Player implements Scored {
    string name;
    int rating;

    func Player(string name, int rating) {
        this.name = name;
        this.rating = rating;
    }

    func score(): int {
        return this.rating;
    }
}

func topBy<T implements Scored>(list<T> items): T {
    return collections.maxBy(items, func(T x): int { return x.score(); });
}

let players = [Player("Ada", 10), Player("Grace", 12), Player("Linus", 7)];
io.println(topBy(players).name);   # Grace
```

The example shows a few of the language pieces a typical Geblang program might use:
a typed `@immutable` class with a constructor, an `interface` it
explicitly `implements`, a generic function with an interface-bounded
type parameter (`T implements Scored`) that is checked at compile time
and reified at runtime, a lambda whose `T` parameter resolves to the
outer call site's concrete bound (`Player` in this run), and a stdlib
higher-order helper (`collections.maxBy`) that takes the lambda by
value. The same code could later move `Player` into a module, hydrate
the list from a database, expose `topBy` through an HTTP handler, or
run inside an async task without changing the basic shape.

## Performance

Geblang is designed around a bytecode VM as the normal execution path, with the
tree-walking evaluator kept as a compatibility and implementation path. Use
`--trace-exec` when running a script to confirm whether the VM or evaluator was
used.

The repository includes a small benchmark harness for local performance checks:

```sh
make bench
```

The benchmark suite covers integer-heavy loops, recursive function
calls, list and dict construction, string concatenation, method
dispatch on a hot class, regex matching, JSON parse + stringify
round-trips, and lazy/eager functional collection pipelines. It
reports Geblang timings alongside equivalent Python and PHP scripts
when those runtimes are installed. There is also a version
available via Docker if you don't have PHP or Python locally:

```sh
make bench-docker
```

These numbers should be treated as loose signals only. Both PHP and
Python have made significant performance strides in recent years;
PHP in particular ships a real JIT in PHP 8, and CPython 3.11+ has
an improved interpreter. Geblang aims to be in the same ballpark as
those interpreters on realistic application code without attempting
to match the JIT.

Indicative numbers from a development machine, measured against an
earlier release (medians of repeated runs; absolute values vary between
releases and machines). The table shows 9 of the suite's 14 cases; `make bench`
runs them all:

| Benchmark          | Geblang | Python | PHP    | Node   |
|--------------------|---------|--------|--------|--------|
| `numeric_loop`     | 71 ms   | 125 ms | 28 ms  | 28 ms  |
| `recursive_fib`    | 57 ms   | 36 ms  | 22 ms  | 25 ms  |
| `list_pipeline`    | 14 ms   | 15 ms  | 10 ms  | 22 ms  |
| `string_concat`    | 13 ms   | 19 ms  | 11 ms  | 23 ms  |
| `dict_ops`         | 22 ms   | 18 ms  | 12 ms  | 28 ms  |
| `class_dispatch`   | 25 ms   | 19 ms  | 12 ms  | 24 ms  |
| `regex_match`      | 36 ms   | 42 ms  | 15 ms  | 26 ms  |
| `json_roundtrip`   | 431 ms  | 479 ms | 310 ms | 263 ms |
| `list_functional`  | 19 ms   | 16 ms  | 13 ms  | 25 ms  |

### What Geblang is quick at

`numeric_loop` runs a counted `for` loop two million times with a
small if/else and integer arithmetic in the body. Geblang runs it in a
little over half CPython's time, but behind PHP and Node.

`list_pipeline`, `list_functional`, and `string_concat` are
allocation-heavy patterns the VM has been tuned for: building lists
with `.push`, chaining `.map` / `.filter` / `.reduce`, and
concatenating string literals into a builder in tight loops. All
three are close to CPython and PHP and ahead of Node; `string_concat` is
within a few milliseconds of PHP.

`json_roundtrip` parses a 1 MB JSON payload and stringifies it back
200 times. The token-driven parser and direct encoder outperform
Python's C-implemented `json` module on this workload.

`dict_ops` and `class_dispatch` exercise dict get/set and instance
method dispatch in a tight loop; both are competitive with Python
and Node.

### What it's slower at

`recursive_fib(28)` is a large number of bare recursive calls and not
much else; Geblang trails Python, PHP, and Node there. `regex_match`
runs ahead of CPython but behind PHP and Node.

For everyday application code - request handlers, parsing JSON,
walking lists and dicts, modest loops - the per-call difference
disappears into IO time. The benchmarks above are deliberately
hostile microloops; run `make bench` yourself and weigh the shapes
that match your workload.

## Concurrency And True Parallelism

Geblang's concurrency model is one of its clearest separations from
the languages it borrows ergonomics from. `async.run` hands work to a
real goroutine on the Go scheduler, so tasks execute in parallel
across every core:

```gb
import async;
import io;

func heavyWork(int seed): int {
    int total = 0;
    for (int i = 0; i < 1000000; i++) {
        total = (total + i * seed) % 1000003;
    }
    return total;
}

let tasks = [
    async.run(func(): int { return heavyWork(1); }),
    async.run(func(): int { return heavyWork(2); }),
    async.run(func(): int { return heavyWork(3); }),
];
io.println(await async.all(tasks));   # three cores, one wall-clock unit
```

What that means against the neighbours:

- **No GIL.** Python threads interleave on one core; Geblang tasks
  genuinely run simultaneously. CPU-bound fan-out scales with cores
  without multiprocessing, pickling, or worker pools.
- **No event loop.** Node gets concurrency by never blocking a single
  thread, which makes blocking code a bug and splits the ecosystem
  into sync and async halves. A Geblang task that blocks just parks
  its goroutine; there is no function colouring, and `await` works on
  anything.
- **No per-request process model.** PHP gets isolation by tearing the
  world down after every request. Geblang keeps the process resident.
  A handler passed directly to `http.serve`, `http.listen`, or
  `net.serve` receives an isolated copy of its captured state. Router
  and framework applications instead share their application graph,
  which keeps services and pools reusable; mutable cross-request state
  belongs in `store.Store` or another concurrency-safe handle.

Generators, channels (`async.channel`'s `Channel<T>`), `select`, worker pools, and
structured fan-out (`async.all`, `http.fetchAll` with a concurrency
cap) are all built on the same primitives, and the test runner,
profiler, and HTTP server understand them natively. The async
chapter covers the full surface.

## Manual Chapters

<!-- docsite:nav-groups -->

### Getting started

- [Getting started](01-getting-started.md): installing, running scripts,
  checking code, REPL basics, bytecode cache.
- [Syntax basics](02-syntax-basics.md): comments, declarations, expressions,
  strings, collections.

### The language

- [Types](03-types.md): the built-in types, numbers, `null`, bytes, ranges and
  type aliases.
- [Unions, casts and type checks](03b-unions-casts.md): values of more than one
  type, converting between types and testing a value's type.
- [Generics](03a-generics.md): functions and classes that work with any type.
- [Control flow](04-control-flow.md): conditionals, loops, pattern matching,
  defer.
- [Functions](05-functions-callables.md): defaults, named arguments, variadic
  parameters, several return values, overloading.
- [Closures and callables](05a-closures-callables.md): functions as values,
  arrow functions, partial application, pipes.
- [Classes](06-classes-interfaces.md): fields, constructors, methods, static
  members, immutable and data classes.
- [Inheritance and interfaces](06a-inheritance-interfaces.md): subclasses,
  overriding, interfaces and default methods.
- [Enums](06d-enums.md): fixed sets of values, with methods and data.
- [Special methods](06c-special-methods.md): operators, casts, copying,
  iteration, cleanup and serialisation for your own classes.
- [Decorators](06b-decorators.md): adding behaviour or metadata to functions,
  classes, fields and parameters.
- [Modules](07-modules-packages.md): imports, exports and module state.
- [Packages and projects](07a-packages.md): `geblang.yaml`, dependencies,
  workspaces and project layout.
- [Errors](08-errors.md): throwing, catching, built-in error classes, stack
  traces.
- [Tasks and async](09-async-generators.md): doing several things at once,
  timeouts, cancellation and groups of tasks.
- [Channels and shared state](09a-channels-shared-state.md): passing values
  between tasks and changing shared data safely.
- [Generators](09b-generators.md): producing a sequence one value at a time.
- [Reflection](17-reflection.md): `typeof`, `.type`, `instanceof`, reified
  generics, and looking up functions, classes and modules by name.
- [Reflecting on classes](17b-class-reflection.md): fields, methods, parameters,
  decorators and documentation comments.

### Building and running

- [Testing](10-testing.md): writing `*_test.gb` files with `test.Test`,
  `@test`/`@tag`, built-in assertions, the `geblang test` runner, CI
  integration.
- [Web development](11-web-development.md): HTTP, routing, middleware,
  sessions, cache, SSR helpers.
- [Requests and shared state](11a-requests-state.md): what each request gets for
  itself, and what all requests share.
- [Serve mode](11b-serve-mode.md): `geblang serve` for a file or a folder of pages.
- [Tooling and examples](12-tooling-examples.md): CLI commands, tests, docs,
  Docker builds.
- [Bundling and standalone executables](13-bundling.md): `geblang build`,
  bundle format, package layout, first-run extraction, limitations.
- [VS Code extension](14-vscode-extension.md): installing the extension,
  syntax highlighting, live diagnostics, step debugging, launch configurations.
- [Deployment and performance tuning](16-deployment.md): shipping a single
  binary, runtime settings, observability, common bottlenecks, production
  checklist.
- [Security](17a-security.md): what the runtime and standard library protect
  against by default, the options that change it, and what is left to your
  program.

### About Geblang

- [Internals](15-internals.md): pipeline overview, lexer, parser, AST,
  semantic analyzer, module system, native and source stdlib, CLI structure.
- [Runtime internals](15a-runtime-internals.md): runtime values, bytecode format,
  compiler, VM, evaluator and memory management.
- [Release notes](18-release-notes.md): changes in each release, one page per
  version.

The [standard library reference](stdlib/00-index.md) covers the native modules
and the bundled source modules.

## Status

Geblang is at version 1.56.1 and under active development, with
regular minor releases since 1.0 (see the release notes chapter for
the full history). The bytecode VM is the default execution path,
including for `geblang test`; the tree-walking evaluator is a
compatibility path (`--disable-vm`, `geblang test --runtime=evaluator`). The two backends are held to byte-identical
output by a parity test suite and a generative fuzzer, so programs
behave the same whichever engine runs them. Use `--trace-exec` to see
which engine ran a script.

## Guides

Onboarding guides for developers coming from other backgrounds:

- [Guides overview](guides/00-index.md)
- [Geblang for data scientists](guides/01-for-data-scientists.md)
- [Geblang for developers from another language](guides/02-for-developers-from-another-language.md)
- [Geblang for systems programmers](guides/03-for-systems-programmers.md)
- [Geblang for web developers](guides/04-for-web-developers.md)

## For AI agents

A condensed cheatsheet for AI coding agents working in Geblang
lives at [AGENTS.md](AGENTS.md). It's denser than this manual,
focused on syntax, idioms, and common pitfalls, and intended to
be read once at the start of a session. Point your agent at that
file before asking it to edit Geblang code.
