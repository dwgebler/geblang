package runtime

import (
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"unsafe"

	"geblang/internal/ast"
)

// ErrTaskCancelled is the sentinel error stored on a Task that was
// cancelled before completing. Surfaced through Await for any caller
// that holds the task value.
var ErrTaskCancelled error = ClassifiedError{Class: "CancelledError", Message: "task cancelled"}

var ErrUnknownBuiltin = errors.New("unknown builtin")

type unknownBuiltinFunction struct{ module, name string }

func (e unknownBuiltinFunction) Error() string { return "unknown function " + e.module + "." + e.name }

func (unknownBuiltinFunction) Unwrap() error { return ErrUnknownBuiltin }

// UnknownBuiltinFunctionError reports a missing native module member in the wording a direct call uses.
func UnknownBuiltinFunctionError(module, name string) error {
	return unknownBuiltinFunction{module: module, name: name}
}

type Value interface {
	TypeName() string
	Inspect() string
}

type Null struct{}

func (Null) TypeName() string { return "null" }

// IsNull reports whether v is the null value (or an absent Go value).
func IsNull(v Value) bool {
	if v == nil {
		return true
	}
	_, ok := v.(Null)
	return ok
}
func (Null) Inspect() string { return "null" }

// PendingDefault fills a computed-default argument slot until the callee's prologue evaluates it.
type PendingDefault struct{}

func (PendingDefault) TypeName() string { return "pending default" }
func (PendingDefault) Inspect() string  { return "<pending default>" }

type Bool struct {
	Value bool
}

func (v Bool) TypeName() string { return "bool" }
func (v Bool) Inspect() string {
	if v.Value {
		return "true"
	}
	return "false"
}

type Int struct {
	Value *big.Int
}

func NewIntLiteral(lit string) (Int, error) {
	value, err := ast.ParseIntLiteral(lit)
	if err != nil {
		return Int{}, err
	}
	return Int{Value: value}, nil
}

func NewInt64(v int64) Int {
	return Int{Value: big.NewInt(v)}
}

func (v Int) TypeName() string { return "int" }
func (v Int) Inspect() string  { return v.Value.String() }

// SmallInt is an int that fits in int64. It is stored without heap allocation
// when boxed into the Value interface, making it the fast path for integer
// arithmetic. TypeName returns "int" (same as Int) so type checks are uniform.
type SmallInt struct {
	Value int64
}

func (v SmallInt) TypeName() string { return "int" }
func (v SmallInt) Inspect() string  { return strconv.FormatInt(v.Value, 10) }

type Decimal struct {
	Value *big.Rat
}

func NewDecimalLiteral(lit string) (Decimal, error) {
	value, err := ast.ParseDecimalLiteral(lit)
	if err != nil {
		return Decimal{}, err
	}
	return Decimal{Value: value}, nil
}

// DecimalFromRatString decodes the n or n/d text that big.Rat.RatString writes.
func DecimalFromRatString(text string) (Decimal, error) {
	numerator, denominator, fraction := strings.Cut(strings.TrimPrefix(text, "-"), "/")
	if !allDigits(numerator) || (fraction && !allDigits(denominator)) {
		return Decimal{}, fmt.Errorf("invalid decimal %q", text)
	}
	value, ok := new(big.Rat).SetString(text)
	if !ok {
		return Decimal{}, fmt.Errorf("invalid decimal %q", text)
	}
	return Decimal{Value: value}, nil
}

func allDigits(text string) bool {
	if text == "" {
		return false
	}
	for i := 0; i < len(text); i++ {
		if text[i] < '0' || text[i] > '9' {
			return false
		}
	}
	return true
}

func (v Decimal) TypeName() string { return "decimal" }
func (v Decimal) Inspect() string  { return FormatDecimal(v.Value) }

type Float struct {
	Value float64
}

func (v Float) TypeName() string { return "float" }
func (v Float) Inspect() string  { return fmt.Sprintf("%g", v.Value) }

type String struct {
	Value string
}

func (v String) TypeName() string { return "string" }
func (v String) Inspect() string  { return v.Value }

// StringAccumulator masquerades as a string in a slot but defers
// allocation: getLocalVM / getGlobalVM materialise it to a String on
// read. Lives only in slots written by OpAppendStringConstStmt.
type StringAccumulator struct {
	B *strings.Builder
}

func (v *StringAccumulator) TypeName() string { return "string" }
func (v *StringAccumulator) Inspect() string {
	if v == nil || v.B == nil {
		return ""
	}
	return v.B.String()
}

// Materialize returns the accumulator's current contents as a
// runtime.String. Safe to call when the underlying builder is nil.
func (v *StringAccumulator) Materialize() String {
	if v == nil || v.B == nil {
		return String{Value: ""}
	}
	return String{Value: v.B.String()}
}

type Bytes struct {
	Value []byte
}

func (v Bytes) TypeName() string { return "bytes" }
func (v Bytes) Inspect() string  { return hex.EncodeToString(v.Value) }

// DateTimeInstant is Unix seconds plus Nanos in [0, 1e9), so a negative instant floors its seconds.
type DateTimeInstant struct {
	Unix  int64
	Nanos int64
}

func (v DateTimeInstant) TypeName() string { return "datetime.Instant" }
func (v DateTimeInstant) Inspect() string {
	return "<datetime.Instant " + FormatSecondsNanos(v.Unix, v.Nanos) + ">"
}

// DateTimeDuration uses the same floored seconds-plus-nanos form as DateTimeInstant.
type DateTimeDuration struct {
	Seconds int64
	Nanos   int64
}

func (v DateTimeDuration) TypeName() string { return "datetime.Duration" }
func (v DateTimeDuration) Inspect() string {
	return "<datetime.Duration " + FormatSecondsNanos(v.Seconds, v.Nanos) + "s>"
}

// NormalizeSecondsNanos carries nanos into seconds so the result has nanos in [0, 1e9).
func NormalizeSecondsNanos(seconds, nanos int64) (int64, int64) {
	seconds += nanos / 1_000_000_000
	nanos %= 1_000_000_000
	if nanos < 0 {
		nanos += 1_000_000_000
		seconds--
	}
	return seconds, nanos
}

// FormatSecondsNanos renders floored seconds and nanos as a signed decimal with trailing zeros trimmed.
func FormatSecondsNanos(seconds, nanos int64) string {
	if nanos == 0 {
		return strconv.FormatInt(seconds, 10)
	}
	sign := ""
	if seconds < 0 {
		sign = "-"
		seconds = -(seconds + 1)
		nanos = 1_000_000_000 - nanos
	}
	frac := strings.TrimRight(fmt.Sprintf("%09d", nanos), "0")
	return sign + strconv.FormatInt(seconds, 10) + "." + frac
}

type DateTimeZone struct {
	Name string
}

func (v DateTimeZone) TypeName() string { return "datetime.Zone" }
func (v DateTimeZone) Inspect() string  { return "<datetime.Zone " + v.Name + ">" }

type URLValue struct {
	Raw string
}

func (v URLValue) TypeName() string { return "url.URL" }
func (v URLValue) Inspect() string  { return "<url.URL " + v.Raw + ">" }

type HTTPHeaders struct {
	Values map[string][]string
}

func (v HTTPHeaders) TypeName() string { return "http.Headers" }
func (v HTTPHeaders) Inspect() string  { return "<http.Headers>" }

type HTTPCookie struct {
	Name     string
	Value    string
	Path     string
	Domain   string
	Expires  int64
	MaxAge   int64
	Secure   bool
	HTTPOnly bool
	SameSite string
}

func (v HTTPCookie) TypeName() string { return "http.Cookie" }
func (v HTTPCookie) Inspect() string  { return "<http.Cookie " + v.Name + ">" }

type TemplateValue struct {
	Name string
	Text string
	Path string
}

func (v TemplateValue) TypeName() string { return "template.Template" }
func (v TemplateValue) Inspect() string {
	if v.Name != "" {
		return "<template.Template " + v.Name + ">"
	}
	return "<template.Template>"
}

type TemplateEngine struct {
	Dir string
}

func (v TemplateEngine) TypeName() string { return "template.Engine" }
func (v TemplateEngine) Inspect() string  { return "<template.Engine " + v.Dir + ">" }

type List struct {
	typing   CollectionTyping
	Elements []Value
	Frozen   bool
	// held is set while a method reads Elements and runs program code between reads.
	held bool
	// ElementTypes preserves legacy native tags until a backing type is established.
	ElementTypes []string
}

func (v *List) TypeName() string { return "list" }
func (v *List) Inspect() string {
	var w inspectWalk
	return w.list(v)
}

// One pointer lets interface values hold dictionaries without a separate box.
type Dict struct {
	*dictHeader
}

type dictHeader struct {
	typing  *CollectionTyping
	data    *dictData
	Entries map[string]DictEntry
	Order   *[]string
	// legacy caches key facts for Entries-backed dicts; shared by header copies of the same map.
	legacy *dictLegacyState
	Frozen bool
	// ElementTypes remains view-local; backing constraints live in the shared store.
	ElementTypes []string
}

type dictLegacyState struct {
	keys   atomic.Int32
	sorted atomic.Pointer[[]string]
	mu     sync.Mutex
}

func NewDict() Dict {
	s := &dictDataWithHeader{}
	return dictFromData(&s.header, &s.d)
}

const (
	dictKeysUnknown int32 = iota
	dictKeysAllString
	dictKeysMixed
)

func DictFromEntries(entries map[string]DictEntry, order *[]string) Dict {
	return Dict{&dictHeader{Entries: entries, Order: order, legacy: &dictLegacyState{}, typing: &CollectionTyping{}}}
}

func dictFromData(header *dictHeader, data *dictData) Dict {
	header.data = data
	return Dict{header}
}

func (v Dict) copyHeader() Dict {
	header := dictHeader{}
	if v.dictHeader != nil {
		header = *v.dictHeader
	}
	return Dict{&header}
}

func (v Dict) WithElementTypes(types []string) Dict {
	v = v.copyHeader()
	v.ElementTypes = types
	return v
}

// NewDictHint sizes ordered compact storage for small dicts and starts
// larger dictionaries directly in map form.
func NewDictHint(n int) Dict {
	switch {
	case n <= 0:
		return NewDict()
	case n <= 2:
		s := &dictDataWith2{}
		s.d.items = s.buf[:0]
		return dictFromData(&s.header, &s.d)
	case n <= 4:
		s := &dictDataWith4{}
		s.d.items = s.buf[:0]
		return dictFromData(&s.header, &s.d)
	case n <= dictInlineMax:
		s := &dictDataWith8{}
		s.d.items = s.buf[:0]
		return dictFromData(&s.header, &s.d)
	}
	s := &dictDataWithHeader{d: dictData{m: make(map[string]dictSlot, n), order: make([]string, 0, n)}}
	return dictFromData(&s.header, &s.d)
}

func (v Dict) hasOnlyStringKeys() bool {
	if v.dictHeader == nil {
		return true
	}
	if v.data != nil {
		return v.data.nonStringKeys == 0
	}
	if v.legacy != nil {
		switch v.legacy.keys.Load() {
		case dictKeysAllString:
			return true
		case dictKeysMixed:
			return false
		}
	}
	only := true
	for _, entry := range v.Entries {
		if _, ok := entry.Key.(String); !ok {
			only = false
			break
		}
	}
	if v.legacy != nil {
		state := dictKeysMixed
		if only {
			state = dictKeysAllString
		}
		v.legacy.keys.Store(state)
	}
	return only
}

func (v Dict) appendDistinctEntry(key string, entry DictEntry) {
	if d := v.data; d != nil && d.m == nil && len(d.items) < cap(d.items) && len(d.items) < dictInlineMax {
		d.items = append(d.items, dictItem{key, entry})
		return
	}
	v.putEntry(key, entry)
}

func (v Dict) putEntry(key string, entry DictEntry) {
	if v.dictHeader == nil {
		panic("runtime: write to zero Dict; construct with NewDict")
	}
	if v.data != nil {
		v.data.set(key, entry)
		return
	}
	if v.Entries == nil {
		v.Entries = map[string]DictEntry{}
		// A fresh map must not share cached key state with header copies still holding the old one.
		v.legacy = &dictLegacyState{}
	}
	_, hit := v.Entries[key]
	if !hit && v.Order != nil {
		*v.Order = append(*v.Order, key)
	}
	v.Entries[key] = entry
	if v.legacy != nil {
		if !hit {
			v.legacy.sorted.Store(nil)
		}
		if _, isString := entry.Key.(String); !isString {
			v.legacy.keys.Store(dictKeysMixed)
		} else if hit {
			v.legacy.keys.Store(dictKeysUnknown)
		}
	}
}

func (v Dict) delEntry(key string) {
	if v.dictHeader == nil {
		return
	}
	if v.data != nil {
		v.data.del(key)
		return
	}
	if v.Entries == nil {
		return
	}
	if _, hit := v.Entries[key]; !hit {
		return
	}
	delete(v.Entries, key)
	if v.legacy != nil {
		v.legacy.keys.Store(dictKeysUnknown)
		v.legacy.sorted.Store(nil)
	}
	if v.Order == nil {
		return
	}
	for i, k := range *v.Order {
		if k == key {
			*v.Order = append((*v.Order)[:i], (*v.Order)[i+1:]...)
			return
		}
	}
}

func (v Dict) clearEntries() {
	if v.dictHeader == nil {
		return
	}
	if v.data != nil {
		v.data.clear()
		return
	}
	if v.Entries != nil {
		for k := range v.Entries {
			delete(v.Entries, k)
		}
		if v.legacy != nil {
			v.legacy.keys.Store(dictKeysUnknown)
			v.legacy.sorted.Store(nil)
		}
	}
	if v.Order != nil {
		*v.Order = (*v.Order)[:0]
	}
}

func (v Dict) getEntry(key string) (DictEntry, bool) {
	if v.dictHeader == nil {
		return DictEntry{}, false
	}
	if v.data != nil {
		return v.data.get(key)
	}
	if v.Entries == nil {
		return DictEntry{}, false
	}
	e, ok := v.Entries[key]
	return e, ok
}

// DictStringKeyPrefix separates string keys from other key types.
const DictStringKeyPrefix = "s"

func (v Dict) getStringEntry(key string) (DictEntry, bool) {
	if v.dictHeader == nil {
		return DictEntry{}, false
	}
	if v.data != nil {
		if v.data.m != nil {
			slot, ok := lookupStringSlot(v.data.m, key)
			return slot.entry, ok
		}
		for _, item := range v.data.items {
			encoded := item.key
			if len(encoded) == len(key)+1 && encoded[0] == DictStringKeyPrefix[0] && encoded[1:] == key {
				return item.entry, true
			}
		}
		return DictEntry{}, false
	}
	return lookupStringKey(v.Entries, key)
}

// lookupStringKey builds the encoded key in a stack buffer: m[string(buf)] does not allocate, while a concatenation over 32 bytes does.
func lookupStringKey(m map[string]DictEntry, key string) (DictEntry, bool) {
	if len(key) >= 64 {
		entry, ok := m[DictStringKeyPrefix+key]
		return entry, ok
	}
	var buf [64]byte
	encoded := append(append(buf[:0], DictStringKeyPrefix[0]), key...)
	entry, ok := m[string(encoded)]
	return entry, ok
}

func lookupStringSlot(m map[string]dictSlot, key string) (dictSlot, bool) {
	if len(key) >= 64 {
		slot, ok := m[DictStringKeyPrefix+key]
		return slot, ok
	}
	var buf [64]byte
	encoded := append(append(buf[:0], DictStringKeyPrefix[0]), key...)
	slot, ok := m[string(encoded)]
	return slot, ok
}

func (v Dict) length() int {
	if v.dictHeader == nil {
		return 0
	}
	if v.data != nil {
		return v.data.length()
	}
	return len(v.Entries)
}

func (v Dict) entryValue(key string) Value {
	if v.dictHeader == nil {
		return nil
	}
	if v.data != nil {
		e, _ := v.data.get(key)
		return e.Value
	}
	if v.Entries == nil {
		return nil
	}
	return v.Entries[key].Value
}

func (v Dict) forEachEntry(fn func(key string, entry DictEntry) bool) {
	if v.dictHeader == nil {
		return
	}
	if v.data != nil {
		v.data.forEach(fn)
		return
	}
	if v.Entries == nil {
		return
	}
	if v.Order != nil && len(*v.Order) == len(v.Entries) {
		for _, k := range *v.Order {
			if e, ok := v.Entries[k]; ok {
				if !fn(k, e) {
					return
				}
			}
		}
		return
	}
	for _, k := range v.sortedLegacyKeys() {
		if !fn(k, v.Entries[k]) {
			return
		}
	}
}

func (v Dict) rangeEntries(fn func(key string, entry DictEntry) bool) {
	if v.dictHeader == nil {
		return
	}
	if v.data != nil {
		v.data.forEach(fn)
		return
	}
	for k, e := range v.Entries {
		if !fn(k, e) {
			return
		}
	}
}

// EntryKeys returns a fresh slice of DictKey strings in insertion
// order. Use ForEachEntry for hot iteration; EntryKeys suits loops
// whose control flow (break to an outer scope, error returns) does
// not fit a callback.
func (v Dict) EntryKeys() []string { return v.OrderedKeys() }

func (v Dict) orderedKeys() []string {
	if v.dictHeader == nil {
		return []string{}
	}
	if v.data != nil {
		return v.data.orderedKeys()
	}
	if v.Order != nil && len(*v.Order) == len(v.Entries) {
		out := make([]string, len(*v.Order))
		copy(out, *v.Order)
		return out
	}
	sorted := v.sortedLegacyKeys()
	out := make([]string, len(sorted))
	copy(out, sorted)
	return out
}

// storeMu is the lock shared by every header over this dict's storage.
func (v Dict) storeMu() *sync.Mutex {
	if v.dictHeader == nil {
		return nil
	}
	if v.data != nil {
		return &v.data.mu
	}
	if v.legacy != nil {
		return &v.legacy.mu
	}
	return nil
}

// lockStore locks the dict's storage while async tasks or shared servers run; the result is the lock to release, or nil.
func (v Dict) lockStore() *sync.Mutex {
	if !asyncActive() {
		return nil
	}
	mu := v.storeMu()
	if mu != nil {
		mu.Lock()
	}
	return mu
}

// HasOnlyStringKeys uses live store metadata; aliases and mutations share it.
func (v Dict) HasOnlyStringKeys() bool {
	if mu := v.lockStore(); mu != nil {
		defer mu.Unlock()
	}
	return v.hasOnlyStringKeys()
}

// AppendDistinctEntry adds a string-keyed entry the caller knows is not present yet, skipping the duplicate scan.
func (v Dict) AppendDistinctEntry(key string, entry DictEntry) {
	if mu := v.lockStore(); mu != nil {
		defer mu.Unlock()
	}
	v.appendDistinctEntry(key, entry)
}

func (v Dict) PutEntry(key string, entry DictEntry) {
	if mu := v.lockStore(); mu != nil {
		defer mu.Unlock()
	}
	v.putEntry(key, entry)
}

func (v Dict) DelEntry(key string) {
	if mu := v.lockStore(); mu != nil {
		defer mu.Unlock()
	}
	v.delEntry(key)
}

// Clear removes all entries.
func (v Dict) Clear() {
	if mu := v.lockStore(); mu != nil {
		defer mu.Unlock()
	}
	v.clearEntries()
}

// GetEntry looks up an entry by its DictKey string; with the other exported accessors it is the stable storage surface.
func (v Dict) GetEntry(key string) (DictEntry, bool) {
	if mu := v.lockStore(); mu != nil {
		defer mu.Unlock()
	}
	return v.getEntry(key)
}

// GetStringEntry avoids allocating an encoded key for read-only lookups.
func (v Dict) GetStringEntry(key string) (DictEntry, bool) {
	if mu := v.lockStore(); mu != nil {
		defer mu.Unlock()
	}
	return v.getStringEntry(key)
}

// Len reports the number of entries.
func (v Dict) Len() int {
	if mu := v.lockStore(); mu != nil {
		defer mu.Unlock()
	}
	return v.length()
}

// EntryValue returns the value for key, or nil when absent.
func (v Dict) EntryValue(key string) Value {
	if mu := v.lockStore(); mu != nil {
		defer mu.Unlock()
	}
	return v.entryValue(key)
}

// ForEachEntry visits entries in insertion order; the callback returns false to stop early.
func (v Dict) ForEachEntry(fn func(key string, entry DictEntry) bool) {
	if mu := v.lockStore(); mu != nil {
		var keyBuf [snapshotInline]string
		var entryBuf [snapshotInline]DictEntry
		keys, entries := v.snapshot(keyBuf[:0], entryBuf[:0], true)
		mu.Unlock()
		visitSnapshot(keys, entries, fn)
		return
	}
	v.walkEntries(fn)
}

// Snapshot returns the dict to read from: the dict itself, or a private copy of its entries while locking is on.
func (v Dict) Snapshot() Dict {
	if !asyncActive() {
		return v
	}
	out := NewDictHint(v.Len())
	v.ForEachEntry(func(key string, entry DictEntry) bool {
		out.putEntry(key, entry)
		return true
	})
	return out
}

// walkEntries is forEachEntry for a caller that may stop being alone with the dict: fn can start a task or share the dict.
func (v Dict) walkEntries(fn func(key string, entry DictEntry) bool) {
	if v.dictHeader == nil {
		return
	}
	if v.data != nil && v.data.m == nil {
		for i := 0; i < len(v.data.items); i++ {
			item := v.data.items[i]
			if !fn(item.key, item.entry) {
				return
			}
			if asyncActive() {
				v.data.visitItemsFrom(i+1, fn)
				return
			}
		}
		return
	}
	if v.data != nil {
		order := v.data.order
		for i, k := range order {
			if k == dictTombstone {
				continue
			}
			if slot, ok := v.data.m[k]; ok && !fn(k, slot.entry) {
				return
			}
			if asyncActive() {
				v.visitKeys(order[i+1:], fn)
				return
			}
		}
		return
	}
	var keys []string
	switch {
	case v.Entries == nil:
		return
	case v.Order != nil && len(*v.Order) == len(v.Entries):
		keys = *v.Order
	default:
		keys = v.sortedLegacyKeys()
	}
	for i, k := range keys {
		if e, ok := v.getEntry(k); ok && !fn(k, e) {
			return
		}
		if asyncActive() {
			v.visitKeys(keys[i+1:], fn)
			return
		}
	}
}

func (v Dict) visitKeys(keys []string, fn func(key string, entry DictEntry) bool) {
	mu := v.storeMu()
	if mu != nil {
		mu.Lock()
	}
	found := make([]string, 0, len(keys))
	entries := make([]DictEntry, 0, len(keys))
	for _, k := range keys {
		if e, ok := v.getEntry(k); ok && k != dictTombstone {
			found = append(found, k)
			entries = append(entries, e)
		}
	}
	if mu != nil {
		mu.Unlock()
	}
	visitSnapshot(found, entries, fn)
}

// RangeEntries visits entries in no particular order, for callers whose result does not depend on order.
func (v Dict) RangeEntries(fn func(key string, entry DictEntry) bool) {
	if mu := v.lockStore(); mu != nil {
		var keyBuf [snapshotInline]string
		var entryBuf [snapshotInline]DictEntry
		keys, entries := v.snapshot(keyBuf[:0], entryBuf[:0], false)
		mu.Unlock()
		visitSnapshot(keys, entries, fn)
		return
	}
	v.rangeEntries(fn)
}

// OrderedKeys returns keys in insertion order; falls back to a sort when Order is unpopulated.
func (v Dict) OrderedKeys() []string {
	if mu := v.lockStore(); mu != nil {
		defer mu.Unlock()
	}
	return v.orderedKeys()
}

// snapshotInline covers typical dicts so a locked visit copies onto the stack.
const snapshotInline = 16

// FindEntry returns an entry match accepts; match runs under the store lock, so it must only inspect the entry.
func (v Dict) FindEntry(match func(DictEntry) bool) (DictEntry, bool) {
	if mu := v.lockStore(); mu != nil {
		defer mu.Unlock()
	}
	var found DictEntry
	ok := false
	v.forEachEntry(func(_ string, e DictEntry) bool {
		if match(e) {
			found, ok = e, true
		}
		return !ok
	})
	return found, ok
}

// EntriesCopy returns a shallow copy of the entries with room for spare more.
func (v Dict) EntriesCopy(spare int) map[string]DictEntry {
	if mu := v.lockStore(); mu != nil {
		defer mu.Unlock()
	}
	entries := make(map[string]DictEntry, v.length()+spare)
	v.rangeEntries(func(k string, e DictEntry) bool {
		entries[k] = e
		return true
	})
	return entries
}

// SelectEntries appends the entries whose value keep accepts; keep runs under the store lock, so it must only inspect the value.
func (v Dict) SelectEntries(keys []string, entries []DictEntry, keep func(Value) bool) ([]string, []DictEntry) {
	if mu := v.lockStore(); mu != nil {
		defer mu.Unlock()
	}
	v.rangeEntries(func(k string, e DictEntry) bool {
		if keep(e.Value) {
			keys = append(keys, k)
			entries = append(entries, e)
		}
		return true
	})
	return keys, entries
}

// snapshot copies entries under the lock so callbacks may touch the dict without deadlocking.
func (v Dict) snapshot(keys []string, entries []DictEntry, ordered bool) ([]string, []DictEntry) {
	collect := func(k string, e DictEntry) bool {
		keys = append(keys, k)
		entries = append(entries, e)
		return true
	}
	if ordered {
		v.forEachEntry(collect)
	} else {
		v.rangeEntries(collect)
	}
	return keys, entries
}

func visitSnapshot(keys []string, entries []DictEntry, fn func(string, DictEntry) bool) {
	for i, k := range keys {
		if !fn(k, entries[i]) {
			return
		}
	}
}

// sortedLegacyKeys returns a shared slice that callers must not modify.
func (v Dict) sortedLegacyKeys() []string {
	if v.legacy != nil {
		if cached := v.legacy.sorted.Load(); cached != nil && len(*cached) == len(v.Entries) {
			return *cached
		}
	}
	keys := make([]string, 0, len(v.Entries))
	for k := range v.Entries {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	if v.legacy != nil {
		v.legacy.sorted.Store(&keys)
	}
	return keys
}

func (v Dict) TypeName() string { return "dict" }
func (v Dict) Inspect() string {
	var w inspectWalk
	return w.dict(v)
}

type DictEntry struct {
	Key   Value
	Value Value
}

type Set struct {
	Typing   *CollectionTyping
	Elements map[string]SetEntry
	Frozen   bool
	// ElementTypes preserves legacy native tags until a backing type is established.
	ElementTypes []string
}

func (v Set) TypeName() string { return "set" }
func (v Set) Inspect() string {
	var w inspectWalk
	return w.set(v)
}

func jsonQuoteString(s string) string {
	var b strings.Builder
	b.Grow(len(s) + 2)
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			if r < 0x20 {
				fmt.Fprintf(&b, `\u%04x`, r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

type SetEntry struct {
	Value Value
}

// DictPairs returns insertion-ordered [key, value] pairs, the canonical
// dict iteration view on both backends.
func DictPairs(d Dict) []Value {
	values := make([]Value, 0, d.Len())
	visit := func(_ string, entry DictEntry) bool {
		values = append(values, &List{Elements: []Value{entry.Key, entry.Value}})
		return true
	}
	if asyncActive() {
		d.ForEachEntry(visit)
	} else {
		d.forEachEntry(visit)
	}
	return values
}

// StringChars returns per-rune single-character strings, matching
// string.chars(); the canonical string iteration view on both backends.
func StringChars(s String) []Value {
	runes := []rune(s.Value)
	values := make([]Value, len(runes))
	for i, r := range runes {
		values[i] = String{Value: string(r)}
	}
	return values
}

type Range struct {
	Start     *big.Int
	End       *big.Int
	Exclusive bool
	Step      *big.Int
}

func (v Range) TypeName() string { return "range" }
func (v Range) Inspect() string {
	var sb strings.Builder
	sb.WriteString(v.Start.String())
	sb.WriteString("..")
	if v.Exclusive {
		sb.WriteByte('<')
	}
	sb.WriteString(v.End.String())
	if v.Step != nil && v.Step.Cmp(big.NewInt(1)) != 0 {
		sb.WriteString(" by ")
		sb.WriteString(v.Step.String())
	}
	return sb.String()
}

// Length returns the number of elements produced by iterating this range.
func (v Range) Length() *big.Int {
	step := v.Step
	if step.Sign() == 0 {
		return new(big.Int)
	}
	diff := new(big.Int).Sub(v.End, v.Start)
	if step.Sign() > 0 {
		if diff.Sign() < 0 {
			return new(big.Int)
		}
	} else {
		if diff.Sign() > 0 {
			return new(big.Int)
		}
		diff.Neg(diff)
		step = new(big.Int).Neg(step)
	}
	if v.Exclusive {
		count := new(big.Int).Add(diff, new(big.Int).Sub(step, big.NewInt(1)))
		return count.Div(count, step)
	}
	count := new(big.Int).Div(diff, step)
	return count.Add(count, big.NewInt(1))
}

// ContainsInt reports whether n is a value produced by iterating this range.
func (v Range) ContainsInt(n *big.Int) bool {
	step := v.Step
	if step.Sign() == 0 {
		return false
	}
	if step.Sign() > 0 {
		if n.Cmp(v.Start) < 0 {
			return false
		}
		if v.Exclusive && n.Cmp(v.End) >= 0 {
			return false
		}
		if !v.Exclusive && n.Cmp(v.End) > 0 {
			return false
		}
	} else {
		if n.Cmp(v.Start) > 0 {
			return false
		}
		if v.Exclusive && n.Cmp(v.End) <= 0 {
			return false
		}
		if !v.Exclusive && n.Cmp(v.End) < 0 {
			return false
		}
	}
	diff := new(big.Int).Sub(n, v.Start)
	rem := new(big.Int).Rem(diff, step)
	return rem.Sign() == 0
}

type Generator struct {
	mu       sync.Mutex
	elements []Value
	index    int
	next     func(stepper any) (Value, bool, error)
	close    func(stepper any) error
	closed   bool
	// prefetch backs done(): it peeks one item ahead; Next consumes it first.
	prefetched  Value
	hasPrefetch bool
}

func NewGeneratorFromSlice(elements []Value) *Generator {
	return &Generator{elements: append([]Value(nil), elements...)}
}

func NewGenerator(next func() (Value, bool, error)) *Generator {
	return &Generator{next: func(any) (Value, bool, error) { return next() }}
}

// NewSteppedGenerator makes a generator whose steps and close are told which runtime asked for them.
func NewSteppedGenerator(next func(stepper any) (Value, bool, error), close func(stepper any) error) *Generator {
	return &Generator{next: next, close: close}
}

func (v *Generator) TypeName() string { return "generator" }
func (v *Generator) Inspect() string  { return "<generator>" }
func (v *Generator) Next() (Value, bool, error) {
	return v.NextFor(nil)
}

// NextFor is Next with the runtime advancing it named, so a generator body can read that caller's view of shared state.
func (v *Generator) NextFor(stepper any) (Value, bool, error) {
	if v == nil {
		return nil, false, nil
	}
	v.mu.Lock()
	if v.hasPrefetch {
		value := v.prefetched
		v.prefetched = nil
		v.hasPrefetch = false
		v.mu.Unlock()
		return value, true, nil
	}
	if v.closed {
		v.mu.Unlock()
		return nil, false, nil
	}
	v.mu.Unlock()
	if v.next != nil {
		return v.next(stepper)
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.index >= len(v.elements) {
		return nil, false, nil
	}
	value := v.elements[v.index]
	v.index++
	return value, true, nil
}

// PeekDone reports exhaustion by prefetching one item; Next consumes
// the prefetched item first, so done() never loses a value.
func (v *Generator) PeekDone() (bool, error) {
	return v.PeekDoneFor(nil)
}

// PeekDoneFor is PeekDone with the advancing runtime named, as for NextFor.
func (v *Generator) PeekDoneFor(stepper any) (bool, error) {
	v.mu.Lock()
	if v.hasPrefetch {
		v.mu.Unlock()
		return false, nil
	}
	v.mu.Unlock()
	value, ok, err := v.NextFor(stepper)
	if err != nil {
		return false, err
	}
	if !ok {
		return true, nil
	}
	v.mu.Lock()
	v.prefetched = value
	v.hasPrefetch = true
	v.mu.Unlock()
	return false, nil
}

// Close ends the generator, returning an error or exit its cleanup raised.
func (v *Generator) Close() error {
	return v.CloseFor(nil)
}

// CloseFor is Close with the runtime ending it named, as for NextFor.
func (v *Generator) CloseFor(stepper any) error {
	if v == nil {
		return nil
	}
	v.mu.Lock()
	if v.closed {
		v.mu.Unlock()
		return nil
	}
	v.closed = true
	closeFn := v.close
	v.mu.Unlock()
	if closeFn != nil {
		return closeFn(stepper)
	}
	return nil
}

// BoundMethod is a method bound to its receiver, dispatched on whichever evaluator calls it.
type BoundMethod struct {
	Label     string
	Overloads []Function
	Instance  *Instance
	// Rebuild makes the same value over copied overloads and receiver.
	Rebuild func(overloads []Function, instance *Instance) Function
}

type Function struct {
	// DecoratorOriginal identifies the body behind executable decorator wrappers.
	DecoratorOriginal bool
	// AsyncInline marks a decorated async function's original body: it already runs inside the decorated call's Task.
	AsyncInline bool
	// DecoratedAsync marks the wrapper of a decorated async function, whose whole call runs as one Task.
	DecoratedAsync bool
	// WrapperLabel names a decorator wrapper in its own argument errors, since the wrapper carries the decorated name.
	WrapperLabel string
	// ReceiverBound marks a method value whose Env already binds its own this, so a caller's receiver must not replace it.
	ReceiverBound bool
	// DecoratedReceiver is the instance a method value of such a decorated method was taken from.
	DecoratedReceiver *Instance
	// Bound, when set, is the reflected method this function invokes on the calling evaluator.
	Bound *BoundMethod
	// OverloadOwner is the instance or class whose overloads of Name a VM method value selects from per call; nil for other functions.
	OverloadOwner Value
	// ReceiverFirst marks a method reflected from its class: the receiver is passed before the declared parameters.
	ReceiverFirst bool
	// UnboundClass is the class a receiver-first method was reflected from.
	UnboundClass *Class
	// Identity distinguishes separately created closures and method values for `is`.
	Identity       *FunctionIdentity
	Name           string
	Doc            string
	TypeParameters []string
	// OuterTypeParameters are enclosing scopes' type parameters, unchecked when unbound.
	OuterTypeParameters []string
	// ClassTypeParameters are the lexically enclosing class's type parameters, which cast as any when unbound.
	ClassTypeParameters []string
	// DefaultOwnerModule/DefaultOwnerName identify the interface an interface default method belongs to.
	DefaultOwnerModule   string
	DefaultOwnerName     string
	TypeParamConstraints map[string]*ast.TypeRef
	Parameters           []ast.Parameter
	ReturnType           *ast.TypeRef
	Body                 *ast.BlockStatement
	Env                  *Environment
	Decorators           []ast.Decorator
	Target               string
	Async                bool
	IsGenerator          bool
	Native               func(this *Instance, args []Value) (Value, error)
	ForwardThis          bool
	// OriginalParameters preserve the public signature across decorators.
	OriginalParameters []ast.Parameter
	ParameterOnly      bool
	OriginalEnv        *Environment
	OriginalReturnType *ast.TypeRef
	OriginalBody       *ast.BlockStatement
	// OwnerClass is set when the function is a class method/constructor; it
	// identifies the lexical class for `parent(...)` resolution, which must
	// dispatch on the declaring class rather than the runtime instance class
	// (otherwise `parent` inside a parent's body would re-enter that same
	// parent through the subclass's instance).
	OwnerClass *Class
	// LexicalClass is the class a nested function or closure was written in, which its parent calls resolve from.
	LexicalClass *Class
	// OwnerEnum names the enum an enum method belongs to, for labels only.
	OwnerEnum string
	// TypeBindings captures the enclosing generic function's type
	// parameter bindings at the moment this function value was created.
	// Anonymous functions (lambdas) and references to generic top-level
	// functions both pick this up so that an inner `T x` parameter
	// resolves against the outer call site's concrete bindings.
	// Mirror of BytecodeClosure.TypeBindings on the VM side.
	TypeBindings map[string]string
	// DefinitionModule / DefinitionLine / DefinitionColumn capture the
	// source position of the function declaration, surfaced by
	// reflect.location.
	DefinitionModule string
	DefinitionLine   int
	DefinitionColumn int
	DefinitionPath   string
	// BridgeInvoke (host typed any to avoid a runtime->bytecode import cycle) runs a bridged callback threading the invoking worker as a synchronous re-entry host; nil for non-bridged functions.
	BridgeInvoke func(host any, args []Value) (Value, error)
	// ScopedInvoke runs a bridged callback with caller as its native caller, so handles it opens belong to the caller's cleanup scope; nil for non-bridged functions.
	ScopedInvoke func(caller any, args []Value) (Value, error)
	// Metadata carries the source bytecode function's reflection metadata when this is a module-boundary bridge wrapper; nil for genuine native functions.
	Metadata *FunctionMetadata
	// RequestOwned marks a callback an isolated request registered, already bound to its copies.
	RequestOwned bool
	// BridgeOrigin is the home-VM callable a bridge wrapper stands for, so a value handed back unchanged is recognised as the original.
	BridgeOrigin Value
	// BridgeIsolated marks a bridge that runs each call per-request isolated.
	BridgeIsolated bool
	// NativeNamed invokes a bridge wrapper with named-argument metadata so the home function's declared defaults engage, naming the invoking worker (typed any to avoid an import cycle); nil for genuine natives.
	NativeNamed func(caller any, args []Value, names []string) (Value, error)
	// NativeKey ("module.name") marks a native module function used as a value; each runtime calls it as a direct native call.
	NativeKey string
	// PrimitiveReceiver and PrimitiveMethod mark a primitive's method used as a value, called on the live receiver.
	PrimitiveReceiver Value
	PrimitiveMethod   string
	// NativeTyped preserves explicit invocation types across a bytecode bridge.
	NativeTyped func(host any, args []Value, names []string, types []string) (Value, error)
	// NativeFrom is Native naming the invoking worker (host typed any to avoid an import cycle), set on cross-module method wrappers and reflected unbound methods so the call runs for its invoker; it dispatches exactly as Native does.
	NativeFrom func(caller any, this *Instance, args []Value) (Value, error)
	// MethodTarget lets the home module's VM enter a bound method value's method directly; anything rewriting the callables must clear it.
	MethodTarget *BoundMethodTarget
	// Rebinding lets a deep copy rebuild this value around a copy of its receiver or bridged closure; anything rewriting the callables must clear it.
	Rebinding *MethodRebinding
}

// MethodRebinding is the value a callable is bound to (a method receiver or a bridged closure) and how to rebuild it around a copy.
type MethodRebinding struct {
	Receiver Value
	Rebind   func(receiver Value) (Function, bool)
	// Bridged marks a native-boundary wrapper whose Receiver is the VM closure it stands for.
	Bridged bool
}

// BoundMethodTarget is the method and receiver a bytecode bound method value calls.
type BoundMethodTarget struct {
	Module   string
	Index    int64
	Instance *Instance
}

func (v Function) TypeName() string { return "func" }
func (v Function) Inspect() string {
	if v.Name != "" && v.Name != "<closure>" {
		return "<func " + v.Name + ">"
	}
	return "<func>"
}

func (v Function) CallParameters() []ast.Parameter {
	if v.OriginalEnv != nil {
		return v.OriginalParameters
	}
	return v.Parameters
}

type OverloadedFunction struct {
	TypeArguments []string
	Name          string
	Overloads     []Function
	Callables     []Value
	Signatures    []Value
	Defaults      [][]Value
	// Set for an exported bytecode overload set; a cross-module member call selects a home-chunk overload by Indices.
	Module  string
	Indices []int64
	// DirectCall marks the callee of a single call to a named function, whose expected type takes part in the choice.
	DirectCall bool
}

func (v OverloadedFunction) TypeName() string { return "func" }
func (v OverloadedFunction) Inspect() string {
	if len(v.Overloads) == 1 {
		return functionDisplay(v.Name)
	}
	if v.Name != "" {
		return "<overloaded func " + v.Name + ">"
	}
	return "<overloaded func>"
}

type DecoratorMetadata struct {
	Name      string
	Target    string
	Position  int64
	Overload  int64
	Args      []Value
	NamedArgs map[string]Value
	Line      int64
	Column    int64
}

// DecoratorThunk is a VM decorator argument compiled to a zero-parameter module function; readers call it in the declaring module.
type DecoratorThunk struct {
	Function int64
	Type     bool
	Source   string
}

func (DecoratorThunk) TypeName() string  { return "decoratorArgument" }
func (v DecoratorThunk) Inspect() string { return v.Source }

type ParameterMetadata struct {
	Name       string
	Type       string
	Variadic   bool
	HasDefault bool
	Decorators []DecoratorMetadata
}

type FunctionMetadata struct {
	Name           string
	Target         string
	Doc            string
	TypeParameters []string
	Parameters     []ParameterMetadata
	ReturnType     string
	Async          bool
	Generator      bool
	Variadic       bool
	Decorators     []DecoratorMetadata
	// Module / DefLine / DefColumn capture the source position of
	// the function's `func` keyword. Surfaced by reflect.location.
	// Empty / zero when the function did not originate from a
	// bytecode chunk (e.g. native stdlib functions).
	Module    string
	DefLine   int64
	DefColumn int64
	// Overloads holds the signature of every form of an overloaded VM method value.
	Overloads []Function
}

type ClassMetadata struct {
	Name          string
	Doc           string
	Parent        string
	Fields        []string
	Methods       []string
	StaticMethods []string
	Interfaces    []string
	// Module / DefLine / DefColumn capture the source position of
	// the class's `class` keyword. Surfaced by reflect.location.
	Module    string
	DefLine   int64
	DefColumn int64
}

type DecoratorTarget struct {
	Target     string
	Module     string
	Decorators []DecoratorMetadata
	Function   *FunctionMetadata
	Class      *ClassMetadata
	Callable   Value
}

// TypeName reports the kind of the reflected value, as the evaluator names the value itself.
func (v DecoratorTarget) TypeName() string {
	if v.Target == "class" {
		return "class"
	}
	return "func"
}

func (v DecoratorTarget) Inspect() string {
	if v.reflectsCallable() {
		return functionDisplay(v.Function.Name)
	}
	if v.Target == "class" && v.Class != nil {
		return "<class " + v.Class.Name + ">"
	}
	return "<reflect " + v.Target + ">"
}

// reflectsCallable reports a reflected callable, which presents as the function it wraps, as on the evaluator.
func (v DecoratorTarget) reflectsCallable() bool {
	return v.Callable != nil && v.Function != nil
}

type Module struct {
	Name      string
	Canonical string
	// Exports is nil on a request's copy; read members through Export or ExportedValue.
	Exports map[string]Value
	// TypeAliases maps exported `type` aliases to their target, with module qualifiers canonical.
	TypeAliases map[string]string
	// Vars maps exported variables to their VM global slot (-1 on the evaluator); Exports holds only their import-time value.
	Vars map[string]int64
	// Env is the evaluator module scope that Vars read from.
	Env *Environment
	// shared marks a module a request copy would reproduce unchanged; see MarkShared.
	shared bool
	// request is set on an isolated request's copy.
	request *requestExports
}

// MarkShared records, once its exports are final, whether every export copies as is, so requests share the module.
func (v *Module) MarkShared() {
	if v.Env != nil {
		return
	}
	for _, value := range v.Exports {
		if !CopiesAsIs(value) {
			return
		}
	}
	v.shared = true
}

func (v *Module) TypeName() string { return "module" }
func (v *Module) Inspect() string  { return "<module " + v.Name + ">" }

// BoundAs is the module as bound under name; the copy shares its state, since a cached module keeps the name it was first loaded under.
func (v *Module) BoundAs(name string) *Module {
	if v == nil || name == "" || v.Name == name {
		return v
	}
	bound := *v
	bound.Name = name
	return &bound
}

// Export returns a member, reading an exported variable's current value from the evaluator module scope.
func (v *Module) Export(name string) (Value, bool) {
	if v.Env != nil && len(v.Vars) > 0 {
		if _, ok := v.Vars[name]; ok {
			return v.Env.Get(name)
		}
	}
	return v.ExportedValue(name)
}

// ImportedVar is the binding `from M import x` creates for an exported variable, so reads see M's current value.
type ImportedVar struct {
	Module  string
	Name    string
	Slot    int64
	Env     *Environment
	Initial Value
}

func (v *ImportedVar) TypeName() string { return v.Initial.TypeName() }
func (v *ImportedVar) Inspect() string  { return v.Initial.Inspect() }

type BytecodeFunction struct {
	TypeBindings   map[string]string
	Module         string
	Name           string
	Doc            string
	TypeParameters []string
	Index          int64
	Raw            bool
	ParameterOnly  bool
	Parameters     []ParameterMetadata
	ReturnType     string
	// DeclaredReturnType keeps the type arguments ReturnType erases, for reflection.
	DeclaredReturnType string
	Async              bool
	Variadic           bool
	Decorators         []DecoratorMetadata
	// DefLine / DefColumn capture the source position of the
	// function declaration, surfaced by reflect.location.
	DefLine   int64
	DefColumn int64
	// ReceiverClass names an interface default after the implementing class it runs for.
	ReceiverClass string
}

func (v BytecodeFunction) TypeName() string { return "func" }
func (v BytecodeFunction) Inspect() string  { return functionDisplay(v.Name) }

// functionDisplay renders a compiled function name the way the evaluator does: bare name, no class or module prefix.
func functionDisplay(name string) string {
	if dot := strings.LastIndexByte(name, '.'); dot >= 0 {
		name = name[dot+1:]
	}
	if name == "" || name == "<closure>" {
		return "<func>"
	}
	return "<func " + name + ">"
}

type BytecodeClosure struct {
	FunctionIndex int64
	Name          string
	Module        string
	Upvalues      []Value
	// Identity distinguishes separately created capture-free function literals for `is`.
	Identity *FunctionIdentity
	// TypeBindings captures the enclosing generic function's type
	// parameter bindings at the moment the closure was created. When
	// the closure later runs, these bindings are planted into its call
	// frame so that an anonymous function declared inside `func f<T>(...)`
	// can still reference `T` as a parameter type or in `instanceof T`
	// checks. A named generic function passed by reference (compiled
	// to OpMakeClosure with zero upvalues) is treated symmetrically.
	// Nil when the closure was created outside any generic scope.
	TypeBindings map[string]string
	// AsyncInline marks a decorated nested async function's original body: it already runs inside the decorated call's Task.
	AsyncInline bool
}

func (v BytecodeClosure) TypeName() string { return "func" }
func (v BytecodeClosure) Inspect() string  { return functionDisplay(v.Name) }

// PendingFunction holds a nested function's slot until its declaration runs.
type PendingFunction struct {
	Name string
}

func (PendingFunction) TypeName() string { return "null" }
func (PendingFunction) Inspect() string  { return "null" }

// DeletedVariable holds a captured or global variable's slot after del.
type DeletedVariable struct {
	Name string
}

func (DeletedVariable) TypeName() string { return "null" }
func (DeletedVariable) Inspect() string  { return "null" }

type BytecodeClass struct {
	Module              string
	Name                string
	Doc                 string
	Index               int64
	Parent              string
	Fields              []string
	Interfaces          []string
	Decorators          []DecoratorMetadata
	MethodDecorators    map[string][]DecoratorMetadata
	StaticDecorators    map[string][]DecoratorMetadata
	MethodMetadata      map[string][]FunctionMetadata
	StaticMetadata      map[string][]FunctionMetadata
	StaticConsts        []string
	ConstructorMetadata []FunctionMetadata
	// Destructor describes `func ~Name()`, nil when the class declares none.
	Destructor *FunctionMetadata
	Immutable  bool
	// True for the class value passed to a class decorator so
	// calling the captured class from inside the decorator's
	// closure bypasses the swap and doesn't recurse.
	Raw bool
	// DefLine / DefColumn capture the source position of the
	// class declaration, surfaced by reflect.location.
	DefLine   int64
	DefColumn int64
}

func (v BytecodeClass) TypeName() string { return "class" }
func (v BytecodeClass) Inspect() string  { return "<class " + v.Name + ">" }

type NativeObject struct {
	Kind string
	ID   int64
	// Payload optionally holds a GC-managed native value (e.g. a string builder) so the handle needs no global registry entry.
	Payload any
}

func (v NativeObject) TypeName() string { return v.Kind }
func (v NativeObject) Inspect() string  { return "<" + v.Kind + ">" }

type EnumVariantDefRuntime struct {
	Name         string
	FieldCount   int
	BackingValue Value
	// FieldTypes holds the payload types as written.
	FieldTypes []string
}

// EnumPayloadTypes renders a variant's payload types as written.
func EnumPayloadTypes(types []*ast.TypeRef) []string {
	out := make([]string, len(types))
	for i, t := range types {
		out[i] = t.WrittenString()
	}
	return out
}

type EnumDef struct {
	Name        string
	Doc         string
	DefLine     int64
	DefColumn   int64
	BackingType string
	Variants    []EnumVariantDefRuntime
	// Module is the enum's home module; the VM routes a method call to that
	// module's chunk when it differs from the executing VM's module.
	Module string
	// Implements names the interfaces the enum conforms to (reflect + dispatch).
	Implements []string
	// ImplementsArguments parallels Implements with each clause's type arguments.
	ImplementsArguments [][]string
	// Methods holds compiled instance methods, keyed lowercased. The
	// evaluator populates Functions directly; the VM populates Indices into
	// the chunk's function table (only the latter is serialized to .gbc).
	Methods map[string][]Function
	// MethodIndices is the VM's method table: lowercased name -> chunk
	// function indices. Round-trips through the .gbc encoding.
	MethodIndices map[string][]int64
	interfaces    atomic.Pointer[[]*Interface]
}

func (v *EnumDef) Interfaces() []*Interface {
	if list := v.interfaces.Load(); list != nil {
		return *list
	}
	return nil
}

// First binding wins: VMs sharing a chunk may bind the same enum concurrently.
func (v *EnumDef) BindInterfaces(list []*Interface) {
	v.interfaces.CompareAndSwap(nil, &list)
}

// InterfaceArguments returns the type arguments the enum's implements clause gives iface.
func (v *EnumDef) InterfaceArguments(iface *Interface) []string {
	for i, name := range v.Implements {
		if i < len(v.ImplementsArguments) && (strings.EqualFold(name, iface.Name) || strings.EqualFold(bareTypeName(name), bareTypeName(iface.Name))) {
			return v.ImplementsArguments[i]
		}
	}
	return nil
}

func (v *EnumDef) InterfacesBound() bool {
	return v.interfaces.Load() != nil
}

func (v *EnumDef) TypeName() string { return v.Name }
func (v *EnumDef) Inspect() string  { return "<enum " + v.Name + ">" }

type EnumVariant struct {
	Enum    *EnumDef
	Variant string
	Fields  []Value
}

func (v EnumVariant) TypeName() string { return v.Enum.Name }
func (v EnumVariant) Inspect() string {
	var w inspectWalk
	return w.variant(v)
}

// EnumBuiltinMemberNames lists the members every enum (or, with variant, every variant) carries besides its methods.
func EnumBuiltinMemberNames(enum *EnumDef, variant bool) []string {
	backed := enum.BackingType != ""
	if variant {
		names := []string{"fields", "variant"}
		if backed {
			names = append(names, "value")
		}
		return names
	}
	names := []string{"fromName", "values"}
	if backed {
		names = append(names, "from", "tryFrom")
	}
	for _, v := range enum.Variants {
		names = append(names, v.Name)
	}
	return names
}

// IsTypeReferenceValue reports whether a name's value denotes a type, so a match case tests membership rather than equality.
func IsTypeReferenceValue(value Value) bool {
	switch value.(type) {
	case *Class, BytecodeClass, *BytecodeClass, *Interface, *EnumDef, Type:
		return true
	}
	return false
}

// IsClassValue reports whether value is a class that calling would construct.
func IsClassValue(value Value) bool {
	switch value.(type) {
	case *Class, BytecodeClass, *BytecodeClass, BoundClass:
		return true
	}
	return false
}

// CaseNameIsType reports whether a case name's value is tested as a type; a callable name is a constructor such as a native class.
func CaseNameIsType(value Value) bool {
	if _, isFunction := value.(Function); isFunction {
		return true
	}
	return IsTypeReferenceValue(value)
}

// EnumVariantMember resolves Enum.Variant: a nullary variant is its value, a tagged one is its constructor.
func EnumVariantMember(enum *EnumDef, name string) (Value, error) {
	for _, variant := range enum.Variants {
		if !strings.EqualFold(variant.Name, name) {
			continue
		}
		if variant.FieldCount == 0 {
			return EnumVariant{Enum: enum, Variant: variant.Name}, nil
		}
		capturedName := variant.Name
		return Function{
			Name: enum.Name + "." + variant.Name,
			Native: func(_ *Instance, args []Value) (Value, error) {
				return EnumVariant{Enum: enum, Variant: capturedName, Fields: args}, nil
			},
		}, nil
	}
	return nil, fmt.Errorf("enum %s has no variant %s", enum.Name, name)
}

// EnumStaticMethod implements the type-level enum surface (values/fromName)
// from one source so both backends stay byte-identical. ok is false when name
// is not a static method, letting the caller fall through to its variant logic.
// Only nullary variants participate: a bare name cannot construct a tagged one.
func EnumStaticMethod(enum *EnumDef, name string, args []Value) (Value, bool, error) {
	switch name {
	case "values":
		if len(args) != 0 {
			return nil, true, fmt.Errorf("enum %s.values expects 0 arguments, got %d", enum.Name, len(args))
		}
		elems := make([]Value, 0, len(enum.Variants))
		for _, v := range enum.Variants {
			if v.FieldCount == 0 {
				elems = append(elems, EnumVariant{Enum: enum, Variant: v.Name})
			}
		}
		return &List{Elements: elems}, true, nil
	case "fromName":
		if len(args) != 1 {
			return nil, true, fmt.Errorf("enum %s.fromName expects 1 argument, got %d", enum.Name, len(args))
		}
		s, ok := args[0].(String)
		if !ok {
			return nil, true, fmt.Errorf("enum %s.fromName expects a string argument, got %s", enum.Name, args[0].TypeName())
		}
		for _, v := range enum.Variants {
			if v.FieldCount == 0 && v.Name == s.Value {
				return EnumVariant{Enum: enum, Variant: v.Name}, true, nil
			}
		}
		return Null{}, true, nil
	case "from", "tryFrom":
		if enum.BackingType == "" {
			return nil, true, fmt.Errorf("enum %s.%s is only available on backed enums", enum.Name, name)
		}
		if len(args) != 1 {
			return nil, true, fmt.Errorf("enum %s.%s expects 1 argument, got %d", enum.Name, name, len(args))
		}
		if args[0].TypeName() != enum.BackingType {
			return nil, true, fmt.Errorf("enum %s.%s expects a %s argument, got %s", enum.Name, name, enum.BackingType, args[0].TypeName())
		}
		for _, v := range enum.Variants {
			if valuesIdentical(args[0], v.BackingValue) {
				return EnumVariant{Enum: enum, Variant: v.Name}, true, nil
			}
		}
		if name == "tryFrom" {
			return Null{}, true, nil
		}
		return nil, true, fmt.Errorf("enum %s has no variant backed by %s", enum.Name, args[0].Inspect())
	}
	return nil, false, nil
}

func EnumVariantBackingValue(ev EnumVariant) (Value, bool) {
	if ev.Enum == nil || ev.Enum.BackingType == "" {
		return nil, false
	}
	for _, v := range ev.Enum.Variants {
		if strings.EqualFold(v.Name, ev.Variant) && v.BackingValue != nil {
			return v.BackingValue, true
		}
	}
	return nil, false
}

func valuesIdentical(left, right Value) bool {
	switch l := left.(type) {
	case String:
		r, ok := right.(String)
		return ok && l.Value == r.Value
	case SmallInt:
		switch r := right.(type) {
		case SmallInt:
			return l.Value == r.Value
		case Int:
			return r.Value.IsInt64() && l.Value == r.Value.Int64()
		}
	case Int:
		switch r := right.(type) {
		case SmallInt:
			return l.Value.IsInt64() && l.Value.Int64() == r.Value
		case Int:
			return l.Value.Cmp(r.Value) == 0
		}
	}
	return false
}

type TaskResult struct {
	Value Value
	Err   error
}

type Task struct {
	cancelOnce sync.Once
	done       chan struct{}
	cancel     chan struct{}
	mu         sync.Mutex
	result     TaskResult
	completed  bool
	cancelled  bool
	running    int
	counted    bool
}

func NewTask() *Task {
	return &Task{done: make(chan struct{}), cancel: make(chan struct{})}
}

func NewCompletedTask(value Value, err error) *Task {
	task := NewTask()
	task.Complete(value, err)
	return task
}

func (v *Task) TypeName() string { return "Task" }
func (v *Task) Inspect() string  { return "<Task>" }

func (v *Task) Complete(value Value, err error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.completeLocked(value, err)
}

func (v *Task) completeLocked(value Value, err error) {
	if v.completed {
		return
	}
	if value == nil {
		value = Null{}
	}
	v.completed = true
	v.result = TaskResult{Value: value, Err: err}
	close(v.done)
}

// Cancel signals that the task should stop. Producers that respect
// cancellation can watch CancelChan() and bail out. If the task has
// not yet completed, Cancel also resolves it with a "task cancelled"
// runtime error so any subsequent Await unblocks. Idempotent.
func (v *Task) Cancel() {
	v.cancelOnce.Do(func() {
		v.mu.Lock()
		v.cancelled = true
		if v.running > 0 && !v.counted {
			v.counted = true
			cancelledRunning.Add(1)
		}
		// Resolve under the same lock, or a body that sees the cancel and catches it can complete the task with its own value first.
		v.completeLocked(Null{}, ErrTaskCancelled)
		v.mu.Unlock()
		close(v.cancel)
		announceCancel()
	})
}

func (v *Task) setRunning(on bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if on {
		v.running++
		if v.cancelled && !v.counted {
			v.counted = true
			cancelledRunning.Add(1)
		}
		return
	}
	v.running--
	if v.running == 0 && v.counted {
		v.counted = false
		cancelledRunning.Add(-1)
	}
}

// Cancelled reports whether Cancel has been called.
func (v *Task) Cancelled() bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.cancelled
}

// CancelChan exposes the cancel signal channel so async producers can
// race their own work against the cancellation.
func (v *Task) CancelChan() <-chan struct{} {
	return v.cancel
}

// DoneChan exposes the completion channel so callers can race
// completion against other channels (e.g., timeout, sibling-task
// failures).
func (v *Task) DoneChan() <-chan struct{} {
	return v.done
}

func (v *Task) Await() TaskResult {
	<-v.done
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.result
}

func (v *Task) Done() bool {
	select {
	case <-v.done:
		return true
	default:
		return false
	}
}

type Error struct {
	Class      string
	Message    string
	StackTrace string
	Fields     map[string]Value
	// Type is the declared class the error was constructed from; nil for a built-in class or one errors.new only names.
	Type *Class
	// Object is the user error-class instance this error was thrown from.
	Object *Instance
	// Parents names the ancestors of an error that has no class value.
	Parents []string
	// Fatal marks an error that no try/catch may intercept (not even
	// catch(any)); it always unwinds to the top. Used for FatalError,
	// VM corruption, and stack-overflow conditions.
	Fatal bool
	// TraceFn lazily formats the stack trace. The VM captures a cheap
	// frame snapshot at throw time and defers the (O(frames)) string
	// formatting until errors.stackTrace / display actually needs it, so
	// a caught-and-discarded runtime fault pays no trace-formatting cost.
	// When StackTrace is non-empty it takes precedence (eager path).
	TraceFn func() string
	// TraceFrames holds the structured trace (innermost first) populated at throw time.
	TraceFrames    []StackFrame
	ErrorLine      int
	TopLevelLine   int
	TopLevelSource FrameSource
	// CallerLinked marks TraceFrames as already running through every calling module up to the top level.
	CallerLinked bool
	traceTip     *traceTip
	traceSealed  bool
	traceBody    uint64
}

// traceTip records the end of the last append to a TraceFrames backing array, so only the copy holding that end may extend it in place.
type traceTip struct {
	mu   sync.Mutex
	base *StackFrame
	n    int
}

// AppendOuterFrames appends caller frames to the trace; repeated appends as an error unwinds cost linear, not quadratic, copying.
func (v *Error) AppendOuterFrames(outer []StackFrame) {
	n := len(v.TraceFrames)
	if t := v.traceTip; t != nil && cap(v.TraceFrames)-n >= len(outer) {
		t.mu.Lock()
		if t.base == unsafe.SliceData(v.TraceFrames) && t.n == n {
			v.TraceFrames = append(v.TraceFrames, outer...)
			t.n = len(v.TraceFrames)
			t.mu.Unlock()
			return
		}
		t.mu.Unlock()
	}
	frames := make([]StackFrame, n, 2*(n+len(outer))+8)
	copy(frames, v.TraceFrames)
	v.TraceFrames = append(frames, outer...)
	v.traceTip = &traceTip{base: unsafe.SliceData(v.TraceFrames), n: len(v.TraceFrames)}
}

func (v Error) TypeName() string { return v.Class }

// ResolvedStackTrace returns the first available trace: eager StackTrace, TraceFn, then FramesTrace.
func (v Error) ResolvedStackTrace() string {
	if v.StackTrace != "" {
		return v.StackTrace
	}
	if v.TraceFn != nil {
		return v.TraceFn()
	}
	if t := v.FramesTrace(); t != "" {
		return t
	}
	return ""
}

// FramesTrace renders TraceFrames in the stored-StackTrace convention (no leading newline, no header).
func (v Error) FramesTrace() string {
	if len(v.TraceFrames) == 0 && v.TopLevelLine == 0 {
		return ""
	}
	u := UncaughtError{Class: v.Class, ErrorLine: v.ErrorLine, Frames: CollapseFrames(v.TraceFrames), TopLevelLine: v.TopLevelLine, TopLevelSource: v.TopLevelSource}
	full := u.Render()
	idx := strings.Index(full, "\n")
	if idx < 0 {
		return ""
	}
	return strings.TrimPrefix(full[idx:], "\n")
}

// HasStackTrace reports whether any trace (eager, lazy, or structured) is available.
func (v Error) HasStackTrace() bool {
	return strings.TrimSpace(v.StackTrace) != "" || v.TraceFn != nil || len(v.TraceFrames) > 0 || v.TopLevelLine > 0
}

// IsFatal reports whether the error must bypass every try/catch (even
// catch(any)) and unwind to the top. True for the FatalError class and
// for errors explicitly flagged Fatal (VM corruption, stack overflow).
func (v Error) IsFatal() bool {
	if v.Fatal {
		return true
	}
	return v.Class == "FatalError" && v.Type == nil
}

func (v Error) Inspect() string {
	if v.Message == "" {
		return v.Class
	}
	return v.Class + ": " + v.Message
}

type ErrorStackFrame struct {
	Function string
	Line     int64
	Module   string
	File     string
	Entry    bool
}

func (v ErrorStackFrame) TypeName() string { return "errors.Frame" }
func (v ErrorStackFrame) Inspect() string {
	if v.Line > 0 {
		return fmt.Sprintf("<errors.Frame %s:%d>", v.Function, v.Line)
	}
	return "<errors.Frame " + v.Function + ">"
}

type ErrorStackTrace struct {
	Raw    string
	Frames []ErrorStackFrame
}

func (v ErrorStackTrace) TypeName() string { return "errors.StackTrace" }
func (v ErrorStackTrace) Inspect() string {
	return fmt.Sprintf("<errors.StackTrace %d frame(s)>", len(v.Frames))
}

type Type struct {
	Name string
}

func (v Type) TypeName() string { return "Type" }
func (v Type) Inspect() string  { return v.Name }

var builtinTypeNames = map[string]bool{
	"string": true, "int": true, "float": true, "decimal": true,
	"bool": true, "bytes": true, "any": true, "void": true,
	"null": true, "list": true, "dict": true, "set": true,
	"range": true, "func": true, "generator": true, "iterable": true,
}

// IsBuiltinTypeName reports a built-in type keyword; a type written in any other letter case names a user type, since checking lower-cases the rest.
func IsBuiltinTypeName(name string) bool {
	return builtinTypeNames[name]
}

type Field struct {
	Name string
	Type *ast.TypeRef
	// TypeName is the declared type for VM-built classes, which carry no AST.
	TypeName string
	// CheckType is Type with aliases resolved, used for runtime write checks.
	CheckType *ast.TypeRef
	// ShownType is the type as a message names it, when the checked type had to be qualified.
	ShownType string
	// FromInterface marks a field the class has only because an interface requires it.
	FromInterface bool
	Default       ast.Expression
	// DefaultValue preserves VM literal defaults across module boundaries.
	DefaultValue Value
	// DefaultFunc computes a VM non-literal default in the declaring module.
	DefaultFunc func(caller any, instance *Instance) (Value, error)
	DefaultLine int
	Doc         string // docblock (## or /** */) immediately before the field, surfaced via reflect.fields.
	// Decorators is the list of @-prefixed annotations applied to
	// the field declaration inside a class body. They are pure
	// metadata - the runtime never executes them automatically;
	// frameworks read them via `reflect.fields(cls)` to drive
	// validation, serialization, etc.
	Decorators []ast.Decorator
	// DecoratorMeta carries field annotations as VM runtime metadata, preserving literal arg values an AST round-trip would drop cross-module.
	DecoratorMeta []DecoratorMetadata
}

// IsBuiltinClass reports whether a class is provided by the runtime rather than declared in Geblang source.
func IsBuiltinClass(class *Class) bool {
	return class != nil && !class.Declared
}

type Class struct {
	Name                 string
	Doc                  string
	Module               string
	TypeParameters       []string
	TypeParamConstraints map[string]*ast.TypeRef
	Parent               *Class
	// ParentArguments captures the type arguments supplied at class
	// declaration time. For `class Sub extends Base<string, int>` this
	// is ["string", "int"]. Empty when the parent is non-generic or
	// declared without type args.
	ParentArguments []string
	// ParentType is the extends clause as written, type arguments included.
	ParentType string
	Implements []*Interface
	// ImplementsArguments parallels Implements with each clause's type arguments.
	ImplementsArguments [][]string
	Decorators          []ast.Decorator
	Fields              []Field
	// SkippedFields holds the fields, by depth, whose starting value another class of the chain supplies; nil when there are none.
	SkippedFields map[FieldAt]bool
	// SetOnceFields names every set-once field of an instance, inherited ones included.
	SetOnceFields  []string
	Methods        map[string][]Function
	StaticMethods  map[string][]Function
	MethodMetadata map[string][]FunctionMetadata
	StaticMetadata map[string][]FunctionMetadata
	StaticValues   map[string]Value
	// StaticTypes holds the alias-resolved declared type of each typed static field.
	StaticTypes map[string]*ast.TypeRef
	// StaticFieldDecorators holds each static field's decorators; callable ones are write barriers.
	StaticFieldDecorators map[string][]ast.Decorator
	// FieldChecks caches resolved field types for runtime write checks; nil disables caching.
	FieldChecks  *sync.Map
	Constructors []Function
	// Destructor is the optional `func ~ClassName()` cleanup method.
	// Nil when the class doesn't declare one. The runtime invokes it
	// at `with`-block exit (and via explicit cleanup paths added by
	// future work) - see the executor's WithStatement handling.
	Destructor *Function
	// DestructorCallsParent marks a destructor that calls parent() itself, so the parent's does not run automatically.
	DestructorCallsParent bool
	Env                   *Environment
	Immutable             bool
	// Declared marks a class built from a Geblang class declaration; runtime-provided classes leave it false.
	Declared bool
	// OpensCursors marks a native class whose methods open a LoopCursor that only their caller holds.
	OpensCursors bool
	// ImmutableFields names the fields declared `@immutable` on this class
	// (not inherited); set-once, locked when this class's constructor completes.
	ImmutableFields []string
	// DefinitionModule / DefinitionLine / DefinitionColumn capture the
	// source position of the class declaration, surfaced by
	// reflect.location.
	DefinitionModule string
	DefinitionPath   string
	DefinitionLine   int
	DefinitionColumn int
	// TypeNamed reports a type of the declaring module or a type parameter of a method; nil for a class that Geblang code does not declare.
	TypeNamed  func(name string) bool
	scopeState atomic.Uint32
	lastScopes atomic.Pointer[typeScopes]
	staticMu   sync.RWMutex
}

// Destructible reports whether the class or an ancestor declares a destructor.
func (c *Class) Destructible() bool {
	for ; c != nil; c = c.Parent {
		if c.Destructor != nil {
			return true
		}
	}
	return false
}

// StaticValue reads one of this class's own static members.
func (v *Class) StaticValue(name string) (Value, bool) {
	v.staticMu.RLock()
	value, ok := v.StaticValues[name]
	v.staticMu.RUnlock()
	return value, ok
}

// HasStaticValue reports whether this class itself declares the static member.
func (v *Class) HasStaticValue(name string) bool {
	_, ok := v.StaticValue(name)
	return ok
}

// SetStaticValue writes one of this class's static members; concurrent tasks may share the class.
func (v *Class) SetStaticValue(name string, value Value) {
	v.staticMu.Lock()
	v.StaticValues[name] = value
	v.staticMu.Unlock()
}

// StaticValuesSnapshot copies this class's static members.
func (v *Class) StaticValuesSnapshot() map[string]Value {
	v.staticMu.RLock()
	out := make(map[string]Value, len(v.StaticValues))
	for name, value := range v.StaticValues {
		out[name] = value
	}
	v.staticMu.RUnlock()
	return out
}

func (v *Class) TypeName() string { return "class" }
func (v *Class) Inspect() string  { return "<class " + v.Name + ">" }

// ParentTypeText is the extends clause as written, or a built-in class's parent name.
func (v *Class) ParentTypeText() (string, bool) {
	if v.ParentType != "" {
		return v.ParentType, true
	}
	if !v.Declared && v.Parent != nil {
		return v.Parent.Name, true
	}
	return "", false
}

// IdentityModule is DeclaringModule with the built-in error classes in a module of their own.
func (v *Class) IdentityModule() string {
	if !v.Declared && v.isBuiltinError() {
		return BuiltinModule
	}
	return v.DeclaringModule()
}

// DeclaringModule prefers the evaluator's DefinitionModule, falling back to the VM's Module.
func (v *Class) DeclaringModule() string {
	if v.DefinitionModule != "" {
		return v.DefinitionModule
	}
	return v.Module
}

type Interface struct {
	Env              *Environment
	DefinitionPath   string
	DefinitionLine   int
	DefinitionColumn int
	Name             string
	Doc              string
	Module           string // declaring module, for module-exact instanceof
	TypeParameters   []string
	Parents          []*Interface
	// ParentArguments parallels Parents with each extends clause's type arguments.
	ParentArguments [][]string
	// ParentArgumentsShown is ParentArguments as messages in the declaring module name them.
	ParentArgumentsShown [][]string
	Methods              []*ast.FunctionSignature
	Defaults             []*ast.FunctionStatement
	Fields               []*ast.DeclarationStatement
}

func (v *Interface) TypeName() string { return "interface" }
func (v *Interface) Inspect() string  { return "<interface " + v.Name + ">" }

type Instance struct {
	Class        *Class
	fields       map[string]Value
	shape        *FieldShape
	slots        []Value
	TypeBindings map[string]string
	// scopes is nil when TypeBindings holds what every class of the chain sees.
	scopes *typeScopes
	Frozen bool
	// LockedFields holds set-once `@immutable` field names locked once their
	// declaring class's constructor completed; assigning one throws.
	LockedFields map[string]bool
	// Destroyed is set by the runtime after the class destructor
	// has run for this instance (via `del x` or the program-exit
	// sweep). The flag is one-way; once set, neither the sweep nor
	// a subsequent `del` will invoke the destructor again.
	Destroyed bool
	// Extra class names checked by `instanceof` on top of the
	// regular parent chain; set by class-decorator typed delegation.
	ExtraTypeNames []string
	// Err is the error state of an instance of a user error class.
	Err *Error
	// mu guards fields and slots while async tasks are live (see AsyncEnter).
	mu sync.Mutex
}

func (v *Instance) TypeName() string { return v.Class.Name }
func (v *Instance) Inspect() string {
	if v.Err != nil {
		return v.Err.Inspect()
	}
	return "<" + v.Class.Name + ">"
}

// LockField marks a set-once `@immutable` field locked. Called when its
// declaring class's constructor completes; later writes throw.
func (v *Instance) LockField(name string) {
	if v.LockedFields == nil {
		v.LockedFields = map[string]bool{}
	}
	v.LockedFields[name] = true
}

func IsCallableValue(value Value) bool {
	switch value := value.(type) {
	case Function, OverloadedFunction, BytecodeFunction, BytecodeClosure:
		return true
	case DecoratorTarget:
		return value.Callable != nil && IsCallableValue(value.Callable)
	case *Instance:
		if value == nil || value.Class == nil {
			return false
		}
		for class := value.Class; class != nil; class = class.Parent {
			if len(class.Methods["__invoke"]) > 0 {
				return true
			}
		}
		return false
	default:
		return false
	}
}

// FormatDecimal is the default decimal rendering: ten places with trailing zeros dropped, keeping one fractional digit.
func FormatDecimal(r *big.Rat) string {
	text := strings.TrimRight(r.FloatString(10), "0")
	if strings.HasSuffix(text, ".") {
		text += "0"
	}
	if text == "-0.0" {
		return "0.0"
	}
	return text
}
