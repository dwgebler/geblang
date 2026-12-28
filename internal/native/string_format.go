package native

import (
	"fmt"
	"math/big"
	"strings"

	"geblang/internal/runtime"
)

// FormatString is string.format on both backends.
func FormatString(format string, args []runtime.Value) (string, error) {
	operands := make([]any, len(args))
	hasInt := false
	for i, arg := range args {
		operands[i] = formatOperand(arg)
		if _, ok := operands[i].(int64); ok {
			hasInt = true
		}
	}
	formatted := fmt.Sprintf(format, operands...)
	// Go has no %s for an integer; only a failed call pays for the wrapper that adds it.
	if hasInt && strings.Contains(formatted, "%!") {
		for i, operand := range operands {
			if n, ok := operand.(int64); ok {
				operands[i] = formatInt(n)
			}
		}
		formatted = fmt.Sprintf(format, operands...)
	}
	if strings.Contains(formatted, "%!") {
		return "", fmt.Errorf("invalid string.format arguments for %q", format)
	}
	return formatted, nil
}

func formatOperand(value runtime.Value) any {
	switch value := value.(type) {
	case runtime.Null:
		return nil
	case runtime.Bool:
		return value.Value
	case runtime.SmallInt:
		return value.Value
	case runtime.Int:
		if value.Value.IsInt64() {
			return value.Value.Int64()
		}
		return formatBigInt{value.Value}
	case runtime.Decimal:
		f, _ := value.Value.Float64()
		return f
	case runtime.Float:
		return value.Value
	case runtime.String:
		return value.Value
	case runtime.Bytes:
		return value.Value
	default:
		return value.Inspect()
	}
}

// formatInt keeps an int kind, so it still works as a * width.
type formatInt int64

func (n formatInt) Format(state fmt.State, verb rune) {
	if verb == 's' {
		fmt.Fprintf(state, fmt.FormatString(state, verb), fmt.Sprint(int64(n)))
		return
	}
	fmt.Fprintf(state, fmt.FormatString(state, verb), int64(n))
}

type formatBigInt struct{ value *big.Int }

func (n formatBigInt) Format(state fmt.State, verb rune) {
	if verb == 's' || verb == 'q' {
		fmt.Fprintf(state, fmt.FormatString(state, verb), n.value.String())
		return
	}
	fmt.Fprintf(state, fmt.FormatString(state, verb), n.value)
}
