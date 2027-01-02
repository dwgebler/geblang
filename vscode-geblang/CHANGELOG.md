# Changelog

## 1.7.5

- New snippet: `testcases` (a test that runs once for each row of a table, with
  `@cases`).
- A reserved word used as a field name, as in `event.type`, is highlighted as a
  field. Geblang 1.59.0 allows such names.
- The `serveentry` snippet writes `http.Request` and `http.Response`, so it needs
  no changes to pass `geblang check`.
- The Test Explorer leaves out tests in `vendor` and hidden folders, as
  `geblang test` does since Geblang 1.59.0.

## 1.7.4

- New snippet: `serveentry` (an entry for `geblang serve`: `handle`, with
  optional `serverOptions` and `shutdown`).
- With Geblang 1.54.0, a built-in type used without its import has a quick fix
  that writes the qualified name and adds the import.

## 1.7.3

- String highlighting follows the language's escapes: single-quoted strings are
  raw, so `'\\'` no longer looks unterminated; triple-quoted double strings
  highlight escapes; `\0`, `\'`, `\$` and `\e` highlight as escapes, and an
  unknown escape such as `\x1b` is marked invalid.
- New snippets: `httpreceivecookies` (store a response's `Set-Cookie` headers
  in a cookie jar) and `clonehook` (a `__clone` copy hook).

## 1.7.2

- Build Project prompts for the entry module and output path, and builds in the selected workspace folder, including Windows-to-WSL paths.

- Bind WSL language and debug servers to loopback by default. Use `geblang.serverHost` to select another interface explicitly.

- `geblang.serverHost` must be a concrete interface address. An empty or wildcard value such as `0.0.0.0` or `::` shows an error instead of launching the WSL language or debug server.

## 1.7.1

- Test Explorer and the "Run all tests" code lens recognise every test class
  `geblang test` runs, including subclasses of another test class in the same
  file and classes with `@test` methods that extend an imported test suite.
- `@test` methods of a class that does not extend a test class are no longer
  listed under the test class above it.

## 1.7.0

- Geblang 1.42.0 support, including image drawing, text, fonts and barcode
  completion, hover and signature help through the installed language server.
- `imagedraw` snippet for creating a canvas, drawing shapes and text, and saving
  the image; `barcodeqr` snippet for generating and saving a QR code.
- `jobs-worker` snippet for a durable jobs worker entry point.
- Use Geblang 1.42.0 or later for these standard library APIs.

## 1.6.0

- Extension icon, matching the Geblang website.
- Marketplace README covering features, requirements, commands and settings.
- `securerandomints` snippet for `secureRandom.randomInts` (Geblang 1.41.1).
- Gebweb support: a Gebweb Template language for `.html` views in Gebweb
  projects, Gebweb and template snippets, and Gebweb CLI commands (new
  project, dev server, routes, generate, migrate, build, worker).
- The packaged extension now includes the README, changelog and license, and
  no longer ships TypeScript sources or source maps.
- Requires Geblang 1.41 or later for workspace-aware import resolution.

Earlier versions are described in the Geblang release notes.
