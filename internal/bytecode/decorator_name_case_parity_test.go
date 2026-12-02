package bytecode_test

import "testing"

func TestParityDecoratorNamesResolveByExactCase(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import reflect;

func post(callable next, string path): callable {
    return func(any ...args): any { return path + ":" + next(...args); };
}

func wrap(any target): any {
    io.println("wrap ran");
    return target;
}

func upper(string value): string {
    return value.upper();
}

class Tag {
    static func mark(callable next): callable {
        return func(any ...args): any { return "marked:" + next(...args); };
    }
}

@Wrap
class Route {
    @Upper
    string label;

    @upper
    string shout;

    func Route(@Post("ctor") string label) {
        this.label = label;
        this.shout = label;
    }

    @Post("/method")
    func show(): string { return "show"; }

    @Post("/static")
    static func list(): string { return "list"; }

    @post("/real")
    func real(): string { return "real"; }
}

@Post("/function")
func handler(): string { return "handler"; }

@Tag.mark
func dotted(): string { return "dotted"; }

let route = Route("ab");
io.println(route.label + " " + route.shout);
io.println(route.show() + " " + Route.list() + " " + route.real());
io.println(handler() + " " + dotted());
io.println(reflect.decorators(handler)[0]["name"] + " " + reflect.decorators(dotted)[0]["name"]);
`)
	want := "ab AB\nshow list /real:real\nhandler dotted\nPost Tag.mark\n"
	if ev != want || vm != want {
		t.Fatalf("decorator case:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}
