package native

import (
	"fmt"
	"strings"
	"testing"
)

func tomlHeaders(count, depth, keys int) string {
	var b strings.Builder
	for i := range count {
		fmt.Fprintf(&b, "[section%d%s]\n", i, strings.Repeat(".level", depth-1))
		for k := range keys {
			fmt.Fprintf(&b, "option%d = %d\n", k, k)
		}
	}
	return b.String()
}

func TestParseTOML_ManyDeepTables_AreRefusedBeforeDecoding(t *testing.T) {
	inline := strings.Repeat("k = "+strings.Repeat("{a = ", 60)+"1"+strings.Repeat("}", 60)+"\n", 3000)
	for name, text := range map[string]string{
		"headers":         tomlHeaders(1000, 121, 0),
		"array of tables": strings.ReplaceAll(strings.ReplaceAll(tomlHeaders(1000, 121, 0), "[", "[["), "]", "]]"),
		"dotted keys":     strings.Repeat("a"+strings.Repeat(".a", 100)+".k = 1\n", 1000),
		"inline tables":   inline,
	} {
		var parseErr *ParseError

		used := allocatedBytes(func() { _, parseErr = ParseTOMLText(text) })

		if parseErr == nil || parseErr.Message != "toml: document nests too many deep tables" {
			t.Errorf("%s: unexpected result: %v", name, parseErr)
		}
		if used > 4<<20 {
			t.Errorf("%s: allocated %d bytes before refusing", name, used)
		}
	}
}

func TestParseTOML_GenerousNestedDocuments_AreAccepted(t *testing.T) {
	for name, text := range map[string]string{
		"20000 tables 8 deep":              tomlHeaders(20000, 8, 1),
		"5000 tables 10 deep with 10 keys": tomlHeaders(5000, 10, 10),
		"5000 tables 12 deep with 10 keys": tomlHeaders(5000, 12, 10),
		"1000 tables 20 deep with 10 keys": tomlHeaders(1000, 20, 10),
		"200 tables 60 deep":               tomlHeaders(200, 60, 4),
	} {
		if _, parseErr := ParseTOMLText(text); parseErr != nil {
			t.Errorf("%s: %v", name, parseErr)
		}
	}
}
