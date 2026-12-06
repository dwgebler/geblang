package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const entryGenericInspector = `module inspector;
import reflect;
import relay;

export func show(any target): string {
    return "${reflect.typeParameters(target)} ${reflect.parentType(target)}";
}

export func relayed(any target): string {
    return relay.show(target);
}
`

const entryGenericRelay = `module relay;
import reflect;

export func show(any target): string {
    return "${reflect.typeParameters(target)} ${reflect.parentType(target)}";
}
`

const entryGenericMain = `import io;
import inspector;
from inspector import show as fromShow;

class Note {}
class Box<T> {
    ?T value = null;
}
class NoteBox extends Box<Note> {}

io.println(inspector.show(Box));
io.println(inspector.show(NoteBox));
io.println(inspector.show(NoteBox()));
io.println(fromShow(NoteBox));
io.println(inspector.relayed(Box));
io.println(inspector.relayed(NoteBox()));
`

const entryGenericWant = "[\"T\"] null\n[] Box<Note>\n[] Box<Note>\n[] Box<Note>\n[\"T\"] null\n[] Box<Note>\n"

func TestParityReflectGenericsOfEntryClassesFromOtherModules(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{"inspector.gb": entryGenericInspector, "relay.gb": entryGenericRelay} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ev, vm := parityOutputsModulesDir(t, dir, entryGenericMain)
	if ev != entryGenericWant || vm != entryGenericWant {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, entryGenericWant)
	}
}
