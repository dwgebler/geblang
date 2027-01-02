package runtime

import (
	"math"
	"math/big"
	"testing"
)

func TestVMValueOfResult_Int_IsSmallWhenItFits(t *testing.T) {
	tooBig := new(big.Int).Add(big.NewInt(math.MaxInt64), big.NewInt(1))

	for value, kind := range map[*big.Int]VMKind{
		big.NewInt(7): VMKindSmallInt, big.NewInt(math.MinInt64): VMKindSmallInt, big.NewInt(math.MaxInt64): VMKindSmallInt, tooBig: VMKindBoxed,
	} {
		got := VMValueOfResult(Int{Value: value})
		if got.Kind != kind || got.ToValue().Inspect() != value.String() {
			t.Fatalf("%s became kind %d, %s", value, got.Kind, got.ToValue().Inspect())
		}
	}
}
