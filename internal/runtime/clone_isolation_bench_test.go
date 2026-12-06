package runtime

import (
	"fmt"
	"testing"
)

func BenchmarkCloneVMValuesWithoutFunctionValues(b *testing.B) {
	globals := make([]VMValue, 0, 64)
	for i := 0; i < 16; i++ {
		list := &List{Elements: []Value{String{Value: "a"}, String{Value: "b"}, String{Value: "c"}}}
		dict := NewDict()
		for k := 0; k < 8; k++ {
			key := fmt.Sprintf("k%d", k)
			dict.PutEntry(key, DictEntry{Key: String{Value: key}, Value: list})
		}
		globals = append(globals,
			VMValue{Kind: VMKindBoxed, Boxed: list},
			VMValue{Kind: VMKindBoxed, Boxed: dict},
			VMValue{Kind: VMKindBoxed, Boxed: String{Value: "plain"}},
			VMValue{Kind: VMKindBoxed, Boxed: BytecodeFunction{Name: "f", Index: int64(i)}},
		)
	}
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = CloneVMValues(globals)
	}
}
