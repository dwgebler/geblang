package bytecode_test

import "testing"

const stampDonor = `module stamp_donor;
import async;

export int counter = 0;
export string text = "";
list<int> seen = [];

export func bump(): int {
    counter = counter + 1;
    return counter;
}
export func count(): int { return counter; }
export func append(string s): string {
    text = text + s;
    text += "|";
    return text;
}
export func note(int v): int {
    seen.push(v);
    return seen.length();
}
export func seenText(): string { return "${seen}"; }
export func bumpElsewhere(): int {
    return async.await(async.run(func(): int { return bump(); })) as int;
}
`

const stampRelay = `module stamp_relay;
import stamp_donor as donor;

export func bumps(int n): int {
    for (int i = 0; i < n; i++) {
        donor.bump();
    }
    return donor.count();
}
`

func TestParityModuleGlobalsAfterWorkerWriteBack(t *testing.T) {
	dir := writeParityModules(t, map[string]string{"stamp_donor.gb": stampDonor, "stamp_relay.gb": stampRelay})
	ev, vm := parityOutputsModulesDir(t, dir, `import io;
import async;
import stamp_donor as donor;
import stamp_relay as relay;
from stamp_donor import counter;

for (int i = 0; i < 3; i++) {
    donor.bump();
}
io.println("${donor.count()} ${donor.counter} ${counter}");
io.println(relay.bumps(2));
io.println(donor.bump());
io.println(async.await(async.run(func(): int { return donor.bump(); })));
io.println(donor.bump());
io.println(donor.bumpElsewhere());
io.println(donor.count());
for (int i = 0; i < 3; i++) {
    io.println(donor.append("${i}"));
}
io.println(donor.text);
io.println(donor.note(1));
io.println(donor.note(2));
io.println(donor.seenText());
io.println("${donor.counter} ${counter}");
`)
	want := "3 3 3\n5\n6\n7\n8\n9\n9\n0|\n0|1|\n0|1|2|\n0|1|2|\n1\n2\n[1, 2]\n9 9\n"
	if ev != want || vm != ev {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
