package native

import "strings"

// RestrictMember is one classified member, for the guard tests outside the package.
type RestrictMember struct {
	Module, Name string
	Need         RestrictGroup
	Inert        bool
}

func RestrictMembers() []RestrictMember {
	var out []RestrictMember
	for _, rule := range restrictRules {
		for _, name := range strings.Fields(rule.members) {
			out = append(out, RestrictMember{Module: rule.module, Name: name, Need: rule.need, Inert: rule.inert})
		}
	}
	return out
}

func RestrictModules() map[string]bool {
	out := map[string]bool{}
	for _, rule := range restrictRules {
		out[rule.module] = true
	}
	return out
}

func ConversionKeys() []string {
	var out []string
	for key := range conversionKeys {
		out = append(out, key)
	}
	return out
}
