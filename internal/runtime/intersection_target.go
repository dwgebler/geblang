package runtime

// SplitTopLevelIntersection splits an instanceof target on `&` outside generic arguments.
func SplitTopLevelIntersection(typeName string) ([]string, bool) {
	members := SplitTypeString(typeName, '&')
	if len(members) < 2 {
		return nil, false
	}
	return members, true
}
