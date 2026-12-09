package bytecode_test

import "testing"

func TestCliIsTerminalStream_MatchesOnBothBackends(t *testing.T) {
	ev, vm := cliParityOutputs(t, `import io;
import cli;
io.println("${cli.isTerminal()} ${cli.isTerminal("stdout")} ${cli.isTerminal("stderr")} ${cli.isTerminal("stdin")}");
cli.withContext({"terminal": true}, func(): void {
    io.println("${cli.isTerminal()} ${cli.isTerminal("stdout")} ${cli.isTerminal("stdin")}");
    cli.withContext({"terminal": false}, func(): void { io.println("${cli.isTerminal("stdout")}"); });
});
for (any stream in ["tty", ""]) {
    try { cli.isTerminal(stream); } catch (ValueError e) { io.println(e.message); }
}
any notAString = 1;
try { cli.isTerminal(notAString); } catch (TypeError e) { io.println(e.message); }
`)

	want := "false false false false\ntrue true true\nfalse\n" +
		"cli.isTerminal stream must be \"stdout\", \"stderr\" or \"stdin\", got \"tty\"\n" +
		"cli.isTerminal stream must be \"stdout\", \"stderr\" or \"stdin\", got \"\"\n" +
		"cli.isTerminal stream must be a string, got int\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}
