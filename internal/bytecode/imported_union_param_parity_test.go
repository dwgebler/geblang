package bytecode_test

import (
	"strings"
	"testing"
)

const importedUnionParamDonor = `module iupdonor;
export type Key = int | string;
export func maybe(?string name = null, int | string key = 0): string { return "${name}/${key}"; }
export func pick(Key k): string { return "pick ${k}"; }
export func ratio(float | string r): string { return "ratio ${typeof(r)}"; }
export class Slot {
    string id;
    func Slot(int | string id) { this.id = "${id}"; }
    func put(int | string k): string { return "${this.id}:${k}"; }
    static func make(?Key k): string { return "make ${k}"; }
}
`

func TestImportedUnionParameterCallsRunOnBothBackends(t *testing.T) {
	source := `import io;
import iupdonor as u;
from iupdonor import maybe, Slot;
any flag = true;
io.println(u.maybe(null, 1));
io.println(maybe(key: "k"));
io.println(u.pick(2));
io.println(u.ratio(1));
io.println(Slot("a").put(k: 3));
io.println(Slot.make(null));
io.println(u.Slot.make(k: "z"));
try { u.maybe(key: flag); } catch (TypeError e) { io.println(e.message); }
try { u.pick(flag); } catch (TypeError e) { io.println(e.message); }
try { Slot(1).put(flag); } catch (TypeError e) { io.println(e.message); }
try { Slot.make(flag); } catch (TypeError e) { io.println(e.message); }
`
	ev, vm := parityModuleOutputs(t, map[string]string{"iupdonor.gb": importedUnionParamDonor}, source)
	want := strings.Join([]string{
		"null/1", "null/k", "pick 2", "ratio float", "a:3", "make null", "make z",
		"maybe expects int | string for parameter 'key', got bool",
		"pick expects int | string for parameter 'k', got bool",
		"Slot.put expects int | string for parameter 'k', got bool",
		"Slot.make expects ?int | ?string for parameter 'k', got bool",
	}, "\n") + "\n"
	if ev != vm || ev != want {
		t.Fatalf("evaluator=%q\nvm=%q\nwant=%q", ev, vm, want)
	}
}
