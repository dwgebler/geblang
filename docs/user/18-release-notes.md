# Release Notes

## 1.51.0

### Changed

- Functions, closures that capture local variables, and bound methods passed
  to list, set, dict and string methods such as `map`, `filter`, `reduce`,
  `sortBy` and `search` run faster on the VM: a capturing closure about six
  times faster, a bound method about twice as fast.
- Calls to built-in methods on strings, lists, dicts and other primitive
  values, such as `list.push`, are faster on the VM.
- Constructing objects is faster on the VM: subclasses that call `parent(...)`
  construct about 14% faster, and a list, dict or set field default the
  constructor replaces from its parameters before anything else runs is no
  longer copied first.
- Objects store their declared fields in a fixed per-class layout on the VM,
  so constructing an object is about 15-20% faster and reading or writing a
  field is cheaper.
- Malformed input to `parse` or `parseAs` in `json`, `yaml`, `toml` or
  `xml`, to `csv.parse` or `csv.parseDict`, to `dataframe.fromJson`, or to a
  request or response `json()` throws `ParseError` with `line`, `column` and `offset`.
  `ParseError` now extends `RuntimeError`, so `catch (RuntimeError e)` still
  catches these failures.
- `llm.openai`: `chat` against `https://api.openai.com` uses the Responses
  API, the only way current OpenAI models accept tools. Requests are stateless
  (`store: false`). A custom `endpoint` keeps Chat Completions; the `api`
  option (`"responses"` or `"chat"`) chooses explicitly.
- Responses API results include `blocks`, the reply's output items. Send them
  back as `{role: "assistant", blocks}` to carry the model's reasoning into
  the next turn; `toolCalls` and `{role: "tool"}` messages still work.
- OpenAI `usage.inputTokens` counts uncached input only; cached input is
  reported as `cacheReadTokens`, and `totalTokens` includes it.
- `llm.anthropic` defaults to API version `2026-10-21`. That version rejects
  `temperature` and `topP`, so the client throws if either is set; set
  `apiVersion: "2023-06-01"` to keep using them.
- Anthropic and Bedrock `chat` results include `blocks`, the reply's content
  blocks. Sending them back as `{role: "assistant", blocks}` keeps signed
  thinking blocks intact across tool turns.
- `llm` HTTP errors raise `llm.LlmError`, a `RuntimeError` subclass with
  `status`, `errorType`, `retryable`, `retryAfterMs`, `requestId` and `body`.
  `catch (RuntimeError e)` still catches them.
- `llm` clients retry 408, 409, 429, 5xx and refused or reset connections,
  twice by default, with exponential backoff that honours `retry-after`. Set
  `maxRetries: 0` to turn this off. Timeouts are not retried.
- `llm` usage always has `inputTokens`, `outputTokens`, `cacheReadTokens`,
  `cacheWriteTokens`, `reasoningTokens`, `totalTokens` and `raw` (the
  provider's usage object). Anthropic cache reads and writes, and OpenAI
  reasoning tokens, are now reported.
- `llm` `chatStream` reads streams as standard server-sent events, with a
  blank line ending each event. A server that separates events with single
  newlines is no longer understood.
- The bundled Claude Code skill and the single-page agent reference
  (`AGENTS.md`) are rewritten for this release. They cover every
  standard-library module, add signature cards for the most used modules and
  recipes for common tasks, link each topic to its manual page, and correct
  error classes and examples that did not work. Their examples now run on both
  backends in the test suite.

### Added

- `reflect.functionName(fn)` returns the declared name of a function or
  method, and `null` for an anonymous function.
- `llm` request options translated per provider: `effort`, `thinking`,
  `cache`, `toolChoice`, `stop` and `responseFormat`. An option a provider
  cannot honour throws before the request is sent.
- `llm` `extra` (deep-merged into the request body) and `headers` (extra
  request headers, signed on Bedrock) reach the provider unchanged.
- `llm` `timeoutMs` can be set per call, overriding the client's.
- `llm` `chatStream` returns the same result as `chat` (`toolCalls`, `blocks`,
  thinking, usage), so streaming works with tools. The callback still receives
  text; the new `onEvent` option receives typed events (`text`, `thinking`,
  `tool_input`, `block_start`, `block_stop`, `usage`).
- `llm.bedrock` `chatStream` streams Claude models through
  `InvokeModelWithResponseStream`.
- `llm.bedrock` chats with every Bedrock chat model: Claude models keep the
  Anthropic Messages schema, and other models (Nova, Llama, Mistral, Cohere
  and others) use the Converse API, including tools, cache points, images
  and streaming. The `api` option (`"messages"` or `"converse"`) chooses
  explicitly.
- `llm.bedrock` finds AWS credentials without `accessKey` and `secretKey`:
  environment variables, the shared `~/.aws` files (`AWS_PROFILE` or the
  `profile` option), ECS container credentials and EC2 instance metadata
  (IMDSv2). Temporary credentials are renewed before they expire, and
  `region` falls back to `AWS_REGION`, `AWS_DEFAULT_REGION` and the profile.
- `llm.bedrock` `inferenceProfiles()` lists inference profiles, and an error
  for a bare model id that needs one names the profile ids to use.
- `llm.openai` accepts no `apiKey` with a custom `endpoint`, for local
  OpenAI-compatible servers; no `Authorization` header is sent then.
- `llm.anthropic` `countTokens`, Message Batches (`submitBatch`,
  `batchStatus`, `batchResults`, `cancelBatch`) and the Files API
  (`uploadFile`, `fileInfo`, `listFiles`, `deleteFile`, `downloadFile`).
  Batch requests are translated like `chat`, and batch results come back
  in `chat`'s shape. `llm.bedrock` `countTokens` counts Claude requests.
- `llm` tools with a `type` (server tools such as web search, web fetch and
  code execution, or OpenAI's hosted tools) are sent unchanged. Results
  carry the code execution `container` id, and the `container` option sends
  it back when resuming a `"pause_turn"` reply.
- `llm.tools` derives tool definitions from functions: a JSON Schema from the
  parameter types and defaults, descriptions from the doc comment and its
  `@param` lines, and `@llm.tool(name, description)` to override them (also
  under an import alias).
- `llm.conversation(client, opts).run(input)` runs the model and the tools
  it calls until it is done: arguments are validated and converted to the
  declared types, failures go back to the model as error tool results, and
  `maxTurns`, `stopWhen`, `onEvent` and a `price`/`maxCost` budget control
  the loop. History and usage carry across runs.
- `llm.fake` is a scripted `Client` for tests (`llm.textTurn`,
  `llm.toolTurn`) that records every request.
- A `{role: "tool"}` message with `isError: true` is sent as a failed tool
  result (`is_error` on Anthropic, `status: "error"` on Converse).
- `models()` includes `contextWindow` and `maxOutputTokens` where the
  provider's listing has them (Anthropic, and the context window from
  OpenAI-compatible servers that list it).
- `llm` `azure` provider for Azure OpenAI: the v1 API by default, deployment
  paths and Chat Completions with `apiVersion`, and an API key or a
  Microsoft Entra ID token (a string, or a function called per request). Endpoint and key fall back to
  `AZURE_OPENAI_ENDPOINT` and `AZURE_OPENAI_API_KEY`.
- `llm` `gemini` provider for the Gemini API: chat and streaming, function
  tools with thought signatures kept in `blocks`, `toolChoice`,
  `responseFormat`, `effort` and `thinking`, image analysis, embeddings, and
  `models()` with context and output limits.
- `llm` `vertex` provider for Vertex AI: Claude models in the Anthropic
  Messages format (with `countTokens`) and other models through
  `generateContent`. Credentials follow Application Default Credentials
  (service account keys, `authorized_user` files, the gcloud file and the
  metadata server), renewed before they expire.
- `llm.LlmError.errorType` holds Google's error status (such as
  `RESOURCE_EXHAUSTED`).
- `http` `StreamResponse.nextEvent()` reads server-sent events as
  `{event, data, id}`, and `nextAwsEvent()` reads AWS event-stream messages as
  `{headers, payload}`, verifying their checksums.

### Fixed

- An untyped arrow passed to `reduce`, `scan` or `zipWith` is typed when the
  other argument is passed by name, in either order:
  `xs.reduce(initial: 0, combine: (sum, x) => sum + x)` was rejected.
- `llm` AWS credentials treat an empty `accessKey`, `secretKey` or
  `sessionToken` option as not set, so resolution goes on to the environment,
  shared files and instance roles instead of signing with empty keys.
- On API version `2026-10-21`, Anthropic and Vertex AI clients also throw
  before sending when `extra` sets `temperature`, `top_p` or `top_k`; the
  API answered those with HTTP 400.
- `llm.anthropic` `models()` reads every page of the listing; it returned
  only the first 20 models. Entries now include `createdAt`.
- `llm` no longer throws away a reply that stops partway through a tool call.
  The reply keeps its text, usage and blocks; the call's `arguments` is `{}`
  and `invalidArguments` holds the raw text. A conversation answers such a
  call with an error result instead of running the tool.
- On the VM, an error raised by a native class method kept its class but
  lost fields such as `line` or `fields`.
- A function or lambda passed to a list method such as `map`, `filter` or
  `sortBy` ran several times slower than it should in any module that
  declares a class with methods. It now takes the same fast path as in a
  module without classes.
- `llm.bedrock` signs model ids containing `:` (such as
  `meta.llama3-70b-instruct-v1:0`) and ARNs correctly; AWS rejected their
  signatures.
- `llm.openai` `chatStream` follows `chat`'s API choice: on
  `https://api.openai.com` it streams from the Responses API, which current
  models require for tools.
- `llm.openai` sends `maxTokens` to `https://api.openai.com` as
  `max_completion_tokens` (Chat Completions) or `max_output_tokens`
  (Responses); `max_tokens` failed with HTTP 400 on current models. Custom
  endpoints still receive `max_tokens`.
- OpenAI `chat` results include `refusal` when the model declines.
- `llm` `chatStream` reports usage: Anthropic from its stream events, OpenAI
  on `https://api.openai.com`. It was always zero.
- `geblang test` runs test classes declared with `export`. They were skipped
  without a warning, so a file of exported test classes reported no tests.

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
