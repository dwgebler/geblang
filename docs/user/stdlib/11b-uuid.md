# UUIDs

<!-- docsite:split-from 11-math-datetime.md -->

A UUID is an identifier that any program can make without asking a central
service, and that will not collide with another. If you are not sure which kind
you need, use `uuid.v7()` for database keys, because its values sort by creation
time, and `uuid.v4()` for anything else.
[Choosing a UUID version](#choosing-a-uuid-version) compares them all.

## UUID

```gb
import uuid;
```

The `uuid` module generates and validates UUIDs (Universally Unique
Identifiers). All functions return standard lowercase hyphenated strings
(`xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx`).

### Generating random UUIDs

`uuid.v4()` - random UUID, no inherent ordering:

```gb
let id = uuid.v4();
io.println(id);   # e.g. f47ac10b-58cc-4372-a567-0e02b2c3d479
```

`uuid.v7()` - random UUID with a millisecond-precision timestamp prefix. Use
this when you want UUIDs that sort chronologically:

```gb
let id = uuid.v7();
io.println(id);   # e.g. 018f9ca2-3c40-7b4d-9e1a-5bfce2a58841
```

`uuid.v1()` - time-based UUID using the current time and MAC address (or a
random node identifier). Less portable than v7 for new designs:

```gb
let id = uuid.v1();
```

### Namespace UUIDs (v3 and v5)

`uuid.v3(namespace, name)` produces a deterministic UUID using MD5 hashing.
`uuid.v5(namespace, name)` uses SHA-1. Both accept a namespace UUID string and
a name string:

```gb
let ns  = uuid.namespaceDNS();
let id3 = uuid.v3(ns, "example.com");
let id5 = uuid.v5(ns, "example.com");

io.println(id3);   # 9073926b-929f-31c2-abc9-fad77ae3e8eb  (always the same)
io.println(id5);   # cfbff0d1-9375-5685-968c-48ce8b15ae17  (always the same)
```

The same namespace and name always produce the same UUID. Use v5 in new
code - SHA-1 produces better distribution than MD5.

**Predefined namespaces:**

```gb
uuid.namespaceDNS();    # 6ba7b810-9dad-11d1-80b4-00c04fd430c8
uuid.namespaceURL();    # 6ba7b811-9dad-11d1-80b4-00c04fd430c8
uuid.namespaceOID();    # 6ba7b812-9dad-11d1-80b4-00c04fd430c8
uuid.namespaceX500();   # 6ba7b814-9dad-11d1-80b4-00c04fd430c8
```

Custom namespaces can be any UUID string:

```gb
let myNs  = uuid.v4();   # generate once and persist it
let docId = uuid.v5(myNs, "invoice-2025-001");
```

### Parsing and validation

`uuid.parse(s)` normalises a UUID string (lowercase, hyphenated). Throws if
the input is not a valid UUID:

```gb
let id = uuid.parse("F47AC10B-58CC-4372-A567-0E02B2C3D479");
io.println(id);   # f47ac10b-58cc-4372-a567-0e02b2c3d479
```

`uuid.isValid(s)` returns `true` if the string is a valid UUID:

```gb
io.println(uuid.isValid("f47ac10b-58cc-4372-a567-0e02b2c3d479"));   # true
io.println(uuid.isValid("not-a-uuid"));                              # false
```

`uuid.nil()` returns the nil UUID (all zeros):

```gb
io.println(uuid.nil());   # 00000000-0000-0000-0000-000000000000
```

### Binary conversion

`uuid.toBytes(s)` converts a UUID string to a 16-byte `bytes` value.
`uuid.fromBytes(b)` does the reverse:

```gb
let id   = uuid.v4();
let raw  = uuid.toBytes(id);      # 16-byte bytes value
let back = uuid.fromBytes(raw);   # round-trips to the same string
io.println(id == back);   # true
```

This is useful when storing UUIDs as binary in databases or passing them as
binary extension payloads.

### ULID

`uuid.ulid()` generates a ULID (Universally Unique Lexicographically Sortable
Identifier). A ULID encodes a 48-bit millisecond timestamp and 80 bits of
randomness as a 26-character Crockford base32 string:

```gb
let id = uuid.ulid();
io.println(id);   # e.g. 01ARZ3NDEKTSV4RRFFQ69G5FAV
```

ULIDs sort correctly as plain strings, are case-insensitive, and carry no
dashes. Two ULIDs generated in the same millisecond have the same timestamp
prefix but differ in the random suffix.

### Choosing a UUID version

| Version | Use when |
|---|---|
| `v4` | You need a random ID with no ordering or determinism requirements |
| `v7` | You need random IDs that sort chronologically (primary keys, event streams) |
| `v5` | You need the same ID every time for the same input (content addressing, idempotent inserts) |
| `v3` | Legacy systems that require MD5-based namespace UUIDs |
| `v1` | Interoperability with systems that require time-and-MAC UUIDs |
| `ulid` | You want sortable, URL-safe, human-readable IDs without dashes |
