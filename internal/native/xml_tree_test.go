package native

import (
	"strings"
	"testing"
)

func TestParseXML_ManyElements_KeepsNoSecondTree(t *testing.T) {
	const elements = 20000
	text := "<r>" + strings.Repeat("<a/>", elements) + "</r>"

	used := allocatedBytes(func() {
		if _, parseErr := ParseXML(text); parseErr != nil {
			t.Fatalf("parse failed: %v", parseErr)
		}
	})

	if perElement := used / elements; perElement > 1200 {
		t.Fatalf("allocated %d bytes for each element", perElement)
	}
}
