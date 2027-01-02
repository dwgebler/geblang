package native

import (
	"fmt"
	"slices"
	"strings"

	"geblang/internal/runtime"
)

// ConstructorData turns parsed data into the arguments of a class's constructor.
type ConstructorData struct {
	ClassName   string
	Fields      []ClassFieldInfo
	Resolve     TypeResolver
	Deserialize ClassDeserializerFunc
	Budget      *runtime.ExponentBudget
	byType      map[string]runtime.Value
}

// Direct is Argument for a parameter whose type leaves no choice; it reports false for any other.
func (c *ConstructorData) Direct(name, typ string, val runtime.Value) (runtime.Value, bool, error) {
	field, named := c.field(name)
	same := named && field.Type == typ
	if named && typeNeedsHydration(field.Type) {
		if !same {
			return nil, false, nil
		}
		built, _, err := c.build(field, val)
		if err != nil {
			return nil, true, err
		}
		val = built
	} else if !same && typeNeedsHydration(typ) {
		return nil, false, nil
	}
	converted, err := ConvertParsedNumbers(val, typ, c.Budget)
	return converted, true, err
}

// Argument builds val by the type of the field named like the parameter, or by the parameter's own type when accepts refuses that.
func (c *ConstructorData) Argument(param ClassFieldInfo, val runtime.Value, accepts func(runtime.Value) bool) (runtime.Value, error) {
	if value, done, err := c.Direct(param.Name, param.Type, val); done {
		return value, err
	}
	byField, err := c.buildField(param, val, accepts)
	if err != nil {
		return nil, err
	}
	return c.choose(param, val, byField, accepts)
}

// VariadicArguments spreads a variadic parameter's list into positional arguments; param has the type of one element.
func (c *ConstructorData) VariadicArguments(param ClassFieldInfo, val runtime.Value, accepts func(runtime.Value) bool) ([]runtime.Value, error) {
	list, ok := val.(*runtime.List)
	if !ok {
		return nil, fmt.Errorf("deserialize %s: variadic field %q expects a list, got %s", c.ClassName, param.Name, val.TypeName())
	}
	built, err := c.buildField(ClassFieldInfo{Name: param.Name, Type: "list<" + param.Type + ">"}, val, func(all runtime.Value) bool {
		return !slices.ContainsFunc(all.(*runtime.List).Elements, func(element runtime.Value) bool { return !accepts(element) })
	})
	if err != nil {
		return nil, err
	}
	byField, ok := built.(*runtime.List)
	if !ok || len(byField.Elements) != len(list.Elements) {
		byField = list
	}
	out := make([]runtime.Value, len(list.Elements))
	for i, element := range list.Elements {
		converted, err := c.choose(param, element, byField.Elements[i], accepts)
		if err != nil {
			return nil, err
		}
		out[i] = converted
	}
	if c.byType[param.Name] != nil {
		c.byType[param.Name] = &runtime.List{Elements: out}
	}
	return out, nil
}

// Constructed notes what the constructor was given, so that the check for missing fields can reach it.
func (c *ConstructorData) Constructed(result runtime.Value, err error) (runtime.Value, error) {
	if instance, ok := result.(*runtime.Instance); ok && err == nil && len(c.byType) > 0 && c.Budget != nil {
		if c.Budget.Arguments == nil {
			c.Budget.Arguments = map[*runtime.Instance]map[string]runtime.Value{}
		}
		c.Budget.Arguments[instance] = c.byType
	}
	return result, err
}

// buildField builds val by the type of the field named like param, whose refusal stands if param could hold such a value.
func (c *ConstructorData) buildField(param ClassFieldInfo, val runtime.Value, accepts func(runtime.Value) bool) (runtime.Value, error) {
	field, named := c.field(param.Name)
	if !named || !typeNeedsHydration(field.Type) {
		return val, nil
	}
	built, chose, err := c.build(field, val)
	if chose { // a parameter that takes the data of a union field has always been given it
		raw, rawErr := ConvertParsedNumbers(val, param.Type, c.Budget)
		if err != nil || rawErr != nil || accepts(raw) {
			return val, nil
		}
	}
	if err == nil {
		return built, nil
	}
	if !mayShareValues(param.Type, field.Type) {
		return val, nil
	}
	return nil, err
}

// mayShareValues reports whether one value could be of both types, going by their outermost names; a class may implement another.
func mayShareValues(param, field string) bool {
	if typeNeedsHydration(param) {
		return true
	}
	outer := func(t string) string {
		name, _ := SplitGenericTypeName(stripOptionalType(t))
		if strings.HasSuffix(name, "[]") {
			return "list"
		}
		return name
	}
	for _, p := range unionMembers(param) {
		for _, f := range unionMembers(field) {
			if name := outer(p); name == "" || name == "any" || name == outer(f) {
				return true
			}
		}
	}
	return false
}

// Rest checks the data of the fields that no parameter takes.
func (c *ConstructorData) Rest(data runtime.Dict, isParameter func(name string) bool) error {
	for _, field := range c.Fields {
		if isParameter(field.Name) || !typeNeedsHydration(field.Type) {
			continue
		}
		if entry, ok := LookupDictEntry(data, runtime.String{Value: field.Name}); ok {
			if _, chose, err := c.build(field, entry.Value); err != nil && !chose {
				return err
			}
		}
	}
	return nil
}

func (c *ConstructorData) choose(param ClassFieldInfo, val, byField runtime.Value, accepts func(runtime.Value) bool) (runtime.Value, error) {
	first, err := ConvertParsedNumbers(byField, param.Type, c.Budget)
	if err != nil || accepts(first) {
		return first, err
	}
	second, builds := val, typeNeedsHydration(param.Type)
	if builds {
		if second, _, err = c.build(param, val); err != nil {
			return nil, err
		}
	}
	if second, err = ConvertParsedNumbers(second, param.Type, c.Budget); err != nil {
		return nil, err
	}
	if !accepts(second) {
		return first, nil
	}
	if builds {
		if c.byType == nil {
			c.byType = map[string]runtime.Value{}
		}
		c.byType[param.Name] = second
	}
	return second, nil
}

func (c *ConstructorData) field(name string) (ClassFieldInfo, bool) {
	for _, field := range c.Fields {
		if field.Name == name {
			return field, true
		}
	}
	return ClassFieldInfo{}, false
}

func (c *ConstructorData) build(as ClassFieldInfo, val runtime.Value) (built runtime.Value, chose bool, err error) {
	h := typedHydrator{className: c.ClassName, field: as.Name, declaring: as.Declaring, resolve: c.Resolve, deserialize: c.Deserialize, budget: c.Budget}
	built, err = h.value(as.Type, val)
	return built, h.chose, err
}
