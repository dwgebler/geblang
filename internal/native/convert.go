package native

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unsafe"

	"geblang/internal/runtime"

	tomllib "github.com/BurntSushi/toml"
	yamllib "gopkg.in/yaml.v3"
)

// InstanceInvokerFunc is the callback shape each backend installs so
// native code (convert.go etc.) can dispatch a method on a class
// instance. False return means the class has no such method.
type InstanceInvokerFunc func(instance *runtime.Instance, method string, args []runtime.Value) (runtime.Value, bool, error)

// ClassDeserializerFunc is the callback shape each backend installs
// to turn a parsed value into a class instance.
type ClassDeserializerFunc func(class runtime.Value, value runtime.Value) (runtime.Value, error)

// ClassFieldInfo is a field's declared type and the class that declares it, whose module scopes the type's names.
type ClassFieldInfo struct {
	Name      string
	Type      string
	Declaring runtime.Value
}

// TypeResolver resolves a type name as written in the declaring class's module to a class or an enum.
type TypeResolver func(declaring runtime.Value, name string) (runtime.Value, *runtime.EnumDef)

type ClassFieldsFunc func(class runtime.Value) ([]ClassFieldInfo, error)

// ConversionContext carries the active backend's serialize/deserialize callbacks; each backend builds its own and threads it through the convert ops, so concurrent backends never cross-dispatch and no partially built VM is published.
type ConversionContext struct {
	InstanceInvoker   InstanceInvokerFunc
	ClassDeserializer ClassDeserializerFunc
	ClassFields       ClassFieldsFunc
	ResolveType       TypeResolver
	StreamWriter      func(runtime.Value, []byte) (int, error)
	CopyHooks         *runtime.CopyHooks
	// SortKeys writes dict keys in sorted order instead of insertion order.
	SortKeys   bool
	jsonStream *jsonStreamState
	jsonPath   []unsafe.Pointer
}

const maxJSONDepth = 512

// GuardNesting refuses a cycle or a value nested deeper than maxJSONDepth before a converter recurses into it.
func GuardNesting(ctx ConversionContext, value runtime.Value, label string) (ConversionContext, error) {
	if !isJSONContainer(value) {
		return ctx, nil
	}
	return descend(ctx, value, label)
}

// isJSONContainer spares scalars the context copy of a jsonDescend call.
func isJSONContainer(value runtime.Value) bool {
	switch value.(type) {
	case *runtime.List, runtime.Dict, *runtime.Instance:
		return true
	}
	return false
}

// Track ancestors, not all visited values: repeated sibling aliases are valid JSON.
func jsonDescend(ctx ConversionContext, value runtime.Value) (ConversionContext, error) {
	return descend(ctx, value, "json")
}

func descend(ctx ConversionContext, value runtime.Value, label string) (ConversionContext, error) {
	identity, container := runtime.ContainerIdentity(value)
	if !container {
		return ctx, nil
	}
	if len(ctx.jsonPath) >= maxJSONDepth {
		return ctx, fmt.Errorf("%s: maximum nesting depth exceeded", label)
	}
	// A nil identity is an empty literal dict, which cannot contain its ancestor.
	if identity != nil {
		for _, ancestor := range ctx.jsonPath {
			if ancestor == identity {
				return ctx, fmt.Errorf("%s: cyclic value", label)
			}
		}
	}
	if ctx.jsonPath == nil {
		ctx.jsonPath = make([]unsafe.Pointer, 0, 16)
	}
	ctx.jsonPath = append(ctx.jsonPath, identity)
	return ctx, nil
}

func invokeInstanceSerialize(ctx ConversionContext, instance *runtime.Instance) (runtime.Value, bool, error) {
	if ctx.InstanceInvoker == nil {
		return nil, false, nil
	}
	if result, ok, err := ctx.InstanceInvoker(instance, "__serialize", nil); ok || err != nil {
		return result, ok, err
	}
	return ctx.InstanceInvoker(instance, "__serialize__", nil)
}

// instanceToSerializable prefers __serialize, else dumps public fields; recurse converts contained values via the caller's ctx converter.
func instanceToSerializable(ctx ConversionContext, instance *runtime.Instance, recurse func(runtime.Value) (any, error)) (any, error) {
	if instance == nil {
		return nil, nil
	}
	if value, called, err := invokeInstanceSerialize(ctx, instance); err != nil {
		return nil, err
	} else if called {
		return recurse(value)
	}
	out := map[string]any{}
	fields := instance.SnapshotFields()
	names := make([]string, 0, len(fields))
	for name := range fields {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if strings.HasPrefix(name, "_") {
			continue
		}
		converted, err := recurse(fields[name])
		if err != nil {
			return nil, err
		}
		out[name] = converted
	}
	return out, nil
}

// DictKey returns the canonical map key string for a runtime.Value used as a dict key.
// DictKey single-byte type prefixes. Distinct type tags so different
// runtime values never produce the same map-key string. Short
// prefixes (1 byte vs the previous 7-byte "string:" form) cut per-key
// allocation cost and shrink the live byte count walked by the map's
// hash function on every dict operation.
const (
	dictKeyPrefixNull    = "n"
	dictKeyPrefixBoolT   = "b1"
	dictKeyPrefixBoolF   = "b0"
	dictKeyPrefixInt     = "i"
	dictKeyPrefixDecimal = "d"
	dictKeyPrefixFloat   = "f"
	dictKeyPrefixString  = runtime.DictStringKeyPrefix
	dictKeyPrefixBytes   = "y"
	dictKeyPrefixList    = "L"
	dictKeyPrefixSet     = "S"
	dictKeyPrefixDict    = "D"
	dictKeyPrefixRange   = "r"
	dictKeyPrefixFrozen  = "O"
	dictKeyPrefixEnum    = "E"
	dictKeyPrefixCycle   = "^"
)

// LookupDictEntry keeps transient string keys out of the heap.
func LookupDictEntry(dict runtime.Dict, key runtime.Value) (runtime.DictEntry, bool) {
	if text, ok := key.(runtime.String); ok {
		return dict.GetStringEntry(text.Value)
	}
	return dict.GetEntry(DictKey(key))
}

func DictKey(value runtime.Value) string {
	key, _ := guardedDictKey(value)
	return key
}

// CyclicKeyMessage is the error both backends raise when a value that contains itself is stored as a key.
const CyclicKeyMessage = "cannot use a value that contains itself as a dict key or set element"

// DictKeyChecked is DictKey for stores: a value that contains itself has no key.
func DictKeyChecked(value runtime.Value) (string, error) {
	key, err := guardedDictKey(value)
	if err != nil {
		return "", err
	}
	return key, nil
}

func guardedDictKey(value runtime.Value) (string, error) {
	switch value.(type) {
	case *runtime.List, runtime.Dict, runtime.EnumVariant, *runtime.Instance:
		var k cycleKeyer
		key := k.key(value)
		if k.tooDeep {
			return key, runtime.ErrValueTooDeep
		}
		if k.cyclic {
			return key, runtime.ClassifiedError{Class: "ValueError", Message: CyclicKeyMessage}
		}
		return key, nil
	}
	return valueKey(value, DictKey), nil
}

// cycleKeyer keys like DictKey, cutting a value that contains itself so keying always terminates.
type cycleKeyer struct {
	path    containerPath
	cyclic  bool
	tooDeep bool
}

func (k *cycleKeyer) key(value runtime.Value) string {
	switch value.(type) {
	case *runtime.List, runtime.Dict, runtime.EnumVariant, *runtime.Instance:
	default:
		return valueKey(value, k.key)
	}
	if len(k.path.ids) >= runtime.MaxValueDepth {
		k.tooDeep = true
		return dictKeyPrefixCycle
	}
	cyclic, pushed := k.path.enter(value)
	if cyclic {
		k.cyclic = true
		return dictKeyPrefixCycle
	}
	if pushed {
		defer k.path.leave()
	}
	return valueKey(value, k.key)
}

type containerPath struct {
	ids []unsafe.Pointer
	buf [8]unsafe.Pointer
	// held replaces the scan once the path is long enough that scanning would make deep values quadratic.
	held map[unsafe.Pointer]struct{}
}

func (p *containerPath) enter(value runtime.Value) (cyclic, pushed bool) {
	id, ok := runtime.ContainerIdentity(value)
	if !ok || id == nil {
		return false, false
	}
	if p.held != nil {
		if _, ok := p.held[id]; ok {
			return true, false
		}
		p.held[id] = struct{}{}
	} else {
		for _, held := range p.ids {
			if held == id {
				return true, false
			}
		}
	}
	if p.ids == nil {
		p.ids = p.buf[:0]
	}
	p.ids = append(p.ids, id)
	if p.held == nil && len(p.ids) > 64 {
		p.held = make(map[unsafe.Pointer]struct{}, len(p.ids))
		for _, held := range p.ids {
			p.held[held] = struct{}{}
		}
	}
	return false, true
}

func (p *containerPath) leave() {
	if p.held != nil {
		delete(p.held, p.ids[len(p.ids)-1])
	}
	p.ids = p.ids[:len(p.ids)-1]
}

// valueKey keys scalars directly and composites through nested, which differs only for mutable instances.
func valueKey(value runtime.Value, nested func(runtime.Value) string) string {
	switch value := value.(type) {
	case runtime.Null:
		return dictKeyPrefixNull
	case runtime.Bool:
		if value.Value {
			return dictKeyPrefixBoolT
		}
		return dictKeyPrefixBoolF
	case runtime.SmallInt:
		return dictKeyPrefixInt + strconv.FormatInt(value.Value, 10)
	case runtime.Int:
		return dictKeyPrefixInt + value.Value.String()
	case runtime.Decimal:
		return dictKeyPrefixDecimal + value.Value.RatString()
	case runtime.Float:
		floatValue := value.Value
		if floatValue == 0 {
			floatValue = 0
		}
		return dictKeyPrefixFloat + strconv.FormatFloat(floatValue, 'g', -1, 64)
	case runtime.String:
		// Dict-key uniqueness relies on the single-byte type prefix
		// to keep distinct types from colliding (e.g. int 5 vs
		// string "5"). The previous form prepended "string:" which
		// is 6 bytes longer; shortening drops alloc + hash cost on
		// every dict insert. The prefix never appears at the start
		// of any other type's key because each type uses a distinct
		// leading byte.
		return dictKeyPrefixString + value.Value
	case runtime.Bytes:
		return dictKeyPrefixBytes + hex.EncodeToString(value.Value)
	case *runtime.List:
		var b strings.Builder
		b.WriteString(dictKeyPrefixList + "[")
		for i, element := range value.Items() {
			if i > 0 {
				b.WriteByte(',')
			}
			writeKeyPart(&b, nested(element))
		}
		b.WriteByte(']')
		return b.String()
	case runtime.Set:
		parts := make([]string, 0, value.Len())
		for key := range value.All() {
			parts = append(parts, key)
		}
		sort.Strings(parts)
		var b strings.Builder
		b.WriteString(dictKeyPrefixSet + "{")
		for i, part := range parts {
			if i > 0 {
				b.WriteByte(',')
			}
			writeKeyPart(&b, part)
		}
		b.WriteByte('}')
		return b.String()
	case runtime.Dict:
		type kv struct{ k, v string }
		pairs := make([]kv, 0, value.Len())
		value.ForEachEntry(func(k string, entry runtime.DictEntry) bool {
			pairs = append(pairs, kv{k, nested(entry.Value)})
			return true
		})
		sort.Slice(pairs, func(i, j int) bool { return pairs[i].k < pairs[j].k })
		var b strings.Builder
		b.WriteString(dictKeyPrefixDict + "{")
		for i, p := range pairs {
			if i > 0 {
				b.WriteByte(',')
			}
			writeKeyPart(&b, p.k)
			b.WriteByte('=')
			writeKeyPart(&b, p.v)
		}
		b.WriteByte('}')
		return b.String()
	case runtime.EnumVariant:
		return enumVariantKey(value, nested)
	case runtime.Range:
		return dictKeyPrefixRange + value.Start.String() + ":" + value.End.String() + ":" + value.Step.String() + ":" + strconv.FormatBool(value.Exclusive)
	case runtime.BytecodeFunction, runtime.BytecodeClosure, runtime.Function, runtime.OverloadedFunction, runtime.DecoratorTarget:
		if key, ok := runtime.FunctionKey(value); ok {
			return key
		}
		return fmt.Sprintf("%T:%p", value, &value)
	case runtime.BytecodeClass:
		return fmt.Sprintf("bytecode-class:%s:%s:%d", value.Module, value.Name, value.Index)
	case runtime.NativeObject:
		return fmt.Sprintf("native:%s:%d", value.Kind, value.ID)
	case runtime.Error:
		return "error:" + strconv.Quote(value.Class) + ":" + strconv.Quote(value.Message)
	case runtime.Type:
		return "type:" + strconv.Quote(value.Name)
	case *runtime.Module:
		if value.Canonical != "" {
			return "module:" + strconv.Quote(value.Canonical)
		}
		return fmt.Sprintf("module:%p", value)
	case *runtime.Class:
		return fmt.Sprintf("class:%p", value)
	case runtime.BoundClass:
		var b strings.Builder
		b.WriteString("bound-class:")
		writeKeyPart(&b, DictKey(value.Class))
		b.WriteByte('<')
		for i, arg := range value.TypeArgs {
			if i > 0 {
				b.WriteByte(',')
			}
			writeKeyPart(&b, arg)
		}
		b.WriteByte('>')
		return b.String()
	case *runtime.Interface:
		return fmt.Sprintf("interface:%p", value)
	case *runtime.Instance:
		// Frozen instances key by value (fields can't change); mutable ones by identity.
		if value.Frozen {
			return instanceFieldsKey(value, nested)
		}
		return fmt.Sprintf("instance:%p", value)
	default:
		return fmt.Sprintf("%T:%p", value, &value)
	}
}

func enumVariantKey(v runtime.EnumVariant, nested func(runtime.Value) string) string {
	var b strings.Builder
	b.WriteString(dictKeyPrefixEnum)
	b.WriteString(runtime.EnumIdentityKey(v.Enum))
	b.WriteByte('.')
	b.WriteString(v.Variant)
	b.WriteByte('(')
	for i, field := range v.Fields {
		if i > 0 {
			b.WriteByte(',')
		}
		writeKeyPart(&b, nested(field))
	}
	b.WriteByte(')')
	return b.String()
}

// instanceFieldsKey keys an instance by its declaring class and field values.
func instanceFieldsKey(value *runtime.Instance, nested func(runtime.Value) string) string {
	names := make([]string, 0, value.FieldCount())
	for name := range value.Fields() {
		names = append(names, name)
	}
	sort.Strings(names)
	var b strings.Builder
	b.WriteString(dictKeyPrefixFrozen)
	writeKeyPart(&b, runtime.ClassIdentityKey(value.Class))
	b.WriteByte('{')
	for i, name := range names {
		if i > 0 {
			b.WriteByte(',')
		}
		writeKeyPart(&b, name)
		b.WriteByte('=')
		writeKeyPart(&b, nested(value.Field(name)))
	}
	b.WriteByte('}')
	return b.String()
}

// writeKeyPart length-prefixes a nested key so separators inside it cannot alias another composite.
func writeKeyPart(b *strings.Builder, key string) {
	b.WriteString(strconv.Itoa(len(key)))
	b.WriteByte(':')
	b.WriteString(key)
}

// NativeToValue converts a plain Go value (from JSON/TOML/YAML unmarshal) to a runtime.Value.
func NativeToValue(value any) (runtime.Value, error) {
	switch value := value.(type) {
	case nil:
		return runtime.Null{}, nil
	case bool:
		return runtime.Bool{Value: value}, nil
	case int:
		return runtime.NewInt64(int64(value)), nil
	case int64:
		return runtime.NewInt64(value), nil
	case float64:
		return runtime.Float{Value: value}, nil
	case string:
		return runtime.String{Value: value}, nil
	case []byte:
		return runtime.Bytes{Value: value}, nil
	case time.Time:
		return runtime.String{Value: value.UTC().Format(time.RFC3339Nano)}, nil
	case []any:
		elements := make([]runtime.Value, 0, len(value))
		for _, item := range value {
			converted, err := NativeToValue(item)
			if err != nil {
				return nil, err
			}
			elements = append(elements, converted)
		}
		return &runtime.List{Elements: elements}, nil
	case map[string]any:
		d := runtime.NewDict()
		for key, item := range value {
			converted, err := NativeToValue(item)
			if err != nil {
				return nil, err
			}
			keyValue := runtime.String{Value: key}
			d.PutEntry(DictKey(keyValue), runtime.DictEntry{Key: keyValue, Value: converted})
		}
		return d, nil
	case map[any]any:
		d := runtime.NewDict()
		for key, item := range value {
			keyText, ok := key.(string)
			if !ok {
				return nil, fmt.Errorf("only string map keys are supported")
			}
			converted, err := NativeToValue(item)
			if err != nil {
				return nil, err
			}
			keyValue := runtime.String{Value: keyText}
			d.PutEntry(DictKey(keyValue), runtime.DictEntry{Key: keyValue, Value: converted})
		}
		return d, nil
	default:
		return nil, fmt.Errorf("unsupported native value %T", value)
	}
}

// JSONToValue converts a value decoded by encoding/json (with UseNumber) to a runtime.Value.
func JSONToValue(value any) (runtime.Value, error) {
	switch value := value.(type) {
	case nil:
		return runtime.Null{}, nil
	case bool:
		return runtime.Bool{Value: value}, nil
	case string:
		return runtime.String{Value: value}, nil
	case json.Number:
		text := value.String()
		if strings.ContainsAny(text, ".eE") {
			return runtime.ParseDecimalText(text)
		}
		return runtime.ParseIntText(text)
	case []any:
		elements := make([]runtime.Value, 0, len(value))
		for _, item := range value {
			converted, err := JSONToValue(item)
			if err != nil {
				return nil, err
			}
			elements = append(elements, converted)
		}
		return &runtime.List{Elements: elements}, nil
	case map[string]any:
		entries := make(map[string]runtime.DictEntry, len(value))
		for key, item := range value {
			converted, err := JSONToValue(item)
			if err != nil {
				return nil, err
			}
			keyValue := runtime.String{Value: key}
			entries[DictKey(keyValue)] = runtime.DictEntry{Key: keyValue, Value: converted}
		}
		return runtime.DictFromEntries(entries, nil), nil
	default:
		return nil, fmt.Errorf("unsupported JSON value %T", value)
	}
}

// EncodeJSONValue serialises a runtime.Value as a JSON string directly,
// without the runtime.Value -> any -> json.Encoder intermediate of
// ValueToJSON. Skips the map[string]any allocations json.stringify
// otherwise pays per dict (heavy on json_roundtrip). The output
// buffer comes from a sync.Pool so successive calls re-use the
// underlying byte slab instead of every call paying for a fresh
// allocation + grow cycle.
func EncodeJSONValue(value runtime.Value) (string, error) {
	return EncodeJSONValueCtx(ConversionContext{}, value)
}

func EncodeJSONValueCtx(ctx ConversionContext, value runtime.Value) (string, error) {
	buf := jsonEncodeBufPool.Get().(*bytes.Buffer)
	buf.Reset()
	defer func() {
		if buf.Cap() <= 1<<20 {
			buf.Reset()
			jsonEncodeBufPool.Put(buf)
		}
	}()
	if err := encodeJSONValueInto(ctx, buf, value); err != nil {
		return "", err
	}
	out := buf.String()
	return out, nil
}

var jsonEncodeBufPool = sync.Pool{
	New: func() any {
		buf := &bytes.Buffer{}
		buf.Grow(4096)
		return buf
	},
}

// jsonDictPairsPool reuses the per-dict sort scratch slice the JSON
// encoder builds when serialising a runtime.Dict. Each Get returns a
// fresh-or-recycled slice; the encoder Puts it back on exit (including
// on error paths) so concurrent encodes don't share the same buffer.
// Recursion inside an outer dict gets its own slice because the
// outer's hasn't been Put yet.
var jsonDictPairsPool = sync.Pool{
	New: func() any {
		p := make(jsonDictPairs, 0, 16)
		return &p
	},
}

// encodeJSONDictSorted keeps its deferred pool release out of encodeJSONValueInto's hot frame.
func encodeJSONDictSorted(ctx ConversionContext, buf *bytes.Buffer, v runtime.Dict, n int) error {
	pairsPtr := jsonDictPairsPool.Get().(*jsonDictPairs)
	pairs := *pairsPtr
	pairs = pairs[:0]
	defer func() {
		clear(pairs)
		if cap(pairs) <= 4096 {
			*pairsPtr = pairs[:0]
			jsonDictPairsPool.Put(pairsPtr)
		}
	}()
	if cap(pairs) < n {
		pairs = make(jsonDictPairs, 0, n)
	}
	v.ForEachEntry(func(_ string, entry runtime.DictEntry) bool {
		// The caller validated every key as a string.
		pairs = append(pairs, jsonDictPair{key: entry.Key.(runtime.String).Value, value: entry.Value})
		return true
	})
	sort.Sort(pairs)
	for i, p := range pairs {
		if i > 0 {
			buf.WriteByte(',')
		}
		if err := encodeJSONString(buf, p.key); err != nil {
			return err
		}
		buf.WriteByte(':')
		if err := encodeJSONValueInto(ctx, buf, p.value); err != nil {
			return err
		}
	}
	return nil
}

func encodeJSONValueInto(ctx ConversionContext, buf *bytes.Buffer, value runtime.Value) error {
	if ctx.jsonStream != nil && buf.Len() >= jsonStreamBufferSize {
		if err := ctx.jsonStream.flush(buf); err != nil {
			return err
		}
	}
	if isJSONContainer(value) {
		var err error
		if ctx, err = jsonDescend(ctx, value); err != nil {
			return err
		}
	}
	switch v := value.(type) {
	case runtime.Null:
		buf.WriteString("null")
		return nil
	case runtime.Bool:
		if v.Value {
			buf.WriteString("true")
		} else {
			buf.WriteString("false")
		}
		return nil
	case runtime.SmallInt:
		var scratch [20]byte
		buf.Write(strconv.AppendInt(scratch[:0], v.Value, 10))
		return nil
	case runtime.Int:
		if v.Value.IsInt64() {
			var scratch [20]byte
			buf.Write(strconv.AppendInt(scratch[:0], v.Value.Int64(), 10))
			return nil
		}
		// Bigints larger than int64 are encoded as strings to round-trip
		// through downstream decoders that can't represent them as Number.
		buf.WriteByte('"')
		buf.WriteString(v.Value.String())
		buf.WriteByte('"')
		return nil
	case runtime.Decimal:
		buf.WriteString(runtime.FormatDecimal(v.Value))
		return nil
	case runtime.Float:
		if math.IsNaN(v.Value) || math.IsInf(v.Value, 0) {
			return fmt.Errorf("json: unsupported value: %g", v.Value)
		}
		var scratch [32]byte
		out := strconv.AppendFloat(scratch[:0], v.Value, 'g', -1, 64)
		buf.Write(out)
		return nil
	case runtime.String:
		return encodeJSONString(buf, v.Value)
	case runtime.Bytes:
		buf.WriteByte('"')
		buf.WriteString(base64.StdEncoding.EncodeToString(v.Value))
		buf.WriteByte('"')
		return nil
	case *runtime.List:
		buf.WriteByte('[')
		for i, item := range v.Items() {
			if i > 0 {
				buf.WriteByte(',')
			}
			if err := encodeJSONValueInto(ctx, buf, item); err != nil {
				return err
			}
		}
		buf.WriteByte(']')
		return nil
	case runtime.Dict:
		buf.WriteByte('{')
		n := v.Len()
		if n == 0 {
			buf.WriteByte('}')
			return nil
		}
		if !ctx.SortKeys {
			if err := encodeJSONDictInOrder(ctx, buf, v); err != nil {
				return err
			}
			buf.WriteByte('}')
			return nil
		}
		// Direct-encode fast path: when the entries iterate in
		// non-decreasing key order (always true for parsed JSON that
		// came from a prior alphabetical stringify), emit them without
		// the scratch pairs slice + pool + sort. A first pass over the
		// ordered iteration decides; a second emits.
		sorted := true
		var keyErr error
		var prev string
		first := true
		v.ForEachEntry(func(_ string, entry runtime.DictEntry) bool {
			keyStr, isStr := entry.Key.(runtime.String)
			if !isStr {
				keyErr = fmt.Errorf("json.stringify only supports dicts with string keys")
				return false
			}
			if !first && prev > keyStr.Value {
				sorted = false
			}
			prev = keyStr.Value
			first = false
			return true
		})
		if keyErr != nil {
			return keyErr
		}
		if sorted {
			i := 0
			v.ForEachEntry(func(_ string, entry runtime.DictEntry) bool {
				if i > 0 {
					buf.WriteByte(',')
				}
				i++
				if err := encodeJSONString(buf, entry.Key.(runtime.String).Value); err != nil {
					keyErr = err
					return false
				}
				buf.WriteByte(':')
				if err := encodeJSONValueInto(ctx, buf, entry.Value); err != nil {
					keyErr = err
					return false
				}
				return true
			})
			if keyErr != nil {
				return keyErr
			}
			buf.WriteByte('}')
			return nil
		}
		// Fallback: collect into the pooled scratch slice and sort.
		if err := encodeJSONDictSorted(ctx, buf, v, n); err != nil {
			return err
		}
		buf.WriteByte('}')
		return nil
	case *runtime.Instance:
		return encodeJSONInstance(ctx, buf, v)
	case runtime.Set:
		return encodeJSONValueInto(ctx, buf, setAsList(v))
	case runtime.DateTimeInstant:
		return encodeJSONString(buf, instantTime(v).Format(time.RFC3339Nano))
	case runtime.EnumVariant:
		data, err := EnumVariantData("json.stringify", v)
		if err != nil {
			return err
		}
		return encodeJSONValueInto(ctx, buf, data)
	default:
		return fmt.Errorf("json.stringify does not support %s", v.TypeName())
	}
}

func encodeJSONDictInOrder(ctx ConversionContext, buf *bytes.Buffer, v runtime.Dict) error {
	var encodeErr error
	i := 0
	v.ForEachEntry(func(_ string, entry runtime.DictEntry) bool {
		key, isStr := entry.Key.(runtime.String)
		if !isStr {
			encodeErr = fmt.Errorf("json.stringify only supports dicts with string keys")
			return false
		}
		if i > 0 {
			buf.WriteByte(',')
		}
		i++
		if encodeErr = encodeJSONString(buf, key.Value); encodeErr != nil {
			return false
		}
		buf.WriteByte(':')
		encodeErr = encodeJSONValueInto(ctx, buf, entry.Value)
		return encodeErr == nil
	})
	return encodeErr
}

// encodeJSONInstance writes __serialize's result, or the public fields sorted by name.
func encodeJSONInstance(ctx ConversionContext, buf *bytes.Buffer, instance *runtime.Instance) error {
	if instance == nil {
		buf.WriteString("null")
		return nil
	}
	if value, called, err := invokeInstanceSerialize(ctx, instance); err != nil {
		return err
	} else if called {
		return encodeJSONValueInto(ctx, buf, value)
	}
	fields := instance.SnapshotFields()
	names := make([]string, 0, len(fields))
	for name := range fields {
		if !strings.HasPrefix(name, "_") {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	buf.WriteByte('{')
	for i, name := range names {
		if i > 0 {
			buf.WriteByte(',')
		}
		if err := encodeJSONString(buf, name); err != nil {
			return err
		}
		buf.WriteByte(':')
		if err := encodeJSONValueInto(ctx, buf, fields[name]); err != nil {
			return err
		}
	}
	buf.WriteByte('}')
	return nil
}

// encodeJSONString writes a JSON-quoted string directly into buf.
// Fast path: strings with no escape-required bytes (control chars,
// quote, backslash) emit as a single buf.Grow + raw copy. Bytes
// >= 0x80 pass through verbatim - RFC 8259 section 3 specifies UTF-8 as
// the default JSON encoding, so valid multi-byte runes do not need
// escaping. Slow path walks byte-by-byte emitting the RFC-mandated
// escapes (" and \\ always, control chars 0x00-0x1F via standard
// short escapes or \uXXXX). Skips the HTML / JS-line-separator
// escapes that encoding/json emits by default (those are JS-embed
// safety, not JSON spec; matches Geblang's existing fast-path
// behaviour for ASCII chars like < > &).
func encodeJSONString(buf *bytes.Buffer, s string) error {
	if jsonStringIsSafe(s) {
		buf.Grow(len(s) + 2)
		buf.WriteByte('"')
		buf.WriteString(s)
		buf.WriteByte('"')
		return nil
	}
	buf.Grow(len(s) + 4)
	buf.WriteByte('"')
	start := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 0x20 && c != '"' && c != '\\' {
			continue
		}
		if start < i {
			buf.WriteString(s[start:i])
		}
		switch c {
		case '"':
			buf.WriteString(`\"`)
		case '\\':
			buf.WriteString(`\\`)
		case '\b':
			buf.WriteString(`\b`)
		case '\f':
			buf.WriteString(`\f`)
		case '\n':
			buf.WriteString(`\n`)
		case '\r':
			buf.WriteString(`\r`)
		case '\t':
			buf.WriteString(`\t`)
		default:
			buf.WriteString(`\u00`)
			buf.WriteByte(jsonHexChars[c>>4])
			buf.WriteByte(jsonHexChars[c&0x0F])
		}
		start = i + 1
	}
	if start < len(s) {
		buf.WriteString(s[start:])
	}
	buf.WriteByte('"')
	return nil
}

const jsonHexChars = "0123456789abcdef"

// jsonDictPair / jsonDictPairs back the typed sort path the JSON
// encoder uses to alphabetise dict keys without paying for
// sort.Slice's reflect-based comparator on every entry.
type jsonDictPair struct {
	key   string
	value runtime.Value
}

type jsonDictPairs []jsonDictPair

func (p jsonDictPairs) Len() int           { return len(p) }
func (p jsonDictPairs) Less(i, j int) bool { return p[i].key < p[j].key }
func (p jsonDictPairs) Swap(i, j int)      { p[i], p[j] = p[j], p[i] }

// jsonStringIsSafe reports whether s can be JSON-encoded by surrounding
// it with quotes verbatim - no escape sequences required. Returns
// false for any byte < 0x20, `"`, or `\\`. Non-ASCII bytes (>= 0x80)
// pass through (raw UTF-8); the caller relies on Geblang strings
// being valid UTF-8.
func jsonStringIsSafe(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < 0x20 || c == '"' || c == '\\' {
			return false
		}
	}
	return true
}

// EnumVariantData is a variant's serialized form: its backing value, or its case name when the enum is unbacked.
func EnumVariantData(op string, variant runtime.EnumVariant) (runtime.Value, error) {
	if variant.Enum == nil {
		return nil, fmt.Errorf("%s does not support an enum variant without its enum", op)
	}
	if len(variant.Fields) > 0 {
		return nil, fmt.Errorf("%s cannot encode %s.%s: a variant carrying data has no serialized form", op, variant.Enum.Name, variant.Variant)
	}
	if backing, ok := runtime.EnumVariantBackingValue(variant); ok {
		return backing, nil
	}
	return runtime.String{Value: variant.Variant}, nil
}

// ValueToJSON converts a runtime.Value to a plain Go value suitable for JSON encoding.
func ValueToJSON(value runtime.Value) (any, error) {
	return ValueToJSONCtx(ConversionContext{}, value)
}

// ValueToJSONCtx is ValueToJSON with the backend's serialize context for instance __serialize dispatch.
func ValueToJSONCtx(ctx ConversionContext, value runtime.Value) (any, error) {
	if isJSONContainer(value) {
		var err error
		if ctx, err = jsonDescend(ctx, value); err != nil {
			return nil, err
		}
	}
	switch value := value.(type) {
	case runtime.Null:
		return nil, nil
	case runtime.Bool:
		return value.Value, nil
	case runtime.SmallInt:
		return value.Value, nil
	case runtime.Int:
		if value.Value.IsInt64() {
			return value.Value.Int64(), nil
		}
		return value.Value.String(), nil
	case runtime.Decimal:
		return json.Number(runtime.FormatDecimal(value.Value)), nil
	case runtime.Float:
		return value.Value, nil
	case runtime.String:
		return value.Value, nil
	case runtime.Bytes:
		return base64.StdEncoding.EncodeToString(value.Value), nil
	case *runtime.List:
		items := make([]any, 0, value.Len())
		for _, item := range value.Items() {
			converted, err := ValueToJSONCtx(ctx, item)
			if err != nil {
				return nil, err
			}
			items = append(items, converted)
		}
		return items, nil
	case runtime.Dict:
		items := map[string]any{}
		for _, dk := range value.EntryKeys() {
			entry, _ := value.GetEntry(dk)
			key, ok := entry.Key.(runtime.String)
			if !ok {
				return nil, fmt.Errorf("json.stringify only supports dicts with string keys")
			}
			converted, err := ValueToJSONCtx(ctx, entry.Value)
			if err != nil {
				return nil, err
			}
			items[key.Value] = converted
		}
		return items, nil
	case *runtime.Instance:
		return instanceToSerializable(ctx, value, func(x runtime.Value) (any, error) { return ValueToJSONCtx(ctx, x) })
	case runtime.Set:
		return ValueToJSONCtx(ctx, setAsList(value))
	case runtime.DateTimeInstant:
		return instantTime(value).Format(time.RFC3339Nano), nil
	case runtime.EnumVariant:
		data, err := EnumVariantData("json.stringify", value)
		if err != nil {
			return nil, err
		}
		return ValueToJSONCtx(ctx, data)
	default:
		return nil, fmt.Errorf("json.stringify does not support %s", value.TypeName())
	}
}

// ValueToTemplateData converts a runtime.Value to data suitable for html/template.
func ValueToTemplateData(value runtime.Value) (any, error) {
	return valueToTemplateData(ConversionContext{}, value)
}

func valueToTemplateData(ctx ConversionContext, value runtime.Value) (any, error) {
	ctx, err := GuardNesting(ctx, value, "template")
	if err != nil {
		return nil, err
	}
	switch value := value.(type) {
	case runtime.Dict:
		items := map[string]any{}
		for _, dk := range value.EntryKeys() {
			entry, _ := value.GetEntry(dk)
			key, ok := entry.Key.(runtime.String)
			if !ok {
				return nil, fmt.Errorf("template data only supports dicts with string keys")
			}
			converted, err := valueToTemplateData(ctx, entry.Value)
			if err != nil {
				return nil, err
			}
			items[key.Value] = converted
		}
		return items, nil
	case *runtime.List:
		items := make([]any, 0, value.Len())
		for _, item := range value.Items() {
			converted, err := valueToTemplateData(ctx, item)
			if err != nil {
				return nil, err
			}
			items = append(items, converted)
		}
		return items, nil
	default:
		converted, err := ValueToJSON(value)
		if err != nil {
			return nil, err
		}
		return decimalsAsText(converted), nil
	}
}

// decimalsAsText gives templates a decimal's printed text as a string rather than a json.Number.
func decimalsAsText(value any) any {
	switch value := value.(type) {
	case json.Number:
		return string(value)
	case map[string]any:
		for key, item := range value {
			value[key] = decimalsAsText(item)
		}
		return value
	case []any:
		for i, item := range value {
			value[i] = decimalsAsText(item)
		}
		return value
	}
	return value
}

// ValueToTOML converts a runtime.Value to a plain Go value suitable for TOML encoding.
func ValueToTOML(value runtime.Value) (any, error) {
	return ValueToTOMLCtx(ConversionContext{}, value)
}

// ValueToTOMLCtx is ValueToTOML with the backend's serialize context for instance __serialize dispatch.
func ValueToTOMLCtx(ctx ConversionContext, value runtime.Value) (any, error) {
	ctx, err := GuardNesting(ctx, value, "toml")
	if err != nil {
		return nil, err
	}
	switch value := value.(type) {
	case runtime.Null:
		return nil, fmt.Errorf("toml.stringify does not support null")
	case runtime.Bool:
		return value.Value, nil
	case runtime.SmallInt:
		return value.Value, nil
	case runtime.Int:
		if value.Value.IsInt64() {
			return value.Value.Int64(), nil
		}
		return value.Value.String(), nil
	case runtime.Decimal:
		return runtime.FormatDecimal(value.Value), nil
	case runtime.Float:
		return value.Value, nil
	case runtime.String:
		return value.Value, nil
	case runtime.Bytes:
		return base64.StdEncoding.EncodeToString(value.Value), nil
	case *runtime.List:
		items := make([]any, 0, value.Len())
		for _, item := range value.Items() {
			converted, err := ValueToTOMLCtx(ctx, item)
			if err != nil {
				return nil, err
			}
			items = append(items, converted)
		}
		return items, nil
	case runtime.Dict:
		items := map[string]any{}
		for _, dk := range value.EntryKeys() {
			entry, _ := value.GetEntry(dk)
			key, ok := entry.Key.(runtime.String)
			if !ok {
				return nil, fmt.Errorf("toml.stringify only supports dicts with string keys")
			}
			converted, err := ValueToTOMLCtx(ctx, entry.Value)
			if err != nil {
				return nil, err
			}
			items[key.Value] = converted
		}
		return items, nil
	case *runtime.Instance:
		return instanceToSerializable(ctx, value, func(x runtime.Value) (any, error) { return ValueToTOMLCtx(ctx, x) })
	case runtime.Set:
		return ValueToTOMLCtx(ctx, setAsList(value))
	case runtime.DateTimeInstant:
		return instantTime(value).Format(time.RFC3339Nano), nil
	case runtime.EnumVariant:
		data, err := EnumVariantData("toml.stringify", value)
		if err != nil {
			return nil, err
		}
		return ValueToTOMLCtx(ctx, data)
	default:
		return nil, fmt.Errorf("toml.stringify does not support %s", value.TypeName())
	}
}

// ValueToYAML converts a runtime.Value to a plain Go value suitable for YAML encoding.
func ValueToYAML(value runtime.Value) (any, error) {
	return ValueToYAMLCtx(ConversionContext{}, value)
}

// ValueToYAMLCtx is ValueToYAML with the backend's serialize context for instance __serialize dispatch.
func ValueToYAMLCtx(ctx ConversionContext, value runtime.Value) (any, error) {
	ctx, err := GuardNesting(ctx, value, "yaml")
	if err != nil {
		return nil, err
	}
	switch value := value.(type) {
	case runtime.Null:
		return nil, nil
	case runtime.Bool:
		return value.Value, nil
	case runtime.SmallInt:
		return value.Value, nil
	case runtime.Int:
		if value.Value.IsInt64() {
			return value.Value.Int64(), nil
		}
		return value.Value.String(), nil
	case runtime.Decimal:
		return runtime.FormatDecimal(value.Value), nil
	case runtime.Float:
		return value.Value, nil
	case runtime.String:
		return value.Value, nil
	case runtime.Bytes:
		return base64.StdEncoding.EncodeToString(value.Value), nil
	case *runtime.List:
		items := make([]any, 0, value.Len())
		for _, item := range value.Items() {
			converted, err := ValueToYAMLCtx(ctx, item)
			if err != nil {
				return nil, err
			}
			items = append(items, converted)
		}
		return items, nil
	case runtime.Dict:
		items := map[string]any{}
		for _, dk := range value.EntryKeys() {
			entry, _ := value.GetEntry(dk)
			key, ok := entry.Key.(runtime.String)
			if !ok {
				return nil, fmt.Errorf("yaml.stringify only supports dicts with string keys")
			}
			converted, err := ValueToYAMLCtx(ctx, entry.Value)
			if err != nil {
				return nil, err
			}
			items[key.Value] = converted
		}
		return items, nil
	case *runtime.Instance:
		return instanceToSerializable(ctx, value, func(x runtime.Value) (any, error) { return ValueToYAMLCtx(ctx, x) })
	case runtime.Set:
		return ValueToYAMLCtx(ctx, setAsList(value))
	case runtime.DateTimeInstant:
		return instantTime(value).Format(time.RFC3339Nano), nil
	case runtime.EnumVariant:
		data, err := EnumVariantData("yaml.stringify", value)
		if err != nil {
			return nil, err
		}
		return ValueToYAMLCtx(ctx, data)
	default:
		return nil, fmt.Errorf("yaml.stringify does not support %s", value.TypeName())
	}
}

// ParseJSONText parses a JSON string into a runtime.Value, rejecting duplicate object keys.
func ParseJSONText(text string) (runtime.Value, *ParseError) {
	return parseJSONDirect(text, false)
}

// ParseJSONTextLimited is ParseJSONText with a value budget; 0 is unlimited.
func ParseJSONTextLimited(text string, maxValues int64) (runtime.Value, *ParseError) {
	return parseJSONLimited(text, false, maxValues)
}

// ParseTOMLText parses a TOML string into a runtime.Value.
func ParseTOMLText(text string) (runtime.Value, *ParseError) {
	if !tomlDepthWithinLimit(text) {
		parseErr := NewParseError("toml: maximum nesting depth exceeded", text, -1)
		return nil, &parseErr
	}
	var decoded map[string]any
	meta, err := tomllib.Decode(text, &decoded)
	if err != nil {
		parseErr := tomlParseError(err, text)
		return nil, &parseErr
	}
	// Dotted keys and [a.b] headers create parent tables the key list never names, so every prefix is recorded.
	order := map[string][]string{}
	recorded := map[string]bool{}
	for _, key := range meta.Keys() {
		for i := range key {
			parent := strings.Join(key[:i], "\x00")
			if id := parent + "\x01" + key[i]; !recorded[id] {
				recorded[id] = true
				order[parent] = append(order[parent], key[i])
			}
		}
	}
	value, err := tomlToValue(decoded, "", order)
	if err != nil {
		parseErr := NewParseError(err.Error(), text, -1)
		return nil, &parseErr
	}
	return value, nil
}

// tomlToValue builds dicts in document key order; the decoder's Go maps have none.
func tomlToValue(value any, path string, order map[string][]string) (runtime.Value, error) {
	switch v := value.(type) {
	case map[string]any:
		keys := make([]string, 0, len(v))
		seen := make(map[string]bool, len(v))
		for _, key := range order[path] {
			if _, ok := v[key]; ok {
				seen[key] = true
				keys = append(keys, key)
			}
		}
		var rest []string
		for key := range v {
			if !seen[key] {
				rest = append(rest, key)
			}
		}
		sort.Strings(rest)
		keys = append(keys, rest...)
		d := runtime.NewDictHint(len(keys))
		for _, key := range keys {
			child := key
			if path != "" {
				child = path + "\x00" + key
			}
			converted, err := tomlToValue(v[key], child, order)
			if err != nil {
				return nil, err
			}
			keyValue := runtime.String{Value: key}
			d.PutEntry(DictKey(keyValue), runtime.DictEntry{Key: keyValue, Value: converted})
		}
		return d, nil
	case []map[string]any:
		elements := make([]runtime.Value, len(v))
		for i, item := range v {
			converted, err := tomlToValue(item, path, order)
			if err != nil {
				return nil, err
			}
			elements[i] = converted
		}
		return &runtime.List{Elements: elements}, nil
	case []any:
		elements := make([]runtime.Value, len(v))
		for i, item := range v {
			converted, err := tomlToValue(item, path, order)
			if err != nil {
				return nil, err
			}
			elements[i] = converted
		}
		return &runtime.List{Elements: elements}, nil
	}
	return NativeToValue(value)
}

func tomlParseError(err error, text string) ParseError {
	var parseErr tomllib.ParseError
	if errors.As(err, &parseErr) {
		message := parseErr.Message
		if message == "" {
			message = parseErr.Error()
		}
		offset := int64(-1)
		if parseErr.Position.Start >= 0 {
			offset = int64(parseErr.Position.Start + 1)
		}
		result := NewParseError(message, text, offset)
		if parseErr.Position.Line > 0 {
			result.Line = int64(parseErr.Position.Line)
		}
		return result
	}
	return NewParseError(err.Error(), text, -1)
}

// ParseYAMLText parses a YAML string into a runtime.Value.
func ParseYAMLText(text string) (runtime.Value, *ParseError) {
	var root yamllib.Node
	if err := yamllib.Unmarshal([]byte(text), &root); err != nil {
		parseErr := yamlTextParseError(err, text)
		return nil, &parseErr
	}
	value, err := yamlNodeToValueBudget(&root, &YAMLAliasBudget{Remaining: YAMLAliasValueLimit}, false)
	if err != nil {
		parseErr := NewParseError(err.Error(), text, -1)
		return nil, &parseErr
	}
	return value, nil
}

// YAMLAliasValueLimit caps the values aliases may expand to, so a small document cannot exhaust memory.
const YAMLAliasValueLimit = 100000

// YAMLAliasBudget counts the values still allowed from alias expansion in one document.
type YAMLAliasBudget struct {
	Remaining int
}

// Spend charges one alias-expanded value and fails once the document exceeds YAMLAliasValueLimit.
func (b *YAMLAliasBudget) Spend() error {
	b.Remaining--
	if b.Remaining < 0 {
		return fmt.Errorf("yaml: aliases expand to more than %d values", YAMLAliasValueLimit)
	}
	return nil
}

// yamlNodeToValueBudget walks a yaml.v3 Node tree preserving mapping order.
func yamlNodeToValueBudget(node *yamllib.Node, budget *YAMLAliasBudget, inAlias bool) (runtime.Value, error) {
	if node == nil {
		return runtime.Null{}, nil
	}
	if inAlias {
		if err := budget.Spend(); err != nil {
			return nil, err
		}
	}
	switch node.Kind {
	case yamllib.DocumentNode:
		if len(node.Content) == 0 {
			return runtime.Null{}, nil
		}
		return yamlNodeToValueBudget(node.Content[0], budget, inAlias)
	case yamllib.MappingNode:
		d := runtime.NewDict()
		for i := 0; i+1 < len(node.Content); i += 2 {
			keyNode := node.Content[i]
			valNode := node.Content[i+1]
			var keyText string
			if keyNode.Tag == "!!str" || keyNode.Tag == "" {
				keyText = keyNode.Value
			} else {
				keyText = keyNode.Value
			}
			keyValue := runtime.String{Value: keyText}
			child, err := yamlNodeToValueBudget(valNode, budget, inAlias)
			if err != nil {
				return nil, err
			}
			d.PutEntry(DictKey(keyValue), runtime.DictEntry{Key: keyValue, Value: child})
		}
		return d, nil
	case yamllib.SequenceNode:
		elements := make([]runtime.Value, 0, len(node.Content))
		for _, child := range node.Content {
			converted, err := yamlNodeToValueBudget(child, budget, inAlias)
			if err != nil {
				return nil, err
			}
			elements = append(elements, converted)
		}
		return &runtime.List{Elements: elements}, nil
	case yamllib.AliasNode:
		return yamlNodeToValueBudget(node.Alias, budget, true)
	case yamllib.ScalarNode:
		var decoded any
		if err := node.Decode(&decoded); err != nil {
			return nil, err
		}
		return NativeToValue(decoded)
	}
	return runtime.Null{}, nil
}

func yamlTextParseError(err error, text string) ParseError {
	parseErr := NewParseError(err.Error(), text, -1)
	if yamlErr, ok := err.(*yamllib.TypeError); ok && len(yamlErr.Errors) > 0 {
		parseErr.Message = strings.Join(yamlErr.Errors, "; ")
	}
	if line := ParseLineNumberFromMessage(parseErr.Message); line > 0 {
		parseErr.Line = line
	}
	return parseErr
}

// ParseLineNumberFromMessage extracts a line number from a go-yaml v3 error message.
// The library formats positional errors as "line N: ..."; update if that changes.
func ParseLineNumberFromMessage(message string) int64 {
	index := strings.Index(message, "line ")
	if index < 0 {
		return 0
	}
	start := index + len("line ")
	end := start
	for end < len(message) && message[end] >= '0' && message[end] <= '9' {
		end++
	}
	if end == start {
		return 0
	}
	line, err := strconv.ParseInt(message[start:end], 10, 64)
	if err != nil {
		return 0
	}
	return line
}

// orderedStringEntries returns a dict's string keys and values in insertion order, or sorted when ctx.SortKeys is set.
func orderedStringEntries(ctx ConversionContext, dict runtime.Dict, label string) ([]string, []runtime.Value, error) {
	keys := make([]string, 0, dict.Len())
	byKey := make(map[string]runtime.Value, dict.Len())
	var keyErr error
	dict.ForEachEntry(func(_ string, entry runtime.DictEntry) bool {
		key, ok := entry.Key.(runtime.String)
		if !ok {
			keyErr = fmt.Errorf("%s only supports dicts with string keys", label)
			return false
		}
		keys = append(keys, key.Value)
		byKey[key.Value] = entry.Value
		return true
	})
	if keyErr != nil {
		return nil, nil, keyErr
	}
	if ctx.SortKeys {
		sort.Strings(keys)
	}
	values := make([]runtime.Value, len(keys))
	for i, key := range keys {
		values[i] = byKey[key]
	}
	return keys, values, nil
}

// publicFieldsDict holds an instance's public fields, sorted by name, as a dict.
func publicFieldsDict(instance *runtime.Instance) runtime.Dict {
	fields := instance.SnapshotFields()
	names := make([]string, 0, len(fields))
	for name := range fields {
		if !strings.HasPrefix(name, "_") {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	entries := make(map[string]runtime.DictEntry, len(names))
	order := make([]string, 0, len(names))
	for _, name := range names {
		key := runtime.String{Value: name}
		dk := DictKey(key)
		entries[dk] = runtime.DictEntry{Key: key, Value: fields[name]}
		order = append(order, dk)
	}
	return runtime.DictFromEntries(entries, &order)
}
