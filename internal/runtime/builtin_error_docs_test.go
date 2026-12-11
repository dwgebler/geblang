package runtime

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func TestAgentsGuideListsExactlyTheBuiltinErrorClasses(t *testing.T) {
	for _, path := range []string{"../../docs/user/AGENTS.md", "../../.claude/skills/geblang/references/language.md"} {
		data, err := os.ReadFile(path)
		if os.IsNotExist(err) {
			t.Logf("%s is not present", path)
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		text := strings.Join(strings.Fields(string(data)), " ")
		start := strings.Index(text, "The built-in classes are ")
		if start < 0 {
			t.Errorf("%s has no built-in error class list", path)
			continue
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
			t.Errorf("%s lists %v, built-in error classes are %v", path, documented, want)
		}
	}
}
