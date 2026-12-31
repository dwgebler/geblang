# Networks and URLs

<!-- docsite:split-from 14-http-net.md -->

The `url` module takes web addresses apart and builds them. The `net` module opens
raw TCP and UDP connections, looks up host names and answers questions about IP
addresses.

For web requests use the [HTTP client](14-http-net.md), and for most TCP programs
the friendlier [`sockets`](14a-sockets.md) module, which is built on `net`.

| You want to | See |
|---|---|
| Read or change parts of a web address | [URL parsing and manipulation](#url-parsing-and-manipulation) |
| Encode text for a query string, or join path segments | [Module-level functions](#module-level-functions) |
| Run a TCP server | [A TCP server and client](#net) |
| Open a TCP connection, or send UDP packets | [TCP and UDP functions](#tcp-and-udp-functions) |
| Protect a server from idle or endless clients | [Server options](#server-options) and [Read limits](#read-limits) |
| Look up a host name, or split `host:port` | [Address helpers](#address-helpers) |
| Test whether an address is in a network | [IP and CIDR utilities](#ip-and-cidr-utilities-160) |
| Keep a list of banned or allowed addresses | [Sets of addresses](#sets-of-addresses) |

## URL parsing and manipulation

`url.URL` parses an address and gives you its parts. The `with` methods return a
changed copy and leave the original alone:

<!-- doctest:run -->
```gb
import io;
import url;

let u = url.URL("https://example.com:8080/search?q=hello#results");
io.println(u.host());
io.println(u.port());
io.println(u.path());
io.println(u.query()["q"]);

let next = u.withPath("/find").withQuery({"q": "good bye"}).withFragment("");
io.println(next.toString());
io.println(u.resolve("../help?topic=urls").toString());
```

```text
example.com
8080
/search
hello
https://example.com:8080/find?q=good+bye
https://example.com:8080/help?topic=urls
```

### `url.URL` methods

| Method | Description |
|--------|-------------|
| `scheme()` | scheme string |
| `host()` | host without port |
| `port()` | port string (empty if default) |
| `username()`, `password()` | the login before the host, decoded, or `null` when there is none |
| `path()` | path component |
| `query()` | `dict<string, string>` of query params |
| `fragment()` | fragment after `#` |
| `toString()` | full URL string |
| `toDict()` | dict with `scheme`, `host`, `port`, `path`, `query`, `fragment` keys, and `username` and `password` when the address has them |
| `withScheme(s)` | new URL with scheme replaced |
| `withHost(h)` | new URL with host replaced |
| `withPath(p)` | new URL with path replaced |
| `withQuery(q)` | new URL with query replaced (dict or raw string) |
| `withFragment(f)` | new URL with fragment replaced |
| `resolve(ref)` | resolve a reference URL against this base |
| `normalize()` | new URL with a clean path, and the query sorted and re-encoded. A part that cannot be decoded, such as `z=100%`, is kept as written, at the end |

A host name with characters outside ASCII is converted to the form DNS uses, so
`url.URL("http://bü.de/").host()` is `xn--b-eha.de`. A name that cannot be
converted raises `ValueError`.

The query is encoded as it is [for a request](14-http-net.md#special-characters-in-a-query),
so `toString()` returns an address that is ready to send.

**Logins in an address.** In `https://ada:secret@example.com/`, `username()` is
`ada` and `password()` is `secret`. The HTTP client sends them as basic
authentication. `toString()`, `toDict()` and `url.parse` include the password, so
remove it before you log or display an address.

**IPv6 hosts.** `host()` and the `host` key have no brackets, as in `::1`.
`withHost`, `url.stringify` and `url.URL(parts)` add them where the address needs
them.

**Addresses without `//`.** In `mailto:ada@example.com` or `tel:+44-20-7946`,
everything between the scheme and any `?` is the path, given exactly as written.
Their query is written with `%20` for a space, and a `+` in it means a plus sign,
because that is how mail programs read it.

### Module-level functions

| Function | Gives you |
|---|---|
| `url.parse(text)` | The parts as a plain dict, with the same keys as `toDict()` |
| `url.stringify(parts)` | A URL string from such a dict. Every key is optional and `null` counts as absent. `port` may be an int from 0 to 65535; any other part of the wrong type raises `ValueError` |
| `url.encode(text)`, `url.decode(text)` | A query-string component, encoded or decoded |
| `url.joinPath(base, segments...)` | The base URL with path segments added |

```gb
let parts = url.parse("https://example.com/path?k=v");
let text = url.stringify({"scheme": "https", "host": "example.com", "path": "/users"});

let encoded = url.encode("hello world");   # hello+world
let decoded = url.decode("hello+world");   # hello world

let api = url.joinPath("https://api.example.com", "v1", "users");
# https://api.example.com/v1/users
```

Use `url.URL` for chaining or repeated access to URL parts. Use `url.parse` when you
need a plain dict, for example to pass directly to JSON.

<a id="net"></a>

## A TCP server and client

`net.serve` calls your handler for each connection, with a dict that describes it.
`net.dial` connects, and returns a dict of the same kind:

<!-- doctest:run -->
```gb
import io;
import net;

let server = net.serve("127.0.0.1", 0, func(dict<string, any> conn): void {
    let name = io.readLine(conn["stream"]);
    conn["stream"].write("hello ${name}\n");
});

let port = net.splitHostPort(server["localAddr"])["port"] as int;
let client = net.dial("127.0.0.1", port);
client["stream"].write("Ada\n");
io.println(io.readLine(client["stream"]));

net.close(client["handle"]);
net.closeListener(server["handle"]);
```

```text
hello Ada
```

`net.serve(host, port, handler, opts)` returns
`{"handle": net.NetServerHandle, "localAddr": string}`. `localAddr` is the bound
address, useful with port `0`. Pass the `handle` to `net.serverStats(handle)` to poll
counters and to `net.closeListener(handle)` to stop the server.

`net.serve` closes each connection when its handler returns or throws, so a handler
does not have to close it, and a handler error is logged to stderr. If accepting
fails, for example because the process has run out of file descriptors during a
connection flood, the listener waits briefly (up to one second) and keeps accepting
rather than stopping.

### Server options

| Option | Default | Effect |
|---|---|---|
| `maxConcurrent`, `queueSize`, `onOverload` | no cap | As for [`http.listen`](14c-http-server.md#concurrency-limits). On overload the accepted socket is closed immediately, the same effect for `reject` and `drop` |
| `maxConnections` | `10000` | Open connections; further clients wait to be accepted until one closes. `0` is unlimited |
| `idleTimeoutMs` | `0` (off) | A read or write on an accepted connection that makes no progress for this long raises `TimeoutError`, so a silent client cannot hold a handler forever; see [sockets](14a-sockets.md#server-side) for when to set it |
| `ipBlocklist` | none | A [set of addresses](#sets-of-addresses) to [drop on accept](14c-http-server.md#connection-blocklist-1422) |
| `shareHandler` | `false` | Use one handler for every connection; see [Handler isolation](14c-http-server.md#handler-isolation-sharehandler) |

### Read limits

A peer that never sends a newline, or never closes, could otherwise fill your
memory. So reads from a network stream have limits, and raise `IOError` past them:

| Read | Limit |
|---|---|
| One line: `io.readLine(stream)` and `io.readLines(stream)` | 1 MiB (1048576 bytes), not counting the line ending |
| Everything: `stream.readAll()` and `io.readLines(stream)` | 64 MiB (67108864 bytes) in total. Pass `maxBytes` (`stream.readAll(maxBytes)`, `io.readLines(handle, maxBytes)`) to change it, or `0` for no limit |

They apply to the `stream` of a `net.serve` or `net.dial` connection and to the
stdout and stderr of an `ssh` session. Child process stdout and stderr streams have
the same line limit but no total limit; file and other streams have neither. The
generic `streams.readAll(src, chunk, maxBytes)` raises `IOError` past `maxBytes`
(default 64 MiB, `0` for no limit) whatever the source.

### TCP and UDP functions

`listenTcp` returns a `net.ListenerHandle`; the connect, accept and UDP functions
return a `net.SocketHandle`. Each function accepts only the kind it works on.

| For | Functions |
|---|---|
| TCP | `listenTcp`, `connectTcp`, `dial`, `accept`, `read`, `write`, `close`, `localAddr`, `remoteAddr`, `setDeadline`, `clearDeadline` |
| UDP | `listenUdp`, `dialUdp`, `readFrom`, `writeTo` |

- **Connecting.** `connectTcp(address, opts = {})` returns the socket handle.
  `dial(host, port, opts = {})` returns a dict with the socket as `handle`, a
  `stream` for line and chunk reads, and `localAddr` / `remoteAddr`.
- **Options.** Both take `timeoutMs` (connect timeout) and `tls`: `true`, or a dict
  of `verify`, `caCerts`, `caCertsOnly`, `clientCert`, `clientKey`, `serverName` and
  `minVersion` (as the [HTTP client's `tls` option](14c-http-server.md#client-tls-options)).
  Opts that are not a dict, a `timeoutMs` that is not a non-negative int, or any
  other key raise `ValueError`.
- **Closing.** `close` succeeds when the connection underneath is already gone, for
  example a TLS connection that the peer reset. Close each handle once: a second
  `close` raises `RuntimeError` (`unknown net handle 2`).
- **Errors** work as they do for HTTP: connection failures, deadline failures and
  bind conflicts throw `IOError`, so you can recover or report a clean message.

For versions of these calls that return tasks, import
[`async.net`](06-async-io.md#asyncnet).

### Address helpers

| Function | Does |
|---|---|
| `joinHostPort(host, port)` | Builds `host:port`, with brackets around an IPv6 host: `net.joinHostPort("::1", 8080)` is `"[::1]:8080"`. The port is an int (0-65535) or a string |
| `splitHostPort(address)` | Splits it into a dict with `host` and `port` |
| `lookupHost(host)` | Looks up the IP addresses of a host name |

A host, address or port of the wrong type, a port outside 0-65535, and a `net.serve`
handler that is not a function raise `ValueError`.

## IP and CIDR utilities (1.6.0)

A CIDR such as `10.0.0.0/8` names a range of addresses by their shared prefix. These
functions suit allow-lists, deny-lists, network classification and binary protocols:

<!-- doctest:run -->
```gb
import io;
import net;

let allow = ["10.0.0.0/8", "192.168.0.0/16", "127.0.0.1/32"];

func isInternal(string ip): bool {
    for (cidr in allow) {
        if (net.cidrContains(cidr, ip)) {
            return true;
        }
    }
    return false;
}

io.println(isInternal("10.5.5.5"));
io.println(isInternal("8.8.8.8"));
io.println(net.parseCidr("2001:db8::/32")["count"]);
```

```text
true
false
79228162514264337593543950336
```

| Function | Returns | Description |
|----------|---------|-------------|
| `net.parseIp(s)` | `dict<string, any>` | `{version: 4\|6, address: canonical, bytes: 4 or 16}` for any valid IPv4 / IPv6 address. Throws on malformed input. |
| `net.parseCidr(s)` | `dict<string, any>` | `{network, prefixLen, version, first, last, count}`. The network field is the masked base; count is the total host count and lifts to bigint for IPv6 ranges. Throws on malformed input. |
| `net.cidrContains(cidr, ip)` | `bool` | True when `ip` falls within `cidr`. IPv4-mapped IPv6 addresses (`::ffff:10.0.0.1`) match their IPv4 form. |
| `net.cidrRange(cidr)` | `dict<string, any>` | `{first, last, count}` for the CIDR's inclusive range. |
| `net.isIpv4(s)` | `bool` | True when `s` parses as IPv4. Never throws. |
| `net.isIpv6(s)` | `bool` | True when `s` parses as a native IPv6 address. Never throws; returns false for IPv4-mapped addresses. |
| `net.ipToBytes(s)` | `bytes` | Raw 4-byte (IPv4) or 16-byte (IPv6) representation. Throws on malformed input. |
| `net.ipFromBytes(b)` | `string` | Decodes 4 or 16 bytes back to a canonical IP string. Throws on any other length. |
| `net.ipSet(entries = [])` | `net.IpSet` | A thread-safe [set of addresses](#sets-of-addresses) (1.42.2). |

### Sets of addresses

`net.ipSet` holds IPs and CIDR prefixes and answers "is this address in any of these
networks" in near constant time however many entries it has. You can share one and
update it while servers use it, for example as an
[`ipBlocklist`](14c-http-server.md#connection-blocklist-1422):

```gb
let banned = net.ipSet(["203.0.113.0/24"]);
banned.add("198.51.100.7", 3600);        # for an hour
banned.contains("203.0.113.9");          # true
```

| Method | Returns | Description |
|--------|---------|-------------|
| `add(entry, ttlSeconds = 0)` | `void` | Adds an IP or CIDR; a positive `ttlSeconds` makes it expire. Invalid input raises `ValueError`. |
| `remove(entry)` | `bool` | Removes an IP or CIDR; returns whether it was present. |
| `contains(ip)` | `bool` | True when `ip` is in the set or one of its prefixes; false for an invalid address. IPv4-mapped IPv6 addresses match their IPv4 form. |
| `size()` | `int` | Number of unexpired entries. |
| `entries()` | `list<string>` | The unexpired entries sorted by address: a single address as `192.0.2.7`, a prefix as `10.0.0.0/8`, IPv4-mapped addresses in IPv4 form (1.53.0). |
| `dropped()` | `int` | How many connections and requests the servers that use this set as `ipBlocklist` have dropped. `remove` and `clear` leave the count as it is (1.58.0). |
| `clear()` | `void` | Removes every entry. |
