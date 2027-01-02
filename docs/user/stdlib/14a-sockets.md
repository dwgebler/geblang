# Sockets

The `sockets` module (1.2.0) is the high-level TCP / TLS interface,
sitting on top of the lower-level `net.*` primitives. Sockets are
`streams.IOStream`-shaped, so the stream methods and dunder
protocol apply directly. For raw byte-oriented operations or UDP,
keep using the `net` module.

## Client side

```gb
import io;
import sockets;

let client = sockets.dial("example.com", 80);
# HTTP lines end in \r\n; writeln would send a bare \n.
client.write("GET / HTTP/1.0\r\n");
client.write("Host: example.com\r\n");
client.write("\r\n");
io.println(client.readAll());
client.close();
```

`sockets.dial(host, port, opts = {})`:

| `opts` key | Type | Description |
|------------|------|-------------|
| `tls` | `bool` or `dict` | Wrap the connection with TLS. `true` uses the system trust store; a dict takes `verify`, `caCerts`, `caCertsOnly`, `clientCert`, `clientKey`, `minVersion` (as the HTTP client's `tls` option) and `serverName` (the name to verify and send as SNI); any other key raises `ValueError`. |
| `timeoutMs` | `int` | Bound the connect step. A value that is not a non-negative int raises `ValueError`. |

Any other `opts` key raises `ValueError` naming the key. Option errors name
`sockets.dial`.

Returns a `Socket` with:

- `read(n)` / `readAll()` / `readLine()` / `lines()` - stream reads.
  A line longer than 1 MiB raises `IOError`, and `readAll(maxBytes = 64 MiB)`
  raises `IOError` past its cap (`0` for no limit); see
  [Networks and URLs](14e-net-url.md).
- `write(buf)` / `writeln(buf)` - stream writes.
- `close()` - shut the connection (idempotent).
- `isClosed()` - state check.
- `localAddr()` / `remoteAddr()` - peer addresses.
- Stream-protocol dunders `__read` / `__write` / `__close` /
  `__iter` so `streams.copy(sock, dst)` and `for (line in sock)`
  work directly.

A loop written as `for (line in sockets.dial(host, port))`, with or without `.lines()`, closes
the connection however it ends, also with `break`, `return` or an error. A `Socket` in a
variable stays open after a loop over it until you close it.

## Server side

```gb
import sockets;

let server = sockets.serve("0.0.0.0", 8080, func(sockets.Socket conn): void {
    for (line in conn) {
        conn.writeln("echo: " + (line as string));
    }
    conn.close();
});

# ...

server.close();
```

`sockets.serve(host, port, handler)` binds a listener and dispatches
each accepted connection to `handler(socket)`. Each connection's handler runs
concurrently with the others; changes it makes to module-level state or to
captured local variables are visible to the code that started the server.
Single list, dict and set operations are safe; guard read-modify-write
sequences with a lock (see `async.sync`), count with a `store.Store` or an
atomic, and pass other library calls a copy of a shared list taken under the
lock. [Patterns for shared lists and objects](../09a-channels-shared-state.md#patterns-for-shared-lists-and-objects)
shows each.

The handler receives a typed `Socket` (the same type `sockets.dial`
returns): `read` / `readLine` / `write` / `writeln` / `close`, the
`for (line in conn)` line iterator, plus `localAddr()` / `remoteAddr()`.
The connection is closed when the handler returns or throws. A handler error
is logged to stderr as `sockets.serve: handler error: <Class>: <message>`.

`server.close()` stops accepting and waits for the accept loop to finish, so
code that reads module-level state after it sees every change the last handler
made. Use this as the synchronisation barrier instead
of `sys.sleep`.

`sockets.serve(host, port, handler, opts)` takes the same options as
`net.serve`:

| Option | Default | Effect |
|--------|---------|--------|
| `maxConcurrent`, `queueSize`, `onOverload` | unbounded | Cap simultaneous handlers; over the cap the accepted connection is closed (see [Concurrency limits](14c-http-server.md#concurrency-limits)) |
| `ipBlocklist` | none | A `net.IpSet` of peers to drop on accept |
| `idleTimeoutMs` | `0` (off) | A read or write that makes no progress for this long raises `TimeoutError` |
| `maxConnections` | `10000` | Open connections; further clients wait to be accepted until one closes. `0` is unlimited |

A value of the wrong type, or a negative limit or timeout, raises
`ValueError` naming `sockets.serve` and the option, and so does any other key,
including `shareHandler`: `sockets.serve` always shares its handler.

```gb
let limited = sockets.serve("0.0.0.0", 9000, func(sockets.Socket conn): void {
    for (line in conn) {
        conn.writeln("echo: " + (line as string));
    }
}, {"maxConcurrent": 500, "idleTimeoutMs": 300000});
```

`idleTimeoutMs` starts its window when each read or write starts, so a
handler busy between socket calls is not cut off. It is off by default
because raw TCP protocols differ: push servers and long-lived sessions can
legitimately stay silent for hours, so no single default fits. Set it on
any server that accepts untrusted clients, especially with `maxConcurrent`:
without it a client that connects and never sends holds its handler and
slot until it disconnects. A handler that sets its own deadline on the
connection (`net.setDeadline`) takes over from `idleTimeoutMs` for that
connection.

## TLS

```gb
let conn = sockets.dial("api.example.com", 443, {"tls": true});
conn.write("GET / HTTP/1.0\r\nHost: api.example.com\r\n\r\n");
io.println(conn.readAll());
conn.close();
```

The TLS dial uses Go's standard library trust store. Pass `host`
matching the certificate (SNI is set from the host argument), or set
`serverName` in a `tls` dict when dialling by IP. A certificate that fails
verification raises `TlsError`.

Closing a TLS connection sends the peer a close_notify alert. If the peer
has already reset the connection, that send fails but the connection is
still released, so `close()` returns normally. Other close errors raise.

```gb
let conn = sockets.dial("10.0.0.5", 61614, {
    "tls": {"caCerts": io.readText("/etc/ssl/broker-ca.pem"), "serverName": "broker.internal"},
});
```

## When to use sockets vs net

| Use case | Module |
|----------|--------|
| Talk to a TCP/TLS server line-by-line | `sockets.dial` |
| Build a TCP server with a callback handler | `sockets.serve` |
| Raw bytes, custom framing, UDP, deadlines, DNS helpers | `net.*` |
| Streaming a socket alongside files / processes | `sockets` (uses the stream protocol) |
