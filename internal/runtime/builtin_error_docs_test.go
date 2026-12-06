package runtime

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func TestAgentsGuideListsExactlyTheBuiltinErrorClasses(t *testing.T) {
	data, err := os.ReadFile("../../docs/user/AGENTS.md")
	if os.IsNotExist(err) {
		t.Skip("docs/user/AGENTS.md is not present")
	}
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Join(strings.Fields(string(data)), " ")
	start := strings.Index(text, "The built-in classes are ")
	if start < 0 {
		t.Fatal("docs/user/AGENTS.md has no built-in error class list")
	}
	list := text[start:]
	list = list[:strings.Index(list, "(")]
	var documented []string
	for _, match := range regexp.MustCompile("`([A-Za-z]+)`").FindAllStringSubmatch(list, -1) {
		documented = append(documented, match[1])
	}
	want := BuiltinErrorClassNames()
	slices.Sort(documented)
	slices.Sort(want)
	if !slices.Equal(documented, want) {
		t.Fatalf("docs/user/AGENTS.md lists %v, built-in error classes are %v", documented, want)
	}
}
