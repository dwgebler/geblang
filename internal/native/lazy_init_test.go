package native

import (
	"os"
	"os/exec"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"golang.org/x/text/language"
)

const lazyChildEnv = "GEBLANG_LAZY_INIT_CHILD"

// The child process starts with every lazy table unbuilt, so its goroutines race on genuine first use.
func TestLazyTablesConcurrentFirstUse(t *testing.T) {
	if os.Getenv(lazyChildEnv) == "1" {
		hammerLazyTables(t)
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestLazyTablesConcurrentFirstUse$", "-test.count=1")
	cmd.Env = append(os.Environ(), lazyChildEnv+"=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("child failed: %v\n%s", err, out)
	}
}

func hammerLazyTables(t *testing.T) {
	modules := CatalogModuleNames()
	var wg sync.WaitGroup
	errs := make(chan string, 64)
	for g := 0; g < 16; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := range modules {
				name := modules[(i+g)%len(modules)]
				mod, ok := StdlibModuleDoc(name)
				if !ok {
					errs <- "missing module " + name
					return
				}
				for fn, doc := range mod.Functions {
					if doc.Name != fn {
						errs <- name + "." + fn + " has name " + doc.Name
						return
					}
				}
			}
			for typ := range PrimitiveTypeNames {
				if len(PrimitiveMethodDocs(typ)) == 0 {
					errs <- "no methods for " + typ
					return
				}
			}
			if fits, ok := NativeArityFits("math", "abs", 1); !ok || !fits {
				errs <- "math.abs arity lookup failed"
				return
			}
			if html := markdownRenderHTML("# Hi", g%2 == 0); !strings.Contains(html, "<h1") {
				errs <- "markdown render: " + html
				return
			}
			if len(localeData(language.MustParse("fr-CA")).MonthsWide) != 12 {
				errs <- "locale fr-CA months missing"
				return
			}
			if QualifyTypeNames("list<Foo>", strings.ToUpper) != "list<FOO>" {
				errs <- "QualifyTypeNames"
				return
			}
			if !decimalText().MatchString("1.5e3") {
				errs <- "decimalText"
				return
			}
			if !stackFramePattern().MatchString("  at main (line 3)") {
				errs <- "stackFramePattern"
				return
			}
		}(g)
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Error(e)
	}
	full := StdlibCatalog()
	if len(full) != len(modules) {
		t.Fatalf("full catalog has %d modules, names list %d", len(full), len(modules))
	}
	for _, name := range modules {
		mod, _ := StdlibModuleDoc(name)
		if !reflect.DeepEqual(mod, full[name]) {
			t.Fatalf("module %s differs between lazy and full lookup", name)
		}
	}
	if !reflect.DeepEqual(CatalogPrimitiveMethods()["string"], PrimitiveMethodDocs("string")) {
		t.Fatal("primitive string docs differ between lazy and full lookup")
	}
}

func TestLazyDocBuildsOnce(t *testing.T) {
	var calls atomic.Int32
	entry := module(func() ModuleDoc {
		calls.Add(1)
		return ModuleDoc{Functions: map[string]FunctionDoc{"f": Fn(nil, "void", "")}}
	})
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if got := entry.get().Functions["f"].Name; got != "f" {
				t.Errorf("name = %q", got)
			}
		}()
	}
	wg.Wait()
	if calls.Load() != 1 {
		t.Fatalf("builder ran %d times", calls.Load())
	}
}
