# Packages and projects

<!-- docsite:split-from 07-modules-packages.md -->

A script is one file and needs nothing else. A **package** is a folder with a
`geblang.yaml` file, which names the project, says where its code is and lists the
packages it depends on. This chapter shows how to lay out a project, use other
people's packages, and support more than one Geblang version. It assumes you have
read [Modules](07-modules-packages.md).

| You want to | See |
|---|---|
| Decide where files go | [Project layout](#project-layout) |
| Create a package | [Package manifest](#package-manifest) |
| Use a package from Git or from another folder | [Dependencies](#dependencies) |
| Keep several packages in one repository | [Workspaces](#workspaces) |
| Find out which file an import loads | [Explain module resolution](#explain-module-resolution) |
| Run on several Geblang versions | [Supporting several versions](#supporting-several-geblang-versions) |

## Project layout

You can arrange files as you like. Start with the smallest shape below that fits,
and move to the next one when you need it. Nothing has to be rewritten on the
way.

### A script

One file and no manifest. Run it with `geblang run hello.gb`. Imports reach
built-in modules and files beside the script.

```text
hello.gb
```

### A package with flat modules

When the program outgrows one file, run `geblang init` to write a
`geblang.yaml`, and keep one module for each part of the program in `src/`. Let
the main file only read arguments and call the others. You can then import and
test the rest without running the program.

```text
geblang.yaml       # name: tally, source: src
src/
  main.gb          # module main; export func main(list<string> args): int
  counter.gb       # module counter;
  report.gb        # module report;
tests/
  counter_test.gb  # import counter;
```

`geblang run -m main` calls the exported `main`, and `geblang test tests/` runs
the tests.

Short module names have a catch: they must differ from every built-in module.
`config`, `log`, `http`, `web` and the other
[reserved names](07-modules-packages.md#reserved-built-in-module-names) are taken,
so `import config` gives you the built-in module and never your `src/config.gb`.
`geblang resolve NAME` prints `builtin: NAME`, or a path in the standard library,
for a reserved name.

### A package with namespaced modules

Start every module name with the package's own name, and it can never collide with
a built-in module. Prefer this for anything you publish or expect to grow. With
`name: tally` in `geblang.yaml`, `src/config.gb` declares `module tally.config;`
and is imported as `import tally.config as config;`, from `src/` and from
`tests/` alike. A module in the package that declares a short name such as
`module counter;` can also be imported by its full name, `tally.counter`.

### Subdirectories by concern

Later, group modules into folders. The folder becomes part of the module name, so
the name must start with the package's:
`module web.routes;` is rejected because `web` is reserved, while
`module expense.web.routes;` is fine.

```text
geblang.yaml       # name: expense
src/
  main.gb          # module main;
  config.gb        # module expense.config;
  domain/
    expense.gb     # module expense.domain.expense; classes and domain rules
  storage/
    repository.gb  # module expense.storage.repository; persistence
  web/
    routes.gb      # module expense.web.routes; HTTP route registration
tests/
  domain/
    expense_test.gb
  storage/
    repository_test.gb
```

Name folders after what the code is about, such as `domain`, `storage` or
`billing`, rather than after the kind of file in them, and keep each module
small enough to read in one sitting. `examples/expense_tracker/` is a small
multi-module application.

### Where tests go

`geblang test DIR` runs every `*_test.gb` file under `DIR`. A separate `tests/`
directory, mirroring `src/`, keeps test files out of the source tree; a
`counter_test.gb` beside `counter.gb` also works and suits small packages.

Helpers that only tests use, such as fixtures or a schema loader, live in
`tests/` under the `<package>.tests` namespace:

```text
tests/
  fixtures.gb        # module tally.tests.fixtures;
  support/db.gb      # module tally.tests.support.db;
  counter_test.gb    # import tally.tests.fixtures as fixtures;
```

These names resolve only for code that starts inside `tests/`: a test file, a
helper, or a script run as `geblang run tests/try.gb`. A program that starts in
`src/` cannot import them, and `geblang build`, which resolves from the package
directory, never includes them. Test files are never bundled either:
`geblang build` includes only the modules the entry point imports.

### Several packages

When parts of a project need their own manifests, versions or dependencies,
such as a shared domain package used by an API and a worker, make it a
[workspace](#workspaces) of packages, each with one of the layouts above.

## Package manifest

`geblang init` creates the `geblang.yaml` file, called the manifest, that turns a
folder into a package:

```sh
geblang init                                  # name inferred from the directory
geblang init --name acme.tools --source src
```

It starts with `version: 0.1.0` and `source: src`, and creates the source folder.
Without `--name`, the package takes the folder's name. It does not overwrite an
existing manifest unless you add `--force`.

`geblang`, `geblang test`, `geblang build` and `geblang check` look for a manifest
beside the current file and then in each folder above it, so one manifest covers
everything below it. The names `geblang.yml` and `geblang.json` work too.

### Fields

A manifest with every common field:

```yaml
name: acme.tools          # package namespace (the canonical module prefix)
version: 0.1.0            # informational; also embedded by geblang build
source: src               # primary module root, relative to the manifest
paths:                    # extra module roots, relative to the manifest
  - generated
resources:                # files embedded into a geblang build binary
  - templates
  - assets
dependencies:             # other packages, by dependency key (see below)
  shared: ../shared
  httplib:
    git: https://github.com/acme/httplib
    version: v1.4.0
```

| Field | Purpose |
|-------|---------|
| `name` | The package namespace and canonical module prefix. With `source: src`, the file `src/app/users.gb` is imported as `import app.users;`. Pick a top-level namespace you own (e.g. `acme.*`) to avoid colliding with a reserved built-in name. |
| `version` | Free-form version string. Resolution ignores it; `geblang build` embeds it as the binary's version (shown by the built binary's `--version`). |
| `source` | The primary module root, a single directory. Its tree resolves as modules: `import app.users;` finds `<source>/app/users.gb` or `<source>/app/users/init.gb`. When omitted, the manifest's own directory is the root. |
| `paths` | Additional module roots, each relative to the manifest, searched after `source`. Use for generated or co-located code that should also resolve as modules. `modulePaths` is accepted as an alias and merged in. |
| `resources` | Files and directories embedded into the binary by `geblang build`, so a single-file release can read them at runtime. They are not part of the import tree. See the Bundling chapter for details. |
| `dependencies` | Other packages this one imports: a local path, Git repository, or explicitly named workspace member (next section). |
| `permissions` | Privileged capabilities the project's scripts and built binaries get. See [Capabilities in built binaries](13-bundling.md#capabilities-in-built-binaries). |
| `restrict` | `preset: pure` runs the project's programs in [restricted mode](17a-security.md#restricted-mode). `limits` adds [resource limits](17a-security.md#resource-limits) such as `{time: 5s, memory: 128M}`. No other key is accepted, and the block cannot grant anything, turn the mode off or raise a limit. |

A nested `package:` block with `name:` and `version:` keys is accepted as an
alternative to the top-level `name` and `version`.

## Dependencies

To use another package, list it under `dependencies:` with a key of your choice and
where to find it: a Git repository, a folder, or a member of the same
[workspace](#workspaces).

**Import it by its own name, not by your key.** If you list a package as `shared`
and its manifest says `name: acme.tools`, import its modules as `acme.tools.*`. A
package may keep `acme.tools.users` in `src/acme/tools/users.gb` or in
`src/users.gb`. Both work, and the longer path is tried first.

### Packages in another folder

Give the path as a plain string, or as `path:`; they mean the same. A relative
path starts from the manifest. A leading `~` is your home folder, and `$VAR` and
`${VAR}` come from the environment:

```yaml
dependencies:
  shared: ../shared
  widgets:
    path: ../packages/widgets
  vendored:
    path: /opt/geblang/packages/vendored
  tooling:
    path: ~/src/tooling
```

The other folder should have its own `geblang.yaml`, which gives its name,
`source`, `paths` and dependencies. Without one, your key becomes the package name
and the folder itself its source. There is nothing to install for a path, but Git
dependencies of that package still need `geblang install`.

### Packages from Git


```yaml
dependencies:
  httplib:
    git: https://github.com/acme/httplib
    version: v1.4.0      # tag or branch; `latest` for the newest semver tag; omit for the default branch
```

A scheme-less `git` value such as `github.com/acme/httplib` is treated as
`https://github.com/acme/httplib`. Explicit schemes (`https://`, `ssh://`) and
the scp-like `git@github.com:acme/httplib.git` form are used unchanged.

The leading `v` of a version is optional: `v1.4.0` and `1.4.0` both find the tag,
whichever way the package spells it. If both tags exist, the one you wrote is used.

`geblang install` downloads each one into `vendor/<key>` beside the manifest, and
records the exact commit in `geblang.lock`:

```sh
geblang install                                              # fetch all declared git deps
geblang install --update                                     # resolve every dep again and re-pin
geblang install https://github.com/acme/httplib              # add one and fetch it
geblang install https://github.com/acme/httplib@v1.4.0 http  # pin a version, dependency key http
```

With an address, `install` adds that entry to `geblang.yaml`, or replaces it. The
key is the last part of the address unless you give one. The rest of the file is
kept, comments and other tools' keys included. Until a Git dependency is
installed, imports do not find it.

### The lock file

Commit `geblang.lock` to your repository, so that everyone and your CI get the same
commits:

```yaml
# geblang.lock
dependencies:
  httplib:
    url: https://github.com/acme/httplib
    version: v1.4.0
    commit: 9f2c1ab4e8d7b6...
```

Once a dependency is in `geblang.lock`, `geblang install` checks out exactly
the locked commit, even if the tag or branch has since moved; a `vendor/`
checkout at any other commit is replaced. A dependency whose `git` or `version`
changed in `geblang.yaml` is resolved again and re-pinned. `geblang install
--update` resolves every dependency again and re-pins it. A `geblang.lock` that
cannot be parsed, or a locked commit that is not a full commit id, stops the
install with an error instead of being ignored.

### What is refused

Dependency keys may contain only letters, digits, `_`, `.` and `-`, and must not
start with `.` or `-`, because each names a directory under `vendor/`. A `git`
value starting with `-` is rejected.

A fetched package must stay inside its own folder. Its `source`, `paths`,
`path` dependencies, workspace members, `vendor/<name>` git dependencies and module files are checked by real
path, following symbolic links and Windows junctions. Importing from a package
with any of these outside its folder fails with an `is outside the package`
error, and `geblang install` refuses a `path` dependency or workspace member
outside it. The package's own imports follow the same rule for every file they
find in its folder, by short name (`import secret;`) as well as by package name
(`import auth.secret;`).

## Workspaces

A workspace is a set of related packages in one repository, each with its own
manifest, name and dependencies. Use one when parts of a project are used apart
from each other, such as a shared package that an API and a worker both import.
Modules within a single package do not need it.

```text
project/
  geblang.yaml
  apps/api/
    geblang.yaml
    src/main.gb
  packages/domain/
    geblang.yaml
    src/task.gb
```

The manifest at the top lists the member folders. Write each path out in full,
relative to the workspace; there are no wildcards, and folders are not searched:

```yaml
name: project
workspace:
  members:
    - apps/api
    - packages/domain
dependencies:
  app:
    workspace: true
```

`apps/api/geblang.yaml` declares its dependency explicitly:

```yaml
name: app
source: src
dependencies:
  domain:
    workspace: true
```

`packages/domain/geblang.yaml` declares the selected member's package name:

```yaml
name: domain
source: src
```

Now `apps/api/src/main.gb` can declare `module app.main;` and import
`domain.task`, which resolves to `packages/domain/src/task.gb`. The root's
explicit `app` dependency also lets `geblang -m app.main` and
`geblang build --entry app.main --out app` resolve the entry from the root.
Inside apps/api/, those commands use the member's own manifest.

`workspace: true` looks up the dependency key as an exact member package name
in an ancestor workspace. The requesting package must be that workspace root
or a listed member. A listed member does not automatically become a dependency
of other packages. Existing transitive dependencies remain available.
Workspace dependencies cannot also specify `path`, `git` or `version`.
Missing member manifests, duplicate member package names, and unknown member
dependencies produce contextual errors when the workspace is used.

Members may freely combine workspace, existing local path, and Git dependency
entries. The explicit workspace form never replaces an existing path or Git
dependency automatically. An external dependency's own manifest still controls
its namespace and source roots.

```sh
geblang install --workspace
```

This installs Git dependencies for the root, all listed members, and their
transitive dependencies. Each package retains its own `vendor/` and
`geblang.lock`; local workspace references need no download or lock entry.
Plain `geblang install` keeps its existing scope: the nearest package's direct
Git dependencies. Workspaces do not introduce shared version constraints or
automatically override external packages with local members.

## How imports are found

You rarely need this section. Read it when an import loads the wrong file, or none.

### Module resolution order

Reserved built-in names resolve only to the built-in provider, regardless of
local files. Other names are looked up from the file that contains the import,
wherever that import is written, including inside a function. The stages are:

1. The importing file's own package. A file belongs to the package of the
   nearest `geblang.yaml` in its folder or above. When that manifest has a
   `name` and the import is that name, or starts with that name and a dot, the
   package's own `source` and `paths` folders are searched first. Within each,
   try the full dotted path, then the path with the package name removed. If
   the package has no such module, the next stages apply.
2. Direct dotted paths under the importing file's folder, the program's search
   directories (the entry file's folder first), source stdlib directories, and
   `GEBLANG_PATH` directories, in that order.
3. Package manifests found from those directories: `source`, then `paths`,
   followed by dependencies recursively. Within a package root, try the full
   dotted path, then the path with that package's declared name removed.
4. When resolution starts inside a package's `tests/` directory, names under
   `<package>.tests.` map to that directory: `tally.tests.support.db` is
   `tests/support/db.gb` or `tests/support/db/init.gb`. Only the package whose
   `tests/` holds the starting file gets this stage, not its dependencies.
5. A direct dotted path relative to the current working directory.

Each candidate base tries `.gb` before `/init.gb`; the first existing file
wins. Dependency entries are traversed by alphabetical key, depth first. Use
`resolve --explain` below to inspect the actual candidates for your invocation.

The first stage means a package always gets its own modules. If a dependency
named `auth` has a file importing `auth.codec`, it loads the `codec` module of
that package, even when your application has a file at `src/auth/codec.gb`.

### One name, one file

In one program a module name stands for one file. When two imports use the same
name and resolve to different files, the second import is an error:

```text
module "auth.codec" resolves to two different files:
  /work/app/vendor/auth/src/codec.gb   (imported by auth.totp)
  /work/app/src/auth/codec.gb          (imported by main)
rename one of them, or import the app's module by its full package name
```

`geblang check` reports the error at the second import, and `geblang build`
fails. A running program fails when the second import runs, with a
`RuntimeError`: at startup for an import at the top of a file, or when the
function runs for an import inside a function. A file that nothing imports is
no conflict, and neither are two links to the same file.

To fix it, give your own module a name that belongs to your application. With
`name: app` in `geblang.yaml`, `import app.auth.codec;` loads
`src/auth/codec.gb` under a name the dependency does not use. The same applies
to short names within one package: `src/codec.gb` and `src/sub/codec.gb` can
both be found as `codec`, so import them as `app.codec` and `app.sub.codec`.

### Explain module resolution

`geblang resolve` shows which file an import loads:

```sh
geblang resolve app.main
geblang resolve --from apps/api --explain domain.task
geblang resolve --from apps/api --strict domain.task
geblang resolve --from vendor/auth/src/totp.gb --entry src/main.gb auth.codec
geblang resolve --explain geblang.io
```

`resolve` prints the selected source path or native built-in. `--from` chooses
the importing file or directory. `--entry` names the file the program starts
from, whose folder is also searched when the program runs. Give both to see
which file an import inside a dependency loads in your program. Without
`--from`, the entry file is taken as the importing file, or the working
directory when there is no `--entry` either.

`--explain` lists candidates, their search origin, package manifests, and
whether each is missing, selected or shadowed. The origin `own package` marks a
file found in the importing file's own package. A failed lookup exits nonzero;
use `--explain` to see the searched paths.

If several files could answer to the name, `resolve` warns, and with `--strict` it
exits with a failure, which suits CI. A
program takes the first match without a warning; it fails only when two of its
imports reach [different files under one name](#one-name-one-file). Reserved
built-ins cannot be shadowed by workspace packages.
Running, checking, building and the editor's language server all find modules by
these same rules.

## Supporting several Geblang versions

A program or package can run on several Geblang versions by checking what the
running version has. Prefer checking for the feature itself; compare version
numbers only when nothing else tells the versions apart.

### Check whether something exists

| To check for | Use |
|--------------|-----|
| a function in an imported module | `reflect.function("math.sqrt") != null` |
| a class | `reflect.class("http.Client") != null` |
| an interface | `reflect.interface("log.LogInterface") != null` |
| an imported module | `reflect.module("math") != null` |
| any member of an imported module | `dir(math).contains("sqrt")` |
| a method of a value | `dir(value).contains("upper")` |

<!-- doctest:run -->
```gb
import io;
import math;
import reflect;

io.println(reflect.function("math.sqrt") != null);
io.println(reflect.function("math.warpSpeed") != null);
io.println(reflect.class("Widget") != null);
io.println(dir(math).contains("sqrt"));
io.println(dir("text").contains("upper"));
```

```text
true
false
false
true
true
```

Calling a member that does not exist, as in `math.warpSpeed(1)`, is an error
before the program runs, even inside an `if` that checks for it. Call the value
that `reflect.function` returns instead.

### Provide a missing function

`??` picks the built-in function when there is one, and your own when there is
not. Keep these in one module, so the rest of the program imports that:

<!-- doctest:file compat.gb -->
```gb
module compat;
import math;
import reflect;

func clampFallback(int value, int low, int high): int {
    if (value < low) {
        return low;
    }
    return value > high ? high : value;
}

export let clamp = reflect.function("math.clampInt") ?? clampFallback;
```

<!-- doctest:run -->
```gb
import compat;
import io;

io.println(compat.clamp(12, 0, 10));
```

```text
10
```

### Use a module that may be missing

An import inside a function runs when the function does, so a missing module can
be caught:

<!-- doctest:run -->
```gb
import io;

func hasModule(): bool {
    try {
        import teleport;
        return true;
    } catch (Error e) {
        return false;
    }
}

io.println(hasModule());
```

```text
false
```

Code that needs newer syntax goes in its own file. Import that file inside the
branch that needs it, and older versions never read it. `geblang check` follows
the import whichever branch it is in, so run the check on the newest version
you support.

### Compare versions

`sys.version()` is the running Geblang version, and the
[`semver` module](stdlib/20-utilities.md#semver---version-comparison) compares
versions by number, so `1.10` is newer than `1.9`:

<!-- doctest:run -->
```gb
import io;
import semver;
import sys;

if (semver.satisfies(sys.version(), ">=1.54 <2.0")) {
    io.println("supported");
}
io.println(semver.compare("1.9.0", "1.10.0"));
```

```text
supported
-1
```

Both were added in 1.54.0. From 1.46.0, `sys.appInfo()["runtime"]` holds the same
version string.
