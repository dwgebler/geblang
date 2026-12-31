package bytecode_test

import "testing"

const testCasesProbe = `import async;
import io;
import test;

class Tables extends test.Test {
    func inherited(): list<any> { return [[1, 1], [2, 3]]; }
    func boom(): list<any> { throw ValueError("no table"); }
    func noTable(): list<any> { this.skip("no database"); return []; }
    func none(): list<any> { return []; }
    func number(): int { return 5; }
    static func fixed(): list<any> { return [[1, 1]]; }
    static func fails(): list<any> { throw ValueError("static"); }
    static async func soon(): list<any> { await async.sleep(1); return [[2, 2]]; }
    static int count = 3;
    async func later(): list<any> { await async.sleep(1); return [[1, 1]]; }
}

class Rows extends Tables {
    int calls = 0;
    func setup(): void { this.calls = this.calls + 1; }
    func labelled(): dict<string, any> { return {"empty": ["", 0], "wrong": ["hello", 4]}; }
    func named(): list<any> { return [{"expected": 2, "input": "ab"}, {"input": "x"}, {"input": "x", "nope": 1}, {1: 2}]; }
    func singles(): list<any> { return [1, "two", [[3, 4]], [{"k": 1}]]; }

    @test
    @cases("labelled")
    func length(string input, int expected): void { this.assertEquals(expected, input.length()); }
    @test
    @cases("named")
    func byName(string input, int expected = 1): void { this.assertEquals(expected, input.length()); }
    @test
    @cases("singles")
    func ownInstance(any value): void { this.assertEquals(1, this.calls); this.assertNotEquals("two", value); }
    @test
    @cases("inherited")
    func fromParent(int a, int b): void { this.assertEquals(a, b); }
    @test
    @cases("own")
    func ownStatic(int a): void { this.assertEquals(5, a); }
    static func own(): list<any> { return [5]; }
    @test
    @cases("Fixed")
    func parentStatic(int a, int b): void { this.assertEquals(a, b); }
    @test
    @cases("soon")
    func asyncStatic(int a, int b): void { this.assertEquals(a, b); }
    @test
    @cases("fails")
    func failingStatic(int a): void {}
    @test
    @cases("count")
    func staticField(int a): void {}
    @test
    @cases("caseless")
    func anyCase(string input): void { this.assertEquals("a", input); }
    func caseless(): list<any> { return [{"Input": "a"}]; }
    @test
    @cases("later")
    async func waits(int a, int b): void { await async.sleep(1); this.assertEquals(a, b); }
    @test
    @cases("singles")
    func typed(int a): void {}
    @test
    @cases("none")
    func empty(int a): void {}
    @test
    @cases("number")
    func notRows(int a): void {}
    @test
    @cases("boom")
    func throwing(int a): void {}
    @test
    @cases("noTable")
    func skipping(int a): void {}
    @test
    @cases("missing")
    func missingTable(int a): void {}
    @test
    @cases
    func unnamed(int a): void {}
    @test
    @Skip("later")
    @cases("boom")
    func skipped(int a): void {}
}

func report(dict<string, any> run): void {
    io.println("${run["total"]} ${run["passed"]} ${run["failed"]} ${run["skipped"]}");
    for (one in (run["tests"] as list<any>)) {
        let entry = one as dict<string, any>;
        io.println("${entry["passed"]} ${entry["name"]} ${entry["message"] ?? ""}");
    }
}
report(test.run(Rows));
report(test.run(Rows, {"methods": ["length"]}));
`

const testCasesWant = `30 13 15 2
true length[empty] 
false length[wrong] AssertionError: expected 4, got 5
true byName[0] 
true byName[1] 
false byName[2] RuntimeError: no matching overload for Rows.byName
false byName[3] the keys of a row must be parameter names, got 1
true ownInstance[0] 
false ownInstance[1] AssertionError: did not expect two
true ownInstance[2] 
true ownInstance[3] 
true fromParent[0] 
false fromParent[1] AssertionError: expected 2, got 3
true ownStatic[0] 
true parentStatic[0] 
true asyncStatic[0] 
false failingStatic @cases("fails"): ValueError: static
false staticField @cases("count"): the class has no method count
true anyCase[0] 
true waits[0] 
true typed[0] 
false typed[1] TypeError: Rows.typed expects int for parameter 'a', got string
false typed[2] TypeError: Rows.typed expects int for parameter 'a', got list<int>
false typed[3] TypeError: Rows.typed expects int for parameter 'a', got dict<string,int>
false empty @cases("none"): none returned no rows
false notRows @cases("number"): number must return a list or a dict, got int
false throwing @cases("boom"): ValueError: no table
false skipping no database
false missingTable @cases("missing"): the class has no method missing
false unnamed @cases takes the name of one method, such as @cases("rows")
false skipped later
2 1 1 0
true length[empty] 
false length[wrong] AssertionError: expected 4, got 5
`

func TestTestCases_BothRuntimes_ReportEachRow(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, testCasesProbe)
	if ev != testCasesWant || vm != testCasesWant {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, testCasesWant)
	}
}
