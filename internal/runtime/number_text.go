package runtime

import "fmt"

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
