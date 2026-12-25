# Messaging

The `messaging` module is a backend-agnostic queue + topic surface.
Application code uses one API across brokers; the chosen backend
handles the underlying protocol (AWS SQS, RabbitMQ AMQP, ActiveMQ
STOMP, Kafka).

## Connecting

`messaging.connect(opts)` returns a queue handle. The `driver` key
selects the backend; remaining keys are validated by that backend.

Configured-service example: set `AWS_ACCESS_KEY_ID` and
`AWS_SECRET_ACCESS_KEY`, and replace the sample queue URL with your SQS queue.

<!-- doctest:check -->
```gb
import messaging;
import sys;

let q = messaging.connect({
    "driver":    "sqs",
    "region":    "us-east-1",
    "queueUrl":  "https://sqs.us-east-1.amazonaws.com/123456789012/orders",
    "accessKey": sys.getenv("AWS_ACCESS_KEY_ID") as string,
    "secretKey": sys.getenv("AWS_SECRET_ACCESS_KEY") as string,
});
```

## Publishing

`publish(payload)` accepts a string, bytes, or any value that JSON
can serialise. The text-based brokers (SQS, SNS, STOMP) send a `bytes`
payload as text when it is valid UTF-8 and raise a clear error on binary
bytes, so encode those first (for example as base64). The binary-capable
brokers (Kafka, RabbitMQ) send raw bytes as-is. Other non-string payloads
are JSON-encoded before being sent so the consumer can `json.parse` them
back.

```gb
q.publish("ping");
q.publish({"orderId": 42, "amount": 100});
```

## Receiving

`receive(timeoutMs)` blocks up to the timeout. Returns the message
dict or `null` when the window expires with no message. A negative
`timeoutMs` raises `ValueError`. Each dict
carries:

| Key | Type | Notes |
|-----|------|-------|
| `body` | string | Raw payload. JSON dicts come back as encoded JSON; parse client-side. |
| `id` | string | Broker-side identifier (informational; not needed for ack). RabbitMQ and STOMP: an id that `publish` sets and that stays the same on redelivery; the broker's own id when the producer set none. |
| `handle` | string | The receipt handle - pass to `ack()` to delete. |
| `redelivered` | ?bool | Whether the broker delivered this message before; `null` when the broker does not say. |
| `deliveryCount` | ?int | Deliveries so far, this one included; `null` when the broker does not report it. |

```gb
let msg = q.receive(20000);   /* up to 20s long-poll */
if (msg != null) {
    io.println(msg["body"]);
    q.ack(msg["handle"]);
}
```

`ack()` accepts either the handle string or the whole message dict.

## Consuming continuously

`consume(handler)` blocks in a receive loop, dispatching every
delivered message to the supplied callable and acknowledging on
clean return:

```gb
q.consume(func(any msg): void {
    let order = json.parse(msg["body"] as string);
    process(order);
});
```

The callable runs synchronously inside the consume loop, one message at a
time. The message is acknowledged when the callable returns, so a handler that
hands the work to `async.run` and returns has already acknowledged it. An
`async` handler counts as returning when its task finishes. For
parallel processing, run several consumers on separate handles instead.

### Failures and redelivery

- **Handler throws:** the message is nacked with requeue (where the broker
  supports it) and the error propagates out of `consume`, which stops. Catch
  errors inside the handler to keep consuming, or wrap the `consume` call to
  restart it.
- **Stopping:** `consume` runs until the handle is closed (RabbitMQ, STOMP,
  Kafka) or the handler throws (SQS loops until then). Use
  [`consumeUntil(handler, shouldStop)`](#managed-consumption) for a loop you
  can stop cleanly.
- **Unacknowledged messages:** a message from `receive` or a failed handler
  that is never acknowledged is redelivered by the broker's own rules. RabbitMQ
  and STOMP redeliver once the connection closes; SQS makes it visible again
  when its visibility timeout expires; Kafka resumes from the last committed
  offset when a consumer in the same group restarts.
- **Rejecting:** `nack(message, requeue = true)` gives a received message
  back to the broker (see [Rejecting messages](#rejecting-messages)).
- **Settling in the handler:** a `consume` or `consumeUntil` handler may call
  `ack` or `nack` on its own message. The loop then neither acknowledges it
  nor, if the handler throws, requeues it. A queue class of your own gets the
  same behaviour by implementing `messaging.managed.SettlementTracking`
  (`settledHandle()` and `clearSettled()`).

### Rejecting messages

`q.nack(message)` returns a message for redelivery; `q.nack(message, false)`
rejects it for good. What each broker does:

| Driver | `requeue = true` | `requeue = false` | `deliveryCount` |
|--------|------------------|-------------------|-----------------|
| `rabbitmq` | Redelivered | Dead-lettered if the queue has a dead-letter exchange, else dropped | Quorum queues; classic queues give `1` on first delivery and `null` after |
| `sqs` | Visible again at once | Deleted | Always |
| `stomp` / `activemq` | `NACK`; the broker's redelivery policy applies | `NACK` with `requeue:false`; the broker's policy applies | `null` |
| `kafka` | Raises `messaging.NotSupportedError` | Commits past the message | `null` |

A queue class of your own that implements `messaging.MessageQueue` without a
`nack` method raises `messaging.NotSupportedError` from `nack`.

```gb
let msg = q.receive(20000);
if (msg != null) {
    try {
        process(msg["body"]);
        q.ack(msg);
    } catch (Error e) {
        let tries = msg["deliveryCount"] ?? 1;
        q.nack(msg, (tries as int) < 5);
    }
}
```

## Topics (pub/sub)

A queue delivers each message to exactly one consumer. A topic
broadcasts each published message to every active subscriber. The
two surfaces share the same option keys; the difference is how
many subscribers receive a given message.

`messaging.topic(opts)` returns a topic handle:

```gb
let topic = messaging.topic({
    "driver": "rabbitmq",
    "url":    "amqp://localhost/",
    "topic":  "events.user.signup",
});

topic.publish({"userId": 42});

topic.subscribe(func(any msg): void {
    io.println("received: " + (msg["body"] as string));
});
```

Backends differ in how they implement fan-out:

| Driver | Fan-out mechanism |
|--------|-------------------|
| `rabbitmq` | Fanout exchange named after `topic`. Each `subscribe()` declares a server-named, exclusive, auto-delete queue bound to the exchange. |
| `stomp` / `activemq` | `/topic/<name>` destination namespace; the broker fans out at the destination. Pass `destination` like a queue would; a bare name is auto-prefixed with `/topic/`. |
| `kafka` | Single topic; each `subscribe()` opens its own consumer group so every subscriber sees every record. |
| `sns` | AWS SNS Publish for the producer side; subscribers pair an SQS queue with the topic (subscription set up out of band) and poll it. |
| `sqs` | Not supported. SQS itself does not fan out; AWS SNS is the proper pub/sub primitive and can target SQS subscriptions. Calling `messaging.topic({"driver":"sqs",...})` throws with this guidance. |

`subscribe(handler)` blocks for the lifetime of the topic handle.
Spawn it on its own task if you want to keep publishing
concurrently:

Fragment: use a connected topic from the preceding backend examples and supply
`handleEvent(msg)`. Retain the subscriber task and close the topic during
shutdown so its blocking subscription can finish.

```gb
import async;

async.run(func(): void {
    topic.subscribe(func(any msg): void {
        handleEvent(msg);
    });
});

topic.publish({"event": "tick"});
```

`close()` releases broker-side resources (channel + connection for
RabbitMQ, socket for STOMP, writer for Kafka).

## RabbitMQ specifics

The RabbitMQ backend speaks AMQP 0.9.1 over TCP. Connect with an
`amqp://` URL; the backend opens one connection and one channel per
queue handle and declares the queue durably on construction.

```gb
let q = messaging.connect({
    "driver":     "rabbitmq",
    "url":        "amqp://guest:guest@localhost:5672/",
    "queue":      "orders",
    "exchange":   "",           # default: direct-to-queue
    "routingKey": "orders",     # default: queue name
    "durable":    true,          # default
});
```

Required options:

| Key | Notes |
|-----|-------|
| `driver` | `"rabbitmq"` |
| `url` | Standard AMQP URL (user / password / host / port / vhost). |
| `queue` | Queue name. Declared on connect with the `durable` flag. |

Optional:

| Key | Default | Notes |
|-----|---------|-------|
| `exchange` | `""` | Empty string = default exchange (direct-to-queue routing). |
| `routingKey` | queue name | Routing key for publishes. |
| `durable` | `true` | Queue survives broker restart. |

`receive(timeoutMs)` polls with AMQP `basic.get`. The poll cadence
inside the timeout window is 50 ms, so `timeoutMs=200` makes up to
four broker round-trips before returning `null`. Use a smaller value
for a tight latency budget; use the long-polling `receive(20000)`
pattern from SQS instead if you want broker-side waiting.

The lower-level `amqp` module (`amqp.dial`, `amqp.channel`,
`amqp.declareQueue`, `amqp.declareExchange`, `amqp.queueBind`,
`amqp.publish`, `amqp.get`, `amqp.ack`, `amqp.nack`, `amqp.close`) is available for
cases the `MessageQueue` facade doesn't cover (custom exchange topologies,
QoS prefetch, multiple consumers per channel). `amqp.publish` takes a
`messageId` option, and `amqp.get` returns it as `messageId` (empty when the
producer set none).

`amqp.declareExchange(channel, name, kind, opts?)` declares an exchange of
kind `direct`, `fanout`, `topic` or `headers` (`opts.durable` defaults to
`true`, `opts.autoDelete` to `false`), and
`amqp.queueBind(channel, queue, exchange, routingKey)` binds a queue to it.

## STOMP specifics (ActiveMQ + RabbitMQ-via-plugin)

STOMP 1.2 is a small text-based protocol supported natively by
ActiveMQ, ActiveMQ Artemis, and several other brokers, and
available on RabbitMQ via the `rabbitmq_stomp` plugin. The driver
name `"stomp"` and the alias `"activemq"` both select this backend.

```gb
let q = messaging.connect({
    "driver":      "stomp",
    "host":        "broker.internal",
    "port":        61613,
    "destination": "/queue/orders",
    "login":       env.get("STOMP_USER"),
    "passcode":    env.get("STOMP_PASS"),
});
```

Required options:

| Key | Notes |
|-----|-------|
| `driver` | `"stomp"` or `"activemq"` |
| `host` | Broker host. |
| `port` | Broker port (typically 61613 for plain, 61614 for TLS). |
| `destination` | Queue or topic name. ActiveMQ uses `/queue/foo` / `/topic/foo`; RabbitMQ STOMP uses `/queue/foo` / `/exchange/foo`. |

Optional:

| Key | Default | Notes |
|-----|---------|-------|
| `login` | `""` | Broker username. |
| `passcode` | `""` | Broker password. |
| `virtualHost` | `"/"` | STOMP `host` header. |
| `ackMode` | `"client-individual"` | STOMP subscription ack mode: `"auto"`, `"client"` or `"client-individual"`. |
| `tls` | none | `true`, or a TLS dict (`verify`, `caCerts`, `caCertsOnly`, `clientCert`, `clientKey`, `serverName`) as for `sockets.dial`. Connects to the broker's STOMP-over-TLS port (`stomp+ssl`). |
| `timeoutMs` | `30000` | Bounds connecting and the `CONNECTED` reply, and reading the rest of a frame once it starts. Raises `TimeoutError`. `0` for no limit. |
| `maxFrameBytes` | `16777216` (16 MiB) | A received frame larger than this, counting the command, headers and body, raises `IOError`. `0` for no limit. |

Any other key raises `ValueError` naming it, before connecting. So does a
value of the wrong kind: a `port` that is not an int from 1 to 65535, a
`host`, `destination`, `login`, `passcode`, `virtualHost` or `ackMode` that is
not a string, or an `ackMode` other than the three above. A missing `host`,
`port` or `destination` raises `RuntimeError`, as for the other drivers'
required options.

```gb
let q = messaging.connect({
    "driver":      "stomp",
    "host":        "broker.internal",
    "port":        61614,
    "destination": "/queue/orders",
    "tls":         true,
});
```

The driver opens one TCP connection, sends `CONNECT`, expects
`CONNECTED`, then sends one `SUBSCRIBE` against the destination.
Subsequent `receive(timeoutMs)` calls wait up to `timeoutMs` for the next
`MESSAGE` frame on that subscription and return `null` when none starts in
time; `receive(0)` waits without limit. A frame with more than 100 headers
raises `IOError`.

`publish()` uses the standard STOMP `SEND` frame with explicit
`content-length` for binary-safe payloads, and gives each message a random
id. `publishWithId(payload, messageId)` sends the id you choose instead; it
raises `ValueError` for an empty id or one containing a newline, colon or
backslash. `ack()` sends an `ACK`
frame referencing the subscription's ack id (preferred over
`message-id` per STOMP 1.2). `close()` sends `DISCONNECT` and closes
the socket.

## Kafka specifics

The Kafka backend speaks the native Kafka protocol via the
underlying `segmentio/kafka-go` client. The `MessageQueue` facade
maps onto a single topic with one consumer-group member per
handle: `publish()` produces records, `receive()` fetches the
next record assigned to this group, and `ack()` commits the
offset for the last fetched record.

```gb
let q = messaging.connect({
    "driver":  "kafka",
    "brokers": ["kafka-0:9092", "kafka-1:9092"],
    "topic":   "orders",
    "groupId": "order-processor",
});
```

Required options:

| Key | Notes |
|-----|-------|
| `driver` | `"kafka"` |
| `brokers` | list of `host:port` bootstrap brokers. |
| `topic` | Topic name. |
| `groupId` | Consumer-group id used by `receive` / `ack`. |

Optional:

| Key | Default | Notes |
|-----|---------|-------|
| `autoCreateTopic` | `false` | When true, the writer asks the broker to create the topic on first publish. |

`receive(timeoutMs)` calls `FetchMessage` with that deadline. Unlike
the queue brokers, Kafka delivers records at the consumer's pace -
fetching does not remove anything from the log. `ack()` commits the
offset of the last fetched record to the group's committed-offset
store; restarting the consumer with the same `groupId` resumes
after the last committed offset.

For lower-level access (manual partition assignment, custom
balancers, headers), the `kafka` native module is exposed:
`kafka.writer`, `kafka.write`, `kafka.reader`, `kafka.read`,
`kafka.commit`, `kafka.close`.

## SQS specifics

The SQS backend speaks the REST API (query-string form) signed with
AWS Signature V4. No long-lived connection: each call is an
independent HTTPS request. `receive(timeoutMs)` maps to the SQS
`WaitTimeSeconds` parameter rounded up to whole seconds, capped at
the SQS-side maximum of 20.

Required options:

| Key | Notes |
|-----|-------|
| `driver` | `"sqs"` |
| `region` | AWS region of the queue (used in the credential scope). |
| `queueUrl` | Full URL returned by SQS at queue creation. |
| `accessKey` | IAM access key ID. Read from env in production. |
| `secretKey` | IAM secret access key. Read from env in production. |

Optional:

| Key | Notes |
|-----|-------|
| `sessionToken` | Session token for temporary credentials (STS, an assumed role, `AWS_SESSION_TOKEN`). Sent as the signed `X-Amz-Security-Token` header. |

The implementation is in `stdlib/messaging/sqs.gb` and can be
inspected as a reference for adding new backends.

## SNS specifics

The SNS backend handles pub/sub on AWS. `publish()` signs each
request with sigv4 and POSTs to the regional SNS endpoint
(`https://sns.<region>.amazonaws.com/`). `subscribe()` polls a
paired SQS queue: the SNS->SQS subscription is set up out of band
(`aws sns subscribe ... --protocol sqs --endpoint <queue-arn>`),
then `subscribe(handler)` drives the SQS consume loop and
forwards each delivered notification to the handler.

```gb
let topic = messaging.topic({
    "driver":    "sns",
    "region":    "us-east-1",
    "topicArn":  "arn:aws:sns:us-east-1:123:orders",
    "queueUrl":  "https://sqs.us-east-1.amazonaws.com/123/orders-sub",
    "accessKey": env.get("AWS_ACCESS_KEY_ID"),
    "secretKey": env.get("AWS_SECRET_ACCESS_KEY"),
});
topic.publish({"orderId": 42});
topic.subscribe(func(any msg): void {
    let payload = msg["body"] as string;
    /* payload is the raw SNS notification JSON; if you want just
     * the original Message field, parse and extract:
     * json.parse(payload)["Message"]. */
});
```

Required options:

| Key | Notes |
|-----|-------|
| `driver` | `"sns"` |
| `region` | AWS region of the topic. |
| `topicArn` | Full ARN of the SNS topic. |
| `accessKey` | IAM access key ID with `sns:Publish` (and `sqs:ReceiveMessage` on the subscription queue if subscribing). |
| `secretKey` | IAM secret access key. |
| `queueUrl` | Optional. SQS queue subscribed to the topic. Required to call `subscribe()` or `subscribeUntil()`; omit if you only publish. |
| `sessionToken` | Optional. Session token for temporary credentials, sent as the signed `X-Amz-Security-Token` header on SNS and paired SQS requests. |
| `endpoint` | Optional. SNS endpoint URL, for a VPC endpoint or a local emulator (default `https://sns.<region>.amazonaws.com/`). |

Publish-only setups can skip `queueUrl`; calling `subscribe()` or
`subscribeUntil()` without one raises `RuntimeError` naming `opts.queueUrl`. The implementation is in
`stdlib/messaging/sns.gb`.

## Adding a backend

Implement `messaging.contract.MessageQueue` (or `MessageTopic`) with
`implements`, importing `messaging.contract` rather than the `messaging`
facade to avoid a circular import, register it under a new driver
name in `messaging.gb`, and write tests under
`tests/stdlib/messaging_*_test.gb`. The interface is small by
design - one method per logical operation, no broker-specific
features leak into the facade.

## Managed consumption

Built-in queue handles also implement the optional `ManagedMessageQueue`
interface with `consumeUntil(handler, shouldStop)`. Topic handles implement
`ManagedMessageTopic.subscribeUntil(handler, shouldStop)`. Existing queue/topic
interfaces and blocking methods remain unchanged.

A managed consumer admits serial deliveries while its stop predicate is false.
It acknowledges only after a successful handler, waits for dispatch and
acknowledgement before closing, and joins its reader task. Failures propagate to
the owner; unacknowledged work follows the backend's redelivery rules. Different
handles may be supervised concurrently; never concurrently read or acknowledge
through one handle. Topic subscribers remain subject to their backend's
ephemeral subscription and retention rules.

RabbitMQ and STOMP can interrupt idle transport reads on stop. Kafka uses bounded
reads; SQS uses bounded HTTP deadlines. SQS visibility renewal is not provided:
choose a visibility timeout longer than expected handlers. Handlers must return
for cooperative drain to complete; use a supervised process for hard deadlines.
A custom handle must implement the optional interface to promise these lifecycle
semantics. No application payload is serialized as executable handler code.
