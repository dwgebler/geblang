package native

import (
	"fmt"
	"geblang/internal/runtime"
	"math/big"
	"strconv"
	"strings"

	yamllib "gopkg.in/yaml.v3"
)

const (
	// YAMLAliasValueLimit caps the values aliases may expand to, so a small document cannot exhaust memory.
	YAMLAliasValueLimit = 100000
	// YAMLAliasTextLimit caps the key text and long-integer digits aliases may expand to.
	YAMLAliasTextLimit = 8 << 20
	// YAMLAliasStringLimit caps the text of shared strings: parsing them is cheap, but writing the result copies every one.
	YAMLAliasStringLimit = 64 << 20
	// smallIntDigits is the most digits every int64 can hold.
	smallIntDigits = 18
)

// YAMLAliasBudget bounds what alias expansion may cost in one document.
type YAMLAliasBudget struct {
	values, textBytes, stringBytes int
	scalars                        map[*yamllib.Node]yamlAliasedScalar
}

type yamlAliasedScalar struct {
	value   runtime.Value
	cost    int
	strings int
}

// Spend charges one alias-expanded value and fails once the document exceeds YAMLAliasValueLimit.
func (b *YAMLAliasBudget) Spend() error {
	b.values++
	if b.values > YAMLAliasValueLimit {
		return fmt.Errorf("yaml: aliases expand to more than %d values", YAMLAliasValueLimit)
	}
	return nil
}

// SpendText charges alias-expanded text that is copied or converted per expansion.
func (b *YAMLAliasBudget) SpendText(n int) error {
	b.textBytes += n
	if b.textBytes > YAMLAliasTextLimit {
		return fmt.Errorf("yaml: aliases expand to more than %d MiB of mapping keys and long integers", YAMLAliasTextLimit>>20)
	}
	return nil
}

func (b *YAMLAliasBudget) spendString(n int) error {
	b.stringBytes += n
	if b.stringBytes > YAMLAliasStringLimit {
		return fmt.Errorf("yaml: aliases expand to more than %d MiB of text", YAMLAliasStringLimit>>20)
	}
	return nil
}

// YAMLScalarValue converts a scalar node; one reached through aliases is converted once and shared.
func YAMLScalarValue(node *yamllib.Node, budget *YAMLAliasBudget, inAlias bool) (runtime.Value, error) {
	if !inAlias {
		value, _, err := yamlConvertScalar(node)
		return value, err
	}
	scalar, ok := budget.scalars[node]
	if !ok {
		value, digits, err := yamlConvertScalar(node)
		if err != nil {
			return nil, err
		}
		scalar.value = value
		if digits > smallIntDigits {
			scalar.cost = digits
		}
		switch v := value.(type) {
		case runtime.String:
			scalar.strings = len(v.Value)
		case runtime.Bytes:
			scalar.strings = len(v.Value)
		}
		if budget.scalars == nil {
			budget.scalars = map[*yamllib.Node]yamlAliasedScalar{}
		}
		budget.scalars[node] = scalar
	}
	if scalar.cost > 0 {
		if err := budget.SpendText(scalar.cost); err != nil {
			return nil, err
		}
	}
	if err := budget.spendString(scalar.strings); err != nil {
		return nil, err
	}
	return scalar.value, nil
}

// yamlConvertScalar returns a scalar's value and, for a decimal integer, its digit count.
func yamlConvertScalar(node *yamllib.Node) (runtime.Value, int, error) {
	tag := node.ShortTag()
	plain := node.Style == 0
	if tag == "!!int" || plain && (tag == "!!str" || tag == "!!float") {
		if digits := yamlIntegerDigits(node.Value); digits > 0 {
			value, err := yamlInteger(node, digits)
			return value, digits, err
		}
	}
	if tag == "!!str" || plain && tag == "!!timestamp" {
		return runtime.String{Value: node.Value}, 0, nil
	}
	if plain {
		// The parser gave these tags by resolving the text, so it need not be resolved again.
		switch tag {
		case "!!null":
			return runtime.Null{}, 0, nil
		case "!!bool":
			return runtime.Bool{Value: node.Value[0] == 't' || node.Value[0] == 'T'}, 0, nil
		case "!!float":
			if value, err := strconv.ParseFloat(strings.ReplaceAll(node.Value, "_", ""), 64); err == nil {
				return runtime.Float{Value: value}, 0, nil
			}
		}
	}
	var decoded any
	if err := node.Decode(&decoded); err != nil {
		return nil, 0, err
	}
	if tag == "!!timestamp" {
		return runtime.String{Value: node.Value}, 0, nil
	}
	value, err := NativeToValue(decoded)
	return value, 0, err
}

func yamlInteger(node *yamllib.Node, digits int) (runtime.Value, error) {
	if digits > runtime.MaxNumberTextDigits {
		return nil, fmt.Errorf("yaml: line %d: number has more than %d digits", node.Line, runtime.MaxNumberTextDigits)
	}
	text := node.Value
	if len(text) > digits {
		plain := make([]byte, 0, digits+1)
		for i := 0; i < len(text); i++ {
			if text[i] != '_' {
				plain = append(plain, text[i])
			}
		}
		text = string(plain)
	}
	if digits <= smallIntDigits+1 {
		if value, err := strconv.ParseInt(text, 10, 64); err == nil {
			return runtime.NewInt64(value), nil
		}
	}
	value, ok := new(big.Int).SetString(text, 10)
	if !ok {
		return nil, fmt.Errorf("yaml: line %d: invalid integer", node.Line)
	}
	return runtime.Int{Value: value}, nil
}

// yamlIntegerDigits counts the digits of a decimal integer, where underscores are ignored; other text, including a leading zero, gives 0.
func yamlIntegerDigits(text string) int {
	i := 0
	if text != "" && (text[0] == '+' || text[0] == '-') {
		i = 1
	}
	if i >= len(text) || text[i] < '0' || text[i] > '9' {
		return 0
	}
	leadingZero := text[i] == '0'
	digits := 0
	for ; i < len(text); i++ {
		switch c := text[i]; {
		case c >= '0' && c <= '9':
			digits++
		case c != '_':
			return 0
		}
	}
	if leadingZero && digits > 1 {
		return 0
	}
	return digits
}
