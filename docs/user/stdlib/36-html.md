# HTML (`html`)

The `html` module parses real-world HTML and lets you query it with CSS
selectors. It uses a lenient HTML5 parser (the same parsing rules a browser
follows), so it copes with unclosed tags, missing `<html>`/`<body>` wrappers,
and the other irregularities of pages in the wild. Reach for `html` when you
are scraping or extracting data from a page; use the `xml` module only for
strict, well-formed XML.

<!-- doctest:check -->
```gb
import html;
import io;

let pageSource = '<h1>Links</h1><a href="https://example.com">Example</a>';
let doc = html.parse(pageSource);
let heading = doc.selectFirst("h1").text();
for (link in doc.select("a[href]")) {
    io.println(link.attr("href"));
}
```

## Parsing

`html.parse(string source): html.Node` parses a document and returns its root
node. Malformed markup is repaired, not refused:

- A fragment is wrapped in an implied `<html><body>` tree, so
  `html.parse("<li>x</li>")` still has a `body` you can query.
- Unclosed and misnested tags are repaired the way a browser would.

The returned root reports its tag as `#document`. The document element and
`body` are reachable through selectors or traversal.

```gb
let doc = html.parse("<li>only</li>");
doc.tag();                          # "#document"
doc.selectFirst("body").children(); # [<html.Node li>]
```

Elements nested more than 512 deep raise `RuntimeError`, so catch it when the
page comes from somewhere you do not control.

### Parsing bytes

`html.parse(bytes source, dict<string, any> opts = {})` works out the
document's character set as a browser does. The first of these decides it:

1. A byte order mark.
2. `opts.contentType`, the value of the response's `Content-Type` header.
3. A `<meta charset>` or `<meta http-equiv="Content-Type">` in the first 1024
   bytes.
4. UTF-8 when the bytes are valid UTF-8, and windows-1252 otherwise.

`charset()` on any node of the document names the character set used. It is
`null` when the document was parsed from a string.

<!-- doctest:run -->
```gb
import encoding;
import html;
import io;

let page = encoding.encodeText("<meta charset='windows-1252'><h1>caf\u{E9}</h1>", "windows-1252");
let doc = html.parse(page);
io.println(doc.charset());
io.println(doc.selectFirst("h1").text());
```

```text
windows-1252
café
```

For a downloaded page, pass the bytes and the header:

```gb
let r = http.get(address);
let doc = html.parse(r.bytes(), {"contentType": r.header("Content-Type")});
```

## Nodes

Elements, text, comments and the document itself are all `html.Node` values. A
node carries these methods:

| Method | Returns | Description |
|--------|---------|-------------|
| `select(selector)` | `list<Node>` | Every element inside this one that matches the CSS selector, in document order. The element itself is left out; test it with `matches`. |
| `selectFirst(selector)` | `?Node` | The first match inside this element, or `null` if none match. |
| `matches(selector)` | `bool` | Whether this element itself matches the selector. |
| `closest(selector)` | `?Node` | This element, or its nearest ancestor that matches, or `null`. |
| `text()` | `string` | The concatenated text of this node and all its descendants. Whitespace is preserved as written. |
| `attr(name)` | `?string` | The value of the named attribute, or `null` if the node has no such attribute. |
| `attrs()` | `dict<string, string>` | All attributes of the node as a dict. |
| `tag()` | `string` | The element's lowercased tag name (`#document` for the root, `""` for non-elements). |
| `kind()` | `string` | `"document"`, `"element"`, `"text"`, `"comment"` or `"doctype"`. |
| `data()` | `string` | The text of a text or comment node; `""` for the others. |
| `html()` | `string` | The node's inner HTML (its children serialized back to markup). |
| `outerHtml()` | `string` | The node's own markup, including its children. |
| `children()` | `list<Node>` | The node's direct child elements. Text and comment nodes are skipped. |
| `childNodes()` | `list<Node>` | The node's direct children of every kind, text and comments included. |
| `parent()` | `?Node` | The parent node, or `null` for the root. |
| `nextSibling()` / `previousSibling()` | `?Node` | The element after or before this node, or `null`. |
| `nextNode()` / `previousNode()` | `?Node` | The node of any kind after or before this one, or `null`. |
| `charset()` | `?string` | The character set the document was read in; see [Parsing bytes](#parsing-bytes). |

```gb
let doc = html.parse("<article><h1 id=\"t\">Title</h1><p>Body <em>text</em>.</p></article>");

let h1 = doc.selectFirst("h1");
h1.text();            # "Title"
h1.tag();             # "h1"
h1.attr("id");        # "t"
h1.attr("class");     # null

let p = doc.selectFirst("p");
p.text();             # "Body text."   (descendant text is included)
p.html();             # "Body <em>text</em>."
p.parent().tag();     # "article"

doc.selectFirst("article").children().length();  # 2  (h1 and p)
```

`select` returns every match. `selectFirst` stops at the first match and
returns `null` if nothing matches, so check its result before use:

```gb
let nav = doc.selectFirst("nav");
if (nav != null) {
    io.println(nav.html());
}
```

Text that sits beside elements is reached through `childNodes()`:

<!-- doctest:run -->
```gb
import html;
import io;

let address = html.parse("<p>1 High Street<br>Bristol</p>").selectFirst("p");
for (node in address.childNodes()) {
    if (node.kind() == "text") {
        io.println(node.data());
    }
}
```

```text
1 High Street
Bristol
```

### Comparing nodes

Two nodes are equal when they are the same node of the same parsed document,
however each was reached. Nodes that only look alike are not equal, and neither
are nodes from two separate parses. A node also works as a dict key or a set
member:

```gb
let seen = {doc.selectFirst("li")};
doc.select("li")[0] in seen;     # true
```

## CSS selectors

`select` and `selectFirst` accept standard CSS selectors. The supported syntax
includes:

- Type, class, id, and universal: `div`, `.title`, `#main`, `*`.
- Attributes: `[href]` (present), `[type="text"]` (exact), and the operators
  `^=` (prefix), `$=` (suffix), `*=` (substring), `~=` (word), `|=` (prefix or
  prefix-with-hyphen).
- Combinators: descendant (`ul li`), child (`ul > li`), adjacent sibling
  (`h1 + p`), and general sibling (`h1 ~ p`).
- Pseudo-classes such as `:first-child`, `:last-child`, `:nth-child(n)`,
  `:not(...)`, and the other structural pseudo-classes.
- Grouping with `,`: `h1, h2, h3` matches any of them.

```gb
doc.select("ul > li:nth-child(2)");      # the second list item
doc.select("a[href^=\"https://\"]");      # external links
doc.select("p:not(.footnote)");           # paragraphs except footnotes
doc.select("h1, h2");                      # all top-level headings
```

An invalid selector throws a `RuntimeError` naming the offending selector, so a
typo fails loudly rather than silently matching nothing.

## Examples

Extract every link with its text:

<!-- doctest:check -->
```gb
import html;
import io;

let pageSource = '<h1>Links</h1><a href="https://example.com">Example</a>';
let doc = html.parse(pageSource);
for (a in doc.select("a[href]")) {
    io.println(a.text() + " -> " + (a.attr("href") as string));
}
```

Pull rows out of a table:

```gb
let rows = [];
for (tr in doc.select("table.data tr")) {
    let cells = [];
    for (td in tr.select("td")) {
        cells.push(td.text());
    }
    rows.push(cells);
}
```

Read the article title a redirect resolved to (with the HTTP client):

```gb
import html;
import http;
import io;

let resp = http.get("https://en.wikipedia.org/wiki/Special:Random");
let title = html.parse(resp.bytes(), {"contentType": resp.header("Content-Type")}).selectFirst("h1").text();
io.println(title + " (" + resp.url() + ")");
```

## Notes

- `text()` walks the whole subtree, so it returns the visible text of nested
  elements too; it does not collapse or trim whitespace.
- `html()` is the node's inner HTML, and `outerHtml()` includes the node itself.
  The contents of `<script>` and `<style>` are returned as written, not escaped.
- `children()` yields element children only. `childNodes()` includes text and
  comments.
- Nodes are ordinary garbage-collected values. Holding any node keeps its
  document tree alive (parents and siblings remain reachable); once you drop
  all references to a parsed document, it is collected like any other value.
