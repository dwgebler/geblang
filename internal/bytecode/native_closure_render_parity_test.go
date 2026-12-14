package bytecode_test

import "testing"

func TestParityClosureRender_PassedThroughNative_RendersAnonymous(t *testing.T) {
	// Arrange
	source := `import io;
import http;
import websocket;

func named(http.StreamHandle s): void {
}

dict<string, any> s = http.stream(func(http.StreamHandle s): void { http.streamWrite(s, "x"); });
io.println(s);
io.println(websocket.upgrade(func(websocket.WebSocketHandle conn): void { websocket.close(conn); }));
io.println("${s["stream"]} ${s["stream"] as string} ${dump(s["stream"])}");
io.println(http.stream(named));
`

	// Act
	ev, vm := parityOutputsStdlib(t, source)

	// Assert
	if ev != vm {
		t.Fatalf("evaluator/VM divergence:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := "{\"stream\": <func>}\n{\"websocket\": <func>}\n<func> <func> func(<func>)\n{\"stream\": <func named>}\n"
	if ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}
