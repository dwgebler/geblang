package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParityGenericInterfaceFields_DottedModules(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "shop"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, source := range map[string]string{
		"models.gb":    "module shop.models;\nexport class User { int n = 1; }\nexport class Repo<Entity> {}\n",
		"other.gb":     "module shop.other;\nexport class User { int n = 2; }\n",
		"contracts.gb": "module shop.contracts;\nimport shop.models;\nexport interface Keyed<T> { T key; }\nexport interface Owned { list<models.User> key; }\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, "shop", name), []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	source := interfaceFieldHelpers + `
import shop.models;
import shop.other;
import shop.contracts;
from shop.models import User;
interface HasUser { User key; }
interface Show<T> { func show(T x): string { return "shown"; } }
class Entity {}
class One implements contracts.Keyed<models.User> {}
class Many implements contracts.Keyed<list<models.User>> {}
class Named<V> implements contracts.Keyed<dict<string, V>> {}
class Owner implements contracts.Owned {}
class Both implements Keyed<models.User>, HasUser {}
class Lists implements Keyed<list<User>>, contracts.Owned {}
class Mixed<A> extends models.Repo<int> implements Show<list<A | Entity>> {}
each("One", () => One(), [models.User(), other.User()]);
each("Many", () => Many(), [[models.User()], [other.User()]]);
each("Named", () => Named<models.User>(), [{"a": models.User()}, {"a": other.User()}]);
each("Owner", () => Owner(), [[models.User()], [other.User()]]);
each("Both", () => Both(), [models.User(), other.User()]);
each("Lists", () => Lists(), [[models.User()], [other.User()]]);
any mixed = Mixed<int | string>();
t("Mixed", () => mixed.show([Entity(), 1]));
t("Mixed bool", () => mixed.show([true]));
io.println(mixed instanceof Show<list<int | string | Entity>>);
`
	want := `One User: ok
One User: cannot assign shop.other.User to models.User field One.key
Many list: ok
Many list: cannot assign list to list<models.User> field Many.key (element at index 0 is shop.other.User)
Named dict: ok
Named dict: cannot assign dict to dict<string, V> (dict<string, shop.models.User>) field Named.key (value for key a is shop.other.User)
Owner list: ok
Owner list: cannot assign list to list<models.User> field Owner.key (element at index 0 is shop.other.User)
Both User: ok
Both User: cannot assign shop.other.User to models.User field Both.key
Lists list: ok
Lists list: cannot assign list to list<shop.models.User> field Lists.key (element at index 0 is shop.other.User)
Mixed: shown
Mixed bool: Mixed.show expects list<int | string | Entity> for parameter 'x', got list (element at index 0 is bool)
true
`

	// Act
	evaluated, compiled := parityOutputsModulesDir(t, dir, source)

	// Assert
	if evaluated != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", evaluated, want)
	}
	if compiled != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", compiled, want)
	}
}
