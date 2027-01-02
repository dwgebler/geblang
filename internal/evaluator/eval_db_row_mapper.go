package evaluator

import (
	"fmt"

	"geblang/internal/native"
	"geblang/internal/runtime"
)

// dbMappedRows is a Rows view that maps each row it yields onto a class; it shares the cursor of the Rows it came from.
type dbMappedRows struct {
	handle *dbRowsHandle
	mapper *native.RowMapper
}

func isRowMapClass(value runtime.Value) bool {
	switch v := value.(type) {
	case *runtime.Class, runtime.BytecodeClass, runtime.BoundClass:
		return true
	case runtime.DecoratorTarget:
		return v.Target == "class" && v.Class != nil
	}
	return false
}

// dbRowMapper resolves a class's field metadata on the backend that owns the class and binds it to columns.
func (e *Evaluator) dbRowMapper(caller nativeCaller, label string, class runtime.Value, columns []string) (*native.RowMapper, error) {
	target := class
	if bound, ok := class.(runtime.BoundClass); ok {
		target = bound.Class
	}
	if cls, ok := target.(*runtime.Class); ok {
		fields, err := caller.e.rowMapFields(cls)
		if err != nil {
			return nil, err
		}
		return native.NewRowMapper(class, cls.Name, fields, columns)
	}
	if isRowMapClass(class) && e.vmDispatcher != nil {
		// Field metadata is the same for every request, so the program keeps the one cache.
		resolved, name, fields, err := e.vmDispatcher.RowMapFieldsFor(class)
		if err != nil {
			return nil, err
		}
		return native.NewRowMapper(resolved, name, fields, columns)
	}
	return nil, runtime.ClassifiedError{Class: "TypeError", Message: fmt.Sprintf("%s expects a class, got %s", label, class.TypeName())}
}

// mapDBRow builds the mapped object for the caller, whose request or program owns it.
func mapDBRow(caller nativeCaller, mapper *native.RowMapper, row runtime.Value) (runtime.Value, error) {
	return mapper.Map(row, caller.conversion().ClassDeserializer)
}

// rowMapFields computes a class's mapping metadata once; the *Class key keeps a redefined (REPL) class distinct.
func (e *Evaluator) rowMapFields(cls *runtime.Class) ([]native.RowMapField, error) {
	if cached, ok := e.rowMapCache.Load(cls); ok {
		return cached.([]native.RowMapField), nil
	}
	list, err := e.childInScope().reflectFields(syntheticCall("reflect.fields"), []runtime.Value{cls, runtime.Bool{Value: true}})
	if err != nil {
		return nil, err
	}
	fields := native.RowMapFieldsFromReflect(list, e.rowMapEnum)
	infos, err := e.classFieldsForConversion(cls)
	if err != nil {
		return nil, err
	}
	native.BindRowMapFields(fields, infos, e.resolveConversionType)
	native.MarkConstructorDefaults(fields, constructorParams(cls))
	e.rowMapCache.Store(cls, fields)
	return fields, nil
}

func constructorParams(cls *runtime.Class) map[string]bool {
	if len(cls.Constructors) == 0 {
		return nil
	}
	params := map[string]bool{}
	for _, param := range cls.Constructors[0].CallParameters() {
		if param.Name != nil {
			params[param.Name.Value] = param.Default == nil && !param.Variadic
		}
	}
	return params
}

func (e *Evaluator) rowMapEnum(typeName string, declaring runtime.Value) *runtime.EnumDef {
	cls, ok := declaring.(*runtime.Class)
	if !ok || cls.Env == nil {
		return nil
	}
	if prefix, member, qualified := cutLastDot(typeName); qualified {
		enum, _ := e.typeInModule(e.typeModule(prefix, cls.Env), member).(*runtime.EnumDef)
		return enum
	}
	if value, ok := cls.Env.Get(typeName); ok {
		enum, _ := value.(*runtime.EnumDef)
		return enum
	}
	return nil
}

func (e *Evaluator) dbRowsMapper(instance *runtime.Instance) *native.RowMapper {
	if obj, ok := instance.Field("handle").(runtime.NativeObject); ok {
		if view, ok := obj.Payload.(*dbMappedRows); ok {
			return view.mapper
		}
	}
	return nil
}

// dbRowsOut maps a yielded row when the Rows value is a mapped view.
func (e *Evaluator) dbRowsOut(caller nativeCaller, instance *runtime.Instance, row runtime.Value) (runtime.Value, error) {
	mapper := e.dbRowsMapper(instance)
	if mapper == nil || row == nil {
		return row, nil
	}
	if _, isNull := row.(runtime.Null); isNull {
		return row, nil
	}
	mapped, err := mapDBRow(caller, mapper, row)
	if err != nil {
		_, _ = e.dbRowsClose(instance)
		return nil, err
	}
	return mapped, nil
}

func (e *Evaluator) dbRowsOutList(caller nativeCaller, instance *runtime.Instance, rows runtime.Value) (runtime.Value, error) {
	mapper := e.dbRowsMapper(instance)
	list, ok := rows.(*runtime.List)
	if mapper == nil || !ok {
		return rows, nil
	}
	out := make([]runtime.Value, len(list.Elements))
	for i, row := range list.Elements {
		mapped, err := mapDBRow(caller, mapper, row)
		if err != nil {
			_, _ = e.dbRowsClose(instance)
			return nil, err
		}
		out[i] = mapped
	}
	return &runtime.List{Elements: out}, nil
}

func (e *Evaluator) dbRowsAs(caller nativeCaller, label string, instance *runtime.Instance, args []runtime.Value) (*runtime.Instance, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("%s expects a class", label)
	}
	h, err := e.dbRowsHandle(instance)
	if err != nil {
		return nil, err
	}
	mapper, err := e.dbRowMapper(caller, label, args[0], h.columns)
	if err != nil {
		_, _ = e.dbRowsClose(instance)
		return nil, err
	}
	obj := instance.Field("handle").(runtime.NativeObject)
	obj.Payload = &dbMappedRows{handle: h, mapper: mapper}
	return runtime.NewInstance(instance.Class, map[string]runtime.Value{"handle": obj}), nil
}

// dbQueryOneRows reads the first row of rows and closes it, mapped onto class when one is given.
func (e *Evaluator) dbQueryOneRows(caller nativeCaller, label string, rows runtime.Value, class runtime.Value) (runtime.Value, error) {
	instance, ok := rows.(*runtime.Instance)
	if !ok {
		return nil, fmt.Errorf("%s: query did not return Rows", label)
	}
	h, err := e.dbRowsHandle(instance)
	if err != nil {
		return nil, err
	}
	var mapper *native.RowMapper
	if class != nil {
		if mapper, err = e.dbRowMapper(caller, label, class, h.columns); err != nil {
			_, _ = e.dbRowsClose(instance)
			return nil, err
		}
	}
	found, err := dbRowsAdvance(h)
	if err != nil {
		_, _ = e.dbRowsClose(instance)
		return nil, err
	}
	row := h.current
	if _, err := e.dbRowsClose(instance); err != nil {
		return nil, err
	}
	if !found {
		return runtime.Null{}, nil
	}
	if mapper != nil {
		return mapDBRow(caller, mapper, row)
	}
	return row, nil
}

// splitQueryOneClass separates an optional leading class argument of queryOne.
func splitQueryOneClass(args []runtime.Value) (runtime.Value, []runtime.Value) {
	if len(args) > 0 && isRowMapClass(args[0]) {
		return args[0], args[1:]
	}
	return nil, args
}
