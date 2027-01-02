# Getting started

## Installation

Install a pre-built binary, run the official Docker image, or build from source.
The binary includes the standard library. Building from source also lets you
develop the toolchain and build the VS Code extension.

### Pre-built release binaries

The [downloads page](https://geblang.com/downloads) links to the release archives
for Linux, macOS and Windows. You can also choose an archive from the
[GitHub releases](https://github.com/dwgebler/geblang/releases/latest).

Choose your operating system and processor architecture, extract the archive,
and put `geblang` (`geblang.exe` on Windows) on your `PATH`, following
[the PATH instructions below](#add-geblang-to-your-path). For WSL, use a Linux
archive and install it inside WSL. Go and a separate stdlib installation are
not required. Verify the installation with `geblang --version`.

### Docker (official image)

The official image ships the CLI and the standard library, so you can run
Geblang without installing Go or building anything. The `latest` tag always
tracks the newest release.

```sh
docker pull dwgebler/geblang        # same as dwgebler/geblang:latest

# Run a script from the current directory (mounted at /app):
docker run --rm -v "$PWD":/app dwgebler/geblang hello.gb

# Start the REPL:
docker run --rm -it dwgebler/geblang repl

# Run tests:
docker run --rm -v "$PWD":/app dwgebler/geblang test tests/

# Pin a specific release instead of latest:
docker run --rm -v "$PWD":/app dwgebler/geblang:1.59.0 hello.gb
```

The entrypoint is `geblang`, so anything after the image name is passed straight
to the CLI (`run`, `test`, `build`, `fmt`, ...). The working directory is
`/app`; mount your project there. The image is built on a glibc base, so FFI
(`dlopen`) works for shared libraries you install or mount in.

To ship a containerised application, base your image on it:

```dockerfile
FROM dwgebler/geblang:latest
WORKDIR /app
COPY . /app
CMD ["main.gb"]
```

### Build from source

Building from source gives you a `geblang` binary on your `PATH` and the option
to build the VS Code extension.

#### Prerequisites

Choose a build path before you start:

| Path | Tools required |
|---|---|
| Local Go build | Go 1.27.4 or newer (matching `go.mod`), `make`, Git |
| Docker build | Docker, `make`, Git |

You only need one of these, not both. The Go path gives the fastest build and
development loop. The Docker path avoids installing Go on the host.

To build and install the VS Code extension you also need one of:

| Extension path | Tools required |
|---|---|
| Docker (recommended) | Docker (already required for Docker build) |
| Local Node.js | Node.js 18 or newer, npm |

The Docker extension path requires no Node.js. If you already chose the Docker
build path for Geblang itself, no additional tools are needed.

#### Get the source

```sh
git clone https://github.com/dwgebler/geblang.git
cd geblang
```

#### Build the binary

**With Go:**

```sh
make build
```

This produces a `geblang` binary in the current directory.

**With Docker:**

```sh
make docker-build
```

This writes the binary and bundled stdlib to:

```
build/geblang
build/stdlib/
```

Use the Docker path when you do not want to install Go locally.

### Add Geblang to your PATH

The `geblang` binary must be on your `PATH` for the VS Code extension, the
REPL, and all other tooling to work.

The binary is self-contained: it embeds the standard library, so copying just
the `geblang` file anywhere is enough - no extra files and no environment
variables. (To develop against a stdlib checkout instead, point `GEBLANG_STDLIB`
at it; see [Modules](07-modules-packages.md).)

The copy commands below assume the current directory contains the extracted or
locally built binary. For a Docker source build, use `build/geblang` instead.

**Linux and macOS:**

```sh
sudo cp geblang /usr/local/bin/
```

Or, without `sudo`, into a user-local directory:

```sh
mkdir -p ~/.local/bin
cp geblang ~/.local/bin/
# Add to your shell profile if ~/.local/bin is not already on PATH:
echo 'export PATH="$HOME/.local/bin:$PATH"' >> ~/.bashrc  # or ~/.zshrc
source ~/.bashrc
```

Verify:

```sh
geblang --version
```

**WSL (Windows Subsystem for Linux):**

The same Linux instructions apply. Run them inside your WSL terminal.
`/usr/local/bin/geblang` is a Linux path  -  VS Code's Remote WSL extension will
call it from Linux automatically.

**Windows (native):**

Copy the extracted `geblang.exe` to a directory on your `PATH` (for example, a
`bin\` folder under your user profile that you have added to `%PATH%`).

If building from source, use PowerShell or Command Prompt with Go installed:

```sh
go build -o geblang.exe ./cmd/geblang
```

Then copy the resulting `geblang.exe` to that directory.

Alternatively, `go install` places the binary directly in `%GOPATH%\bin`:

```sh
go install ./cmd/geblang
```

If `%GOPATH%\bin` is on your `PATH` this is the simplest option on Windows.

## Your first program

Create a file named `hello.gb` containing:

<!-- doctest:run -->
```gb
import io;

io.println("Hello, world!");
```

Expected output:

```text
Hello, world!
```

Run it from the directory containing `hello.gb`:

```sh
geblang run hello.gb
```

The VM runs scripts by default. To run the same program on the evaluator, use:

```sh
geblang run --disable-vm hello.gb
```

Both commands produce the output above. With Docker, run
`docker run --rm -v "$PWD":/app dwgebler/geblang hello.gb` from that directory.

## VS Code IDE Setup

The VS Code extension provides syntax highlighting, live error diagnostics,
completion, and step debugging for `.gb` files. It is published on the Visual
Studio Marketplace: open the Extensions view in VS Code, search for `Geblang`,
and click **Install**, or run:

```sh
code --install-extension geblang.vscode-geblang
```

If you installed it this way, skip to Step 3 below. The source lives in
`vscode-geblang/` inside the repository; Steps 1 and 2 build and install it
from source instead.

### Step 1  -  Build the extension

**Option A: Docker (no Node.js needed)**

```sh
make vscode-build
```

This builds the extension inside a container and writes the output to:

```
build/vscode/out/extension.js   compiled extension
build/vscode/vsix/geblang.vsix  installable package
```

**Option B: Local Node.js**

```sh
cd vscode-geblang
npm install
npm run compile
npx @vscode/vsce package --no-dependencies --out geblang.vsix
cd ..
```

The `geblang.vsix` file is produced inside `vscode-geblang/`.

### Step 2  -  Install the extension

**Linux and macOS:**

```sh
make vscode-install
```

Or equivalently:

```sh
code --install-extension build/vscode/vsix/geblang.vsix
```

**WSL:**

Always install via `make vscode-install` from the WSL terminal:

```sh
make vscode-install
```

This copies the VSIX to `C:\Windows\Temp\` and passes that path to `code`,
avoiding the *"UNC host 'wsl.localhost' access is not allowed"* error that
occurs when VS Code tries to open a VSIX from a `\\wsl.localhost\` path
directly. Never use the VS Code GUI's *Extensions to Install from VSIX...* dialog
to navigate to a file inside WSL  -  use the command above instead.

**Windows (native):**

From PowerShell or Command Prompt, after building with Option B above:

```sh
code --install-extension vscode-geblang\geblang.vsix
```

Or use the VS Code GUI: open the Extensions panel, click the `...` menu, choose
*Install from VSIX...*, and browse to the file.

### Step 3  -  Configure VS Code

Open VS Code Settings (`Ctrl+,` / `Cmd+,`) and search for `geblang`.

| Setting | Default | When to change |
|---|---|---|
| `geblang.executablePath` | `"geblang"` | Set to the full binary path if `geblang` is not on `PATH` |
| `geblang.executionMode` | `"auto"` | Leave as `auto`; change to `wsl` only if auto-detection fails |

**WSL-specific:** leave `geblang.executablePath` as a Linux path such as
`/usr/local/bin/geblang`. The extension knows to call it through `wsl.exe` when
needed. Do not point it at a Windows path.

For Remote WSL versus Windows-hosted setup, transport settings and separate
language-server/debugger checks, see
[WSL2 (Ubuntu on Windows)](14-vscode-extension.md#wsl2-ubuntu-on-windows).

Example `settings.json` snippet:

```json
{
  "geblang.executablePath": "/usr/local/bin/geblang"
}
```

### Step 4  -  Verify the setup

1. Open a `.gb` file. The syntax should be highlighted immediately.
2. Introduce a deliberate error (delete a semicolon, reference an unknown
   identifier). A red underline should appear within a second or two.
3. Fix the error. Press **F5** to start a debug session. Set a breakpoint and
   confirm execution pauses there.

If diagnostics are not appearing, open the Output panel (`Ctrl+Shift+U` /
`Cmd+Shift+U`), select **Geblang Language Server** from the dropdown, and check
for startup errors. The most common cause is `geblang` not being found  -  set
`geblang.executablePath` to the full path.

### Debugging features

Once the extension is active:

- **Breakpoints**: click in the editor gutter to set them, press **F5** to
  start debugging.
- **Variable inspection**: the Variables panel shows local values when paused.
- **Expression evaluation**: open the Debug Console (`Ctrl+Shift+Y`) and type
  any Geblang expression while paused at a breakpoint. Hover over a variable in
  the editor to see its value inline.
- **Watch expressions**: add expressions in the Watch panel to re-evaluate them
  at each pause.

| Action | Shortcut |
|---|---|
| Start / Continue | F5 |
| Step Over | F10 |
| Step Into | F11 |
| Step Out | Shift+F11 |
| Stop | Shift+F5 |

## Claude Code skill

Geblang ships a Claude Code skill that equips Claude to write, run, test, check,
format, build, and bundle Geblang correctly: the idioms, the cross-language
gotchas (`//` is integer division, `parent()` not `super`, decimal-default
literals), the standard-library surface, and the `geblang` CLI workflow.

It lives at `.claude/skills/geblang/` in the source tree. Claude Code loads it
automatically as a project skill when you work inside a checkout of the
repository. To use it in any project, copy it into your user skills:

```sh
cp -r .claude/skills/geblang ~/.claude/skills/geblang
```

## Running Scripts

```sh
geblang script.gb
geblang --disable-vm script.gb
geblang --vm-strict script.gb
geblang --trace-exec script.gb
```

By default Geblang compiles to bytecode and runs on the VM. `--trace-exec`
prints which execution path was used:

```sh
geblang --trace-exec examples/core.gb
```

Run an executable module with `-m`. The module is resolved like any import and
its exported `main` is called; a `main(args)` receives the remaining arguments,
and a `main()` with no parameters is called without them:

```sh
geblang -m http.server 8080
```

Serve a file's exported `handle(http.Request): http.Response` function over HTTP,
without writing a server, with `geblang serve` (see
[Serve mode](11b-serve-mode.md#serve-mode)):

```sh
geblang serve app.gb --port 8080
```

## REPL

```sh
geblang
geblang repl
```

The REPL supports declarations, imports, multi-line input, history, and
completion. REPL commands:

```text
:help              show available commands
:quit, :exit, :q   exit
:reset             clear all bindings and imports
:load file         execute a .gb file into the session
:vars              list current bindings
:imports           list imported modules
:stdlib            list all standard-library modules
:modules           list imports and loaded extensions
:members <module>  list a module's members
:mode              show current execution mode
:history           show command history
```

Expression results print automatically. Imported module names are constants for
the session lifetime; use `:reset` to start fresh.

## Checking Code

```sh
geblang check script.gb
geblang check src/
geblang check --json src/
geblang check --no-lint src/
geblang check --strict src/
```

`check` parses, semantically analyses, and lints without executing. A directory
argument covers every `.gb` file under it at any depth, skipping `vendor/` and
hidden directories unless you name them directly. It validates
imports using the same path rules used at runtime. Lint warnings (unused imports,
unreachable statements) are reported but do not fail the command unless
`--strict` is used.

Type-level checks include:

- Unknown type names in any annotation position (parameter, return, field,
  variable, generic argument, catch clause, or `as` cast) are errors:
  `error[semantic]: unknown type "FakeType" in parameter x of function f`
- Type checks run inside class method bodies: mismatched return types and
  argument types against declared annotations are caught statically.
- A module-qualified type name whose module does not export that name is
  flagged: `error[type]: shapes has no exported type NonExistent`
- A call to a method that a native result object does not have, such as
  `r.ok()` on the `process.Result` from `process.run`, is an error:
  `error[semantic]: process.Result has no method ok`
- So is an unknown method on the result of a call whose type is certain, such as
  `words.map((w) => w.trim()).size()`: `error[semantic]: list has no method size`
- Elements of a typed list, dict or set are checked as their declared type, in
  `rows[0].sizes()` and in `for (row in rows)`:
  `error[semantic]: Row has no method sizes`
- A cast between built-in types that fails for every value is an error:
  `error[semantic]: cannot cast list to int`

Static-analysis errors are also enforced by `geblang run`: a script that fails
`check` because of a no-matching-overload call, a type mismatch, or any other
hard error aborts before the first statement runs instead of executing partway
through and crashing. Warnings print to stderr but do not block execution.
`check` remains the place to discover all findings up front (CI / pre-commit
hook).

Generate API documentation from docblocks:

```sh
geblang doc src/
geblang doc --format json src/
geblang doc --out build/api.md src/
```

## Testing

Save this test as `tests/sample_test.gb`:

```gb
import test;

class SampleTest extends test.Test {
    @test
    func addition(): void {
        this.assertEquals(4, 2 + 2);
    }
}
```

Run it:

```sh
geblang test tests/sample_test.gb
geblang test --runtime=evaluator tests/sample_test.gb
geblang test --tag fast tests
```

Tests run on the VM by default; `--runtime=evaluator` selects the tree-walking
evaluator. Test discovery scans for `_test.gb` files when the path is a directory.

## Cache And Diagnostics

Bytecode cache files are written to your per-user cache directory
(`geblang/bytecode` under `$XDG_CACHE_HOME` or `~/.cache` on Linux; see
[Deployment](16-deployment.md) for other systems), in one directory
per `geblang` binary (named for its version and build ID), so switching
between builds never loads bytecode another build compiled. A cached file is
checked and compiled again when it, or any module it imports directly or
indirectly, changes.

```sh
geblang cache stats
geblang cache clean
geblang doctor
```

`cache clean` removes the bytecode cache and, beside it, the copies of the
standard library that other Geblang builds extracted
(`stdlib-<version>-<hash>`), and prints each copy it removes. An older Geblang
that is still running reads its standard library from such a copy, so importing
a standard library module there can fail afterwards. Stop it first, or start it
again after cleaning: it extracts a new copy when it starts.

`cache stats` prints the cache's folder, its number of files, their size and
the size limit, both in bytes (`--json` for the same as JSON). The limit is
512 MB: past it, the entries written longest ago are removed. Set
`GEBLANG_CACHE_LIMIT_MB` to change it, or to `off` for no limit; see
[Bytecode cache](16-deployment.md#bytecode-cache).

`doctor` reports version, working directory, Go toolchain lookup, whether
[native builds](13-bundling.md#setting-up-go) can run, package
manifest discovery, cache status, and the capabilities the manifest's
`permissions:` block grants a script in the working directory. When the
manifest is not honoured there it prints `permissions: ignored: <reason>`, and
a `test permissions:` line when a test file there would be treated
differently. When the manifest or `GEBLANG_RESTRICT` asks for
[restricted mode](17a-security.md#restricted-mode), it prints that instead, and
where the request comes from, with any limits the manifest sets. Run it first when diagnosing an environment problem.
