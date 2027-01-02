package runtime

import (
	"fmt"

	"geblang/internal/ast"
)

// MaxNumberTextDigits bounds digits parsed from run-time text; base-10 bignum parsing is quadratic.
const MaxNumberTextDigits = 10000

// CheckNumberTextDigits rejects text carrying more than MaxNumberTextDigits mantissa digits.
func CheckNumberTextDigits(text string) error {
	if len(text) <= MaxNumberTextDigits {
		return nil
	}
	digits := 0
	for i := 0; i < len(text); i++ {
		c := text[i]
		if c == 'e' || c == 'E' {
			break
		}
		if c >= '0' && c <= '9' {
			digits++
		}
	}
	if digits > MaxNumberTextDigits {
		return fmt.Errorf("number has more than %d digits", MaxNumberTextDigits)
	}
	return nil
}

// ParseIntText is NewIntLiteral for untrusted run-time text.
func ParseIntText(text string) (Int, error) {
	if err := CheckNumberTextDigits(text); err != nil {
		return Int{}, err
	}
	return NewIntLiteral(text)
}

// ParseDecimalText is NewDecimalLiteral for untrusted run-time text.
func ParseDecimalText(text string) (Decimal, error) {
	if err := CheckNumberTextDigits(text); err != nil {
		return Decimal{}, err
	}
	return NewDecimalLiteral(text)
}

const (
	freeDocumentExponent = 50
	// MaxDocumentExponent bounds the summed size of large exponents in one parsed document.
	MaxDocumentExponent = 100000
)

// ErrExponentBudget reports a document whose large exponents exceed MaxDocumentExponent in total.
var ErrExponentBudget = fmt.Errorf("numbers in this document have exponents totalling more than %d", MaxDocumentExponent)

// ExponentBudget charges each decimal in one parsed document whose exponent exceeds 50.
type ExponentBudget struct {
	used int
	// TextLimit caps the bytes ChargeText accepts; 0 is unlimited.
	TextLimit int
	textUsed  int
	// DateLayouts are the time layouts an Instant field accepts besides RFC 3339.
	DateLayouts []string
	// Arguments holds, by instance, the constructor arguments that no field of the same name need hold.
	Arguments map[*Instance]map[string]Value
}

// ChargeText counts text converted into a typed field, which aliases can repeat without repeating it in the document.
func (b *ExponentBudget) ChargeText(text string) error {
	if b == nil || b.TextLimit == 0 {
		return nil
	}
	b.textUsed += len(text)
	if b.textUsed > b.TextLimit {
		return fmt.Errorf("aliases expand to more than %d bytes of decimal and date text", b.TextLimit)
	}
	return nil
}

// Charge counts text's exponent against the document's budget without parsing it.
func (b *ExponentBudget) Charge(text string) error {
	exponent := ast.DecimalExponent(text)
	if exponent < 0 {
		exponent = -exponent
	}
	if exponent > freeDocumentExponent && exponent <= ast.MaxDecimalExponent {
		b.used += exponent
		if b.used > MaxDocumentExponent {
			return ErrExponentBudget
		}
	}
	return nil
}

// ParseDecimal is ParseDecimalText charged against the document's budget.
func (b *ExponentBudget) ParseDecimal(text string) (Decimal, error) {
	if err := b.Charge(text); err != nil {
		return Decimal{}, err
	}
	return ParseDecimalText(text)
}
