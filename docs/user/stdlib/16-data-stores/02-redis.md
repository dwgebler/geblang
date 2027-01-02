# Redis

The `redis` source-stdlib module provides a minimal RESP client over the native
`net` module. It is intended for application cache/session infrastructure,
queues backed by Redis lists, simple counters, pub/sub, and framework integrations.

```gb
import redis;
import io;

let client = redis.connect("127.0.0.1:6379");
defer client.close();

client.set("name", "Ada");
io.println(client.get("name"));
```

## Connecting

`redis.connect(address, opts = {})` returns a `redis.Client`. The address is a
TCP `host:port` string. `opts.timeoutMs` bounds the connect (including any TLS
handshake) and each command: the deadline is armed afresh before every command's
write and covers reading its reply, so a connection can sit idle for any length
of time between commands. The default is `5000`; `0` disables the deadline.
`timeoutMs` and `tls` (below) are the only options; any other key raises
`ValueError` naming the key.

A command that exceeds the deadline raises `TimeoutError` and closes the
connection, because the unread part of the reply would otherwise corrupt the
next command. Later calls on that client raise a `RuntimeError` saying the
connection is closed; connect again to recover. `close()` may be called more
than once.

A reply nested more than 128 arrays deep, or containing a line longer than
64 KiB (65536 bytes), raises `IOError` and closes the connection in the same
way.

```gb
let client = redis.connect("127.0.0.1:6379", {"timeoutMs": 2000});
```

### TLS

`opts.tls` connects over TLS (the `rediss://` scheme other tools use). `true`
verifies the server against the system trust store and the host in `address`.
A dict customises the handshake with the same keys as the HTTP client's `tls`
option, plus `serverName`:

| Key | Type | Description |
|-----|------|-------------|
| `verify` | `bool` | `false` skips certificate verification (testing only) |
| `caCerts` | `string` / `bytes` | PEM CA certificates to trust, added to the system pool |
| `caCertsOnly` | `bool` | Trust only `caCerts`, not the system pool |
| `clientCert`, `clientKey` | `string` / `bytes` | PEM client certificate and key for mutual TLS |
| `serverName` | `string` | Name to verify the certificate against (and send as SNI) when it differs from the dialled host, such as connecting by IP |

A certificate the client cannot verify raises `TlsError` from `connect`.

```gb
let client = redis.connect("redis.internal:6380", {
    "tls": {"caCerts": io.readText("/etc/ssl/redis-ca.pem")},
});
```

```gb
let client = redis.connect("127.0.0.1:6379");
defer client.close();

if (client.auth("secret")) {
    client.select(1);
}
```

## Client API

| Method | Returns | Description |
|--------|---------|-------------|
| `command(parts, raw = false)` | `any` | Send a raw Redis command represented as a list of strings. An error reply raises `RuntimeError`, including one nested in an array reply. `raw` keeps bulk strings as `bytes` |
| `ping()` | `bool` | Send `PING` and return whether Redis replied `PONG` |
| `auth(password)` | `bool` | Authenticate with `AUTH` |
| `select(database)` | `bool` | Select a numeric Redis database |
| `get(key)` | `any` | Return a string value or `null` |
| `getBytes(key)` | `?bytes` | Return a value as raw `bytes`, or `null` |
| `set(key, value)` | `bool` | Set a string value |
| `del(key)` | `int` | Delete one key |
| `exists(key)` | `bool` | Return whether a key exists |
| `expire(key, seconds)` | `bool` | Set a TTL |
| `ttl(key)` | `int` | Remaining time to live in seconds, or a negative status code (see below) |
| `incr(key)` | `int` | Increment an integer counter |
| `lpush(key, value)` / `rpush(key, value)` | `int` | Push to a list |
| `lpop(key)` / `rpop(key)` | `any` | Pop from a list |
| `lrange(key, start, stop)` | `list<any>` | Return a list range |
| `sadd(key, member)` / `srem(key, member)` | `int` | Add/remove set members |
| `sismember(key, member)` | `bool` | Test set membership |
| `smembers(key)` | `list<any>` | Return all set members |
| `hset(key, field, value)` | `int` | Set a hash field |
| `hget(key, field)` | `any` | Get a hash field |
| `hdel(key, field)` | `int` | Delete a hash field |
| `hgetAll(key)` | `dict<string, any>` | Return all hash fields as a dictionary |
| `publish(channel, message)` | `int` | Publish a message; returns how many subscribers received it |
| `subscribe(channels...)` / `psubscribe(patterns...)` | `redis.Subscription` | Enter pub/sub mode (see below) |
| `close()` | `void` | Close the TCP connection |

`ttl(key)` returns the remaining time-to-live in seconds, or one of Redis's
negative status codes: `-2` if the key does not exist, and `-1` if the key exists
but has no expiry set.

## Binary values

String accessors such as `get` decode values as UTF-8. Values that are valid
UTF-8 come back as strings. If a stored value is not valid UTF-8, `get` raises a
clear error naming `getBytes`; read such a value with `getBytes(key)` instead,
which returns the raw `bytes` (or `null` when the key is missing).

```gb
client.set("name", "Ada");
io.println(client.get("name"));       # "Ada"

let raw = client.getBytes("thumbnail");
io.println(bytes.toHex(raw));
```

## Pub/sub

`subscribe(channels...)` and `psubscribe(patterns...)` put the connection in
pub/sub mode and return a `redis.Subscription`. They return once Redis has
confirmed every subscription, so a message published after the call is
delivered. While the subscription is open the client refuses normal commands
with a `RuntimeError`; use a second client to publish or run other commands.

Each message is a dict with `channel`, `pattern` (the matching pattern for a
`psubscribe` delivery, otherwise `null`) and `message`. Channel names and
payloads decode the same way as `get`: valid UTF-8 becomes a `string`, anything
else stays `bytes`.

```gb
let subscriber = redis.connect("127.0.0.1:6379");
let publisher = redis.connect("127.0.0.1:6379");

let sub = subscriber.subscribe("orders");
sub.psubscribe("events.*");
publisher.publish("orders", "created:42");

let message = sub.next(1000);
if (message != null) {
    io.println("${message["channel"]}: ${message["message"]}");
}
sub.close();
```

`Subscription` methods:

| Method | Returns | Description |
|--------|---------|-------------|
| `next(timeoutMs = 0)` | `?dict<string, any>` | Next message, waiting up to `timeoutMs` (`0` waits indefinitely). `null` on timeout, after `close()`, or when nothing is subscribed |
| `consumeUntil(handler, shouldStop)` | `void` | Call `handler(message)` for each message until `shouldStop()` returns `true` (checked at least every 250 ms) or nothing is subscribed |
| `subscribe(channels...)` / `psubscribe(patterns...)` | `void` | Add channels or patterns |
| `unsubscribe(channels...)` / `punsubscribe(patterns...)` | `void` | Remove channels or patterns; with no arguments, remove all of that kind |
| `count()` | `int` | Number of channels plus patterns currently subscribed |
| `close()` | `void` | Unsubscribe from everything and return the client to normal command mode; undelivered messages are dropped |
| `isClosed()` | `bool` | Whether `close()` has run |

A `Subscription` is iterable. `for (message in sub)` waits for each message and
ends once nothing is subscribed, so it suits a dedicated listener that
unsubscribes to stop:

```gb
for (message in sub) {
    io.println(message["message"]);
}
```

When the loop itself subscribes, as in `for (message in client.subscribe("orders"))`, the
subscription ends with the loop, also after `break`, `return` or an error. Messages that the
loop did not reach are dropped, and the client is ready for normal commands or another
subscription. A loop over `redis.connect(address).subscribe("orders")` also closes the
connection. A `Subscription` in a variable stays open until you close it. A `FatalError`
leaves the subscription of a client that you keep open; close that client.

The per-command `timeoutMs` deadline applies to subscribe and unsubscribe
round trips but not to waiting for messages, so an idle subscription stays
open. If the server closes the connection, `next` raises `IOError`; connect a
new client to resubscribe.

## Examples

Strings, counters, and expiry:

```gb
client.set("session:123", "Ada");
client.expire("session:123", 3600);

io.println(client.get("session:123"));
io.println(client.ttl("session:123"));
io.println(client.incr("metric:login"));
```

Lists:

```gb
client.rpush("jobs", "send-email");
client.rpush("jobs", "sync-report");

io.println(client.lpop("jobs"));
io.println(client.lrange("jobs", 0, -1));
```

Sets:

```gb
client.sadd("roles:ada", "admin");
client.sadd("roles:ada", "editor");

io.println(client.sismember("roles:ada", "admin"));
io.println(client.smembers("roles:ada"));
```

Hashes:

```gb
client.hset("user:1", "name", "Ada");
client.hset("user:1", "email", "ada@example.com");

let user = client.hgetAll("user:1");
io.println(user["email"]);
```

Raw commands are available when the typed wrapper does not yet expose a Redis
command:

```gb
let info = client.command(["INFO", "server"]);
io.println(info);
```

The current client is intentionally small. It does not implement connection
pooling, cluster routing, streams, or automatic reconnection.
Use `command` for unsupported single-connection commands until higher-level
helpers are added.
