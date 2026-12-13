package runtime

import (
	"math"
	"math/big"
	"strings"

	"geblang/internal/ast"
	"geblang/internal/parser"
)

// IntWidensTo is the numeric type an int value converts to in a slot of type ref, or "" when it stays an int.
func IntWidensTo(ref *ast.TypeRef) string {
	switch to := ast.IntegerLiteralTarget(ref); to {
	case "decimal", "float":
		return to
	}
	return ""
}

// IntWidensToName is IntWidensTo for a written type name.
func IntWidensToName(name string) string {
	lower := strings.ToLower(strings.TrimPrefix(name, "?"))
	if lower == "decimal" || lower == "float" {
		return lower
	}
	if !strings.ContainsAny(name, "|") {
		return ""
	}
	ref, err := parser.ParseTypeRef(name)
	if err != nil {
		return ""
	}
	return IntWidensTo(ref)
}

// WidenInt converts an int value to decimal or float; ok is false when value is not an int.
func WidenInt(value Value, to string) (Value, bool) {
	if to != "decimal" && to != "float" {
		return value, false
	}
	var n *big.Int
	switch v := value.(type) {
	case SmallInt:
		if to == "float" {
			return Float{Value: float64(v.Value)}, true
		}
		return Decimal{Value: new(big.Rat).SetInt64(v.Value)}, true
	case Int:
		n = v.Value
	default:
		return value, false
	}
	if to == "float" {
		f, _ := new(big.Float).SetInt(n).Float64()
		if math.IsInf(f, 0) {
			return value, false
		}
		return Float{Value: f}, true
	}
	return Decimal{Value: new(big.Rat).SetInt(n)}, true
}

// CanWidenInt reports whether value is an int that converts to the given numeric type.
func CanWidenInt(value Value, to string) bool {
	_, ok := WidenInt(value, to)
	return ok
}
