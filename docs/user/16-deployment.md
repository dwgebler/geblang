# Deployment and performance tuning

This chapter covers running Geblang programs in production: shipping the
binary, picking sensible runtime settings, observing live behaviour, and
diagnosing hot spots. None of it changes how you write code - it's about
operating what you've already written.

| You want to | See |
|---|---|
| Get a program onto a server | [Shipping a single binary](#shipping-a-single-binary) |
| Adjust CPU and memory use | [Runtime settings](#runtime-settings) |
| See what a running program is doing | [Observability](#observability) |
| Find out why it is slow | [Profiling](#profiling), [Common bottlenecks](#common-bottlenecks) |
| Check everything before going live | [Production checklist](#production-checklist) |

## Shipping A Single Binary

`geblang build --entry <module> --out <path>` bundles your program, its
stdlib, and any installed dependencies into one self-contained executable.
The output is a normal Linux/macOS/Windows binary you can `scp` to a server
or copy into a Docker image; the receiver does not need Geblang installed.

```sh
geblang build --entry app --out dist/myapp
./dist/myapp --version
```

For containerised deployments, build with the official `dwgebler/geblang`
image (see [Getting Started](01-getting-started.md)) and copy the binary and
its notices file into a small runtime image. Pin the tag to the Geblang
version your project uses:

```dockerfile
FROM dwgebler/geblang:latest AS build
WORKDIR /src
COPY . .
RUN geblang build --entry app --out /out/myapp

FROM gcr.io/distroless/base-debian12
COPY --from=build /out/myapp /out/myapp.NOTICES.txt /
ENTRYPOINT ["/myapp"]
```

`geblang build --docker` writes a similar runtime `Dockerfile` for a binary you
have already built; see [Docker Output](13-bundling.md#docker-output).

A default `geblang build` binary embeds the running runtime, which links
glibc dynamically, so it needs a base image that provides libc (the
distroless `base-debian12` above, or `debian:bookworm-slim`), not `scratch`.
A binary cross-built with `scripts/cross-build.sh` (`CGO_ENABLED=0`) still
links libc dynamically, because the foreign-function layer needs it, so it
also needs a libc base image; `FROM scratch` does not work for any Geblang
binary.

The runtime image holds only the binary, its notices file and the distroless
base.

## Runtime Settings

### GOMAXPROCS

Geblang inherits Go's scheduler, and current toolchains are
container-aware: under cgroup CPU limits (Kubernetes, ECS, systemd) the
default thread count follows the container's allocation, not the host's
core count. Override only when you want fewer threads than the
allocation, for example to leave headroom for a sidecar:

```sh
GOMAXPROCS=2 ./myapp
```

### Garbage Collection

Geblang programs allocate the same way any Go program does, so the same GC
knobs apply:

- `GOGC` (default 100) - target heap growth before each collection. Lower
  values trade more CPU for a smaller resident set; higher values trade
  memory for fewer collections. For latency-sensitive workloads,
  `GOGC=200` and `GOMEMLIMIT=2GiB` is a common starting point.
- `GOMEMLIMIT` - soft cap on total Go memory. Beyond this, GC runs more
  aggressively. Set it just below your container limit so the OOM killer
  is never the first signal that the heap grew.

```sh
GOGC=150 GOMEMLIMIT=1GiB ./myapp
```

When neither variable is set, Geblang reserves 32 MB of untouched heap at
startup so the first collection waits until the heap reaches about 64 MB.
This keeps a small program from collecting every few megabytes. The
reservation is never written to, so it does not add to resident memory by
itself, but a process can hold up to about 32 MB more garbage before the
first collection. Setting either variable, even to its default
(`GOGC=100`), turns the reservation off.

When the program starts listening for connections (an HTTP server or a TCP
listener), the reservation shrinks to 16 MB, which lowers a server's peak
resident memory under load by roughly 20 to 40 MB at about the same
throughput. Once the program's own live data passes 64 MB, the reservation is
released entirely, because it no longer changes how often a heap that size is
collected. Short scripts keep the full reservation.

HTTP servers usually gain the most from a higher `GOGC`, because each
request allocates short-lived values. On a small JSON endpoint under 64
concurrent clients, raising `GOGC` from 100 to 400 gave roughly 20% more
requests per second and about a third lower p99 latency, while peak
resident memory grew from about 200 MB to about 450 MB. Measure your own
workload, and pair a raised `GOGC` with `GOMEMLIMIT` so memory stays
bounded. A program can also change the setting at runtime with
`sys.setGcPercent` (see the `sys` module reference).

For batch jobs that allocate heavily and then exit, `GOGC=off` and a
generous memory limit can shave noticeable seconds off total runtime.
Don't do this for long-running services.

### Bytecode Cache

Binaries produced by `geblang build` bundle precompiled bytecode, so
they need no warm-up - first start is already the fast path. Their cache
lives inside the extraction directory, not the working directory, so the
working directory can be read-only.

When you deploy source and run it with `geblang` directly, compiled
bytecode is cached per user, under `geblang/bytecode/<toolchain-version>-<build-id>/`
in the user cache directory (`$XDG_CACHE_HOME`, or `~/.cache` on Linux,
`~/Library/Caches` on macOS, `%LocalAppData%` on Windows). When there is no
user cache directory, or it cannot be used (a service without `HOME`, a
directory left owned by root by a `sudo` run), it falls back to
`geblang-<uid>` under the system temp directory. Each directory is created with
mode `0700` and used only if this user owns it and no one else can write to
it. If neither can be used, geblang does not cache, extracts the standard
library into a temporary directory that it removes on exit, and `geblang
doctor` reports `cache: disabled`. Each entry carries a MAC under a key that only that user can
read, bound to the source file's real absolute path, so a cache entry copied
from another user, another checkout or a shared directory is recompiled, never
run. A `.geblang-cache/` directory in a project, which older releases created,
is no longer read and can be deleted.

First runs parse + compile + execute. Later runs load each imported module
straight from its cached bytecode, without parsing it, while its source and the
modules it takes type aliases from are unchanged; the entry script is still
parsed and checked, but not recompiled. Run each entrypoint once during the
image build, as the user the service runs as, if you want cold starts
deterministic. Clean entries with `geblang cache clean`, which removes the
current user's whole bytecode cache, if you suspect staleness (the source-hash
check should make this unnecessary). It also removes the standard library copies
of other Geblang builds from the same cache directory, so do not run it while an
older Geblang of the same user is still serving: a standard library module it
has not loaded yet could be gone. The `<build-id>` part identifies the
`geblang` binary itself, so a different build of the same version compiles
into its own directory instead of reusing another build's bytecode, while
repeated runs of one binary keep hitting the cache.

The cache of all builds together is kept to 512 MB. When it is larger, geblang
removes the entries written longest ago, from any build, until the rest fit; a
program whose entry was removed is compiled again on its next run. The size is
checked only after an entry is written, about once an hour or sooner when much
was written, so the cache can exceed the limit for a while and a run served
from the cache never pays for the check. Set `GEBLANG_CACHE_LIMIT_MB` to
another number of megabytes, or to `off` (or `0`) for no limit. `geblang cache
stats` prints the limit in bytes, or `limit: off`. The limit does not cover a
built program's own cache or the extracted standard library.

## Observability

### Structured Logging

Use the `log` stdlib module rather than `io.println` for anything that
should reach a log aggregator. It emits JSON lines with `level`, `time`,
`message`, and any `fields` you attach:

Handler fragment: `id` is the authenticated user ID and `req` is your request
object with a `remoteAddr` field. Supply both in the handler that records this
event.

```gb
import log;

log.info("user.login", {"user_id": id, "ip": req.remoteAddr});
```

Pipe stdout straight into your platform's log collector
(stdout/stderr to Cloud Logging / Loki / Datadog / Elastic).

### Tracing And Metrics

The `metrics` module keeps counters, gauges, and histograms in the process.
Declare each metric once, update it as requests arrive, and serve
`metrics.toPrometheus()` (Prometheus text format) from an endpoint of your
own for a Prometheus scraper to collect:

```gb
import metrics;

metrics.counter("http_requests_total");
metrics.histogram("http_latency_ms");

metrics.inc("http_requests_total");
metrics.observe("http_latency_ms", 12.4);

string exposition = metrics.toPrometheus();
```

Use letters, digits and underscores in metric names; Prometheus rejects
names containing `.`.

For distributed tracing, the `trace` module emits OpenTelemetry spans:

```gb
import trace;

func loadUser(string id): dict<string, any> {
    return {"id": id};
}

func findUser(string id): dict<string, any> {
    let span = trace.start("loadUser");
    try {
        return loadUser(id);
    } finally {
        trace.end(span);
    }
}
```

Spans are recorded in the process; `trace.exportOtlp(endpoint)` pushes them
to an OpenTelemetry collector, and `trace.toOtlpJson()` gives the same
payload for a transport of your own. Metrics work the other way: your
service serves them and Prometheus pulls. Neither module starts a
background reporter.

### Profiling

Geblang ships with a built-in `profiler` module for capturing CPU, heap,
and goroutine snapshots from inside the running program:

Fragment: replace `doWork()` with the application operation you want to
measure. Keep that operation between the start snapshot and the elapsed-time
calculation.

```gb
import profiler;
import io;

let snap = profiler.snapshot();
doWork();
let delta = profiler.delta(snap);
io.println("elapsed_ms = " + (delta["elapsed_ms"] as string));
io.println("heap_alloc = " + (delta["heap_alloc"] as string));
```

### Where a program spends its time

`geblang run --profile profile.txt app.gb` samples the program while it runs
and, when it exits, writes a report of where the time went:

```sh
geblang --profile profile.txt tools/simulate.gb 100000
```

About once a millisecond, each running goroutine records its Geblang call stack:
the function it is in and every function that called it, across modules
and inside `async` tasks. `profile.txt` lists the functions with the most
samples by own time (the function itself was running), by total time (it
or anything it called was running) and the hottest lines in loops.
`profile.folded` beside it holds the whole stacks, one per line, in the
format flame-graph tools read (`flamegraph.pl`, speedscope, Firefox
Profiler's importer).

Workers on the same goroutine contribute at most one sample per tick. If the
requested report already ends in `.folded`, its stack output is written to
`<report>.folded` so the text report is preserved.

Set `GEBLANG_PROFILE=profile.txt` to profile any run the same way, including
a built binary or a server; the report is written when the program exits
(for a server, when it shuts down). A sample is taken at the next function
call or loop iteration after each tick, and time in a native function
(`secureRandom`, `json`, a database query) counts towards the Geblang
function that called it. A call counts towards the function making it. The
evaluator (`--disable-vm`) samples at each statement and names a closure
after the module of the function that called it.

Sampling costs one check per function call and loop iteration while it is
off, and a few percent of run time while it is on.

`--profile` shows which Geblang code is slow. When the time goes somewhere
the program's own code does not show (garbage collection, memory being
cleared or copied, workers contending for locks), profile the engine itself
with `--go-profile`:

```sh
geblang run --go-profile engine.pprof tools/simulate.gb 100000
go tool pprof -top engine.pprof          # CPU time inside the engine
go tool pprof -top engine.mutex.pprof    # lock contention between workers
go tool pprof -top engine.heap.pprof     # live heap when the program exited
```

The CPU profile is written to the path given, and the lock-contention and
heap profiles beside it, when the program exits. `GEBLANG_GO_PROFILE=engine.pprof`
does the same for any run, including a built binary.

To profile a long-running program while it runs, set `GEBLANG_PPROF=localhost:6060` when
starting any program (script or built binary) and a standard Go
`net/http/pprof` endpoint comes up on that address:

```sh
GEBLANG_PPROF=localhost:6060 ./myapp
go tool pprof "http://localhost:6060/debug/pprof/profile?seconds=10"
```

The endpoint has no authentication, so it must name a concrete interface:
a wildcard address such as `:6060` or `0.0.0.0:6060` is refused with a
message and the program runs without it.

## Common Bottlenecks

When a program is slower than expected, the culprit is almost always one
of:

1. **Unbounded string accumulation.** Geblang strings are immutable.
   The engine recognises the common `acc = acc + piece` loop shape and
   appends in place, so simple accumulation loops are fast - but
   accumulation through function boundaries, conditionals the optimiser
   cannot see through, or interpolation rebuilds the string each time.
   For heavy assembly use the `strbuilder` module (amortised O(n)
   appends, one final `build`), or collect parts in a list and
   `parts.join("")` at the end.
2. **List indexing where a generator would do.** If you only consume the
   first N items of a large derived sequence, prefer a `generator<T>`
   function over building the full list.
3. **Per-request HTTP clients.** `http.get(...)` and friends use a
   shared default client, but if you wrap each call in a fresh
   `http.newClient(...)`, you also create a fresh connection pool. Build
   the client once at startup and reuse it.
4. **Synchronous I/O in async handlers.** A handler that calls
   `io.readText` while serving a request blocks that request's task. Import
   `async.io as aio;` and await `aio.readText(path)` (or `aio.readBytes`)
   so other requests progress.
5. **Heavy work inside a class constructor.** Decorators and field
   defaults run for every instance. Cache shared state in `static`
   class members, or defer derived sequences with the lazy `streams`
   module so work happens on consumption, not construction.

Benchmark suspect code with the stdlib `time.elapsed` helper, or with the
benchmark harness in the `benchmarks/` directory of the Geblang source
repository (run `make bench` from a checkout; see `benchmarks/README.md`):

Fragment: replace `doWork()` with the application operation you want to
measure. Keep that operation between the start snapshot and the elapsed-time
calculation.

```gb
import time;
import io;

let t = time.now();
doWork();
io.println("took " + (time.elapsed(t) as string) + "ms");
```

A 3-5x repeat is usually enough to filter noise; for statistically
robust numbers, `benchmarks/run.sh` reports a 5-run median (adjustable
with `--repeats`) across geblang/python/php/node for comparison.

## Production Checklist

- [ ] Binary built with `geblang build --out` (no source on the host).
- [ ] CPU limits are set on the container; `GOMAXPROCS` follows them by
      default, so set it only to use fewer threads than the allocation.
- [ ] `GOMEMLIMIT` is set just below the container memory limit.
- [ ] Source-run deployments only: bytecode cache warmed during the
      image build (built binaries bundle precompiled bytecode).
- [ ] Structured logs (`log.info / warn / error`) flow to stdout.
- [ ] `metrics` endpoint is wired up to your scrape target.
- [ ] Health-check route returns 200 only when downstream deps are
      reachable.
- [ ] Graceful shutdown: a SIGTERM handler (`sys.onSignal`) calls
      `http.shutdown(server, 5000)` so in-flight requests finish, while
      the main program blocks in `http.wait(server)`.
- [ ] Crash reports include the toolchain version (`geblang --version`;
      built binaries answer `--version` too).
- [ ] Public servers set `maxConcurrent` and `maxConnections`, list their
      proxies in `trustedProxies`, and pass `blockPrivateNetworks: true` on
      HTTP calls to URLs that come from users; see [Security](17a-security.md)
      for the defaults and what is left to your program.
