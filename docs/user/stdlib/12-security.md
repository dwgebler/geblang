# Security modules: crypt, secrets and secureRandom

For what the runtime and standard library protect against by default, by
attack, see the [Security](../17a-security.md) chapter.

## Crypt

Import syntax only: add these imports to code that uses the listed modules.
This block by itself performs no work.

```gb
import crypt;
```

The `crypt` module provides hashing, message authentication, password hashing,
JWT generation and verification, and asymmetric key and certificate helpers.
All functions are pure Go - no external tools or system libraries are required.

### Hashes

All hash functions accept a `string` and return a lowercase hex-encoded `string`.

```gb
import crypt;
import io;

io.println(crypt.sha256("hello"));
# 2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824

io.println(crypt.sha384("hello"));
io.println(crypt.sha512("hello"));
io.println(crypt.sha3_256("hello"));
io.println(crypt.blake2b("hello"));
io.println(crypt.sha1("hello"));    # legacy - avoid for security use
io.println(crypt.md5("hello"));     # legacy - avoid for security use
```

`crypt.crc32(text)` returns an `int` (not hex) - it is a checksum, not a
cryptographic hash:

```gb
io.println(crypt.crc32("hello"));   # 907060870
```

**Choosing a hash algorithm:**

| Algorithm | Output | Use when |
|---|---|---|
| `sha256` | 64 hex chars | General-purpose signatures, content addressing |
| `sha384` | 96 hex chars | A protocol fixes it, such as ES384 tokens |
| `sha512` | 128 hex chars | Larger security margin needed |
| `sha3_256` | 64 hex chars | Post-SHA-2 hardening, NIST standard |
| `blake2b` | 64 hex chars | High-speed hashing, file integrity |
| `sha1` | 40 hex chars | Legacy compatibility only |
| `md5` | 32 hex chars | Legacy checksums only |
| `crc32` | int | Non-cryptographic checksums |

### HMAC

`crypt.hmacSha256(secret, message)` computes an HMAC using SHA-256. Each
argument may be a `string` or `bytes`; the result is a lowercase hex string:

```gb
let sig = crypt.hmacSha256("my-secret-key", "the message");
io.println(sig);
# 3597f0b42cdeb61170c1d7e676ded1a89df23472ada47479b3bef47cfe5e5118

# Verify by recomputing and comparing with constant-time equality
let ok = secrets.constantTimeEqual(sig, crypt.hmacSha256("my-secret-key", "the message"));
io.println(ok);   # true
```

`crypt.hmacSha256Bytes(secret, message)` takes the same arguments and returns
the raw 32-byte digest as `bytes`, for protocols that expect a binary or
Base64-encoded signature:

```gb
import crypt;
import io;

let raw = crypt.hmacSha256Bytes("my-secret-key", "the message");
io.println(raw.length);       # 32
io.println(raw.toBase64());   # NZfwtCzethFwwdfmdt7RqJ3yNHKtpHR5s770fP5eURg=
io.println(raw.toHex() == crypt.hmacSha256("my-secret-key", "the message"));   # true
```

HMAC-SHA256 is the standard algorithm for webhook signature verification,
API request signing, and message integrity checks.

`crypt.hmac(algorithm, secret, message)` and `crypt.hmacBytes(algorithm,
secret, message)` compute an HMAC with any of `sha1`, `sha256`, `sha384` or
`sha512` (the name ignores case), as lowercase hex or raw `bytes`. An unknown
algorithm raises `RuntimeError`. Use them where a protocol fixes the hash,
such as TOTP codes, which use HMAC-SHA1 by default:

```gb
import crypt;
import io;

io.println(crypt.hmac("sha1", "Jefe", "what do ya want for nothing?"));
# effcdf6ae5eb2fa2d27416d5f184df9c259a7c79
io.println(crypt.hmacBytes("sha512", "my-secret-key", "the message").length);   # 64
```

### Password hashing

Never store passwords as plain hashes. Use a dedicated password hashing
function that incorporates a salt and a cost factor.

#### PHP-compatible unified API

`crypt.passwordHash(password, opts?)` and `crypt.passwordVerify(password, hash)`
produce and accept hashes that round-trip with PHP's
`password_hash` / `password_verify`. The hash strings are also accepted by
`passlib`, `argon2-cffi`, `bcryptjs` and other PHC-string-compatible
libraries.

```gb
/* Default: argon2id (memory=65536 KiB, time=3, parallelism=4). */
let hash = crypt.passwordHash("hunter2");
io.println(hash);                       /* $argon2id$v=19$m=65536,t=3,p=4$... */

/* Verify a hash produced by PHP, geblang, or any other library: */
io.println(crypt.passwordVerify("hunter2", hash));   /* true */
```

`opts.algorithm` picks between `"argon2id"` (default), `"bcrypt"`, and
`"argon2i"`. Choose `"bcrypt"` when another system that reads the hashes
only understands bcrypt; it emits PHP's `$2y$` prefix. bcrypt only uses the
first 72 bytes of a password, so instead of silently truncating, a longer
password (counted in UTF-8 bytes) raises `ValueError`. `opts.cost` tunes bcrypt
and needs `"algorithm": "bcrypt"`: a `cost` without an `algorithm` raises
`ValueError` rather than silently hashing with argon2id. `opts.memory` / `opts.time` /
`opts.parallelism` / `opts.keyLength` / `opts.saltLength` tune the argon2
variants (same shape as `crypt.argon2idHash`). An `algorithm` that is not a
string, or a `cost` or argon2 option that is not an int, raises `ValueError`.
So does a key the chosen algorithm does not read: `passwordHash` takes
`algorithm` plus `cost` for bcrypt, or plus `memory`, `time`, `parallelism`,
`keyLength` and `saltLength` for argon2id and argon2i, and `argon2idHash`
takes those five argon2 keys. Options that are not a dict raise `ValueError`
from these, from `crypt.jwk` and the JWT and JWE functions, and from
`generateSelfSignedCert`, `generateCsr` and `signCertificate`.

```gb
let bcrypt12 = crypt.passwordHash("hunter2", {"algorithm": "bcrypt", "cost": 12});
let argon    = crypt.passwordHash("hunter2", {"algorithm": "argon2id", "memory": 131072});
```

`passwordVerify` auto-detects the algorithm from the hash prefix
(`$2a$`, `$2b$`, `$2y$` for bcrypt; `$argon2id$`, `$argon2i$` for argon2)
and returns `false` for any unknown or malformed input rather than throwing.

`passwordVerify`, `argon2idVerify` and `bcryptVerify` read the cost from the
stored hash, and return `false` without computing anything when it is over
these limits: argon2 memory above 262144 KiB (256 MiB), time above 16 or
parallelism above 16; bcrypt cost above 16. Creating a hash above the same
limits (`passwordHash`, `argon2idHash`, `bcryptHash`) raises `ValueError`, so
every hash Geblang creates also verifies. The defaults are within the limits.
A bcrypt cost below 4, or one that is not an `int`, also raises `ValueError`;
use a cost from 4 to 16.

#### Argon2id (preferred)

`crypt.argon2idHash(password)` hashes a password using Argon2id and returns a
self-contained encoded string (PHC format) that includes the salt and parameters:

```gb
let hash = crypt.argon2idHash("hunter2");
io.println(hash);
# $argon2id$v=19$m=65536,t=3,p=4$<salt>$<hash>
```

`crypt.argon2idVerify(password, hash)` verifies a password against the stored
hash. Returns `true` on match:

```gb
let ok = crypt.argon2idVerify("hunter2", hash);
io.println(ok);   # true
io.println(crypt.argon2idVerify("wrong", hash));   # false
```

Default parameters: `memory=65536 KiB`, `time=3`, `parallelism=4`,
`keyLength=32`, `saltLength=16`. These can be tuned via an options dict:

```gb
let hash = crypt.argon2idHash("hunter2", {
    "memory":      131072,   # KiB (8-262144)
    "time":        4,        # iterations (1-16)
    "parallelism": 2,        # threads (1-16)
    "keyLength":   32,       # output bytes (16-1024)
    "saltLength":  32,        # salt bytes (8-1024)
});
```

Increase `memory` and `time` to make brute-force attacks more expensive. A
good starting point for interactive logins is `memory=65536, time=3`; for
high-security offline storage, use `memory=256000, time=4`. A value outside
the ranges above raises `ValueError`.

#### Bcrypt

`crypt.bcryptHash(password)` hashes a password with bcrypt at cost 10 (the
default). `crypt.bcryptVerify(password, hash)` verifies it:

```gb
let hash = crypt.bcryptHash("hunter2");
io.println(crypt.bcryptVerify("hunter2", hash));   # true

# Custom cost from 4 to 16 (higher = slower; outside that range raises ValueError)
let strongHash = crypt.bcryptHash("hunter2", 12);
```

Bcrypt is well-supported but limited to 72-byte passwords (a longer password
raises `ValueError`) and has lower memory-hardness than Argon2id. Calling
`crypt.bcryptHash` with a password that is not a `string`, or with other than
one or two arguments, also raises `ValueError`. Prefer Argon2id for new code. Note that
`crypt.bcryptHash` emits Go's `$2a$` prefix; use `crypt.passwordHash`
(above) when you need PHP-style `$2y$` output for cross-language interop.

### JWT - unified sign and verify

`crypt.jwtSign(payload, key, opts?)` and `crypt.jwtVerify(token, key, opts?)`
handle every supported algorithm through a single pair.
`crypt.jwtVerifyDetailed(token, key, opts?)` runs the same checks and also
reports why a token was rejected; see
[Why verification failed](#why-verification-failed-cryptjwtverifydetailed). The third `opts`
argument is optional; when omitted, signing defaults to HS256 and verify
accepts the algorithms that match the key's type (see "Algorithm-confusion
defence" below).

`jwtVerify` and `jwtVerifyDetailed` read five option keys: `allowedAlgs`,
`leewaySeconds`, `now`, `issuer` and `audience`. Any other key raises
`ValueError` naming the function and the key, for example
`crypt.jwtVerify: unknown option "audiance"`, so a misspelled option cannot
silently drop a check. `jwtSign` reads `alg`, `allowedAlgs`, `kid` and
`typ` and rejects any other key the same way, so a misspelled `alg` cannot fall back to
HS256. A value of the wrong type for one of these options, such as
`issuer: null` or `leewaySeconds: "30"`, raises `ValueError` too.

Supported algorithms: `HS256`, `HS384`, `HS512`, `RS256`, `RS384`, `RS512`,
`PS256`, `PS384`, `PS512`, `ES256`, `ES384`, `ES512`, `EdDSA` (Ed25519), plus `none` (only when
explicitly opted in - see "The `none` algorithm" below). Algorithm names are
case-sensitive, as in the JWT standard: `jwtSign` with any other `alg`, such
as `"hs256"`, raises `ValueError` naming it. Write `{"alg": "HS256"}`. The default
sign and verify policy never accepts `none` unless the caller passes
it inside `opts.allowedAlgs`.

The key shape depends on the algorithm:

| Algorithm family | Key for sign | Key for verify |
|------------------|--------------|----------------|
| HS256 / HS384 / HS512 | shared secret (string or bytes, not empty, not a PEM) | same shared secret |
| RS256 / RS384 / RS512 | RSA private key PEM | RSA public key PEM (or certificate PEM) |
| PS256 / PS384 / PS512 | RSA private key PEM | RSA public key PEM (or certificate PEM) |
| ES256 / ES384 / ES512 | EC private key PEM (P-256 / P-384 / P-521 respectively) | EC public key PEM (or certificate PEM) |
| EdDSA | Ed25519 private key PEM | Ed25519 public key PEM |

`jwtSign` with an HS algorithm raises `ValueError` for an empty secret and for
a key containing `-----BEGIN` (a PEM key is never an HMAC secret).
`jwtVerify` returns `null` for an HS token when the secret is empty, and
`jwtVerifyDetailed` reports `bad_signature`.

An RSA key must be 2048 to 8192 bits. With any other size `jwtSign` raises
`ValueError`, `jwtVerify` returns `null` for every token, and
`jwtVerifyDetailed` reports `weak_key`.

A token whose header has a `crit` member is refused, as the JWT standard
requires: it names extensions that a reader must understand, and these functions
support none. `jwtVerifyDetailed` reports `unsupported_critical_header`.

An Ed25519 public key must be a usable point on the curve. For a few special
keys (the points of small order) anyone can write a signature without a private
key, so `jwtVerify` returns `null` for every token checked with one, whether it
comes as a PEM, a JWK or part of a JWKS, and `jwtVerifyDetailed` reports
`bad_signature`. Keys from `crypt.generateEd25519Key()` and other normal key
generators are never affected.

#### Symmetric example (HS256)

```gb
let token = crypt.jwtSign(
    {
        "sub":  "user-42",
        "role": "admin",
        "exp":  datetime.nowUnix() + 3600,
    },
    "my-signing-secret"
);

let payload = crypt.jwtVerify(token, "my-signing-secret");
if (payload != null) {
    io.println(payload["sub"]);   # user-42
}
```

#### Asymmetric example (RS256 or ES256)

```gb
import crypt;

let priv = crypt.generateEcKey("P-256");
let pub  = crypt.publicKey(priv);

let token = crypt.jwtSign({"sub": "user-42"}, priv, {"alg": "ES256"});
let claims = crypt.jwtVerify(token, pub);
```

#### Algorithm-confusion defence

The verify policy is always pinned to the key type: a raw secret
verifies only the HS family, an RSA public key (a PEM given as a string
or as bytes) only RS256/384/512 and PS256/384/512, an EC public key only
ES256/384/512, an Ed25519 key only EdDSA, and a JWK or JWKS key only its own `alg` or key
type (`none` is excluded unless listed in `opts.allowedAlgs`). A token
whose header names an algorithm outside the key's family fails
verification, which closes the classic forgery where an HS token is
minted using a verifier's public PEM text as the HMAC secret.
`opts.allowedAlgs` only narrows this policy: the accepted algorithms are
the ones in both `allowedAlgs` and the key's family, plus `none` when
listed. Listing `HS256` with a PEM key, for example, accepts no HS
token. To accept a single algorithm, pass it alone; anything outside the
list is rejected before the key is loaded:

```gb
let claims = crypt.jwtVerify(token, pubPem, {"allowedAlgs": ["ES256"]});
```

The same `allowedAlgs` field is enforced on the sign side, so a
shared "this service only uses ES256" constant can flow through both
calls and a typo on either side raises immediately instead of
producing tokens the matching verifier rejects. `jwtSign` with an `alg`
that is not in `allowedAlgs` raises `ValueError` naming the algorithm.

#### JWK and JWKS

`crypt.jwk(pem, opts)` builds the RFC 7517 public JWK for a public,
certificate, or private PEM (private keys contribute their public
half). `kid` defaults to the RFC 7638 thumbprint; `alg` defaults per
key type (RS256 / ES256-512 by curve / EdDSA); `use` defaults to
`"sig"`. `crypt.jwks(keys)` assembles the `{"keys": [...]}` document
from PEM strings, `{pem, kid, alg}` dicts, or ready JWK dicts:

```gb
let set = crypt.jwks([
    {"pem": crypt.publicKey(currentKey), "kid": "2026-06"},
    {"pem": crypt.publicKey(previousKey), "kid": "2026-01"},
]);
```

`crypt.jwtVerify` accepts a JWKS (or single JWK) dict as its key:
the verification key is selected by the token header's `kid` (a
kid-less token verifies only against a single-key set), and the
algorithm is pinned to the matched key's `alg` (or its key-type
family), so key rotation and alg pinning come together:

```gb
let token = crypt.jwtSign(payload, currentKey, {"alg": "RS256", "kid": "2026-06"});
let claims = crypt.jwtVerify(token, set);
```

A key whose `use` is anything but `"sig"` is skipped. When several keys share a
`kid`, the first one that fits the token's `alg` is used. A key whose own `alg`
does not fit its `kty`, or is `none`, verifies nothing.

`crypt.jwtSign` writes `opts.kid` into the token header for this
purpose. It writes `opts.typ` too, a non-empty string that defaults to `JWT`.
Set it for token types that name themselves there, such as OAuth access tokens
(`at+jwt`, RFC 9068) and OpenID Connect logout tokens (`logout+jwt`):

```gb
let accessToken = crypt.jwtSign(payload, currentKey, {"alg": "RS256", "typ": "at+jwt"});
io.println(crypt.jwtDecode(accessToken)["header"]["typ"]);   # at+jwt
```

`jwtVerify` does not check `typ`. A service that accepts one type of token should
compare the header itself after verifying. Symmetric `oct` JWKs (`k` member) verify the HS family. A JWK whose RSA
exponent is even or outside 3 to 2147483647 is refused.

`jwtVerify` returns `null` for any invalid token - bad format, disallowed
algorithm, wrong key, corrupted signature, or a time, issuer or audience check
that fails.

#### The `none` algorithm

A JWT signed with `alg: "none"` carries no signature and exists in the
spec only for unsigned tokens. Accepting one is equivalent to trusting
arbitrary input, so the default policy on both sides rejects it:

```gb
crypt.jwtSign({"u": "x"}, "shh", {"alg": "none"});
# ValueError: alg "none" rejected by default; pass opts.allowedAlgs
# containing "none" to opt in
```

If you genuinely need unsigned tokens (test fixtures, signed-elsewhere
formats), opt in explicitly:

```gb
let unsigned = crypt.jwtSign(claims, "", {
    "alg":         "none",
    "allowedAlgs": ["none"],
});

let payload = crypt.jwtVerify(unsigned, "", {"allowedAlgs": ["none"]});
```

A verifier that should accept both signed and unsigned tokens lists
each algorithm it tolerates:

```gb
crypt.jwtVerify(token, secret, {"allowedAlgs": ["HS256", "none"]});
```

#### Expiry and not-before

`jwtVerify` checks the time claims as well as the signature. A token is valid
while the current time is before `exp` and at or after `nbf`; outside that
window it returns `null`, the same as for a bad signature. A claim that is
present but not a number is rejected. Tokens without `exp` or `nbf` are not
time-limited. A fractional `exp` rounds down and a fractional `nbf` rounds up,
so fractions never widen the window, and leeway on a far-future `exp` or
far-past `nbf` cannot overflow.

Two options adjust the check:

| Option | Default | Effect |
|--------|---------|--------|
| `leewaySeconds` | `0` | Accept tokens up to this many seconds past `exp` or before `nbf`, for clock skew between servers |
| `now` | the current time | Unix seconds to check against, for tests |

```gb
let payload = crypt.jwtVerify(token, secret, {"leewaySeconds": 30});
if (payload == null) {
    # bad signature, wrong algorithm, expired or not yet valid
}
```

`jwtVerifyRS256` and `jwtVerifyES256` apply the same checks.

#### Issuer and audience

Without options, `jwtVerify` does not look at the `iss` or `aud` claims. Two
options require them:

| Option | Effect |
|--------|--------|
| `issuer` | The token's `iss` must be a string equal to this value |
| `audience` | The token's `aud` must be a string equal to this value, or a list of strings that contains it |

A token missing the claim fails, as does an `iss` that is not a string or an
`aud` that is neither a string nor a list of strings. So does a token whose
payload is not a dict. Both options must be non-empty strings; any other value
raises `ValueError`. Comparison is exact and
case-sensitive.

```gb
let payload = crypt.jwtVerify(token, publicKeys, {
    "issuer":   "https://auth.example.com",
    "audience": "orders-api",
});
```

The deprecated `jwtVerifyRS256` and `jwtVerifyES256` take no options and never
check `iss` or `aud`.

#### Why verification failed: `crypt.jwtVerifyDetailed`

`jwtVerify` returns `null` for every failure. When the reason matters, for
example to ask the client to refresh an expired token but log a forged one,
call `crypt.jwtVerifyDetailed(token, key, opts)`. It runs the same checks and
takes the same options, and returns a dict:

| Key | Value |
|-----|-------|
| `valid` | `true` when every check passed |
| `payload` | the claims when `valid`, otherwise `null` |
| `reason` | `null` when `valid`, otherwise one of the codes below |

| `reason` | Meaning |
|----------|---------|
| `malformed` | Not three base64url segments, or the header or payload is not JSON |
| `unsupported_critical_header` | The header has a `crit` member |
| `algorithm_not_allowed` | The header's `alg` is outside the allowed list (or unsupported) |
| `key_not_found` | A JWK set has no signing key for the token's `kid`, or the JWK is malformed or not for signatures |
| `weak_key` | The RSA key is not 2048 to 8192 bits |
| `bad_signature` | The signature does not match, or the key cannot verify this algorithm |
| `expired` | The current time is at or after `exp` (plus leeway) |
| `not_yet_valid` | The current time is before `nbf` (minus leeway) |
| `invalid_claim` | `exp` or `nbf` is present but not a number |
| `invalid_issuer` | `opts.issuer` is set and `iss` is missing or different |
| `invalid_audience` | `opts.audience` is set and `aud` is missing, different or does not contain it |

```gb
import crypt;
import io;

let secret = "my-signing-secret";
let token = crypt.jwtSign({"sub": "ada", "exp": 2000}, secret);

let fresh = crypt.jwtVerifyDetailed(token, secret, {"now": 1000});
io.println(fresh["valid"]);                                      # true
io.println((fresh["payload"] as dict<string, any>)["sub"]);      # ada

let stale = crypt.jwtVerifyDetailed(token, secret, {"now": 3000});
io.println("${stale["valid"]} ${stale["reason"]}");             # false expired
io.println(stale["payload"]);                                    # null

io.println(crypt.jwtVerifyDetailed(token, "wrong-secret")["reason"]);   # bad_signature
```

The payload is withheld for every failure, including an expired token with a
genuine signature, so claims cannot be trusted by accident.
`crypt.jwtDecode` reads a token's claims without verifying it, for the rare
case such as a refresh flow that must identify an expired token's subject.

`crypt.jwtDecode(token)` decodes a JWT without verifying the signature. Use
only for debugging or for inspecting the header:

```gb
let parts = crypt.jwtDecode(token);
io.println(parts["header"]);    # {"alg": "HS256", "typ": "JWT"}
io.println(parts["payload"]);   # {"sub": "user-42", ...}
```

Never trust the payload from `jwtDecode` for access control - always use
`jwtVerify` instead.

#### Deprecated per-algorithm helpers

The earlier per-algorithm API remains as a shim. Prefer the unified surface:

| Deprecated | Replacement |
|------------|-------------|
| `crypt.jwtSignRS256(payload, priv)` | `crypt.jwtSign(payload, priv, {"alg": "RS256"})` |
| `crypt.jwtVerifyRS256(token, pub)` | `crypt.jwtVerify(token, pub, {"allowedAlgs": ["RS256"]})` |
| `crypt.jwtSignES256(payload, priv)` | `crypt.jwtSign(payload, priv, {"alg": "ES256"})` |
| `crypt.jwtVerifyES256(token, pub)` | `crypt.jwtVerify(token, pub, {"allowedAlgs": ["ES256"]})` |

### Signing and verifying raw data

`crypt.sign` and `crypt.verify` work on any string or bytes, for signatures
that are not part of a JWT: WebAuthn assertions, webhooks, signed requests and
signed files.

```gb
import crypt;
import io;

let priv = crypt.generateEcKey("P-256");
let pub = crypt.publicKey(priv);
let sig = crypt.sign("ES256", priv, "hello");

io.println(crypt.verify("ES256", pub, "hello", sig));              # true
io.println(crypt.verify("ES256", crypt.jwk(pub), "hello", sig));   # true
io.println(crypt.verify("ES256", pub, "hellO", sig));              # false
```

| Function | Returns |
|----------|---------|
| `crypt.sign(alg, privateKey, data, opts?)` | the signature as `bytes` |
| `crypt.verify(alg, key, data, signature, opts?)` | `bool` |

`alg` is case-sensitive and one of:

| `alg` | Key | Signature scheme |
|-------|-----|------------------|
| `ES256`, `ES384`, `ES512` | EC P-256, P-384, P-521 | ECDSA with SHA-256, SHA-384, SHA-512 |
| `RS256`, `RS384`, `RS512` | RSA | PKCS#1 v1.5 |
| `PS256`, `PS384`, `PS512` | RSA | PSS, with a salt as long as the hash |
| `EdDSA` | Ed25519 | Ed25519 |

`data` is a string, taken as its UTF-8 bytes, or `bytes`. Pass the data itself,
not its hash. `signature` must be `bytes`: decode hex or Base64 text first, for
example with `bytes.fromHex` or `bytes.fromBase64Url`.

`crypt.sign` takes a private key PEM as a string or bytes. `crypt.verify` takes
one of:

- a public key PEM (`BEGIN PUBLIC KEY`), as a string or bytes;
- a certificate PEM, as a string or bytes. Only its key is used. Its trust and
  expiry are not checked; use `crypt.verifyCertChain` for that;
- a JWK dict with `kty` `EC`, `RSA` or `OKP` (Ed25519). If it has an `alg`, that
  must equal the `alg` argument, and a `use` must be `sig`. `crypt.jwk` writes
  `RS256` for an RSA key unless you pass another `alg` in its options.

A JWKS document, a private key and an `oct` JWK are rejected.

#### ECDSA signature format

For the ES algorithms, `opts.ecdsaFormat` says how the signature is written:

| Value | Form | Used by |
|-------|------|---------|
| `"der"` (default) | ASN.1 DER | WebAuthn, X.509, TLS |
| `"raw"` | both numbers side by side: 64, 96 or 132 bytes | JWT, WebCrypto |

The format is never guessed: a signature in the other format does not verify.

#### False or an error

`crypt.verify` returns `false` for a signature that does not match, is
malformed, has the wrong length or is empty. It raises `ValueError` when the
call or the key is wrong, so an unusable key is never mistaken for a failed
check:

- an algorithm not in the table above, including `none` and the HS family;
- a key that cannot be read, or whose type or curve does not fit `alg`;
- an RSA key outside 2048 to 8192 bits, or whose exponent is not odd and from 3
  to 2147483647;
- an EC point that is not on its curve, or an Ed25519 key that is not a valid
  point or has a small order, which would make its signatures forgeable;
- an argument or option of the wrong type, or an unknown option.

The same key rules apply to `crypt.sign`, which raises `ValueError` for every
failure. Error messages do not contain key data.

### Key generation

#### RSA keys

`crypt.generateRsaKey(bits)` generates an RSA private key and returns it as a
PKCS#8 PEM string. The default bit size is 2048; valid range is 1024-8192,
and other sizes, or a `bits` that is not an int, raise `ValueError`:

```gb
let rsaPem  = crypt.generateRsaKey();      # 2048-bit
let rsa4096 = crypt.generateRsaKey(4096);  # 4096-bit
```

#### EC keys

`crypt.generateEcKey(curve)` generates an ECDSA private key. The default curve
is `"P-256"`; valid values are `"P-256"`, `"P-384"`, and `"P-521"`:

```gb
let ecPem = crypt.generateEcKey();         # P-256
let ec384 = crypt.generateEcKey("P-384");  # stronger curve
```

#### Ed25519 keys

`crypt.generateEd25519Key()` generates an Ed25519 private key:

```gb
let privPem = crypt.generateEd25519Key();
```

#### Extracting a public key

`crypt.publicKey(privatePem)` extracts the corresponding public key from any
supported private key type and returns it as a PKCS#8 PEM string:

```gb
let pubPem = crypt.publicKey(privPem);
io.println(pubPem);   # -----BEGIN PUBLIC KEY-----...
```

### Certificates

#### Self-signed certificates

`crypt.generateSelfSignedCert(options)` generates a self-signed X.509
certificate and returns a dict with `"cert"` and `"key"` PEM strings:

```gb
let result = crypt.generateSelfSignedCert({
    "subject": {
        "commonName":   "localhost",
        "organization": "Acme Inc",
        "country":      "GB",
    },
    "dnsNames":    ["localhost", "api.example.com"],
    "ipAddresses": ["127.0.0.1"],
    "validDays":   365,
    "keyType":     "EC-P256",   # RSA2048, RSA4096, EC-P256, EC-P384, EC-P521, Ed25519
});

io.println(result["cert"]);   # -----BEGIN CERTIFICATE-----...
io.println(result["key"]);    # -----BEGIN PRIVATE KEY-----...
```

Pass an existing `"key"` PEM to use a pre-generated key instead of generating
one:

```gb
let key  = crypt.generateEcKey("P-256");
let cert = crypt.generateSelfSignedCert({
    "subject": {"commonName": "localhost"},
    "key":     key,
});
```

#### Certificate signing requests (CSR)

`crypt.generateCsr(options)` creates a PKCS#10 CSR for submission to a CA.
The `"key"` option is required:

```gb
let key = crypt.generateEcKey("P-256");
let csr = crypt.generateCsr({
    "key": key,
    "subject": {
        "commonName":   "api.example.com",
        "organization": "Acme Inc",
        "country":      "GB",
        "state":        "London",
        "locality":     "London",
    },
    "dnsNames": ["api.example.com", "www.example.com"],
});
io.println(csr);   # -----BEGIN CERTIFICATE REQUEST-----...
```

#### Signing a CSR with a CA

`crypt.signCertificate(options)` takes a CSR, a CA certificate, and the CA's
private key, and returns the issued certificate PEM. The CSR's subject,
DNS names, IP addresses, email addresses, and URIs are copied across; the
issuer is the CA's subject.

```gb
let caKey    = crypt.generateEcKey("P-256");
let caBundle = crypt.generateSelfSignedCert({
    "subject": {"commonName": "Acme Root CA"},
    "key":     caKey,
});

let leafKey = crypt.generateEcKey("P-256");
let csr = crypt.generateCsr({
    "key":      leafKey,
    "subject":  {"commonName": "api.example.com"},
    "dnsNames": ["api.example.com"],
});
let leafPem = crypt.signCertificate({
    "csr":       csr,
    "caCert":    caBundle["cert"],
    "caKey":     caKey,
    "validDays": 90,
});
```

The certificate's serial number is random. `serialBits` (default 128) sets its
size: the serial is below 2^`serialBits`. It must be between 32 and 159: a
value outside that range raises `ValueError`. 159 bits is the largest size that
keeps every serial within the 20 bytes RFC 5280 allows.

`isCA: true` issues an intermediate CA certificate (sets `BasicConstraints
isCA=true` and adds `KeyUsageCertSign`). The default is a leaf certificate
suitable for server / client authentication.

Both `generateSelfSignedCert` and `signCertificate` make a certificate valid
from five minutes before it is issued, so a verifier whose clock is slightly
behind the issuer's still accepts it; `validDays` counts from issuance. Pass
`"notBefore": "2026-01-01T00:00:00Z"` (RFC 3339) to set the start yourself.
`validDays` must be from 1 to 36500 (about 100 years); any other value raises
`ValueError`. A `notBefore` that is not an RFC 3339 time, such as
`"yesterday"`, or one that falls after the end of the validity period raises
`ValueError`. So does a `keyType` other than `RSA2048`, `RSA4096`, `EC-P256`,
`EC-P384`, `EC-P521` and `Ed25519`.

In `generateSelfSignedCert`, `generateCsr` and `signCertificate`, an option of
the wrong type raises `ValueError` naming the function and the option: a
`key`, `keyType`, `csr`, `caCert`, `caKey` or `notBefore` that is not a
string, a `subject` that is not a dict of strings, `dnsNames` or `ipAddresses`
that are not a list of strings, an `ipAddresses` entry that is not an IP
address, a `validDays` or `serialBits` that is not an int, and an `isCA` that
is not a bool. A key the function does not read also raises `ValueError`:
`generateSelfSignedCert` takes `subject`, `dnsNames`, `ipAddresses`,
`notBefore`, `validDays`, `key` and `keyType`; `generateCsr` takes `key`,
`subject`, `dnsNames` and `ipAddresses`; `signCertificate` takes `csr`,
`caCert`, `caKey`, `notBefore`, `validDays`, `isCA`, `serialBits`, `dnsNames`
and `ipAddresses`; and a `subject` takes `commonName`, `organization`,
`country`, `state` and `locality`.

#### Parsing certificates

`crypt.parseCert(pem)` decodes an X.509 certificate PEM and returns a dict:

```gb
let info = crypt.parseCert(certPem);

io.println(info["subject"]);       # dict: commonName, organization, etc.
io.println(info["issuer"]);        # dict: same fields
io.println(info["dnsNames"]);      # list<string>
io.println(info["ipAddresses"]);   # list<string>
io.println(info["notBefore"]);     # RFC3339 string
io.println(info["notAfter"]);      # RFC3339 string
io.println(info["serialNumber"]);  # hex string
io.println(info["keyType"]);       # "RSA", "EC", or "Ed25519"
io.println(info["isCA"]);          # bool
io.println(info["publicKey"]);     # SPKI public-key PEM
io.println(info["extensions"]);    # list of {oid, critical, value (bytes)}
```

Validate a certificate's expiry:

```gb
let info = crypt.parseCert(certPem);
let expiry = datetime.parseRFC3339(info["notAfter"]);
if (expiry < datetime.nowUnix()) {
    io.println("certificate has expired");
}
```

#### Verifying a certificate chain

`crypt.verifyCertChain(options)` checks a chain's signatures up to a trusted
root and **throws** on any failure (untrusted anchor, broken signature, or
expiry), so a verified result cannot be silently ignored. Options: `leaf`
(PEM), `roots` (list of trusted-anchor PEM, required), `intermediates` (list of
PEM), `time` (RFC3339, default now), `skipExpiry` (verify as of the leaf's
issuance), and `allowCritical` (below). On success it returns the validated chain, leaf to root, as subject
dicts. There is no hostname check; these are not assumed to be TLS certificates.

```gb
let chain = crypt.verifyCertChain({
    "leaf":          leafPem,
    "intermediates": [intermediatePem],
    "roots":         [trustedRootPem],
});
io.println(chain[0]["commonName"]);   # the leaf's subject
```

A certificate can mark an extension as critical, and a chain with one that
Geblang does not process is refused with `unhandled critical extension`. If your
code checks such an extension of the leaf itself, list its OID in
`allowCritical`. TPM attestation certificates need this, as their critical
subject alternative name (`2.5.29.17`) holds a directory name:

```gb
let names = (crypt.parseCert(leafPem)["extensions"] as list<any>).filter(
    func(any e): bool { return (e as dict<string, any>)["oid"] == "2.5.29.17"; }
);
checkTpmName(names);   # your own check: throws if the name is wrong
crypt.verifyCertChain({
    "leaf":          leafPem,
    "roots":         [trustedRootPem],
    "allowCritical": ["2.5.29.17"],
});
```

It applies to the leaf only: an unknown critical extension of any other
certificate in the chain still fails. A value that is not a list of OIDs raises
`ValueError`.

#### Decoding ASN.1 and Android Key Attestation

`crypt.asn1Decode(der)` walks a DER-encoded value into a nested structure:
sequences and sets become lists, integers become ints, octet strings and bit
strings become bytes, OIDs become dotted strings, and context-tagged values
become `{tag, constructed, value}` dicts. Data nested more than 512 levels deep
raises an error. Read raw extensions from
`parseCert(...)["extensions"]` and decode the ones you need.

`crypt.parseAndroidAttestation(pem)` parses the Android Key Attestation
extension (OID `1.3.6.1.4.1.11129.2.1.17`) into `attestationVersion`,
`attestationSecurityLevel` / `keymasterSecurityLevel`
(`Software` / `TrustedEnvironment` / `StrongBox`), `attestationChallenge`,
`uniqueId`, and `keyOrigin`. Verify the certificate chain up to the Google
hardware-attestation root with `verifyCertChain` first; the parsed extension is
only trustworthy once the chain is verified.

#### Decoding PKCS#12 / PFX archives

`crypt.pkcs12Decode(pfx, password)` decodes a PFX byte string and returns
a dict carrying the private key, the leaf certificate, and any
intermediate CA certificates. The password defaults to an empty string;
common server PFX bundles use a non-empty password.

```gb
let pfx    = io.readBytes("server.pfx");
let bundle = crypt.pkcs12Decode(pfx, "changeit");

io.println(bundle["key"]);              # PKCS#8 PEM
io.println(bundle["cert"]);             # CERTIFICATE PEM (or null)
io.println(bundle["caCerts"].length);   # int - intermediates
```

Encoding to PFX is not currently supported; export from a CA tool
(`openssl pkcs12 -export ...`) and decode on the Geblang side.

### Encrypted JWT (JWE)

`crypt.jweEncrypt(payload, key, opts?)` and
`crypt.jweDecrypt(token, key)` round-trip a payload through a JWE compact
token (`header.encryptedKey.iv.ciphertext.tag`). The payload may be a
string or `bytes`; `jweDecrypt` always returns `bytes`.

Supported key wrap (`opts.alg`): `dir` and `RSA-OAEP-256`.
Supported content encryption (`opts.enc`): `A256GCM` only.

#### Direct mode (shared 32-byte key)

```gb
import crypt;
import bytes;
import io;

let cek   = bytes.fromHex(crypt.randomHex(32));   # 32-byte Content Encryption Key
let token = crypt.jweEncrypt("payload data", cek, {
    "alg": "dir",
    "enc": "A256GCM",
});
let plain = crypt.jweDecrypt(token, cek);
io.println(bytes.toString(plain));   # payload data
```

`dir` requires exactly a 32-byte CEK (AES-256 key size); any other length
is rejected on encrypt and decrypt.

#### RSA-OAEP-256 key wrap

```gb
let priv = crypt.generateRsaKey(2048);
let pub  = crypt.publicKey(priv);

let token = crypt.jweEncrypt("payload", pub, {
    "alg": "RSA-OAEP-256",
    "enc": "A256GCM",
});
let plain = crypt.jweDecrypt(token, priv);
```

The CEK is generated automatically per token and wrapped with the supplied
RSA public key. Decryption uses the matching private key.

A tampered token (modified ciphertext, IV, or tag) fails the AES-GCM
authentication check and `jweDecrypt` throws. It also throws for a token whose
header has `crit` or `zip`, as it supports neither critical extensions nor
compression.

### Symmetric encryption

For protecting data at rest (session cookies, encrypted files, sensitive
config) Geblang exposes two authenticated AEAD ciphers. Both accept a 32-byte
key, generate a random nonce automatically, and produce a dict containing the
nonce and ciphertext.

#### AES-256-GCM

```gb
import crypt;
import secrets;
import io;

let key = secrets.randomBytes(32);            # 32-byte AES-256 key
let enc = crypt.aesEncrypt(key, "secret data");

# enc is {"nonce": bytes, "ciphertext": bytes}
let plaintext = crypt.aesDecrypt(key, enc["nonce"], enc["ciphertext"]);
io.println(plaintext.toString());             # secret data
```

Both calls accept an optional associated-data argument that is
authenticated but not encrypted (good for metadata that must not be
forged):

```gb
let aad = bytes.fromString("user-42");
let enc = crypt.aesEncrypt(key, "secret", aad);
let pt  = crypt.aesDecrypt(key, enc["nonce"], enc["ciphertext"], aad);
```

If the key, nonce, ciphertext, or associated data is altered between encrypt
and decrypt, `aesDecrypt` throws `RuntimeError: authentication failed` -
authenticity is checked alongside confidentiality, so callers do not need a
separate HMAC.

The key must be exactly 32 bytes (AES-256). Derive a key from a password with
Argon2id (and a stored salt) rather than passing the password directly. For
production secrets, prefer `secrets.randomBytes(32)` and store the key in a
dedicated secrets manager.

#### XChaCha20-Poly1305

XChaCha20-Poly1305 is the alternate modern AEAD. The 24-byte nonce can be
generated randomly without collision concerns even for very high message
volumes, which is convenient for stateless services.

```gb
let key = secrets.randomBytes(32);
let enc = crypt.chacha20Encrypt(key, "secret data");
let pt  = crypt.chacha20Decrypt(key, enc["nonce"], enc["ciphertext"]);
```

Use `aesEncrypt` when interoperating with other systems (AES-GCM is the
broader standard); use `chacha20Encrypt` when you need the larger nonce or
when the target platform lacks AES hardware acceleration.

### Miscellaneous encoding helpers

`crypt.base64Encode(text)` encodes a string to standard Base64.
`crypt.base64Decode(text)` decodes it back to a string. For binary-safe
encoding use the `bytes` module instead.

```gb
let encoded = crypt.base64Encode("hello world");
io.println(encoded);                       # aGVsbG8gd29ybGQ=
io.println(crypt.base64Decode(encoded));   # hello world
```

`crypt.randomHex(n)` generates `n` cryptographically random bytes and returns
them as a hex string of length `2n`. For secure random material, prefer
`secrets.randomHex` which is the canonical API:

```gb
let nonce = crypt.randomHex(16);   # 32-char hex string
```

---

## Secrets

Import syntax only: add these imports to code that uses the listed modules.
This block by itself performs no work.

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
