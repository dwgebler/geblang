package bytecode_test

import "testing"

func TestParitySessionStores_DefaultSecureOnHttps(t *testing.T) {
	// Arrange
	source := `import io;
import db;
import web.session as session;
class Counting extends session.MemorySessionStore {
    int saves = 0;
    func Counting() { parent(60); }
    func save(dict<string, any> response, dict<string, any> data, dict<string, any> options, dict<string, any> request = {}): dict<string, any> {
        this.saves = this.saves + 1;
        return parent.save(response, data, options, request);
    }
}
func secure(any response): bool {
    return (((response as dict<string, any>)["headers"] as dict<string, any>)["Set-Cookie"] as string).contains("; Secure");
}
let https = {"scheme": "https", "headers": {}};
let plain = {"scheme": "http", "headers": {}};
let stores = [
    session.memorySessionStore(60),
    session.databaseSessionStore(db.Connection("sqlite", ":memory:"), "s", 60).install(),
    session.cookieSessionStore("00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff", 60),
    Counting()
];
for (store in stores) {
    io.println([
        secure(store.save({}, {"u": 1}, {}, https)),
        secure(store.regenerate({}, {"u": 1}, {}, https)),
        secure(session.regenerate(store, {}, {"u": 1}, {}, https)),
        secure(session.withFlash(store, {}, https, "info", "hi", {})),
        secure(store.save({}, {"u": 1}, {"secure": false}, https)),
        secure(store.save({}, {"u": 1}, {}, plain)),
        secure(store.save({}, {"u": 1}, {}))
    ]);
}
io.println([secure(session.withSession({}, {}, "k", {}, 60, https)), secure(session.withSession({}, {}, "k", {"secure": false}, 60, https))]);
`
	row := "[true, true, true, true, false, false, false]\n"
	want := row + row + row + row + "[true, false]\n"

	// Act
	eval, vm := parityOutputsStdlib(t, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
	}
}
