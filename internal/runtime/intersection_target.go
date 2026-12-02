package runtime

import "strings"

// SplitTopLevelIntersection splits an instanceof target on `&` outside generic arguments.
func SplitTopLevelIntersection(typeName string) ([]string, bool) {
	depth, start := 0, 0
	var members []string
	for i := 0; i < len(typeName); i++ {
		switch typeName[i] {
		case '<':
			depth++
		case '>':
			if depth > 0 {
				depth--
			}
		case '&':
			if depth == 0 {
				members = append(members, strings.TrimSpace(typeName[start:i]))
				start = i + 1
			}
		}
	}
	if members == nil {
		return nil, false
	}
	return append(members, strings.TrimSpace(typeName[start:])), true
}
