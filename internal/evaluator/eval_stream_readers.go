package evaluator

import (
	"encoding/csv"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"geblang/internal/ast"
	"geblang/internal/native"
	"geblang/internal/runtime"
	"io"
	"strings"

	yamllib "gopkg.in/yaml.v3"
)

func (e *Evaluator) jsonStream(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 2 {
		return nil, fmt.Errorf("%s expects source and handler", call.Callee.String())
	}
	handler, ok := args[1].(*runtime.Instance)
	if !ok {
		return nil, fmt.Errorf("%s handler must be an object implementing JsonStreamInterface", call.Callee.String())
	}
	readerValue, err := e.jsonReader(call, []runtime.Value{args[0]})
	if err != nil {
		return nil, err
	}
	reader, ok := readerValue.(runtime.NativeObject)
	if !ok {
		return nil, fmt.Errorf("internal error: json reader returned unexpected type")
	}
	defer e.closeJSONReader(reader.ID)
	count := int64(0)
	for {
		stream, err := e.lookupJSONReader(reader.ID)
		if err != nil {
			return nil, err
		}
		ok, err := e.jsonReaderHasNext(stream)
		if err != nil {
			return nil, err
		}
		if !ok {
			break
		}
		event := stream.pending
		stream.pending = nil
		count++
		stop, err := dispatchJSONStreamEvent(e.callerOf(call), handler, event)
		if err != nil {
			return nil, err
		}
		if stop {
			break
		}
	}
	return runtime.NewInt64(count), nil
}

func (e *Evaluator) csvStream(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 2 {
		return nil, fmt.Errorf("%s expects source and handler", call.Callee.String())
	}
	handler, ok := args[1].(*runtime.Instance)
	if !ok {
		return nil, fmt.Errorf("%s handler must be an object implementing CsvStreamInterface", call.Callee.String())
	}
	readerValue, err := e.csvReader(call, []runtime.Value{args[0]})
	if err != nil {
		return nil, err
	}
	reader, ok := readerValue.(runtime.NativeObject)
	if !ok {
		return nil, fmt.Errorf("internal error: csv reader returned unexpected type")
	}
	defer e.closeCSVReader(reader.ID)
	count := int64(0)
	for {
		stream, err := e.lookupCSVReader(reader.ID)
		if err != nil {
			return nil, err
		}
		ok, err := e.csvReaderHasNext(stream)
		if err != nil {
			return nil, err
		}
		if !ok {
			break
		}
		event := stream.pending
		stream.pending = nil
		count++
		stop, err := dispatchCSVStreamEvent(e.callerOf(call), handler, event)
		if err != nil {
			return nil, err
		}
		if stop {
			break
		}
	}
	return runtime.NewInt64(count), nil
}

func (e *Evaluator) yamlStream(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 2 && len(args) != 3 {
		return nil, fmt.Errorf("%s expects source, handler and optional options", call.Callee.String())
	}
	handler, ok := args[1].(*runtime.Instance)
	if !ok {
		return nil, fmt.Errorf("%s handler must be an object implementing YamlStreamInterface", call.Callee.String())
	}
	readerArgs := []runtime.Value{args[0]}
	if len(args) == 3 {
		readerArgs = append(readerArgs, args[2])
	}
	readerValue, err := e.yamlReader(call, readerArgs)
	if err != nil {
		return nil, err
	}
	reader, ok := readerValue.(runtime.NativeObject)
	if !ok {
		return nil, fmt.Errorf("internal error: yaml reader returned unexpected type")
	}
	defer e.closeYAMLReader(reader.ID)
	count := int64(0)
	for {
		stream, err := e.lookupYAMLReader(reader.ID)
		if err != nil {
			return nil, err
		}
		ok, err := e.yamlReaderHasNext(stream)
		if err != nil {
			return nil, err
		}
		if !ok {
			break
		}
		event := stream.pending
		stream.pending = nil
		count++
		stop, err := dispatchYAMLStreamEvent(e.callerOf(call), handler, event)
		if err != nil {
			return nil, err
		}
		if stop {
			break
		}
	}
	return runtime.NewInt64(count), nil
}

func (e *Evaluator) yamlReader(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 && len(args) != 2 {
		return nil, fmt.Errorf("%s expects a source and optional options", call.Callee.String())
	}
	allowDup := false
	if len(args) == 2 {
		var err error
		if allowDup, err = native.YAMLParseOptions(args[1], call.Callee.String()); err != nil {
			return nil, err
		}
	}
	source, err := e.streamSourceReader(call, args[0])
	if err != nil {
		return nil, err
	}
	decoder := yamllib.NewDecoder(source.Reader)
	e.yamlMu.Lock()
	defer e.yamlMu.Unlock()
	id := e.newHandleIDFor(e.callOwner(call))
	ensureMap(&e.yamlReaders)[id] = &yamlStreamReader{decoder: decoder, allowDuplicateKeys: allowDup}
	return runtime.NativeObject{Kind: "YamlReader", ID: id}, nil
}

func (e *Evaluator) closeYAMLReader(id int64) {
	e.yamlMu.Lock()
	delete(e.yamlReaders, id)
	e.releaseHandle(id)
	e.yamlMu.Unlock()
}

func (e *Evaluator) yamlReaderMethod(reader runtime.NativeObject, name string, args []runtime.Value) (runtime.Value, error) {
	if reader.Kind != "YamlReader" {
		return nil, fmt.Errorf("%s has no method %s", reader.TypeName(), name)
	}
	if name == "close" {
		if len(args) != 0 {
			return nil, fmt.Errorf("YamlReader.close expects no arguments")
		}
		e.closeYAMLReader(reader.ID)
		return runtime.Null{}, nil
	}
	if len(args) != 0 {
		return nil, fmt.Errorf("YamlReader.%s expects no arguments", name)
	}
	stream, err := e.lookupYAMLReader(reader.ID)
	if err != nil {
		return nil, err
	}
	switch name {
	case "hasNext":
		ok, err := e.yamlReaderHasNext(stream)
		if err != nil {
			return nil, err
		}
		return runtime.Bool{Value: ok}, nil
	case "next":
		ok, err := e.yamlReaderHasNext(stream)
		if err != nil {
			return nil, err
		}
		if !ok {
			return runtime.Null{}, nil
		}
		event := stream.pending
		stream.pending = nil
		return event, nil
	default:
		return nil, fmt.Errorf("YamlReader has no method %s", name)
	}
}

func (e *Evaluator) lookupYAMLReader(id int64) (*yamlStreamReader, error) {
	e.yamlMu.Lock()
	reader, ok := e.yamlReaders[id]
	e.yamlMu.Unlock()
	if !ok {
		return nil, fmt.Errorf("YamlReader is closed")
	}
	return reader, nil
}

func (e *Evaluator) yamlReaderHasNext(reader *yamlStreamReader) (bool, error) {
	if reader.pending != nil {
		return true, nil
	}
	// A failed document marks the reader done with its error event still queued.
	if reader.done && len(reader.queue) == 0 {
		return false, nil
	}
	event := nextYAMLEvent(reader)
	if event == nil {
		reader.done = true
		return false, nil
	}
	reader.pending = event
	return true, nil
}

func nextYAMLEvent(reader *yamlStreamReader) runtime.Value {
	for len(reader.queue) == 0 {
		var node yamllib.Node
		if err := reader.decoder.Decode(&node); err == io.EOF {
			return nil
		} else if err != nil {
			reader.done = true
			return yamlEvent("error", native.ParseErrorValue(yamlParseError(err)))
		}
		enqueueYAMLEvents(reader, &node)
	}
	event := reader.queue[0]
	reader.queue[0] = nil
	reader.queue = reader.queue[1:]
	return event
}

func enqueueYAMLEvents(reader *yamlStreamReader, node *yamllib.Node) {
	enqueueYAMLEventsVisited(reader, node, map[*yamllib.Node]bool{}, &native.YAMLAliasBudget{}, false)
}

func failYAMLStream(reader *yamlStreamReader, message string) {
	parseErr := native.NewParseError(message, "", -1)
	parseErr.Line = native.ParseLineNumberFromMessage(message)
	reader.queue = append(reader.queue, yamlEvent("error", native.ParseErrorValue(parseErr)))
	reader.done = true
}

// visited holds the anchors being expanded on the current path, so reusing an anchor is fine and only a cycle fails.
func enqueueYAMLEventsVisited(reader *yamlStreamReader, node *yamllib.Node, visited map[*yamllib.Node]bool, budget *native.YAMLAliasBudget, inAlias bool) {
	if reader.done {
		return
	}
	if inAlias {
		if err := budget.Spend(); err != nil {
			failYAMLStream(reader, err.Error())
			return
		}
	}
	if node == nil {
		reader.queue = append(reader.queue, yamlEvent("value", runtime.Null{}))
		return
	}
	if node.Kind == yamllib.DocumentNode {
		if len(node.Content) == 0 {
			return
		}
		enqueueYAMLEventsVisited(reader, node.Content[0], visited, budget, inAlias)
		return
	}
	switch node.Kind {
	case yamllib.MappingNode:
		reader.queue = append(reader.queue, yamlEvent("startMap", runtime.Null{}))
		pairs, err := native.YAMLMappingPairs(node, reader.allowDuplicateKeys, budget)
		if err != nil {
			failYAMLStream(reader, err.Error())
			return
		}
		seen := make(map[string]bool, len(pairs))
		for _, pair := range pairs {
			if inAlias {
				if err := budget.SpendText(len(pair.Key)); err != nil {
					failYAMLStream(reader, err.Error())
					return
				}
			}
			key := pair.Key
			if seen[key] && !pair.Merged && !reader.allowDuplicateKeys {
				failYAMLStream(reader, native.YAMLDuplicateKeyError(key, pair.Line).Error())
				return
			}
			seen[key] = true
			reader.queue = append(reader.queue, yamlEvent("key", runtime.String{Value: key}))
			enqueueYAMLEventsVisited(reader, pair.Value, visited, budget, inAlias || pair.Aliased)
			if reader.done {
				return
			}
		}
		reader.queue = append(reader.queue, yamlEvent("endMap", runtime.Null{}))
	case yamllib.SequenceNode:
		reader.queue = append(reader.queue, yamlEvent("startList", runtime.Null{}))
		for _, item := range node.Content {
			enqueueYAMLEventsVisited(reader, item, visited, budget, inAlias)
			if reader.done {
				return
			}
		}
		reader.queue = append(reader.queue, yamlEvent("endList", runtime.Null{}))
	case yamllib.ScalarNode:
		value, err := native.YAMLScalarValue(node, budget, inAlias)
		if err != nil {
			failYAMLStream(reader, err.Error())
			return
		}
		reader.queue = append(reader.queue, yamlEvent("value", value))
	case yamllib.AliasNode:
		if visited[node.Alias] {
			failYAMLStream(reader, "yaml: alias cycle detected")
			return
		}
		visited[node.Alias] = true
		enqueueYAMLEventsVisited(reader, node.Alias, visited, budget, true)
		delete(visited, node.Alias)
	default:
		reader.queue = append(reader.queue, yamlEvent("value", runtime.Null{}))
	}
}

func yamlParseError(err error) native.ParseError {
	parseErr := native.NewParseError(err.Error(), "", -1)
	if yamlErr, ok := err.(*yamllib.TypeError); ok && len(yamlErr.Errors) > 0 {
		parseErr.Message = strings.Join(yamlErr.Errors, "; ")
	}
	return parseErr
}

func yamlEvent(kind string, value runtime.Value) runtime.Value {
	return runtime.DictFromEntries(map[string]runtime.DictEntry{
		native.DictKey(runtime.String{Value: "type"}):  {Key: runtime.String{Value: "type"}, Value: runtime.String{Value: kind}},
		native.DictKey(runtime.String{Value: "value"}): {Key: runtime.String{Value: "value"}, Value: value},
	}, nil)
}

func dispatchYAMLStreamEvent(caller nativeCaller, handler *runtime.Instance, event runtime.Value) (bool, error) {
	eventDict, ok := event.(runtime.Dict)
	if !ok {
		return false, fmt.Errorf("YAML stream event must be dict")
	}
	eventType, ok := dictStringField(eventDict, "type")
	if !ok {
		return false, fmt.Errorf("YAML stream event is missing type")
	}
	value, _ := dictField(eventDict, "value")
	switch eventType {
	case "startMap":
		return false, callStreamHandler(caller, handler, "onStartMap", nil)
	case "endMap":
		return false, callStreamHandler(caller, handler, "onEndMap", nil)
	case "startList":
		return false, callStreamHandler(caller, handler, "onStartList", nil)
	case "endList":
		return false, callStreamHandler(caller, handler, "onEndList", nil)
	case "key":
		return false, callStreamHandler(caller, handler, "onKey", []runtime.Value{value})
	case "value":
		return false, callStreamHandler(caller, handler, "onValue", []runtime.Value{value})
	case "error":
		return true, callStreamHandler(caller, handler, "onError", []runtime.Value{value})
	default:
		return false, fmt.Errorf("unknown YAML stream event %q", eventType)
	}
}

func (e *Evaluator) csvReader(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("%s expects exactly one argument", call.Callee.String())
	}
	source, err := e.streamSourceReader(call, args[0])
	if err != nil {
		return nil, err
	}
	reader := csv.NewReader(source.Reader)
	e.csvMu.Lock()
	defer e.csvMu.Unlock()
	id := e.newHandleIDFor(e.callOwner(call))
	ensureMap(&e.csvReaders)[id] = &csvStreamReader{reader: reader}
	return runtime.NativeObject{Kind: "CsvReader", ID: id}, nil
}

func (e *Evaluator) closeCSVReader(id int64) {
	e.csvMu.Lock()
	delete(e.csvReaders, id)
	e.releaseHandle(id)
	e.csvMu.Unlock()
}

func (e *Evaluator) csvReaderMethod(reader runtime.NativeObject, name string, args []runtime.Value) (runtime.Value, error) {
	if reader.Kind != "CsvReader" {
		return nil, fmt.Errorf("%s has no method %s", reader.TypeName(), name)
	}
	if name == "close" {
		if len(args) != 0 {
			return nil, fmt.Errorf("CsvReader.close expects no arguments")
		}
		e.closeCSVReader(reader.ID)
		return runtime.Null{}, nil
	}
	if len(args) != 0 {
		return nil, fmt.Errorf("CsvReader.%s expects no arguments", name)
	}
	stream, err := e.lookupCSVReader(reader.ID)
	if err != nil {
		return nil, err
	}
	switch name {
	case "hasNext":
		ok, err := e.csvReaderHasNext(stream)
		if err != nil {
			return nil, err
		}
		return runtime.Bool{Value: ok}, nil
	case "next":
		ok, err := e.csvReaderHasNext(stream)
		if err != nil {
			return nil, err
		}
		if !ok {
			return runtime.Null{}, nil
		}
		event := stream.pending
		stream.pending = nil
		return event, nil
	default:
		return nil, fmt.Errorf("CsvReader has no method %s", name)
	}
}

func (e *Evaluator) lookupCSVReader(id int64) (*csvStreamReader, error) {
	e.csvMu.Lock()
	reader, ok := e.csvReaders[id]
	e.csvMu.Unlock()
	if !ok {
		return nil, fmt.Errorf("CsvReader is closed")
	}
	return reader, nil
}

func (e *Evaluator) csvReaderHasNext(reader *csvStreamReader) (bool, error) {
	if reader.pending != nil {
		return true, nil
	}
	if reader.done {
		return false, nil
	}
	event := nextCSVEvent(reader)
	if event == nil {
		reader.done = true
		return false, nil
	}
	reader.pending = event
	return true, nil
}

func nextCSVEvent(reader *csvStreamReader) runtime.Value {
	record, err := reader.reader.Read()
	if err == io.EOF {
		return nil
	}
	if err != nil {
		reader.done = true
		return csvEvent("error", native.ParseErrorValue(csvParseError(err)))
	}
	reader.row++
	if reader.row == 1 {
		return csvEvent("header", stringListValue(record))
	}
	return csvEvent("row", stringListValue(record))
}

func csvParseError(err error) native.ParseError {
	parseErr := native.NewParseError(err.Error(), "", -1)
	if csvErr, ok := err.(*csv.ParseError); ok {
		parseErr.Line = int64(csvErr.Line)
		parseErr.Column = int64(csvErr.Column)
	}
	return parseErr
}

func csvEvent(kind string, value runtime.Value) runtime.Value {
	return runtime.DictFromEntries(map[string]runtime.DictEntry{
		native.DictKey(runtime.String{Value: "type"}):  {Key: runtime.String{Value: "type"}, Value: runtime.String{Value: kind}},
		native.DictKey(runtime.String{Value: "value"}): {Key: runtime.String{Value: "value"}, Value: value},
	}, nil)
}

func stringListValue(values []string) runtime.Value {
	elements := make([]runtime.Value, 0, len(values))
	for _, value := range values {
		elements = append(elements, runtime.String{Value: value})
	}
	return &runtime.List{Elements: elements}
}

func dispatchCSVStreamEvent(caller nativeCaller, handler *runtime.Instance, event runtime.Value) (bool, error) {
	eventDict, ok := event.(runtime.Dict)
	if !ok {
		return false, fmt.Errorf("CSV stream event must be dict")
	}
	eventType, ok := dictStringField(eventDict, "type")
	if !ok {
		return false, fmt.Errorf("CSV stream event is missing type")
	}
	value, _ := dictField(eventDict, "value")
	switch eventType {
	case "header":
		return false, callStreamHandler(caller, handler, "onHeader", []runtime.Value{value})
	case "row":
		return false, callStreamHandler(caller, handler, "onRow", []runtime.Value{value})
	case "error":
		return true, callStreamHandler(caller, handler, "onError", []runtime.Value{value})
	default:
		return false, fmt.Errorf("unknown CSV stream event %q", eventType)
	}
}

func (e *Evaluator) xmlStream(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 2 {
		return nil, fmt.Errorf("%s expects source and handler", call.Callee.String())
	}
	handler, ok := args[1].(*runtime.Instance)
	if !ok {
		return nil, fmt.Errorf("%s handler must be an object implementing XmlStreamInterface", call.Callee.String())
	}
	readerValue, err := e.xmlReader(call, []runtime.Value{args[0]})
	if err != nil {
		return nil, err
	}
	reader, ok := readerValue.(runtime.NativeObject)
	if !ok {
		return nil, fmt.Errorf("internal error: xml reader returned unexpected type")
	}
	defer e.closeXMLReader(reader.ID)
	count := int64(0)
	for {
		stream, err := e.lookupXMLReader(reader.ID)
		if err != nil {
			return nil, err
		}
		ok, err := e.xmlReaderHasNext(stream)
		if err != nil {
			return nil, err
		}
		if !ok {
			break
		}
		event := stream.pending
		stream.pending = nil
		count++
		stop, err := dispatchXMLStreamEvent(e.callerOf(call), handler, event)
		if err != nil {
			return nil, err
		}
		if stop {
			break
		}
	}
	return runtime.NewInt64(count), nil
}

func (e *Evaluator) xmlReader(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("%s expects exactly one argument", call.Callee.String())
	}
	source, err := e.streamSourceReader(call, args[0])
	if err != nil {
		return nil, err
	}
	decoder := xml.NewDecoder(source.Reader)
	e.xmlMu.Lock()
	defer e.xmlMu.Unlock()
	id := e.newHandleIDFor(e.callOwner(call))
	ensureMap(&e.xmlReaders)[id] = &xmlStreamReader{decoder: decoder, source: source.Text}
	return runtime.NativeObject{Kind: "XmlReader", ID: id}, nil
}

func (e *Evaluator) closeXMLReader(id int64) {
	e.xmlMu.Lock()
	delete(e.xmlReaders, id)
	e.releaseHandle(id)
	e.xmlMu.Unlock()
}

func (e *Evaluator) xmlReaderMethod(reader runtime.NativeObject, name string, args []runtime.Value) (runtime.Value, error) {
	if reader.Kind != "XmlReader" {
		return nil, fmt.Errorf("%s has no method %s", reader.TypeName(), name)
	}
	if name == "close" {
		if len(args) != 0 {
			return nil, fmt.Errorf("XmlReader.close expects no arguments")
		}
		e.closeXMLReader(reader.ID)
		return runtime.Null{}, nil
	}
	if len(args) != 0 {
		return nil, fmt.Errorf("XmlReader.%s expects no arguments", name)
	}
	stream, err := e.lookupXMLReader(reader.ID)
	if err != nil {
		return nil, err
	}
	switch name {
	case "hasNext":
		ok, err := e.xmlReaderHasNext(stream)
		if err != nil {
			return nil, err
		}
		return runtime.Bool{Value: ok}, nil
	case "next":
		ok, err := e.xmlReaderHasNext(stream)
		if err != nil {
			return nil, err
		}
		if !ok {
			return runtime.Null{}, nil
		}
		event := stream.pending
		stream.pending = nil
		return event, nil
	default:
		return nil, fmt.Errorf("XmlReader has no method %s", name)
	}
}

func dispatchXMLStreamEvent(caller nativeCaller, handler *runtime.Instance, event runtime.Value) (bool, error) {
	eventDict, ok := event.(runtime.Dict)
	if !ok {
		return false, fmt.Errorf("XML stream event must be dict")
	}
	eventType, ok := dictStringField(eventDict, "type")
	if !ok {
		return false, fmt.Errorf("XML stream event is missing type")
	}
	value, _ := dictField(eventDict, "value")
	switch eventType {
	case "startElement":
		element, ok := value.(runtime.Dict)
		if !ok {
			return false, fmt.Errorf("XML startElement value must be dict")
		}
		name, ok := dictField(element, "name")
		if !ok {
			return false, fmt.Errorf("XML startElement value is missing name")
		}
		attributes, ok := dictField(element, "attributes")
		if !ok {
			return false, fmt.Errorf("XML startElement value is missing attributes")
		}
		return false, callStreamHandler(caller, handler, "onStartElement", []runtime.Value{name, attributes})
	case "endElement":
		return false, callStreamHandler(caller, handler, "onEndElement", []runtime.Value{value})
	case "text":
		return false, callStreamHandler(caller, handler, "onText", []runtime.Value{value})
	case "comment":
		return false, callStreamHandler(caller, handler, "onComment", []runtime.Value{value})
	case "error":
		return true, callStreamHandler(caller, handler, "onError", []runtime.Value{value})
	default:
		return false, fmt.Errorf("unknown XML stream event %q", eventType)
	}
}

func (e *Evaluator) lookupXMLReader(id int64) (*xmlStreamReader, error) {
	e.xmlMu.Lock()
	reader, ok := e.xmlReaders[id]
	e.xmlMu.Unlock()
	if !ok {
		return nil, fmt.Errorf("XmlReader is closed")
	}
	return reader, nil
}

func (e *Evaluator) xmlReaderHasNext(reader *xmlStreamReader) (bool, error) {
	if reader.pending != nil {
		return true, nil
	}
	if reader.done {
		return false, nil
	}
	event := nextXMLEvent(reader)
	if event == nil {
		reader.done = true
		return false, nil
	}
	reader.pending = event
	return true, nil
}

func nextXMLEvent(reader *xmlStreamReader) runtime.Value {
	for {
		tokenValue, err := reader.decoder.Token()
		if err == io.EOF {
			if reader.roots == 1 && reader.depth == 0 {
				return nil
			}
			reader.done = true
			parseErr := native.NewParseError("XML document must contain exactly one root element", reader.source, reader.decoder.InputOffset())
			return xmlEvent("error", native.ParseErrorValue(parseErr))
		}
		if err != nil {
			reader.done = true
			parseErr := native.NewParseError(err.Error(), reader.source, reader.decoder.InputOffset())
			if syntaxErr, ok := err.(*xml.SyntaxError); ok && syntaxErr.Line > 0 {
				parseErr.Line = int64(syntaxErr.Line)
			}
			return xmlEvent("error", native.ParseErrorValue(parseErr))
		}
		switch tok := tokenValue.(type) {
		case xml.StartElement:
			if reader.depth == 0 {
				reader.roots++
				if reader.roots > 1 {
					reader.done = true
					parseErr := native.NewParseError("XML document must contain exactly one root element", reader.source, reader.decoder.InputOffset())
					return xmlEvent("error", native.ParseErrorValue(parseErr))
				}
			}
			reader.depth++
			return xmlEvent("startElement", xmlStartElementValue(tok))
		case xml.EndElement:
			reader.depth--
			if reader.depth < 0 {
				reader.done = true
				parseErr := native.NewParseError(fmt.Sprintf("unexpected XML end element %s", tok.Name.Local), reader.source, reader.decoder.InputOffset())
				return xmlEvent("error", native.ParseErrorValue(parseErr))
			}
			return xmlEvent("endElement", runtime.String{Value: tok.Name.Local})
		case xml.CharData:
			text := string(tok)
			if reader.depth == 0 {
				if strings.TrimSpace(text) == "" {
					continue
				}
				reader.done = true
				parseErr := native.NewParseError("XML document contains non-whitespace text outside the root element", reader.source, reader.decoder.InputOffset())
				return xmlEvent("error", native.ParseErrorValue(parseErr))
			}
			if text == "" {
				continue
			}
			return xmlEvent("text", runtime.String{Value: text})
		case xml.Comment:
			return xmlEvent("comment", runtime.String{Value: string(tok)})
		}
	}
}

func xmlStartElementValue(element xml.StartElement) runtime.Value {
	attrs := map[string]runtime.DictEntry{}
	for _, attr := range element.Attr {
		key := runtime.String{Value: attr.Name.Local}
		attrs[native.DictKey(key)] = runtime.DictEntry{Key: key, Value: runtime.String{Value: attr.Value}}
	}
	return runtime.DictFromEntries(map[string]runtime.DictEntry{
		native.DictKey(runtime.String{Value: "name"}):       {Key: runtime.String{Value: "name"}, Value: runtime.String{Value: element.Name.Local}},
		native.DictKey(runtime.String{Value: "attributes"}): {Key: runtime.String{Value: "attributes"}, Value: runtime.DictFromEntries(attrs, nil)},
	}, nil)
}

func xmlEvent(kind string, value runtime.Value) runtime.Value {
	return runtime.DictFromEntries(map[string]runtime.DictEntry{
		native.DictKey(runtime.String{Value: "type"}):  {Key: runtime.String{Value: "type"}, Value: runtime.String{Value: kind}},
		native.DictKey(runtime.String{Value: "value"}): {Key: runtime.String{Value: "value"}, Value: value},
	}, nil)
}

func (e *Evaluator) jsonReader(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("%s expects exactly one argument", call.Callee.String())
	}
	source, err := e.streamSourceReader(call, args[0])
	if err != nil {
		return nil, err
	}
	decoder := json.NewDecoder(source.Reader)
	decoder.UseNumber()
	e.jsonMu.Lock()
	defer e.jsonMu.Unlock()
	id := e.newHandleIDFor(e.callOwner(call))
	ensureMap(&e.jsonReaders)[id] = &jsonStreamReader{decoder: decoder}
	return runtime.NativeObject{Kind: "JsonReader", ID: id}, nil
}

func (e *Evaluator) closeJSONReader(id int64) {
	e.jsonMu.Lock()
	delete(e.jsonReaders, id)
	e.releaseHandle(id)
	e.jsonMu.Unlock()
}

func (e *Evaluator) jsonReaderMethod(reader runtime.NativeObject, name string, args []runtime.Value) (runtime.Value, error) {
	if reader.Kind != "JsonReader" {
		return nil, fmt.Errorf("%s has no method %s", reader.TypeName(), name)
	}
	if name == "close" {
		if len(args) != 0 {
			return nil, fmt.Errorf("JsonReader.close expects no arguments")
		}
		e.closeJSONReader(reader.ID)
		return runtime.Null{}, nil
	}
	if len(args) != 0 {
		return nil, fmt.Errorf("JsonReader.%s expects no arguments", name)
	}
	stream, err := e.lookupJSONReader(reader.ID)
	if err != nil {
		return nil, err
	}
	switch name {
	case "hasNext":
		ok, err := e.jsonReaderHasNext(stream)
		if err != nil {
			return nil, err
		}
		return runtime.Bool{Value: ok}, nil
	case "next":
		ok, err := e.jsonReaderHasNext(stream)
		if err != nil {
			return nil, err
		}
		if !ok {
			return runtime.Null{}, nil
		}
		event := stream.pending
		stream.pending = nil
		return event, nil
	default:
		return nil, fmt.Errorf("JsonReader has no method %s", name)
	}
}

func dispatchJSONStreamEvent(caller nativeCaller, handler *runtime.Instance, event runtime.Value) (bool, error) {
	eventDict, ok := event.(runtime.Dict)
	if !ok {
		return false, fmt.Errorf("JSON stream event must be dict")
	}
	eventType, ok := dictStringField(eventDict, "type")
	if !ok {
		return false, fmt.Errorf("JSON stream event is missing type")
	}
	value, _ := dictField(eventDict, "value")
	switch eventType {
	case "startObject":
		return false, callStreamHandler(caller, handler, "onStartObject", nil)
	case "endObject":
		return false, callStreamHandler(caller, handler, "onEndObject", nil)
	case "startArray":
		return false, callStreamHandler(caller, handler, "onStartArray", nil)
	case "endArray":
		return false, callStreamHandler(caller, handler, "onEndArray", nil)
	case "key":
		return false, callStreamHandler(caller, handler, "onKey", []runtime.Value{value})
	case "value":
		return false, callStreamHandler(caller, handler, "onValue", []runtime.Value{value})
	case "error":
		return true, callStreamHandler(caller, handler, "onError", []runtime.Value{value})
	default:
		return false, fmt.Errorf("unknown JSON stream event %q", eventType)
	}
}

func callStreamHandler(caller nativeCaller, handler *runtime.Instance, name string, args []runtime.Value) error {
	result, handled, err := caller.invoke(handler, name, args)
	if err == nil && !handled {
		return fmt.Errorf("%s does not implement %s", handler.Class.Name, name)
	}
	_, err = runtime.SettleTasks(result, err)
	return err
}

func (e *Evaluator) lookupJSONReader(id int64) (*jsonStreamReader, error) {
	e.jsonMu.Lock()
	reader, ok := e.jsonReaders[id]
	e.jsonMu.Unlock()
	if !ok {
		return nil, fmt.Errorf("JsonReader is closed")
	}
	return reader, nil
}

func (e *Evaluator) jsonReaderHasNext(reader *jsonStreamReader) (bool, error) {
	if reader.pending != nil {
		return true, nil
	}
	if reader.done {
		return false, nil
	}
	event, err := nextJSONEvent(reader)
	if err != nil {
		return false, err
	}
	if event == nil {
		reader.done = true
		return false, nil
	}
	reader.pending = event
	return true, nil
}

func nextJSONEvent(reader *jsonStreamReader) (runtime.Value, error) {
	tokenValue, err := reader.decoder.Token()
	if err == io.EOF {
		return nil, nil
	}
	if err != nil {
		reader.done = true
		parseErr := native.JSONParseError(err, "")
		return jsonEvent("error", native.ParseErrorValue(parseErr)), nil
	}
	switch tok := tokenValue.(type) {
	case json.Delim:
		switch tok {
		case '{':
			reader.stack = append(reader.stack, jsonContext{kind: 'o', expectKey: true})
			return jsonEvent("startObject", runtime.Null{}), nil
		case '}':
			if len(reader.stack) > 0 {
				reader.stack = reader.stack[:len(reader.stack)-1]
			}
			markJSONValueComplete(reader)
			return jsonEvent("endObject", runtime.Null{}), nil
		case '[':
			reader.stack = append(reader.stack, jsonContext{kind: 'a'})
			return jsonEvent("startArray", runtime.Null{}), nil
		case ']':
			if len(reader.stack) > 0 {
				reader.stack = reader.stack[:len(reader.stack)-1]
			}
			markJSONValueComplete(reader)
			return jsonEvent("endArray", runtime.Null{}), nil
		}
	case string:
		if len(reader.stack) > 0 {
			top := &reader.stack[len(reader.stack)-1]
			if top.kind == 'o' && top.expectKey {
				top.expectKey = false
				return jsonEvent("key", runtime.String{Value: tok}), nil
			}
		}
		markJSONValueComplete(reader)
		return jsonEvent("value", runtime.String{Value: tok}), nil
	default:
		value, err := jsonToValue(tok, &reader.exponents)
		if err != nil {
			reader.done = true
			parseErr := native.NewParseError(err.Error(), "", -1)
			return jsonEvent("error", native.ParseErrorValue(parseErr)), nil
		}
		markJSONValueComplete(reader)
		return jsonEvent("value", value), nil
	}
	return nil, nil
}

func markJSONValueComplete(reader *jsonStreamReader) {
	if len(reader.stack) == 0 {
		return
	}
	top := &reader.stack[len(reader.stack)-1]
	if top.kind == 'o' && !top.expectKey {
		top.expectKey = true
	}
}

func jsonEvent(kind string, value runtime.Value) runtime.Value {
	return runtime.DictFromEntries(map[string]runtime.DictEntry{
		native.DictKey(runtime.String{Value: "type"}):  {Key: runtime.String{Value: "type"}, Value: runtime.String{Value: kind}},
		native.DictKey(runtime.String{Value: "value"}): {Key: runtime.String{Value: "value"}, Value: value},
	}, nil)
}
