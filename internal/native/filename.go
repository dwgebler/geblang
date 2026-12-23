package native

import "strings"

// BaseFileName keeps only the last path component of a client-supplied name, without control or bidi-override characters.
func BaseFileName(name string) string {
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || (r >= 0x7f && r <= 0x9f) || (r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069) {
			return -1
		}
		return r
	}, name)
	if cut := strings.LastIndexAny(name, `/\`); cut >= 0 {
		name = name[cut+1:]
	}
	if name == "." || name == ".." {
		return ""
	}
	return name
}
