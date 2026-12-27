package runtime

import (
	"sort"
	"strings"
)

// ValuePath holds the lists, dicts, sets and instances on the path being rendered, so a renderer can mark one it meets again.
type ValuePath struct {
	ids []uintptr
	// held indexes ids once the path is long enough that scanning it would make deep values quadratic.
	held map[uintptr]int
}

const valuePathScanLimit = 64

// Enter reports false when v is already on the path or the path is MaxValueDepth long; otherwise v is pushed and the caller must Leave.
func (p *ValuePath) Enter(v Value) bool {
	if len(p.ids) >= MaxValueDepth {
		return false
	}
	id, ok := referenceIdentity(v)
	if !ok {
		id = 0
	} else if p.held != nil {
		if p.held[id] > 0 {
			return false
		}
	} else {
		for _, held := range p.ids {
			if held == id {
				return false
			}
		}
	}
	p.ids = append(p.ids, id)
	if p.held == nil && len(p.ids) > valuePathScanLimit {
		p.held = make(map[uintptr]int, len(p.ids))
		for _, held := range p.ids {
			if held != 0 {
				p.held[held]++
			}
		}
	} else if p.held != nil && id != 0 {
		p.held[id]++
	}
	return true
}

func (p *ValuePath) Leave() {
	id := p.ids[len(p.ids)-1]
	p.ids = p.ids[:len(p.ids)-1]
	if p.held != nil && id != 0 {
		p.held[id]--
	}
}

type inspectWalk struct {
	path ValuePath
}

// element renders v inside a container: strings quoted.
func (w *inspectWalk) element(v Value) string {
	if s, ok := v.(String); ok {
		return jsonQuoteString(s.Value)
	}
	return w.value(v)
}

func (w *inspectWalk) value(v Value) string {
	switch x := v.(type) {
	case *List:
		return w.list(x)
	case Dict:
		return w.dict(x)
	case Set:
		return w.set(x)
	case EnumVariant:
		return w.variant(x)
	}
	return v.Inspect()
}

func (w *inspectWalk) list(x *List) string {
	if !w.path.Enter(x) {
		return "[...]"
	}
	items := x.Items()
	parts := make([]string, 0, len(items))
	for _, el := range items {
		parts = append(parts, w.element(el))
	}
	w.path.Leave()
	return "[" + strings.Join(parts, ", ") + "]"
}

func (w *inspectWalk) dict(x Dict) string {
	if !w.path.Enter(x) {
		return "{...}"
	}
	x = x.Snapshot()
	keys := x.OrderedKeys()
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		entry, _ := x.GetEntry(k)
		parts = append(parts, w.element(entry.Key)+": "+w.element(entry.Value))
	}
	w.path.Leave()
	return "{" + strings.Join(parts, ", ") + "}"
}

func (w *inspectWalk) set(x Set) string {
	if !w.path.Enter(x) {
		return "set{...}"
	}
	parts := make([]string, 0, x.Len())
	for _, entry := range x.All() {
		parts = append(parts, w.element(entry.Value))
	}
	w.path.Leave()
	sort.Strings(parts)
	return "set{" + strings.Join(parts, ", ") + "}"
}

func (w *inspectWalk) variant(v EnumVariant) string {
	if len(v.Fields) == 0 {
		return v.Enum.Name + "." + v.Variant
	}
	parts := make([]string, 0, len(v.Fields))
	for _, f := range v.Fields {
		parts = append(parts, w.value(f))
	}
	return v.Enum.Name + "." + v.Variant + "(" + strings.Join(parts, ", ") + ")"
}
