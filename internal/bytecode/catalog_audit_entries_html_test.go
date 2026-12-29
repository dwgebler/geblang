package bytecode_test

func init() {
	setup := `let page = html.parse("<div><p id='a'>one<b>x</b></p><p>two</p></div>"); let node = page.selectFirst("p") as html.Node;`
	registerCatalogAudit(map[string]catalogAuditEntry{
		"method:html.Node.attr":            {setup: setup, probes: []string{`node.attr("id")`, `node.attr("no")`}},
		"method:html.Node.attrs":           {setup: setup, probes: []string{`node.attrs()`}},
		"method:html.Node.charset":         {setup: setup, probes: []string{`page.charset()`, `html.parse(bytes.fromHex("61")).charset()`}, uses: []string{"bytes"}},
		"method:html.Node.childNodes":      {setup: setup, probes: []string{`node.childNodes()`}},
		"method:html.Node.children":        {setup: setup, probes: []string{`node.children()`}},
		"method:html.Node.closest":         {setup: setup, probes: []string{`node.closest("div")`, `node.closest("ul")`}},
		"method:html.Node.data":            {setup: setup, probes: []string{`node.data()`}},
		"method:html.Node.html":            {setup: setup, probes: []string{`node.html()`}},
		"method:html.Node.kind":            {setup: setup, probes: []string{`node.kind()`}},
		"method:html.Node.matches":         {setup: setup, probes: []string{`node.matches("p")`}},
		"method:html.Node.nextNode":        {setup: setup, probes: []string{`node.nextNode()`, `page.nextNode()`}},
		"method:html.Node.nextSibling":     {setup: setup, probes: []string{`node.nextSibling()`, `page.nextSibling()`}},
		"method:html.Node.outerHtml":       {setup: setup, probes: []string{`node.outerHtml()`}},
		"method:html.Node.parent":          {setup: setup, probes: []string{`node.parent()`, `page.parent()`}},
		"method:html.Node.previousNode":    {setup: setup, probes: []string{`page.select("p")[1].previousNode()`, `node.previousNode()`}},
		"method:html.Node.previousSibling": {setup: setup, probes: []string{`page.select("p")[1].previousSibling()`, `node.previousSibling()`}},
		"method:html.Node.select":          {setup: setup, probes: []string{`page.select("p")`}},
		"method:html.Node.selectFirst":     {setup: setup, probes: []string{`page.selectFirst("p")`, `page.selectFirst("ul")`}},
		"method:html.Node.tag":             {setup: setup, probes: []string{`node.tag()`}},
		"method:html.Node.text":            {setup: setup, probes: []string{`node.text()`}},
	})
}
