# Secrets and secure random values

<!-- docsite:split-from 12-security.md -->

Use `secrets` to read passwords and API keys at startup, and to make values that
nobody can guess. Use `secureRandom` when other people must be able to check that
a draw was fair.

| You want to | Use |
|---|---|
| Read a key from the environment or a file | [Reading secrets](#reading-secrets) |
| Make a session token or a reset code | [Secure random values](#secure-random-values) |
| Compare a token without leaking how much matched | [Constant-time comparison](#constant-time-comparison) |
| Copy a complete login, webhook or API key example | [Complete examples](#complete-examples) |
| Shuffle or roll dice so that players can verify it | [`secureRandom`](#provably-fair-rng-securerandom) |
| Get repeatable random numbers for tests or simulations | [`random`](20-utilities.md#random---deterministic-pseudo-random-number-generation) |

## Secrets

```gb
import secrets;
```

The `secrets` module is the canonical place for reading secret material at
startup and generating cryptographically secure random values.

### Reading secrets

`secrets.requireEnv(name)` reads an environment variable and throws a runtime
error if it is not set. Use this for required secrets at application startup:

```gb
import secrets;

let dbUrl  = secrets.requireEnv("DATABASE_URL");
let apiKey = secrets.requireEnv("API_KEY");
```

`secrets.getEnv(name)` returns the value or `null` if the variable is not set:

```gb
let logLevel = secrets.getEnv("LOG_LEVEL") ?? "info";
```

`secrets.readFile(path)` reads a secret from a file and returns the content as
a string with trailing newlines stripped. Useful for Docker secrets and
Kubernetes secret mounts:

```gb
let cert = secrets.readFile("/run/secrets/tls.crt");
let key  = secrets.readFile("/run/secrets/tls.key");
```

Prefer `secrets.requireEnv` and `secrets.readFile` over `sys.getenv` when
accessing secrets - it signals intent clearly and makes secret access auditable.

### Secure random values

All `secrets.random*` functions read from the OS cryptographic random source
(`/dev/urandom` on Linux). They are safe for generating tokens, nonces, salts,
and session IDs.

`secrets.randomBytes(n)` returns `n` random bytes as a `bytes` value:

```gb
let salt = secrets.randomBytes(16);   # 16 random bytes
```

`secrets.randomHex(n)` returns `n` random bytes encoded as a lowercase hex
string of length `2n`:

```gb
let token   = secrets.randomHex(32);   # 64-char hex token
let csrfKey = secrets.randomHex(16);   # 32-char key
```

`secrets.randomBase64(n)` returns `n` random bytes encoded as URL-safe Base64
(no padding):

```gb
let sessionId = secrets.randomBase64(32);   # URL-safe, ~43 chars
```

`secrets.randomInt(min, max)` returns a cryptographically random `int` in the
inclusive range `[min, max]`:

```gb
let otp = secrets.randomInt(100000, 999999);   # 6-digit OTP
let die = secrets.randomInt(1, 6);             # fair die roll
```

### `random` vs `secrets`: which one do I use?

Geblang ships two random number modules. Use the right one for the job:

| Purpose | Module | API |
|---------|--------|-----|
| Security tokens, session IDs, salts, OTPs, anything an attacker shouldn't predict | `secrets` | CSPRNG; reads from the OS entropy pool. Never seedable. |
| Simulation, sampling, shuffling, procedural generation, fuzz inputs, tests | `random` | Deterministic pseudo-random number generator. Seedable for reproducibility. |

`secrets.*` is the canonical security choice. `random.*` (documented in
[Utilities / random](20-utilities.md#random---deterministic-pseudo-random-number-generation))
is for everything else where reproducibility matters or cryptographic
guarantees do not.

### Constant-time comparison

`secrets.constantTimeEqual(a, b)` compares two strings or `bytes` values in
constant time, preventing timing-based side-channel attacks. A string is
compared as its UTF-8 bytes, and values of different lengths are unequal:

```gb
let submitted = request.headers["X-Webhook-Signature"];
let expected  = crypt.hmacSha256(secret, request.body);

if (secrets.constantTimeEqual(submitted, expected)) {
    # signature valid
}
```

Always use `constantTimeEqual` when comparing authentication tokens, HMAC
signatures, or any other security-sensitive value. Regular `==` comparison can
leak information about how many bytes matched.

### Complete examples

#### API key authentication middleware

```gb
import secrets;

const API_KEY = secrets.requireEnv("API_KEY");

func checkApiKey(string submitted): bool {
    return secrets.constantTimeEqual(submitted, API_KEY);
}
```

#### Session token generation and storage

```gb
import secrets;
import datetime;

func newSession(string userId): dict<string, string> {
    let token    = secrets.randomHex(32);
    let expireAt = datetime.nowUnix() + 86400;   # 24 hours
    # store {token: userId, expireAt: expireAt} in your session store
    return {"token": token, "expireAt": expireAt as string};
}
```

#### Webhook signature verification

```gb
import crypt;
import secrets;

const WEBHOOK_SECRET = secrets.requireEnv("WEBHOOK_SECRET");

func verifyWebhook(string body, string signature): bool {
    let expected = "sha256=" + crypt.hmacSha256(WEBHOOK_SECRET, body);
    return secrets.constantTimeEqual(signature, expected);
}
```

#### Password authentication flow

```gb
import crypt;

# On registration - store hash, not the password
func hashPassword(string password): string {
    return crypt.argon2idHash(password);
}

# On login
func checkPassword(string submitted, string stored): bool {
    return crypt.argon2idVerify(submitted, stored);
}
```

#### JWT authentication middleware (HS256)

```gb
import crypt;
import datetime;
import secrets;

const JWT_SECRET = secrets.requireEnv("JWT_SECRET");

func issueToken(string userId): string {
    return crypt.jwtSign(
        {
            "sub": userId,
            "exp": datetime.nowUnix() + 3600,
        },
        JWT_SECRET
    );
}

func verifyToken(string token): ?string {
    let payload = crypt.jwtVerify(token, JWT_SECRET);
    if (payload == null) {
        return null;
    }
    return payload["sub"] as string;
}
```

#### TLS certificate for a local HTTPS server

```gb
import crypt;
import io;

let result = crypt.generateSelfSignedCert({
    "subject":     {"commonName": "localhost"},
    "dnsNames":    ["localhost"],
    "ipAddresses": ["127.0.0.1"],
    "validDays":   365,
});

io.writeText("server.crt", result["cert"]);
io.writeText("server.key", result["key"]);
```

## Provably-fair RNG (`secureRandom`)

The `secureRandom` module (added in 1.6.0) provides a verifiable
random-number stream for use cases where an outcome has to be
auditable after the fact: gaming, lotteries, betting, public
draws, distributed leader elections, any place where "did the
house cheat?" is a real question.

It uses a commit / reveal scheme. `openSession` gets a fresh 32-byte
server seed from the operating system's cryptographic random source.
The server publishes its SHA-256 commitment before drawing, derives
values from HMAC-SHA-256 keyed by that seed, then reveals the seed.
Anyone with the original commitment, client seed, and complete audit
log can re-derive the draws. Keep the seed secret until every result
that depends on it has been decided.

For ordinary cryptographic tokens or session IDs, keep using
`secrets.*`. The session-based `secureRandom` overloads serve the narrower
case where the caller has to prove fairness. Its session-free helpers use
the operating system's cryptographic random source without an audit log.

### Surface

| Function | Purpose |
|----------|---------|
| `secureRandom.openSession(opts = {})` | Reads a fresh 32-byte server seed from the OS CSPRNG. `opts.clientSeed` (string) adds caller-supplied input to every draw; it is not the entropy source. |
| `secureRandom.fromSeed(seedHex, clientSeed = "")` | Opens a session from a caller-supplied hex seed. Use 32 cryptographically random bytes (64 hex characters) for real games; fixed or predictable seeds are for tests and replays. |
| `secureRandom.commitment(s)` | Returns `sha256(serverSeed)` as a 64-char hex string. Publish this before drawing. |
| `secureRandom.reveal(s)` | Returns the server seed (hex) and locks the session so no further draws are allowed. |
| `secureRandom.auditLog(s)` | Returns the per-draw records: `{nonce, method, args, output}` in draw order. |
| `secureRandom.auditLogJson(s)` | Returns the audit log + commitment + clientSeed (and serverSeed, once revealed) as a JSON envelope ready to publish. |
| `secureRandom.bytes(s, n)` | Draws `n` provably-fair random bytes. |
| `secureRandom.uintRange(s, lo, hi)` | Unbiased uniform integer in `[lo, hi)`. Uses rejection sampling. |
| `secureRandom.randomInt(min, max)` / `randomInt(s, min, max)` | Uniform integer in `[min, max]`, both ends included (1.35.2). Session optional. |
| `secureRandom.randomInts(s, count, min, max)` | `count` uniform integers in `[min, max]` (both ends included) as one audited draw: one nonce, one audit entry whose output is the list (1.41.1). `count` is 0 to 65,536. |
| `secureRandom.randomBytes(n)` / `randomBytes(s, n)` | `n` random bytes (1.35.2). Session optional. |
| `secureRandom.float(s)` | Uniform float in `[0, 1)`. |
| `secureRandom.bool()` / `bool(s)` | Fair coin flip. Session optional (1.39.0). |
| `secureRandom.choice(items)` / `choice(s, items)` | Uniformly picks one element of a non-empty list. Session optional (1.39.0); empty lists raise ValueError. |
| `secureRandom.shuffle(s, items)` | Fisher-Yates shuffled copy. |
| `secureRandom.weightedChoice(s, items, weights)` | Picks one element with probability proportional to its weight. |
| `secureRandom.verifyCommitment(commit, seedHex)` | True if `sha256(seedHex) == commit`. |
| `secureRandom.replay(seedHex, clientSeed, nonce, method, args)` | Reproduces a single draw outside a session; same inputs always yield the same output. |

### Quick draws: `randomInt` and `randomBytes`

`randomInt` and `randomBytes` are the simplest way in. Called on their
own they read the OS cryptographic random source, exactly like
`secrets.randomInt` and `secrets.randomBytes`:

```gb
import secureRandom;

let roll  = secureRandom.randomInt(1, 6);     # 1..6, both ends included
let token = secureRandom.randomBytes(16);     # 16 random bytes
```

For a coin flip or selecting a list item, use `secureRandom.bool()` or
`secureRandom.choice(items)`. These also use OS cryptographic randomness;
they require no session and create no audit records:

```gb
let heads = secureRandom.bool();
let prize = secureRandom.choice(["book", "mug", "shirt"]);
```

Pass a session as the first argument and the same call becomes a
provably-fair draw: it is derived from the session seed, recorded in the
audit log, and can be re-derived with `replay`:

```gb
let s = secureRandom.openSession({"clientSeed": "player#42"});
let roll = secureRandom.randomInt(s, 1, 6);
let salt = secureRandom.randomBytes(s, 16);
```

A draw made without a session is unpredictable but leaves no audit
trail; use a session whenever the outcome has to be verifiable later.
With a session, `min` and `max` must fit in 64 bits; without one they
may be any size. `randomBytes(s, n)` is the same draw as `bytes(s, n)`
and is logged under the method name `bytes`; `randomInt(s, min, max)` is
logged as `randomInt`.

### Example: an auditable poker deal

Shuffle a standard deck once, then take cards in order. This gives
uniform draws without replacement: `choice` on the full deck for each
card could deal the same card twice. `shuffle` returns a shuffled copy
and records the input deck and result as one draw (nonce 0). Taking
cards from that order needs no new randomness for each card.

For a game where the player must rule out the server choosing a seed
to suit a known client seed, generate a secret seed with `secrets`,
publish its commitment, **then** accept the player's client seed.
Create a new session from those two inputs before any draw. Save the
published commitment outside the server's final audit log so a later
replacement is detectable.

```gb
import secrets;
import secureRandom;
import io;

let serverSeed = secrets.randomHex(32);
let precommit = secureRandom.fromSeed(serverSeed);
let publishedCommitment = secureRandom.commitment(precommit);
io.println("publish before accepting the player seed: " + publishedCommitment);

let playerSeed = "player-provided-seed-for-hand-42";
let game = secureRandom.fromSeed(serverSeed, playerSeed);
let deck = [];
for (suit in ["C", "D", "H", "S"]) {
    for (rank in ["2", "3", "4", "5", "6", "7", "8", "9", "T", "J", "Q", "K", "A"]) {
        deck.push(rank + suit);
    }
}
let shuffled = secureRandom.shuffle(game, deck);
let firstCard = shuffled[0];
let secondCard = shuffled[1];
io.println("first two cards: " + firstCard + " " + secondCard);

/* Publish only after the hand can no longer be changed. */
secureRandom.reveal(game);
io.println(secureRandom.auditLogJson(game));
```

The published JSON contains the seed, client seed, input deck, shuffled
deck, and nonce. Check the original commitment against the revealed
seed, replay the shuffle, and compare the dealt cards with the first
cards of the replayed deck. Preserve the complete deal order and game
rules separately if a third party must verify which cards were shown
to each player. Never reveal the seed while later hands still depend
on it; use a fresh seed and commitment per independently revealed game.

### Example: a provably-fair dice roll

For a simpler round where the client seed is already known,
`openSession` obtains the secret server seed from the OS CSPRNG.
The `clientSeed` string is additional input to each draw; it does
not seed the CSPRNG and need not be secret. Publish the commitment
before the first draw and keep a copy that the server cannot replace.

```gb
import secureRandom;
import io;

# The "house" opens a session and publishes the commitment first.
let s = secureRandom.openSession({"clientSeed": "player#42"});
io.println("commitment: " + secureRandom.commitment(s));

# The house draws an outcome.
let outcome = secureRandom.uintRange(s, 1, 7);   # 1..6
io.println("you rolled: " + (outcome as string));

# At end of round (or end of day) the house reveals the seed.
let seed = secureRandom.reveal(s);
io.println("seed: " + seed);
io.println(secureRandom.auditLogJson(s));
```

### Verifying after the fact

A third party needs the commitment saved when it was originally
published, plus the revealed seed and audit log. The example reads
that earlier commitment from a separate file containing exactly its
64 hex characters, without a trailing newline:

```gb
import secureRandom;
import json;
import io;

let published = json.parse(io.readText("round-1234.json"));
let priorCommitment = io.readText("round-1234.commitment");
if (published["commitment"] != priorCommitment) {
    throw RuntimeError("audit log changed the original commitment");
}
if (!secureRandom.verifyCommitment(priorCommitment, published["serverSeed"] as string)) {
    throw RuntimeError("server seed does not match published commitment");
}

let nextNonce = 0;
for (draw in published["draws"]) {
    if (draw["nonce"] != nextNonce) {
        throw RuntimeError("missing or out-of-order draw");
    }
    let expected = secureRandom.replay(
        published["serverSeed"] as string,
        published["clientSeed"] as string,
        draw["nonce"] as int,
        draw["method"] as string,
        draw["args"] as list<any>
    );
    if (draw["output"] != expected) {
        throw RuntimeError("draw " + (draw["nonce"] as string) + " does not replay");
    }
    nextNonce += 1;
}
```

### Notes

- Per-draw randomness derives from
  `hmacSha256(serverSeed, json({clientSeed, nonce, method, args}))`,
  so identical inputs always produce identical outputs. The
  caller cannot influence the result without changing the input,
  and the server cannot retroactively change the result without
  invalidating the commitment.
- `uintRange` uses rejection sampling so the distribution stays
  unbiased even for ranges that are not powers of two.
- `randomInts` reads its values in order from
  `hmacSha256(serverSeed, message + ":block:" + k)` for `k = 0, 1, ...`,
  four 64-bit values to a block, skipping any value rejection sampling
  turns down, so the whole list replays from its one audit entry.
- `shuffle` uses Fisher-Yates with unbiased index draws. Replay checks
  that a published draw follows the committed seed and recorded inputs;
  it cannot prove that the server used good entropy, published every
  game, or followed the claimed dealing rules. A server can still
  abandon a committed game. The timing of the client seed matters:
  if the server knows it before committing, it can search for a
  favorable server seed.
- Once `reveal` has been called the session refuses further
  draws. This prevents accidentally leaking entropy from a
  revealed seed.
- For plain unpredictable randomness (session IDs, tokens, OTPs), use
  `secrets.*` or session-free `secureRandom` helpers. Open an audited session
  when the audit trail matters.
