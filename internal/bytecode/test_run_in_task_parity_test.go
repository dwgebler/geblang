package bytecode_test

import "testing"

const testRunInTasks = `import io;
import test;
import async;

int count = 0;

async func answer(): int { return 42; }

class Inner extends test.Test {
    @test
    func awaits(): void {
        count = count + 1;
        this.assertEquals(42, await answer());
    }

    @test
    func fails(): void { this.assertEquals(1, 2); }
}

func summary(any result): string {
    return "${result["passed"]} passed, ${result["failed"]} failed";
}

async func one(): string { return summary(test.run(Inner, {})); }

func each(): generator<string> { yield summary(test.run(Inner, {})); }

let tasks = [1, 2, 3, 4].map((int i) => one());
int busy = 0;
for (i in 0..<20000) { busy = busy + i; }
for (t in tasks) { io.println(await t); }
io.println(busy);

count = 0;
io.println(await one());
io.println(count);
for (line in each()) { io.println(line); }
io.println(count);
`

func TestParityTestRunInTasksLeavesTheProgramAlone(t *testing.T) {
	ev, vm := parityOutputsModulesDir(t, t.TempDir(), testRunInTasks)

	line := "1 passed, 1 failed\n"
	want := line + line + line + line + "199990000\n" + line + "1\n" + line + "2\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
	}
}
