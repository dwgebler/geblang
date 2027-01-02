# Data formats

Geblang reads and writes the common data formats without extra packages. For most
of them the pattern is the same: `parse` turns text into dicts and lists,
`stringify` does the opposite, and `parseAs` fills a class of yours and checks the
values on the way.

| You want to | Use |
|---|---|
| Read or write JSON | [JSON](#json) |
| Handle one JSON record per line | [JSON Lines](#json-lines) |
| Read a configuration file | [YAML](#yaml) or [TOML](#toml) |
| Read or write a spreadsheet export | [CSV](#csv) |
| Exchange XML | [XML](#xml) |
| Read a web page | [HTML](#html-1280) |
| Send compact binary data | [MessagePack](#messagepack-160) |
| Turn parsed data into objects of your class | [Class instances](#class-instances-stringify-and-parseas) |
| Process a file too large for memory | [Streaming readers](#streaming-readers) |
| Check that data has the right shape | [Schema validation](#schema-validation) |
| Handle malformed input | [Parse errors](#parse-errors) |

## Parse errors

When `parse` or `parseAs` in `json`, `yaml`, `toml` or `xml`, `csv.parse` or
`csv.parseDict`, `dataframe.fromJson`, or a request's or response's `json()`
method meets malformed input, it throws a `ParseError` (1.51.0). `ParseError`
extends `RuntimeError`, so an existing `catch (RuntimeError e)` still catches
it. The `reader` and `stream` functions report malformed input as error events
instead of throwing. The error carries
`e.line`, `e.column` and `e.offset`, the same position `tryParse` reports; a
value the format does not report is `0` (`-1` for `offset`).

```gb
import io;
import json;

try {
    json.parse('{"name": ');
} catch (ParseError e) {
    io.println("bad JSON at line ${e.line}, column ${e.column}: ${e.message}");
}
```

## JSON

Import `json`:

- `parse(text, opts = {})` - parse JSON string into Geblang value
- `parseAs(text, ClassRef, opts = {})` - parse and reconstruct a class instance
  (calls static `__deserialize(dict)` when defined, else the
  constructor matched on parameter names)
- `tryParse(text, opts = {})` - parse without throwing; returns a result dict
  `{"ok": bool, "value": any, "error": ?dict}` (on failure `ok` is
  `false`, `value` is `null`, and `error` is a dict with `message`, `line`,
  `column` and `offset`; on success `error` is `null`)
- `stringify(value, opts = {})` - serialize to JSON string (accepts dicts,
  lists, scalars, and user-defined class instances; classes can override with
  `__serialize()`). `opts.indent` pretty-prints and `opts.sortKeys` sorts
  dict keys; any other option key is an error (1.49.0). See
  [Key order and formatting](#key-order-and-formatting)
- `write(value, stream)` - write JSON to an open writable stream, returning the byte count
- `validate(text, opts = {})` - returns `bool` (`true` when valid)
- `validateDetailed(text, opts = {})` - returns `{"valid": bool, "error": ?dict}`;
  `error` is `null` when valid, otherwise the same `message`, `line`, `column`
  and `offset` dict that `tryParse` reports
- `reader(source)` - streaming reader (see below)
- `stream(source, handler)` - dispatch events to a handler object and return
  the event count (see [Push streaming](#push-streaming))

```gb
import json;
import io;

let data = json.parse('{"name":"Ada","roles":["admin"]}');
io.println(data["name"]);                    # Ada
io.println(json.stringify({"ok": true}));    # {"ok":true}

let result = json.tryParse("not json");
if (!(result["ok"] as bool)) {
    io.println("invalid JSON: ${result["error"]["message"]}");
} else {
    io.println("parsed: ${result["value"]}");
}
```

`tryParse` never throws: it always returns a result dict. Check
`result["ok"]` before reading `result["value"]`. A `== null` guard
would never fire (the dict itself is never `null`), so failures would
pass silently.

Whole-value JSON parsing, validation and encoding are limited to 512 nesting
levels. A `json.reader` stream allows 10000 levels and ends with an `error`
event beyond that. Cyclic values and dictionary
keys other than strings raise a catchable error when serialized; a shared child
used in two sibling positions is valid. A failed encode does not affect later
calls. Decimal output is rounded to at most ten fractional places. When exact
decimal wire precision matters, serialize a decimal as a string explicitly.

### Typing parsed values

`json.parse` returns a plain `dict` or `list` with no element types attached,
and `typeof` reports only `dict` or `list`. To give the result a generic type,
assign it to a typed declaration, parameter or declared return type: the value
is checked and keeps that type, so `reflect.typeBindings` reports it and later
writes are checked. A cast such as `as dict<string, int>` checks every entry
and throws `TypeError` on a mismatch. An untyped result has empty type bindings
but still passes `instanceof dict<string, any>`. See
[Generic type parameters and built-in collections](../03a-generics.md#generic-type-parameters-and-built-in-collections).
To build class instances, use
[`parseAs`](#class-instances-stringify-and-parseas).

<!-- doctest:run -->
```gb
import io;
import json;
import reflect;

dict<string, any> config = json.parse('{"debug": true, "retries": 3}');
io.println(reflect.typeBindings(config));

let counts = json.parse('{"x": 1, "y": 2}') as dict<string, int>;
try {
    counts["z"] = "three";
} catch (TypeError e) {
    io.println("rejected write");
}

try {
    json.parse('{"x": "one"}') as dict<string, int>;
} catch (TypeError e) {
    io.println(e.message);
}
```

```text
{"K": "string", "V": "any"}
rejected write
cannot cast dict to dict<string, int>: ["x"] is string, not int
```

### Duplicate keys

An object that repeats a key is rejected by `parse`, `parseAs`, `tryParse`,
`validate` and `validateDetailed` (1.49.0). The error names the key, and the
`line`, `column` and `offset` reported by `tryParse` and `validateDetailed`
point at the repeated key. Each object is checked on its own, so the same key
in two different objects is fine.

Pass `{"allowDuplicateKeys": true}` as the options dict to accept repeated
keys; the last value wins. `{"maxValues": n}` makes a document holding more
than `n` values (every array, object, string, number, boolean and null counts)
a parse error. For `parse`, `tryParse`, `validate` and `validateDetailed` the
options dict accepts only `allowDuplicateKeys` (a `bool`) and `maxValues` (a
positive `int`); any other key or a wrongly typed value is an error. `parseAs`
also accepts `allowMissingFields` (see
[Class instances](#class-instances-stringify-and-parseas)).
The same rule applies wherever the runtime parses JSON text for you, such as
an HTTP request or response `json()` body, and to `dataframe.fromJson`.

Numbers follow RFC 8259 strictly (1.49.0): a leading zero (`01`, `-01`), a
bare `-`, and a missing fraction or exponent digit (`1.`, `1e`) are parse
errors, and `validate` agrees with `parse`. A number with an exponent outside
-10000..10000 or more than 10000 digits is a parse error (an `error` event in
`json.reader`). Exponents between -50 and 50 are unlimited, but the larger
exponents in one document may total at most 100000 (ten values of `1e9999`,
for example); past that the document is a parse error. The same budget applies
to each `json.reader` stream and to each `xml.parseAs` document. In
`json.parseAs`, `yaml.parseAs` and `toml.parseAs`, a quoted string such as
`"1e9999"` that is converted into a `decimal` counts toward the same document
budget as the numbers; text kept in a `string` field is not counted.

<!-- doctest:run -->
```gb
import io;
import json;

let text = "{\"a\": 1, \"a\": 2}";
io.println(json.validate(text));
io.println(json.tryParse(text)["error"]["message"]);
io.println(json.parse(text, {"allowDuplicateKeys": true}));
```

```text
false
duplicate object key "a"
{"a": 2}
```

### Writing to a borrowed stream

`json.write(value, stream)` matches `json.stringify` formatting, including its
decimal rounding and class serialization hooks. It writes incrementally and does
not build the whole document string.

```gb
import json;
import streams;

let output = streams.open("report.json", "w");
try {
    let written = json.write({"ok": true, "amount": 1.25}, output);
} finally {
    output.close();
}
```

The destination remains borrowed: the helper never calls its flush or close
methods. It supports raw IO handles and the `__writeBytes(bytes)` or
`__write(string)` protocol, preferring bytes. Writers return a byte count; short
writes are retried, while zero progress and invalid counts raise errors. A path
string is not a stream. Encoding or IO errors may leave partial output; callers
that need atomic publication should write to a temporary file first.

## JSON Lines

Import `jsonl` for one complete JSON value per physical line. This format is
also called NDJSON. Unlike `json.reader`, it reads records rather than JSON
syntax events. Newline-delimited records work well for logs and exports.

| Function | Returns | Description |
|----------|---------|-------------|
| `reader(source, opts = {})` | `Reader` | Lazily reads records from text, bytes, or a readable stream. |
| `readAll(source, opts = {})` | `list<any>` | Reads every record into memory. |
| `writer(sink)` | `Writer` | Writes compact JSON records to a writable stream. |
| `stringify(values)` | `string` | Converts an iterable to newline-terminated JSON Lines text. |

`Reader.hasNext()` must be checked before `next()`: JSON `null` is a valid
record, so `null` cannot signal end of input. `next()` raises `ValueError` at
EOF. A `Reader` buffers at most one line beyond its current input chunk. The
default `maxLineBytes` is 1 MiB; set a positive limit in `opts` if needed.
Empty lines raise `ParseError` unless `skipBlank` is true. Errors include the
1-based physical line number. LF and CRLF are accepted, including a final
record without a newline. Invalid UTF-8 is rejected.

```gb
import jsonl;
import streams;
import io;

let source = streams.open("events.jsonl", "r");
defer source.close();
let records = jsonl.reader(source);
defer records.close();
while (records.hasNext()) {
    let event = records.next();
    io.println(event);
}
```

Pass text content directly for small inputs: `jsonl.readAll("1\nnull\n")`.
To read a path, open it explicitly with `streams.open(path)`; string arguments
are interpreted as content. The writer retries partial sink writes and emits
one `\n` after each value. `Reader.close()` and `Writer.close()` do not close
caller-provided streams. `Writer.close()` flushes its sink. The caller owns and
closes that sink.

For converting a CSV reader one row at a time:

```gb
import csv;
import jsonl;
import streams;

let input = streams.open("events.csv", "r");
let output = streams.open("events.jsonl", "w");
defer input.close();
defer output.close();
let rows = csv.reader(input);
let records = jsonl.writer(output);
defer rows.close();
defer records.close();
while (rows.hasNext()) {
    records.write(rows.next());
}
```

### Key order and formatting

`json.stringify`, `yaml.stringify` and `toml.stringify` write a dict's keys
in its insertion order, the same order the dict prints and iterates in, at
every level of nesting. Pass `{"sortKeys": true}` to sort them instead, for
output that does not depend on how a dict was built (stable diffs, hashes,
caches). A class instance writes its public fields sorted by name.

As with JSON, `yaml.stringify`, `toml.stringify`, `xml.stringify` and
`msgpack.encode` throw a catchable error on a cyclic value (including a
`__serialize` hook that returns its own instance) and on a value nested more
than 512 levels deep; a child shared by two siblings is written twice.

`json.stringify(value, {"indent": 2})` pretty-prints with that many spaces
per level (0 to 16); a string value such as `"\t"` is used as the indent
itself. Without `indent` the output is compact:

<!-- doctest:run -->
```gb
import json;
import io;

let user = {"name": "Ada", "roles": ["admin", "dev"], "active": true};
io.println(json.stringify(user));
io.println(json.stringify(user, {"sortKeys": true}));
io.println(json.stringify(user, {"indent": 2}));
```

```text
{"name":"Ada","roles":["admin","dev"],"active":true}
{"active":true,"name":"Ada","roles":["admin","dev"]}
{
  "name": "Ada",
  "roles": [
    "admin",
    "dev"
  ],
  "active": true
}
```

YAML output is always block style, and TOML writes a table's plain keys
before its sub-tables, as the format requires; within those rules both keep
insertion order.

### Parsed numbers

Parsed without a target class, numbers become:

| Format | Whole number | Any other number |
|--------|--------------|------------------|
| JSON | `int` (any size) | `decimal` (`1.5`, and `1e3` as `1000.0`) |
| YAML | `int` (any size) | `float` |
| TOML | `int` | `float` |

A whole number of more than 10000 digits is a `ParseError` in JSON and YAML.
`json.stringify` and `json.write` write an `int` of any size as a JSON number
with all its digits; before 1.54.0 one beyond 64 bits was written as a string.
Readers that hold numbers as 64-bit floats, JavaScript among them, lose digits
beyond 2^53, so send such a value as a string if the consumer needs all of
them. An `int` computed to more than 10000 digits is written in full, but
`parse` will not read it back. A `decimal` is written with at most ten digits
after the point, as it prints; convert it to text with `format(scale)` when
more are needed.

JSON never produces a `float`, so arithmetic on parsed JSON numbers is exact
decimal arithmetic. Use `parseAs` with a typed field, or a cast, when a
specific type is needed.

These format-specific defaults are intentional. Casting an already parsed
YAML/TOML float to `decimal` cannot recover decimal digits lost to floating-point
rounding. For exact decimal input, store the value as text and convert that
text explicitly, or use JSON's decimal parsing. `yaml.stringify` and
`toml.stringify` already write decimals as text, and `parseAs` converts that
text back for a `decimal` field (see
[Class instances](#class-instances-stringify-and-parseas)).

<!-- doctest:run -->
```gb
import io;
import json;
import toml;
import yaml;

io.println(typeof(json.parse("0.1")));
io.println(typeof(yaml.parse("value: 0.1")["value"]));
io.println(typeof(toml.parse("value = 0.1")["value"]));
io.println("0.1" as decimal);
io.println(json.stringify(yaml.parse("id: 12345678901234567890123")));
```

```text
decimal
float
float
0.1
{"id":12345678901234567890123}
```

## YAML

Import `yaml`:

- `parse(text, opts = {})`, `parseAs(text, ClassRef, opts = {})`,
  `tryParse(text, opts = {})` (returns a `{"ok", "value", "error"}` result
  dict; see JSON above), `stringify(value, opts = {})` (`opts.sortKeys`; see
  [Key order and formatting](#key-order-and-formatting))
- `validate(text, opts = {})` - returns `bool`; `validateDetailed(text, opts
  = {})` - returns `{"valid": bool, "error": ?dict}` as for JSON
- `reader(source, opts = {})`, `stream(source, handler, opts = {})`

A key repeated within one mapping is a `ParseError` naming the key and its
line (`yaml: line 3: duplicate mapping key "a"`); `reader` ends with an `error`
event instead. Keys are compared as text, so `1` and `'1'` are the same key.
An alias used as a key (`*name : value`) is the text of the scalar it stands
for. A mapping or sequence used as a key (`? [a, b]`), directly or through an
alias, is a `ParseError` with its line (1.54.0).
The same key in different mappings is fine. Pass `{"allowDuplicateKeys":
true}` as the options dict to accept repeated keys; the last value wins. The
options dict accepts only `allowDuplicateKeys` (a `bool`); any other key or a
wrongly typed value is an error. `config` files and `config.parse` always
reject repeated keys.

A `<<` merge key merges a mapping, or a sequence of mappings, usually given
through aliases, into the mapping that holds it. An alias to a sequence of
mappings merges like the sequence written inline. A key the mapping writes
itself always wins over a merged one, before or after the `<<`; in a sequence,
an earlier mapping wins over a later one. A merged key that the mapping also
writes is not a duplicate. Merged keys take the position of the `<<` key, and
`reader` emits them there. A merge value that is not a mapping or a sequence
of mappings, a second `<<` in one mapping, or a mapping that merges itself
(directly or through another anchor) is a `ParseError`; a quoted
`"<<"` is an ordinary key, and `stringify` writes a `<<` dict key quoted.

<!-- doctest:run -->
```gb
import io;
import yaml;

let doc = yaml.parse("base: &base {host: db, port: 5432}\ndev:\n  <<: *base\n  host: localhost\n");
io.println(doc["dev"]);
io.println(yaml.parse("a: 1\na: 2\n", {"allowDuplicateKeys": true}));
```

```text
{"port": 5432, "host": "localhost"}
{"a": 2}
```

An unquoted date or timestamp (`2026-01-01`, `2026-01-01T10:00:00Z`) is read
as the text written (1.54.0). `parseAs` converts it for a `datetime.Instant`
field: RFC 3339, `2026-01-01 10:00:00` and `2026-01-01` are accepted, and a
form without a zone is UTC. A decimal whole number of any size is an exact
`int`; `_` between digits is ignored. Hexadecimal, octal and binary integers
must fit 64 bits; longer ones are read as text. `reader` and `stream` read
scalars exactly as `parse` does. `stringify` writes an `int` of any size as a
plain number and quotes text that would otherwise read back as a number or a
date.

<!-- doctest:run -->
```gb
import io;
import yaml;
import datetime;

class Release {
    datetime.Instant date;
}

io.println(yaml.parse("date: 2026-01-01"));
io.println(yaml.parseAs("date: 2026-01-01", Release).date);
io.println(yaml.stringify({"date": "2026-01-01", "build": 12345678901234567890123}));
```

```text
{"date": "2026-01-01"}
2026-01-01T00:00:00Z
date: "2026-01-01"
build: 12345678901234567890123
```

Anchors and aliases are expanded into copies. One document may produce at most
100,000 values through aliases, merge keys included, and at most 8 MiB of
mapping-key text and digits of integers longer than 18 digits, and at most 64 MiB
of other text; beyond that
`parse` throws and `reader` ends with an `error` event, so a small document
cannot exhaust memory. `parseAs` also limits the text aliases repeat into
`decimal` and `datetime.Instant` fields.

Nesting deeper than 10000 levels is a `ParseError` (an `error` event in
`reader`). Tags never construct objects: a tagged value such as
`!!python/object:os.system ls` or `!custom {x: 1}` is read as the plain
string, mapping or sequence it holds.

```gb
import yaml;
import io;

let cfg = yaml.parse("server:\n  port: 8080\n");
io.println(cfg["server"]["port"] as string);   # 8080
```

## TOML

Import `toml`:

- `parse(text)`, `parseAs(text, ClassRef)`, `tryParse(text)` (returns a
  `{"ok", "value", "error"}` result dict; see JSON above),
  `stringify(value, opts = {})` (`opts.sortKeys`; see
  [Key order and formatting](#key-order-and-formatting))
- `validate(text)` - returns `bool`; `validateDetailed(text)` - returns
  `{"valid": bool, "error": ?dict}` as for JSON

TOML is typically configuration-sized and does not expose a streaming reader.
A value deeper than 128 levels is a `ParseError`. Each key part (of a dotted
key, a table header or an inline table) and each array around the value counts
as one level: a 128-part dotted key parses and a 129-part one does not, and
`a = ` followed by 127 nested arrays parses and 128 do not. A document may
also hold only so many deep keys and table headers: each one deeper than 8
levels counts the square of the levels beyond 8, and a total over 4,000,000
is a `ParseError` (1.54.0). That allows 250,000 keys at 12 levels or 27,000 at
20.

`toml.parse` and `toml.parseAs` build dicts in document order (1.49.0): keys
keep the order they appear in, a table created implicitly by a dotted key or a
`[a.b]` header takes the position of its first key, and the tables of an array
of tables (`[[name]]`) use the order their keys first appear. Parsing the same
text always gives the same order. A list of dicts or of class instances,
which `toml.stringify` writes as an array of tables, parses back as a list of
dicts, or of instances with `parseAs`.

```gb
import toml;
import io;

let cfg = toml.parse("[database]\nurl = \"postgres://localhost/app\"\n");
io.println(cfg["database"]["url"]);
```

## XML

Import `xml`:

- `parse(text, opts = {})`, `parseAs(text, ClassRef)`, `tryParse(text, opts = {})`
  (returns a `{"ok", "value", "error"}` result dict; see JSON above),
  `stringify(value)`
- `validate(text)` - returns `bool`; `validateDetailed(text)` - returns
  `{"valid": bool, "error": ?dict}` as for JSON
- `reader(source)`, `stream(source, handler)`

`parse` returns an element dict (`name`, `attributes`, `children`, `text`),
and `stringify` accepts one back. `parse`, `tryParse`, `parseAs` and `validate`
reject nesting deeper than 512 levels and documents with more than
`opts.maxNodes` elements (default 1000000) with `ParseError`; `reader` and
`stream` have no such limits.

The parser never expands entities declared in a document type definition and
never fetches external ones: a reference to a declared entity, such as `&x;`
after `<!ENTITY x "...">`, is a `ParseError` (`invalid character entity
&x;`). The five predefined entities (`&lt;`, `&gt;`, `&amp;`, `&apos;`,
`&quot;`) and character references such as `&#65;` are decoded, and a
document type declaration that is not referenced is ignored.

### Classes and XML (1.41.3)

`xml.parseAs(text, ClassRef)` fills a class from an element:

- A child element or an attribute with a field's name fills that field; when
  both exist, the child element wins. Unknown elements are ignored, and the
  root element's name does not matter.
- Text converts to the field's declared type: `int`, `decimal`, `float`,
  `bool` (`true`/`false`/`1`/`0`) or `string`. Text that does not fit throws
  `TypeError` naming the field. An empty element fills a nullable non-string
  field with `null`.
- A child element fills a class-typed field, recursively. Repeated child
  elements fill a `list<T>`, `set<T>` or `T[]` field, in document order, so a
  single element still fills a one-item list.
- A `dict<string, V>` field takes one entry per child element of its element,
  keyed by the child's name in document order; each value converts to `V`,
  and a repeated child name fills a list-typed `V`. An empty element is an
  empty dict. An `any` or untyped `dict` value with child elements reads as a
  dict, and repeated elements as a list.
- A field with a union type is filled by the element's shape. Child elements make a dict,
  class or list, and plain text makes a scalar or an enum.
- Inherited fields are filled like the class's own.
- Elements are matched to fields, so each constructor parameter needs a field of the same
  name.

`xml.stringify(instance)` writes the reverse shape: `<ClassName>` with one
child element per public field, sorted by name, repeating the element for
list items and omitting `null` fields. A dict is written as an element with
one child per entry. An empty list writes no element, so the field keeps its
default on the way back. A class with `__serialize()` writes the returned
value instead.

```gb
import io;
import xml;

class Address {
    string city;
}

class Person {
    string id;
    int age;
    list<string> tags;
    Address home;
}

let p = xml.parseAs(
    "<person id=\"p1\"><age>36</age><tags>a</tags><tags>b</tags><home><city>Leeds</city></home></person>",
    Person
);
io.println("${p.id} ${p.age} ${p.tags} ${p.home.city}");   # p1 36 ["a", "b"] Leeds
io.println(xml.stringify(p));
# <Person><age>36</age><home><city>Leeds</city></home><id>p1</id><tags>a</tags><tags>b</tags></Person>
```

## HTML (1.28.0)

For parsing real-world HTML with the lenient HTML5 parser and querying it with
CSS selectors, use the `html` module. It has its own chapter: see
[HTML](36-html.md).

## Class instances: stringify and parseAs

`json.stringify`, `yaml.stringify`, and `toml.stringify` accept
user-defined class instances. By default the call emits the
**public** fields - any field whose name does not start with `_` or
`__`. Classes can replace the default by implementing
`__serialize()`; the return value is recursively serialised. Inherited
fields are included, and string values are written as-is: `<`, `>` and `&`
are not escaped, for instances exactly as for dicts and lists (1.41.3).

```gb
import json;
import io;

class Point {
    int x;
    int y;
    int _secret;
    func Point(int x, int y) {
        this.x = x;
        this.y = y;
        this._secret = 99;
    }
}

io.println(json.stringify(Point(3, 4)));
/* {"x":3,"y":4} - _secret is omitted. */
```

The companion `parseAs(text, ClassRef)` reconstructs an instance.
It calls a static `__deserialize(dict)` factory on the target
class when one is defined; otherwise it matches dict keys against
the constructor's parameter names, builds each argument as its parameter's type
(a class, an enum or a collection of them) and calls the constructor
positionally.

```gb
let p = json.parseAs("{\"x\":3,\"y\":4}", Point);
io.println(p.x);
```

Reconstruction is recursive: a field whose declared type is another
class (or a `list` / `dict` of one) is itself deserialized into an
instance, so a whole object tree comes back fully typed.

```gb
class Address {
    string postcode;
}

class Order {
    string customer;
    Address shipTo;            # nested object
    list<Address> stops;       # list of objects
}

let o = json.parseAs(
    "{\"customer\":\"Ada\",\"shipTo\":{\"postcode\":\"EC1\"},\"stops\":[{\"postcode\":\"W1\"}]}",
    Order
);
io.println(o.shipTo.postcode);   # EC1
io.println(o.stops[0].postcode); # W1
```

The declared type is followed to any depth (1.49.0): classes and enums inside
lists of lists, dicts of lists, dicts of dicts, nullable positions such as
`list<?Leaf>`, and generic classes such as `Box<Leaf>` all come back typed.
Every name in the type resolves in the module that declares the field, so a
bare, `from`-imported or alias-qualified (`parts.Part`) class from another
module works as it does in the declaration.

A class that extends a generic one, such as `class Team extends Page<User>`, fills
the parent's fields by the type argument: a field `list<T> items` becomes a list of
`User`.

<!-- doctest:run -->
```gb
import io;
import json;
import reflect;

enum Color {
    Red,
    Green
}

class Leaf {
    string name = "";
}

class Box<T> {
    ?T item = null;
}

class Grid {
    dict<string, list<Leaf>> rows = {};
    list<list<Color>> colors = [];
    Box<Leaf> box = Box<Leaf>();
}

let text = "{\"rows\":{\"a\":[{\"name\":\"x\"}]},\"colors\":[[\"Green\"]],\"box\":{\"item\":{\"name\":\"b\"}}}";
let g = json.parseAs(text, Grid);
io.println("${reflect.className(g.rows["a"][0])} ${g.colors} ${reflect.className(g.box.item)}");
```

```text
Leaf [[Color.Green]] Leaf
```

A field can have a union type, such as an id or a whole object. A value that
already has one of the types is kept. Otherwise `parseAs` builds the class, enum
or collection that the value can become:

<!-- doctest:run -->
```gb
import io;
import json;

class Customer {
    string id = "";
}

class Charge {
    string | Customer customer = "";
}

let short = json.parseAs("{\"customer\": \"cus_1\"}", Charge);
let full = json.parseAs("{\"customer\": {\"id\": \"cus_2\"}}", Charge);
io.println("${typeof(short.customer)} ${typeof(full.customer)}");
```

```text
string Customer
```

A value that could become more than one of them, such as an object for
`Card | Customer`, throws `TypeError`; define `__deserialize` on the class that
has the field to choose. An object for `dict<string, any> | Customer` stays a dict.

A constructor parameter of type `any` receives the parsed data of such a field. Give the
parameter the union type to receive the built value.

Fields typed `any` keep their raw parsed value, and a class with
`__deserialize` controls its own nested handling. JSON, YAML, and TOML do
not distinguish float from decimal, so a parsed number converts to the
numeric type of its field or constructor parameter: `10` fills a `decimal`
or `float`, `1.5` fills a `float`, `3.0` fills an `int`, and elements of
`list<float>` or `dict<string, decimal>` convert the same way.

`yaml.stringify` and `toml.stringify` write a decimal as a quoted string,
such as `total: "19.99"`, because both formats parse an unquoted number as a
float, which would lose digits. `parseAs` in every format reads a string in
plain decimal notation (`"19.99"`, `"-0.5"`, `"1e2"`) as a decimal wherever
the declared type has one, at any depth (1.49.0), so decimal fields round-trip
exactly. Untyped `yaml.parse` and `toml.parse` keep the string. Any other
mismatch (a string where an `int` or an object is declared, or `2.5` for an
`int`) throws `TypeError` naming the field, such as
`cannot assign string to int field Plain.age`.

A subclass is filled from its own fields and every inherited field (1.41.3),
including ancestors declared in other modules; each inherited field keeps its
declared type, so the same conversions and `TypeError`s apply.

`json.parseAs` requires every field that is neither nullable nor given a
default (1.49.0). When the JSON omits such a field and the result leaves it
`null`, the call throws `MissingFieldError`, a `ValueError` subclass, such as
`User.name is required`. Nested objects, including list and dict elements, are
checked too, and the message gives the path, such as
`Address.city is required (at stops[1].city)`. Every missing field is
reported at once: the message joins them with `; ` and `e.fields` lists their
paths (`["name", "stops[1].city"]`). Declare a field `?T` or give it a default
to make it optional; fields typed `any` and fields of an unbound type
parameter are never required.

The options dict takes `allowDuplicateKeys` as for `json.parse`, and
`allowMissingFields` (a `bool`): `true` skips the required-field check and
leaves omitted fields `null`, as before 1.49.0.

<!-- doctest:run -->
```gb
import io;
import json;

class User {
    string name;
    ?string nick;
    int visits = 0;
}

let u = json.parseAs("{\"name\": \"Ada\"}", User);
io.println("${u.name} ${u.nick} ${u.visits}");
try {
    json.parseAs("{\"nick\": \"a\"}", User);
} catch (MissingFieldError e) {
    io.println("${e.message} ${e.fields}");
}
```

```text
Ada null 0
User.name is required ["name"]
```

The same conventions apply to `yaml.parseAs`, `toml.parseAs`, and
`xml.parseAs`, except that the required-field check and the duplicate-key
rule are specific to `json.parseAs`. See chapter 6's *Serialisation* section for details.

### Enums (1.49.0)

`json.stringify` writes an enum variant as its backing value (an `int` or
`string`) when the enum is backed, and as its case name string when it is not.
This applies wherever the variant appears: on its own, inside lists and dicts,
in an instance's fields, or in the value a `__serialize` method returns.
`yaml.stringify`, `toml.stringify`, `xml.stringify`, `json.write` and the
pretty-printed and `sortKeys` forms write variants the same way. A variant
that carries data, such as `Shape.Circle(3)`, has no scalar form, so encoding
it throws an error naming the enum and case, such as
`json.stringify cannot encode Shape.Circle: a variant carrying data has no serialized form`.

`parseAs` turns the value back into the variant for a field declared as an
enum, a `list` of one, or a `dict` with enum values, including enums imported
from other modules. A backed enum takes its backing value (an `int`-backed enum
also takes the number written as text, as XML gives it), and an unbacked enum
takes the exact case name. Any other value throws an error naming the class,
field and enum, such as `deserialize Order: field "status": Status has no case for "lost"`.
`json.parse` without a target class is unchanged: the values stay plain
strings and numbers.

<!-- doctest:run -->
```gb
import io;
import json;

enum Status: string {
    Open = "open",
    Shipped = "shipped"
}

enum Priority {
    Low,
    High
}

class Order {
    Status status = Status.Open;
    list<Priority> flags = [];
}

let order = Order();
order.status = Status.Shipped;
order.flags = [Priority.High];
let text = json.stringify(order);
io.println(text);
let back = json.parseAs(text, Order);
io.println("${back.status} ${back.flags}");
try {
    json.parseAs("{\"status\": \"lost\"}", Order);
} catch (Error e) {
    io.println(e.message);
}
```

```text
{"flags":["High"],"status":"shipped"}
Status.Shipped [Priority.High]
deserialize Order: field "status": Status has no case for "lost"
```

### Sets (1.49.0)

`json.stringify`, `json.write`, `yaml.stringify` and `toml.stringify` write a
set as an array, and `xml.stringify` as one repeated element per member, like a
list. A set has no order of its own, so its elements are written in a stable
order that does not change between runs. `parseAs` in every format reads an
array into a field typed `set<T>`, converting each element to `T` (numbers,
decimals, enums and classes) and dropping duplicates; this works at any depth,
such as `dict<string, set<int>>` or `?set<string>`.

<!-- doctest:run -->
```gb
import io;
import json;

enum Role {
    Admin,
    Dev
}

class Account {
    set<Role> roles = [] as set;
    set<int> ids = [] as set;
}

let a = Account();
a.roles = [Role.Dev] as set;
a.ids = [2, 1] as set;
let text = json.stringify(a);
io.println(text);
let back = json.parseAs("{\"roles\": [\"Admin\"], \"ids\": [3, 3, 4]}", Account);
io.println("${back.roles} ${back.ids} ${typeof(back.ids)}");
```

```text
{"ids":[1,2],"roles":["Dev"]}
set{Role.Admin} set{3, 4} set
```

## CSV

Import `csv` for both in-memory parsing and streaming.

| Function | Returns | Description |
|----------|---------|-------------|
| `csv.parse(text, options?)` | `list<list<string>>` | Parses CSV text into a list of rows; each row is a list of cell strings. Options: `delimiter` (single char), `trimSpace` (bool). |
| `csv.parseDict(text, options?)` | `list<dict<string, string>>` | Parses CSV text using the first row as headers; returns a list of dicts keyed by header name. Same options. |
| `csv.stringify(rows, options?)` | `string` | Serialises a list-of-lists OR a list-of-dicts into CSV text. For a list of dicts, the first dict's keys become the header row; missing keys in later dicts produce empty cells. Options: `delimiter`. |
| `csv.reader(source)` | `CsvReader` | Returns an incremental pull reader over a file / bytes / string source. Use `.hasNext()`, `.next()`, `.close()`. |
| `csv.stream(source, handler)` | `int` | Dispatches header, row, and error events to a handler object; returns the event count. See [Push streaming](#push-streaming). |

```gb
import csv;
import io;

# In-memory parse / stringify.
let rows = csv.parse("name,age\nAda,37\nGrace,55");
io.println(rows[1][0]); # Ada

let dicts = csv.parseDict("name,age\nAda,37\nGrace,55");
io.println(dicts[0]["age"]); # 37

# Custom delimiter + trimSpace.
let semi = csv.parse("a; b; c\n1; 2; 3", {"delimiter": ";", "trimSpace": true});
```

## MessagePack (1.6.0)

The `msgpack` module encodes Geblang values to MessagePack 5 bytes
and back. It supports nil, bool, signed integers, float, str, bin,
array, and map. Ext types and the timestamp extension are not
supported.

```gb
import msgpack;

let bytes = msgpack.encode({"items": [1, 2, 3], "ok": true});
let value = msgpack.decode(bytes);
```

### Functions

| Function | Returns | Description |
|----------|---------|-------------|
| `msgpack.encode(value)` | `bytes` | Serialises any encodable value. Throws on unsupported types or int values outside int64 range. |
| `msgpack.decode(bytes)` | `any` | Parses bytes into a Geblang value. Throws on malformed input or trailing bytes. |
| `msgpack.tryDecode(bytes)` | `?any` | Like `decode` but returns `null` instead of throwing on malformed input. |
| `msgpack.validate(bytes)` | `bool` | True when `bytes` is exactly one well-formed MessagePack value. |

### Type mapping

| Geblang | MessagePack |
|---------|-------------|
| `null` | nil (0xc0) |
| `bool` | false / true (0xc2 / 0xc3) |
| `int` (in int64 range) | int family (positive / negative fixint, int 8/16/32/64) |
| `float` | float 64 (0xcb) |
| `decimal` | str (encoded as the canonical decimal string for lossless round-trip) |
| `string` | str family (fixstr, str 8/16/32) |
| `bytes` | bin family (bin 8/16/32) |
| `list<T>` | array family (fixarray, array 16/32) |
| `dict<K, V>` | map family (fixmap, map 16/32) |

`decimal` values round-trip as MessagePack strings because the
spec has no decimal type. Round-tripping `1.50` yields the string
`"1.5"`; cast with `(value as string) as decimal` to
recover the typed Decimal.

### Limitations

- Ext types are not encoded or decoded. Decoding an ext-tagged
  value raises an error.
- The timestamp extension (ext type -1) is not recognised.
- `int` values whose magnitude exceeds 64 bits raise on encode.
- `decode` checks each array and map length against the bytes left before
  building it and allows 512 levels of nesting, so a short hostile payload
  raises instead of allocating.

## Push streaming

`json.stream(source, handler)`, `yaml.stream(source, handler)`,
`xml.stream(source, handler)`, and `csv.stream(source, handler)` synchronously
dispatch parser events to methods on a handler object. A function callback
is not accepted. Implement the matching interface with these methods:

| Interface | Handler methods |
|-----------|-----------------|
| `json.JsonStreamInterface` | `onStartObject()`, `onEndObject()`, `onStartArray()`, `onEndArray()`, `onKey(key)`, `onValue(value)`, `onError(error)` |
| `yaml.YamlStreamInterface` | `onStartMap()`, `onEndMap()`, `onStartList()`, `onEndList()`, `onKey(key)`, `onValue(value)`, `onError(error)` |
| `xml.XmlStreamInterface` | `onStartElement(name, attributes)`, `onEndElement(name)`, `onText(text)`, `onComment(text)`, `onError(error)` |
| `csv.CsvStreamInterface` | `onHeader(columns)`, `onRow(row)`, `onError(error)` |

JSON keys are strings; scalar values use the format's parsed value types.
XML names and text are strings, and attributes are a dictionary of strings.
CSV columns and rows are `list<string>`; the first record is the header,
not a data-row event.

All four functions return an `int` counting events dispatched, including
structure, header, and error events. A parse error is delivered to
`onError` as a dictionary with diagnostic fields such as `message`, then
parsing stops. If `onError` returns normally, `stream` returns the count;
throw from the handler to propagate a failure to the caller. Other handler
exceptions also propagate.

The source can be text, bytes, or an open readable I/O handle. A string
is input content, not a file path. Open files explicitly and close the
borrowed handle yourself. The parser releases its internal reader when
finished. For task-returning variants, see [async.stream](06-async-io.md#asyncstream).

This complete CSV example prints the header and data row. Its count of two
includes the header:

<!-- doctest:run -->
```gb
import csv;
import io;

class CsvPrinter implements csv.CsvStreamInterface {
    func onHeader(list<string> columns): void {
        io.println("header: " + columns[0] + "," + columns[1]);
    }

    func onRow(list<string> row): void {
        io.println(row[0] + " is " + row[1]);
    }

    func onError(any error): void {
        throw RuntimeError(error["message"] as string);
    }
}

let source = io.memory("name,age\nAda,37\n");
defer io.close(source);
int count = csv.stream(source, CsvPrinter());
io.println(count);
```

```text
header: name,age
Ada is 37
2
```

## Streaming readers

`json.reader`, `yaml.reader`, `xml.reader`, and `csv.reader` return a token/event stream
for large or unbounded documents. Each call to `next()` returns an event dict
`{"type": string, "value": any}` or `null` at EOF. The reader also exposes
`hasNext()` and `close()`.

Event types for JSON: `startObject`, `endObject`, `startArray`, `endArray`,
`key`, `value`, `error`. Structure events (`startObject` etc.) have `null`
as their value; `key` carries a string; `value` carries the parsed scalar.

For CSV, `header` and `row` events carry a `list<string>`; an `error` event
carries a diagnostic dictionary. The first record produces `header`.

```gb
import json;
import io;

let r = json.reader("[1, 2, 3]");
let ev = r.next();
while (ev != null) {
    io.println(ev["type"] as string);
    ev = r.next();
}
r.close();
# startArray
# value
# value
# value
# endArray
```

Pull-style with `hasNext()`:

```gb
import json;
import io;

let r = json.reader('{"a": 1}');
while (r.hasNext()) {
    let ev = r.next();
    io.println(ev["type"] as string);
}
r.close();
```

The `json`, `csv`, `yaml` and `xml` readers accept a `string` or `bytes` as
content, or a stream: an `io.open(path, mode)` handle, `streams.open(path)`,
`file.open(path)`, an `io.buffer()`, or an `IOStream`. An `int` is never a
source: `io.open` returns an opaque `io.FileHandle`, which no number can
stand in for.

## Serde - format-agnostic serialization

Import `serde` when the format is runtime-determined (for example, a tool
that accepts a `--format json|yaml|toml` flag):

```gb
import serde;

let value = serde.parse("json", '{"ok":true}');
let text  = serde.stringify("yaml", value);
```

Supported format strings: `"json"`, `"yaml"`, `"toml"`.

## Schema validation

Import `schema` for JSON Schema-style validation of dicts and lists. This is
useful for validating API request bodies, configuration files, and parsed
data before using it.

```gb
import schema;
import io;

let userSchema = {
    "type": "object",
    "required": ["name", "email"],
    "properties": {
        "name":  {"type": "string"},
        "email": {"type": "string"},
        "age":   {"type": "number", "minimum": 0, "maximum": 150},
        "roles": {
            "type": "array",
            "items": {"type": "string"},
        },
    },
};

let result = schema.validate({"name": "Ada", "email": "ada@example.com"}, userSchema);
if (result["valid"] as bool) {
    io.println("valid");
} else {
    for (err in result["errors"]) {
        io.println(err);
    }
}
```

`schema.validate(value, schema)` returns:
- `{"valid": true, "errors": []}` on success (the `errors` list is always
  present and empty when valid)
- `{"valid": false, "errors": list<string>}` on failure, with one message per
  violation. Every violation is reported, each prefixed with its path from the
  root `$`, for example `$.age: -1 is below minimum 0`,
  `$.name: length 0 is below minLength 1` or `$.roles[2]: expected string, got int`.
  Validation stops 512 levels down with `maximum nesting depth exceeded`, so a
  schema and value that both refer to themselves still finish.

### Schema keywords

The full list of keywords (`type`, `required`, `properties`, `items`,
`enum`, `nullable` and the `minimum`/`maximum`, `minLength`/`maxLength` and
`minItems`/`maxItems` bounds) and how bounds apply is in
[Schema](16-data-stores/04-schema.md#supported-schema-keys).

Pair `schema.validate` with `json.parse` or `yaml.parse` to validate
untrusted external input:

```gb
let body = json.parse(io.stdinReadAll());
let check = schema.validate(body, requestSchema);
if (!(check["valid"] as bool)) {
    throw errors.new("ValidationError", "invalid request body");
}
```
