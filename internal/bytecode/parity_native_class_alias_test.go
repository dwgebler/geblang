package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const nativeClassAliasDonor = `module nativealiasdonor;
import http;
import store;
export type Reply = http.Response;
export type Box = store.Store;
`

func TestParityQualifiedNativeClassAlias_Constructs(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "nativealiasdonor.gb"), []byte(nativeClassAliasDonor), 0o644); err != nil {
		t.Fatal(err)
	}
	ev, vm := parityOutputsModulesDir(t, dir, `import io;
import http;
import nativealiasdonor;
let positional = nativealiasdonor.Reply("body", 403);
io.println(positional.status());
io.println(positional.text());
let keyed = nativealiasdonor.Reply({"status": 404, "body": "gone"});
io.println(keyed.status());
list<any> args = ["spread", 405];
io.println(nativealiasdonor.Reply(...args).status());
io.println(positional instanceof http.Response);
let box = nativealiasdonor.Box();
box.set("k", 7);
io.println(box.get("k"));
`)

	want := "403\nbody\n404\n405\ntrue\n7\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator=%q vm=%q want %q", ev, vm, want)
	}
}
