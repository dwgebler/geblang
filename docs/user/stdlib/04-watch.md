# Watch

The `watch` module exposes event-driven notifications through `watch.start`
and metadata polling through `snapshot` / `wait`.

## Event-driven watching (`watch.start`)

```gb
import io;
import watch;

let handle = watch.start("config", func(dict<string, any> event): void {
    io.println((event["type"] as string) + " " + (event["path"] as string));
}, {"recursive": true});

# ... do other work; the callback fires for each event ...

watch.stop(handle);
```

Functions:

- `watch.start(path, callback)`: register a watcher on a file or
  directory; returns a `watch.WatcherHandle`. The callback receives an event
  dict for each filesystem event.
- `watch.start(path, callback, {recursive: true})`: walk
  subdirectories at start time and register each one (new
  directories created after registration are not auto-added).
- `watch.stop(handle)`: stop the watcher and wait for the
  in-flight callback to finish before returning.

Event dict shape:

| Key | Type | Description |
|-----|------|-------------|
| `path` | `string` | Path reported by the watcher for the event; not necessarily absolute |
| `type` | `string` | `"create"`, `"write"`, `"remove"`, `"rename"`, or `"chmod"` |

Callbacks run concurrently with the code that starts the watcher. Changes they
make to module-level state or captured local variables are visible to that
code. Read them after `watch.stop` returns, or guard them with a lock (see
`async.sync`) if you read them while events can still arrive.

## Polling (`snapshot` / `wait`)

### Snapshot fields

`watch.snapshot(path)` returns a `dict<string, any>` with all six fields:

| Key | Type | Meaning |
|---|---|---|
| `path` | `string` | The path supplied by the caller, unchanged |
| `exists` | `bool` | Whether the path's metadata was read successfully |
| `size` | `int` | File size in bytes; a directory's value is filesystem-dependent, not a recursive size or entry count |
| `mode` | `int` | Permission bits reported by the filesystem, excluding file-type and special mode bits |
| `isDir` | `bool` | Whether the path refers to a directory |
| `modUnixNano` | `int` | Modification time as nanoseconds since the Unix epoch; precision depends on the filesystem |

If metadata cannot be read, `exists` is `false`, `isDir` is `false`, and
`size`, `mode` and `modUnixNano` are `0`. This includes missing paths and other
metadata lookup failures; the snapshot does not distinguish their causes.
`path` still contains the supplied string. Symlinks are followed: these fields
describe the target, and a dangling link produces the missing-path values.

### Waiting for changes

`watch.wait(path, timeoutMs = 30000, intervalMs = 250)` takes a fresh baseline
snapshot when called, then polls that path. It returns:

| Key | Type | Meaning |
|---|---|---|
| `changed` | `bool` | Whether a poll found different metadata |
| `before` | `dict<string, any>` | The baseline snapshot taken inside this call |
| `after` | `dict<string, any>` | The last snapshot read by this call |

A change is any difference in `exists`, `size`, `mode`, `isDir` or
`modUnixNano`. File creation, removal, size changes, permission changes and
modification-time changes can therefore be detected. The comparison does not
read file contents or compare file identities. Replacing or editing a file
while preserving all five fields can go undetected.

For a directory, only its own metadata is compared. Adding or removing entries
may change that metadata, but `wait` does not enumerate children or watch
recursively. Editing a child's contents is detected only if the directory's
own compared fields also change. Changes between polls can be missed.

`timeoutMs` must be nonnegative and `intervalMs` must be positive, or the call
raises `ValueError`. A timeout of
`0` performs the baseline and one immediate comparison without sleeping.
Timeouts are checked after each comparison; sleeps use the full polling
interval, so return can be later than the timeout by a polling interval plus
filesystem work. A difference observed on the final comparison still returns
`changed: true`.

`wait` does not accept an earlier snapshot. A change made before calling it
becomes part of its new baseline. This example compares saved snapshots and
then checks an unchanged path without waiting:

<!-- doctest:run -->
```gb
import io;
import watch;

let root = io.tempDir("geb-watch-doc-*");
defer io.remove(root);
let file = root + "/sample.txt";
io.writeText(file, "abc");

let before = watch.snapshot(file);
io.println([before["exists"], before["isDir"], before["size"]]);
io.println(before["path"] == file);

io.writeText(file, "abcd");
let after = watch.snapshot(file);
io.println([before["size"], after["size"]]);
io.println(watch.wait(file, 0)["changed"]);

let missing = watch.snapshot(root + "/missing.txt");
io.println([
    missing["exists"],
    missing["size"],
    missing["mode"],
    missing["isDir"],
    missing["modUnixNano"],
]);
```

```text
[true, false, 3]
true
[3, 4]
false
[false, 0, 0, false, 0]
```

Polling is fine for low-volume workloads. For high-volume
watching, prefer `watch.start`.
