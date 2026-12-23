package semantic

import "geblang/internal/native"

func isAmbientNativeTypeName(name string) bool {
	return name == "Task" || native.IsAmbientNativeType(name)
}
