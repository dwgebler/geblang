package bytecode_test

import "testing"

const llmConversationStreamParitySource = `import io;
import llm;

func add(int a, int b): int {
    return a + b;
}

class Log {
    list<string> lines = [];

    func record(dict<string, any> e): void {
        if (e["type"] == "text" || e["type"] == "tool_call") {
            this.lines.push("${e["turn"] ?? "-"}:${e["type"]}:${e["text"] ?? e["call"]["name"]}");
        }
    }
}

let fake = llm.fake([
    llm.textTurn("Checking.", {"stopReason": "pause_turn"}),
    llm.toolTurn("add", {"a": 2, "b": 3}),
    llm.textTurn("5"),
]);
let log = Log();
let r = llm.conversation(fake, {"tools": llm.tools([add])}).run("2+3?", {"stream": true, "onEvent": log.record});
io.println(log.lines.join("|"));
io.println("${r["content"]} ${r["turns"]} ${fake.requests[2]["method"]}");
try {
    llm.conversation(llm.fake([]), {}).run("x", {"stream": true});
} catch (Error e) {
    io.println(e.message);
}
`

func TestLLMConversationStream_MatchOnBothBackends(t *testing.T) {
	// Arrange
	want := "1:text:Checking.|-:tool_call:add|3:text:5\n" +
		"5 3 chatStream\n" +
		"llm.fake: no scripted turn left for request 1\n"

	// Act
	evalOut, vmOut := parityOutputsStdlib(t, llmConversationStreamParitySource)

	// Assert
	if evalOut != vmOut {
		t.Fatalf("backends differ\neval:\n%s\nvm:\n%s", evalOut, vmOut)
	}
	if evalOut != want {
		t.Fatalf("output = %q, want %q", evalOut, want)
	}
}
