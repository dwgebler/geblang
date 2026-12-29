package native

import (
	"bytes"
	"fmt"
	"slices"
	"strings"

	"github.com/andybalholm/cascadia"
	"golang.org/x/net/html"

	"geblang/internal/runtime"
)

// HtmlNodeMethods is the dispatch surface of an html.Node, read by reflect/dir and the catalog guard.
var HtmlNodeMethods = []string{
	"select", "selectFirst", "matches", "closest", "text", "attr", "attrs", "tag", "kind", "data", "html", "outerHtml",
	"children", "childNodes", "parent", "nextSibling", "previousSibling", "nextNode", "previousNode", "charset",
}

func registerHTML(r *Registry) {
	r.Register("html", "parse", func(args []runtime.Value) (runtime.Value, error) {
		if len(args) < 1 || len(args) > 2 {
			return nil, fmt.Errorf("html.parse expects (source, opts?)")
		}
		source, document := "", &runtime.HtmlDocument{}
		switch src := args[0].(type) {
		case runtime.String:
			if len(args) > 1 {
				return nil, OptionValueError("html.parse options apply only to a bytes source")
			}
			source = src.Value
		case runtime.Bytes:
			contentType, err := htmlContentType(args[1:])
			if err != nil {
				return nil, err
			}
			document.Charset = HTMLCharset(src.Value, contentType)
			data := src.Value
			if _, size := BOMCharset(data); size > 0 {
				data = data[size:]
			}
			source = decodeReplacing(data, charsetEncoding(document.Charset))
		default:
			return nil, fmt.Errorf("html.parse expects a string or bytes, got %s", args[0].TypeName())
		}
		doc, err := html.Parse(strings.NewReader(source))
		if err != nil {
			return nil, fmt.Errorf("html.parse: %w", err)
		}
		return wrapHTMLNode(doc, document), nil
	})
}

func htmlContentType(args []runtime.Value) (string, error) {
	if len(args) == 0 {
		return "", nil
	}
	opts, ok := args[0].(runtime.Dict)
	if !ok {
		return "", OptionValueError("html.parse options must be dict")
	}
	if err := CheckOptionKeys(opts, "html.parse", []string{"contentType"}); err != nil {
		return "", err
	}
	value, _ := dictLookup(opts, "contentType")
	switch value := value.(type) {
	case nil, runtime.Null:
		return "", nil
	case runtime.String:
		return value.Value, nil
	}
	return "", OptionValueError("html.parse options.contentType must be string or null")
}

func wrapHTMLNode(n *html.Node, document *runtime.HtmlDocument) *runtime.HtmlNode {
	return &runtime.HtmlNode{Node: n, Tag: htmlNodeTag(n), Document: document}
}

func htmlNodeOrNull(n *html.Node, document *runtime.HtmlDocument) runtime.Value {
	if n == nil {
		return runtime.Null{}
	}
	return wrapHTMLNode(n, document)
}

func htmlNodeTag(n *html.Node) string {
	switch n.Type {
	case html.ElementNode:
		return n.Data
	case html.DocumentNode:
		return "#document"
	default:
		return ""
	}
}

func htmlNodeFrom(recv *runtime.HtmlNode) (*html.Node, error) {
	n, ok := recv.Node.(*html.Node)
	if !ok || n == nil {
		return nil, fmt.Errorf("html.Node: invalid node handle")
	}
	return n, nil
}

// HtmlNodeMethod dispatches a method call on an html.Node for both backends.
func HtmlNodeMethod(recv *runtime.HtmlNode, name string, args []runtime.Value) (runtime.Value, error) {
	n, err := htmlNodeFrom(recv)
	if err != nil {
		return nil, err
	}
	switch name {
	case "select", "selectFirst":
		return htmlSelect(recv, n, args, name == "selectFirst")
	case "matches", "closest":
		sel, err := htmlSelector(name, args)
		if err != nil {
			return nil, err
		}
		if name == "matches" {
			return runtime.Bool{Value: n.Type == html.ElementNode && sel.Match(n)}, nil
		}
		for at := n; at != nil; at = at.Parent {
			if at.Type == html.ElementNode && sel.Match(at) {
				return wrapHTMLNode(at, recv.Document), nil
			}
		}
		return runtime.Null{}, nil
	case "attr":
		return htmlNodeAttr(n, args)
	}
	if len(args) != 0 && slices.Contains(HtmlNodeMethods, name) {
		return nil, fmt.Errorf("html.Node.%s expects no arguments", name)
	}
	switch name {
	case "text":
		return runtime.String{Value: htmlNodeText(n)}, nil
	case "attrs":
		return htmlNodeAttrs(n), nil
	case "tag":
		return runtime.String{Value: htmlNodeTag(n)}, nil
	case "kind":
		return runtime.String{Value: htmlNodeKind(n)}, nil
	case "data":
		if n.Type != html.TextNode && n.Type != html.CommentNode {
			return runtime.String{}, nil
		}
		return runtime.String{Value: n.Data}, nil
	case "html":
		return runtime.String{Value: htmlNodeInner(n)}, nil
	case "outerHtml":
		return runtime.String{Value: htmlNodeOuter(n)}, nil
	case "children":
		return htmlNodeChildren(n, recv.Document, true), nil
	case "childNodes":
		return htmlNodeChildren(n, recv.Document, false), nil
	case "parent":
		return htmlNodeOrNull(n.Parent, recv.Document), nil
	case "nextNode":
		return htmlNodeOrNull(n.NextSibling, recv.Document), nil
	case "previousNode":
		return htmlNodeOrNull(n.PrevSibling, recv.Document), nil
	case "nextSibling":
		at := n.NextSibling
		for at != nil && at.Type != html.ElementNode {
			at = at.NextSibling
		}
		return htmlNodeOrNull(at, recv.Document), nil
	case "previousSibling":
		at := n.PrevSibling
		for at != nil && at.Type != html.ElementNode {
			at = at.PrevSibling
		}
		return htmlNodeOrNull(at, recv.Document), nil
	case "charset":
		if recv.Document == nil || recv.Document.Charset == "" {
			return runtime.Null{}, nil
		}
		return runtime.String{Value: recv.Document.Charset}, nil
	}
	return nil, fmt.Errorf("html.Node has no method %s", name)
}

func htmlNodeKind(n *html.Node) string {
	switch n.Type {
	case html.DocumentNode:
		return "document"
	case html.ElementNode:
		return "element"
	case html.CommentNode:
		return "comment"
	case html.DoctypeNode:
		return "doctype"
	}
	return "text"
}

func htmlSelector(method string, args []runtime.Value) (cascadia.Selector, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("html.Node.%s expects one selector string", method)
	}
	text, ok := args[0].(runtime.String)
	if !ok {
		return nil, fmt.Errorf("html.Node.%s expects a string selector, got %s", method, args[0].TypeName())
	}
	sel, err := cascadia.Compile(text.Value)
	if err != nil {
		return nil, fmt.Errorf("html.Node.%s: invalid selector %q: %w", method, text.Value, err)
	}
	return sel, nil
}

func htmlSelect(recv *runtime.HtmlNode, n *html.Node, args []runtime.Value, first bool) (runtime.Value, error) {
	sel, err := htmlSelector("select", args)
	if err != nil {
		return nil, err
	}
	if first {
		match := cascadia.Query(n, sel)
		if match == nil {
			return runtime.Null{}, nil
		}
		return wrapHTMLNode(match, recv.Document), nil
	}
	matches := cascadia.QueryAll(n, sel)
	elements := make([]runtime.Value, len(matches))
	for i, m := range matches {
		elements[i] = wrapHTMLNode(m, recv.Document)
	}
	return &runtime.List{Elements: elements}, nil
}

func htmlNodeText(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(c *html.Node) {
		if c.Type == html.TextNode {
			b.WriteString(c.Data)
		}
		for child := c.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(n)
	return b.String()
}

func htmlNodeAttr(n *html.Node, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("html.Node.attr expects one name string")
	}
	name, ok := args[0].(runtime.String)
	if !ok {
		return nil, fmt.Errorf("html.Node.attr expects a string name, got %s", args[0].TypeName())
	}
	for _, a := range n.Attr {
		if a.Key == name.Value {
			return runtime.String{Value: a.Val}, nil
		}
	}
	return runtime.Null{}, nil
}

func htmlNodeAttrs(n *html.Node) runtime.Value {
	entries := map[string]runtime.DictEntry{}
	for _, a := range n.Attr {
		key := runtime.String{Value: a.Key}
		entries[DictKey(key)] = runtime.DictEntry{Key: key, Value: runtime.String{Value: a.Val}}
	}
	return runtime.DictFromEntries(entries, nil)
}

func htmlNodeInner(n *html.Node) string {
	var b bytes.Buffer
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		renderHTMLNode(&b, c)
	}
	return b.String()
}

// renderHTMLNode exists because rendering a script's text on its own escapes it as if it were ordinary text.
func renderHTMLNode(b *bytes.Buffer, n *html.Node) {
	if n.Type == html.TextNode && strings.ContainsAny(n.Data, "&<>\"'\r") && htmlTextIsLiteral(n.Parent) {
		b.WriteString(n.Data)
		return
	}
	_ = html.Render(b, n)
}

// htmlTextIsLiteral asks the renderer, whose rule covers foreign content, by rendering a probe in the parent's place.
func htmlTextIsLiteral(parent *html.Node) bool {
	if parent == nil || parent.Type != html.ElementNode {
		return false
	}
	probe := &html.Node{Type: html.ElementNode, Data: parent.Data, Namespace: parent.Namespace, Parent: parent.Parent}
	probe.FirstChild = &html.Node{Type: html.TextNode, Data: "&", Parent: probe}
	var out bytes.Buffer
	return html.Render(&out, probe) == nil && out.Len() > 0 && !bytes.Contains(out.Bytes(), []byte("&amp;"))
}

func htmlNodeOuter(n *html.Node) string {
	var b bytes.Buffer
	renderHTMLNode(&b, n)
	return b.String()
}

func htmlNodeChildren(n *html.Node, document *runtime.HtmlDocument, elementsOnly bool) runtime.Value {
	elements := []runtime.Value{}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if !elementsOnly || c.Type == html.ElementNode {
			elements = append(elements, wrapHTMLNode(c, document))
		}
	}
	return &runtime.List{Elements: elements}
}
