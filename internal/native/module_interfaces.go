package native

import (
	"geblang/internal/ast"
	"geblang/internal/runtime"
)

type interfaceMethod struct {
	name       string
	parameters []string
}

func nativeInterface(module, name string, methods ...interfaceMethod) *runtime.Interface {
	iface := &runtime.Interface{Module: module, Name: name}
	for _, method := range methods {
		sig := &ast.FunctionSignature{Name: &ast.Identifier{Value: method.name}}
		for _, param := range method.parameters {
			sig.Parameters = append(sig.Parameters, ast.Parameter{Name: &ast.Identifier{Value: param}})
		}
		iface.Methods = append(iface.Methods, sig)
	}
	return iface
}

var (
	jsonStreamInterface = nativeInterface("json", "JsonStreamInterface",
		interfaceMethod{"onStartObject", nil},
		interfaceMethod{"onEndObject", nil},
		interfaceMethod{"onStartArray", nil},
		interfaceMethod{"onEndArray", nil},
		interfaceMethod{"onKey", []string{"key"}},
		interfaceMethod{"onValue", []string{"value"}},
		interfaceMethod{"onError", []string{"error"}},
	)
	xmlStreamInterface = nativeInterface("xml", "XmlStreamInterface",
		interfaceMethod{"onStartElement", []string{"name", "attributes"}},
		interfaceMethod{"onEndElement", []string{"name"}},
		interfaceMethod{"onText", []string{"text"}},
		interfaceMethod{"onComment", []string{"text"}},
		interfaceMethod{"onError", []string{"error"}},
	)
	yamlStreamInterface = nativeInterface("yaml", "YamlStreamInterface",
		interfaceMethod{"onStartMap", nil},
		interfaceMethod{"onEndMap", nil},
		interfaceMethod{"onStartList", nil},
		interfaceMethod{"onEndList", nil},
		interfaceMethod{"onKey", []string{"key"}},
		interfaceMethod{"onValue", []string{"value"}},
		interfaceMethod{"onError", []string{"error"}},
	)
	csvStreamInterface = nativeInterface("csv", "CsvStreamInterface",
		interfaceMethod{"onHeader", []string{"columns"}},
		interfaceMethod{"onRow", []string{"row"}},
		interfaceMethod{"onError", []string{"error"}},
	)
	logInterface = nativeInterface("log", "LogInterface",
		interfaceMethod{"handle", []string{"level", "message", "fields"}},
	)
)

// ModuleInterfaces returns the interfaces a native module exports for user classes to implement.
func ModuleInterfaces(module string) map[string]*runtime.Interface {
	switch module {
	case "json":
		return map[string]*runtime.Interface{"JsonStreamInterface": jsonStreamInterface}
	case "xml":
		return map[string]*runtime.Interface{"XmlStreamInterface": xmlStreamInterface}
	case "yaml":
		return map[string]*runtime.Interface{"YamlStreamInterface": yamlStreamInterface}
	case "csv":
		return map[string]*runtime.Interface{"CsvStreamInterface": csvStreamInterface}
	case "log":
		return map[string]*runtime.Interface{"LogInterface": logInterface}
	}
	return nil
}
