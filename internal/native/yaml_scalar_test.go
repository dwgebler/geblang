package native

import (
	"math/big"
	goruntime "runtime"
	"strings"
	"testing"

	"geblang/internal/runtime"

	yamllib "gopkg.in/yaml.v3"
)

func parseYAMLList(t *testing.T, text, key string) *runtime.List {
	t.Helper()
	value, parseErr := ParseYAMLText(text)
	if parseErr != nil {
		t.Fatalf("parse failed: %v", parseErr)
	}
	entry, ok := value.(runtime.Dict).GetEntry(DictKey(runtime.String{Value: key}))
	if !ok {
		t.Fatalf("no key %q", key)
	}
	return entry.Value.(*runtime.List)
}

func allocatedBytes(run func()) uint64 {
	var before, after goruntime.MemStats
	goruntime.ReadMemStats(&before)
	run()
	goruntime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

func TestParseYAML_AliasedLongInteger_SharesOneConversion(t *testing.T) {
	digits := strings.Repeat("7", 10000)
	text := "a: &x " + digits + "\nl: [" + strings.Repeat("*x,", 800) + "]\n"

	list := parseYAMLList(t, text, "l")

	want, _ := new(big.Int).SetString(digits, 10)
	first := list.Elements[0].(runtime.Int).Value
	if first.Cmp(want) != 0 {
		t.Fatalf("wrong value")
	}
	for i, item := range list.Elements {
		if item.(runtime.Int).Value != first {
			t.Fatalf("element %d was converted again", i)
		}
	}
}

func TestParseYAML_AliasedLongIntegerPastTheTextLimit_IsRefused(t *testing.T) {
	text := "a: &x " + strings.Repeat("7", 10000) + "\nl: [" + strings.Repeat("*x,", 90000) + "]\n"

	_, parseErr := ParseYAMLText(text)

	if parseErr == nil || parseErr.Message != "yaml: aliases expand to more than 8 MiB of mapping keys and long integers" {
		t.Fatalf("unexpected result: %v", parseErr)
	}
}

func TestParseYAML_AliasedOrdinaryIntegers_AreNotCharged(t *testing.T) {
	text := "a: &x 123456789012345678\nb: &y '" + strings.Repeat("7", 1000) + "'\nl: [" + strings.Repeat("*x,*y,", 45000) + "]\n"

	list := parseYAMLList(t, text, "l")

	if len(list.Elements) != 90000 {
		t.Fatalf("got %d elements", len(list.Elements))
	}
}

func TestYAMLScalarValue_AliasedScalar_IsConvertedOnce(t *testing.T) {
	long := strings.Repeat("9", 20000)
	for name, text := range map[string]string{
		"float":            "1." + long,
		"tagged float":     "!!float 1." + long,
		"text":             long + "x",
		"underscores":      "1" + strings.Repeat("_", 20000),
		"binary":           "!!binary " + strings.Repeat("QUFB", 5000),
		"timestamp":        "2026-01-01T00:00:00." + long + "Z",
		"tagged timestamp": "!!timestamp 2026-01-01T00:00:00." + long + "Z",
		"null":             "~",
		"custom tag":       "!thing " + long,
	} {
		var doc yamllib.Node
		if err := yamllib.Unmarshal([]byte(text), &doc); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		budget := &YAMLAliasBudget{}
		first, err := YAMLScalarValue(doc.Content[0], budget, true)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}

		allocs := testing.AllocsPerRun(100, func() {
			next, err := YAMLScalarValue(doc.Content[0], budget, true)
			if err != nil || next.TypeName() != first.TypeName() {
				t.Fatalf("%s: changed on reuse: %v", name, err)
			}
		})

		if allocs != 0 {
			t.Errorf("%s: %v allocations for each further alias", name, allocs)
		}
	}
}

func TestParseYAML_AliasedBinary_DoesNotCopyPerAlias(t *testing.T) {
	text := "a: &x !!binary " + strings.Repeat("QUFB", 16<<10) + "\nl: [" + strings.Repeat("*x,", 1000) + "]\n"

	used := allocatedBytes(func() {
		if _, parseErr := ParseYAMLText(text); parseErr != nil {
			t.Fatalf("parse failed: %v", parseErr)
		}
	})

	if used > 16<<20 {
		t.Fatalf("allocated %d bytes", used)
	}
}

func TestParseYAML_AliasedLongKeys_StopAtTheTextLimit(t *testing.T) {
	key := strings.Repeat("k", 64<<10)
	shapes := map[string]string{
		"alias":           "*x,",
		"merge":           "{<<: *x},",
		"nested in alias": "*y,",
	}
	for name, use := range shapes {
		anchor := "a: &x\n  ? " + key + "\n  : 1\nb: &y {inner: *x}\nl: ["

		_, few := ParseYAMLText(anchor + strings.Repeat(use, 100) + "]\n")
		_, many := ParseYAMLText(anchor + strings.Repeat(use, 200) + "]\n")

		if few != nil {
			t.Errorf("%s: 100 uses refused: %v", name, few)
		}
		if many == nil || !strings.Contains(many.Message, "more than 8 MiB of mapping keys") {
			t.Errorf("%s: 200 uses gave %v", name, many)
		}
	}
}

func TestParseYAML_MergeListOfLongKeys_StopsAtTheTextLimit(t *testing.T) {
	text := "a: &x\n  ? " + strings.Repeat("k", 64<<10) + "\n  : 1\nb: {<<: [" + strings.Repeat("*x,", 40000) + "]}\n"

	_, parseErr := ParseYAMLText(text)

	if parseErr == nil || !strings.Contains(parseErr.Message, "more than 8 MiB of mapping keys") {
		t.Fatalf("unexpected result: %v", parseErr)
	}
}

func TestParseYAML_IntegerOverTheDigitLimit_IsRefusedWithItsLine(t *testing.T) {
	for _, digits := range []int{10001, 1 << 20} {
		for _, tag := range []string{"", "!!int "} {
			_, parseErr := ParseYAMLText("a: 1\nb: " + tag + strings.Repeat("9", digits) + "\n")

			if parseErr == nil || parseErr.Message != "yaml: line 2: number has more than 10000 digits" || parseErr.Line != 2 {
				t.Fatalf("%d digits %q: unexpected result: %v", digits, tag, parseErr)
			}
		}
	}
}

func TestConvertParsedNumbers_TextPastTheDocumentLimit_IsRefused(t *testing.T) {
	text := runtime.String{Value: "1." + strings.Repeat("0", 998)}
	budget := &runtime.ExponentBudget{TextLimit: 2500}
	list := &runtime.List{Elements: []runtime.Value{text, text, text}}

	for _, declared := range []string{"list<decimal>", "list<datetime.Instant>"} {
		if _, err := ConvertParsedNumbers(list, declared, budget); err == nil || !strings.Contains(err.Error(), "more than 2500 bytes") {
			t.Fatalf("%s: unexpected result: %v", declared, err)
		}
	}
	if _, err := ConvertParsedNumbers(list, "list<decimal>", &runtime.ExponentBudget{}); err != nil {
		t.Fatalf("a document without a text limit was refused: %v", err)
	}
}

func TestParseYAML_LongStringBehindManyAliases_StopsAtTheStringLimit(t *testing.T) {
	list := func(aliases int) string {
		return "a: &x " + strings.Repeat("q", 64<<10) + "\nb: [" + strings.Repeat("*x,", aliases) + "]\n"
	}

	_, atLimit := ParseYAMLText(list(1024))
	_, pastLimit := ParseYAMLText(list(1025))

	if atLimit != nil {
		t.Fatalf("64 MiB of text was refused: %v", atLimit)
	}
	if pastLimit == nil || !strings.Contains(pastLimit.Message, "more than 64 MiB of text") {
		t.Fatalf("unexpected result: %v", pastLimit)
	}
}

func TestParseYAML_ShortStringBehindManyAliases_IsAccepted(t *testing.T) {
	_, parseErr := ParseYAMLText("a: &x " + strings.Repeat("q", 500) + "\nb: [" + strings.Repeat("*x,", 90000) + "]\n")

	if parseErr != nil {
		t.Fatalf("unexpected result: %v", parseErr)
	}
}
