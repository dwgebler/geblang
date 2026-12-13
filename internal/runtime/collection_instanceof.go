package runtime

import (
	"strings"

	"geblang/internal/ast"
	"geblang/internal/typealias"
)

// NominalCollectionTarget reports a list, set, dict or T[] target naming a class, interface or enum element at any depth.
func NominalCollectionTarget(ref *ast.TypeRef) bool {
	ref = collectionRef(ref)
	if ref == nil {
		return false
	}
	for _, arg := range ref.NestedTypes() {
		if mentionsNominal(arg) {
			return true
		}
	}
	return false
}

func mentionsNominal(ref *ast.TypeRef) bool {
	if ref == nil {
		return false
	}
	if ref.Operator != "" {
		return mentionsNominal(ref.Left) || mentionsNominal(ref.Right)
	}
	if ref.Name != "" && !IsBuiltinTypeName(ref.Name) {
		return true
	}
	for _, arg := range ref.NestedTypes() {
		if mentionsNominal(arg) {
			return true
		}
	}
	return false
}

// PinNominalLeaves copies ref with each nominal leaf's CanonicalName set by resolve; ok is false when a leaf does not resolve.
func PinNominalLeaves(ref *ast.TypeRef, resolve func(string) (string, bool)) (*ast.TypeRef, bool) {
	if ref == nil {
		return nil, true
	}
	out := *ref
	ok := true
	if out.Operator == "" && out.Name != "" && !IsBuiltinTypeName(out.Name) {
		out.CanonicalName, ok = resolve(out.Name)
	}
	left, leftOK := PinNominalLeaves(ref.Left, resolve)
	right, rightOK := PinNominalLeaves(ref.Right, resolve)
	out.Left, out.Right = left, right
	ok = ok && leftOK && rightOK
	if len(ref.Arguments) > 0 {
		out.Arguments = make([]*ast.TypeRef, len(ref.Arguments))
		for i, arg := range ref.Arguments {
			pinned, argOK := PinNominalLeaves(arg, resolve)
			out.Arguments[i], ok = pinned, ok && argOK
		}
	}
	pinned := out.WithSignatureMapped(func(t *ast.TypeRef) *ast.TypeRef {
		leaf, leafOK := PinNominalLeaves(t, resolve)
		ok = ok && leafOK
		return leaf
	})
	return pinned, ok
}

// CollectionInstanceof decides instanceof against a nominal collection target whose leaves carry their module identity: a tagged collection compares its tag, an untagged one walks its elements.
func CollectionInstanceof(value Value, target *ast.TypeRef, fits SignatureCheck) bool {
	want := collectionRef(target)
	if want == nil {
		return false
	}
	if IsNull(value) {
		return collectionTypeAllowsNull(target)
	}
	if !TypeNamesMatch(value.TypeName(), want.Name) {
		return false
	}
	if tag := collectionTagRef(value); tag != nil && len(tag.Arguments) == len(want.Arguments) {
		for i, arg := range tag.Arguments {
			if !tagArgSatisfies(arg, want.Arguments[i]) {
				return false
			}
		}
		return true
	}
	switch v := value.(type) {
	case *List:
		for _, item := range v.Elements {
			if !elementInstanceof(item, want.Arguments[0], fits) {
				return false
			}
		}
	case Set:
		for _, item := range v.Elements {
			if !elementInstanceof(item.Value, want.Arguments[0], fits) {
				return false
			}
		}
	case Dict:
		matched := true
		v.ForEachEntry(func(_ string, entry DictEntry) bool {
			matched = elementInstanceof(entry.Key, want.Arguments[0], fits) && elementInstanceof(entry.Value, want.Arguments[1], fits)
			return matched
		})
		return matched
	}
	return true
}

func collectionTagRef(value Value) *ast.TypeRef {
	state := collectionTyping(value)
	if state == nil {
		return nil
	}
	if declared := state.declared.Load(); declared != nil {
		return collectionRef(declared.ref)
	}
	if fallback := state.fallback.Load(); fallback != nil {
		return collectionRef(fallback.ref)
	}
	return nil
}

func elementInstanceof(value Value, want *ast.TypeRef, fits SignatureCheck) bool {
	if want == nil {
		return true
	}
	switch want.Operator {
	case "|":
		return elementInstanceof(value, want.Left, fits) || elementInstanceof(value, want.Right, fits)
	case "&":
		return elementInstanceof(value, want.Left, fits) && elementInstanceof(value, want.Right, fits)
	}
	if want.Name == "any" {
		return true
	}
	if IsNull(value) {
		return collectionTypeAllowsNull(want)
	}
	if collectionRef(want) != nil {
		return CollectionInstanceof(value, want, fits)
	}
	return leafFor(want, fits)(value, want)
}

// tagArgSatisfies compares a recorded element type with a wanted one invariantly, reading class names by module identity.
func tagArgSatisfies(have, want *ast.TypeRef) bool {
	if have == nil || want == nil {
		return want == nil
	}
	if want.Operator == "" && want.Name == "any" {
		return true
	}
	if have.Nullable || (have.Operator == "" && have.Name == "null") {
		if !collectionTypeAllowsNull(want) {
			return false
		}
		if !have.Nullable {
			return true
		}
		concrete := *have
		concrete.Nullable = false
		have = &concrete
	}
	if want.Nullable && want.Operator == "" {
		concrete := *want
		concrete.Nullable = false
		want = &concrete
	}
	if have.Operator == "|" {
		return tagArgSatisfies(have.Left, want) && tagArgSatisfies(have.Right, want)
	}
	switch want.Operator {
	case "|":
		return tagArgSatisfies(have, want.Left) || tagArgSatisfies(have, want.Right)
	case "&":
		return tagArgSatisfies(have, want.Left) && tagArgSatisfies(have, want.Right)
	}
	if have.Operator != "" {
		return false
	}
	if c := collectionRef(have); c != nil {
		have = c
	}
	if c := collectionRef(want); c != nil {
		want = c
	}
	if !leafIdentityEqual(have, want) || len(have.Arguments) != len(want.Arguments) {
		return false
	}
	for i, arg := range have.Arguments {
		if !tagArgSatisfies(arg, want.Arguments[i]) {
			return false
		}
	}
	return true
}

func leafIdentityEqual(have, want *ast.TypeRef) bool {
	if have.Signature || want.Signature {
		return have.Signature && want.Signature && strings.EqualFold(typealias.Qualified(have).String(), typealias.Qualified(want).String())
	}
	haveName, wantName := typeIdentity(have), typeIdentity(want)
	if haveName == "func" || wantName == "func" {
		return haveName == wantName
	}
	if IsBuiltinTypeName(haveName) || IsBuiltinTypeName(wantName) {
		return strings.EqualFold(haveName, wantName)
	}
	haveModule, haveBare := SplitCanonicalTypeName(haveName)
	wantModule, wantBare := SplitCanonicalTypeName(wantName)
	return strings.EqualFold(haveBare, wantBare) && moduleIdentityEqual(haveModule, wantModule)
}
