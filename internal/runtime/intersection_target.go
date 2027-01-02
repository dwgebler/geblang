package runtime

import "strings"

// SplitTopLevelIntersection splits an instanceof target on `&` outside generic arguments.
func SplitTopLevelIntersection(typeName string) ([]string, bool) {
	if strings.IndexByte(typeName, '&') < 0 {
		return nil, false
	}
	members := SplitTypeString(typeName, '&')
	if len(members) < 2 {
		return nil, false
	}
	return members, true
}
