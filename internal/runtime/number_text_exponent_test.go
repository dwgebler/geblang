package runtime

import (
	"strings"
	"testing"
)

func TestParseDecimalText_AcceptsPlainNotationOnly(t *testing.T) {
	accepted := []string{"12.50", "-3", "+1.5", ".5", "5.", "1_000.25", "1e+300", "2E-3", "0"}
	rejected := []string{"0x10", "0b1", "1p5", "1p9999999", "1E5e0", "1/3", "Inf", "NaN", "", ".", "1e", "e5", " 1", "1.2.3"}

	for _, text := range accepted {
		if _, err := ParseDecimalText(text); err != nil {
			t.Errorf("ParseDecimalText(%q) = %v, want accepted", text, err)
		}
	}
	for _, text := range rejected {
		if _, err := ParseDecimalText(text); err == nil {
			t.Errorf("ParseDecimalText(%q) accepted, want error", text)
		}
	}
}

func TestExponentBudget_RejectsADocumentPastTheLimit(t *testing.T) {
	var small ExponentBudget
	for i := 0; i < 100000; i++ {
		if _, err := small.ParseDecimal("1e-50"); err != nil {
			t.Fatalf("small exponents charged: %v", err)
		}
	}
	var large ExponentBudget

	var err error
	for i := 0; i < 11 && err == nil; i++ {
		_, err = large.ParseDecimal("1e9999")
	}

	if err == nil || !strings.Contains(err.Error(), "exponents totalling more than 100000") {
		t.Fatalf("eleventh 1e9999 = %v, want budget error", err)
	}
}

func TestExponentBudget_OverLimitValueReportsTheValueLimit(t *testing.T) {
	var budget ExponentBudget

	_, err := budget.ParseDecimal("1e99999999")

	if err == nil || !strings.Contains(err.Error(), "out of range (limit 10000)") {
		t.Fatalf("got %v, want the per-value limit error", err)
	}
}

func TestDecimalFromRatString_ReadsFractionsAndRejectsOtherText(t *testing.T) {
	for text, want := range map[string]string{"5/4": "5/4", "-3/2": "-3/2", "7": "7"} {
		got, err := DecimalFromRatString(text)
		if err != nil || got.Value.RatString() != want {
			t.Errorf("DecimalFromRatString(%q) = %v, %v", text, got.Value, err)
		}
	}
	for _, text := range []string{"1e9999", "0x10", "1.5", "/4", "4/", ""} {
		if _, err := DecimalFromRatString(text); err == nil {
			t.Errorf("DecimalFromRatString(%q) accepted", text)
		}
	}
}
