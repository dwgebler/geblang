# VS Code extension

Geblang has a VS Code extension, published on the Visual Studio Marketplace as
`geblang.vscode-geblang`. Its source is in the `vscode-geblang/` directory of
the repository. It provides:

- **Syntax highlighting** for `.gb` files.
- **Live diagnostics** - parse and semantic errors appear as you type, via the
  built-in language server (`geblang lsp`).
- **Completion and signature help** for standard-library modules, functions,
  classes, and common language keywords.
- **Step debugging** - breakpoints, step over/into/out, call stack, and
  variable inspection, via the built-in debug adapter (`geblang dap`).
- **Formatting** through `geblang fmt`, a **Test Explorer** for `@test`
  methods, and **Run / Debug code lenses** above `func main()` and test
  classes.

## Installing From The Marketplace

The quickest way to get the extension is from the Visual Studio Marketplace.
Open the Extensions view in VS Code (`Ctrl+Shift+X` / `Cmd+Shift+X`), search
for `Geblang`, and click **Install**. Or install it from a terminal:

```sh
code --install-extension geblang.vscode-geblang
```

The extension uses the `geblang` toolchain already on your machine, so the
`geblang` binary must be on your `PATH`. See
[Getting Started](01-getting-started.md) for how to install it.

## Building The Extension

Build from source only if you want to change the extension or run a version
that is not published yet. You need the `geblang` binary on your `PATH` before
installing the extension. See [Getting Started](01-getting-started.md) for
build instructions.

### Option A - Docker (no Node.js required)

```sh
make vscode-build
```

This builds the extension inside a Docker container and writes the compiled
output to:

```
build/vscode/out/extension.js   compiled extension entry point
build/vscode/vsix/geblang.vsix  installable package (if vsce succeeded)
```

Install the VSIX from the terminal:

```sh
make vscode-install
# equivalent to:
code --install-extension build/vscode/vsix/geblang.vsix
```

> **WSL users:** do not use the VS Code GUI's *Install from VSIX...* dialog to
> install from a WSL path. VS Code on Windows cannot open VSIX files via
> `\\wsl.localhost\` UNC paths and will error with *"UNC host 'wsl.localhost'
> access is not allowed"*. Always install via `make vscode-install`, which
> copies the VSIX to the Windows temp directory before invoking `code`, so the
> path translation is handled automatically.

### Option B - Local Node.js

```sh
cd vscode-geblang
npm install
npm run compile
```

To also produce a VSIX package:

```sh
npx @vscode/vsce package --no-dependencies --out geblang.vsix
code --install-extension geblang.vsix
```

### Option C - Extension Development Host (no install needed)

Open the `vscode-geblang/` folder in VS Code, then press **F5**. VS Code
launches a second window with the extension already loaded. This is the fastest
path for iterating on the extension itself.

Prerequisite: run `npm install && npm run compile` first (or `make vscode-build`
to ensure `out/extension.js` exists).

## Requirements

| Requirement | Purpose |
|---|---|
| `geblang` on `PATH` | Language server and debug adapter |
| VS Code 1.80 or later | Extension host API |

If `geblang` is installed to a non-standard location, set the path in VS Code
settings (see [Settings](#settings) below).

## Features

### Syntax Highlighting

`.gb` files are highlighted automatically once the extension is active.
Keywords, types, string interpolation, operators, and comments are all
distinguished.

### Diagnostics

Open any `.gb` file and errors appear as red underlines immediately. Hover
over an underline to read the message. The Problems panel
(Ctrl+Shift+M / Cmd+Shift+M) lists all diagnostics across open files.

The language server runs `geblang lsp` as a subprocess. It re-analyses the
file on every change and sends results back to VS Code without touching the
file on disk.

Some problems have a quick fix (Ctrl+. / Cmd+. on the underline):

- A mistyped import offers the closest module names.
- A built-in type used without its import (`ambient-type`) offers the qualified
  name, such as `http.Request`, and adds the import when the file lacks it.
  `Pattern` offers one fix for `re` and one for `pcre`.

### Completion And Signature Help

The language server exposes the bundled standard library to VS Code:

- Type `import ` to complete module names such as `io`, `http`, `db`, `web`,
  `collections`, `reflect`, and `websocket`.
- Type a module member access such as `io.` or `db.` to complete exported
  functions and classes.
- Type a function call such as `http.listen(` or `db.query(` to see the
  expected parameters and return shape.

Completion metadata is provided by the `geblang lsp` process, so it works with
the same executable configured for diagnostics and debugging.

Typing `r.` completes the methods of the type `r` is declared with, whether `r`
is a variable, a parameter (`func handle(http.Request r)`), a loop variable or a
`case` binding. Nullable and generic types such as `?http.Request` and
`list<string>` work too, and so does an aliased (`h.Response`), imported or
renamed type name. Hovering any of these names describes the type. A variable
declared with `let` and no type gets no method list.

For explicitly typed primitive variables, completion and hover distinguish
fields from methods. Range fields appear as `start: int`, `end: int`, and
`step: int`; they do not offer call signatures. Both dictionary and
`collections` forms of `shortestPath` report `?list<any>`, since an unreachable
destination returns `null`.

### Project Module Navigation

Definition lookup, hover, completion and signature help also work for your own
modules. With `import app.foo` in scope:

- **Go to Definition** (F12) on `foo.bar` opens the module's source file at
  `bar`'s declaration. F12 on the `foo` alias itself opens the module file.
- Hovering `foo.bar` shows `bar`'s full signature and the module it is
  defined in.
- Typing `foo.` completes the module's exported members with their
  signatures. Members without `export` are not offered, apart from classes,
  interfaces and enums, which an importer may still name in a type
  annotation.
- Typing `foo.bar(` shows signature help for the imported function.

Aliased imports (`import app.foo as f`) and selective imports
(`from app.foo import bar`) resolve the same way. Modules are located with
the regular resolver, so anything importable from the workspace (including
manifest `paths` and installed dependencies) is navigable. Unsaved editor
buffers take precedence over the on-disk file.

### Rename

Use **Rename Symbol** (F2) on a lexical variable or function in the current file.
Class, member and parameter refactors, and ambiguous self-referencing
initializers, are rejected when the server cannot resolve every required
constructor, receiver or named-argument edit.

### Step Debugging

#### Quick start

1. Open a `.gb` file.
2. Click in the gutter to set a breakpoint (red dot).
3. Press **F5** - VS Code picks up the default launch configuration and starts
   the debug adapter.
4. Execution pauses at the breakpoint. Use the debug toolbar or keyboard
   shortcuts to step:

| Action | Shortcut |
|---|---|
| Continue | F5 |
| Step Over | F10 |
| Step Into | F11 |
| Step Out | Shift+F11 |
| Stop | Shift+F5 |

The **Variables** panel shows all local variables at the current scope. The
**Call Stack** panel shows the active call frames.

#### launch.json

For more control, add a `.vscode/launch.json` to your workspace:

```json
{
  "version": "0.2.0",
  "configurations": [
    {
      "type": "geblang",
      "request": "launch",
      "name": "Run current file",
      "program": "${file}",
      "cwd": "${workspaceFolder}",
      "stopOnEntry": false
    },
    {
      "type": "geblang",
      "request": "launch",
      "name": "Run with args",
      "program": "${workspaceFolder}/src/main.gb",
      "cwd": "${workspaceFolder}",
      "args": ["--verbose"],
      "stopOnEntry": true
    }
  ]
}
```

| Property | Type | Default | Description |
|---|---|---|---|
| `program` | string | (required) | Path to the `.gb` script to run |
| `cwd` | string | `${workspaceFolder}` | Working directory used when running and resolving local modules |
| `args` | string[] | `[]` | Arguments passed to the script |
| `stopOnEntry` | boolean | `false` | Pause at the first statement |
| `geblangPath` | string | `"geblang"` | Override the `geblang` binary path |

#### Debugging concurrent code

Breakpoints fire inside concurrent worker bodies, not just the main script:
`async.run` / `async.all` / `async.race` worker functions, lazy generator
bodies, and network request handlers.

Each running worker appears as its own entry in the **Call Stack** pane's
thread list. The main script is the first thread; workers are added as they
start and removed as they finish.

Hitting a breakpoint establishes a focused stop and asks every other evaluator
worker to park at its next statement boundary. This pause is cooperative:
workers currently inside a native or blocking operation may not park
immediately, so the adapter reports `allThreadsStopped: false`. **Continue**
(F5) resumes the focused thread and every worker that has parked. A step action
(Step Over / Into / Out) advances the selected thread in step mode and resumes
other parked threads in continue mode. This lets those threads satisfy channel,
lock, and task dependencies needed by the selected thread. They park again
when the next debugger stop is established.

The adapter also honours single-thread execution requests. When the client
issues Continue or a step with the single-thread flag set, only the selected
thread runs; the other parked workers stay suspended rather than being resumed.
The selected thread runs (or steps) until it stops again, at which point the
world is once more fully stopped. Single-thread execution is useful for
advancing one worker without letting the others make progress, but a thread
that depends on a suspended worker (for example, awaiting a channel it does not
feed itself) will not make progress until you resume the others with a normal
Continue. A normal (all-thread) Continue or step is unchanged and remains the
default.

Only the focused (stopped) thread is fully inspectable. Other worker threads
appear in the thread list but their call stack and variables are not
expandable while a different thread holds the stop.

Variable inspection and expression evaluation resolve against the selected
call frame. Selecting an outer frame in the Call Stack pane runs
evaluate/watch expressions in that frame's scope. Outer-frame inspection
covers parameters and enclosing scope; locals declared inside an outer
frame's body are not currently visible.

#### Known limitations

- The debug adapter runs scripts on the evaluator path. Scripts that require
  `--vm-strict` mode may behave differently under the debugger.
- Outer-frame inspection covers a frame's parameters and enclosing scope;
  locals declared inside an outer frame's body are not currently visible.
  Module-level variables are visible in the outermost frame.
- Disconnect and Terminate cancel debugger evaluations at Geblang statement
  boundaries, including work spawned with `async.run`. A native call that
  blocks inside an evaluation cannot be interrupted until that call returns.

## Commands

Open the Command Palette (`Ctrl+Shift+P` / `Cmd+Shift+P`) and search for
`Geblang` to run programs, build packages and manage the configured toolchain:

| Command | Action |
|---|---|
| **Geblang: Select Geblang Executable** | Browse for the toolchain binary and save its path in user settings. |
| **Geblang: Run Current File** | Run the active `.gb` file in a terminal. |
| **Geblang: Open REPL** | Start an interactive session in a terminal. |
| **Geblang: Run Doctor** | Run `geblang doctor` in a terminal to report the toolchain and environment. |
| **Geblang: Build Project** | Enter the entry module and output path, then build as a VS Code task. In a multi-root workspace, select the package folder first. |
| **Geblang: Clean Bytecode Cache** | Run `geblang cache clean` in a terminal. |
| **Geblang: Restart Language Server** | Stop and relaunch the language server after rebuilding or upgrading the toolchain. |
| **Geblang: Show Language Server Output** | Open the language-server output channel to inspect startup and diagnostic messages. |

For **Build Project**, open the package folder containing `geblang.yaml`.
The entry is a module name such as `app.main`, not a `.gb` filename, and must
export `main()`. Relative output paths are resolved from the selected folder.
WSL builds translate Windows absolute paths and relative backslash separators
to Linux paths, and produce Linux executables.
Cancelling either prompt leaves the build unstarted. See
[Bundling](13-bundling.md) for the entry-point contract and more build options.

## Settings

Open **File > Preferences > Settings** (or Cmd+, on macOS) and search for
`geblang`.

| Setting | Default | Description |
|---|---|---|
| `geblang.executablePath` | `"geblang"` | Absolute path to the `geblang` binary. Useful when `geblang` is not on the system `PATH`. |
| `geblang.executionMode` | `"auto"` | Launch mode: `auto`, `native`, or `wsl`. `auto` runs native executables directly and uses `wsl.exe` only for Linux/WSL paths on Windows. |
| `geblang.serverHost` | `"127.0.0.1"` | Machine setting for the bind address of LSP/DAP TCP servers launched through WSL from Windows. Must be a concrete interface address; wildcard addresses are rejected. See [WSL2 setup](#wsl2-ubuntu-on-windows). |
| `geblang.format.clean` | `false` | Format with `geblang fmt --clean`: drop redundant parentheses and flatten multi-line operator and method chains. |

Example `settings.json` entry:

```json
{
  "geblang.executablePath": "/usr/local/bin/geblang",
  "geblang.executionMode": "auto"
}
```

On native Windows, point `geblang.executablePath` at `geblang.exe` or leave it
as `geblang` if the executable is on `PATH`. On Windows with WSL, set the path
to a Linux path such as `/home/me/bin/geblang` and leave
`geblang.executionMode` as `auto`, or set it explicitly to `wsl`.

## WSL2 (Ubuntu on Windows)

Choose which environment hosts the Geblang extension:

| VS Code window | Extension and toolchain run in | LSP/DAP transport |
|---|---|---|
| Remote WSL window, connected to Ubuntu | Ubuntu | stdin/stdout |
| Local Windows window using a Linux executable | Default WSL distribution | TCP via `wsl.exe` |

### Remote WSL window

Install VS Code on Windows and Microsoft's
[WSL extension](https://code.visualstudio.com/docs/remote/wsl). In Ubuntu,
install the Linux Geblang binary and verify it:

```sh
command -v geblang
geblang --version
```

Open your project with `code .` from its Ubuntu directory, or use **WSL: Reopen
Folder in WSL**. Confirm that the window shows a WSL connection to Ubuntu.
In Extensions, install **Geblang** in the Ubuntu environment; a local Windows
installation alone does not activate the workspace extension there.

Open **Preferences: Open Remote Settings (JSON)** and configure the Linux path
reported by `command -v`, for example:

```json
{
  "geblang.executablePath": "/usr/local/bin/geblang",
  "geblang.executionMode": "auto"
}
```

Here the extension host is Linux, so `auto` starts both servers directly over
stdin/stdout. `geblang.serverHost` is unused, and no TCP forwarding is needed.

### Local Windows window with a WSL executable

Use extension 1.7.2 with Geblang 1.47.1 or later for the `--host` transport
option. Install Geblang inside Ubuntu and the extension in local Windows VS
Code. From PowerShell, check the installed distributions:

```powershell
wsl --list --verbose
```

Ubuntu should show WSL version `2`. The extension launches the **default**
distribution. If Geblang is installed in Ubuntu and another distribution is
the default, select Ubuntu with `wsl --set-default Ubuntu` (use its actual name
from the list). Verify the exact Linux executable path from Windows:

```powershell
wsl -e /usr/local/bin/geblang --version
wsl -e /usr/local/bin/geblang lsp --help
wsl -e /usr/local/bin/geblang dap --help
```

Both server help pages should list `--tcp`, `--port` and `--host`. In VS Code's
**user** settings, use that same Linux path:

```json
{
  "geblang.executablePath": "/usr/local/bin/geblang",
  "geblang.executionMode": "auto",
  "geblang.serverHost": "127.0.0.1"
}
```

Use an absolute Linux executable path so `auto` selects WSL. Open the project
through its `\\wsl.localhost\Ubuntu\...` path or a Windows folder accessible
inside WSL. The extension starts separate LSP and DAP servers through
`wsl.exe`, each with a dynamically chosen TCP port. Both bind to loopback by
default. Windows normally reaches these through WSL's localhost forwarding;
mirrored networking also supports localhost connections. See Microsoft's
[WSL networking guide](https://learn.microsoft.com/en-us/windows/wsl/networking).

### Verify language support and debugging

1. Open a saved `.gb` file that imports `io`. Type `io.` and check completion;
   hover a symbol to check that the language server responds.
2. Run **Geblang: Show Language Server Output** if startup fails. After changing
   the executable or transport settings, use **Geblang: Restart Language Server**.
3. Set a breakpoint on an executable statement and press **F5**. Confirm it
   binds, pauses and shows local variables. This tests DAP separately from LSP.
4. If only debugging fails, check `launch.json` for a `geblangPath` override:
   it takes precedence over `geblang.executablePath` for the debug adapter.

### When localhost forwarding is disabled

For a local Windows window, first check whether your WSL networking settings
disable localhost forwarding. Restoring it lets the default loopback binding
work. A Remote WSL window avoids this TCP hop entirely.

For NAT networking, the Windows file `%UserProfile%\.wslconfig` can enable it:

```ini
[wsl2]
localhostForwarding=true
```

Save work before applying this change: `wsl --shutdown` from PowerShell stops
all running WSL distributions. Start Ubuntu again, then reopen the project.
See Microsoft's [.wslconfig reference](https://learn.microsoft.com/en-us/windows/wsl/wsl-config).

If forwarding must remain disabled, obtain Ubuntu's interface address from
PowerShell:

```powershell
wsl -d Ubuntu hostname -I
```

Set `geblang.serverHost` in **user** settings to the WSL address reachable from
Windows, then restart the language server and start a new debug session. This
setting controls both the bind address and the address the client connects to.
Recheck it after WSL restarts, since the address can change. Wildcard
addresses such as `0.0.0.0` or `::` are rejected: the extension shows an error
and does not launch the servers, and `geblang lsp`/`geblang dap` refuse them
too.

TCP clients are unauthenticated and DAP can evaluate code. Use an explicitly
chosen trusted interface or tunnel; binding a LAN interface makes the servers
reachable from that network. Keep the loopback default when it works.

## Troubleshooting

**"UNC host 'wsl.localhost' access is not allowed" when installing VSIX**
You are on Windows with WSL and used the GUI's *Install from VSIX...* dialog to
navigate to a file under `\\wsl.localhost\`. VS Code cannot install VSIXs via
UNC paths. Run `make vscode-install` from your WSL terminal instead - it copies
the VSIX to `C:\Windows\Temp\` before calling `code`, so the Windows process
gets a native path it can read.

**Syntax highlighting not working**
Confirm the extension is active: open the Extensions panel and check that
*Geblang* is listed and enabled.

**No diagnostics appearing**
Check the Output panel (Ctrl+Shift+U / Cmd+Shift+U), select **Geblang
Language Server** from the dropdown, and look for startup errors. The most
common cause is `geblang` not being found on `PATH`. Set
`geblang.executablePath` to the full binary path.

**Breakpoints not binding**
Ensure the file is saved before starting a debug session. Breakpoints in
unsaved buffers are shown as grey (unverified) and will not pause execution.

**Debug session exits immediately**
The script may have a parse error. Check the Debug Console for the error
message, fix it, and re-launch.
