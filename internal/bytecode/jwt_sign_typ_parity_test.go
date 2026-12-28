package bytecode_test

import "testing"

func TestParityJwtSign_TypOption(t *testing.T) {
	// Arrange
	modules := map[string]string{"signing.gb": `module signing;
import crypt;
export func sign(dict<string, any> opts): string { return crypt.jwtSign({"sub": "a"}, "k", opts); }
`}
	source := `import io;
import crypt;
import signing;
for (opts in [{}, {"typ": "at+jwt"}, {"kid": "a\u{1}<b>", "typ": "logout+jwt"}, {"typ": ""}, {"typ": 1}]) {
    try {
        let token = signing.sign(opts);
        io.println("${crypt.jwtDecode(token)["header"]["typ"]} ${crypt.jwtVerify(token, "k")["sub"]}");
    } catch (ValueError e) { io.println(e.message); }
}
`
	refused := "crypt.jwtSign opts.typ must be a non-empty string\n"
	want := "JWT a\nat+jwt a\nlogout+jwt a\n" + refused + refused

	// Act
	eval, vm := parityModuleOutputs(t, modules, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval:\n%s\nvm:\n%s\nwant:\n%s", eval, vm, want)
	}
}
