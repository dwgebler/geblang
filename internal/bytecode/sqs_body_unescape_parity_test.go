package bytecode_test

import "testing"

func TestParitySQSReceiveUnescapesTheMessageBody(t *testing.T) {
	// Arrange
	source := `import io;
import http;
import messaging;

let server = http.listen("127.0.0.1:0", func(dict<string, any> req): dict<string, any> {
    return {"status": 200, "headers": {}, "body":
        "<ReceiveMessageResponse><ReceiveMessageResult><Message>" +
        "<MessageId>m-1</MessageId><ReceiptHandle>h&amp;1</ReceiptHandle>" +
        "<Body>{&quot;name&quot;:&quot;Tom &amp; Jerry &lt;tj&gt;&quot;,&quot;n&quot;:&#49;}</Body>" +
        "</Message></ReceiveMessageResult></ReceiveMessageResponse>"};
});
let q = messaging.connect({"driver": "sqs", "region": "us-east-1", "queueUrl": "http://${http.serverAddr(server)}/123/q", "accessKey": "a", "secretKey": "s"});
let message = q.receive(1000) as dict<string, any>;
io.println(message["body"]);
io.println(message["handle"]);
http.shutdown(server);
`

	// Act
	ev, vm := parityOutputsStdlib(t, source)

	// Assert
	if ev != vm {
		t.Fatalf("evaluator/VM divergence:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := "{\"name\":\"Tom & Jerry <tj>\",\"n\":1}\nh&1\n"
	if ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}
