# Geblang toolchain reference

<!-- doctest:strict -->

`geblang help <topic>` prints the authoritative text for the installed
version (topics: `run`, `module`, `test`, `check`, `fmt`, `build`, `install`,
`init`, `doc`, `bind`, `resolve`, `worker`, `doctor`, `cache`, `lsp`, `dap`,
`completion`, `licenses`). Manual:
[tooling-examples](https://geblang.com/docs/tooling-examples.html),
[testing](https://geblang.com/docs/testing.html),
[bundling](https://geblang.com/docs/bundling.html),
[deployment](https://geblang.com/docs/deployment.html).

## Running code

```sh
geblang app.gb [args...]               # run on the VM (same as `geblang run app.gb`)
geblang --disable-vm app.gb            # force the evaluator
geblang --vm-strict app.gb             # VM only: fail instead of falling back
geblang --trace-exec app.gb            # report which engine ran
geblang --no-assert app.gb             # drop assert(...) calls, arguments unevaluated
geblang -m app.main [args...]          # call module app.main's exported main(list<string> args)
geblang repl                           # interactive session (:help inside)
```

A script that uses a construct the VM cannot compile yet falls back to the
evaluator; `--vm-strict` turns that into an error. The program reads its
arguments with `sys.args()`. If the two backends ever print different output,
that is a bug to report.

## geblang check

```sh
geblang check [--strict] [--json] [--no-lint] <file-or-dir>
```

Parses, type-checks and lints without running anything.

- An **error** is code both backends reject; it also fails `run`, `test` and
  `build`.
- A **warning** is advisory and never changes whether code runs; `--strict`
  makes warnings fail the command. `warning[vm-unsupported]` marks valid code
  the VM cannot compile yet.

It also catches wrong argument counts to built-in methods, undeclared field
assignments, arguments of the wrong type to known signatures, unawaited
`async.sleep`/`all`/`race`/`timeout` (`discarded-task`), unused imports, a
built-in type used without its import (`ambient-type`), and a `match` over an
enum that misses a variant. A file's leading doc block may
carry `@allowUnusedImports`.

## geblang fmt

```sh
geblang fmt <file-or-dir> ...          # format in place (directories recurse, skipping vendor/)
geblang fmt --check <file-or-dir>      # list unformatted files, exit 1, change nothing
geblang fmt --clean <file>             # also drop redundant parentheses and flatten chains
geblang fmt --strip-comments <file>
geblang fmt --stdin < in.gb > out.gb
```

`fmt` refuses to write output that does not parse to the same program. It
keeps collections and argument lists you broke across lines broken, breaks
lines over 100 columns, and keeps aligned columns aligned. It never adds
method-chain breaks; break a long chain yourself and `fmt` keeps it.

## geblang test and the test framework

```sh
geblang test <file-or-dir>...                  # finds *_test.gb recursively (not in vendor/), runs on the VM
geblang test --runtime evaluator <path>        # same suite on the evaluator
geblang test --jobs 4 <path>                   # up to 4 files at once, each in its own process
geblang test --tag integration <path>          # only @tag("integration") methods (repeatable)
geblang test --class UserTest --method login <path>
geblang test --filter 'User*.login*' <path>     # Class.method glob, case-insensitive (repeatable)
geblang test --verbose <path>                  # PASS/FAIL per method
geblang test --format teamcity <path>          # JetBrains service messages
```

Each run gets its own temp directory (`TMPDIR`). Pass the same `--allow-*`
flags as for `run` when tests touch gated features.

<!-- doctest:check -->
```gb
import test;
import datetime;

func half(int n): int {
    if (n % 2 != 0) {
        throw ValueError("odd: ${n}");
    }
    return n // 2;
}

class Clock {
    func now(): int {
        return datetime.nowUnix();
    }
}

class HalfTest extends test.Test {
    list<int> seen = [];

    func setup(): void {
        this.seen = [];
    }

    @test
    func halvesEvenNumbers(): void {
        for (row in [[4, 2], [0, 0], [-6, -3]]) {
            this.assertEquals(row[1], half(row[0]));
        }
    }

    @test
    @tag("errors")
    func rejectsOddNumbers(): void {
        this.assertThrowsOf(func(): void {
            half(3);
        }, ValueError, "odd");
    }

    @test
    func mocksAndPatches(): void {
        test.mock("datetime", {"nowUnix": func(): int { return 1700000000; }});
        this.assertEquals(1700000000, Clock().now());
        test.patch(Clock, "now", (Clock self) => 42);
        this.assertEquals(42, Clock().now());
    }
}
```

- Tests are methods marked `@test` on a subclass of `test.Test`; the runner
  finds them, so there is no `main` or `test.run()`. Hooks: `setup` /
  `teardown` around each method, `setupClass` / `teardownClass` once per
  class.
- Assertions: `assertEquals(expected, actual)`, `assertNotEquals`,
  `assertTrue`, `assertFalse`, `assertNull`, `assertNotNull`,
  `assertContains(container, needle)`, `assertNotContains`, `assertEmpty`,
  `assertNotEmpty`, `assertGreaterThan(threshold, actual)` (and
  `OrEqual` / `assertLessThan...`), `assertThrows(fn[, substring])`,
  `assertThrowsOf(fn, Class[, substring])`, `fail(msg)`, `skip(reason)`. Each
  assertion takes an optional last message: `assertEquals(5, n, "row 3")`.
  `AssertionError` is not a `RuntimeError`, but a broad `catch (Error e)`
  around an assertion would still hide its failure.
- Table tests: `@test @cases("rows")` runs the method once per row; `rows()` returns
  a list or a dict of rows, each a list (by position) or dict (by name).
- `geblang test --junit out.xml` also writes JUnit XML for CI.
- `test.mock(module, {name: fn})` replaces stdlib functions and
  `test.patch(ClassOrObject, method, fn)` replaces methods (the replacement
  takes the receiver first); both are undone after each method.
- `io.captureStdout()` / `io.toString(capture)` capture output in a test;
  `io.withStdin` feeds prompts.
- To test a module's private members, give the test file the same
  `module name;` declaration; it then runs inside the module. A test file
  without a `module` line tests the exported surface through `import`.

## Packages: geblang.yaml, init, install, doc

```yaml
name: myapp
version: 0.1.0
source: src                          # default src/
paths: []
dependencies:
  shared:
    path: ../shared                  # path dependency
  httplib:
    git: github.com/acme/httplib     # git dependency (scheme-less means https)
    version: v1.2.0                  # tag or branch; `latest` = newest semver tag
permissions:                         # capabilities baked into built binaries
  ffi: true
  processControl: true
```

```sh
geblang init [--name myapp] [--source src]      # write geblang.yaml
geblang install                                 # fetch every dependency into vendor/, pin geblang.lock
geblang install --update                        # re-resolve every dependency and re-pin the lock
geblang install <git-url>[@version] [<name>]    # add one dependency and fetch it
geblang resolve --explain <module>              # why an import resolves where it does
geblang resolve --from <file> --entry <main.gb> <module>  # the file that import loads in that program
geblang doc [--format markdown|json] [--out f] <file-or-dir>   # API docs from doc comments
```

Commit `geblang.lock`; `vendor/` can be regenerated. Tests are `*_test.gb`,
beside the source or in a `tests/` directory. Test-only helpers in `tests/`
are named `<package>.tests.<path>` (`tests/support/db.gb` is
`module tally.tests.support.db;`) and resolve only for code that starts in
`tests/`, never from `src/` or a build.

## geblang build

```sh
geblang build --entry app.main --out build/app [<package-dir>]
geblang build --entry app.main --out build/app --docker --docker-port 8080
geblang build --entry app.main --out build/app --resource templates/
geblang build --entry app.main --out build/app --native     # compiled to machine code; needs Go
```

- `--entry` is a MODULE name, not a file path. That module must
  `export func main()` or `export func main(list<string> args)`, optionally
  returning `int` as the exit code.
- The binary bundles the reachable source, precompiled bytecode, the source
  stdlib and vendored dependencies; it needs no Geblang install. `--resource`
  embeds files the program reads at run time.
- A `main` that takes `args` receives every argument, `--help` and
  `--version` included. The runtime only answers `--geblang-help`,
  `--geblang-version` and `--geblang-notices` as the first argument.
- `--docker` writes a Dockerfile beside the binary. `--native` works for
  every program: it compiles the program's functions to machine code and keeps
  the runtime beside them. It needs Go and offers to install it (`--install-go`
  without a terminal; `--native --check` tests the setup). It speeds up the
  program's own code, not libraries or waiting on I/O. `--native --explain`
  lists what stays on the VM; `--native --target windows/amd64` cross-builds.
- Grant capabilities with `--allow-ffi <glob>`, `--allow-onnx`,
  `--allow-process-control`, `--allow-browser`, or the manifest's
  `permissions:`.

## Launch permissions

Privileged operations are denied unless granted at launch:

```sh
geblang --allow-ffi 'libz.so.*' app.gb    # C libraries (ffi, clib.*); repeatable
geblang --allow-process-control app.gb    # setuid/setgid, kill/signal other processes
geblang --allow-onnx app.gb               # local ONNX inference
geblang --allow-browser app.gb            # headless browser automation
```

A denied call throws `PermissionError`.

Restricted mode goes the other way and takes functions away:

```sh
geblang --restrict pure app.gb                # no files, network, processes, env or host details
geblang --restrict pure --grant env app.gb    # groups: fs stdin net process env host-info; repeatable
geblang check --restrict pure app.gb          # report denied imports and calls
```

It also works with `-m`, `repl`, `test` and `build` (baked into the binary), but
not with `serve`, `worker` or an `--allow-*` flag. `restrict: {preset: pure}` in
`geblang.yaml` or `GEBLANG_RESTRICT=pure` turns it on without the flag and drops
any `--grant`. Denied calls and imports throw `PermissionError`;
`sys.restricted()` tells whether it is on. It filters calls, so it is not by
itself a safe way to run hostile code.

Limits end a program that uses too much, with or without `--restrict`:

```sh
geblang --max-time 5s --max-cpu 3s app.gb            # exit 120 (time), 121 (CPU)
geblang --max-memory 128M --max-output 64K app.gb    # exit 122 (memory), 123 (output)
geblang --max-tasks 16 --max-depth 500 --max-value 8M app.gb
```

The first four print `geblang: time limit exceeded (5s)` or similar and cannot
be caught. `--max-tasks` makes `await` throw `LimitError`, `--max-depth` ends in
`FatalError` and `--max-value` in `ValueError`. They work with `run`, `-m`,
`repl`, `test` and `build`, and as `limits: {time: 5s}` under `restrict:` in
`geblang.yaml`; the lowest value counts. The memory limit is best effort.

## FFI bindings

```sh
geblang bind [--out lib.gb] manifest.yaml
```

Generates a Geblang module that wraps a C-ABI shared library. The manifest has
`module`, `library`, `doc`, `constants`, `structs` and `functions`; types are
`VOID`, `INT8`..`INT64`, `UINT8`..`UINT64`, `FLOAT`, `DOUBLE`, `PTR`,
`CSTRING`, `BYTES`. Manual: [ffi](https://geblang.com/docs/stdlib/ffi.html).

## Profiling

Measure before optimising. Start with the Geblang-level profile:

```sh
geblang run --profile profile.txt app.gb args    # or GEBLANG_PROFILE=profile.txt for any run or built binary
```

`profile.txt` ranks Geblang functions and lines by samples (about one per
millisecond); `profile.folded` beside it feeds a flame graph. Time inside a
native call counts towards the Geblang function that made it.

If that does not explain the time (many workers barely faster than one, time
spread evenly, a run much slower than its hot functions suggest), profile the
engine:

```sh
geblang run --go-profile engine.pprof app.gb args   # or GEBLANG_GO_PROFILE=engine.pprof
go tool pprof -top engine.pprof                    # CPU: GC, allocation, dispatch
go tool pprof -top engine.mutex.pprof              # lock contention between workers
go tool pprof -top engine.heap.pprof               # live heap at exit
```

`GEBLANG_PPROF=localhost:6060` serves Go's `net/http/pprof` endpoint from a
long-running server (bind to localhost only; it is unauthenticated). In code,
`profiler.timer()` used with `with` times a block.

## Diagnostics and editors

```sh
geblang doctor [--json]          # toolchain, manifest and cache health
geblang cache stats [--json]     # bytecode cache size and its limit (GEBLANG_CACHE_LIMIT_MB, default 512, off for none)
geblang cache clean              # purge your per-user bytecode cache and the stdlib copies of other builds
geblang lsp                      # language server (stdio)
geblang dap                      # debug adapter (stdio)
geblang completion bash          # source <(geblang completion bash)
```
