package bytecode_test

import "testing"

func TestParityWebCsrf_SuppliedToken_StoredInCookieAndVerifies(t *testing.T) {
	// Arrange
	source := `import io;
import web.auth as auth;
import web.forms as forms;
import web.http as http;

string token = auth.csrfToken("k");
let response = forms.withCsrf(http.text("form"), "k", {}, 7200, "", token);
string cookie = (http.headerValues(response, "Set-Cookie")[0] as string);
io.println(cookie.startsWith("geb_csrf=" + token + ";"));
let request = http.requestWithBody("POST", "/save", "_csrf=" + token);
request["headers"] = {"Cookie": cookie.substring(0, cookie.indexOf(";")), "Content-Type": "application/x-www-form-urlencoded"};
io.println(forms.verifyCsrf(request, "k"));
try {
    auth.withCsrf(http.text("form"), "k", {}, 7200, "", auth.csrfToken("other"));
} catch (ValueError e) {
    io.println(e.message);
}
`

	// Act
	ev, vm := parityOutputsStdlib(t, source)

	// Assert
	if ev != vm {
		t.Fatalf("evaluator/VM divergence:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	if want := "true\ntrue\nwithCsrf token is not an unexpired CSRF token for this secret\n"; ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}
