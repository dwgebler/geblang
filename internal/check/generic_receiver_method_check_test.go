package check

import (
	"os"
	"path/filepath"
	"testing"

	"geblang/internal/modules"
)

func TestSourceChecksBoundClassMethodArguments(t *testing.T) {
	const box = `class Box<T> {
    func put(T value): void {}
    func many(list<T> values): void {}
}
`
	cases := map[string]string{
		"inferred receiver":           `let box = Box<int>(); box.put("bad");`,
		"declared receiver":           `Box<int> box = Box<int>(); box.put("bad");`,
		"temporary receiver":          `Box<int>().put("bad");`,
		"parameter receiver":          `func fill(Box<int> box): void { box.put("bad"); }`,
		"named argument":              `let box = Box<int>(); box.put(value: "bad");`,
		"decimal variable":            `let box = Box<float>(); let value = 1.5; box.put(value);`,
		"nested parameter":            `let box = Box<int>(); box.many(["bad"]);`,
		"this receiver":               `class Child extends Box<int> { func fail(): void { this.put("bad"); } }`,
		"fixed subclass":              `class IntBox extends Box<int> {} let box = IntBox(); box.put("bad");`,
		"own subclass method":         `class Child<U> extends Box<U> { func own(U value): void {} } Child<int>().own("bad");`,
		"multiple inheritance levels": `class Child<U> extends Box<list<U>> {} class Grand<V> extends Child<V> {} Grand<int>().put(["bad"]);`,
		"field receiver":              `class Holder { Box<int> value = Box<int>(); } Holder().value.put("bad");`,
		"generic subclass":            `class Child<U> extends Box<list<U>> {} let box = Child<int>(); box.put(["bad"]);`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			_, diags := Source(filepath.Join(dir, "main.gb"), box+body, Options{CrossModule: true, Resolver: modules.NewResolver([]string{dir})})
			if !hasDiag(diags, "semantic", " for parameter '") {
				t.Fatalf("known generic argument mismatch accepted: %+v", diags)
			}
		})
	}
}

func TestSourceChecksImportedGenericParentArguments(t *testing.T) {
	dir := t.TempDir()
	donor := `module donor;
export class Box<T> {
    func put(T value): void {}
}
export class Nested<U> extends Box<list<U>> {}
`
	if err := os.WriteFile(filepath.Join(dir, "donor.gb"), []byte(donor), 0o644); err != nil {
		t.Fatal(err)
	}
	for name, source := range map[string]string{
		"qualified":         `import donor; let box = donor.Box<int>(); box.put("bad");`,
		"from import":       `from donor import Box; let box = Box<int>(); box.put("bad");`,
		"local subclass":    `import donor; class IntBox extends donor.Box<int> {} IntBox().put("bad");`,
		"imported subclass": `import donor; donor.Nested<int>().put(["bad"]);`,
	} {
		t.Run(name, func(t *testing.T) {
			_, diags := Source(filepath.Join(dir, "main.gb"), source, Options{CrossModule: true, Resolver: modules.NewResolver([]string{dir})})
			if !hasDiag(diags, "semantic", " for parameter '") {
				t.Fatalf("imported generic mismatch accepted: %+v", diags)
			}
		})
	}
}

func TestSourcePreservesValidAndOpaqueGenericMethodCalls(t *testing.T) {
	dir := t.TempDir()
	prefix := `class Box<T> {
    func put(T value): void {}
    func many(list<T> values): void {}
    func choose<U>(T value, U label): T { return value; }
}
class IntBox extends Box<int> {}
class Nested<U> extends Box<list<U>> {}
`
	for name, body := range map[string]string{
		"bound":            `let box = Box<int>(); box.put(1); box.put(value: 2); box.many([1, 2]);`,
		"method generic":   `let box = Box<int>(); box.choose<string>(1, "label");`,
		"nullable":         `let box = Box<?int>(); box.put(null); box.put(1);`,
		"union":            `let box = Box<int | string>(); box.put(1); box.put("s");`,
		"inherited":        `IntBox().put(1); Nested<int>().put([1]);`,
		"opaque argument":  `func apply(Box<int> box, any value): void { box.put(value); }`,
		"unbound receiver": `func apply<U>(Box<U> box, U value): void { box.put(value); }`,
		"raw receiver":     `let box = Box(); box.put("s");`,
		"int to float":     `let box = Box<float>(); let value = 1; box.put(value); Box<decimal>().many([1.5]);`,
	} {
		t.Run(name, func(t *testing.T) {
			_, diags := Source(filepath.Join(dir, "main.gb"), prefix+body, Options{CrossModule: true, Resolver: modules.NewResolver([]string{dir})})
			for _, diag := range diags {
				if diag.Severity == SeverityError {
					t.Fatalf("valid or runtime-opaque call rejected: %+v", diags)
				}
			}
		})
	}
}

func TestSourceBindsImportedModelTypesWithoutLosingModuleIdentity(t *testing.T) {
	dir := t.TempDir()
	donor := `module donor;
export class Product {}
export class Box<T> { func put(T value): void {} }
export class Products extends Box<Product> {}
`
	if err := os.WriteFile(filepath.Join(dir, "donor.gb"), []byte(donor), 0o644); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"local binding":     `class Product {} let box = donor.Box<Product>(); box.put(donor.Product());`,
		"inherited binding": `class Product {} let box = donor.Products(); box.put(Product());`,
	} {
		t.Run(name, func(t *testing.T) {
			_, diags := Source(filepath.Join(dir, "main.gb"), "import donor;\n"+body, Options{CrossModule: true, Resolver: modules.NewResolver([]string{dir})})
			if !hasDiag(diags, "semantic", " for parameter '") {
				t.Fatalf("different module's Product accepted: %+v", diags)
			}
		})
	}
	_, diags := Source(filepath.Join(dir, "main.gb"), `import donor;
class Product {}
let local = donor.Box<Product>(); local.put(Product());
let imported = donor.Products(); imported.put(donor.Product());`, Options{CrossModule: true, Resolver: modules.NewResolver([]string{dir})})
	for _, diag := range diags {
		if diag.Severity == SeverityError {
			t.Fatalf("matching module's Product rejected: %+v", diags)
		}
	}
}

func TestSourceChecksInheritedStaticClassBindings(t *testing.T) {
	dir := t.TempDir()
	prefix := `class Box<T> { static func identity(T value): T { return value; } }
class IntBox extends Box<int> {}
`
	_, bad := Source(filepath.Join(dir, "main.gb"), prefix+`IntBox.identity("bad");`, classCheckOpts(dir))
	if !hasDiag(bad, "semantic", " for parameter '") {
		t.Fatalf("static class binding ignored: %+v", bad)
	}
	_, good := Source(filepath.Join(dir, "main.gb"), prefix+`IntBox.identity(3);`, classCheckOpts(dir))
	for _, diag := range good {
		if diag.Severity == SeverityError {
			t.Fatalf("valid static call rejected: %+v", good)
		}
	}
}

func TestSourceBindsQualifiedGenericSignaturesAcrossDifferentAliases(t *testing.T) {
	dir := t.TempDir()
	for name, source := range map[string]string{
		"boxes.gb": "module boxes; export class Crate<T> {}",
		"other.gb": "module other; export class Crate<T> {}",
		"shelves.gb": `module shelves; import boxes as internalBoxes;
export class Shelf<T> { func count(internalBoxes.Crate<T> crate): int { return 0; } }
export class Child<U> extends Shelf<U> {}`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for name, call := range map[string]string{
		"base":  `shelves.Shelf<int>().count(other.Crate<int>());`,
		"child": `shelves.Child<int>().count(other.Crate<int>());`,
	} {
		t.Run(name, func(t *testing.T) {
			_, diags := Source(filepath.Join(dir, "main.gb"), "import boxes as externalBoxes; import other; import shelves;\n"+call, classCheckOpts(dir))
			if !hasDiag(diags, "semantic", " for parameter '") {
				t.Fatalf("qualified generic identity mismatch accepted: %+v", diags)
			}
		})
	}
	_, diags := Source(filepath.Join(dir, "main.gb"), `import boxes as externalBoxes; import shelves;
shelves.Shelf<int>().count(externalBoxes.Crate<int>());
shelves.Child<int>().count(externalBoxes.Crate<int>());`, classCheckOpts(dir))
	for _, diag := range diags {
		if diag.Severity == SeverityError {
			t.Fatalf("matching generic identity rejected: %+v", diags)
		}
	}
}

func TestSourceKeepsMethodTypeParametersSeparateFromReceiverBindings(t *testing.T) {
	dir := t.TempDir()
	source := `class Box<T> { func own<T>(T value): T { return value; } }
let box = Box<int>();
box.own("s");
box.own<string>("s");`
	_, diags := Source(filepath.Join(dir, "main.gb"), source, classCheckOpts(dir))
	for _, diag := range diags {
		if diag.Severity == SeverityError {
			t.Fatalf("method generic shadowing rejected: %+v", diags)
		}
	}
}
