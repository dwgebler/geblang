package evaluator

import (
	"bufio"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"geblang/internal/ast"
	"geblang/internal/limits"
	"geblang/internal/native"
	"geblang/internal/runtime"
	"io"
	"math/big"
	"os"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/width"
)

func secretsGetEnv(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	name, err := singleStringValue(call, args)
	if err != nil {
		return nil, err
	}
	value, ok := os.LookupEnv(name)
	if !ok {
		return runtime.Null{}, nil
	}
	return runtime.String{Value: value}, nil
}

func secretsRequireEnv(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	name, err := singleStringValue(call, args)
	if err != nil {
		return nil, err
	}
	value, ok := os.LookupEnv(name)
	if !ok {
		return nil, fmt.Errorf("required secret environment variable %s is not set", name)
	}
	return runtime.String{Value: value}, nil
}

func secretsReadFile(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	path, err := singleStringValue(call, args)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return runtime.String{Value: strings.TrimRight(string(data), "\r\n")}, nil
}

func constantTimeComparableEqual(left []byte, right []byte) bool {
	key := []byte("geblang.secrets.constantTimeEqual.v1")
	leftMAC := hmac.New(sha256.New, key)
	_, _ = leftMAC.Write(left)
	rightMAC := hmac.New(sha256.New, key)
	_, _ = rightMAC.Write(right)
	digestEqual := subtle.ConstantTimeCompare(leftMAC.Sum(nil), rightMAC.Sum(nil))
	lengthEqual := constantTimeIntEqual(len(left), len(right))
	return digestEqual&lengthEqual == 1
}

func constantTimeIntEqual(left int, right int) int {
	diff := uint64(left ^ right)
	diff |= diff >> 32
	diff |= diff >> 16
	diff |= diff >> 8
	diff |= diff >> 4
	diff |= diff >> 2
	diff |= diff >> 1
	return int((diff & 1) ^ 1)
}

func secureRandomBytes(call *ast.CallExpression, args []runtime.Value) ([]byte, error) {
	size, err := singleIntValue(call, args)
	if err != nil {
		return nil, err
	}
	if size < 0 || size > 1<<20 {
		return nil, fmt.Errorf("%s byte count out of range", call.Callee.String())
	}
	data := make([]byte, size)
	if _, err := rand.Read(data); err != nil {
		return nil, err
	}
	return data, nil
}

func secretComparableBytes(value runtime.Value) ([]byte, error) {
	switch value := value.(type) {
	case runtime.String:
		return []byte(value.Value), nil
	case runtime.Bytes:
		return value.Value, nil
	default:
		return nil, fmt.Errorf("secret comparison expects string or bytes")
	}
}

const maxSchemaDepth = 512

func schemaValidate(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 2 {
		return nil, fmt.Errorf("%s expects value and schema", call.Callee.String())
	}
	schema, ok := args[1].(runtime.Dict)
	if !ok {
		return nil, fmt.Errorf("%s schema must be dict", call.Callee.String())
	}
	errors := []runtime.Value{}
	validateValueAgainstSchema(args[0], schema, "$", &errors, 0)
	entries := map[string]runtime.DictEntry{}
	putDict(entries, "valid", runtime.Bool{Value: len(errors) == 0})
	putDict(entries, "errors", &runtime.List{Elements: errors})
	return runtime.DictFromEntries(entries, nil), nil
}

func validateValueAgainstSchema(value runtime.Value, schema runtime.Dict, path string, errors *[]runtime.Value, depth int) {
	if depth >= maxSchemaDepth {
		*errors = append(*errors, runtime.String{Value: path + ": maximum nesting depth exceeded"})
		return
	}
	if _, isNull := value.(runtime.Null); isNull {
		if nullable, ok := dictField(schema, "nullable"); ok {
			if allowed, ok := nullable.(runtime.Bool); ok && allowed.Value {
				return
			}
		}
	}
	if typeName, ok := dictStringField(schema, "type"); ok {
		if !schemaTypeMatches(value, typeName) {
			*errors = append(*errors, runtime.String{Value: path + ": expected " + typeName + ", got " + value.TypeName()})
			return
		}
	}
	validateSchemaBounds(value, schema, path, errors)
	if enumValue, ok := dictField(schema, "enum"); ok {
		if values, ok := enumValue.(*runtime.List); ok {
			found := false
			for _, allowed := range values.Elements {
				if valuesEqualSimple(value, allowed) {
					found = true
					break
				}
			}
			if !found {
				*errors = append(*errors, runtime.String{Value: path + ": value is not in enum"})
			}
		}
	}
	if propertiesValue, ok := dictField(schema, "properties"); ok {
		properties, ok := propertiesValue.(runtime.Dict)
		if !ok {
			*errors = append(*errors, runtime.String{Value: path + ": schema.properties must be dict"})
			return
		}
		object, ok := value.(runtime.Dict)
		if !ok {
			*errors = append(*errors, runtime.String{Value: path + ": expected dict for properties"})
			return
		}
		required := schemaRequiredFields(schema)
		properties.ForEachEntry(func(_ string, entry runtime.DictEntry) bool {
			key, ok := entry.Key.(runtime.String)
			if !ok {
				*errors = append(*errors, runtime.String{Value: path + ": schema property keys must be strings"})
				return true
			}
			propertySchema, ok := entry.Value.(runtime.Dict)
			if !ok {
				*errors = append(*errors, runtime.String{Value: path + "." + key.Value + ": property schema must be dict"})
				return true
			}
			propertyValue, exists := object.GetEntry(native.DictKey(key))
			if !exists {
				if required[key.Value] {
					*errors = append(*errors, runtime.String{Value: path + "." + key.Value + ": required field is missing"})
				}
				return true
			}
			validateValueAgainstSchema(propertyValue.Value, propertySchema, path+"."+key.Value, errors, depth+1)
			return true
		})
	}
	if itemsValue, ok := dictField(schema, "items"); ok {
		itemSchema, ok := itemsValue.(runtime.Dict)
		if !ok {
			*errors = append(*errors, runtime.String{Value: path + ": schema.items must be dict"})
			return
		}
		list, ok := value.(*runtime.List)
		if !ok {
			*errors = append(*errors, runtime.String{Value: path + ": expected list for items"})
			return
		}
		for i, item := range list.Elements {
			validateValueAgainstSchema(item, itemSchema, fmt.Sprintf("%s[%d]", path, i), errors, depth+1)
		}
	}
}

// validateSchemaBounds applies each bound keyword only to values of its own kind, as JSON Schema does.
func validateSchemaBounds(value runtime.Value, schema runtime.Dict, path string, errors *[]runtime.Value) {
	fail := func(message string) {
		*errors = append(*errors, runtime.String{Value: path + ": " + message})
	}
	switch v := value.(type) {
	case runtime.SmallInt, runtime.Int, runtime.Decimal, runtime.Float:
		for _, keyword := range []string{"minimum", "maximum"} {
			bound, ok := dictField(schema, keyword)
			if !ok {
				continue
			}
			cmp, err := native.NumericCompare(value, bound)
			if err != nil {
				fail("schema." + keyword + " must be a number")
				continue
			}
			if keyword == "minimum" && cmp < 0 {
				fail(value.Inspect() + " is below minimum " + bound.Inspect())
			}
			if keyword == "maximum" && cmp > 0 {
				fail(value.Inspect() + " is above maximum " + bound.Inspect())
			}
		}
	case runtime.String:
		schemaLengthBounds(utf8.RuneCountInString(v.Value), "length", "minLength", "maxLength", schema, fail)
	case *runtime.List:
		schemaLengthBounds(len(v.Elements), "item count", "minItems", "maxItems", schema, fail)
	}
}

func schemaLengthBounds(n int, what, minKey, maxKey string, schema runtime.Dict, fail func(string)) {
	for _, keyword := range []string{minKey, maxKey} {
		bound, ok := dictField(schema, keyword)
		if !ok {
			continue
		}
		limit, ok := native.AsInt64(bound)
		if !ok || limit < 0 {
			fail("schema." + keyword + " must be a non-negative int")
			continue
		}
		if keyword == minKey && int64(n) < limit {
			fail(fmt.Sprintf("%s %d is below %s %d", what, n, keyword, limit))
		}
		if keyword == maxKey && int64(n) > limit {
			fail(fmt.Sprintf("%s %d is above %s %d", what, n, keyword, limit))
		}
	}
}

func schemaTypeMatches(value runtime.Value, typeName string) bool {
	switch typeName {
	case "number":
		return value.TypeName() == "int" || value.TypeName() == "decimal" || value.TypeName() == "float"
	case "object":
		return value.TypeName() == "dict"
	case "array":
		return value.TypeName() == "list"
	default:
		return value.TypeName() == typeName
	}
}

func schemaRequiredFields(schema runtime.Dict) map[string]bool {
	required := map[string]bool{}
	value, ok := dictField(schema, "required")
	if !ok {
		return required
	}
	list, ok := value.(*runtime.List)
	if !ok {
		return required
	}
	for _, item := range list.Elements {
		if field, ok := item.(runtime.String); ok {
			required[field.Value] = true
		}
	}
	return required
}

func (e *Evaluator) serdeParse(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 2 {
		return nil, fmt.Errorf("%s expects format and text", call.Callee.String())
	}
	format, ok := args[0].(runtime.String)
	if !ok {
		return nil, fmt.Errorf("%s format must be string", call.Callee.String())
	}
	text, ok := args[1].(runtime.String)
	if !ok {
		return nil, fmt.Errorf("%s text must be string", call.Callee.String())
	}
	var (
		value    runtime.Value
		parseErr *native.ParseError
	)
	switch strings.ToLower(format.Value) {
	case "json":
		value, parseErr = native.ParseJSONText(text.Value)
	case "toml":
		value, parseErr = native.ParseTOMLText(text.Value)
	case "yaml", "yml":
		value, parseErr = native.ParseYAMLText(text.Value)
	default:
		return nil, fmt.Errorf("%s unsupported format %q", call.Callee.String(), format.Value)
	}
	if parseErr != nil {
		return nil, native.ParseFailure(parseErr)
	}
	return value, nil
}

func (e *Evaluator) serdeStringify(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 2 {
		return nil, fmt.Errorf("%s expects format and value", call.Callee.String())
	}
	format, ok := args[0].(runtime.String)
	if !ok {
		return nil, fmt.Errorf("%s format must be string", call.Callee.String())
	}
	var module string
	switch strings.ToLower(format.Value) {
	case "json":
		module = "json"
	case "toml":
		module = "toml"
	case "yaml", "yml":
		module = "yaml"
	default:
		return nil, fmt.Errorf("%s unsupported format %q", call.Callee.String(), format.Value)
	}
	return e.natives.CallKeyWith(e.callerOf(call).conversion(), native.Key(module, "stringify"), []runtime.Value{args[1]})
}

func (e *Evaluator) dotenvParse(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	text, err := singleStringValue(call, args)
	if err != nil {
		return nil, err
	}
	return dotenvParseText(text, "")
}

func (e *Evaluator) dotenvLoad(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	path, err := singleStringValue(call, args)
	if err != nil {
		return nil, err
	}
	data, ioErr := os.ReadFile(path)
	if ioErr != nil {
		return nil, fmt.Errorf("%s: %v", call.Callee.String(), ioErr)
	}
	return dotenvParseText(string(data), path)
}

func (e *Evaluator) dotenvApply(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("%s expects one dict argument", call.Callee.String())
	}
	d, ok := args[0].(runtime.Dict)
	if !ok {
		return nil, fmt.Errorf("%s argument must be a dict", call.Callee.String())
	}
	d.ForEachEntry(func(_ string, entry runtime.DictEntry) bool {
		k, ok := entry.Key.(runtime.String)
		if !ok {
			return true
		}
		v, ok := entry.Value.(runtime.String)
		if !ok {
			return true
		}
		if _, set := os.LookupEnv(k.Value); set {
			return true
		}
		os.Setenv(k.Value, v.Value)
		return true
	})
	return runtime.Null{}, nil
}

func (e *Evaluator) dotenvLoadAndApply(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	result, err := e.dotenvLoad(call, args)
	if err != nil {
		return nil, err
	}
	_, err = e.dotenvApply(call, []runtime.Value{result})
	if err != nil {
		return nil, err
	}
	return result, nil
}

func dotenvParseText(text, path string) (runtime.Value, error) {
	entries := map[string]runtime.DictEntry{}
	for i, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if rest, ok := strings.CutPrefix(line, "export"); ok && rest != "" && (rest[0] == ' ' || rest[0] == '\t') {
			line = strings.TrimSpace(rest)
		}
		eqIdx := strings.IndexByte(line, '=')
		if eqIdx < 0 {
			return nil, dotenvLineError(path, i+1, "expected KEY=VALUE")
		}
		key := strings.TrimSpace(line[:eqIdx])
		if key == "" {
			return nil, dotenvLineError(path, i+1, "empty key")
		}
		if strings.ContainsAny(key, " \t\v\f") {
			return nil, dotenvLineError(path, i+1, "invalid key")
		}
		value := dotenvParseValue(line[eqIdx+1:])
		kv := runtime.String{Value: key}
		entries[native.DictKey(kv)] = runtime.DictEntry{Key: kv, Value: runtime.String{Value: value}}
	}
	return runtime.DictFromEntries(entries, nil), nil
}

// The offending text is never echoed because .env values are often secrets.
func dotenvLineError(path string, line int, reason string) error {
	where := "dotenv: "
	if path != "" {
		where += path + ": "
	}
	return runtime.ClassifiedError{Class: "ValueError", Message: fmt.Sprintf("%sline %d: %s", where, line, reason)}
}

// Single pass so an escaped backslash is never re-read as the start of another escape.
var dotenvEscapes = strings.NewReplacer(`\\`, `\`, `\n`, "\n", `\t`, "\t", `\r`, "\r", `\"`, `"`)

func dotenvParseValue(raw string) string {
	raw = strings.TrimLeft(raw, " \t")
	if len(raw) == 0 {
		return ""
	}
	if raw[0] == '"' {
		end := strings.LastIndexByte(raw, '"')
		if end > 0 {
			return dotenvEscapes.Replace(raw[1:end])
		}
	}
	if raw[0] == '\'' {
		end := strings.LastIndexByte(raw, '\'')
		if end > 0 {
			return raw[1:end]
		}
	}
	if idx := strings.Index(raw, " #"); idx >= 0 {
		raw = raw[:idx]
	}
	return strings.TrimRight(raw, " \t")
}

func (e *Evaluator) cliPrompt(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) < 1 || len(args) > 2 {
		return nil, fmt.Errorf("%s expects prompt and optional default", call.Callee.String())
	}
	prompt, ok := args[0].(runtime.String)
	if !ok {
		return nil, fmt.Errorf("%s prompt must be string", call.Callee.String())
	}
	defaultValue := ""
	if len(args) == 2 {
		value, ok := args[1].(runtime.String)
		if !ok {
			return nil, fmt.Errorf("%s default must be string", call.Callee.String())
		}
		defaultValue = value.Value
	}
	_, _ = io.WriteString(e.promptWriter(), prompt.Value)
	line, err := e.readConsoleLine()
	if err != nil {
		return nil, err
	}
	if line == "" && len(args) == 2 {
		line = defaultValue
	}
	return runtime.String{Value: line}, nil
}

func (e *Evaluator) cliPassword(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) > 1 {
		return nil, fmt.Errorf("%s expects optional prompt", call.Callee.String())
	}
	prompt := ""
	if len(args) == 1 {
		value, ok := args[0].(runtime.String)
		if !ok {
			return nil, fmt.Errorf("%s prompt must be string", call.Callee.String())
		}
		prompt = value.Value
	}
	_, _ = io.WriteString(e.promptWriter(), prompt)
	line, err := e.readConsoleSecret()
	if err != nil {
		return nil, err
	}
	_, _ = fmt.Fprintln(e.promptWriter())
	return runtime.String{Value: line}, nil
}

func (e *Evaluator) cliConfirm(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) < 1 || len(args) > 2 {
		return nil, fmt.Errorf("%s expects prompt and optional default bool", call.Callee.String())
	}
	prompt, ok := args[0].(runtime.String)
	if !ok {
		return nil, fmt.Errorf("%s prompt must be string", call.Callee.String())
	}
	defaultValue := false
	if len(args) == 2 {
		value, ok := args[1].(runtime.Bool)
		if !ok {
			return nil, fmt.Errorf("%s default must be bool", call.Callee.String())
		}
		defaultValue = value.Value
	}
	for {
		_, _ = io.WriteString(e.promptWriter(), prompt.Value)
		line, eof, err := e.input.readLine()
		if err != nil {
			return nil, err
		}
		if eof {
			return nil, runtime.ClassifiedError{Class: "IOError", Message: "cli.confirm: input ended"}
		}
		answer := strings.ToLower(strings.TrimSpace(line))
		if answer == "" {
			return runtime.Bool{Value: defaultValue}, nil
		}
		switch answer {
		case "y", "yes", "true", "1":
			return runtime.Bool{Value: true}, nil
		case "n", "no", "false", "0":
			return runtime.Bool{Value: false}, nil
		}
		_, _ = fmt.Fprintln(e.promptWriter(), "Please answer yes or no.")
	}
}

func (e *Evaluator) cliChoose(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) < 2 || len(args) > 3 {
		return nil, fmt.Errorf("%s expects prompt, options list, and optional default index", call.Callee.String())
	}
	prompt, ok := args[0].(runtime.String)
	if !ok {
		return nil, fmt.Errorf("%s prompt must be string", call.Callee.String())
	}
	options, ok := args[1].(*runtime.List)
	if !ok {
		return nil, fmt.Errorf("%s options must be list<string>", call.Callee.String())
	}
	choices := make([]string, 0, len(options.Elements))
	for _, option := range options.Elements {
		value, ok := option.(runtime.String)
		if !ok {
			return nil, fmt.Errorf("%s options must be list<string>", call.Callee.String())
		}
		choices = append(choices, value.Value)
	}
	if len(choices) == 0 {
		return nil, fmt.Errorf("%s options must not be empty", call.Callee.String())
	}
	defaultIndex := int64(-1)
	if len(args) == 3 && args[2] != (runtime.Null{}) {
		bi, ok := native.IntValueToBigInt(args[2])
		if !ok || !bi.IsInt64() {
			return nil, fmt.Errorf("%s default index must be int", call.Callee.String())
		}
		defaultIndex = bi.Int64()
		if defaultIndex < 0 || defaultIndex >= int64(len(choices)) {
			return nil, fmt.Errorf("%s default index out of range", call.Callee.String())
		}
	}
	_, _ = io.WriteString(e.promptWriter(), prompt.Value)
	for i, choice := range choices {
		_, _ = fmt.Fprintf(e.promptWriter(), "\n  %d) %s", i+1, choice)
	}
	_, _ = io.WriteString(e.promptWriter(), "\n> ")
	for {
		line, eof, err := e.input.readLine()
		if err != nil {
			return nil, err
		}
		if eof {
			return nil, runtime.ClassifiedError{Class: "IOError", Message: "cli.choose: input ended"}
		}
		line = strings.TrimSpace(line)
		if line == "" && defaultIndex >= 0 {
			return runtime.String{Value: choices[defaultIndex]}, nil
		}
		index, err := strconv.ParseInt(line, 10, 64)
		if err == nil && index >= 1 && index <= int64(len(choices)) {
			return runtime.String{Value: choices[index-1]}, nil
		}
		for _, choice := range choices {
			if strings.EqualFold(choice, line) {
				return runtime.String{Value: choice}, nil
			}
		}
		_, _ = fmt.Fprint(e.promptWriter(), "Please enter a listed choice or its number.\n> ")
	}
}

// cliMultiChoose presents a checkbox list and returns the selected
// options. On a TTY it runs an arrow-key UI (up/down or j/k move, space
// toggles, a toggles all, enter confirms, ctrl-c/q cancels); otherwise
// it falls back to numbered comma-separated input so piped / non-
// interactive use still works.
func (e *Evaluator) cliMultiChoose(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) < 2 || len(args) > 3 {
		return nil, fmt.Errorf("%s expects prompt, options list, and optional preselected index list", call.Callee.String())
	}
	prompt, ok := args[0].(runtime.String)
	if !ok {
		return nil, fmt.Errorf("%s prompt must be string", call.Callee.String())
	}
	options, ok := args[1].(*runtime.List)
	if !ok {
		return nil, fmt.Errorf("%s options must be list<string>", call.Callee.String())
	}
	choices := make([]string, 0, len(options.Elements))
	for _, option := range options.Elements {
		value, ok := option.(runtime.String)
		if !ok {
			return nil, fmt.Errorf("%s options must be list<string>", call.Callee.String())
		}
		choices = append(choices, value.Value)
	}
	if len(choices) == 0 {
		return nil, fmt.Errorf("%s options must not be empty", call.Callee.String())
	}
	checked := make([]bool, len(choices))
	if len(args) == 3 {
		pre, ok := args[2].(*runtime.List)
		if !ok {
			return nil, fmt.Errorf("%s preselected must be list<int>", call.Callee.String())
		}
		for _, p := range pre.Elements {
			bi, ok := native.IntValueToBigInt(p)
			if !ok || !bi.IsInt64() {
				return nil, fmt.Errorf("%s preselected must be list<int>", call.Callee.String())
			}
			if i := bi.Int64(); i >= 0 && i < int64(len(checked)) {
				checked[i] = true
			}
		}
	}
	selected, err := e.runMultiChoose(prompt.Value, choices, checked)
	if err != nil {
		return nil, err
	}
	elements := make([]runtime.Value, 0, len(selected))
	for _, s := range selected {
		elements = append(elements, runtime.String{Value: s})
	}
	return &runtime.List{Elements: elements, ElementTypes: []string{"string"}}, nil
}

type tuiKey int

const (
	keyNone tuiKey = iota
	keyUp
	keyDown
	keyToggle
	keyToggleAll
	keyConfirm
	keyCancel
)

type multiChooseState struct {
	cursor  int
	checked []bool
	done    bool
	cancel  bool
}

func (s *multiChooseState) apply(k tuiKey) {
	n := len(s.checked)
	if n == 0 {
		return
	}
	switch k {
	case keyUp:
		s.cursor = (s.cursor - 1 + n) % n
	case keyDown:
		s.cursor = (s.cursor + 1) % n
	case keyToggle:
		s.checked[s.cursor] = !s.checked[s.cursor]
	case keyToggleAll:
		all := true
		for _, c := range s.checked {
			if !c {
				all = false
				break
			}
		}
		for i := range s.checked {
			s.checked[i] = !all
		}
	case keyConfirm:
		s.done = true
	case keyCancel:
		s.cancel = true
	}
}

func selectedChoices(choices []string, checked []bool) []string {
	out := []string{}
	for i, c := range checked {
		if c {
			out = append(out, choices[i])
		}
	}
	return out
}

func (e *Evaluator) runMultiChoose(label string, choices []string, checked []bool) ([]string, error) {
	state := e.input.state()
	if state.terminal != nil && !*state.terminal {
		return e.multiChooseFallback(label, choices, checked)
	}
	if state.keys {
		return e.multiChooseLoop(label, choices, checked, e.input)
	}
	file, ok := state.source.(*os.File)
	if !ok {
		if state.terminal != nil && *state.terminal {
			return e.multiChooseLoop(label, choices, checked, e.input)
		}
		return e.multiChooseFallback(label, choices, checked)
	}
	restore, err := enterRawMode(int(file.Fd()))
	if err != nil {
		return e.multiChooseFallback(label, choices, checked)
	}
	defer restore()
	limits.OnExit(restore)
	return e.multiChooseLoop(label, choices, checked, e.input)
}

func (e *Evaluator) multiChooseLoop(label string, choices []string, checked []bool, in *consoleInput) ([]string, error) {
	state := &multiChooseState{checked: checked}
	e.renderMultiChoose(label, choices, state, false)
	for {
		key, err := in.readKey()
		if err == io.EOF {
			// Input exhausted (ctrl-d or end of injected stream): confirm.
			break
		}
		if err != nil {
			return nil, err
		}
		state.apply(key)
		if state.cancel {
			_, _ = fmt.Fprintln(e.promptWriter())
			return nil, fmt.Errorf("cli.multiChoose: cancelled")
		}
		if state.done {
			break
		}
		e.renderMultiChoose(label, choices, state, true)
	}
	_, _ = fmt.Fprintln(e.promptWriter())
	return selectedChoices(choices, state.checked), nil
}

func readTUIKey(in *bufio.Reader) (tuiKey, error) {
	b, err := in.ReadByte()
	if err != nil {
		return keyNone, err
	}
	switch b {
	case 0x03, 'q', 'Q':
		return keyCancel, nil
	case '\r', '\n':
		return keyConfirm, nil
	case ' ':
		return keyToggle, nil
	case 'a', 'A':
		return keyToggleAll, nil
	case 'k', 'K':
		return keyUp, nil
	case 'j', 'J':
		return keyDown, nil
	case 0x1b:
		if b2, err := in.ReadByte(); err == nil && b2 == '[' {
			if b3, err := in.ReadByte(); err == nil {
				switch b3 {
				case 'A':
					return keyUp, nil
				case 'B':
					return keyDown, nil
				}
			}
		}
	}
	return keyNone, nil
}

func (e *Evaluator) renderMultiChoose(label string, choices []string, s *multiChooseState, redraw bool) {
	if redraw {
		// Move the cursor back up to the first option row to repaint.
		_, _ = fmt.Fprintf(e.promptWriter(), "\x1b[%dA", len(choices))
	} else {
		_, _ = fmt.Fprintf(e.promptWriter(), "%s (up/down move, space toggles, enter confirms)\n", label)
	}
	for i, choice := range choices {
		box := "[ ]"
		if s.checked[i] {
			box = "[x]"
		}
		if i == s.cursor {
			_, _ = fmt.Fprintf(e.promptWriter(), "\x1b[2K\x1b[7m> %s %s\x1b[0m\n", box, choice)
		} else {
			_, _ = fmt.Fprintf(e.promptWriter(), "\x1b[2K  %s %s\n", box, choice)
		}
	}
}

func (e *Evaluator) multiChooseFallback(label string, choices []string, checked []bool) ([]string, error) {
	_, _ = io.WriteString(e.promptWriter(), label)
	for i, choice := range choices {
		mark := " "
		if checked[i] {
			mark = "x"
		}
		_, _ = fmt.Fprintf(e.promptWriter(), "\n  %d) [%s] %s", i+1, mark, choice)
	}
	_, _ = io.WriteString(e.promptWriter(), "\nSelect (comma-separated numbers; blank keeps current): ")
	line, err := e.readConsoleLine()
	if err != nil {
		return nil, err
	}
	line = strings.TrimSpace(line)
	if line == "" {
		return selectedChoices(choices, checked), nil
	}
	result := make([]bool, len(choices))
	for _, part := range strings.Split(line, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if idx, err := strconv.ParseInt(part, 10, 64); err == nil && idx >= 1 && idx <= int64(len(choices)) {
			result[idx-1] = true
			continue
		}
		for i, choice := range choices {
			if strings.EqualFold(choice, part) {
				result[i] = true
			}
		}
	}
	return selectedChoices(choices, result), nil
}

// ioWithStdin runs the body callable with console input served from the
// given string instead of real stdin, restoring the previous source
// afterwards. Lets tests drive interactive prompts (line input or raw
// key sequences) deterministically.
func (e *Evaluator) ioWithStdin(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 2 {
		return nil, fmt.Errorf("%s expects an input string and a callable body", call.Callee.String())
	}
	input, ok := args[0].(runtime.String)
	if !ok {
		return nil, fmt.Errorf("%s input must be string", call.Callee.String())
	}
	restore := e.input.redirect(strings.NewReader(input.Value), true, true)
	defer restore()
	return e.callerOf(call).call(args[1], []runtime.Value{})
}

// promptWriter is where interactive prompt / UI rendering goes. With
// injected input (io.withStdin) it is discarded so scripted prompts do
// not pollute output; this runs on the evaluator on both backends, so
// io.println (which does not use it) is unaffected and parity holds.
func (e *Evaluator) promptWriter() io.Writer {
	if e.input.state().quiet {
		return io.Discard
	}
	return e.stdout
}

func (e *Evaluator) readConsoleSecret() (string, error) {
	state := e.input.state()
	file, ok := state.source.(*os.File)
	if state.keys || !ok || (state.terminal != nil && !*state.terminal) {
		return e.readConsoleLine()
	}
	restore, err := disableEcho(int(file.Fd()))
	if err != nil {
		return e.readConsoleLine()
	}
	defer restore()
	limits.OnExit(restore)
	return e.readConsoleLine()
}

func cliStyle(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 2 {
		return nil, fmt.Errorf("%s expects text and style options", call.Callee.String())
	}
	text, ok := args[0].(runtime.String)
	if !ok {
		return nil, fmt.Errorf("%s text must be string", call.Callee.String())
	}
	codes, err := ansiStyleCodes(args[1])
	if err != nil {
		return nil, runtime.ClassifiedError{Class: "ValueError", Message: "cli.style: " + err.Error()}
	}
	if len(codes) == 0 {
		return text, nil
	}
	return runtime.String{Value: "\x1b[" + strings.Join(codes, ";") + "m" + text.Value + "\x1b[0m"}, nil
}

var ansiFlagCodes = []struct{ key, code string }{
	{"bold", "1"}, {"dim", "2"}, {"italic", "3"}, {"underline", "4"}, {"inverse", "7"},
}

func ansiStyleCodes(value runtime.Value) ([]string, error) {
	switch value := value.(type) {
	case runtime.String:
		return ansiNamedStyle(value.Value)
	case runtime.Dict:
		if err := ansiCheckStyleKeys(value); err != nil {
			return nil, err
		}
		codes := []string{}
		for _, flag := range ansiFlagCodes {
			raw, ok := dictField(value, flag.key)
			if !ok {
				continue
			}
			on, isBool := raw.(runtime.Bool)
			if !isBool {
				return nil, fmt.Errorf("style option %q must be a bool, got %s", flag.key, raw.TypeName())
			}
			if on.Value {
				codes = append(codes, flag.code)
			}
		}
		for _, layer := range []struct {
			key        string
			background bool
		}{{"fg", false}, {"bg", true}} {
			if raw, ok := dictField(value, layer.key); ok {
				code, err := ansiColorValue(raw, layer.background)
				if err != nil {
					return nil, err
				}
				codes = append(codes, code)
			}
		}
		return codes, nil
	default:
		return nil, fmt.Errorf("style options must be string or dict")
	}
}

func ansiCheckStyleKeys(options runtime.Dict) error {
	var bad error
	options.ForEachEntry(func(_ string, entry runtime.DictEntry) bool {
		key, ok := entry.Key.(runtime.String)
		if !ok {
			bad = fmt.Errorf("style option keys must be strings, got %s", entry.Key.TypeName())
			return false
		}
		switch key.Value {
		case "fg", "bg", "bold", "dim", "italic", "underline", "inverse":
			return true
		}
		bad = fmt.Errorf("unknown style option %q", key.Value)
		return false
	})
	return bad
}

func ansiNamedStyle(name string) ([]string, error) {
	if code, err := ansiColorName(name, false); err == nil {
		return []string{code}, nil
	}
	switch strings.ToLower(name) {
	case "bold":
		return []string{"1"}, nil
	case "dim":
		return []string{"2"}, nil
	case "italic":
		return []string{"3"}, nil
	case "underline":
		return []string{"4"}, nil
	case "inverse":
		return []string{"7"}, nil
	case "reset", "plain", "":
		return nil, nil
	default:
		return nil, fmt.Errorf("unknown style %q", name)
	}
}

// ansiColorValue maps a colour name, a 256-colour palette index or a #rrggbb string to its SGR parameters.
func ansiColorValue(value runtime.Value, background bool) (string, error) {
	layer, extended := "foreground", "38"
	if background {
		layer, extended = "background", "48"
	}
	if native.IsInt(value) {
		index, ok := native.AsInt64(value)
		if !ok || index < 0 || index > 255 {
			return "", fmt.Errorf("%s color %s is outside the 0-255 palette", layer, value.Inspect())
		}
		return fmt.Sprintf("%s;5;%d", extended, index), nil
	}
	text, ok := value.(runtime.String)
	if !ok {
		return "", fmt.Errorf("%s color must be a name, a 0-255 palette index or \"#rrggbb\", got %s", layer, value.TypeName())
	}
	if strings.HasPrefix(text.Value, "#") {
		rgb, err := hex.DecodeString(text.Value[1:])
		if err != nil || len(rgb) != 3 {
			return "", fmt.Errorf("%s color %q is not a #rrggbb value", layer, text.Value)
		}
		return fmt.Sprintf("%s;2;%d;%d;%d", extended, rgb[0], rgb[1], rgb[2]), nil
	}
	return ansiColorName(text.Value, background)
}

func ansiColorName(name string, background bool) (string, error) {
	base, layer := 30, "foreground"
	if background {
		base, layer = 40, "background"
	}
	colors := map[string]int{
		"black": 0, "red": 1, "green": 2, "yellow": 3,
		"blue": 4, "magenta": 5, "cyan": 6, "white": 7, "default": 9,
	}
	index, ok := colors[strings.ToLower(name)]
	if !ok {
		return "", fmt.Errorf("unknown %s color %q", layer, name)
	}
	return strconv.Itoa(base + index), nil
}

func truthyDictBool(dict runtime.Dict, key string) bool {
	value, ok := dictField(dict, key)
	if !ok {
		return false
	}
	boolValue, ok := value.(runtime.Bool)
	return ok && boolValue.Value
}

func cliStripANSI(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	text, err := singleStringValue(call, args)
	if err != nil {
		return nil, err
	}
	return runtime.String{Value: stripANSI(text)}, nil
}

func stripANSI(text string) string {
	var out strings.Builder
	inEscape := false
	for i := 0; i < len(text); i++ {
		ch := text[i]
		if inEscape {
			if ch >= '@' && ch <= '~' {
				inEscape = false
			}
			continue
		}
		if ch == 0x1b && i+1 < len(text) && text[i+1] == '[' {
			inEscape = true
			i++
			continue
		}
		out.WriteByte(ch)
	}
	return out.String()
}

func cliTable(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) < 1 || len(args) > 2 {
		return nil, fmt.Errorf("%s expects rows and optional options", call.Callee.String())
	}
	rows, ok := args[0].(*runtime.List)
	if !ok {
		return nil, fmt.Errorf("%s rows must be list", call.Callee.String())
	}
	columns := []string{}
	headers := []string{}
	separator := "  "
	if len(args) == 2 {
		switch opts := args[1].(type) {
		case *runtime.List:
			/* Backwards-compatible legacy form: bare list of header
			 * strings. Columns are inferred from the row dict keys. */
			for _, header := range opts.Elements {
				value, ok := header.(runtime.String)
				if !ok {
					return nil, fmt.Errorf("%s headers must be list<string>", call.Callee.String())
				}
				headers = append(headers, value.Value)
			}
			columns = append([]string(nil), headers...)
		case runtime.Dict:
			/* Documented form: an options dict with `columns`,
			 * `headers`, `separator`. All keys are optional. */
			if value, ok := dictField(opts, "columns"); ok {
				list, ok := value.(*runtime.List)
				if !ok {
					return nil, fmt.Errorf("%s options.columns must be list<string>", call.Callee.String())
				}
				for _, item := range list.Elements {
					s, ok := item.(runtime.String)
					if !ok {
						return nil, fmt.Errorf("%s options.columns must be list<string>", call.Callee.String())
					}
					columns = append(columns, s.Value)
				}
			}
			if value, ok := dictField(opts, "headers"); ok {
				list, ok := value.(*runtime.List)
				if !ok {
					return nil, fmt.Errorf("%s options.headers must be list<string>", call.Callee.String())
				}
				for _, item := range list.Elements {
					s, ok := item.(runtime.String)
					if !ok {
						return nil, fmt.Errorf("%s options.headers must be list<string>", call.Callee.String())
					}
					headers = append(headers, s.Value)
				}
			}
			if value, ok := dictField(opts, "separator"); ok {
				s, ok := value.(runtime.String)
				if !ok {
					return nil, fmt.Errorf("%s options.separator must be string", call.Callee.String())
				}
				separator = s.Value
			}
		default:
			return nil, fmt.Errorf("%s second argument must be list<string> or options dict", call.Callee.String())
		}
	}
	tableRows, inferred, err := cliTableRows(rows, columns)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", call.Callee.String(), err)
	}
	if len(columns) == 0 {
		columns = inferred
	}
	if len(headers) == 0 {
		headers = columns
	}
	return runtime.String{Value: renderTableWithSeparator(headers, tableRows, separator)}, nil
}

// cliSpinnerFrames are the unicode spinner phases used by
// cli.Spinner. Falls back to ASCII when stderr is not a TTY.
var cliSpinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

// cliSpinnerTick renders one frame of an ANSI spinner to stderr.
// Args: (frameIndex: int, message: string). Returns the next frame
// index. The Geblang stdlib wrapper holds the index field and calls
// this on each .tick().
func (e *Evaluator) cliSpinnerTick(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 2 {
		return nil, fmt.Errorf("%s expects (frameIndex, message)", call.Callee.String())
	}
	idx, ok := native.AsInt64(args[0])
	if !ok {
		return nil, fmt.Errorf("%s frameIndex must be int", call.Callee.String())
	}
	msg, ok := args[1].(runtime.String)
	if !ok {
		return nil, fmt.Errorf("%s message must be string", call.Callee.String())
	}
	frame := cliSpinnerFrames[int(idx)%len(cliSpinnerFrames)]
	_, _ = fmt.Fprintf(e.stderr, "\r%s %s", frame, msg.Value)
	return runtime.NewInt64((idx + 1) % int64(len(cliSpinnerFrames))), nil
}

// cliSpinnerStop clears the spinner line.
func (e *Evaluator) cliSpinnerStop(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) > 1 {
		return nil, fmt.Errorf("%s expects (finalMessage?)", call.Callee.String())
	}
	final := ""
	if len(args) == 1 {
		s, ok := args[0].(runtime.String)
		if !ok {
			return nil, fmt.Errorf("%s finalMessage must be string", call.Callee.String())
		}
		final = s.Value
	}
	_, _ = fmt.Fprint(e.stderr, "\r\x1b[2K")
	if final != "" {
		_, _ = fmt.Fprintln(e.stderr, final)
	}
	return runtime.Null{}, nil
}

// cliProgressRender draws an ANSI progress bar to stderr.
// Args: (current: int, total: int, width: int = 30, label: string = "").
// Renders [#####-----] 50% (5/10) label.
func (e *Evaluator) cliProgressRender(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) < 2 || len(args) > 4 {
		return nil, fmt.Errorf("%s expects (current, total, width?, label?)", call.Callee.String())
	}
	current, ok := native.AsInt64(args[0])
	if !ok {
		return nil, fmt.Errorf("%s current must be int", call.Callee.String())
	}
	total, ok := native.AsInt64(args[1])
	if !ok {
		return nil, fmt.Errorf("%s total must be int", call.Callee.String())
	}
	width := int64(30)
	if len(args) >= 3 {
		n, ok := native.AsInt64(args[2])
		if !ok {
			return nil, fmt.Errorf("%s width must be int", call.Callee.String())
		}
		width = n
	}
	label := ""
	if len(args) == 4 {
		s, ok := args[3].(runtime.String)
		if !ok {
			return nil, fmt.Errorf("%s label must be string", call.Callee.String())
		}
		label = s.Value
	}
	if width < 1 || width > 1000 {
		return nil, runtime.ClassifiedError{Class: "ValueError", Message: "cli.progressRender width must be in 1..1000"}
	}
	if total <= 0 {
		total = 1
	}
	if current < 0 {
		current = 0
	}
	if current > total {
		current = total
	}
	// Scale before division without overflowing large task counts.
	scaled := func(scale int64) int {
		n := new(big.Int).Mul(big.NewInt(scale), big.NewInt(current))
		return int(n.Quo(n, big.NewInt(total)).Int64())
	}
	filled := scaled(width)
	pct := scaled(100)
	bar := strings.Repeat("#", filled) + strings.Repeat("-", int(width)-filled)
	line := fmt.Sprintf("\r[%s] %d%% (%d/%d)", bar, pct, current, total)
	if label != "" {
		line += " " + label
	}
	_, _ = fmt.Fprint(e.stderr, line)
	return runtime.Null{}, nil
}

// cliProgressFinish clears the progress line and optionally prints
// a final message.
func (e *Evaluator) cliProgressFinish(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) > 1 {
		return nil, fmt.Errorf("%s expects (finalMessage?)", call.Callee.String())
	}
	final := ""
	if len(args) == 1 {
		s, ok := args[0].(runtime.String)
		if !ok {
			return nil, fmt.Errorf("%s finalMessage must be string", call.Callee.String())
		}
		final = s.Value
	}
	_, _ = fmt.Fprint(e.stderr, "\r\x1b[2K")
	if final != "" {
		_, _ = fmt.Fprintln(e.stderr, final)
	}
	return runtime.Null{}, nil
}

func cliTableRows(rows *runtime.List, headers []string) ([][]string, []string, error) {
	out := [][]string{}
	inferred := append([]string(nil), headers...)
	for _, row := range rows.Elements {
		switch row := row.(type) {
		case runtime.Dict:
			if len(inferred) == 0 {
				row.ForEachEntry(func(_ string, entry runtime.DictEntry) bool {
					if key, ok := entry.Key.(runtime.String); ok {
						inferred = append(inferred, key.Value)
					}
					return true
				})
				sort.Strings(inferred)
			}
			values := make([]string, len(inferred))
			for i, header := range inferred {
				if value, ok := dictField(row, header); ok {
					values[i] = value.Inspect()
				}
			}
			out = append(out, values)
		case *runtime.List:
			values := make([]string, len(row.Elements))
			for i, value := range row.Elements {
				values[i] = value.Inspect()
			}
			out = append(out, values)
		default:
			return nil, nil, fmt.Errorf("row must be dict or list, got %s", row.TypeName())
		}
	}
	return out, inferred, nil
}

func renderTable(headers []string, rows [][]string) string {
	return renderTableWithSeparator(headers, rows, "  ")
}

func renderTableWithSeparator(headers []string, rows [][]string, separator string) string {
	return renderTableAligned(headers, rows, separator, nil)
}

func renderTableAligned(headers []string, rows [][]string, separator string, aligns []string) string {
	widths := []int{}
	if len(headers) > 0 {
		widths = make([]int, len(headers))
		for i, header := range headers {
			widths[i] = displayWidth(header)
		}
	}
	for _, row := range rows {
		if len(row) > len(widths) {
			widths = append(widths, make([]int, len(row)-len(widths))...)
		}
		for i, value := range row {
			if w := displayWidth(value); w > widths[i] {
				widths[i] = w
			}
		}
	}
	var out strings.Builder
	if len(headers) > 0 {
		writeTableRowAligned(&out, headers, widths, separator, aligns)
		dashes := make([]string, len(widths))
		for i, width := range widths {
			dashes[i] = strings.Repeat("-", width)
		}
		writeTableRow(&out, dashes, widths, separator)
	}
	for _, row := range rows {
		writeTableRowAligned(&out, row, widths, separator, aligns)
	}
	return strings.TrimRight(out.String(), "\n")
}

// displayWidth is the terminal column count of text, ignoring ANSI escapes.
func displayWidth(text string) int {
	cols := 0
	for _, r := range stripANSI(text) {
		switch {
		case unicode.Is(unicode.Mn, r), unicode.Is(unicode.Me, r), unicode.Is(unicode.Cf, r):
		case isWideRune(r):
			cols += 2
		default:
			cols++
		}
	}
	return cols
}

func isWideRune(r rune) bool {
	kind := width.LookupRune(r).Kind()
	return kind == width.EastAsianWide || kind == width.EastAsianFullwidth
}

func writeTableRow(out *strings.Builder, row []string, widths []int, separator string) {
	writeTableRowAligned(out, row, widths, separator, nil)
}

func writeTableRowAligned(out *strings.Builder, row []string, widths []int, separator string, aligns []string) {
	for i, width := range widths {
		if i > 0 {
			out.WriteString(separator)
		}
		value := ""
		if i < len(row) {
			value = row[i]
		}
		pad := width - displayWidth(value)
		left := 0
		if i < len(aligns) {
			if aligns[i] == "right" {
				left = pad
			}
			if aligns[i] == "center" {
				left = pad / 2
			}
		}
		out.WriteString(strings.Repeat(" ", left))
		out.WriteString(value)
		out.WriteString(strings.Repeat(" ", pad-left))
	}
	out.WriteByte('\n')
}
