package transpilert

import "testing"

func TestURL_Query_EncodedLikeTheInterpreter(t *testing.T) {
	base := NewURL("http://a.com/x")
	cases := map[string]struct{ got, want string }{
		"URL":       {NewURL("http://a.com/x?q=\u00e9 <\"b\">&p=%C3%A9+%zz#f").ToString(), "http://a.com/x?q=%C3%A9%20%3C%22b%22%3E&p=%C3%A9+%zz#f"},
		"resolve":   {base.Resolve("y?q=\u00e9 b").ToString(), "http://a.com/y?q=%C3%A9%20b"},
		"withQuery": {base.WithQuery("?q=\u00e9\tb").ToString(), "http://a.com/x?q=%C3%A9%09b"},
		"joinPath":  {URLJoinPath("http://a.com/x?q=\u00e9 b", "y"), "http://a.com/x/y?q=%C3%A9%20b"},
		"normalize": {NewURL("http://a.com/x?z=100%&b=\u00e9&a=1").Normalize().ToString(), "http://a.com/x?a=1&b=%C3%A9&z=100%"},
	}
	for name, c := range cases {
		if c.got != c.want {
			t.Errorf("%s: got %q, want %q", name, c.got, c.want)
		}
	}
}
