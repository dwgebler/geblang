# Async I/O

The `async.io`, `async.http`, `async.net`, and `async.stream` source modules
run the corresponding native operations in tasks. Calling a wrapper starts
the work; `await` retrieves its result or raises its failure. Start independent
operations before awaiting them to let their work overlap. Await each task so
its result or failure is observed.

The tables below show the exported signatures, including their declared
`Task<any>` types. The result column describes the value obtained by `await`.
Import submodules with aliases, such as `import async.io as aio;`.

## `async.io`

| Signature | Awaited result |
|-----------|----------------|
| `readText(string path): Task<string>` | Full file contents. |
| `writeText(string path, string text): Task<any>` | `null`; creates or replaces the file. |
| `appendText(string path, string text): Task<any>` | `null`; appends text. |
| `readBytes(string path): Task<bytes>` | Full file contents as bytes. |
| `writeBytes(string path, bytes data): Task<any>` | `null`; creates or replaces the file. |
| `appendBytes(string path, bytes data): Task<any>` | `null`; appends bytes. |
| `read(any handle, int size): Task<any>` | A string containing up to `size` bytes, empty at EOF. |
| `readAll(any handle): Task<any>` | Remaining contents as a string. |
| `write(any handle, any value): Task<any>` | Number of bytes written; `value` must be a string. |
| `writeln(any handle, any value): Task<any>` | Number of bytes written, including the newline; `value` must be a string. |
| `flush(any handle): Task<any>` | `null`. |
| `close(any handle): Task<any>` | `null`. |
| `stat(string path): Task<any>` | Metadata dictionary. |
| `listDir(string path): Task<any>` | List of entry-name strings. |

Use the handles accepted by the corresponding [native I/O functions](01-io.md).
The wrappers do not open handles implicitly. They expose only the arguments
listed here; for example, `aio.readAll` has no `maxBytes` argument.

This complete example starts both reads before awaiting either result:

<!-- doctest:run -->
```gb
import async.io as aio;
import io;

let root = io.tempDir("geb-async-doc-*");
defer io.remove(root);
let firstPath = root + "/first.txt";
let secondPath = root + "/second.txt";
io.writeText(firstPath, "first");
io.writeText(secondPath, "second");

let first = aio.readText(firstPath);
let second = aio.readText(secondPath);
io.println(await first);
io.println(await second);
```

```text
first
second
```

## `async.http`

| Signature | Awaited result |
|-----------|----------------|
| `get(string url): Task<any>` | `http.Response`. |
| `post(string url, any body): Task<any>` | `http.Response`. |
| `postJson(string url, any body): Task<any>` | `http.Response`; sends a JSON-encoded body. |
| `request(string method, string url, any body): Task<any>` | `http.Response`. |
| `requestWithOptions(dict<string, any> options): Task<any>` | `http.Response`. |
| `parseJson(any response): Task<any>` | Parsed JSON value from the response body. |

These simple request wrappers have no optional headers parameter. Use
`requestWithOptions` for headers, timeouts, and other
[HTTP client options](14-http-net.md). `request` requires its body argument;
use `null` for a request without a body.

Both the request and JSON parsing return tasks, so await both:

```gb
import async.http as ahttp;

let response = await ahttp.get("https://api.example.com/users");
let users = await ahttp.parseJson(response);
```

## `async.net`

| Signature | Awaited result |
|-----------|----------------|
| `lookupHost(string host): Task<any>` | List of IP address strings. |
| `listenTcp(string address): Task<any>` | TCP listener handle. |
| `connectTcp(string address, dict<string, any> opts = {}): Task<any>` | TCP connection handle. `opts` are those of `net.connectTcp`: `tls` (`true` or a TLS dict) and `timeoutMs`; a failed handshake rejects the task with `TlsError`. |
| `accept(any listener): Task<any>` | Accepted TCP connection handle. |
| `read(any conn, int size): Task<any>` | Up to `size` bytes as `bytes`. |
| `write(any conn, any data): Task<any>` | Number of bytes written; accepts a string or bytes. |
| `close(any handle): Task<any>` | `null`; closes a listener or connection. |
| `listenUdp(string address): Task<any>` | UDP socket handle. |
| `dialUdp(string address): Task<any>` | UDP connection handle for a fixed peer. |
| `readFrom(any conn, int size): Task<any>` | Dictionary with `"addr"` (sender address string) and `"data"` (bytes). |
| `writeTo(any conn, any data, string address): Task<any>` | Number of bytes sent; accepts a string or bytes. |

`anet.writeTo(socket, data, address)` puts the payload before the address.
The native call uses `net.writeTo(socket, address, data)` instead. Use
`listenUdp` handles for `readFrom`/`writeTo`, and `dialUdp` handles for
`read`/`write`. TCP reads can be shorter than the requested size; loop when
your protocol requires an exact number of bytes.

The handles also work with native helpers such as `net.localAddr` and
`net.setDeadline`. See [HTTP and networking](14-http-net.md) for address,
deadline, and error behavior. Close handles when their work is complete.

This local UDP example demonstrates the wrapper's argument order:

<!-- doctest:run -->
```gb
import async.net as anet;
import io;
import net;

let receiver = await anet.listenUdp("127.0.0.1:0");
defer net.close(receiver);
let sender = await anet.listenUdp("127.0.0.1:0");
defer net.close(sender);
net.setDeadline(receiver, 5000);

io.println(await anet.writeTo(sender, "ping", net.localAddr(receiver)));
let packet = await anet.readFrom(receiver, 16) as dict<string, any>;
io.println((packet["data"] as bytes).toString());
```

```text
4
ping
```

## `async.stream`

| Signature | Awaited result |
|-----------|----------------|
| `jsonStream(any source, any handler): Task<int>` | Number of JSON events processed. |
| `jsonReader(any source): Task<any>` | JSON event reader. |
| `yamlStream(any source, any handler): Task<int>` | Number of YAML events processed. |
| `yamlReader(any source): Task<any>` | YAML event reader. |
| `xmlStream(any source, any handler): Task<int>` | Number of XML events processed. |
| `xmlReader(any source): Task<any>` | XML event reader. |
| `csvStream(any source, any handler): Task<int>` | Number of CSV events processed. |
| `csvReader(any source): Task<any>` | CSV event reader. |

`source` accepts text, bytes, or an open I/O stream. Push-style `*Stream`
calls require a handler object implementing the corresponding
`JsonStreamInterface`, `YamlStreamInterface`, `XmlStreamInterface`, or
`CsvStreamInterface`, rather than a function callback.

The `*Reader` tasks create readers. Subsequent `next()`, `hasNext()`, and
`close()` calls on those readers are synchronous. See
[streaming readers](07-data-formats.md#streaming-readers) for event shapes.
Close each reader after consuming it:

<!-- doctest:run -->
```gb
import async.stream as astream;
import io;

let reader = await astream.jsonReader("[1, 2]");
defer reader.close();
while (reader.hasNext()) {
    let event = reader.next();
    io.println(event["type"] as string);
}
```

```text
startArray
value
value
endArray
```
