# Release Notes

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
