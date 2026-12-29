# Bundling and standalone executables

`geblang build` produces a self-contained binary from a Geblang package. The
resulting file runs on any machine with the same OS and architecture as the
machine that built it. No Geblang installation, no stdlib directory, and no
`geblang.yaml` manifest are required on the target machine.

| You want to | See |
|---|---|
| Build a program | [Running geblang build](#running-geblang-build) |
| Include templates, images or other files | [Embedding resources](#embedding-resources) |
| Build for another operating system | [Cross-platform builds](#cross-platform-builds) |
| Build a server | [Server binaries](#server-binaries) |
| Limit what the program can do | [Restricted binaries](#restricted-binaries) |
| Put the program in a container | [Docker output](#docker-output) |
| Follow a complete example | [A CLI tool](#full-example-a-cli-tool), [A web server](#full-example-a-web-server) |
| See what a binary contains | [Inspecting a bundle](#inspecting-a-bundle) |
| Compile through Go instead | [Native compilation](#native-compilation-experimental) (experimental) |

## How Bundling Works

A Geblang bundle is a standard executable with a zip archive appended to it.

```text
+----------------------------------------------------+
|  geblang interpreter binary (ELF/Mach-O/PE)        |
+----------------------------------------------------+
|  zip archive                                       |
|    BUNDLE.json            manifest                 |
|    src/app/main.gb        source files             |
|    src/app/main.gbc       precompiled bytecode     |
|    stdlib/collections.gb  bundled source stdlib    |
|    stdlib/collections.gbc                          |
|    ...                                             |
+----------------------------------------------------+
|  8-byte zip size (little-endian uint64)            |
|  4-byte magic: GEBX                                |
+----------------------------------------------------+
```

At startup the interpreter checks whether a 12-byte trailer is present and
whether it contains the `GEBX` magic value. If so, it reads the zip, parses
`BUNDLE.json`, and runs the bundled entry module instead of looking for
command-line arguments.

The zip archive is a standard zip file and can be inspected with `unzip -l` or
any zip reader.

## What Gets Bundled

`geblang build` walks the import graph starting from the entry module and
collects every non-native module it can reach. Every `import` and
`from ... import` statement counts, wherever it is: at the top of a module, or
inside a function, method, closure, `init` block, branch, loop or
`try`/`catch`/`finally` block, in the entry module and in every module it
imports:

- **User source modules** are included under `src/` inside the zip.
- **Imported package dependencies** declared in `geblang.yaml` are included
  when they are installed under `vendor/<name>/` and reached by the import
  graph.
- **Source-stdlib modules** (Geblang-written standard library files) are
  included under `stdlib/` inside the zip.
- **Native modules** - Go-backed modules like `io`, `sys`, `collections`,
  `http`, `db`, and so on - are part of the interpreter binary itself and are
  not duplicated in the zip.

Each collected source file is also compiled to bytecode and stored alongside it
as a `.gbc` file. The precompiled bytecode is loaded directly into the
interpreter's bytecode cache on first run, so the bundled program starts at
full speed with no warm-up compilation step. Imported modules load from that
bytecode without their source being parsed: each module's bytecode records the
bundled files it took type aliases from, and those records are pointed at the
extracted copies when the bundle is unpacked.

A genuine static error in any bundled module (a type mismatch, an invalid
decorator argument, and so on) fails the build with the module name and
position, and no binary is written. Code that is valid but that the bytecode
VM cannot compile yet is reported as a `warn: compile` line instead, and the
build continues.

This applies to every bundled module, wherever it is imported: a module
imported only inside a function, branch or `init` block that has a static
error fails the build, and so does an import anywhere that names no module
the build can find.

A built binary loads source modules only from its own bundle. It never reads a
module from the working directory, `GEBLANG_PATH`, a `geblang.yaml` found
around it, or the folder it was built from, so a same-named file next to where
the binary is launched is never run.

Only imported modules are bundled. `geblang build` does not copy the entire
package directory, the entire `vendor/` directory, test files, or generated
artifacts. If a package dependency is declared but no module from that package
is imported, it is not included in the bundle. Non-code files (templates, static
assets, data files) are embedded only when listed under `resources:` in the
manifest; see [Embedding Resources](#embedding-resources).

## Embedding Resources

Programs often ship non-code files alongside their source: HTML templates,
static assets, data files. List them under `resources:` in `geblang.yaml` and
`geblang build` embeds them in the bundle ZIP at their project-relative path,
next to `src/` and `stdlib/`.

```yaml
name: myapp
source: src
resources:
  - templates        # a directory: embedded recursively
  - static           # another directory
  - data/*.json      # a glob: matched files only
```

Each entry is either a directory (embedded recursively) or a glob pattern. A
pattern that matches nothing is a build error, so a typo fails loudly rather
than silently shipping an empty bundle. Resource paths may not collide with the
reserved `src/` or `stdlib/` bundle directories.

At run time, use `resources` to access declared files. It resolves from the
package manifest directory in development and the bundle's extract directory
in a built binary, independent of the process working directory:

```gb
import resources;

func loadTemplate(string name): string {
    return resources.readText("templates/" + name);
}
```

Use `resources.readBytes(name)` for binary data, `resources.open(name)` for an
owned read-only file handle, `resources.exists(name)` to test absence, or
`resources.path(name)` to pass an absolute path to another API. A declared
directory resolves too: `resources.path("templates")` returns the directory's
absolute path (and `resources.exists("templates")` is `true`), which suits APIs
that take a directory; `readText` and friends stay file-only. A path must be
declared and cannot traverse outside the root. A `--resource src=dest` remap
introduces `dest` only in the built binary. Scripts without a manifest can use
`resources.withRoot(root)` to select an explicit directory.

For a small file whose content should become part of the program itself
rather than a file extracted at launch, see [Compile-Time File
Embedding](#compile-time-file-embedding) below.

## Compile-Time File Embedding

`embed(path)` reads a file at compile time and inlines its content as a
constant, directly in the compiled program. Unlike `resources:`, there is no
manifest entry, no bundle directory, and nothing to extract at launch: the
value is simply there, the same as a string literal would be.

Project example: create `assets/banner.txt` with your banner text and
`assets/icon.png` with a PNG before compiling. Paths are relative to the
source file; missing assets are compile errors.

```gb
import io;

let banner = embed("assets/banner.txt");
io.println(banner);

let icon = embed("assets/icon.png", {binary: true});
io.println("${icon.length()} bytes");
```

`embed(path)` returns a `string`; `embed(path, {binary: true})` returns
`bytes`. Both forms require `path` to be a string literal, not a variable or
an interpolated expression, because the file has to be resolved while the
program compiles. `embed` works the same way under `geblang run`, `geblang
test`, `geblang check`, the REPL, and built binaries, and the experimental
`geblang build --native` path supports it too, including binary embeds.

### Path rules

- The path is resolved relative to the directory of the source file
  containing the `embed(...)` call, not the current working directory or the
  package root.
- Paths use forward slashes on every platform.
- A path may descend into subdirectories (`embed("data/msg.txt")`) but may
  not contain a `..` segment or be absolute; embedding is restricted to the
  subtree under the source file's own directory.
- The path must be a string literal written directly in the call. It cannot
  be a variable, a function result, or a string with interpolation.
- The name `embed` is reserved for this compile-time builtin. Declaring a
  function, variable, parameter or loop variable named `embed`, importing a
  name as `embed`, or using `embed` as a value is a load error. Methods and
  fields may be named `embed`, because they are always reached through an
  object (`store.embed(text)`).

### Errors happen at load time, not at runtime

A missing file, a path outside the allowed subtree, a directory given where a
file is expected, or a malformed call is reported as a load-time error, the
same class of error as a syntax mistake: the program never starts running.
There is no way to catch an embed failure with `try`/`catch`, because the
file is read before the program's `main` logic exists. `geblang check` also
reports embed problems in place, so an editor or CI run catches a bad path
before the program ever runs.

### Content lives in the program

The embedded content becomes part of the compiled program: it is held in
memory for the life of the process, stored in the cached bytecode (`.gbc`)
alongside the rest of the compiled code, and packed into a `geblang build`
binary just like source code is. Editing the file on disk invalidates the
cached bytecode for the module that embeds it, so the next run picks up the
change automatically. Because the content is duplicated into every place the
program's code already lives, `embed` suits small assets (icons, short
templates, fixed configuration snippets) rather than large files.

### `embed` vs. `resources`

See [Embedding Resources](#embedding-resources) above for the runtime-extraction
alternative.

| | `embed(path)` | `resources:` + `resources` |
|---|---|---|
| When the file is read | Compile time; content becomes a constant | Runtime; the bundle extracts its files at first launch and the program reads them from disk |
| Best for | Small, fixed assets baked into the program itself | Larger files, or a whole directory tree, kept as files on disk |

## Package Layout

A bundle is built from a Geblang package. The package needs:

- A `geblang.yaml` manifest that declares the package name and source root.
- At least one source module that exports a `main(list<string> args)` function
  to serve as the entry point.

Minimal package layout:

```
myapp/
  geblang.yaml
  src/
    myapp/
      main.gb
```

`geblang.yaml`:

```yaml
name: myapp
source: src
```

`src/myapp/main.gb`:

```gb
module myapp.main;
import io;
import sys;

export func main(list<string> args): void {
    io.println("Hello from a bundled app!");
}
```

The entry module name must match a `module` declaration that the package
resolver can find. In this layout the canonical name is `myapp.main`.

The same entry file runs directly during development: `geblang <file>`
auto-invokes an exported top-level `main` when the file declares one, forwarding
command-line arguments and using an `int` return value as the exit code. So a
`module` that `export func main(list<string> args)` behaves identically whether
run directly or built. A file with no exported `main` runs as a plain script.

A built binary runs its entry module as the program, exactly as `geblang <file>`
does, rather than importing it. Classes, enums and interfaces declared in the
entry module therefore read without a module prefix on every path: `typeof`,
`reflect.typeBindings`, `dump` and error messages show `Q`, not `app.Q`, in a
plain run, a run served from the bytecode cache and a built
binary alike. A file compiled as the program and the same file imported as a
module are cached separately, so running a module directly never changes how it
behaves when another program imports it.

## Running geblang build

```sh
geblang build --entry <module.name> --out <output-path> [<package-dir>]
```

| Argument | Required | Description |
|---|---|---|
| `--entry` | yes, except for a folder of pages | Canonical name of the entry module (must export `main`) |
| `--out` | yes | Path for the output binary |
| `--resource` | no | Extra resource to embed, in addition to the manifest `resources:`. Repeatable. `--resource <path>` keeps the project-relative path; `--resource <path>=<bundlePath>` remaps it (a directory's contents mirror under `<bundlePath>`), so a build step can embed processed copies without altering the source tree |
| `--allow-ffi` | no | Bake an FFI allow-list entry (path or glob) into the binary. Repeatable. Adds to the manifest `permissions.ffi`. See Capabilities below |
| `--allow-onnx` | no | Bake the local ONNX inference capability into the binary |
| `--allow-process-control` | no | Bake the privileged process-control capability into the binary |
| `--allow-browser` | no | Bake the headless-browser automation capability into the binary |
| `--restrict pure`, `--grant` | no | Bake [restricted mode](#restricted-binaries) into the binary. `--grant <group>` is repeatable |
| `--max-time`, `--max-memory`, ... | no | Bake [resource limits](17a-security.md#resource-limits) into the binary |
| `--serve` | no | Build a server from an entry that exports `handle` instead of `main`, or, without `--entry`, from a folder of pages (see Server binaries below) |
| `--docker` | no | Also write a `Dockerfile` next to the binary (see below) |
| `--docker-port` | no | Add `EXPOSE <port>` to the generated Dockerfile |
| `--force` | no | Overwrite an existing generated Dockerfile |
| `<package-dir>` | no | Package root directory (default: `.`) |

Manifest resources and relative `--resource` sources must stay inside the
project directory. To bundle an intentionally external file or directory,
specify an absolute source and a destination, such as
`--resource /opt/assets/icons=static/icons`. Files reached through a symlink,
or a junction on Windows, outside the selected source directory are rejected.

Build the example package above:

```sh
geblang build --entry myapp.main --out ./dist/myapp ./myapp
```

Or from inside the package directory:

```sh
cd myapp
geblang build --entry myapp.main --out ../dist/myapp
```

The output binary is set executable (`chmod 755`). On Unix you can run it
directly:

```sh
./dist/myapp
```

### Server binaries

`--serve` builds an entry written for
[serve mode](11b-serve-mode.md#serve-mode): the entry exports
`handle` and no `main`, and the build fails otherwise. The binary takes the
`geblang serve` flags, except `--dev`, and passes arguments after `--` to the
program:

```sh
geblang build --serve --entry site --out dist/site .
./dist/site --port 9000
./dist/site --host 0.0.0.0 --https-port 8443 --tls-cert cert.pem --tls-key key.pem
```

Without `--entry`, `--serve` builds the folder given as the package directory
as a [folder of pages](11b-serve-mode.md#serving-a-folder). The pages and
the shared `_` modules are compiled into the binary, and every file that
`geblang serve` would send as-is is bundled too, including files in linked
folders inside it; project manifests (`geblang.yaml`, `geblang.yml`, `geblang.json`) and `geblang.lock` files are not. The folder layout is kept, so a folder that holds only
pages still redirects to its trailing-slash path, and the binary answers
every path as `geblang serve` does without the folder:

```sh
geblang build --serve --out dist/site public
./dist/site --port 9000
```

### Capabilities in built binaries

Privileged capabilities - FFI, local ONNX inference, process control and
headless-browser automation - are off by default and are normally turned on
with a launch flag (`--allow-ffi`, `--allow-onnx`, `--allow-process-control`,
`--allow-browser`). A built binary has no launch-flag
step, so it carries its capabilities baked in at build time and just runs.

Declare them in `geblang.yaml`, the reproducible source of truth:

```yaml
permissions:
  ffi:
    enabled: true
    libraries:
      - glob: /opt/torch/lib/*.so
  onnx: true
  processControl: true
  browser: true
```

This same block also enables those capabilities for `geblang run` / `geblang
test` in the project, under the conditions below, so dev and the built binary
behave identically.

For `geblang run` and `geblang build`, the block applies only to a script or
build entry that lies inside one of the project's module roots: the `source`
directory and the `paths` entries, or the manifest's own directory when
`source` is not set. For `geblang test`, a test file anywhere under the
manifest's directory also qualifies, so tests in `tests/` beside `source: src`
get the grants. Each test file gets the launch flags plus the grants of its
own project's manifest only, also when one `geblang test` run covers files
from several projects. Paths are compared after resolving symlinks. The manifest
itself must not be a symbolic link, and on Unix it must also be owned by the current user and not writable by its group
or by others. When a condition fails, Geblang prints one warning to stderr
naming the manifest and the reason, and the program runs without those grants.
On Windows the owner and mode bits are not checked. `geblang doctor` shows
what the block grants in the current directory, or why it is ignored.

A built binary uses only the capabilities baked into it; it never reads a
`geblang.yaml` at run time.

Alternatively, pass them to `geblang build` for an ad-hoc build; the flags add to
whatever the manifest already declares:

```sh
geblang build --entry app.main --out ./dist/app \
  --allow-ffi '/opt/torch/lib/*.so' --allow-onnx --allow-process-control --allow-browser
```

The resolved capability set is recorded in the bundle, so the end user runs the
binary with no flags. A binary built without any of these stays locked down: a
gated call throws `PermissionError`, exactly as an unflagged `geblang run` would.

### Restricted binaries

`--restrict pure` builds a binary that always runs in
[restricted mode](17a-security.md#restricted-mode), without files, network,
processes, environment variables or host details. `--grant` gives single groups
back:

```sh
geblang build --entry app.main --out ./dist/app --restrict pure --grant env
```

A `restrict:` block in the project's `geblang.yaml`, or `GEBLANG_RESTRICT`,
has the same effect at build time but carries no grants. The person running
the binary can set `GEBLANG_RESTRICT=pure` to take the grants away, or to
restrict a binary built without the flag. Nothing they set can loosen it.

The build itself follows the policy too, so `embed(...)` needs `--grant fs`.
Resources can be bundled, but the program needs `fs` to read them. `--restrict`
cannot be combined with `--serve`, `--native` or an `--allow-*` flag, and a
`--runtime` binary older than 1.55.0 is refused.

[Limits](17a-security.md#resource-limits) are put into the binary the same way,
with or without `--restrict`:

```sh
geblang build --entry app.main --out ./dist/app --restrict pure \
  --max-time 5s --max-memory 128M
```

Limits in the project's manifest count too, and the lowest value is used. The
time starts when the program starts, after the binary has unpacked itself.
Nothing changes the limits of a built binary. They cannot be combined with
`--serve` or `--native`.

Restricted mode limits which functions the program can call. It is not by
itself, or together with limits, a safe way to run hostile code.

### Third-party notices

Alongside the binary, `geblang build` writes a `<output-path>.NOTICES.txt`
file containing the third-party attribution notices for the components the
binary embeds (the Geblang runtime and its dependencies). Ship this file with
the binary to keep the distribution licence-compliant. The same notices are
also available at runtime through the built-in `--geblang-notices` flag (below).

### Program arguments

Pass arguments the same way you would to any other binary:

```sh
./dist/myapp --port 8080 --verbose
```

The argument list is forwarded to the entry module's `main` function and is
available through `sys.args()`. A few runtime flags are reserved when they are
the first argument; see [Standard Flags Of Built Binaries](#standard-flags-of-built-binaries).

## Docker Output

`geblang build --docker` writes a `Dockerfile` into the output directory
alongside the binary (1.19.0). The image copies the binary and its
`NOTICES` sidecar into `gcr.io/distroless/base-debian12` (glibc included -
the binary links libc dynamically) and runs it as the entrypoint:

```sh
geblang build --entry app.main --out dist/app --docker --docker-port 8085 .
cd dist && docker build -t myapp . && docker run -p 8085:8085 myapp
```

`EXPOSE` is only emitted when `--docker-port` is given - a built binary is
not necessarily a server. With `--serve`, the image runs the binary with
`--host 0.0.0.0 --port <docker-port>` (port 8080 when `--docker-port` is not
given) and exposes that port, so the server is reachable from outside the
container. An existing `Dockerfile` is left unchanged
unless `--force` is passed, so manual edits survive rebuilds. Arguments
after `docker run <image>` flow to the binary as normal program
arguments; the standard flags below work inside the container too. The
typical reverse-proxy deployment runs the container on an internal port
and fronts it with nginx.

## Cross-Platform Builds

`geblang build` embeds the running runtime into the output, so by default the
binary it writes targets the platform you run it on. To build for another
platform, embed the bundle into a runtime compiled for that target instead:
`geblang build --runtime <path>` reads the runtime at that path rather than the
running one. Because the runtime is pure Go with no cgo it cross-compiles to any
supported target with the Go toolchain, and the bundle itself is platform-
independent, so any host can produce a binary for any target.

"Pure Go" means no C compiler is needed to build the runtime, not that the
binary has no system dependencies. To load shared libraries at runtime (for
FFI, ONNX and the `clib` modules), the binary uses the operating system's own
dynamic loader:

| Target | Runtime requirement |
|--------|---------------------|
| Linux | glibc: the dynamic loader, `libc.so.6`, `libdl.so.2` and `libpthread.so.0`. Debian, Ubuntu, Fedora and similar distributions qualify; musl-based images such as Alpine, and `scratch`, do not. The `--docker` output uses a distroless base that includes glibc. |
| macOS | The system libraries every macOS program links; nothing to install. |
| Windows | The standard Windows system DLLs; nothing to install. |

Optional features need more on the target: FFI, `clib.*` and ONNX need the
shared libraries they load, and browser automation needs a Chrome or Chromium
executable.

The shipped helper `scripts/cross-build.sh` does both steps (cross-compile the
runtime, then embed the bundle) from a source checkout; the Go toolchain is the
only requirement:

```sh
scripts/cross-build.sh --target linux/amd64   --entry app.main --out build/app
scripts/cross-build.sh --target darwin/arm64  --entry app.main --out build/app
scripts/cross-build.sh --target windows/amd64 --entry app.main --out build/app.exe
```

Any host (Linux, macOS, Windows) can build for `linux`, `darwin`, or `windows`
on `amd64` or `arm64`. The package directory is set with `--dir` (default: the
current directory); extra build flags go after `--`:

```sh
scripts/cross-build.sh --target linux/amd64 --entry app.main --out build/app -- --no-assert
```

### Windows limitations

Geblang builds and runs on Windows, but a few unix-oriented capabilities are
unavailable there and report a clear error at runtime; programs that do not use
them run unchanged:

- FFI (`ffi`, `clib.*`) and local ONNX inference (`onnx`) load native shared
  libraries through dlopen, which is unix-only here.
- Advisory file locking (`io.lock` / `io.tryLock`) is unix-only.
- The `hnsw` vector-store backend uses an exact brute-force index on Windows
  rather than the approximate HNSW graph; results are exact and performance
  differs on very large indexes.
- Interactive console widgets (`cli.choose` / `cli.multiChoose`) and the REPL
  line editor fall back to plain line input (no raw-key handling).

## Standard Flags Of Built Binaries

Every built binary answers a small set of runtime flags, recognised only
when they are the first argument:

| Flag | Effect |
|---|---|
| `--geblang-help` | Application name/version, usage, and this flag list |
| `--geblang-version` | `<name> <version>` from `geblang.yaml`, then `geblang <version>` and each bundled dependency package's name and version, one per line |
| `--geblang-notices` | Prints the embedded third-party licence notices |

When the entry `main` takes arguments (`main(list<string> args)`), every
other argument reaches the application unchanged, including `--help`,
`--version` and `--`, so the application owns its own options. An
application can print the same identity with `sys.appInfo()`.

When `main` takes no arguments, the shorter `--help`, `-h`, `--version`
and `--notices` (or `--licences`) forms are accepted as well.

## Full Example: A CLI Tool

Package layout:

```
greet/
  geblang.yaml
  src/
    greet/
      main.gb
      formatter.gb
```

`geblang.yaml`:

```yaml
name: greet
source: src
```

`src/greet/formatter.gb`:

```gb
module greet.formatter;

export func format(string name): string {
    return "Hello, " + name + "!";
}
```

`src/greet/main.gb`:

```gb
module greet.main;
import io;
import sys;
import greet.formatter as fmt;

export func main(list<string> args): void {
    if (args.length() == 0) {
        io.println("Usage: greet <name>");
        sys.exit(1);
    }
    io.println(fmt.format(args[0]));
}
```

Build and run:

```sh
geblang build --entry greet.main --out ./greet-bin ./greet
./greet-bin Ada
# Hello, Ada!
```

Both `greet.main` and `greet.formatter` are discovered automatically by the
import-graph walk and bundled together.

## Bundling Package Dependencies

Geblang's package installer places git dependencies under `vendor/`. Bundling
uses the same package resolver as normal execution, so imported dependency
modules are included automatically once they are installed.

Example application manifest:

```yaml
name: webapp
source: src
dependencies:
  authlib:
    git: https://example.com/authlib.git
    version: main
```

After running `geblang install`, the dependency is available at:

```
webapp/
  geblang.yaml
  src/
    main.gb
  vendor/
    authlib/
      geblang.yaml
      src/
        authlib/
          tokens.gb
```

Application code can import it normally:

```gb
module webapp.main;
import io;
import authlib.tokens as tokens;

export func main(list<string> args): void {
    io.println(tokens.issue("ada"));
}
```

Build the application:

```sh
geblang build --entry webapp.main --out ./webapp-bin ./webapp
```

The resulting executable contains `webapp.main`, `authlib.tokens`, any other
non-native modules reached from those imports, and the source stdlib modules
they need. The target machine does not need `vendor/`, `geblang.yaml`, or a
separate Geblang installation.

`geblang build` does not fetch missing dependencies. If `geblang.yaml` declares
a git dependency and `vendor/<name>/` is absent, run `geblang install` before
building.

## Full Example: A Web Server

```
webapi/
  geblang.yaml
  src/
    webapi/
      main.gb
      routes.gb
```

`geblang.yaml`:

```yaml
name: webapi
source: src
```

`src/webapi/routes.gb`:

```gb
module webapi.routes;
import http;
import web;

export func register(any app): void {
    web.get(
        app,
        "/",
        func(dict<string, any> request): http.Response {
            return http.jsonResponse({"status": "ok"});
        }
    );
}
```

`src/webapi/main.gb`:

```gb
module webapi.main;
import io;
import http;
import web;
import webapi.routes as routes;

export func main(list<string> args): void {
    let port = args.length() > 0 ? args[0] : "8080";
    let app = web.new();
    routes.register(app);
    io.println("Listening on :" + port);
    http.serve(
        "127.0.0.1:" + port,
        func(http.Request request): http.Response { return web.handle(app, request); }
    );
}
```

Build a distributable API server:

```sh
geblang build --entry webapi.main --out ./webapi-server ./webapi
./webapi-server 9000
```

## First-Run Extraction

On the first invocation of a bundled binary, the zip is extracted to a
temporary directory under the system temp path:

```
/tmp/geblang-<hash>/
  .geblang-bundle.lock
  .geblang-cache/
  BUNDLE.json
  src/
    ...
  stdlib/
    ...
```

The directory name includes a SHA-256 hash of the zip contents, so different
bundle versions use different directories and never collide. On subsequent runs,
the extracted directory already exists and extraction is skipped - the startup
overhead is paid only once. Every run of the same binary, including several
running at once, shares that one directory. The system temp path is the one the
OS reports: `$TMPDIR` on Linux and macOS (falling back to `/tmp`), and `%TMP%`
or `%TEMP%` on Windows. The extraction root is also exported to the program as
`GEBLANG_BUNDLE_DIR`.

### Private extraction directories

The extraction directory is created with mode `0700`, so only the user running
the binary can read or change the extracted program. Because its name is
predictable, a bundled binary reuses an existing `geblang-<hash>` directory
only when it is a real directory (not a symbolic link) owned by the current
user and not writable by its group or by others. Anything else at that path,
such as a directory another user created on a shared `/tmp`, a symbolic link
or a plain file, is left untouched and never run: the binary extracts to a
fresh private directory named `geblang-<hash>-<16 hex digits>` instead, runs
from there, and removes it when the program ends. That costs the one-time
extraction on every start until the path is cleared, so remove the offending
entry if you see such directories appear.

On Windows the system temp path is already private to each user, so the
directory type is checked but ownership and permissions are not.

### Cleaning up old extractions

Rebuilding a program changes its hash, so each build extracts to a new
directory. To stop these piling up, a bundled binary cleans up on startup:

- Each run marks its own directory as used, records its own executable path
  in the `.geblang-bundle.lock` file inside it, and holds a shared lock on that
  file for as long as the process lives. The
  lock is released by the operating system when the process exits, even after
  a crash.
- It then looks at the other `geblang-<64 hex digits>` directories (and the
  `geblang-<64 hex digits>-<16 hex digits>` private extractions) in the same
  temp path and removes those that no run has used for 30 days. A directory
  last used by a binary at the same path as the running one is removed
  straight away, so rebuilding a program in place does not leave its previous
  extraction behind. Directories owned by another user are never removed. A directory
  whose lock is held by a running instance is never removed, however long ago
  that instance started, so a long-running server keeps its files.
- Only directories with exactly that name shape and a lock file are considered.
  Directories left by binaries built before this feature have no lock file and
  are left alone; delete them by hand once no old binary is running.

Clean-up is best effort and silent: it looks at a bounded number of entries,
removes at most a few directories per start, and skips anything it lacks
permission to change. Locking uses `flock` on Linux and macOS and `LockFileEx`
on Windows.

### Bytecode cache

A bundled binary keeps its bytecode cache in `.geblang-cache/` inside its
extraction directory, never in the working directory, so running it leaves the
directory you run it from untouched. The precompiled bytecode is written there
at extraction time, and anything compiled while the program runs (such as the
small launcher that calls `main`) is cached there on first use, so later runs
compile nothing. The cache is removed with the extraction directory, and a
private fallback extraction discards its cache when the program ends.
`geblang run` and `geblang test` cache in the per-user bytecode cache described
in [Deployment](16-deployment.md).

## Inspecting A Bundle

Because the bundle is a valid zip appended to the binary, standard tools work:

```sh
# List bundled files
unzip -l ./dist/myapp

# Extract the source files manually
unzip ./dist/myapp -d ./bundle-contents
```

`BUNDLE.json` inside the zip records the entry module name, the Geblang version
the bundle was built with, and the canonical name, zip path, and source hash
for every bundled module.

## Native Compilation (Experimental)

> **Experimental and unstable.** `geblang build --native` is a preview of an
> ahead-of-time path that compiles a Geblang program to a standalone native
> binary by transpiling it to Go. The set of supported language features and
> stdlib modules below WILL change between releases, and the flag, its output,
> and its diagnostics are not yet covered by any stability guarantee. For
> production builds use plain `geblang build` (the bundled-interpreter binary),
> which supports the whole language.

Instead of bundling the interpreter, `geblang build --native` lowers the entry
program (and the stdlib modules it uses) to self-contained Go source and
compiles it with the local Go toolchain. For dispatch-bound code (tight loops,
recursion, virtual method dispatch) the result runs several times faster than
the bundled VM; gains shrink for allocation- or string-heavy code.

```sh
geblang build --native --entry <module> --out <path> [<package-dir>]
```

It requires a local Go toolchain at least as new as the one that built your
`geblang`, and builds offline (no module downloads). The entry convention is the
same as plain `geblang build`: the entry module must `export func main()` (or
`export func main(list<string> args)`, optionally returning `: int`); a missing
main is a build error.

### Safety: it fails at build time, never silently

The native compiler is a growing subset of the language. When it meets a feature
or stdlib function it does not yet support, it **fails the build with a clear
diagnostic** naming the file, line, and reason, and writes no binary. It never
emits a binary that behaves differently from the interpreter: supported programs
are byte-for-byte identical to `geblang run` / `geblang test`, and unsupported
ones do not build. So it is safe to try `--native` on any program and fall back
to `geblang build` if it reports something unsupported.

### What is supported

- The core language: functions, classes (inheritance and virtual dispatch),
  interfaces, generics, enums (data variants, instance methods, interface
  implementation, and the `values()` / `fromName()` static surface), `match`
  (type / list / enum / guard patterns), exceptions, generators, async/await,
  list and dict comprehensions, destructuring, closures and arrow functions, optional chaining, spread,
  named/optional/variadic arguments, `with`, string interpolation, slicing, and dynamic navigation of
  `any`-typed values (indexing and `as` casts, e.g. over a `json.parse` result).
- List and dict literals typed by where they go: `list<any> xs = [1, 2]`,
  `list<int | float>`, a union alias such as `type Num = int | float;
  list<Num>`, nested literals, and literals passed as arguments, returned,
  assigned or used as field defaults all take the declared element type.
- Lists and dicts are shared by reference exactly as in the interpreter:
  assignment, parameters, returns, fields, closure captures, collection
  elements, generators and async functions all alias one collection, so a
  mutation through any name is visible through every other.
- An existing typed list or dict (`list<int>`, `dict<string, int>`) used where
  a wider element type (`list<any>`, `list<int | float>`, `dict<string, any>`)
  is declared shares the same storage too, and a write through the wider name
  keeps the original element type (`cannot push string to list<int>`, as in
  the interpreter). Only the outer element, key or value type may widen:
  `list<list<int>>` to `list<any>` works, to `list<list<any>>` is a build
  diagnostic.
- Classes, interfaces and enums declared in another module of the package,
  whether imported by name (`from m import Store`, including `as` aliases) or
  used through the module (`m.Store(...)`, `m.Store` in type annotations,
  `m.Store.make()`, `catch (m.NotFound e)`): construction, fields, instance
  and static methods, inheritance, interface implementation and generic
  classes behave as in a single file. All modules compile into one native
  namespace, so two modules of one program may not declare a type with the
  same name (a build diagnostic).
- Reading a missing key from a typed dict (`d["x"]`, `d.get("x")`, nested,
  through a wider view) gives `null` as in the interpreter: printed,
  interpolated, compared with `==`, stored in a nullable or `any` slot, or
  defaulted with `??`. Where that `null` reaches a non-nullable slot or
  operator (a typed declaration, assignment, field, argument or return, an
  arithmetic or comparison operand, a condition, an index or a `for` loop),
  the program raises the interpreter's own error, such as `type error: cannot
  assign null to int`.
- Static fields, read and written through the class (`Config.level`,
  `Config.level += 1`, `Sub.level` for an inherited static) from top-level
  code, functions, methods, static methods, closures and other modules
  (`from m import Config` or `m.Config.level`). As in the interpreter, a class
  is declared when its statement runs: literal statics hold their value from
  then, computed ones run in member order, and reaching a static before the
  class is declared raises `"Config" is not declared`.
- Standard-library modules backed by the Go standard library: `io`, `sys`,
  `collections`, `math`, `json`, `strings` (including the regex methods),
  `encoding` (except `sanitizeHtml`, `decodeText` and `encodeText`), `crypt` (the hash functions), `time`,
  `random`, `re` (including compiled patterns), `bytes`, `url` (including the
  `URL` object), `csv`, `xml`, `datetime` (functional and object surfaces),
  `template`, `reflect`.

### What is not supported yet (these diagnose, use `geblang build`)

- Modules backed by third-party libraries: `yaml`, `toml`, `uuid`, `markdown`,
  `pcre`, `unicode` normalization, and `encoding.sanitizeHtml`, `decodeText` and
  `encodeText`. A host name with characters outside ASCII in `url` raises
  `ValueError` when the program runs; write it in its `xn--` form.
- Stateful / I/O modules: `db`, `http`, `net`, `sockets`, `log`, messaging, and
  similar.
- Calling a method on an `any`-typed value (cast it to a concrete type first);
  assigning into an `any`-typed index.
- Async function literals and async arrow functions; a `sortBy` / `maxBy`-style
  key callback whose key type the compiler cannot see (give the callback a
  return type with `func(...): int { ... }`).
- Arbitrary-precision integers: native arithmetic uses a fast machine-width path
  that wraps on overflow rather than promoting to big integers. An integer
  constant that does not fit in 64 bits is a diagnostic.
- Decimal arithmetic and comparison operators (casts to and from `decimal` are
  supported), and `int / int`, whose result is an exact decimal: cast an
  operand to `float` instead.
- An `int` value (not a literal) passed, returned, assigned or stored where a
  `float` or `decimal` is declared: convert it with `as float` or `as decimal`.
- Partial-application `_` placeholder arguments: use a typed wrapper function instead.
- Set literals, set comprehensions and generator comprehensions: use a list
  comprehension, or a generator function for lazy production. A typed set used
  where a wider element type is declared is also a diagnostic.
- The identity operators `is` and `is not`.
- Some static field forms, where the interpreter's `null` has no native
  equivalent or the initialisation order cannot be reproduced: decorators on a
  static field, statics on generic or error classes, a static of a
  non-nullable type without an initializer, a computed (non-literal) static
  initializer outside the entry module, and a computed initializer that reads
  a later computed non-nullable static of its own class. A computed
  non-nullable static read before its initializer runs by any other route
  stops the program with a runtime error instead of reading `null`.
- A missing key read from a typed dict of `int`, `float`, `bool`, `string`,
  list or enum values at a site whose `null` has no native form and whose
  interpreter error cannot be reproduced (for example a `?T` generic return, a
  nullable-return function literal, or an operand next to a call with side
  effects) stops the program with an uncatchable runtime error naming the
  key. Guard such reads with `hasKey()` or `??`.

### Performance note

Repeated string concatenation in a loop (`acc = acc + part`) is O(n^2) in the
generated Go because Go strings are immutable, so a tight concat loop can be
slower than the VM. Build large strings with a list and `join`.

## Limitations

- **OS and architecture**: a built binary runs on the OS and architecture it
  was produced for. Cross-compilation IS supported: `geblang build --runtime
  <path>` embeds the bundle into a runtime compiled for another target, and the
  shipped `scripts/cross-build.sh` helper does both steps (the runtime is pure
  Go and cross-compiles with `CGO_ENABLED=0`). See "Cross-Platform Builds"
  above.
- **No hot-reload**: Bundled source is extracted once and cached. Changes to
  the original source files have no effect on a built bundle.
- **Import-graph walking**: `geblang build` discovers modules by parsing import
  statements statically. Dynamic module loading (using string variables as
  import paths) is not currently traversed. Any module loaded this way must be
  imported explicitly elsewhere in the package so it is included in the bundle.
- **Vendored dependencies**: imported modules from installed package
  dependencies are bundled, but unimported files under `vendor/` are not copied
  wholesale.
- **Native extensions**: Go-backed `ext.*` extensions are not bundled. They must
  be present on the target machine alongside the bundle binary.
