package bytecode_test

import "testing"

func TestParityReflectMultiDotNames(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import reflect;
import web.router as rt;
io.println(reflect.function("web.router.fromApp"));
io.println(reflect.function("a.b.c"));
io.println(reflect.className(reflect.class("web.http.Request")));
io.println(reflect.function("rt.fromApp") != null);
`)
	want := "null\nnull\nRequest\ntrue\n"
	if ev != want || vm != want {
		t.Fatalf("reflect multi-dot names:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}
