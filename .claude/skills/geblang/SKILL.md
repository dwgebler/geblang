---
name: geblang
description: >-
  Authoring, running, testing, checking, formatting, building, and bundling
  Geblang (.gb) programs. Use this whenever you write or modify Geblang source,
  write or run Geblang tests, or operate the `geblang` CLI (run / test / check /
  fmt / build / doc / install / bind). Geblang is a statically-typed scripting
  language implemented in Go with a tree-walking evaluator and a bytecode VM.
  Trigger it even when the user only says "this .gb file", mentions Geblang, or
  shows code with `func`, `import io;`, `: int` return types, or `${...}`
  interpolation. Geblang's semantics diverge sharply from Python/JS/PHP/Go
  (`//` is integer division not a comment, `/` yields decimal, `parent()` not
  `super`, in-place list mutators, decimal-default float literals), so do NOT
  rely on priors from other languages - use this skill to stay correct.
---

<!-- doctest:strict -->

# Geblang

Geblang is a statically-typed scripting language for backend services, CLIs,
scripts and tests. Source files end in `.gb`. Two backends run every program
and must print the same output: the bytecode VM (the default for `geblang run`,
`geblang test` and `geblang build`) and a tree-walking evaluator
(`--disable-vm`, `geblang test --runtime evaluator`). A difference between them
is a bug to report, never something to work around.

Its surface syntax borrows from PHP, Python and Go, but the semantics differ in
ways that silently break code written from memory. Read the gotchas below
before writing, and look up any API you are not sure of.

## Looking things up

Check in this order; never guess a name, dunder or convention from another
language (the string-cast hook is `__string`, not `toString`).

1. **The installed toolchain** always matches the user's version.
   `geblang --version`; `geblang help <topic>` for a command; `geblang doc
   <file-or-dir>` for signatures of Geblang source (the user's code and
   packages); `dir(module)` lists a module's members; `typeof(x)` and `dump(x)`
   inspect a value. To settle a question, write a five-line script and run
   `geblang check --strict probe.gb` or `geblang probe.gb`.
2. **The online manual at <https://geblang.com/docs/>** documents the latest
   release: full signatures, options and examples for every module. If
   `geblang --version` is older, a feature in the manual may not exist yet;
   check the [release notes](https://geblang.com/docs/release-notes.html).

| Topic | Page |
|---|---|
| Syntax, types, control flow | [syntax-basics](https://geblang.com/docs/syntax-basics.html), [types](https://geblang.com/docs/types.html), [control-flow](https://geblang.com/docs/control-flow.html) |
| Functions, classes, modules | [functions-callables](https://geblang.com/docs/functions-callables.html), [classes-interfaces](https://geblang.com/docs/classes-interfaces.html), [modules-packages](https://geblang.com/docs/modules-packages.html) |
| Errors, async, generators | [errors](https://geblang.com/docs/errors.html), [async-generators](https://geblang.com/docs/async-generators.html) |
| Testing, tooling, building | [testing](https://geblang.com/docs/testing.html), [tooling-examples](https://geblang.com/docs/tooling-examples.html), [bundling](https://geblang.com/docs/bundling.html), [deployment](https://geblang.com/docs/deployment.html) |
| Reflection | [reflection](https://geblang.com/docs/reflection.html) |
| Standard library | [stdlib index](https://geblang.com/docs/stdlib/index.html), one page per module group |
| Everything on one page | [AGENTS.html](https://geblang.com/docs/AGENTS.html) (the agent cheat sheet) |

## Gotchas

1. **`//` is integer (floor) division, NOT a comment.** Comments are `#` and
   `/* ... */`; `/** ... */` is a doc block.
2. **`/` always yields `decimal` (or `float`)**: `7 / 2` is `3.5`, and
   `int n = a / b;` is a compile error. Use `a // b` or `(a / b) as int`.
3. **Floating literals are `decimal`.** `1.5` is a decimal; `1.5f` or
   `x as float` is an IEEE float. Decimal and float do not mix without a cast,
   and a `float` field rejects `0.0` (write `0.0f`).
4. **`parent(args)` calls the parent constructor, `parent.m(args)` a parent
   method.** There is no `super`.
5. **List mutators change the list in place and return it**: `push`, `pop`,
   `shift`, `insert`, `remove`, `sort`, `sortBy`, `reverse` and friends.
   `let ys = xs.sort();` makes `ys` the same list as `xs`, and `xs.pop()`
   returns `xs`, not the element (use `takeLast()`). `sorted()`,
   `reversed()`, `copy()` and `deepCopy()` copy.
6. **Objects only have declared fields.** Assigning `obj.extra = 1` to an
   undeclared field is an error. Declare every field in the class body.
7. **`as` is a checked cast that throws, not a type test.** Test with
   `instanceof`, then cast: `if (v instanceof Foo) { (v as Foo).m(); }`.
8. **Only double quotes interpolate**: `"hi ${name}"`. Single quotes are raw.
   `+` does not coerce: `"n=" + 5` is an error; interpolate or cast.
9. **`is` is identity, `==` is value**: `[1] == [1]` is true, `[1] is [1]`
   is false.
10. **Import every module you use**, stdlib included (`import io;`). Never
    name a source file after a stdlib module it imports: the local file wins.
11. **`io.open` returns an opaque `io.FileHandle`, not an int.** For an object
    with methods and `with` auto-close, use `file.open(path, mode)`.
12. **`async.sleep(ms)` returns a Task**; `await async.sleep(ms);` pauses.
    Never mutate a plain list, dict or object from several tasks; use
    `store.Store`, channels, or one owner.
13. **Arrow parameters need types** (`(int n) => n * 2`) except when the arrow
    is passed straight to a typed collection's callback (`xs.map((x) => x * 2)`).
    Callback predicates (`filter`, `any`, `find`, ...) must return `bool`.
14. **Catch clauses need a type**: `catch (Error e)`. `Error` is the base;
    malformed `json`/`yaml`/`toml`/`xml`/`csv` input throws `ParseError`.
15. **`type` is a keyword** (`type UserId = string;`) and cannot name a
    variable or parameter. Any reserved word can name a field: `event.type` is
    the field if the class has one, else the type (`typeof(x)` always). There is no `do`/`while` loop and no `public`/`private`: module
    `export` is the visibility boundary.
16. **Decimals print short** (`12.5`, `1.0`); floats print in shortest form
    (`1.0f` prints `1`). For fixed places use `d.format(2)` (rounds half away
    from zero) or `"${d:.2f}"`.
17. **A descending range literal is empty**: `3..1` has step 1. Write
    `3..1 by -1`; `range(3, 1)` (an eager list) does count down.

<!-- doctest:run -->
```gb
import io;

let xs = [3, 1, 2];
let ys = xs.sort();               # same list, now sorted
io.println(xs is ys);
io.println(7 / 2);
io.println(7 // 2);
io.println(typeof(1.5));
io.println(typeof(1.5f));
io.println("${(2.345).format(2)} and ${[1] == [1]}");
```

```text
true
3.5
3
decimal
float
2.35 and true
```

## Workflow

After writing or changing Geblang code:

1. `geblang check --strict <path>` and fix every diagnostic, including
   pre-existing ones in files you touched.
2. `geblang fmt <path>` (`--check` to list unformatted files without writing).
3. `geblang test <path>` runs `*_test.gb` files on the VM. For anything subtle
   (casts, numeric types, closures, async, cross-module classes) also run
   `geblang test --runtime evaluator <path>` or `geblang --disable-vm file.gb`
   and confirm the output matches.

## Reference files

Read the one that matches the task:

- **`references/language.md`** - the language: types and numbers, strings,
  collections, control flow and `match`, functions (named / default /
  variadic / spread / partial / arrows), generics, classes, dunders,
  interfaces and enums, errors, generators, async, decorators, reflection.
- **`references/stdlib.md`** - every standard-library module with a link to
  its manual page, plus signature cards for `io`/`file`, `json`, `http`,
  `db`, `datetime`, `async`, `re` and `sys`.
- **`references/toolchain.md`** - the CLI in full: running, `check`, `fmt`,
  `test` and the test framework, `geblang.yaml` and dependencies, `build`
  (including `--native` and `--docker`), launch permissions, FFI binding,
  profiling. Read it before optimising anything slow.
- **`references/recipes.md`** - complete, tested programs for common tasks:
  typed JSON input, database rows mapped to classes, a CLI tool with options,
  a channel worker pool with clean shutdown, and error handling.
