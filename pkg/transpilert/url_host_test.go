package transpilert

import (
	"strings"
	"testing"
)

func TestURL_InternationalHost_RefusedNotRewritten(t *testing.T) {
	calls := map[string]func(){
		"URL":      func() { NewURL("http://b\u00fc.de/") },
		"parse":    func() { URLParse("http://b%C3%BC.de/") },
		"joinPath": func() { URLJoinPath("http://b\u00fc.de/", "a") },
		"withHost": func() { NewURL("http://a.com/").WithHost("b\u00fc.de") },
		"resolve":  func() { NewURL("http://a.com/").Resolve("//b\u00fc.de/") },
	}
	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			defer func() {
				err, ok := recover().(*Error)
				if !ok || err.Class != "ValueError" || !strings.Contains(err.Message, "xn--") {
					t.Fatalf("got %#v, want a ValueError naming the xn-- form", err)
				}
			}()
			call()
		})
	}
}

func TestURL_ASCIIHost_Unchanged(t *testing.T) {
	if got := NewURL("http://xn--b-eha.de:8/\u00fc").ToString(); got != "http://xn--b-eha.de:8/%C3%BC" {
		t.Fatalf("got %q", got)
	}
}
