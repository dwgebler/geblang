package runtime

// FieldAt names a field of the class Depth levels above another.
type FieldAt struct {
	Depth int
	Name  string
}

// SettleFields works out SkippedFields and SetOnceFields once the class and its ancestors are complete.
func (c *Class) SettleFields() {
	c.SkippedFields, c.SetOnceFields = nil, nil
	if c.Parent == nil {
		c.SetOnceFields = c.ImmutableFields
		return
	}
	declared := map[string]bool{}
	skip := func(depth int, name string) {
		if c.SkippedFields == nil {
			c.SkippedFields = map[FieldAt]bool{}
		}
		c.SkippedFields[FieldAt{Depth: depth, Name: name}] = true
	}
	for current, depth := c, 0; current != nil; current, depth = current.Parent, depth+1 {
		for _, name := range current.ImmutableFields {
			if !declared[name] {
				c.SetOnceFields = append(c.SetOnceFields, name)
			}
		}
		for _, field := range current.Fields {
			if declared[field.Name] || field.FromInterface && current.inheritsField(field.Name) {
				skip(depth, field.Name)
			}
		}
		for _, field := range current.Fields {
			if !field.FromInterface {
				declared[field.Name] = true
			}
		}
	}
}

func (c *Class) inheritsField(name string) bool {
	for current := c.Parent; current != nil; current = current.Parent {
		for _, field := range current.Fields {
			if field.Name == name {
				return true
			}
		}
	}
	return false
}

// SetOnceIn returns those of fields, the set-once fields of the ancestor that isOwner accepts, that no nearer class declares again.
func (v *Instance) SetOnceIn(fields []string, isOwner func(*Class) bool) []string {
	if len(fields) == 0 || v.Class == nil || v.Class.SkippedFields == nil {
		return fields
	}
	depth := 0
	for current := v.Class; current != nil && !isOwner(current); current = current.Parent {
		depth++
	}
	var kept []string
	for _, name := range fields {
		if !v.Class.SkippedFields[FieldAt{Depth: depth, Name: name}] {
			kept = append(kept, name)
		}
	}
	return kept
}

// LockFields locks set-once fields.
func (v *Instance) LockFields(names []string) {
	for _, name := range names {
		v.LockField(name)
	}
}
