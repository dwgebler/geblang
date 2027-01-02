package runtime

import (
	"strings"
	"sync"
	"sync/atomic"
	"unsafe"

	"geblang/internal/ast"
	"geblang/internal/parser"
	"geblang/internal/typealias"
)

type CollectionTyping struct {
	declared atomic.Pointer[collectionType]
	fallback atomic.Pointer[collectionType]
}

type collectionType struct {
	ref      *ast.TypeRef
	fallback bool
	tagsOnce sync.Once
	tags     []string
}

// recentCollectionTypes lets collections of one declared type share its record and element tags.
var recentCollectionTypes [512]atomic.Pointer[collectionType]

func sharedCollectionType(ref *ast.TypeRef, fallback bool) *collectionType {
	slot := uintptr(unsafe.Pointer(ref)) >> 4 * 0x9E3779B1 >> 8
	if fallback {
		slot++
	}
	cached := &recentCollectionTypes[slot%uintptr(len(recentCollectionTypes))]
	if known := cached.Load(); known != nil && known.ref == ref && known.fallback == fallback {
		return known
	}
	made := &collectionType{ref: ref, fallback: fallback}
	cached.Store(made)
	return made
}

// elementTags is computed on first use; a published ref is never mutated afterwards.
func (t *collectionType) elementTags() []string {
	t.tagsOnce.Do(func() {
		t.tags = make([]string, len(t.ref.Arguments))
		for i, arg := range t.ref.Arguments {
			if t.fallback {
				t.tags[i] = fallbackArgumentTag(arg)
			} else {
				t.tags[i] = collectionArgumentTag(arg)
			}
		}
	})
	return t.tags
}

var collectionBindingMu sync.Mutex

func NewSet(elements map[string]SetEntry) Set {
	return Set{Elements: elements, Typing: &CollectionTyping{}}
}

func collectionTyping(value Value) *CollectionTyping {
	switch v := value.(type) {
	case *List:
		return &v.typing
	case Dict:
		if v.dictHeader != nil {
			if v.data != nil {
				return &v.data.typing
			}
			return v.typing
		}
	case Set:
		return v.Typing
	}
	return nil
}

func CollectionDeclaredType(value Value) *ast.TypeRef {
	if state := collectionTyping(value); state != nil {
		if declared := state.declared.Load(); declared != nil {
			return declared.ref
		}
	}
	return nil
}

func collectionRef(ref *ast.TypeRef) *ast.TypeRef {
	if ref == nil || ref.Operator != "" {
		return nil
	}
	if ref.ListAlias {
		elem := *ref
		elem.ListAlias, elem.Nullable = false, false
		return &ast.TypeRef{Name: "list", Nullable: ref.Nullable, Arguments: []*ast.TypeRef{&elem}}
	}
	switch collectionName(ref.Name) {
	case "list", "set":
		if len(ref.Arguments) == 1 {
			return ref
		}
	case "dict":
		if len(ref.Arguments) == 2 {
			return ref
		}
	}
	return nil
}

// collectionName lowercases only names that could be list, set or dict.
// Built-in names are normalised before this point, so a capitalised name is a user type.
func collectionName(name string) string {
	switch name {
	case "list", "set", "dict":
		return name
	}
	return ""
}

func collectionTypeShape(ref *ast.TypeRef) bool {
	if ref == nil {
		return false
	}
	if ref.Operator != "" {
		return collectionTypeShape(ref.Left) || collectionTypeShape(ref.Right)
	}
	if ref.ListAlias {
		return true
	}
	switch collectionName(ref.Name) {
	case "list", "set":
		return len(ref.Arguments) == 1
	case "dict":
		return len(ref.Arguments) == 2
	}
	return false
}

func typeIdentity(ref *ast.TypeRef) string {
	if ref.Name == "callable" || ref.Name == "function" {
		return "func"
	}
	if ref.CanonicalName != "" {
		return ref.CanonicalName
	}
	if ref.ResolvedModule != "" {
		return QualifiedTypeName(ref.ResolvedModule, bareTypeName(ref.Name))
	}
	return ref.Name
}

func CollectionTypeAccepts(have, want *ast.TypeRef) bool {
	if have == nil || want == nil {
		return false
	}
	if have == want {
		return true
	}
	if have.Operator == "" && want.Operator == "" && !have.Signature && !want.Signature && have.Name == want.Name && have.Nullable == want.Nullable && have.ListAlias == want.ListAlias && have.CanonicalName == want.CanonicalName && have.ResolvedModule == want.ResolvedModule && len(have.Arguments) == len(want.Arguments) {
		equal := true
		for i, arg := range have.Arguments {
			if arg != want.Arguments[i] {
				equal = false
				break
			}
		}
		if equal {
			return true
		}
	}
	if want.Name == "any" && want.Operator == "" {
		return true
	}
	if have.Name == "null" && have.Operator == "" {
		return collectionTypeAllowsNull(want)
	}
	if have.Nullable {
		if !collectionTypeAllowsNull(want) {
			return false
		}
		nonnull := *have
		nonnull.Nullable = false
		return CollectionTypeAccepts(&nonnull, want)
	}
	if have.Operator == "|" {
		return CollectionTypeAccepts(have.Left, want) && CollectionTypeAccepts(have.Right, want)
	}
	if want.Operator == "|" {
		return CollectionTypeAccepts(have, want.Left) || CollectionTypeAccepts(have, want.Right)
	}
	if want.Operator == "&" {
		return CollectionTypeAccepts(have, want.Left) && CollectionTypeAccepts(have, want.Right)
	}
	if have.Operator == "&" {
		return CollectionTypeAccepts(have.Left, want) || CollectionTypeAccepts(have.Right, want)
	}
	if have.ListAlias || want.ListAlias {
		return collectionArrayAliasAccepts(have, want)
	}
	if c := collectionRef(have); c != nil {
		have = c
	}
	if c := collectionRef(want); c != nil {
		want = c
	}
	if have.Signature || want.Signature {
		return signatureTypeAccepts(have, want)
	}
	haveName, wantName := typeIdentity(have), typeIdentity(want)
	if !TypeNamesMatch(haveName, wantName) {
		for _, parent := range have.Supertypes {
			if CollectionTypeAccepts(parent, want) {
				return true
			}
		}
		return false
	}
	if len(want.Arguments) == 0 {
		return true
	}
	if len(have.Arguments) != len(want.Arguments) {
		return false
	}
	for i, arg := range have.Arguments {
		if have.LooseArguments {
			bound := arg.String()
			if arg.Inferred {
				bound = ""
			}
			if !interfaceArgumentAccepts(bound, want.Arguments[i]) {
				return false
			}
		} else if collectionRef(have) != nil {
			if !CollectionTypeAccepts(arg, want.Arguments[i]) {
				return false
			}
		} else if !CollectionTypeAccepts(arg, want.Arguments[i]) || !CollectionTypeAccepts(want.Arguments[i], arg) {
			return false
		}
	}
	return true
}

func collectionArrayAliasAccepts(have, want *ast.TypeRef) bool {
	if have.ListAlias {
		elem := *have
		elem.ListAlias, elem.Nullable = false, false
		if want.ListAlias {
			target := *want
			target.ListAlias, target.Nullable = false, false
			return CollectionTypeAccepts(&elem, &target)
		}
		if !strings.EqualFold(want.Name, "list") {
			return false
		}
		return len(want.Arguments) == 0 || (len(want.Arguments) == 1 && CollectionTypeAccepts(&elem, want.Arguments[0]))
	}
	if !strings.EqualFold(have.Name, "list") || len(have.Arguments) != 1 {
		return false
	}
	target := *want
	target.ListAlias, target.Nullable = false, false
	return CollectionTypeAccepts(have.Arguments[0], &target)
}

func collectionTypeAllowsNull(ref *ast.TypeRef) bool {
	if ref == nil {
		return false
	}
	if ref.Nullable || ref.Name == "null" || ref.Name == "any" {
		return true
	}
	if ref.Operator == "|" {
		return collectionTypeAllowsNull(ref.Left) || collectionTypeAllowsNull(ref.Right)
	}
	if ref.Operator == "&" {
		return collectionTypeAllowsNull(ref.Left) && collectionTypeAllowsNull(ref.Right)
	}
	return false
}

type collectionBinding struct {
	state *CollectionTyping
	typ   *ast.TypeRef
}

type collectionCheck struct {
	pending   []collectionBinding
	fallbacks []collectionBinding
	index     map[*CollectionTyping]int
	indexed   int
	leaf      func(Value, *ast.TypeRef) bool
	dynamic   bool
}

const collectionCheckLinearMax = 8

// pendingIndex finds state's binding; bindings are replaced, never mutated, so a published ref may be shared.
func (c *collectionCheck) pendingIndex(state *CollectionTyping) int {
	if len(c.pending) <= collectionCheckLinearMax {
		for i, binding := range c.pending {
			if binding.state == state {
				return i
			}
		}
		return -1
	}
	if c.index == nil {
		c.index = make(map[*CollectionTyping]int, len(c.pending))
		c.indexed = 0
	}
	for ; c.indexed < len(c.pending); c.indexed++ {
		c.index[c.pending[c.indexed].state] = c.indexed
	}
	if i, ok := c.index[state]; ok {
		return i
	}
	return -1
}

// CheckCollectionType publishes nested guarantees only after the entire validation succeeds.
func CheckCollectionType(value Value, typ *ast.TypeRef, leaf func(Value, *ast.TypeRef) bool) (bool, bool) {
	return checkCollectionType(value, typ, leaf, true)
}

func MatchCollectionType(value Value, typ *ast.TypeRef, leaf func(Value, *ast.TypeRef) bool) (bool, bool) {
	return checkCollectionType(value, typ, leaf, false)
}

// DeclaredCollectionAccepted reports a value whose recorded type already settles a check against typ.
func DeclaredCollectionAccepted(value Value, typ *ast.TypeRef) bool {
	declared := CollectionDeclaredType(value)
	return declared != nil && collectionTypeShape(typ) && CollectionTypeAccepts(declared, typ)
}

func checkCollectionType(value Value, typ *ast.TypeRef, leaf func(Value, *ast.TypeRef) bool, bind bool) (bool, bool) {
	if !collectionTypeShape(typ) {
		return false, false
	}
	if IsNull(value) {
		return collectionTypeAllowsNull(typ), true
	}
	if declared := CollectionDeclaredType(value); declared != nil {
		if CollectionTypeAccepts(declared, typ) {
			return true, true
		}
		if !collectionTypeIsDynamic(declared) {
			return false, true
		}
	}
	ref := collectionRef(typ)
	if ref == nil {
		ref = typ
	}
	for {
		check := collectionCheck{leaf: leaf}
		if !check.match(value, ref) {
			return false, true
		}
		if !bind {
			return true, true
		}
		if check.dynamic {
			check.retainFallback(value)
			check.pending = nil
		}
		if check.publish() {
			return true, true
		}
	}
}

type CollectionBoundary struct {
	Value Value
	Type  *ast.TypeRef
}

func CheckCollectionBoundaries(boundaries []CollectionBoundary, leaf func(Value, *ast.TypeRef) bool) (bool, int) {
	return checkCollectionBoundaries(boundaries, leaf, false)
}

func checkCollectionBoundaries(boundaries []CollectionBoundary, leaf func(Value, *ast.TypeRef) bool, strict bool) (bool, int) {
	if len(boundaries) == 0 {
		return true, 0
	}
	for {
		combined := collectionCheck{}
		for i, boundary := range boundaries {
			check := collectionCheck{leaf: leaf}
			if !check.match(boundary.Value, boundary.Type) || (strict && check.dynamic) {
				return false, i
			}
			if check.dynamic {
				check.retainFallback(boundary.Value)
				combined.fallbacks = append(combined.fallbacks, check.fallbacks...)
				continue
			}
			for _, binding := range check.pending {
				if at := combined.pendingIndex(binding.state); at >= 0 {
					previous := combined.pending[at].typ
					if CollectionTypeAccepts(previous, binding.typ) {
						continue
					}
					if !CollectionTypeAccepts(binding.typ, previous) {
						return false, i
					}
					combined.pending[at].typ = binding.typ
					continue
				}
				combined.pending = append(combined.pending, binding)
			}
		}
		if combined.publish() {
			return true, 0
		}
	}
}

func CollectionDictWriteMatches(collection Dict, key, value Value, fits SignatureCheck) (bool, int) {
	declared := CollectionDeclaredType(collection)
	if declared == nil || len(declared.Arguments) != 2 {
		return true, 0
	}
	keyMatched, keyHandled := collectionPrimitiveMatches(key, declared.Arguments[0])
	valueMatched, valueHandled := collectionPrimitiveMatches(value, declared.Arguments[1])
	if keyHandled && valueHandled {
		switch {
		case !keyMatched:
			return false, 0
		case !valueMatched:
			return false, 1
		}
		return true, 0
	}
	boundaries := []CollectionBoundary{{key, declared.Arguments[0]}, {value, declared.Arguments[1]}}
	return checkCollectionBoundaries(boundaries, leafFor(declared, fits), true)
}

func (c *collectionCheck) publish() bool {
	if len(c.pending) == 0 && len(c.fallbacks) == 0 {
		return true
	}
	declarations := make([]*collectionType, len(c.pending))
	for i, binding := range c.pending {
		declarations[i] = sharedCollectionType(binding.typ, false)
	}
	fallbacks := make([]*collectionType, len(c.fallbacks))
	for i, binding := range c.fallbacks {
		fallbacks[i] = sharedCollectionType(binding.typ, true)
	}

	// Serialize publication without holding a global lock during content scans.
	collectionBindingMu.Lock()
	defer collectionBindingMu.Unlock()
	for _, binding := range c.pending {
		if current := binding.state.declared.Load(); current != nil && !CollectionTypeAccepts(current.ref, binding.typ) {
			return false
		}
	}
	for i, binding := range c.pending {
		if binding.state.declared.Load() == nil {
			binding.state.declared.Store(declarations[i])
		}
	}
	for i, binding := range c.fallbacks {
		if binding.state.declared.Load() == nil {
			binding.state.fallback.CompareAndSwap(nil, fallbacks[i])
		}
	}

	return true
}

func (c *collectionCheck) retainFallback(value Value) {
	state := collectionTyping(value)
	if state == nil || state.declared.Load() != nil {
		return
	}
	if at := c.pendingIndex(state); at >= 0 {
		c.fallbacks = append(c.fallbacks, collectionBinding{state, c.pending[at].typ})
	}
}

func CollectionExtendMatches(collection Value, values []Value, fits SignatureCheck) (bool, int) {
	declared := CollectionDeclaredType(collection)
	if declared == nil || len(declared.Arguments) != 1 {
		return true, 0
	}
	leaf := leafFor(declared.Arguments[0], fits)
	for {
		check := collectionCheck{leaf: leaf}
		for i, value := range values {
			if !check.match(value, declared.Arguments[0]) || check.dynamic {
				return false, i
			}
		}
		if check.publish() {
			return true, 0
		}
	}
}

func (c *collectionCheck) match(value Value, typ *ast.TypeRef) bool {
	if matched, handled := collectionPrimitiveMatches(value, typ); handled {
		return matched
	}
	if typ.Operator == "|" {
		previous := collectionCheck{leaf: c.leaf, dynamic: c.dynamic}
		if len(c.pending) > 0 {
			previous.pending = append([]collectionBinding(nil), c.pending...)
		}
		if c.match(value, typ.Left) {
			return true
		}
		*c = previous
		return c.match(value, typ.Right)
	}
	if typ.Operator == "&" {
		return c.match(value, typ.Left) && c.match(value, typ.Right)
	}
	if IsNull(value) {
		return typ.Nullable || typ.Name == "any" || typ.Name == "null"
	}
	ref := collectionRef(typ)
	if ref == nil {
		if typ.Name == "iterable" || typ.Name == "generator" {
			c.dynamic = true
			return c.leaf(value, typ)
		}
		if len(typ.Arguments) > 0 {
			if _, nominal := value.(*Instance); !nominal {
				if _, task := value.(*Task); task {
					return c.leaf(value, typ)
				}
				c.dynamic = true
			}
		}
		if typ.CanonicalName != "" || strings.Contains(typ.Name, ".") {
			return collectionElementMatches(value, typ)
		}
		return c.leaf(value, typ)
	}
	if !TypeNamesMatch(value.TypeName(), ref.Name) {
		return false
	}
	state := collectionTyping(value)
	if state != nil {
		if declared := state.declared.Load(); declared != nil {
			if CollectionTypeAccepts(declared.ref, ref) {
				return true
			}
			if !collectionTypeIsDynamic(declared.ref) {
				return false
			}
			c.dynamic = true
		}
		if at := c.pendingIndex(state); at >= 0 {
			pending := c.pending[at].typ
			if CollectionTypeAccepts(pending, ref) {
				return true
			}
			if !CollectionTypeAccepts(ref, pending) {
				return false
			}
			c.pending[at].typ = nonNullableRef(ref)
		} else {
			c.pending = append(c.pending, collectionBinding{state, nonNullableRef(ref)})
		}
	}
	switch v := value.(type) {
	case *List:
		if plainAny(ref.Arguments[0]) {
			return true
		}
		for _, item := range v.Items() {
			if !c.match(item, ref.Arguments[0]) {
				return false
			}
		}
	case Set:
		if plainAny(ref.Arguments[0]) {
			return true
		}
		for _, item := range v.All() {
			if !c.match(item.Value, ref.Arguments[0]) {
				return false
			}
		}
	case Dict:
		if plainAny(ref.Arguments[1]) {
			if plainAny(ref.Arguments[0]) {
				return true
			}
			if plainString(ref.Arguments[0]) {
				return v.HasOnlyStringKeys()
			}
		}
		matched := true
		v.ForEachEntry(func(_ string, entry DictEntry) bool {
			matched = c.match(entry.Key, ref.Arguments[0]) && c.match(entry.Value, ref.Arguments[1])
			return matched
		})
		return matched
	}
	return true
}

func nonNullableRef(ref *ast.TypeRef) *ast.TypeRef {
	if !ref.Nullable {
		return ref
	}
	concrete := *ref
	concrete.Nullable = false
	return &concrete
}

func plainAny(ref *ast.TypeRef) bool {
	return ref.Name == "any" && ref.Operator == "" && !ref.ListAlias && len(ref.Arguments) == 0
}

func plainString(ref *ast.TypeRef) bool {
	return ref.Name == "string" && ref.Operator == "" && !ref.ListAlias && !ref.Nullable && len(ref.Arguments) == 0
}

func collectionTypeIsDynamic(ref *ast.TypeRef) bool {
	if ref == nil {
		return false
	}
	if ref.Operator == "" && (ref.Name == "any" || (ast.IsCallableTypeName(ref.Name) && !ref.Signature)) {
		return true
	}
	for _, arg := range ref.Arguments {
		if collectionTypeIsDynamic(arg) {
			return true
		}
	}
	return collectionTypeIsDynamic(ref.Left) || collectionTypeIsDynamic(ref.Right)
}

func CollectionWriteMatches(collection Value, argument int, value Value, fits SignatureCheck) bool {
	declared := CollectionDeclaredType(collection)
	if declared == nil || argument >= len(declared.Arguments) {
		return true
	}
	typ := declared.Arguments[argument]
	if matched, handled := collectionPrimitiveMatches(value, typ); handled {
		return matched
	}
	leaf := leafFor(typ, fits)
	if !collectionTypeShape(typ) {
		return leaf(value, typ)
	}
	matched, _ := checkCollectionBoundaries([]CollectionBoundary{{value, typ}}, leaf, true)
	return matched
}

// SignatureCheck reports whether a callable value fits a signature type; each backend supplies its own.
type SignatureCheck func(value Value, sig *ast.TypeRef) bool

// leafFor returns the plain element check unless typ mentions a signature, so ordinary collections never allocate a leaf.
func leafFor(typ *ast.TypeRef, fits SignatureCheck) func(Value, *ast.TypeRef) bool {
	if !mentionsSignature(typ) {
		return collectionElementMatches
	}
	return elementLeaf(fits)
}

func mentionsSignature(t *ast.TypeRef) bool {
	if t == nil {
		return false
	}
	if t.Signature || mentionsSignature(t.Left) || mentionsSignature(t.Right) {
		return true
	}
	for _, arg := range t.Arguments {
		if mentionsSignature(arg) {
			return true
		}
	}
	return false
}

// elementLeaf is the shared element check with signature types delegated to fits.
func elementLeaf(fits SignatureCheck) func(Value, *ast.TypeRef) bool {
	var leaf func(Value, *ast.TypeRef) bool
	leaf = func(value Value, typ *ast.TypeRef) bool {
		if typ.Signature && typ.Operator == "" && !typ.ListAlias {
			if IsNull(value) {
				return typ.Nullable
			}
			return fits(value, typ)
		}
		return collectionElementMatchesWith(value, typ, leaf)
	}
	return leaf
}

func collectionElementMatches(value Value, typ *ast.TypeRef) bool {
	return collectionElementMatchesWith(value, typ, collectionElementMatches)
}

func collectionElementMatchesWith(value Value, typ *ast.TypeRef, leaf func(Value, *ast.TypeRef) bool) bool {
	if matched, handled := collectionPrimitiveMatches(value, typ); handled {
		return matched
	}
	if matched, handled := CheckCollectionType(value, typ, leaf); handled {
		return matched
	}
	if typ.Operator == "|" {
		return leaf(value, typ.Left) || leaf(value, typ.Right)
	}
	if typ.Operator == "&" {
		return leaf(value, typ.Left) && leaf(value, typ.Right)
	}
	if typ.Name == "any" {
		return true
	}
	if IsNull(value) {
		return typ.Nullable || typ.Name == "null"
	}
	name := typeIdentity(typ)
	if name == "func" || name == "callable" || name == "function" {
		return IsCallableValue(value)
	}
	if instance, ok := value.(*Instance); ok {
		if typ.CanonicalName != "" || strings.Contains(name, ".") {
			module, bare := SplitCanonicalTypeName(name)
			if !ValueIsNominalType(instance, module, bare) {
				return false
			}
		} else if !ValueSatisfiesHierarchyLeaf(value, name) {
			return false
		}
		if len(typ.Arguments) > 0 {
			for class := instance.Class; class != nil; class = class.Parent {
				if !TypeNamesMatch(class.Name, bareTypeName(name)) {
					continue
				}
				if typ.CanonicalName != "" || strings.Contains(name, ".") {
					module, _ := SplitCanonicalTypeName(name)
					if !moduleIdentityEqual(class.IdentityModule(), module) {
						continue
					}
				}
				if len(class.TypeParameters) != len(typ.Arguments) {
					return false
				}
				bindings := DeclaringClassBindings(instance, class)
				for i, param := range class.TypeParameters {
					bound, err := parser.ParseTypeRef(bindings[param])
					if err != nil || !CollectionTypeAccepts(bound, typ.Arguments[i]) || !CollectionTypeAccepts(typ.Arguments[i], bound) {
						return false
					}
				}
				return true
			}
			module := AnyModule
			if typ.CanonicalName != "" || strings.Contains(name, ".") {
				module, _ = SplitCanonicalTypeName(name)
			}
			return interfaceArgumentsAccept(value, module, bareTypeName(name), typ.Arguments)
		}
		return true
	}
	if enum, ok := value.(EnumVariant); ok && enum.Enum != nil {
		module, bare := AnyModule, name
		if typ.CanonicalName != "" || strings.Contains(name, ".") {
			module, bare = SplitCanonicalTypeName(name)
			if !EnumMatchesExact(enum.Enum, module, bare) {
				return false
			}
		} else if !strings.EqualFold(enum.Enum.Name, name) && !EnumImplements(enum.Enum, name) {
			return false
		}
		if len(typ.Arguments) > 0 && !strings.EqualFold(enum.Enum.Name, bare) {
			return interfaceArgumentsAccept(value, module, bareTypeName(bare), typ.Arguments)
		}
		return true
	}
	if _, ok := value.(Error); ok {
		return ValueSatisfiesHierarchyLeaf(value, name)
	}
	if TypeNamesMatch(value.TypeName(), name) {
		return true
	}
	return ValueSatisfiesHierarchyLeaf(value, name)
}

// interfaceArgumentsAccept reports whether value implements (module, bare) with arguments matching want; an unbound argument or a wanted any matches every argument.
func interfaceArgumentsAccept(value Value, module, bare string, want []*ast.TypeRef) bool {
	bound, ok := InterfaceTypeArguments(value, module, bare)
	if !ok || len(want) > len(bound) {
		return false
	}
	for i, arg := range want {
		if !interfaceArgumentAccepts(bound[i], arg) {
			return false
		}
	}
	return true
}

func interfaceArgumentAccepts(bound string, want *ast.TypeRef) bool {
	if bound == "" || (want.Operator == "" && want.Name == "any") {
		return true
	}
	if typealias.EquivalentNames(bound, want.String()) || typealias.EquivalentNames(bound, typealias.Qualified(want).String()) {
		return true
	}
	ref, err := parser.ParseTypeRef(bound)
	return err == nil && CollectionTypeAccepts(ref, want) && CollectionTypeAccepts(want, ref)
}

func collectionPrimitiveMatches(value Value, typ *ast.TypeRef) (bool, bool) {
	if typ.Operator != "" || typ.ListAlias || len(typ.Arguments) > 0 {
		return false, false
	}
	if typ.Name == "any" {
		return true, true
	}
	if IsNull(value) {
		return typ.Nullable || typ.Name == "null", true
	}
	if typ.Signature {
		return false, false
	}
	switch typ.Name {
	case "int":
		switch value.(type) {
		case Int, SmallInt:
			return true, true
		}
		return false, true
	case "string":
		_, ok := value.(String)
		return ok, true
	case "bool":
		_, ok := value.(Bool)
		return ok, true
	case "float":
		_, ok := value.(Float)
		return ok, true
	case "decimal":
		_, ok := value.(Decimal)
		return ok, true
	case "bytes":
		_, ok := value.(Bytes)
		return ok, true
	case "func", "callable", "function":
		return IsCallableValue(value), true
	case "null":
		return false, true
	}
	return false, false
}

func CopyCollectionType(source, target Value) {
	if state := collectionTyping(target); state != nil {
		if original := collectionTyping(source); original != nil {
			state.fallback.Store(original.fallback.Load())
			state.declared.Store(original.declared.Load())
		}
	}
}

func PreserveCollectionType(source, target Value) Value {
	CopyCollectionType(source, target)
	return target
}

func CollectionElementTypes(value Value) []string {
	if state := collectionTyping(value); state != nil {
		if declared := state.declared.Load(); declared != nil {
			return declared.elementTags()
		}
		if fallback := state.fallback.Load(); fallback != nil {
			return fallback.elementTags()
		}
	}
	switch v := value.(type) {
	case *List:
		return v.ElementTypes
	case Dict:
		return v.ElementTypes
	case Set:
		return v.ElementTypes
	}
	return nil
}

func HasCollectionType(value Value) bool {
	return CollectionDeclaredType(value) != nil
}

func NominalSupertypes(value Value, args []*ast.TypeRef) []*ast.TypeRef {
	var names []*ast.TypeRef
	add := func(name string) {
		if ref, err := parser.ParseTypeRef(name); err == nil {
			names = append(names, ref)
		}
	}
	var argumentsOf func(*Interface) ([]string, bool)
	seen := map[*Interface]bool{}
	var iface func(*Interface)
	iface = func(v *Interface) {
		if v == nil || seen[v] {
			return
		}
		seen[v] = true
		name := QualifiedTypeName(v.Module, bareTypeName(v.Name))
		add(name)
		if argumentsOf != nil && len(v.TypeParameters) > 0 {
			if bound, ok := argumentsOf(v); ok {
				if ref := looseInterfaceSupertype(name, bound); ref != nil {
					names = append(names, ref)
				}
			}
		}
		for _, parent := range v.Parents {
			iface(parent)
		}
	}
	switch v := value.(type) {
	case *Class:
		instance := &Instance{Class: v, TypeBindings: map[string]string{}}
		for i, param := range v.TypeParameters {
			if i < len(args) {
				instance.TypeBindings[param] = typealias.Qualified(args[i]).String()
			}
		}
		argumentsOf = func(target *Interface) ([]string, bool) {
			return InterfaceTypeArguments(instance, target.Module, bareTypeName(target.Name))
		}
		for class := v; class != nil; class = class.Parent {
			name := QualifiedTypeName(class.IdentityModule(), class.Name)
			add(name)
			if len(class.TypeParameters) > 0 {
				bindings := DeclaringClassBindings(instance, class)
				parts := make([]string, 0, len(class.TypeParameters))
				for _, param := range class.TypeParameters {
					if bound := bindings[param]; bound != "" {
						parts = append(parts, bound)
					}
				}
				if len(parts) == len(class.TypeParameters) {
					add(name + "<" + strings.Join(parts, ",") + ">")
				}
			}
			for _, implemented := range class.Implements {
				iface(implemented)
			}
		}
	case *Interface:
		clause := map[string]string{}
		for i, param := range v.TypeParameters {
			if i < len(args) {
				clause[param] = typealias.Qualified(args[i]).String()
			}
		}
		argumentsOf = func(target *Interface) ([]string, bool) {
			found, bindings, ok := interfaceChainBindings(v, clause, target.Module, bareTypeName(target.Name), map[*Interface]bool{})
			if !ok {
				return nil, false
			}
			out := make([]string, len(found.TypeParameters))
			for j, param := range found.TypeParameters {
				if bound, ok := lookupBinding(bindings, param); ok && !isTypeParameter(found.TypeParameters, bound) {
					out[j] = bound
				}
			}
			return out, true
		}
		iface(v)
	case *EnumDef:
		variant := EnumVariant{Enum: v}
		argumentsOf = func(target *Interface) ([]string, bool) {
			return InterfaceTypeArguments(variant, target.Module, bareTypeName(target.Name))
		}
		for _, implemented := range v.Interfaces() {
			iface(implemented)
		}
		if v.InterfacesBound() {
			break
		}
		for _, implemented := range v.Implements {
			if !strings.Contains(implemented, ".") {
				implemented = QualifiedTypeName(v.Module, implemented)
			}
			add(implemented)
		}
	}
	return names
}

func looseInterfaceSupertype(name string, bound []string) *ast.TypeRef {
	ref, err := parser.ParseTypeRef(name)
	if err != nil {
		return nil
	}
	for _, arg := range bound {
		if arg == "" {
			ref.Arguments = append(ref.Arguments, &ast.TypeRef{Name: "any", Inferred: true})
			continue
		}
		parsed, err := parser.ParseTypeRef(arg)
		if err != nil {
			return nil
		}
		ref.Arguments = append(ref.Arguments, parsed)
	}
	ref.LooseArguments = true
	return ref
}

func fallbackArgumentTag(arg *ast.TypeRef) string {
	tag := arg.Name
	if arg.CanonicalName != "" && arg.Operator == "" && !arg.ListAlias {
		tag = IdentityTag(arg.Name, arg.CanonicalName)
	}
	if arg.ListAlias {
		tag = "list"
	}
	if arg.Nullable && !strings.HasPrefix(tag, "?") {
		tag = "?" + tag
	}
	return tag
}

func collectionArgumentTag(arg *ast.TypeRef) string {
	if arg.CanonicalName != "" && arg.Operator == "" && !arg.ListAlias && len(arg.Arguments) == 0 {
		tag := IdentityTag(arg.Name, arg.CanonicalName)
		if arg.Nullable {
			tag = "?" + tag
		}
		return tag
	}
	return ExpandListAliasRef(typealias.Qualified(arg)).String()
}

// signatureTypeAccepts reports whether elements declared have always fit want when either is a signature type.
func signatureTypeAccepts(have, want *ast.TypeRef) bool {
	if !want.Signature {
		return ast.IsCallableTypeName(want.Name)
	}
	if !have.Signature {
		return false
	}
	return TypeAssignable(want, have, declaredSignatureTypes{})
}

// declaredSignatureTypes compares the nominal leaves of two declared collection types, accepting only proven fits.
type declaredSignatureTypes struct{}

func (declaredSignatureTypes) Nominal(target, actual *ast.TypeRef) (bool, bool) {
	targetBuiltin, actualBuiltin := IsBuiltinTypeName(target.Name), IsBuiltinTypeName(actual.Name)
	if targetBuiltin && actualBuiltin {
		return false, false
	}
	if targetBuiltin || actualBuiltin {
		return false, true
	}
	return CollectionTypeAccepts(actual, target), true
}

func (declaredSignatureTypes) InvokeShape(*ast.TypeRef) (CallableShape, bool) {
	return CallableShape{}, true
}
