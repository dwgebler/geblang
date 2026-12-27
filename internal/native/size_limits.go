package native

import (
	"fmt"
	"math"
	"math/big"
	"strings"

	"geblang/internal/runtime"
)

const (
	// MaxValueBytes caps the storage one string, list, bytes, array or rendered output may take, unless a lower limit is set at launch.
	MaxValueBytes = 1 << 30
	// MaxIntBits caps the bit length of an int produced by << or **.
	MaxIntBits = 1 << 26
	// ListSlotBytes is the storage one list element takes.
	ListSlotBytes = 16
)

var valueBytes = MaxValueBytes

// LowerValueLimit caps values at limit bytes if that is less than the cap in force. Call it before the program starts.
func LowerValueLimit(limit int64) { valueBytes = int(min(limit, int64(valueBytes))) }

// SizeLimitError is the ValueError raised when a result would exceed the value limit.
func SizeLimitError(label string) error {
	return runtime.ClassifiedError{Class: "ValueError", Message: label + ": result exceeds " + sizeText(valueBytes)}
}

func sizeText(n int) string {
	for _, unit := range []struct {
		name  string
		bytes int
	}{{"GiB", 1 << 30}, {"MiB", 1 << 20}, {"KiB", 1 << 10}} {
		if n%unit.bytes == 0 {
			return fmt.Sprintf("%d %s", n/unit.bytes, unit.name)
		}
	}
	return fmt.Sprintf("%d bytes", n)
}

// IntBitsError is the ValueError raised when an int result would exceed MaxIntBits.
func IntBitsError(label string) error {
	return runtime.ClassifiedError{Class: "ValueError", Message: fmt.Sprintf("%s: result exceeds %d bits", label, MaxIntBits)}
}

// CheckResultSize rejects count items of unit bytes each when they exceed the value limit.
func CheckResultSize(label string, count, unit int) error {
	if count > 0 && unit > 0 && count > valueBytes/unit {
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

// CheckListGrowth rejects adding add elements to a list of have elements beyond the value limit.
func CheckListGrowth(label string, have, add int) error {
	if add > 0 && add > valueBytes/ListSlotBytes-have {
		return SizeLimitError(label)
	}
	return nil
}

// CheckRangeList rejects materialising a range whose list would exceed the value limit.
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
	if count.Cmp(big.NewInt(int64(valueBytes/ListSlotBytes))) > 0 {
		return SizeLimitError(label)
	}
	return nil
}

// StringRepeat is string.repeat for both backends; a negative count yields "".
func StringRepeat(s string, n int) (string, error) {
	if n <= 0 || s == "" {
		return "", nil
	}
	if n > valueBytes/len(s) {
		return "", SizeLimitError("string.repeat")
	}
	return strings.Repeat(s, n), nil
}

// JoinStrings is join for both backends. The result is only checked under a lowered limit, since checking walks every part.
func JoinStrings(label string, parts []string, sep string) (string, error) {
	if valueBytes < MaxValueBytes && len(parts) > 1 {
		total := (len(parts) - 1) * len(sep)
		for _, part := range parts {
			total += len(part)
		}
		if total > valueBytes {
			return "", SizeLimitError(label)
		}
	}
	return strings.Join(parts, sep), nil
}

// ReplaceString is string.replace for both backends. The result is only checked under a lowered limit, since checking searches twice.
func ReplaceString(s, old, replacement string, count int) (string, error) {
	if grow := len(replacement) - len(old); valueBytes < MaxValueBytes && grow > 0 {
		matches := strings.Count(s, old)
		if count >= 0 {
			matches = min(matches, count)
		}
		if matches > (valueBytes-min(len(s), valueBytes))/grow {
			return "", SizeLimitError("string.replace")
		}
	}
	return strings.Replace(s, old, replacement, count), nil
}
