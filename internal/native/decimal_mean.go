package native

import (
	"fmt"
	"math"
	"math/big"
	"strconv"

	"geblang/internal/runtime"
)

// DecimalMean is the exact decimal mean of n numeric keys; a float key counts at its shortest decimal spelling, as `as decimal` reads it.
func DecimalMean(n int, key func(int) (runtime.Value, error), method string) (runtime.Value, error) {
	if n == 0 {
		return runtime.Null{}, nil
	}
	sum := new(big.Rat)
	for i := 0; i < n; i++ {
		value, err := key(i)
		if err != nil {
			return nil, err
		}
		switch k := value.(type) {
		case runtime.SmallInt:
			sum.Add(sum, new(big.Rat).SetInt64(k.Value))
		case runtime.Int:
			sum.Add(sum, new(big.Rat).SetInt(k.Value))
		case runtime.Decimal:
			sum.Add(sum, k.Value)
		case runtime.Float:
			text := strconv.FormatFloat(k.Value, 'g', -1, 64)
			if math.IsNaN(k.Value) || math.IsInf(k.Value, 0) {
				return nil, runtime.ClassifiedError{Class: "ValueError", Message: fmt.Sprintf("%s: selector returned %s, which has no decimal value", method, text)}
			}
			d, err := runtime.NewDecimalLiteral(text)
			if err != nil {
				return nil, runtime.ClassifiedError{Class: "ValueError", Message: err.Error()}
			}
			sum.Add(sum, d.Value)
		default:
			return nil, fmt.Errorf("%s: selector must return a number, got %s", method, value.TypeName())
		}
	}
	return runtime.Decimal{Value: sum.Quo(sum, new(big.Rat).SetInt64(int64(n)))}, nil
}
