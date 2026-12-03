package bytecode_test

import "testing"

func TestDestructuringAssignmentKeepsStackBalanced(t *testing.T) {
	source := `import io;
int ga = 0;
int gb = 0;
func listForm(int a): int { int b = 0; [a, b] = [3, 1]; return a + b; }
func multiForm(int a): int { int b = 0; a, b = 3, 1; return a + b; }
func dictForm(int a): int { int b = 0; {a, b} = {"a": 3, "b": 1}; return a + b; }
func untypedForm(): int { let a = 0; let b = 0; [a, b] = [3, 1]; return a + b; }
func globalForm(): int { [ga, gb] = [3, 1]; return ga + gb; }
func capturedForm(): int { int a = 0; int b = 0; let f = func(): void { [a, b] = [3, 1]; }; f(); return a + b; }
func loopedForm(): int { int a = 0; int b = 0; int t = 0; for (int i = 0; i < 1000; i++) { [a, b] = [i, 1]; t += b; } return t; }
func exprForm(): string { int a = 0; int b = 0; let r = ([a, b] = [3, 1]); return "${r} ${a} ${b}"; }
class T {
    func show(int got): void { io.println("${got}"); }
    func run(): void {
        this.show(listForm(2));
        this.show(multiForm(2));
        this.show(dictForm(2));
        this.show(untypedForm());
        this.show(globalForm());
        this.show(capturedForm());
        this.show(loopedForm());
        io.println(exprForm());
    }
}
class U extends T {}
T().run();
U().run();
try { int a = 0; int b = 0; [a, b] = [1]; } catch (Error e) { io.println("${typeof(e)} ${e.message}"); }
try { int a = 0; int b = 0; let r = ([a, b] = [1]); } catch (Error e) { io.println("${typeof(e)} ${e.message}"); }
`
	ev, vm := parityOutputs(t, source)
	block := "4\n4\n4\n4\n4\n4\n1000\n[3, 1] 3 1\n"
	want := block + block +
		"RuntimeError list has 1 elements, destructuring expects 2\n" +
		"RuntimeError list has 1 elements, destructuring expects 2\n"
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}
