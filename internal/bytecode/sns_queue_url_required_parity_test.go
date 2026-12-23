package bytecode_test

import "testing"

func TestParitySnsSubscribeUntilWithoutQueueUrl_RaisesRuntimeError(t *testing.T) {
	// Arrange
	source := `import io;
import messaging;
let t = messaging.topic({"driver": "sns", "region": "us-east-1", "topicArn": "arn:aws:sns:us-east-1:123:t", "accessKey": "k", "secretKey": "s"});
try {
    t.subscribeUntil(func(any msg): void {}, func(): bool { return true; });
} catch (Error e) {
    io.println("${typeof(e)}: ${e.message}");
}
`
	want := "RuntimeError: sns.subscribeUntil: opts.queueUrl is required to pair the SNS topic with an SQS subscription queue\n"

	// Act
	eval, vm := parityOutputsStdlib(t, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
	}
}
