package evaluator

import (
	"bytes"
	"testing"

	"geblang/internal/lexer"
	"geblang/internal/parser"
)

func TestRowMapping_IsolatedRequests_LeaveNothingInTheProgramCache(t *testing.T) {
	// Arrange
	program := parser.New(lexer.New(`import db;
import http;
import io;
class Row { int id; func Row(int id) { this.id = id; } }
let c = db.Connection("sqlite", ":memory:");
let own = c.queryOne(Row, "select 1 as id");
let s = http.listen("127.0.0.1:0", func(http.Request r): any { return http.response("${c.queryOne(Row, "select 2 as id").id}"); });
for (i in range(1, 5)) { io.print(http.get("http://" + http.serverAddr(s)).text()); }
http.close(s);
`)).ParseProgram()
	var out bytes.Buffer
	e := New(&out)

	// Act
	_, err := e.Eval(program)

	// Assert
	if err != nil || out.String() != "22222" {
		t.Fatalf("output %q, error %v", out.String(), err)
	}
	cached := 0
	e.rowMapCache.Range(func(any, any) bool { cached++; return true })
	if cached != 1 {
		t.Fatalf("program cache holds %d classes, want only its own", cached)
	}
}
