package bytecode_test

import (
	"io"
	"testing"

	"geblang/internal/bytecode"
	"geblang/internal/runtime"
)

// BenchmarkWrapperCall measures the pooled wrapper-VM path an embedder or native callback takes into a module function.
func BenchmarkWrapperCall(b *testing.B) {
	chunk := compileSource(b, `
class Box {
    int n;
    func Box(int n) { this.n = n; }
}
func add(int a, int b): int { return a + b; }
`)
	vm := bytecode.NewVM(chunk, io.Discard)
	if err := vm.Run(); err != nil {
		b.Fatal(err)
	}
	add, box := int64(-1), int64(-1)
	for i, fn := range chunk.Functions {
		if fn.Name == "add" {
			add = int64(i)
		}
	}
	for i, class := range chunk.Classes {
		if class.Name == "Box" {
			box = int64(i)
		}
	}
	args := []runtime.Value{runtime.SmallInt{Value: 2}, runtime.SmallInt{Value: 3}}
	b.Run("function", func(b *testing.B) {
		b.ReportAllocs()
		b.RunParallel(func(pb *testing.PB) {
			for pb.Next() {
				if _, err := vm.CallFunction(add, args); err != nil {
					b.Fatal(err)
				}
			}
		})
	})
	b.Run("constructor", func(b *testing.B) {
		b.ReportAllocs()
		b.RunParallel(func(pb *testing.PB) {
			for pb.Next() {
				if _, err := vm.ConstructClass(box, args[:1]); err != nil {
					b.Fatal(err)
				}
			}
		})
	})
}
