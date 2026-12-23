package native

import (
	"reflect"
	"slices"
	"testing"
)

func TestAmbientTypes_ListIsFrozen(t *testing.T) {
	want := map[string][]string{
		"http":    {"Request", "Response", "Client", "Builder", "CookieJar", "FetchStream", "Cookie", "Headers"},
		"process": {"Process", "Result"},
		"db":      {"Connection", "Transaction", "Statement", "Rows"},
		"test":    {"Test"},
		"re":      {"Pattern", "RegexSet"},
		"pcre":    {"Pattern"},
		"net":     {"IpSet"},
		"json":    {"JsonStreamInterface"},
		"xml":     {"XmlStreamInterface"},
		"yaml":    {"YamlStreamInterface"},
		"csv":     {"CsvStreamInterface"},
		"log":     {"LogInterface"},
	}

	if !reflect.DeepEqual(ambientTypes, want) {
		t.Fatalf("the types usable without an import changed; add a new native class to importedClassTypes instead\ngot  %v\nwant %v", ambientTypes, want)
	}
}

func TestImportedClassTypes_NeedAnImport(t *testing.T) {
	importedClassTypes["mqtt"] = []string{"Client", "Broker"}
	t.Cleanup(func() { delete(importedClassTypes, "mqtt") })

	if !IsNativeType("mqtt", "Client") || !IsNativeType("mqtt", "Broker") {
		t.Error("a listed class is not a native type")
	}
	if IsAmbientNativeType("Broker") {
		t.Error("Broker is usable without an import")
	}
	if target, ok := AmbientTypeTarget("Client"); !ok || target != "http.Client" {
		t.Errorf("bare Client is %q, %v; want http.Client", target, ok)
	}
}

func TestImportedClassTypes_AreNotAlsoAmbient(t *testing.T) {
	for module, names := range importedClassTypes {
		for _, name := range names {
			if slices.Contains(ambientTypes[module], name) {
				t.Errorf("%s.%s is in both lists", module, name)
			}
		}
	}
}
