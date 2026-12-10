package bytecode_test

import "testing"

const llmAgentParitySource = `import io;
import json;
import llm;

enum Mode: string {
    Fast = "fast",
    Slow = "slow"
}

enum Level {
    Low,
    High
}

/**
 * Read a file.
 * @param path Path to read.
 */
func readFile(string path, ?int endLine = null, list<Level> levels = [], Mode mode = Mode.Fast, float weight = 0.5f, decimal ratio = 1.0): string {
    return "${path}|${endLine}|${levels}|${mode}|${weight}|${ratio}";
}

@llm.tool("fail_now", "Always fails.")
func fail(string why): string {
    throw RuntimeError("failed: ${why}");
}

let tools = llm.tools([readFile, fail]);
io.println(json.stringify(tools[0]["parameters"]));
io.println("${tools[1]["name"]}|${tools[1]["description"]}");
let fake = llm.fake([
    llm.toolTurn([
        {"name": "readFile", "arguments": {"path": "a", "levels": ["High", "Low"], "mode": "slow", "weight": 2, "ratio": 1.25}},
        {"name": "readFile", "arguments": {"path": 3}},
        {"name": "fail_now", "arguments": {"why": "x"}},
    ], {"usage": {"inputTokens": 100, "outputTokens": 10}}),
    llm.toolTurn("fail_now", {"why": "y"}, {"usage": {"inputTokens": 100, "outputTokens": 10}}),
    llm.textTurn("unused"),
]);
list<string> events = [];
let convo = llm.conversation(fake, {"model": "m", "tools": tools});
let r = convo.run("go", {
    "onEvent": func(dict<string, any> e): void { events.push(e["type"] as string); },
    "stopWhen": func(dict<string, any> call): bool { return call["arguments"]["why"] == "y"; },
    "price": func(dict<string, any> u): decimal { return (u["inputTokens"] as int) * 0.01; },
});
io.println("${r["stopReason"]}|${r["turns"]}|${r["cost"]}|${r["usage"]["outputTokens"]}|${r["stoppedBy"]["id"]}|${fake.remaining()}");
for (m in r["messages"] as list<any>) {
    if (m["role"] == "tool") {
        io.println("${m["toolCallId"]}|${m["content"]}|${m["isError"] ?? false}");
    }
}
io.println(events.join(","));
try {
    llm.tools([func(int x): int { return x; }]);
} catch (Error e) {
    io.println(e.message);
}
`

const llmAgentParityWant = `{"type":"object","properties":{"path":{"type":"string","description":"Path to read."},"endLine":{"type":["integer","null"]},"levels":{"type":"array","items":{"type":"string","enum":["Low","High"]}},"mode":{"type":"string","enum":["fast","slow"]},"weight":{"type":"number"},"ratio":{"type":"number"}},"required":["path"],"additionalProperties":false}
fail_now|Always fails.
stop_when|2|2.0|20|call_4|1
call_1|a|null|[Level.High, Level.Low]|Mode.Slow|2|1.25|false
call_2|invalid arguments for readFile: path must be string, got integer|true
call_3|failed: x|true
call_4|failed: y|true
turn,usage,tool_call,tool_result,tool_call,tool_result,tool_call,tool_result,turn,usage,tool_call,tool_result
llm.tools: an anonymous function has no tool name; pass a declared function
`

func TestLLMToolsConversationAndFake_MatchOnBothBackends(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, llmAgentParitySource)
	if ev != llmAgentParityWant || vm != llmAgentParityWant {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, llmAgentParityWant)
	}
}
