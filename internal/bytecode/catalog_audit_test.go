package bytecode_test

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"geblang/internal/ast"
	"geblang/internal/check"
	"geblang/internal/evaluator"
	"geblang/internal/lexer"
	"geblang/internal/native"
	"geblang/internal/parser"
)

// catalogAuditEntry is the evidence for one catalog entry: a probe run on both runtimes, or a reviewed note citing the code.
type catalogAuditEntry struct {
	// uses lists extra modules the probe imports.
	uses []string
	// decls are top-level declarations, such as classes, the setup needs; identical decls are emitted once.
	decls string
	// setup runs before the probe expressions, inside the probe function.
	setup string
	// probes are expressions whose values must fit the declared result; for a void result they run as statements.
	probes []string
	// reviewed cites the implementation for an entry that cannot run offline.
	reviewed string
	// dynamic explains why a result declared any cannot be narrowed.
	dynamic string
}

var catalogAudit = map[string]catalogAuditEntry{}

func registerCatalogAudit(entries map[string]catalogAuditEntry) {
	for key, entry := range entries {
		if _, dup := catalogAudit[key]; dup {
			panic("duplicate catalog audit entry " + key)
		}
		catalogAudit[key] = entry
	}
}

// catalogAuditKeys maps every catalog entry with a result to its FunctionDoc.
func catalogAuditKeys() map[string]native.FunctionDoc {
	out := map[string]native.FunctionDoc{}
	for module, doc := range native.StdlibCatalog() {
		for name, fn := range doc.Functions {
			out["fn:"+module+"."+name] = fn
		}
		for class, methods := range doc.ClassMethods {
			for name, fn := range methods {
				out["method:"+module+"."+class+"."+name] = fn
			}
		}
	}
	for typ, methods := range native.CatalogPrimitiveMethods() {
		for name, fn := range methods {
			out["prim:"+typ+"."+name] = fn
		}
	}
	for name, fn := range native.GlobalBuiltins {
		out["global:"+name] = fn
	}
	for name, fn := range native.TestBaseMethods {
		out["testbase:"+name] = fn
	}
	return out
}

// sourceDeclaredKeys lists catalog keys whose stdlib source declares a return type, which the LSP source guard compares.
func sourceDeclaredKeys(t *testing.T) map[string]bool {
	t.Helper()
	out := map[string]bool{}
	root := filepath.Join("..", "..", "stdlib")
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() || !strings.HasSuffix(path, ".gb") {
			return nil
		}
		src, readErr := os.ReadFile(path)
		if readErr != nil {
			return nil
		}
		p := parser.New(lexer.New(string(src)))
		prog := p.ParseProgram()
		if len(p.Errors()) > 0 {
			return nil
		}
		module := ""
		for _, raw := range prog.Statements {
			if m, ok := raw.(*ast.ModuleStatement); ok {
				module = strings.Join(m.Path, ".")
				continue
			}
			es, ok := raw.(*ast.ExportStatement)
			if !ok || module == "" {
				continue
			}
			switch s := es.Statement.(type) {
			case *ast.FunctionStatement:
				if s.Name != nil && s.ReturnType != nil {
					out["fn:"+module+"."+s.Name.Value] = true
				}
			case *ast.ClassStatement:
				if s.Name == nil {
					continue
				}
				for _, member := range s.Members {
					if fn, ok := member.(*ast.FunctionStatement); ok && fn.Name != nil && fn.ReturnType != nil {
						out["method:"+module+"."+s.Name.Value+"."+fn.Name.Value] = true
					}
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk stdlib: %v", err)
	}
	return out
}

func TestCatalogAudit_EveryEntry_HasEvidence(t *testing.T) {
	// Arrange
	keys := catalogAuditKeys()
	sourced := sourceDeclaredKeys(t)

	// Act
	var missing, stale, unjustifiedAny, bare []string
	for key, fn := range keys {
		entry, audited := catalogAudit[key]
		if !audited {
			if !sourced[key] {
				missing = append(missing, key)
			}
			continue
		}
		if len(entry.probes) == 0 && entry.reviewed == "" {
			bare = append(bare, key)
		}
		if strings.TrimSpace(fn.Result) == "any" && entry.dynamic == "" {
			unjustifiedAny = append(unjustifiedAny, key)
		}
	}
	for key := range catalogAudit {
		if _, ok := keys[key]; !ok {
			stale = append(stale, key)
		}
	}
	sort.Strings(missing)
	sort.Strings(stale)
	sort.Strings(unjustifiedAny)
	sort.Strings(bare)

	// Assert
	if len(missing) > 0 {
		t.Errorf("catalog entries without audit evidence (%d):\n%s", len(missing), strings.Join(missing, "\n"))
	}
	if len(stale) > 0 {
		t.Errorf("audit entries for keys no longer catalogued:\n%s", strings.Join(stale, "\n"))
	}
	if len(bare) > 0 {
		t.Errorf("audit entries with neither probes nor a review note:\n%s", strings.Join(bare, "\n"))
	}
	if len(unjustifiedAny) > 0 {
		t.Errorf("results declared any without a dynamic reason (%d):\n%s", len(unjustifiedAny), strings.Join(unjustifiedAny, "\n"))
	}
}

// catalogAuditModule returns the module a key's probe imports, or "" for primitives, globals and test.Test.
func catalogAuditModule(key string) string {
	kind, rest, _ := strings.Cut(key, ":")
	switch kind {
	case "fn":
		return rest[:strings.LastIndexByte(rest, '.')]
	case "method":
		withoutMethod := rest[:strings.LastIndexByte(rest, '.')]
		return withoutMethod[:strings.LastIndexByte(withoutMethod, '.')]
	}
	return ""
}

const catalogAuditPrelude = `func zzdescribe(any v, int depth): string {
    string t = "${typeof(v)}";
    if (v instanceof Error) {
        return t + " <: Error";
    }
    if (depth <= 0) {
        return t;
    }
    if (t == "list" || t == "set") {
        dict<string, bool> seen = {};
        for (any e in v) {
            seen[zzdescribe(e, depth - 1)] = true;
        }
        return t + "<" + seen.keys().sorted().join("|") + ">";
    }
    if (t == "dict") {
        dict<string, bool> ks = {};
        dict<string, bool> vs = {};
        for (any k in v.keys()) {
            ks["${typeof(k)}"] = true;
            vs[zzdescribe(v[k], depth - 1)] = true;
        }
        return t + "<" + ks.keys().sorted().join("|") + ", " + vs.keys().sorted().join("|") + ">";
    }
    return t;
}

func zzreport(string label, func body): void {
    try {
        io.println(label + "=" + zzdescribe(body(), 1));
    } catch (Error e) {
        io.println(label + "=!${typeof(e)}: ${e.message}");
    }
}
`

// catalogAuditProgram builds one probe program for the given keys, which share an import set.
func catalogAuditProgram(keys []string, docs map[string]native.FunctionDoc) string {
	imports := map[string]bool{"io": true}
	for _, key := range keys {
		if module := catalogAuditModule(key); module != "" {
			imports[module] = true
		}
		for _, use := range catalogAudit[key].uses {
			imports[use] = true
		}
	}
	names := make([]string, 0, len(imports))
	for name := range imports {
		names = append(names, name)
	}
	sort.Strings(names)
	var b strings.Builder
	for _, name := range names {
		fmt.Fprintf(&b, "import %s;\n", name)
	}
	b.WriteString(catalogAuditPrelude)
	declared := map[string]bool{}
	for _, key := range keys {
		if decls := catalogAudit[key].decls; decls != "" && !declared[decls] {
			declared[decls] = true
			b.WriteString(decls + "\n")
		}
	}
	n := 0
	for _, key := range keys {
		entry := catalogAudit[key]
		void := strings.TrimSpace(docs[key].Result) == "void"
		for i, probe := range entry.probes {
			label := fmt.Sprintf("%s#%d", key, i)
			if void {
				fmt.Fprintf(&b, "func zzprobe%d(): any {\n%s\n    %s;\n    return null;\n}\n", n, entry.setup, probe)
			} else {
				fmt.Fprintf(&b, "func zzprobe%d(): any {\n%s\n    return %s;\n}\n", n, entry.setup, probe)
			}
			fmt.Fprintf(&b, "zzreport(%q, zzprobe%d);\n", label, n)
			n++
		}
	}
	return b.String()
}

func TestParityCatalogAudit_ProbedEntries_MatchDeclaredResults(t *testing.T) {
	docs := catalogAuditKeys()
	groups := map[string][]string{}
	for key, entry := range catalogAudit {
		if len(entry.probes) > 0 {
			group := catalogAuditModule(key)
			if group == "" {
				group, _, _ = strings.Cut(key, ":")
			}
			groups[group] = append(groups[group], key)
		}
	}
	names := make([]string, 0, len(groups))
	for name := range groups {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, group := range names {
		keys := groups[group]
		sort.Strings(keys)
		t.Run(group, func(t *testing.T) {
			// Arrange
			source := catalogAuditProgram(keys, docs)
			file := filepath.Join(t.TempDir(), "probe.gb")
			if err := os.WriteFile(file, []byte(source), 0o644); err != nil {
				t.Fatal(err)
			}

			// Act
			_, diags := check.Source(file, source, check.Options{Resolver: check.NewDefaultResolver(file), CrossModule: true, NativeSymbols: evaluator.CachedNativeModuleSymbols()})
			ev, vm := parityOutputsStdlib(t, source)

			// Assert
			for _, d := range diags {
				if d.Severity == check.SeverityError {
					t.Errorf("check rejects the probe program at %d:%d: %s\n%s", d.Line, d.Column, d.Message, source)
				}
			}
			if ev != vm {
				t.Fatalf("evaluator/VM divergence:\nevaluator:\n%s\nvm:\n%s", ev, vm)
			}
			for _, line := range strings.Split(strings.TrimSpace(ev), "\n") {
				label, observed, ok := strings.Cut(line, "=")
				if !ok {
					continue
				}
				key, _, _ := strings.Cut(label, "#")
				results := docs[key].SignatureResults()
				if strings.HasPrefix(observed, "!") {
					t.Errorf("%s probe failed: %s", label, observed[1:])
					continue
				}
				allowed := false
				for _, result := range results {
					allowed = allowed || catalogAuditAllows(result, observed)
				}
				if !allowed {
					t.Errorf("%s is catalogued as %q but returned %s", label, strings.Join(results, " | "), observed)
				}
			}
		})
	}
}
