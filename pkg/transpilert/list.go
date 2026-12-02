package transpilert

import (
	"cmp"
	"reflect"
	"slices"
	"strings"
)

// List is a Geblang list; every alias shares one pointer-backed store.
type List[T any] struct {
	items []T
	view  *listView
}

// listView lets a list<any> share a typed list's storage, enforcing its element type on writes.
type listView struct {
	src   AnyList
	name  string
	nilOK bool
}

// AnyList is the element-type-erased surface every *List[T] implements.
type AnyList interface {
	Len() int
	AnyAt(i int) any
	AnyItems() []any
	listName() string
	anyAccepts(v any) bool
	anySet(i int, v any)
	anyInsert(i int, v any)
	anyDelete(i int)
	anyReplace(xs []any)
}

// NewList wraps items without copying.
func NewList[T any](items []T) *List[T] { return &List[T]{items: items} }

// ListOf copies items into a new list.
func ListOf[T any](items ...T) *List[T] {
	return &List[T]{items: append(make([]T, 0, len(items)), items...)}
}

// ViewList shares src's storage as a list<any>; name and nilOK describe src's declared type.
func ViewList[S any](src *List[S], name string, nilOK bool) *List[any] {
	if src == nil {
		return nil
	}
	if same, ok := any(src).(*List[any]); ok {
		return same
	}
	return &List[any]{view: &listView{src: src, name: name, nilOK: nilOK}}
}

func (l *List[T]) Len() int {
	if l.view != nil {
		return l.view.src.Len()
	}
	return len(l.items)
}

// Items returns the elements for reading; a view returns a snapshot.
func (l *List[T]) Items() []T {
	if l.view != nil {
		return fromAnySlice[T](l.view.src.AnyItems())
	}
	return l.items
}

// Clone returns a new, independent list with the same elements.
func (l *List[T]) Clone() *List[T] {
	return &List[T]{items: slices.Clone(l.Items())}
}

func (l *List[T]) index(i int) int {
	n := l.Len()
	if i < 0 {
		i += n
	}
	if i < 0 || i >= n {
		panic(&Error{Class: "ValueError", Message: "list index out of range", Parents: []string{"Error"}})
	}
	return i
}

// At reads element i; a negative index counts from the end.
func (l *List[T]) At(i int) T {
	if l.view == nil && i >= 0 && i < len(l.items) {
		return l.items[i]
	}
	i = l.index(i)
	if l.view != nil {
		v, _ := l.view.src.AnyAt(i).(T)
		return v
	}
	return l.items[i]
}

// SetAt writes element i; a negative index counts from the end.
func (l *List[T]) SetAt(i int, v T) {
	if l.view == nil && i >= 0 && i < len(l.items) {
		l.items[i] = v
		return
	}
	i = l.index(i)
	if l.view != nil {
		l.view.check("assign", any(v))
		l.view.src.anySet(i, any(v))
		return
	}
	l.items[i] = v
}

func (l *List[T]) Push(v T) *List[T] {
	if l.view != nil {
		l.view.check("push", any(v))
		l.view.src.anyInsert(l.Len(), any(v))
		return l
	}
	l.items = append(l.items, v)
	return l
}

func (l *List[T]) Prepend(v T) *List[T] { return l.insertAs("prepend", 0, v) }
func (l *List[T]) Unshift(v T) *List[T] { return l.insertAs("unshift", 0, v) }

// Insert clamps i into [0, len] like the interpreter; a negative index counts from the end.
func (l *List[T]) Insert(i int, v T) *List[T] {
	n := l.Len()
	if i < 0 {
		i += n
	}
	return l.insertAs("insert", max(0, min(i, n)), v)
}

func (l *List[T]) insertAs(verb string, i int, v T) *List[T] {
	if l.view != nil {
		l.view.check(verb, any(v))
		l.view.src.anyInsert(i, any(v))
		return l
	}
	l.items = slices.Insert(l.items, i, v)
	return l
}

func (l *List[T]) deleteAt(i int) {
	if l.view != nil {
		l.view.src.anyDelete(i)
		return
	}
	l.items = slices.Delete(l.items, i, i+1)
}

func (l *List[T]) Pop() *List[T] {
	if n := l.Len(); n > 0 {
		l.deleteAt(n - 1)
	}
	return l
}

func (l *List[T]) Shift() *List[T] {
	if l.Len() > 0 {
		l.deleteAt(0)
	}
	return l
}

func (l *List[T]) RemoveAt(i int) *List[T] {
	n := l.Len()
	if i < 0 {
		i += n
	}
	if i < 0 || i >= n {
		panic("list index out of range")
	}
	l.deleteAt(i)
	return l
}

func (l *List[T]) Reverse() *List[T] {
	items := l.Items()
	if l.view != nil {
		items = slices.Clone(items)
	}
	slices.Reverse(items)
	l.replace(items)
	return l
}

// Reversed returns a reversed copy.
func (l *List[T]) Reversed() *List[T] {
	out := slices.Clone(l.Items())
	slices.Reverse(out)
	return NewList(out)
}

func (l *List[T]) replace(items []T) {
	if l.view != nil {
		l.view.src.anyReplace(toAnySlice(items))
		return
	}
	l.items = items
}

func (l *List[T]) take(name string, i int, ok bool) T {
	if !ok {
		panic(NewError("ValueError", "list."+name+" on empty list"))
	}
	v := l.At(i)
	l.deleteAt(i)
	return v
}

func (l *List[T]) TakeFirst() T { return l.take("takeFirst", 0, l.Len() > 0) }
func (l *List[T]) TakeLast() T  { return l.take("takeLast", l.Len()-1, l.Len() > 0) }

func (l *List[T]) TakeAt(i int) T {
	n := l.Len()
	if i < 0 {
		i += n
	}
	if i < 0 || i >= n {
		panic(NewError("ValueError", "list.takeAt: index out of range"))
	}
	v := l.At(i)
	l.deleteAt(i)
	return v
}

// ListRemove removes the first element equal to v.
func ListRemove[T comparable](l *List[T], v T) *List[T] {
	if i := slices.Index(l.Items(), v); i >= 0 {
		l.deleteAt(i)
	}
	return l
}

func ListContains[T comparable](l *List[T], v T) bool { return slices.Contains(l.Items(), v) }

// ListSort sorts in place by natural order.
func ListSort[T cmp.Ordered](l *List[T]) *List[T] {
	items := slices.Clone(l.Items())
	slices.Sort(items)
	l.replace(items)
	return l
}

// ListSorted returns a sorted copy.
func ListSorted[T cmp.Ordered](l *List[T]) *List[T] {
	out := slices.Clone(l.Items())
	slices.Sort(out)
	return NewList(out)
}

// AnyList implementation.

func (l *List[T]) AnyAt(i int) any { return any(l.At(i)) }

func (l *List[T]) AnyItems() []any {
	if l.view != nil {
		return l.view.src.AnyItems()
	}
	return toAnySlice(l.items)
}

func (l *List[T]) listName() string {
	if l.view != nil {
		return l.view.name
	}
	return l.staticName()
}

func (*List[T]) staticName() string { return "list<" + goTypeGbName(reflect.TypeFor[T]()) + ">" }

func (l *List[T]) anyAccepts(v any) bool {
	if l.view != nil {
		return (v != nil || l.view.nilOK) && l.view.src.anyAccepts(v)
	}
	_, ok := fromAny[T](v)
	return ok
}

func (l *List[T]) anySet(i int, v any) {
	x, _ := fromAny[T](v)
	l.SetAt(i, x)
}

func (l *List[T]) anyInsert(i int, v any) {
	if l.view != nil {
		l.view.src.anyInsert(i, v)
		return
	}
	x, _ := fromAny[T](v)
	l.items = slices.Insert(l.items, i, x)
}

func (l *List[T]) anyDelete(i int) { l.deleteAt(i) }

func (l *List[T]) anyReplace(xs []any) { l.replace(fromAnySlice[T](xs)) }

func (v *listView) check(verb string, x any) {
	if (x == nil && !v.nilOK) || !v.src.anyAccepts(x) {
		panic(&Error{Class: "TypeError", Message: "cannot " + verb + " " + gbTypeName(x) + " to " + v.name, Parents: []string{"Error"}})
	}
}

// AsAnyList shares an any-held list as a list<any>, viewing a typed list.
func AsAnyList(v any) (*List[any], bool) {
	switch x := v.(type) {
	case *List[any]:
		return x, true
	case AnyList:
		if reflect.ValueOf(x).IsNil() {
			return nil, true
		}
		return &List[any]{view: &listView{src: x, name: x.listName(), nilOK: true}}, true
	}
	return nil, false
}

func toAnySlice[T any](xs []T) []any {
	if a, ok := any(xs).([]any); ok {
		return a
	}
	out := make([]any, len(xs))
	for i, x := range xs {
		out[i] = x
	}
	return out
}

func fromAnySlice[T any](xs []any) []T {
	if t, ok := any(xs).([]T); ok {
		return t
	}
	out := make([]T, len(xs))
	for i, x := range xs {
		out[i], _ = fromAny[T](x)
	}
	return out
}

// fromAny converts a boxed value to T, wrapping a scalar into a nullable pointer slot.
func fromAny[T any](v any) (T, bool) {
	if x, ok := v.(T); ok {
		return x, true
	}
	var zero T
	rt := reflect.TypeFor[T]()
	if v == nil {
		switch rt.Kind() {
		case reflect.Pointer, reflect.Interface, reflect.Slice, reflect.Map, reflect.Func:
			return zero, true
		}
		return zero, false
	}
	v = normalizeInt(v, rt)
	if x, ok := v.(T); ok {
		return x, true
	}
	if rt.Kind() == reflect.Pointer {
		if v = normalizeInt(v, rt.Elem()); reflect.TypeOf(v) == rt.Elem() {
			p := reflect.New(rt.Elem())
			p.Elem().Set(reflect.ValueOf(v))
			return p.Interface().(T), true
		}
	}
	return zero, false
}

// normalizeInt converts a boxed Go int (an untyped constant stored as any) to the int representation rt expects.
func normalizeInt(v any, rt reflect.Type) any {
	var n int64
	switch x := v.(type) {
	case int:
		n = int64(x)
	case int64:
		n = x
	default:
		return v
	}
	switch rt {
	case reflect.TypeFor[int64]():
		return n
	case reflect.TypeFor[Int]():
		return FromInt64(n)
	}
	return v
}

// goTypeGbName names a transpiled Go type the way the interpreter prints its Geblang type.
func goTypeGbName(t reflect.Type) string {
	switch t {
	case reflect.TypeFor[int64](), reflect.TypeFor[Int]():
		return "int"
	case reflect.TypeFor[float64]():
		return "float"
	case reflect.TypeFor[string]():
		return "string"
	case reflect.TypeFor[bool]():
		return "bool"
	case reflect.TypeFor[[]byte]():
		return "bytes"
	}
	if t.Kind() == reflect.Interface && t.NumMethod() == 0 {
		return "any"
	}
	name := t.Name()
	if t.Kind() == reflect.Pointer {
		elem := t.Elem()
		switch {
		case elem.Name() == "Rat":
			return "decimal"
		case elem.Kind() != reflect.Struct:
			return "?" + goTypeGbName(elem)
		}
		name = elem.Name()
		if strings.HasPrefix(name, "List[") || strings.HasPrefix(name, "OrderedDict[") {
			return reflect.Zero(t).Interface().(interface{ staticName() string }).staticName()
		}
	}
	if i := strings.IndexByte(name, '['); i >= 0 {
		name = name[:i]
	}
	return name
}
