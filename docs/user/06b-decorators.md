# Decorators

<!-- docsite:split-from 05-functions-callables.md -->
<!-- docsite:split-from 06-classes-interfaces.md -->

A decorator is a line that starts with `@`, written above a declaration. It adds
something to that declaration without changing its code. For example, `@memoize`
above a function makes it remember its results.

What a decorator does depends on its name:

- **A built-in name**, such as `@memoize` or `@immutable`, does what this manual
  says it does.
- **The name of a function you can call here** runs that function. It receives
  the thing being decorated, and can add behaviour such as logging, caching,
  retries or timing.
- **Any other name** does nothing by itself. It is a label, called **metadata**,
  that other code can look up. Frameworks use labels such as `@Get("/users")`
  for configuration.

| You want to | Go to |
|---|---|
| Use a decorator that comes with the language | [Built-in decorators](#built-in-decorators) |
| Add behaviour around a function or method | [Writing your own decorator](#writing-your-own-decorator) |
| Act on a whole class, or on its construction | [Decorating classes](#decorating-classes) and [constructors](#decorating-constructors) |
| Clean up or check every value written to a field | [Decorating fields](#decorating-fields) |
| Know when decorator code runs | [When decorators run](#when-decorators-run) |
| Attach information for other code to read | [Decorators as metadata](#decorators-as-metadata) |

<a id="decorators-1"></a>
<a id="other-built-in-decorators"></a>

## Built-in decorators

| Decorator | Put it on | What it does |
|---|---|---|
| [`@memoize`](#memoize) | top-level function | Remembers the result for each set of arguments. |
| [`@deprecated`](#deprecated) | function, method, class | Warns whoever still uses it. |
| [`@override`](06a-inheritance-interfaces.md#override) | method | Checks that it really overrides something. |
| [`@abstract`](#abstract) | class, method | Stops the class being constructed until a subclass completes it. |
| [`@immutable`](06-classes-interfaces.md#immutable-classes) | class, field | Stops changes after construction. |
| [`@dataclass`](06-classes-interfaces.md#data-classes) | class | Writes the constructor, equality, printing and `with`. |

### @memoize

A function that always gives the same answer for the same arguments only needs
to work it out once. This naive Fibonacci would otherwise call itself more than
a million times:

<!-- doctest:run -->
```gb
import io;

int calls = 0;

@memoize
func fib(int n): int {
    calls += 1;
    if (n < 2) {
        return n;
    }
    return fib(n - 1) + fib(n - 2);
}

io.println(fib(30));
io.println("${calls} calls");
```

```text
832040
31 calls
```

The body runs once for each different set of arguments, and later calls return
the stored result. Calls the function makes to itself by name are remembered
too.

- Arguments are compared as dict keys are, so equal values share a result.
- The cache has no size limit and lasts as long as the program. Use it for pure
  functions with a limited range of inputs.
- On a method, an `async` function, a generator or a `void` function it is a
  compile-time error.

### @deprecated

Mark a function, method or class you plan to remove. `geblang check` then
reports every place that uses it, with your message if you give one:

```gb
@deprecated("use fetchUser instead")
func getUser(int id): User {
    return fetchUser(id);
}

# geblang check: warning[deprecated]: use of deprecated getUser: use fetchUser instead
let u = getUser(1);
```

It is only advice, and never changes whether code runs.

<a id="built-in-decorator-abstract"></a>

### @abstract

Some classes exist only to be extended. Mark a method `@abstract` when each
subclass must supply its own, or mark the class when it should never be
constructed directly:

<!-- doctest:run -->
```gb
import io;

class Storage {
    @abstract
    func read(string key): string {
        return "";
    }
}

class MemoryStorage extends Storage {
    func read(string key): string {
        return "value of " + key;
    }
}

@abstract
class Repository {}

io.println(MemoryStorage().read("a"));
for (cls in [Storage, Repository]) {
    try {
        cls();
    } catch (RuntimeError e) {
        io.println(e.message);
    }
}
```

```text
value of a
cannot instantiate Storage: abstract method Storage.read is not implemented
cannot instantiate abstract class Repository
```

A class is abstract when it is marked itself, or when it has or inherits an
`@abstract` method that no more-derived class overrides. Constructing one
directly throws `RuntimeError`.

Geblang has no `abstract` keyword, so an abstract method still has a body. It
runs if a subclass calls `parent.read(key)`, so give it a sensible default or an
explicit `throw`.

<a id="behavioural-decorators-on-functions-methods-and-classes"></a>

## Writing your own decorator

A decorator is an ordinary function. It takes the function being decorated and
returns the one to use in its place, usually called the **wrapper**:

<!-- doctest:run -->
```gb
import io;

func logCalls(callable fn): callable {
    return func(any ... args): any {
        io.println("calling with ${args}");
        return fn(...args);
    };
}

@logCalls
func greet(string name): string {
    return "hi, " + name;
}

io.println(greet("Ada"));
```

```text
calling with ["Ada"]
hi, Ada
```

From here on, `greet` is the wrapper. It prints its line, then calls the
original through `fn`. Taking `any ... args` and passing on `...args` lets one
decorator fit functions with any parameters.

Methods, static methods, nested functions and [enum
methods](06d-enums.md#enum-methods) are decorated in the same way.

**The name must match a function you can call here**, exactly, case included, as
in a call: `@Post` beside a function named `post` is metadata. A function
brought in with `from aspects import retry;`, or under an import alias, counts,
so you can keep decorators in a module and share them.

**A dotted name never runs.** With `import aspects;`, `@aspects.retry` leaves
the declaration exactly as written, even though the module has a `retry`
function. Reflection reads it back under the full name `aspects.retry`. Import
the function by name and write `@retry`. `geblang check` reports the mistake as
a `warning[decorator]` when the module exports a function of that name whose
first parameter can take the decorated thing (untyped, `any`, `callable` or
`func`). A function whose first parameter takes something else, such as
`func Get(string path)` used as `@routes.Get("/")`, is treated as a deliberate
label and not reported.

### Decorators with arguments

Arguments in the `@` line come after the decorated target. A decorator does not
have to wrap anything: this one only writes down what it was given, and returns
the target unchanged, which leaves the declaration exactly as written.

<!-- doctest:run -->
```gb
import io;

list<string> registered = [];

func register(any target, string label): any {
    registered.push(label);
    return target;
}

@register("Users")
class Users {
    @register("Users.list")
    func list(): string {
        return "all users";
    }
}

io.println(registered);
```

```text
["Users.list", "Users"]
```

What you may write as an argument is limited: see [Decorator
arguments](#decorator-arguments).

### Several decorators on one declaration

Decorators stack. The one closest to the declaration is applied first, and each
one above wraps the result, so in a call the topmost runs first:

<!-- doctest:run -->
```gb
import io;

func bold(callable fn): callable {
    return func(): string { return "<b>" + fn() + "</b>"; };
}

func shout(callable fn): callable {
    return func(): string { return fn() + "!"; };
}

@bold
@shout
func hello(): string {
    return "hello";
}

io.println(hello());
```

```text
<b>hello!</b>
```

### What callers see

Callers use the original declaration and need not know about the wrapper.
`greet(name: "Ada")` works even though the wrapper `func(any ... args)` has no
parameter called `name`. Arguments that do not match raise a `TypeError` about
the decorated member, not the wrapper: `greet expects ...`, or for a method
`add` of a class `Shop`,
`Shop.add expects string for parameter 'label', got int`.

The wrapper is still what runs, so its own parameter types apply next. The same
goes for overloads. If `over(int x)` and `over(string s)` are both decorated
with a wrapper declared `func(int x): int`, then `obj.over("z")` selects the
string overload and the wrapper raises
`TypeError: <closure> expects int for parameter 'x', got string`.

Direct calls, method values, `reflect.method`, static methods and imported
functions all behave this way.

**Overriding.** A decorated method overrides by its declared parameter types,
not the wrapper's. An override of `m()` with a `func(any ...args)` wrapper
replaces the parent's `m()`, and a call on the subclass runs the wrapper.

### What a wrapper can be

The wrapper may be a closure, a named nested function, a top-level function, a
static method or a bound method value. It must accept the arguments of the
function it replaces, or you get
`decorator @name returned incompatible wrapper for f`. A set of overloaded
nested functions, or an object with `__invoke`, is not accepted
(`decorator @name must return function`).

**`this` in decorated methods.** The original body sees the instance that the
method was called on. If the wrapper is itself a bound method, the wrapper keeps
its own receiver as `this`. Both hold when the wrapper is async or a generator,
and when it calls the original from an async function or generator it starts.

An original that a decorator keeps and calls later, outside its own decorated
call (for example during a call to a different decorated method), has no
instance to run on, and throws. It never borrows the instance of whichever
decorated call happens to be running.

### Decorators on async functions

A decorated `async` function or method is still async. Calling it returns one
`Task`, whether you call it directly, as a method value, through
`reflect.method` or from another module, and the whole wrapper runs inside that
task. So the wrapper gets a plain value from the original, not a task:

<!-- doctest:run -->
```gb
import io;

func plusOne(any next): any {
    return func(int x): any { return next(x) + 1; };
}

func fixed(any next): any {
    return func(int x): any { return 5; };
}

@plusOne
async func fetch(int x): int {
    return x * 10;
}

@fixed
async func lookup(int x): int {
    return x;
}

io.println(typeof(fetch(4)));
io.println(await fetch(4));
io.println(await lookup(1));
```

```text
Task
41
5
```

- `next(x)` runs the original to the end and gives its value. Writing
  `await next(x)` is harmless and gives the same value.
- The task's result is whatever the wrapper returns, even if it never calls
  `next`. If the wrapper returns a task, the result is that task's value.
- A wrapper that is a generator gives a task whose result is the generator.
- The wrapper may be async too, whatever its shape and whichever module it is
  from. It runs inside the same task, so you never get a task inside a task:

<!-- doctest:run -->
```gb
import io;

func plusOne(any next): any {
    return async func(int x): int { return await next(x) + 1; };
}

class Jobs {
    int base = 10;

    @plusOne
    async func run(int x): int {
        return x + this.base;
    }
}

io.println(await Jobs().run(1));
```

```text
12
```

## Decorating classes

A class decorator receives the finished class. It can return the class unchanged
after noting it somewhere, or return a function that becomes the new way to
construct it:

<!-- doctest:run -->
```gb
import io;
import reflect;

dict<string, any> services = {};

func service(any cls): any {
    services[reflect.className(cls)] = cls;
    return cls;
}

@service
class Auth {}

func audited(any cls): any {
    return func(any ... args): any {
        io.println("constructing ${reflect.className(cls)}");
        return cls(...args);
    };
}

@audited
class Order {
    string id;

    func Order(string id) {
        this.id = id;
    }
}

io.println(services.keys());
io.println(Order("A-1").id);
```

```text
["Auth"]
constructing Order
A-1
```

Inside the replacement, `cls(...)` constructs the original class without running
the decorators again, so there is no endless loop.

**Returning a different class.** The replacement may return an instance of
another class. This lets one declared type stand for an implementation chosen
elsewhere, by configuration or for a test, or an ORM proxy:

<!-- doctest:run -->
```gb
import io;

class JsonRepository {
    string path;

    func JsonRepository(string path) {
        this.path = path;
    }

    func find(string id): string {
        return "user " + id;
    }
}

func storage(any cls): any {
    return func(string path): any { return JsonRepository(path); };
}

@storage
class UserRepository {
    func UserRepository(string path) {}
}

let users = UserRepository("users.json");
io.println(users instanceof UserRepository);
io.println(users instanceof JsonRepository);
io.println(users.find("ada"));
```

```text
true
true
user ada
```

The object has the methods and fields of `JsonRepository`, and `instanceof`
accepts it as either class.

## Decorating constructors

A decorator on a constructor wraps the constructor's body, not the whole
construction:

<!-- doctest:run -->
```gb
import io;

func traced(callable ctor): callable {
    return func(any ... args): any {
        io.println("constructing with ${args}");
        return ctor(...args);
    };
}

class Base {
    func Base() {
        io.println("Base()");
    }
}

class Point extends Base {
    int x;
    int y;

    @traced
    func Point(int x, int y = 0) {
        this.x = x;
        this.y = y;
    }
}

Point p = Point(y: 2, x: 1);
io.println("${p.x} ${p.y}");
```

```text
Base()
constructing with [1, 2]
1 2
```

- The wrapper receives the arguments in parameter order, with named arguments
  placed and defaults filled in. Calling the original runs the body on the new
  instance.
- The wrapper's return value is ignored, and construction always gives the
  instance. A wrapper that never calls the original leaves the fields at their
  defaults.
- The automatic [parent
  constructor](06a-inheritance-interfaces.md#calling-the-parents-constructor),
  for a constructor that does not call `parent(...)` itself, runs before the
  wrapper.
- The wrapper also runs when the constructor is reached through `parent(...)`,
  from a subclass that inherits it, through a class value or from another
  module.
- `@immutable`, set-once fields and error classes take effect after the wrapper
  returns.
- Choosing an overload, finding an automatic or inherited constructor, and
  `parseAs` all use the constructor's declared parameters, not the wrapper's. A
  decorated `func Base(int b)` still needs an argument, so it is passed over
  when an ancestor constructor is called without arguments.

Destructors can be decorated too: see [Decorated
destructors](06c-special-methods.md#decorated-destructors).

<a id="field-level-decorators"></a>

## Decorating fields

A decorator on a field runs on every value written to it, and what it returns is
what gets stored. That suits trimming, checking, formatting and keeping an
audit:

<!-- doctest:run -->
```gb
import io;

func upper(string v): string {
    return v.upper();
}

func minLen(int min, string v): string {
    if (v.length() < min) {
        throw RuntimeError("too short");
    }
    return v;
}

class User {
    @minLen(2)
    @upper
    string name;

    func User(string name) {
        this.name = name;
    }
}

let u = User("ada");
io.println(u.name);
try {
    u.name = "x";
} catch (RuntimeError e) {
    io.println(e.message);
}
```

```text
ADA
too short
```

The value being written is the **last** parameter, and arguments from the `@`
line come before it: `@minLen(2)` passes `2` to `min`. The decorator closest to
the field runs first, and each one passes its result to the next above.

- **The constructor's writes count**, and so does a default value, literal or
  computed. `@upper string code = "eu";` starts as `"EU"`. Defaults run for each
  new instance, in the order of the class's members, a parent's first.
- **A field with no default** holds `null`, and the decorator does not run until
  the first write.
- **An assignment used as a value** gives what was stored:
  `let s = (u.name = "bob");` gives `"BOB"`. The same holds for compound
  assignment (`u.count += 1`) and prefix `++` and `--`. Postfix `++` and `--`
  give the value stored before the change.
- **Errors come out of the assignment** with their own type, just as if you had
  called the decorator: the ones it throws, a `TypeError` for a wrong parameter
  type, or `labelled missing argument label` for a missing argument. A missing
  argument is reported before the type of one that was passed.

**Static fields** work in the same way, including the value of an assignment:

<!-- doctest:run -->
```gb
import io;

func clamp(int v): int {
    return v > 10 ? 10 : v;
}

class Config {
    @clamp static int level = 50;
}

io.println(Config.level);
Config.level = 3;
Config.level += 20;
io.println(Config.level);
```

```text
10
10
```

The decorator runs on the starting value, in member order with the class's other
static values and member decorators, and on every later write: plain and
compound assignment, from static or instance methods, through a subclass
(`Child.level = 2`), through a class held in an `any` value, and from other
modules. Its name is looked up in the module that declares the field. A static
with no starting value stays `null` until its first write.

**A name that is not a function** is metadata on a field, as elsewhere. The name
is looked up exactly, case included, where the class is declared, so one name
can be a function in one place and a label in another.

## When decorators run

Decorators run when the program reaches the declaration, in order with the other
top-level code. They see variables set above it. One declared below is not there
yet (`"name" is not declared`). A module that runs on import follows the same
order.

A function can be called before its declaration. Until the program reaches that
line, you get the undecorated function:

<!-- doctest:run -->
```gb
import io;

string prefix = "/api";
list<string> routes = [];

func route(any target, string path): any {
    routes.push(prefix + path);
    return target;
}

func shout(any target): any {
    return func(): string { return target() + "!"; };
}

io.println(hello());

@route("/hello")
@shout
func hello(): string {
    return "hello";
}

io.println(hello());
io.println(routes);
```

```text
hello
hello!
["/api/hello"]
```

A function value taken before the declaration stays undecorated.

**Classes** exist only once the program reaches them. Static values and member
decorators then run together, in the order written, and class decorators run
last, on the finished class with its statics. The class name works only after
that, so a class decorator that uses the class by name raises
`"Name" is not declared`; use the class value it receives. Decorators on
instance fields do not run here. They run when an instance sets the field's
default, and at each write.

**Enums** also exist only once reached. Their method decorators run in the order
written, before the enum's name works, so a method decorator that uses the enum
by name raises `"Name" is not declared`.

**Each decorator runs once** for each declaration. Calls from other modules,
async tasks and concurrent request handlers reuse the result and never run a
module's decorators again.

<a id="annotation-only-metadata-decorators"></a>
<a id="decorators-2"></a>

## Decorators as metadata

A decorator whose name is not a function in scope is never executed. Its name
and arguments are recorded on the declaration, and code can read them with
`reflect`:

<!-- doctest:run -->
```gb
import io;
import reflect;

@Get("/users/{id}")
@Summary("Fetch one user")
func getUser(string id): string {
    return id;
}

for (d in reflect.decorators(getUser)) {
    io.println("${d["name"]} ${d["args"]}");
}
```

```text
Get ["/users/{id}"]
Summary ["Fetch one user"]
```

Nothing named `Get` or `Summary` exists, and nothing needs to. A web framework
can scan for `@Get` and register the function as a handler, so routing needs no
special syntax in the language. A decorator that does run is recorded too, so
one decorator can serve both purposes.

A dotted name such as `@Assert.email` or `@Foo.bar.baz` is one name with dots in
it, matched as a whole. Use dots to group related labels under a common prefix.

### Metadata on fields

Validation rules, serialisation filters and OpenAPI hints are usually labels on
fields:

<!-- doctest:run -->
```gb
import io;
import reflect;

class CreateUser {
    @Assert.email
    string email;

    @Assert.minLength(2)
    @Assert.maxLength(64)
    string name;
}

for (field in reflect.fields(CreateUser)) {
    for (d in field["decorators"]) {
        io.println("${field["name"]}: ${d["name"]} ${d["args"]}");
    }
}
```

```text
email: Assert.email []
name: Assert.minLength [2]
name: Assert.maxLength [64]
```

<a id="parameter-level-decorators"></a>

### Metadata on parameters

Decorators on parameters are always metadata. They never run, never change the
value, and never alter the call, even when the name is a function. Any parameter
list can have them: functions, methods, constructors and `func` literals. Arrow functions cannot.

<!-- doctest:run -->
```gb
import io;
import reflect;

func show(@PathParam("id") string id, @QueryParam("limit") int limit = 10): string {
    return id;
}

for (p in reflect.parameters(show)) {
    for (d in p["decorators"]) {
        io.println("${p["name"]}: ${d["name"]} ${d["args"]}");
    }
}
```

```text
id: PathParam ["id"]
limit: QueryParam ["limit"]
```

<a id="reading-decorator-metadata"></a>

### Reading metadata

| Call | Returns |
|---|---|
| `reflect.decorators(target)` | A list with one dict for each decorator. |
| `reflect.hasDecorator(target, name)` | `true` when at least one decorator has that name. |
| `reflect.decorator(target, name)` | The dict of the first decorator with that name, or `null`. |
| `reflect.fields(class)` | A list of field dicts. |
| `reflect.parameters(target)` | A list of parameter dicts. |

The target is a class, a function, a method or static method, or an instance,
which stands for its class. A field or parameter dict has a `decorators` key
only when it has at least one, so test for the key when some may have none:
`if ((p as dict<string, any>).contains("decorators"))`.

A decorator dict has the keys `name`, `args`, `namedArgs`, `target` (`"class"`,
`"function"`, `"field"`, `"parameter"` and so on), `position`, `overload`,
`line` and `column`.

Names match exactly, case included. `@Assert.email` has the name
`"Assert.email"`, not `"Assert"` with something under it, and
`reflect.hasDecorator(target, "get")` is `false` for `@Get`. See
[Reflection](17b-class-reflection.md#decorators-and-metadata) for more.

## Decorator arguments

An argument must be something fixed that can be written down before the program
runs:

- a literal: string, int, float, decimal, bool, `null`, or a negative number
  such as `-1`;
- a list, dict or set literal made of those;
- a type or a function, as described below.

`@Assert.range(1, 100)` and `@Groups("read", "write", "admin")` are fine, and
are recorded with `args` of `[1, 100]` and `["read", "write", "admin"]`.

Anything else is a compile-time error: a call (`@scaled(boom())`), an index
(`@scaled(xs[3])`), arithmetic, an interpolated string or a spread. The error
points at the argument and comes before any code runs, from `geblang check` as
well. It applies wherever a decorator can go: class, method, static method,
field, static field, parameter, destructor and function.

### Type and function arguments

An argument can also be:

- a class, interface or enum, written bare (`User`), with its module
  (`models.User`) or brought in with `from ... import`;
- a function literal or arrow function (`(int n) => n * 2`).

Reflection gives you the type or a callable, also inside list and dict
arguments:

<!-- doctest:run -->
```gb
import io;
import reflect;

class User {}

@Route(schema: User, retry: (int attempt) => attempt * 1000)
func show(string id): void {}

let route = reflect.decorators(show)[0];
io.println(route["namedArgs"]["schema"]);
io.println((route["namedArgs"]["retry"] as callable)(3));
```

```text
<class User>
3000
```

A decorator that runs receives the type or callable as an ordinary argument.

- **Scope.** The arguments can use the classes, functions and imports of the
  module that declares the decorated item, but not local variables. A name that
  is also a type parameter of the item means the class, interface or enum.
- **Names.** A name must be a class, interface or enum. Any other is an error
  when the decorator is read
  (`argument LIMIT must be a literal, a type, or a function`).
- **Where.** They are allowed on declarations at the top level of a module and
  their members: classes with their methods, fields and parameters, interface
  parameters, and top-level functions. On a function inside another function
  they are a compile-time error.
- **Sets.** A set literal cannot hold them.
- **Errors.** Invalid ones raise an error when the metadata is read, including
  through field, parameter, constructor and interface reflection.
- **Native builds.** `--native` does not support them yet. Use the bundled VM
  build.
