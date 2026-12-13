package bytecode_test

import "testing"

const llmToolHandlerParitySource = `import io;
import llm;

list<string> kinds = [];
let search = {
    "name": "search",
    "parameters": {
        "type": "object",
        "properties": {"query": {"type": "string"}, "limit": {"type": "number"}},
        "required": ["query"],
        "additionalProperties": false,
    },
    "handler": func(dict<string, any> args): any {
        kinds.push("${typeof(args["limit"] ?? null)}");
        if (args["query"] == "boom") {
            throw RuntimeError("down");
        }
        return {"q": args["query"], "limit": args["limit"] ?? 0};
    },
};
let fake = llm.fake([
    llm.toolTurn([
        {"name": "search", "arguments": {"query": "a", "limit": 2}},
        {"name": "search", "arguments": {"limit": 1}},
        {"name": "search", "arguments": {"query": "boom"}},
    ]),
    llm.textTurn("ok"),
]);
let r = llm.conversation(fake, {"tools": llm.tools([search])}).run("go");
for (m in r["messages"] as list<any>) {
    if (m["role"] == "tool") {
        io.println("${m["content"]}|${m["isError"] ?? false}");
    }
}
io.println(kinds.join(","));
`

func TestLLMToolHandler_MatchOnBothBackends(t *testing.T) {
	// Arrange
	want := "{\"q\":\"a\",\"limit\":2}|false\n" +
		"invalid arguments for search: query is required|true\n" +
		"down|true\n" +
		"int,null\n"

	// Act
	evalOut, vmOut := parityOutputsStdlib(t, llmToolHandlerParitySource)

	// Assert
	if evalOut != vmOut {
		t.Fatalf("backends differ\neval:\n%s\nvm:\n%s", evalOut, vmOut)
	}
	if evalOut != want {
		t.Fatalf("output = %q, want %q", evalOut, want)
	}
}
