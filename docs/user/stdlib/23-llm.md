# LLM (`llm`)

A provider-agnostic LLM client. One Geblang interface for chat
completions, text embeddings, image analysis, and image generation
across OpenAI, Azure OpenAI, Anthropic, AWS Bedrock, Google Gemini and
Vertex AI.

```gb
import llm;
import sys;
import io;

let article = "Geblang is a typed scripting language with a dual-backend runtime.";

let c = llm.client({
    "provider": "anthropic",
    "apiKey":   sys.getenv("ANTHROPIC_API_KEY") as string,
});

let resp = c.chat([{"role": "user", "content": "Summarise this in one sentence: " + article}], {
    "model": "claude-opus-4-8",
    "maxTokens": 256,
});

io.println(resp["content"]);
io.println("tokens: " + ((resp["usage"] as dict<string, any>)["totalTokens"] as string));
```

| You want to | See |
|---|---|
| Choose a provider and set its credentials | [Picking a provider](#picking-a-provider) |
| See what each provider supports | [Capability matrix](#capability-matrix) |
| Show an answer as it arrives | [Streaming](#streaming) |
| Let the model call your functions | [Tool calling](#tool--function-calling), [Conversations](#conversations-running-tools-in-a-loop) |
| Turn text into vectors for search | [Embeddings](#embeddings) |
| Read or create images | [Image analysis](#image-analysis), [Image generation](#image-generation) |
| Test without calling a real service | [Testing with a fake client](#testing-with-a-fake-client) |
| Handle failures and rate limits | [Errors and retries](#errors-and-retries) |

## Client interface

Every provider implements the `llm.Client` interface (an alias of
`llm.contract.Client`, the module that providers import to declare
`implements`):

| Method | Description |
|--------|-------------|
| `chat(messages, opts)` | Chat completion. Returns `{content, model, stopReason, usage}`. |
| `embed(text, opts)` | Single-string text embedding. Returns `{vector, model, usage}`. |
| `analyzeImage(image, prompt, opts)` | Multimodal vision call. `image` is the raw bytes; returns the same shape as `chat`. |
| `generateImage(prompt, opts)` | Image generation. Returns `{images, model}` where `images` is a list of `{bytes, format}`. |
| `models()` | List the models available to this account. Returns a list of dicts, each with at least `id`, plus `contextWindow` and `maxOutputTokens` (in tokens) where the provider's listing includes them. Anthropic entries also have `displayName` and `createdAt`. Listings that come in pages are read in full. |
| `embedBatch(texts, opts)` | Embed many strings in one call. Returns `{vectors, model, usage}` with `vectors` aligned to `texts`. |

`usage` is a dict with these keys, each `0` when the provider does
not report it:

| Key | Meaning |
|-----|---------|
| `inputTokens` | Input not served from or written to the prompt cache |
| `outputTokens` | Generated tokens, including any reasoning |
| `cacheReadTokens` | Input served from the prompt cache, priced lower |
| `cacheWriteTokens` | Input written to the prompt cache (Anthropic), priced higher |
| `reasoningTokens` | The part of `outputTokens` spent on reasoning (OpenAI, Gemini) |
| `totalTokens` | Input, cache reads and writes, and output together |
| `raw` | The provider's own usage object, unchanged |

Prices change too often for the library to apply them; multiply the
counts by your provider's current rates.

Anthropic's and Gemini's model listings include both limits. OpenAI's does not;
OpenAI-compatible servers that list a context window (vLLM's
`max_model_len`, OpenRouter's `context_length`) give `contextWindow`.
Bedrock's listing has neither. Use them to size `maxTokens` and to decide
when to trim a long history.

A `chat` result can also carry `toolCalls` (see
[Tool / function calling](#tool--function-calling)), `refusal` (the
model's refusal text, when it declined, on OpenAI) and `blocks`: the
reply's content, unchanged (the output items on the OpenAI Responses
API, the content blocks on Anthropic and Bedrock, the parts on Gemini).

`opts.model` is required for every call and is a free-form string.
The library does not validate model names locally; pass whatever
the provider exposes (e.g. `"gpt-5"`, `"claude-opus-4-8"`,
`"anthropic.claude-opus-4-8-v1:0"` for Bedrock).

Other common opts: `maxTokens` (int), `temperature` (decimal /
float), `topP` (decimal / float), `system` (string for system
prompt). Anthropic API version `2026-10-21` (the default) accepts
neither `temperature` nor `topP`; the client throws if either is
set, or if `extra` sets `temperature`, `top_p` or `top_k`, unless
`apiVersion` pins an older version. See
[Request options](#request-options) for the options every provider
translates.

## Picking a provider

```gb
let openai    = llm.client({"provider": "openai", "apiKey": "..."});
let anthropic = llm.client({"provider": "anthropic", "apiKey": "..."});
let bedrock   = llm.client({"provider": "bedrock", "region": "us-east-1"});
let azure     = llm.client({
    "provider": "azure",
    "endpoint": "https://my-resource.openai.azure.com",
    "apiKey": "...",
});
let gemini    = llm.client({"provider": "gemini", "apiKey": "..."});
let vertex    = llm.client({"provider": "vertex", "project": "my-project", "region": "us-east5"});
```

Provider-specific options:

| Provider | Required | Optional |
|----------|----------|----------|
| `openai` | `apiKey` (optional with a custom `endpoint`) | `endpoint` (default `https://api.openai.com`), `organization`, `api` (`"responses"` or `"chat"`; see below) |
| `anthropic` | `apiKey` | `endpoint` (default `https://api.anthropic.com`), `apiVersion` (default `2026-10-21`) |
| `bedrock` | none | `region`, `accessKey` and `secretKey`, `sessionToken` (temporary credentials, sent as the signed `X-Amz-Security-Token` header), `profile`, `endpoint` (default regional Bedrock Runtime host), `controlEndpoint`; see [Bedrock](#bedrock-credentials-converse-and-inference-profiles) |
| `azure` | `endpoint` (or `AZURE_OPENAI_ENDPOINT`), and `apiKey` (or `AZURE_OPENAI_API_KEY`) or `token` | `apiVersion` (deployment paths instead of the v1 API), `api`; see [Azure OpenAI](#azure-openai) |
| `gemini` | `apiKey` (or `GEMINI_API_KEY`, `GOOGLE_API_KEY`) | `endpoint` (default `https://generativelanguage.googleapis.com`) |
| `vertex` | Google credentials and a project, found as described in [Vertex AI](#vertex-ai-and-google-credentials) | `project`, `region` (default `global`), `accessToken`, `credentialsFile`, `endpoint`, `apiVersion` (default `2026-10-21`, for Claude models; `vertex-2023-10-16` keeps `temperature` and `topP`) |

Every provider also accepts `timeoutMs`, the deadline for one non-streaming
call (default `600000`, ten minutes, since long generations can take
minutes; `0` for none). It raises `TimeoutError` when it expires. Streaming
calls are bounded only while connecting and waiting for the response headers.
`timeoutMs` can also be set per call in `opts`, overriding the client's.

`maxRetries` (default `2`) sets how many times a failed call is retried;
see [Errors and retries](#errors-and-retries).

### OpenAI: Responses API and Chat Completions

Against `https://api.openai.com`, `chat` uses the Responses API
(`/v1/responses`). Current OpenAI models accept function tools only
there, and reject `max_tokens`. Requests are stateless (`store:
false`): OpenAI keeps no copy between calls, and the model's
encrypted reasoning comes back in `blocks` so the next turn can
continue it. `maxTokens` is sent as `max_output_tokens`.

A custom `endpoint` (an OpenAI-compatible server such as Ollama, vLLM
or LM Studio) uses Chat Completions
(`/v1/chat/completions`), which those servers implement, and sends
`maxTokens` as `max_tokens`.

Set `api` to `"responses"` or `"chat"` to choose explicitly, on the
client or per call:

```gb
let c = llm.client({
    "provider": "openai",
    "apiKey": sys.getenv("OPENAI_API_KEY") as string,
    "api": "chat",
});
let r = c.chat([{"role": "user", "content": "Hello"}], {"model": "gpt-5", "maxTokens": 200});
```

Chat Completions on `https://api.openai.com` sends `maxTokens` as
`max_completion_tokens`.

`chatStream` follows the same choice as `chat`. `analyzeImage` uses
Chat Completions; embeddings and image generation have their own
endpoints.

### OpenAI-compatible servers

Servers that implement OpenAI's Chat Completions API work through the
`openai` provider with a custom `endpoint`: Ollama, vLLM, LM Studio and
llama.cpp locally, and hosted gateways such as OpenRouter and LiteLLM.
`apiKey` is optional with a custom endpoint; without one no
`Authorization` header is sent.

```gb
let ollama = llm.client({"provider": "openai", "endpoint": "http://localhost:11434"});
let vllm = llm.client({"provider": "openai", "endpoint": "http://localhost:8000"});
let lmStudio = llm.client({"provider": "openai", "endpoint": "http://localhost:1234"});
let openRouter = llm.client({
    "provider": "openai",
    "endpoint": "https://openrouter.ai/api",
    "apiKey": sys.getenv("OPENROUTER_API_KEY") as string,
});
let liteLlm = llm.client({
    "provider": "openai",
    "endpoint": "http://localhost:4000",
    "apiKey": sys.getenv("LITELLM_KEY") as string,
});
let r = ollama.chat([{"role": "user", "content": "Hello"}], {"model": "llama3.3"});
```

The `endpoint` is the server's base URL, without `/v1`. Model names are the
server's own (`llama3.3` on Ollama, `meta-llama/llama-4-maverick` on
OpenRouter). Tool calls, streaming and `maxTokens` (sent as `max_tokens`)
work wherever the server supports them; options a server does not
understand are usually ignored rather than rejected. `extra` reaches the
server unchanged for server-specific fields.

### Bedrock: credentials, Converse and inference profiles

Without `accessKey` and `secretKey` (an empty string counts as not set), the Bedrock client looks for
credentials in the standard AWS order:

1. the environment: `AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY` and
   `AWS_SESSION_TOKEN`;
2. the shared files `~/.aws/credentials` and `~/.aws/config` (or the paths in
   `AWS_SHARED_CREDENTIALS_FILE` and `AWS_CONFIG_FILE`), using the profile
   named by `AWS_PROFILE`, or `default`;
3. ECS container credentials (`AWS_CONTAINER_CREDENTIALS_RELATIVE_URI` or
   `AWS_CONTAINER_CREDENTIALS_FULL_URI`);
4. EC2 instance metadata (IMDSv2), unless `AWS_EC2_METADATA_DISABLED` is
   `true`.

The `profile` option reads that profile from the shared files and nothing
else. Profiles that use SSO, `role_arn`, `credential_process` or web
identity are not supported yet; the client says so rather than skipping
them. Credentials from ECS or EC2 are temporary and are renewed shortly
before they expire. `region` falls back to `AWS_REGION`,
`AWS_DEFAULT_REGION` and then the profile's `region`.

```gb
let bedrock = llm.client({"provider": "bedrock", "profile": "work"});
```

Chat picks its API from the model id. Claude models use the Anthropic
Messages schema through InvokeModel, which keeps Claude's features
(`blocks` with signed thinking, `effort`, `thinking`, `responseFormat`,
`cache`). Every other chat model (Amazon Nova, Llama, Mistral, Cohere and
the rest) uses the Converse API. Set `api` to `"messages"` or `"converse"`
per call to choose explicitly, for example for an application inference
profile ARN, whose id does not name the model.

Converse takes the same messages, `tools`, `toolChoice` (`"none"` is not
available), `maxTokens`, `temperature`, `topP`, `stop` and `cache` (cache
points after the system prompt and the last message). `effort`, `thinking`
and `responseFormat` throw on Converse; pass model-specific fields through
`"extra": {"additionalModelRequestFields": {...}}`. Results have the usual
shape, and `blocks` holds Converse content blocks, which go back unchanged
in an assistant message.

Current models on Bedrock are mostly called through an inference profile id
such as `global.anthropic.claude-opus-5-5` or `us.amazon.nova-pro-v1`, not
the bare model id. `models()` lists foundation models (bare ids);
`inferenceProfiles()` lists the profiles:

```gb
let b = llm.client({"provider": "bedrock", "region": "us-east-1"}) as llm.bedrock.BedrockClient;
for (p in b.inferenceProfiles()) {
    io.println("${p["id"]} -> ${p["models"]}");
}
```

When Bedrock refuses a bare id because the model needs an inference
profile, the `LlmError` message names the profile ids to try.

### Azure OpenAI

The `azure` provider is the `openai` client with Azure's URLs and
authentication. `endpoint` is the resource URL,
`https://<resource>.openai.azure.com`. `opts.model` is the deployment
name. Requests go to the v1 API (`/openai/v1/responses`,
`/openai/v1/chat/completions` and so on), which needs no API version, and
`chat` uses the Responses API unless `api` is `"chat"`.

Authenticate with `apiKey` (sent as the `api-key` header) or with a
Microsoft Entra ID `token` (sent as a bearer token). `token` can be a
function returning the current token; it is called for every request, so
it can renew the token as it expires.

```gb
let c = llm.client({
    "provider": "azure",
    "endpoint": "https://my-resource.openai.azure.com",
    "token": func(): string { return io.readText("/run/secrets/azure-token").trim(); },
});
let r = c.chat([{"role": "user", "content": "Hello"}], {"model": "my-gpt-deployment"});
```

Set `apiVersion` (for example `"2024-10-21"`) to use the older
deployment paths instead, `/openai/deployments/<model>/chat/completions?api-version=...`.
`chat` then uses Chat Completions unless `api` is `"responses"`, which sends
it to `/openai/responses?api-version=...`.

### Gemini

The `gemini` provider calls the Gemini API's `generateContent`.
`toolChoice` maps to the function calling mode (a tool name allows only
that function), `responseFormat` sends a JSON schema with
`application/json` output, and `effort` sets the thinking level
(`"max"` throws; the highest is `"xhigh"`). `thinking: "adaptive"`
asks for thought summaries, which arrive as `thinking` stream events and
stay out of `content`; `thinking: "off"` sets a zero thinking budget.
`cache: false` throws, since Gemini caches repeated prefixes
automatically. A tool dict without a `name`, such as
`{"googleSearch": {}}`, is sent as a Gemini tool unchanged.

Gemini 3 models return thought signatures with their function calls. The
result's `blocks` holds the reply's parts with those signatures, so send
an assistant message with `blocks` back unchanged, as
[conversations](#conversations-running-tools-in-a-loop) do. Gemini may
leave function calls without ids; the result then names them
`gemini_call_0`, `gemini_call_1` and so on, and tool results with those
ids are matched back by name.

`embed` and `embedBatch` accept `taskType` (such as
`"RETRIEVAL_QUERY"`) and `dimensions`. `models()` includes each model's
`contextWindow`, `maxOutputTokens` and supported `methods`.

### Vertex AI and Google credentials

The `vertex` provider calls models hosted on Google Cloud. Claude models
(ids starting with `claude`) use the Anthropic Messages format through
`rawPredict`, so they take the same options as the `anthropic` provider,
with `countTokens` for exact input counts. Every other model uses
Gemini's `generateContent`, as described above. `region` defaults to
`global`; set it to a region such as `us-east5` to keep requests there.

Without an `accessToken`, the client finds credentials in the
Application Default Credentials order:

1. `credentialsFile`, then the file named by
   `GOOGLE_APPLICATION_CREDENTIALS`: a service account key, exchanged for
   a token with a signed JWT, or `authorized_user` credentials, refreshed
   with their refresh token;
2. the gcloud file written by `gcloud auth application-default login`
   (`~/.config/gcloud/application_default_credentials.json`, or the
   directory in `CLOUDSDK_CONFIG`);
3. the Google Cloud metadata server, on Compute Engine, Cloud Run, GKE and
   the like.

Tokens are renewed shortly before they expire. `accessToken` can also be a
function returning the current token, called for every request.
`project` falls back to `GOOGLE_CLOUD_PROJECT`, then the credentials
file's project, then the metadata server's; `region` to
`GOOGLE_CLOUD_LOCATION` and `CLOUD_ML_REGION`. Other credential types,
such as workload identity federation files, throw.

```gb
let v = llm.client({"provider": "vertex", "region": "us-east5"});
let claude = v.chat([{"role": "user", "content": "Hello"}], {
    "model": "claude-opus-5-5",
    "maxTokens": 500,
});
let gemini = v.chat([{"role": "user", "content": "Hello"}], {"model": "gemini-3-pro"});
```

## Request options

`chat` (and `chatStream` where the provider streams) accepts these
options on every provider. Each provider translates them to its own
request fields. An option the provider cannot honour throws a
`RuntimeError` naming the option before any request is sent, so a
request is never silently weakened.

| Option | Values | Anthropic / Bedrock / Vertex Claude | OpenAI and Azure Responses | OpenAI and Azure Chat Completions | Gemini / Vertex Gemini |
|--------|--------|---------------------|------------------|-------------------------|------------------------|
| `effort` | `"low"`, `"medium"`, `"high"`, `"xhigh"`, `"max"` | `output_config.effort` | `reasoning.effort` | `reasoning_effort` | `thinkingConfig.thinkingLevel`; `"max"` throws |
| `thinking` | `"adaptive"`, `"off"` | `thinking: {type: "adaptive"}` / `{type: "disabled"}` | throws | throws | `includeThoughts: true` / `thinkingBudget: 0` |
| `cache` | `true` / `false` | `true` sends top-level `cache_control` (automatic prompt caching) | `true` is accepted (OpenAI caches automatically); `false` throws | as Responses | as Responses |
| `toolChoice` | `"auto"`, `"any"`, `"none"` or a tool name | `tool_choice` `{type: ...}` / `{type: "tool", name}` | `"any"` becomes `"required"` | as Responses | `functionCallingConfig` mode; a name allows only that function |
| `stop` | list of strings | `stop_sequences` | throws | `stop` | `stopSequences` |
| `responseFormat` | a JSON Schema dict | `output_config.format` | `text.format` | `response_format` | `responseJsonSchema` |

`effort: "max"` throws on OpenAI, whose highest level is `"xhigh"`.
`responseFormat` asks for JSON matching the schema; the reply's
`content` is that JSON text, so pass it to `json.parse`. OpenAI sends
the schema in strict mode under a name, `responseFormatName`
(default `"response"`). Not every model accepts every option: some
Claude models reject `thinking: "off"` or a forced `toolChoice`
(`"any"` or a tool name), and the API's error is raised as usual.

Two more options reach the provider unchanged:

- `extra`: a dict deep-merged into the request body last. Nested
  dicts merge key by key; any other value replaces. Use it for
  provider fields the library does not translate.
- `headers`: extra request headers, such as a beta flag. On Bedrock
  they are signed with the request.

```gb
let r = c.chat(
    [{"role": "user", "content": "Summarise the incident report."}],
    {
        "model": "claude-opus-5-5",
        "effort": "high",
        "cache": true,
        "extra": {"metadata": {"user_id": "ops-42"}},
    }
);
```

## Capability matrix

Not every provider supports every operation. Calls into a
combination that is not supported throw a `RuntimeError` naming
the missing operation, so failures are immediate.

| Operation | OpenAI / Azure | Anthropic | Bedrock | Gemini | Vertex |
|-----------|--------|-----------|---------|--------|--------|
| `chat` | yes | yes | yes (Claude via Anthropic Messages schema, other models via Converse) | yes | yes (Claude via rawPredict, other models via generateContent) |
| `embed` | yes | throws | yes (Titan / Cohere model families) | yes (`embedContent`) | throws |
| `analyzeImage` | yes (gpt-4o, etc.) | yes (claude vision) | yes (Claude models; vision models via Converse) | yes | yes |
| `generateImage` | yes (dall-e-*) | throws | yes (Titan / Stability model families) | throws | throws |
| `models` | yes (`GET /v1/models`) | yes (`GET /v1/models`) | yes (ListFoundationModels; `inferenceProfiles()` for profiles) | yes (with limits) | throws |
| `embedBatch` | yes (input array) | throws | yes (per-text loop) | yes (`batchEmbedContents`) | throws |
| `chatStream` | yes (SSE) | yes (SSE) | yes (AWS event stream; Converse stream for non-Claude models) | yes (SSE) | yes (SSE) |

Bedrock dispatches by model id prefix:

- `chat` / `chatStream` / `analyzeImage`: Claude models (bare,
  inference-profile and ARN ids containing `anthropic.claude`) use the
  Anthropic Messages schema; every other model uses Converse.
- `embed`: `amazon.titan-embed-*` and `cohere.embed-*` are folded
  into the common shape. The Cohere call accepts an extra
  `inputType` opt (default `"search_document"`); pass
  `"search_query"` when embedding a user query.
- `generateImage`: `amazon.titan-image-*` and `stability.*` are
  folded into the common shape. Common opts: `width`, `height`,
  `n` (Titan), `steps`, `cfgScale`, `seed` (Stability).

`embed` and `generateImage` with an unrecognised model id throw a clear
`RuntimeError` directing the caller to the lower-level
`bedrock.invoke(model, payload)` escape hatch.

## Embeddings

`embed(text, opts)` returns a single dense vector; `embedBatch(texts,
opts)` embeds many strings in one request and returns `vectors`
aligned to the input. The embedding model is chosen per call via
`opts.model` (e.g. `"text-embedding-3-small"`); list what the
provider exposes with `models()`.

Configured-service example: set `OPENAI_API_KEY` for an account with access to
the requested embedding model. The calls make network requests to the
provider.

<!-- doctest:check -->
```gb
import llm;
import sys;

let apiKey = sys.getenv("OPENAI_API_KEY") as string;

let client = llm.client({"provider": "openai", "apiKey": apiKey});

# Pick or discover a model
let available = client.models();          # [{id, ...}, ...]

# One text
let one = client.embed("hello world", {"model": "text-embedding-3-small"});
one["vector"];                            # list<float>

# Many texts in a single call (preferred when indexing a corpus)
let batch = client.embedBatch(
    ["first chunk", "second chunk", "third chunk"],
    {"model": "text-embedding-3-small"}
);
batch["vectors"];                         # list<list<float>>, aligned to input
```

The returned vectors feed directly into `vectorstore` (to persist
and search) and `rag` (to build retrieval context). See
[Vector stores and RAG](24-vectorstore-rag.md) for the end-to-end
create / store / search / RAG flow. For local, offline embeddings
without an API call, see the `transformers` encoder.

## Image analysis

`analyzeImage` takes bytes plus a prompt. The provider request is
constructed with the image inline as base64; pass the actual image
bytes (typically loaded via `io.readBytes` or fetched with
`http.get`).

```gb
let png = io.readBytes("./screenshot.png");
let resp = c.analyzeImage(png, "What error message is visible?", {
    "model":     "claude-opus-4-8",
    "mimeType":  "image/png",   /* optional; default image/png */
    "maxTokens": 512,
});
io.println(resp["content"]);
```

## Image generation

```gb
let resp = c.generateImage("a photorealistic red square on a black background", {
    "model": "dall-e-3",
    "size":  "1024x1024",
    "n":     1,
});
let images = resp["images"] as list<any>;
for (img in images) {
    let item = img as dict<string, any>;
    io.writeBytes("./out.png", item["bytes"] as bytes);
}
```

OpenAI is the only provider that supports image generation in
v1; calls on the other clients throw.

## Streaming

`chatStream(messages, opts, callback)` streams a chat completion. The callback
receives each piece of reply text (a string) as it arrives. Once the stream
ends, the method returns the same result `chat` would: `content`,
`toolCalls`, `blocks`, `usage` and `stopReason`, with tool-call input and
thinking assembled from the stream. Same `opts` as `chat`, including `tools`,
so streaming and non-streaming code can be swapped.

```gb
let full = c.chatStream([{"role": "user", "content": "Write a haiku."}], {"model": "gpt-5"}, func(string delta): void {
    io.print(delta);   /* render tokens as they arrive */
});
io.println("");
io.println("done: " + (full["stopReason"] as string));
```

For more than text, pass `opts.onEvent`, a callable that receives every event
as a dict:

| Event | Fields |
|-------|--------|
| `text` | `text`: a piece of reply text |
| `thinking` | `text`: a piece of the model's reasoning (Anthropic thinking, OpenAI reasoning summaries) |
| `tool_input` | `index`, `partialJson`: a piece of a tool call's JSON arguments |
| `block_start` | `index`, `block`: a content block or output item begins |
| `block_stop` | `index`: that block is complete |
| `usage` | `usage`: the usage so far, in the usual shape |

```gb
let r = c.chatStream(
    messages,
    {
        "model": "claude-opus-5-5",
        "tools": tools,
        "onEvent": func(dict<string, any> e): void {
            if (e["type"] == "tool_input") {
                io.print(".");   /* show progress while tool arguments stream */
            }
        },
    },
    func(string delta): void {
        io.print(delta);
    }
);
```

Chat Completions streams (custom OpenAI endpoints) have no content blocks, so
they send only `text`, `tool_input` and `usage`, and their result has no
`blocks`.

The returned `usage` is filled in from the stream: Anthropic and Bedrock send
it in their start and final events (Converse in its final `metadata` event), and the OpenAI Responses API in its final
event. Chat Completions sends it only when asked, so the client asks on
`https://api.openai.com`; a custom endpoint reports zero usage unless you add
`"extra": {"stream_options": {"include_usage": true}}` for a server that
supports it.

OpenAI and Anthropic stream server-sent events. Bedrock streams Claude models
through `InvokeModelWithResponseStream`, whose binary AWS event stream carries
the same events as Anthropic's, and other models through `ConverseStream`,
which sends the same typed events (`thinking` for reasoning content).

An error reported partway through a stream (Anthropic's `error` event, a
failed OpenAI response, a Bedrock exception message) raises `llm.LlmError`
with `status` `0` and the provider's error type. It is not retried, because
part of the reply has already arrived.

## Tool / function calling

Pass `opts.tools` to `chat` to let the model request a function
call. Tools are provider-neutral; each backend translates them to
its native format (OpenAI `tools`, Anthropic / Bedrock `input_schema`).
Each tool is `{name, description, parameters}` where `parameters`
is a JSON Schema object describing the arguments.

When the model decides to call a tool, the result gains a
`toolCalls` list of `{id, name, arguments}` (arguments already
parsed into a dict) and `stopReason` flags it (`"tool_calls"` /
`"tool_use"`). Run the tool yourself, then continue the
conversation: echo the assistant's call as a message with
`toolCalls`, and supply the result as a `{role: "tool",
toolCallId, content}` message, with `isError: true` when the tool
failed. The same neutral shape works on every provider.

A reply that hits its output limit partway through a tool call ends with
argument text that is not valid JSON. The reply is still returned, with its
text, usage and blocks; that call's `arguments` is `{}` and
`invalidArguments` holds the text as received. Do not run such a call: answer
it with an error result so the model can try again.

To keep the model's reasoning across turns, send the assistant turn
back as `{role: "assistant", blocks: first["blocks"]}` instead. The
blocks are sent exactly as received: on the OpenAI Responses API that
carries the encrypted reasoning items, and on Anthropic and Bedrock
the signed thinking blocks, which must come back unchanged. A turn
rebuilt from `toolCalls` loses the reasoning.

```gb
let tools = [
    {
        "name":        "get_weather",
        "description": "Get the current weather for a city",
        "parameters":  {
            "type": "object",
            "properties": {"city": {"type": "string"}},
            "required": ["city"],
        },
    },
];

let first = c.chat(
    [{"role": "user", "content": "Weather in Paris?"}],
    {"model": "gpt-5", "tools": tools}
);

if (first.contains("toolCalls")) {
    let call = (first["toolCalls"] as list<any>)[0] as dict<string, any>;
    let city = (call["arguments"] as dict<string, any>)["city"] as string;
    let result = lookupWeather(city);   /* your function */

    let final = c.chat(
        [
            {"role": "user", "content": "Weather in Paris?"},
            {"role": "assistant", "content": "", "toolCalls": first["toolCalls"]},
            {"role": "tool", "toolCallId": call["id"], "content": result},
        ],
        {"model": "gpt-5", "tools": tools}
    );
    io.println(final["content"]);
}
```

Tool calling works on `chat` for every provider that backs `chat`
(OpenAI, Anthropic, and every Bedrock chat model). `opts.toolChoice`
forces or restricts which tool the model may call (see
[Request options](#request-options)). OpenAI also accepts its own
`"required"` and `{"type": "function", "function": {"name": ...}}`.

### Server tools

A tool dict with a `type` is the provider's own tool definition and is sent
unchanged, on Anthropic, Claude models on Bedrock and the OpenAI Responses
API. That is how to use tools the provider runs itself: Anthropic's web
search, web fetch and code execution, or OpenAI's hosted `web_search`.

```gb
let tools = [
    {"type": "web_search_20260318", "name": "web_search", "max_uses": 5},
    {"type": "web_fetch_20260318", "name": "web_fetch"},
];
list<dict<string, any>> messages = [
    {"role": "user", "content": "What changed in the latest Geblang release?"},
];
let r = c.chat(messages, {"model": "claude-opus-5-5", "tools": tools});
while (r["stopReason"] == "pause_turn") {
    messages.push({"role": "assistant", "blocks": r["blocks"]});
    r = c.chat(messages, {
        "model": "claude-opus-5-5",
        "tools": tools,
        "container": r["container"] ?? null,
    });
}
io.println(r["content"]);
```

The provider runs these tools and their calls and results arrive in
`blocks` (`server_tool_use`, `web_search_tool_result` and so on); they are
not `toolCalls` for you to run. When the provider's own tool loop stops
early, `stopReason` is `"pause_turn"`: send the reply back unchanged as an
assistant message, with no extra user message, and the provider resumes.
Cap the number of resumes in your own loop. Code execution runs in a
container whose id comes back as `container`; pass it as the `container`
option on later requests so files written earlier are still there.

### Tools from functions

`llm.tools(entries)` builds tool definitions from functions, so the schema
cannot drift from the code that runs. Each function becomes
`{name, description, parameters, function}`:

- `name` is the function's declared name; `description` is its doc comment,
  without `@` lines.
- `parameters` is a JSON Schema object with one property per parameter. A
  parameter with a default is optional; an `@param name text` line in the doc
  comment becomes that property's description.
- `@llm.tool(name, description)` (or `@llm.tool(name: ..., description: ...)`)
  overrides either. With `import llm as ai;`, write `@ai.tool(...)`: any
  decorator named `<module>.tool` with string arguments of that shape counts.

Methods work too, bound or inherited. A dict in `entries` is passed through
unchanged, so server tools and hand-written tools mix with derived ones.

| Parameter type | JSON Schema |
|----------------|-------------|
| `string`, `bool` | `string`, `boolean` |
| `int` | `integer` |
| `decimal`, `float` | `number` |
| `list<T>`, `T[]` | `array` of `T` |
| `dict<string, T>` | `object` with values of `T` |
| enum | `string` of the case names; a backed enum lists its backing values |
| `?T` | `T` or `null` |

`any` is allowed inside a list or dict. Classes, unions, `any` as a whole
parameter, variadic parameters, enums whose cases carry data, dicts with
non-string keys and anonymous functions throw when the tools are built.

```gb
import llm;

enum Depth: string {
    Quick = "quick",
    Thorough = "thorough"
}

/**
 * Search the repository for a pattern.
 * @param pattern A regular expression.
 * @param limit The most matches to return.
 */
func search(string pattern, int limit = 20, Depth depth = Depth.Quick): list<string> {
    return [];
}

@llm.tool("read_file", "Read a file. Lines are 1-based and inclusive.")
func readFile(string path, int startLine = 1, ?int endLine = null): string {
    return "";
}

let tools = llm.tools([search, readFile]);
# tools[0]["parameters"]:
# {"type": "object",
# "properties": {"pattern": {"type": "string", "description": "A regular expression."},
# "limit": {"type": "integer", "description": "The most matches to return."},
# "depth": {"type": "string", "enum": ["quick", "thorough"]}},
# "required": ["pattern"], "additionalProperties": false}
```

The `function` entry is not sent to the provider. A conversation (below)
uses it to run the tool.

## Conversations: running tools in a loop

`llm.conversation(client, opts)` keeps a message history and runs the tools
the model asks for. `opts` are the chat options for every request (`model`,
`system`, `tools`, `maxTokens`, `effort` and so on). `run(input, runOpts)`
adds `input` (a string, a message dict or a list of messages) and repeats:

1. Send the history to the model and add its reply to the history. A reply
   with `blocks` is sent back exactly as received, so reasoning and server
   tool results carry over. An empty reply (no text, blocks or tool calls)
   is not added, since providers reject an empty assistant turn.
2. If the reply calls tools, run each in order and add one tool result per
   call, then go back to 1. A `pause_turn` reply goes straight back to 1, with
   the `container` it returned.
3. Otherwise stop.

Before a tool runs, its arguments are checked against its schema, then
converted to the declared types (numbers to `decimal` or `float`, enum values
to variants) and passed by name. Invalid arguments (including a call with
`invalidArguments`, which is never run), an unknown tool, a tool
dict with neither a `function` nor a `handler` (or with both), or an error the tool throws become a tool result
with `isError: true` and the error message as content, and the loop goes on
so the model can correct itself. A tool that returns a string sends it as is;
`null` sends `""`; anything else is sent as JSON.

A tool dict can carry a `handler` instead of a `function`: a
`func(dict<string, any> args): any` that receives the whole arguments dict
once it has passed the schema check, without type conversion. Use it when the
tool is described only by a JSON Schema, such as a tool proxied from another
service. Like `function`, `handler` is never sent to the provider.

<!-- doctest:run -->
```gb
import io;
import llm;

let lookup = {
    "name": "lookup",
    "description": "Look up a stock level.",
    "parameters": {
        "type": "object",
        "properties": {"sku": {"type": "string"}},
        "required": ["sku"],
    },
    "handler": func(dict<string, any> args): any { return {"sku": args["sku"], "inStock": 12}; },
};
let fake = llm.fake([
    llm.toolTurn("lookup", {"sku": "A-1"}),
    llm.textTurn("12 in stock."),
]);
let r = llm.conversation(fake, {"tools": llm.tools([lookup])}).run("Stock of A-1?");
io.println(r["messages"][2]["content"]);
io.println(r["content"]);
```

```text
{"sku":"A-1","inStock":12}
12 in stock.
```

| `runOpts` key | Meaning |
|---------------|---------|
| `maxTurns` | Most model calls in this run (default 20); stops with `"max_turns"` |
| `stopWhen` | `func(dict<string, any> call): bool`; after a turn whose tools ran, stops with `"stop_when"` if it returned true for one of its calls |
| `onEvent` | `func(dict<string, any> event): void`, called with `turn` (`turn`, `result`), `usage` (`usage` so far this run), `tool_call` (`call`) and `tool_result` (`call`, `content`, `isError`) |
| `price` | `func(dict<string, any> usage): decimal`, the cost of the usage so far, from your own rates |
| `maxCost` | Stops with `"max_cost"` once `price` exceeds it; needs `price` |
| `stream` | `true` sends each model call through `chatStream`; see below |

`run` returns `{content, stopReason, turns, usage, messages}`: the last
reply's text, why the run stopped (the model's own stop reason when it simply
finished), the model calls made, the usage summed over them and the whole
history. `stoppedBy` (the matching call) and `cost` are added when set. Limits
are checked after a turn's tools have run, so the history always ends in a
state the next `run` can continue from. `convo.messages` and `convo.usage`
(the total over every run) stay on the conversation.

```gb
import io;
import llm;
import sys;

dict<string, any> review = {};

func readFile(string path): string {
    return io.readText(path);
}

/** Submit the finished review. */
func submitReview(string summary, list<string> issues): string {
    review = {"summary": summary, "issues": issues};
    return "Review recorded.";
}

let c = llm.client({"provider": "anthropic", "apiKey": sys.getenv("ANTHROPIC_API_KEY") as string});
let convo = llm.conversation(c, {
    "model": "claude-opus-5-5",
    "maxTokens": 16000,
    "system": "Review the change, then call submitReview.",
    "tools": llm.tools([readFile, submitReview]),
});
let result = convo.run("Review src/app.gb", {
    "maxTurns": 40,
    "stopWhen": func(dict<string, any> call): bool { return call["name"] == "submitReview"; },
    "onEvent": func(dict<string, any> e): void {
        if (e["type"] == "tool_call") {
            io.println("-> ${e["call"]["name"]}");
        }
    },
});
io.println("${result["stopReason"]} after ${result["turns"]} turns: ${review}");
```

With `stream: true`, `onEvent` also receives the reply as it arrives:
`text` events (`turn`, `text`) carry pieces of reply text and `thinking`
events (`turn`, `text`) pieces of reasoning. Tools, limits and the result are
the same as without streaming; an `onEvent` in the conversation's chat
options still receives the provider's own stream events. A client without
`chatStream` raises its "does not support chatStream()" error. If a stream
fails partway, `run` raises the error and the history keeps nothing of that
turn, so `run` can be called again.

<!-- doctest:run -->
```gb
import io;
import llm;

func add(int a, int b): int {
    return a + b;
}

let fake = llm.fake([llm.toolTurn("add", {"a": 2, "b": 3}), llm.textTurn("It is 5.")]);
let convo = llm.conversation(fake, {"tools": llm.tools([add])});
convo.run("2 + 3?", {
    "stream": true,
    "onEvent": func(dict<string, any> e): void {
        if (e["type"] == "text") {
            io.println("turn ${e["turn"]}: ${e["text"]}");
        } else if (e["type"] == "tool_call") {
            io.println("calling ${e["call"]["name"]}");
        }
    },
});
```

```text
calling add
turn 2: It is 5.
```

Tool results reach each provider in its own form. A failed call is
`is_error` on Anthropic and Claude models on Bedrock and `status: "error"` on
Converse; OpenAI has no error flag, so the message alone tells the model.

## Testing with a fake client

`llm.fake(turns)` is a `Client` that replies with scripted turns in order and
records every request in `fake.requests` (`{method, messages, opts}`), so a
test can check exactly what was sent. A turn is built with:

- `llm.textTurn(text, opts)`: a reply with text; `opts` may set
  `stopReason` (default `"end_turn"`), `usage` (merged over zero counts),
  `model` and `blocks`.
- `llm.toolTurn(name, arguments, opts)`, or `llm.toolTurn(calls, opts)` with
  a list of `{name, arguments}`: a reply that calls tools, with stop reason
  `"tool_use"`. Calls without an `id` are numbered `call_1`, `call_2`, ... in
  the order they are returned.

A turn may also be an error, such as an `llm.LlmError`, which the fake throws
in its place. Asking for more turns than were scripted throws, and
`fake.remaining()` gives the number left. `chatStream` passes the turn's text
to the callback and `onEvent`; `embed`, `analyzeImage` and `generateImage`
throw.

```gb
import llm;
import test;

func add(int a, int b): int {
    return a + b;
}

class AdderTest extends test.Test {
    @test
    func addsWithTheTool(): void {
        let fake = llm.fake([llm.toolTurn("add", {"a": 2, "b": 3}), llm.textTurn("5")]);
        let convo = llm.conversation(fake, {"model": "any", "tools": llm.tools([add])});

        let result = convo.run("What is 2 + 3?");

        this.assertEquals("5", result["content"]);
        this.assertEquals("5", fake.requests[1]["messages"][2]["content"]);
    }
}
```

## Anthropic: token counting, batches and files

### Token counting

`countTokens(messages, opts)` returns the exact number of input tokens a
`chat` call with the same messages and options would send, without running
the model. It is available on the Anthropic client (`count_tokens`) and on
the Bedrock client for Claude models (Bedrock `CountTokens`).

```gb
let a = llm.client({"provider": "anthropic", "apiKey": sys.getenv("ANTHROPIC_API_KEY") as string}) as llm.anthropic.AnthropicClient;
int n = a.countTokens(messages, {"model": "claude-opus-5-5", "system": "You are terse."});
```

### Message Batches

Batches run many requests asynchronously at half the price, usually within
an hour and at most within 24 hours. Each request is `{id, messages, opts}`
and is translated exactly as `chat` would translate it.

```gb
let batch = a.submitBatch([
    {
        "id": "review-1",
        "messages": [{"role": "user", "content": "Review file one."}],
        "opts": {"model": "claude-opus-5-5"},
    },
    {
        "id": "review-2",
        "messages": [{"role": "user", "content": "Review file two."}],
        "opts": {"model": "claude-opus-5-5"},
    },
]);
string id = batch["id"] as string;
while (a.batchStatus(id)["status"] != "ended") {
    sys.sleep(60000);
}
for (item in a.batchResults(id)) {
    if (item["status"] == "succeeded") {
        io.println("${item["id"]}: ${item["result"]["content"]}");
    } else {
        io.println("${item["id"]}: ${item["status"]} ${item["error"] ?? ""}");
    }
}
```

`batchStatus(id)` and `submitBatch` return `{id, status, counts, createdAt,
endedAt, expiresAt}`, where `status` is `"in_progress"`, `"canceling"` or
`"ended"` and `counts` has `processing`, `succeeded`, `errored`, `canceled`
and `expired`. `batchResults(id)` throws until the batch has ended, then
returns one `{id, status}` per request, with `result` (the same shape as
`chat` returns) when it succeeded and `error` when it errored.
`cancelBatch(id)` stops a batch; requests already finished keep their
results.

### Files

Upload a document or image once and refer to it by id in later messages.

```gb
let file = a.uploadFile(io.readBytes("report.pdf"), "report.pdf", "application/pdf", {
    "expiresInSeconds": 86400,
});
let r = a.chat(
    [
        {
            "role": "user",
            "content": [
                {"type": "document", "source": {"type": "file", "file_id": file["id"]}},
                {"type": "text", "text": "Summarise the key findings."},
            ],
        },
    ],
    {"model": "claude-opus-5-5"}
);
```

File metadata is `{id, filename, mimeType, sizeBytes, createdAt, expiresAt,
downloadable}`. `fileInfo(id)` reads it, `listFiles()` lists every file,
and `deleteFile(id)` removes one. `downloadFile(id)` returns the bytes of a
file the API created, such as code execution output; uploaded files cannot
be downloaded. `expiresInSeconds` (3600 to 7776000) is optional. The Files
API is not available on Bedrock.

## Errors and retries

A non-2xx HTTP response raises `llm.LlmError`, a `RuntimeError`
subclass with these fields:

| Field | Meaning |
|-------|---------|
| `status` | The HTTP status code |
| `errorType` | The provider's error type, such as `rate_limit_error`, `overloaded_error` or `ThrottlingException`; empty when it gives none |
| `retryable` | `true` for 408, 409, 429 and any 5xx |
| `retryAfterMs` | The wait the server asked for (`retry-after-ms` or `retry-after`), or `0` |
| `requestId` | The provider's request ID, for support requests |
| `body` | The raw response body; for a streaming call, at most its first 1 MiB |

The message names the operation, the status and the body.

```gb
try {
    let resp = c.chat(messages, {"model": "claude-opus-5-5"});
} catch (llm.LlmError e) {
    io.println("LLM call failed (${e.status} ${e.errorType}), request ${e.requestId}");
}
```

Retryable responses are retried automatically, up to `maxRetries`
times (default `2`; `0` turns retries off). The client waits as long
as the server asks, up to 60 seconds; otherwise it backs off
exponentially from half a second, with jitter, up to 8 seconds. A
stream is retried only when it fails before any data arrives. The
error from the last attempt is raised once retries run out.

A call that never reaches the server raises the `http` module's
errors, not `LlmError`: `IOError` for a refused or reset connection
(retried like a retryable response), its subclass `TimeoutError` when
`timeoutMs` expires, and `TlsError` for a certificate failure. A
timeout is not retried, because the call may already have run, and
been billed, for minutes; a certificate failure would only fail again.
