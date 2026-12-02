package bytecode_test

import (
	"bytes"
	"io"
	"testing"

	"geblang/internal/bytecode"
	"geblang/internal/evaluator"
	"geblang/internal/lexer"
	"geblang/internal/parser"
)

const rowMapperBenchSetup = `import db;

enum Kind: string { A = "a", B = "b" }

class Base { int id; }

class Item extends Base {
    string name;
    ?string note;
    Kind kind;
    decimal price;
    int qty = 1;
}

let conn = db.Connection("sqlite", ":memory:");
conn.exec("create table items (id integer, name text, note text, kind text, price text, qty integer)");
conn.exec("with recursive n(i) as (select 1 union all select i + 1 from n where i < 3000) insert into items select i, 'item' || i, null, 'a', '1.5', i from n");
`

const rowMapperBenchQueryOne = rowMapperBenchSetup + `
let total = 0;
for (i in range(1, 3000)) {
    Item item = conn.queryOne(Item, "select * from items where id = ?", i);
    total = total + item.qty;
}
`

const rowMapperBenchQueryOneDict = rowMapperBenchSetup + `
let total = 0;
for (i in range(1, 3000)) {
    let row = conn.queryOne("select * from items where id = ?", i);
    total = total + row["qty"];
}
`

const rowMapperBenchMapTo = rowMapperBenchSetup + `
let total = 0;
for (item in conn.query("select * from items").mapTo(Item)) {
    total = total + item.qty;
}
`

func runRowMapperBenchVM(b *testing.B, source string) {
	b.Helper()
	p := parser.New(lexer.New(source))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		b.Fatalf("parse errors: %v", p.Errors())
	}
	chunk, err := bytecode.Compile(program, []byte(source), "bench")
	if err != nil {
		b.Fatalf("compile error: %v", err)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		var out bytes.Buffer
		stateful := evaluator.New(&out)
		loader := newHarnessLoader(&out, stateful)
		loader.SetMainChunk(chunk)
		vm := bytecode.NewVMWithModuleLoader(chunk, &out, loader)
		loader.SetMainVM(vm)
		vm.SetStatefulNativeCaller(stateful)
		stateful.SetMethodDispatcher(vm)
		if err := vm.Run(); err != nil {
			b.Fatalf("vm error: %v", err)
		}
	}
}

func runRowMapperBenchEvaluator(b *testing.B, source string) {
	b.Helper()
	p := parser.New(lexer.New(source))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		b.Fatalf("parse errors: %v", p.Errors())
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := evaluator.New(io.Discard).Eval(program); err != nil {
			b.Fatalf("evaluator error: %v", err)
		}
	}
}

func BenchmarkDBRowMapperQueryOneVM(b *testing.B) {
	runRowMapperBenchVM(b, rowMapperBenchQueryOne)
}

func BenchmarkDBRowMapperQueryOneEvaluator(b *testing.B) {
	runRowMapperBenchEvaluator(b, rowMapperBenchQueryOne)
}

func BenchmarkDBRowMapperQueryOneDictVM(b *testing.B) {
	runRowMapperBenchVM(b, rowMapperBenchQueryOneDict)
}

func BenchmarkDBRowMapperMapToVM(b *testing.B) {
	runRowMapperBenchVM(b, rowMapperBenchMapTo)
}

func BenchmarkDBRowMapperMapToEvaluator(b *testing.B) {
	runRowMapperBenchEvaluator(b, rowMapperBenchMapTo)
}
