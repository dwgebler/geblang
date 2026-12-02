package native

import (
	"math"
	"math/big"
	"testing"

	"geblang/internal/runtime"
)

func TestJwtNumericDateRoundsTowardNarrowerWindow(t *testing.T) {
	cases := []struct {
		value   runtime.Value
		floor   int64
		ceil    int64
		numeric bool
	}{
		{runtime.Float{Value: 1000.5}, 1000, 1001, true},
		{runtime.Float{Value: -0.5}, -1, 0, true},
		{runtime.Decimal{Value: big.NewRat(2001, 2)}, 1000, 1001, true},
		{runtime.Decimal{Value: big.NewRat(-1, 2)}, -1, 0, true},
		{runtime.NewInt64(7), 7, 7, true},
		{runtime.Float{Value: math.NaN()}, 0, 0, false},
		{runtime.Float{Value: math.Inf(1)}, 0, 0, false},
		{runtime.Float{Value: 1e300}, 0, 0, false},
	}
	for _, c := range cases {
		floor, okFloor := jwtNumericDate(c.value, false)
		ceil, okCeil := jwtNumericDate(c.value, true)
		if okFloor != c.numeric || okCeil != c.numeric {
			t.Errorf("%s: numeric %v/%v, want %v", c.value.Inspect(), okFloor, okCeil, c.numeric)
			continue
		}
		if c.numeric && (floor != c.floor || ceil != c.ceil) {
			t.Errorf("%s: got floor %d ceil %d, want %d %d", c.value.Inspect(), floor, ceil, c.floor, c.ceil)
		}
	}
}
