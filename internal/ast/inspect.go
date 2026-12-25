package ast

import (
	"reflect"
	"sync"

	"geblang/internal/token"
)

var tokenType = reflect.TypeOf(token.Token{})

// walkFields caches, per struct type, the exported fields that can hold further nodes.
var walkFields sync.Map

func nodeFields(t reflect.Type) []int {
	if cached, ok := walkFields.Load(t); ok {
		return cached.([]int)
	}
	var fields []int
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if !f.IsExported() || f.Type == tokenType {
			continue
		}
		switch f.Type.Kind() {
		case reflect.Pointer, reflect.Interface, reflect.Struct, reflect.Slice, reflect.Array, reflect.Map:
			fields = append(fields, i)
		}
	}
	walkFields.Store(t, fields)
	return fields
}

// Inspect calls visit with a pointer to every addressable struct node reachable from root, including value nodes such as Decorator and Parameter.
func Inspect(root any, visit func(any)) {
	Walk(root, func(node any) bool {
		visit(node)
		return true
	})
}

// Walk is Inspect that skips everything below a node for which visit returns false.
func Walk(root any, visit func(any) bool) {
	var walk func(v reflect.Value)
	walk = func(v reflect.Value) {
		switch v.Kind() {
		case reflect.Pointer, reflect.Interface:
			if !v.IsNil() {
				walk(v.Elem())
			}
		case reflect.Struct:
			if v.Type() == tokenType {
				return
			}
			if v.CanAddr() && !visit(v.Addr().Interface()) {
				return
			}
			for _, i := range nodeFields(v.Type()) {
				walk(v.Field(i))
			}
		case reflect.Slice, reflect.Array:
			for i := 0; i < v.Len(); i++ {
				walk(v.Index(i))
			}
		case reflect.Map:
			iter := v.MapRange()
			for iter.Next() {
				walk(iter.Value())
			}
		}
	}
	walk(reflect.ValueOf(root))
}
