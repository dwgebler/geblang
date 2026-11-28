package bytecode_test

import "testing"

func TestParityMarkdownRenderHtmlSafeByDefault(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import markdown;
io.print(markdown.renderHtml("a <i>b</i> [x](javascript:y)\n\n<div>z</div>"));
io.print(markdown.renderHtml("<i>b</i>", {"unsafe": true}));
`)
	want := "<p>a &lt;i&gt;b&lt;/i&gt; <a href=\"\">x</a></p>\n<p>&lt;div&gt;z&lt;/div&gt;</p>\n<p><i>b</i></p>\n"
	if ev != want || vm != want {
		t.Fatalf("markdown safe html:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}
