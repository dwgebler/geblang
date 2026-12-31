# Bytes, Encoding, And Compression

A `string` is text; `bytes` is raw data, such as an image, a file or a network
message. This page covers working with bytes and turning them into something else.

| You want to | Use |
|---|---|
| Convert between text and bytes, hex or base64 | [`bytes`](#bytes) |
| Read or write text in another character set | [Character sets](#character-sets) |
| Escape text for a URL, HTML or another format | [`encoding`](#encoding) |
| Read or write numbers in a binary format | [`binary`](#binary) |
| Compress data | [Compression](#compression) |
| Read or write zip and tar files | [Archives](#archives) |

## Bytes

The `bytes` module needs no import, because its functions are statics of the
`bytes` type; `import bytes;` is accepted too. Functions:

- `fromString(text)`, `toString(bytes)`
- `rawString(bytes)` returns a byte-preserving string without UTF-8 validation.
  Positions in it count characters, so they differ from byte positions where the
  data holds valid UTF-8. To search binary data with `re`, use
  [`encoding.decodeText(data, "x-user-defined")`](#character-sets), which gives
  one character for each byte
- `fromList(list<int>)` - builds bytes from a list of byte values
  (0-255); rejects out-of-range values
- `fromHex(text)`, `toHex(bytes)`
- `fromBase64(text)`, `toBase64(bytes)`
- `fromBase64Url(text)`, `toBase64Url(bytes)` - unpadded URL-safe
  base64 (RFC 4648 section 5; the variant JWT/JOSE uses). The
  decoder accepts both padded and unpadded input.
- `concat(left, right)` - concatenates two `bytes` values; call repeatedly or
  use `list.reduce` to join many buffers

Bytes values also expose `b.toHex()`, `b.toBase64()`, and
`b.toBase64Url()` as methods, equivalent to the module helpers.
`b.toList()` returns the byte values as a `list<int>` (the inverse of
`bytes.fromList`); `b.get(i)` / `b[i]` reads a single byte value (out of
range, `get` returns `null` and `b[i]` throws a `ValueError`).
`bytes.toString(data)` and `data.toString()` decode valid UTF-8 and throw a
`RuntimeError` when the bytes are not valid UTF-8. `b.isUtf8()` reports
whether they would decode, so you can check first instead of catching.

`b.startsWith(prefix)`, `b.endsWith(suffix)` and `b.indexOf(needle)` search
the bytes. Like `b.contains`, each takes either a `bytes` value or one byte as
an `int`; an `int` outside 0-255 never matches. `indexOf` returns `-1` when
the needle is absent.

```gb
let png = bytes.fromHex("89504e470d0a1a0a");
io.println(png.startsWith(bytes.fromHex("89504e47")));  # true
io.println(png.indexOf(0x0d));                          # 4
```

`b.contains(x)` takes either form: an int tests for a single byte value
(`bytes.fromString("hi").contains(104)` is `true` because `0x68`, `h`,
appears), and a `bytes` value searches for that sub-sequence
(`bytes.fromString("hello").contains(bytes.fromString("ell"))` is `true`).

```gb
import bytes;
import io;

let data = bytes.fromString("hello");
io.println(bytes.toHex(data));
io.println(bytes.toString(data));
```

## Encoding

Import `encoding` for transport encodings and HTML/URL escaping. Base encoders
accept a `string` or `bytes` and return encoded text as a `string`. Decoders
take that encoded text, but their result type depends on the function:

| Decoder | Result | Use for |
|---------|--------|---------|
| `encoding.base64Decode(text)` | `string` | Base64-encoded text |
| `encoding.base64UrlDecode(text)` | `string` | URL-safe Base64-encoded text |
| `bytes.fromBase64(text)` | `bytes` | Arbitrary Base64-encoded binary data |
| `bytes.fromBase64Url(text)` | `bytes` | Arbitrary URL-safe Base64-encoded binary data |
| `encoding.base32Decode(text)` | `bytes` | Base32 data, including binary payloads |
| `encoding.base58Decode(text)` | `bytes` | Base58 data, including binary payloads |

Choose by the result you need rather than the module name. To interpret decoded
bytes as text, call `bytes.toString(data)` or `data.toString()` explicitly;
that conversion requires valid UTF-8. HTML and URL escaping functions below
take and return strings.

Base64:

- `base64Encode(value)`, `base64Decode(text)` - standard Base64. Encode accepts
  a `string` or `bytes`; decode returns a `string`.
- `base64UrlEncode(value)`, `base64UrlDecode(text)` - unpadded URL-safe Base64
  (RFC 4648 section 5; matches JWT/JOSE). Encode accepts a `string` or `bytes`;
  decode returns a `string` and accepts padded or unpadded input.

```gb
import encoding;

let token = encoding.base64UrlEncode("user:42");      # string -> string
let back  = encoding.base64UrlDecode(token);          # back == "user:42"
```

For binary payloads, decode through the `bytes` module so the result stays
binary: `bytes.fromBase64(s)` and `bytes.fromBase64Url(s)` (the inverses of
`b.toBase64()` / `b.toBase64Url()`).

Base32 and Base58 (decoders return `bytes`):

- `base32Encode(value)`, `base32Decode(text)` - RFC 4648 standard alphabet,
  accepts padded or unpadded input on decode.
- `base58Encode(value)`, `base58Decode(text)` - Bitcoin/IPFS alphabet (no `0`,
  `O`, `I`, `l`); preserves leading zero bytes by emitting leading `1`s.

`base32Encode` / `base58Encode` (like the base64 encoders) accept either a
`string` or `bytes`, so they compose with random material from
`secrets.randomBytes`:

```gb
import secrets;
import encoding;

let totpSecret = encoding.base32Encode(secrets.randomBytes(20));
let walletId   = encoding.base58Encode(secrets.randomBytes(16));
```

### Character sets

`encoding.decodeText(data, charset, opts = {})` turns bytes in a named character
set into a string, and `encoding.encodeText(text, charset, opts = {})` turns a
string into bytes. Older spreadsheet exports and text files are often in
`windows-1252`.

<!-- doctest:run -->
```gb
import encoding;
import io;

let data = encoding.encodeText("caf\u{E9}", "windows-1252");
io.println(data.toHex());
io.println(encoding.decodeText(data, "windows-1252"));
```

```text
636166e9
café
```

- The names are the ones browsers accept, in any letter case: `utf-8`,
  `utf-16le`, `utf-16be`, `windows-1252`, `shift_jis`, `gbk`, `big5`, `euc-kr`
  and others. As in browsers, `iso-8859-1` and `latin1` mean `windows-1252`. An
  unknown name raises `ValueError`.
- `opts.errors` is `"replace"` or `"strict"`. `"replace"`, the default, writes
  U+FFFD for bytes that are invalid in the character set, and `?` for characters
  it does not have. `"strict"` raises `ValueError` with the position of the first
  one, counted from 0.
- `decodeText` removes a byte order mark that belongs to the named character
  set. `encodeText` never writes one.

### Round trips

This complete example round-trips binary data through all four encodings
without converting the decoded payload to a string:

<!-- doctest:run -->
```gb
import bytes;
import encoding;
import io;

let payload = bytes.fromHex("00ff8041");
io.println(bytes.fromBase64(encoding.base64Encode(payload)).toHex());
io.println(bytes.fromBase64Url(encoding.base64UrlEncode(payload)).toHex());
io.println(encoding.base32Decode(encoding.base32Encode(payload)).toHex());
io.println(encoding.base58Decode(encoding.base58Encode(payload)).toHex());
io.println(encoding.base64Decode(encoding.base64Encode("hello")));
io.println(encoding.base64UrlDecode(encoding.base64UrlEncode("hello")));
io.println(encoding.base32Decode(encoding.base32Encode("hello")).toString());
```

```text
00ff8041
00ff8041
00ff8041
00ff8041
hello
hello
hello
```

URL and HTML escaping (all string -> string):

- `urlEncode(text)`, `urlDecode(text)` - percent-encoding for query components.
- `htmlEscape(text)`, `htmlUnescape(text)` - escape/unescape HTML entities.
  Use `htmlEscape` to make untrusted text safe to drop into HTML: it turns
  `<b>` into `&lt;b&gt;` so nothing renders as markup.
- `sanitizeHtml(html)` - when you must render untrusted *HTML* (a rich-text
  comment, say) rather than show it as text, this strips dangerous content
  against a safe allow-list (keeps common formatting tags like `<b>`, `<a>`,
  `<p>`; removes `<script>`/`<style>`, `on*` event handlers, and unsafe URL
  schemes). Escaping neutralizes all markup; sanitizing keeps a safe subset.

```gb
encoding.htmlEscape("<b>hi</b>");                       # "&lt;b&gt;hi&lt;/b&gt;"
encoding.sanitizeHtml("<b>hi</b><script>x()</script>"); # "<b>hi</b>"
```

Use this module for transport encodings and escaping, not password hashing or
cryptographic operations.

## Binary

Import `binary` for Python `struct`-style packing of typed values
into a byte buffer:

- `binary.pack(format, ...values)` returns `bytes`.
- `binary.unpack(format, data)` returns a `list<int|float|bytes>`:
  integer codes give `int`, `f`/`d` give `float`, `Ns` gives `bytes`.
- `binary.unpackNamed(spec, data)` returns a `dict<string, int|float|bytes>`;
  `spec` is a `list` of `{"name": string, "type": string}` dicts.
- `binary.size(format)` returns the number of bytes the format
  consumes, useful for buffer sizing.

The first character of the format may set endianness: `>` big,
`<` little, `!` network (= big), `=` host native. The default
is big-endian. Per-field codes:

| Code | Type             | Bytes |
|------|------------------|-------|
| `b`  | int8 (signed)    | 1     |
| `B`  | uint8            | 1     |
| `h`  | int16            | 2     |
| `H`  | uint16           | 2     |
| `i`  | int32            | 4     |
| `I`  | uint32           | 4     |
| `q`  | int64            | 8     |
| `Q`  | uint64           | 8     |
| `f`  | float32          | 4     |
| `d`  | float64          | 8     |
| `Ns` | N-byte string    | N     |
| `Nx` | N pad bytes      | N     |

A leading digit before a non-`s`/`x` code repeats it (`4I` is
shorthand for `IIII`); each repeat takes its own positional
argument.

```gb
import binary;
import bytes;
import io;

let header = binary.pack(">IHB", 0xDEADBEEF, 1024, 7);
io.println(bytes.toHex(header));        /* deadbeef040007 */

let parts = binary.unpack(">IHB", header);
io.println(parts);                      /* [3735928559, 1024, 7] */

let labelled = binary.unpackNamed(
    [
        {"name": "magic", "type": ">I"},
        {"name": "size", "type": "H"},
        {"name": "version", "type": "B"},
    ],
    header
);
io.println(labelled["magic"]);          /* 3735928559 */
```

Unsigned 64-bit values whose high bit is set are returned as a
big-int (`Int`) on unpack so the value round-trips losslessly;
pack accepts either `int` form.

## Compression

Import `compress`:

- `gzip(value)`
- `gunzip(bytes, maxBytes = 268435456)`
- `deflate(bytes, opts = {})`, `inflate(bytes, opts = {})` and
  `inflatePartial(bytes, opts = {})` for zlib and raw deflate data

`gunzip` raises `IOError` when the decompressed output would exceed
`maxBytes` (256 MiB by default), so a small, highly compressed input cannot
exhaust memory. Pass a larger limit for big trusted payloads, or `0` for no
limit.

```gb
import bytes;
import compress;
import io;

let packed = compress.gzip(bytes.fromString("payload"));
io.println(bytes.toString(compress.gunzip(packed)));
```

### zlib and raw deflate

PDF, PNG, git and HTTP's `Content-Encoding: deflate` use zlib data (RFC 1950),
which is raw deflate data (RFC 1951) with a header and a checksum:

```gb
import compress;
import io;

let packed = compress.deflate(bytes.fromString("hello hello hello"), {"level": 9});
io.println(compress.inflate(packed).toString());    # hello hello hello

let cut = compress.inflatePartial(packed.slice(0, packed.length() - 4));
io.println((cut["data"] as bytes).toString());      # hello hello hello
io.println(cut["complete"]);                        # false
io.println(cut["error"]);                           # unexpected EOF
```

| Option | For | Meaning |
|--------|-----|---------|
| `format` | all three | `"zlib"` (default) or `"raw"`, without header and checksum |
| `level` | `deflate` | 0 (store) to 9 (smallest) |
| `maxBytes` | `inflate`, `inflatePartial` | the largest output, 256 MiB by default; `0` for no limit |

`inflate` raises `IOError` for cut-off data and `RuntimeError` for a wrong header,
bad data or a wrong checksum. It ignores bytes after the end of the compressed
data; `gunzip` raises for them.

`inflatePartial` returns what a damaged file still holds:

| Key | Meaning |
|-----|---------|
| `data` | the bytes unpacked before the problem; may be empty |
| `complete` | `true` if the data ended properly and its checksum was right |
| `error` | what was wrong, or `null` |
| `consumed` | how many bytes of the input were used; exact when `complete` is `true`, so it is also where a following stream starts |

Output over `maxBytes` raises `IOError` in both. A wrong option raises
`ValueError`.

## Archives

Import `archive` for zip and tar archive reading and writing.
The original eager functions remain available for small archives. Use the
file-backed API below when archive entries may be large or when extracting
untrusted archives.

- `archive.zipRead(bytes, maxBytes = 268435456)` and `archive.zipWrite(entries)`.
- `archive.tarRead(bytes)` and `archive.tarWrite(entries)`.
- `archive.tarGzRead(bytes, maxBytes = 268435456)` and `archive.tarGzWrite(entries)`
  for the common `.tar.gz` / `.tgz` shape.

`zipRead` and `tarGzRead` raise `IOError` when the entries' total
decompressed size would exceed `maxBytes` (256 MiB by default; `0` for no
limit). `tarRead` needs no limit because an uncompressed tar is never larger
than its input.

Each reader returns a `list<dict<string, any>>` whose dicts
carry `name` (string), `data` (bytes), `isDir` (bool), `size`
(int) and `safeName` (bool). Each writer accepts the same shape
(without `safeName`); the `data` field may be a `string` or
`bytes`. Tar writers sort entries by name so output is
deterministic.

`name` is exactly what the archive stores, so a hostile archive can name an
entry `../../etc/passwd` or `/tmp/x`. `safeName` is `false` for any name that
`archive.extract` would reject: absolute paths, drive letters, backslashes,
`..` segments, empty or non-canonical names. On every platform it also rejects
names that Windows would alias or misread: a path component ending in `.` or a
space (`.. `, `...`, `dir.`), a component containing `:`, and the device
names `CON`, `PRN`, `AUX`, `NUL`, `COM1`-`COM9` and `LPT1`-`LPT9` in any
case, with or without an extension (`con.txt`). Check it before using `name`
to build a filesystem path:

```gb
for (dict<string, any> e in archive.zipRead(raw)) {
    if (!(e["safeName"] as bool)) {
        continue;
    }
    io.writeBytes(outDir + "/" + (e["name"] as string), e["data"] as bytes);
}
```

Writing entries yourself still follows symlinks already present under the
destination; prefer `archive.extract` (below), which also refuses those.

```gb
import archive;
import bytes;
import io;

let raw = archive.zipWrite([
    {"name": "hello.txt", "data": "hello world"},
    {"name": "nested/inside.txt", "data": "nested"},
]);

let entries = archive.zipRead(raw);
for (e in entries) {
    io.println(e["name"] as string);
    io.println(bytes.toString(e["data"] as bytes));
}

let tgz = archive.tarGzWrite([{"name": "config.toml", "data": "key = \"value\""}]);
let configEntries = archive.tarGzRead(tgz);
```

### Streaming archives

`archive.open(path, format = "auto")` opens a zip, tar, or tar.gz file. The
`ArchiveReader.next()` cursor returns an `ArchiveEntry` or `null` at EOF. An
entry has `name`, `size`, `isDir` and `safeName` fields (`safeName` as
above) and `readBytes(n)` and `close()` methods. Only one entry is active: `next()` closes the previous one, including
any unread data. Close the reader when finished. Zip input must be a seekable
file. Tar and tar.gz advance sequentially. Auto detection reads the file
header.

`archive.create(path, format)` creates a streaming writer.
`addFile(name, source)` accepts bytes, a file path, or a binary stream with `__readBytes(n)`
or `readBytes(n)`. Streams are spooled to a temporary file so tar can record
the entry size without retaining the entire input in memory. `addDir(name)`
adds a directory. Call `close()` to finalize the archive; repeated close is
safe. Entry names must be relative forward-slash paths that pass the
`safeName` rules above.

```gb
import archive;
import bytes;
import io;

let writer = archive.create("backup.tar.gz", "tar.gz");
writer.addDir("data");
writer.addFile("data/settings.bin", bytes.fromHex("00ff"));
writer.close();

let reader = archive.open("backup.tar.gz");
while (true) {
    let entry = reader.next();
    if (entry == null) {
        break;
    }
    io.println(entry.name);
    entry.close();
}
reader.close();
```

`archive.extract(path, destination, opts = {})` returns the extracted relative
paths. Options are `maxEntries` (default 10000), `maxEntryBytes` (64 MiB),
`maxTotalBytes` (512 MiB), `overwrite` (default false), and `filter` (a
callable receiving `{"name", "size", "isDir"}` metadata). Limits are positive.
The extractor rejects absolute and traversal names, symlink and hardlink
entries, and paths through existing symbolic links or Windows junctions. It checks actual decompressed
bytes. New files use owner-only permissions and newly created directories use
owner-only traversal permissions; archive modes and timestamps are ignored. If an entry
fails, its partial file is removed. Earlier completed entries remain.

Reader errors (corrupt or non-archive bytes) and writer errors
(missing `name` / `data` field) throw catchable runtime
exceptions, so callers can wrap untrusted input in `try` / `catch`.
