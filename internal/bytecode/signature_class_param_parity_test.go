package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const classSigLib = `module zoo;

export interface Named {}
export class Animal implements Named {}
export class Dog extends Animal {}
export class Rock {}
export func onAnimal(Animal a): string { return "animal"; }
export func onDog(Dog d): string { return "dog"; }
export func onNamed(Named n): string { return "named"; }
export func onRock(Rock r): string { return "rock"; }
export func makeDog(): Dog { return Dog(); }
export func useDog(func(Dog): string f): string { return f(Dog()); }
export func takeDogs(list<func(Dog): string> l): string { return "dogs ${l.length()}"; }
`

const classSigProgram = `import io;
import zoo;
from zoo import Animal, Dog, Rock;

func early(func(Pebble): string f): string { return "early"; }
func earlyList(list<func(Pebble): string> l): string { return "early list"; }

class Pebble {}
class Stone extends Pebble {}
func onPebble(Pebble p): string { return "pebble"; }
func onStone(Stone s): string { return "stone"; }

func useRock(func(Rock): string f): string { return f(Rock()); }
func wantAnimal(func(): Animal f): string { return "maker"; }
func giveBack(any f): func(Dog): string { return f; }

class Kennel {
    func(Dog): string handler = zoo.onDog;
    func take(func(Dog): string f): string { return f(Dog()); }
}
class SubKennel extends Kennel {}

func attempt(string label, func f): void {
    try { io.println(label + ": " + f()); } catch (TypeError e) { io.println(label + ": " + e.message); }
}

any animal = zoo.onAnimal;
any dog = zoo.onDog;
any named = zoo.onNamed;
any rock = zoo.onRock;
any maker = zoo.makeDog;
any pebble = onPebble;
any stone = onStone;

attempt("contravariant param", () => zoo.useDog(animal));
attempt("interface param", () => zoo.useDog(named));
attempt("unrelated param", () => useRock(dog));
attempt("root param", () => useRock(animal));
attempt("covariant return", () => wantAnimal(maker));
attempt("hoisted subclass", () => early(stone));
attempt("hoisted root", () => early(rock));
attempt("method", () => SubKennel().take(rock));
attempt("field", () => { SubKennel k = SubKennel(); k.handler = rock; return "assigned"; });
attempt("return", () => { giveBack(rock); return "returned"; });
attempt("cast", () => { io.println((rock as func(Dog): string) == null); return "cast"; });
class DogWalker {
    func __invoke(Dog d): string { return "walked"; }
}
class Poodle extends DogWalker {}
attempt("qualified cast", () => (dog as func(zoo.Dog): string)(Dog()));
attempt("invoke object", () => zoo.useDog(Poodle()));
attempt("invoke object unrelated", () => useRock(Poodle()));
io.println(Poodle() instanceof func(zoo.Dog): string);
io.println(Poodle() instanceof func(Rock): string);
io.println(animal instanceof func(Dog): string);
io.println(rock instanceof func(Dog): string);
io.println(stone instanceof func(Pebble): string);
io.println(pebble instanceof func(Stone): string);
match (rock) {
    case func(Dog): string f => io.println("matched dog");
    case func(Rock): string f => io.println("matched rock");
    default => io.println("no match");
}

list<func(Animal): string> animals = [zoo.onAnimal];
list<func(Rock): string> rocks = [zoo.onRock];
list<func(Pebble): string> pebbles = [];
any animalList = animals;
any rockList = rocks;
any pebbleList = pebbles;
attempt("list contravariant", () => zoo.takeDogs(animalList));
attempt("list unrelated", () => zoo.takeDogs(rockList));
attempt("list unrelated root", () => earlyList(rockList));
attempt("list same", () => earlyList(pebbleList));
io.println(animals instanceof list<func(Dog): string>);
io.println(rocks instanceof list<func(Dog): string>);
`

const classSigOutput = `contravariant param: animal
interface param: named
unrelated param: useRock expects func(Rock): string for parameter 'f', got func(Dog): string
root param: useRock expects func(Rock): string for parameter 'f', got func(Animal): string
covariant return: maker
hoisted subclass: early expects func(Pebble): string for parameter 'f', got func(Stone): string
hoisted root: early expects func(Pebble): string for parameter 'f', got func(Rock): string
method: Kennel.take expects func(Dog): string for parameter 'f', got func(Rock): string
field: cannot assign func(Rock): string to func(Dog): string field SubKennel.handler
return: giveBack expects func(Dog): string return, got func(Rock): string
cast: cannot cast func(Rock): string to func(zoo.Dog): string
qualified cast: dog
invoke object: walked
invoke object unrelated: useRock expects func(Rock): string for parameter 'f', got Poodle
true
false
true
false
false
true
matched rock
list contravariant: dogs 1
list unrelated: takeDogs expects list<func(Dog): string> for parameter 'l', got list (element at index 0 is func(Rock): string)
list unrelated root: earlyList expects list<func(Pebble): string> for parameter 'l', got list (element at index 0 is func(Rock): string)
list same: early list
false
false
`

func TestSignatureClassParametersCheckNominallyParity(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "zoo.gb"), []byte(classSigLib), 0o644); err != nil {
		t.Fatal(err)
	}

	// Act
	evOut, vmOut := parityOutputsModulesDir(t, dir, classSigProgram)

	// Assert
	if evOut != classSigOutput {
		t.Fatalf("evaluator output = %q, want %q", evOut, classSigOutput)
	}
	if vmOut != evOut {
		t.Fatalf("vm output = %q, evaluator output = %q", vmOut, evOut)
	}
}
