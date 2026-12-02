package bytecode

import (
	"slices"
	"strings"

	"geblang/internal/ast"
)

// recordClassShapes reserves every top-level class's members with their signatures before any body compiles, so a call compiled earlier in the file still sees later overloads, parents and subclasses.
func (c *Compiler) recordClassShapes(program *ast.Program) {
	c.pendingClasses = map[int64]bool{}
	c.declaredParents = map[int64]int64{}
	var classes []*ast.ClassStatement
	for _, stmt := range program.Statements {
		if export, ok := stmt.(*ast.ExportStatement); ok {
			stmt = export.Statement
		}
		class, ok := stmt.(*ast.ClassStatement)
		if !ok || class.Name == nil {
			continue
		}
		index, ok := c.classes[strings.ToLower(class.Name.Value)]
		if !ok {
			continue
		}
		classes = append(classes, class)
		c.pendingClasses[index] = true
		c.declaredParents[index] = -1
		if class.Extends != nil {
			if parent, ok := c.classes[strings.ToLower(c.nominalTypeRef(class.Extends).Name)]; ok {
				c.declaredParents[index] = parent
			}
		}
	}
	for _, class := range classes {
		c.reserveClassMembers(class, c.classes[strings.ToLower(class.Name.Value)])
	}
}

func (c *Compiler) reserveClassMembers(stmt *ast.ClassStatement, index int64) {
	classTypeParams := typeParameterNames(stmt.Generics)
	class := &c.chunk.Classes[index]
	class.TypeParameters = classTypeParams
	if parent := c.declaredParents[index]; parent >= 0 {
		class.ParentIndex = parent
		class.ParentName = c.chunk.Classes[parent].Name
	}
	for _, member := range stmt.Members {
		fn, ok := member.(*ast.FunctionStatement)
		if !ok {
			continue
		}
		fnIndex := c.declareFunction(stmt.Name.Value + "." + fn.Name.Value)
		c.populateFunctionSignature(fnIndex, fn)
		info := &c.chunk.Functions[fnIndex]
		info.TypeParameters = append(info.TypeParameters, classTypeParams...)
		key := strings.ToLower(fn.Name.Value)
		switch {
		case fn.Static:
			class.StaticMethods[key] = append(class.StaticMethods[key], fnIndex)
			continue
		case fn.Name.Value == stmt.Name.Value:
			class.ConstructorIndices = append(class.ConstructorIndices, fnIndex)
		default:
			class.Methods[key] = append(class.Methods[key], fnIndex)
		}
		info.ParamNames = append([]string{"this"}, info.ParamNames...)
		info.ParamTypes = append([]string{""}, info.ParamTypes...)
		info.DefaultConstants = append([]int64{-1}, info.DefaultConstants...)
	}
}

// withReservedMembers is the class as compiled so far plus its reserved members not yet compiled.
func withReservedMembers(class, reserved ClassInfo) ClassInfo {
	class.Methods = mergeMemberTables(class.Methods, reserved.Methods)
	class.StaticMethods = mergeMemberTables(class.StaticMethods, reserved.StaticMethods)
	class.ConstructorIndices = mergeMemberIndices(class.ConstructorIndices, reserved.ConstructorIndices)
	return class
}

func mergeMemberTables(compiled, reserved map[string][]int64) map[string][]int64 {
	merged := make(map[string][]int64, len(reserved))
	for key, indices := range compiled {
		merged[key] = slices.Clone(indices)
	}
	for key, indices := range reserved {
		merged[key] = mergeMemberIndices(merged[key], indices)
	}
	return merged
}

func mergeMemberIndices(compiled, reserved []int64) []int64 {
	merged := slices.Clone(compiled)
	for _, index := range reserved {
		if !slices.Contains(merged, index) {
			merged = append(merged, index)
		}
	}
	return merged
}

func (c *Compiler) declaredDescendsFrom(classIndex, ancestor int64) bool {
	for index, steps := classIndex, 0; index >= 0 && steps <= len(c.declaredParents); index, steps = c.declaredParents[index], steps+1 {
		if index == ancestor {
			return true
		}
		if _, ok := c.declaredParents[index]; !ok {
			return false
		}
	}
	return false
}

// classShapeFinal reports that the class, its ancestors and every subclass declared in this chunk are fully compiled, so its method tables and overrides will not change.
func (c *Compiler) classShapeFinal(classIndex int64) bool {
	for pending := range c.pendingClasses {
		if c.declaredDescendsFrom(classIndex, pending) || c.declaredDescendsFrom(pending, classIndex) {
			return false
		}
	}
	return true
}
