package bytecode_test

import "testing"

func TestMessageQueueNack_DefaultRaisesNotSupported_OnBothBackends(t *testing.T) {
	src := `import io;
import messaging;

class Plain implements messaging.MessageQueue {
    func publish(any payload): void {}
    func receive(int timeoutMs): ?dict<string, any> { return null; }
    func ack(any messageId): void {}
    func consume(callable handler): void {}
    func close(): void {}
}

try { Plain().nack({"id": "1"}, false); } catch (messaging.NotSupportedError e) { io.println("${typeof(e)}: ${e.message}"); }
`
	want := "NotSupportedError: nack is not supported by this queue\n"

	ev, vm := parityOutputsStdlib(t, src)

	if ev != vm || ev != want {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
	}
}
