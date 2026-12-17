package native

import (
	"fmt"
	"math"
	"math/big"
	"strings"

	"geblang/internal/runtime"
)

const (
	// MaxValueBytes caps the storage one string, list, bytes, array or rendered output may take.
	MaxValueBytes = 1 << 30
	// MaxIntBits caps the bit length of an int produced by << or **.
	MaxIntBits = 1 << 26
	// ListSlotBytes is the storage one list element takes.
	ListSlotBytes = 16
)

// SizeLimitError is the ValueError raised when a result would exceed MaxValueBytes.
func SizeLimitError(label string) error {
	return runtime.ClassifiedError{Class: "ValueError", Message: label + ": result exceeds 1 GiB"}
}

// IntBitsError is the ValueError raised when an int result would exceed MaxIntBits.
func IntBitsError(label string) error {
	return runtime.ClassifiedError{Class: "ValueError", Message: fmt.Sprintf("%s: result exceeds %d bits", label, MaxIntBits)}
}

// CheckResultSize rejects count items of unit bytes each when they exceed MaxValueBytes.
func CheckResultSize(label string, count, unit int) error {
	if count > 0 && unit > 0 && count > MaxValueBytes/unit {
		return SizeLimitError(label)
	}
	return nil
}

// CheckShiftBits rejects value << shift when the result would exceed MaxIntBits.
func CheckShiftBits(value *big.Int, shift *big.Int) error {
	if value.Sign() == 0 || shift.Sign() == 0 {
		return nil
	}
	if !shift.IsInt64() || shift.Int64() > int64(MaxIntBits-value.BitLen()) {
		return IntBitsError("<<")
	}
	return nil
}

// CheckPowBits rejects base ** exponent when the result would exceed MaxIntBits.
func CheckPowBits(base *big.Int, exponent *big.Int) error {
	if new(big.Int).Abs(base).Cmp(big.NewInt(1)) <= 0 || exponent.Sign() == 0 {
		return nil
	}
	exp := new(big.Int).Abs(exponent)
	if !exp.IsInt64() || float64(exp.Int64())*bigLog2(base) >= MaxIntBits {
		return IntBitsError("**")
	}
	return nil
}

func bigLog2(v *big.Int) float64 {
	abs := new(big.Int).Abs(v)
	shift := abs.BitLen() - 53
	if shift < 0 {
		shift = 0
	}
	top, _ := new(big.Int).Rsh(abs, uint(shift)).Float64()
	return math.Log2(top) + float64(shift)
}

// CheckListGrowth rejects adding add elements to a list of have elements beyond MaxValueBytes.
func CheckListGrowth(label string, have, add int) error {
	if add > 0 && add > MaxValueBytes/ListSlotBytes-have {
		return SizeLimitError(label)
	}
	return nil
}

// CheckRangeList rejects materialising a range whose list would exceed MaxValueBytes.
func CheckRangeList(label string, start, end, step *big.Int, exclusive bool) error {
	span := new(big.Int).Sub(end, start)
	if step.Sign() < 0 {
		span.Neg(span)
	}
	if span.Sign() < 0 || step.Sign() == 0 {
		return nil
	}
	count, rem := new(big.Int).QuoRem(span, new(big.Int).Abs(step), new(big.Int))
	if !exclusive || rem.Sign() != 0 {
		count.Add(count, big.NewInt(1))
	}
	if count.Cmp(big.NewInt(MaxValueBytes/ListSlotBytes)) > 0 {
		return SizeLimitError(label)
	}
	return nil
}

// StringRepeat is string.repeat for both backends; a negative count yields "".
func StringRepeat(s string, n int) (string, error) {
	if n <= 0 || s == "" {
		return "", nil
	}
	if n > MaxValueBytes/len(s) {
		return "", SizeLimitError("string.repeat")
	}
	return strings.Repeat(s, n), nil
}
