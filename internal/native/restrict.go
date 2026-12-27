package native

import (
	"fmt"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"geblang/internal/runtime"
)

// RestrictGroup is a set of capability groups; a member is available only when every group it needs is granted.
type RestrictGroup uint8

const (
	GroupEnv RestrictGroup = 1 << iota
	GroupHostInfo
	GroupFS
	GroupNet
	GroupProcess
	GroupStdin
	groupGated
	groupTest
)

// RestrictPresetPure allows computation, tasks and standard output only.
const RestrictPresetPure = "pure"

var restrictGroupNames = map[string]RestrictGroup{
	"env":       GroupEnv,
	"host-info": GroupHostInfo,
	"fs":        GroupFS | GroupStdin,
	"net":       GroupNet,
	"process":   GroupProcess,
	"stdin":     GroupStdin,
}

// RestrictGroupNames lists the groups --grant accepts.
func RestrictGroupNames() []string {
	names := make([]string, 0, len(restrictGroupNames))
	for name := range restrictGroupNames {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// Restriction is an immutable restricted-mode policy.
type Restriction struct {
	preset string
	grants []string
	groups RestrictGroup
}

// NewRestriction builds a policy; an unknown preset or group is an error.
func NewRestriction(preset string, grants []string) (*Restriction, error) {
	if preset != RestrictPresetPure {
		return nil, fmt.Errorf("unknown restrict preset %q (available: %s)", preset, RestrictPresetPure)
	}
	r := &Restriction{preset: preset}
	for _, name := range grants {
		group, ok := restrictGroupNames[name]
		if !ok {
			return nil, fmt.Errorf("unknown restrict group %q (available: %s)", name, strings.Join(RestrictGroupNames(), ", "))
		}
		if group&^r.groups != 0 {
			r.groups |= group
			r.grants = append(r.grants, name)
		}
	}
	sort.Strings(r.grants)
	return r, nil
}

func (r *Restriction) Preset() string { return r.preset }

func (r *Restriction) Grants() []string { return append([]string(nil), r.grants...) }

// WithoutGrants is the policy with every grant taken back.
func (r *Restriction) WithoutGrants() *Restriction { return &Restriction{preset: r.preset} }

// ForTests also allows the test module, which can replace natives process-wide.
func (r *Restriction) ForTests() *Restriction {
	next := *r
	next.groups |= groupTest
	return &next
}

type restrictEntry struct {
	need  RestrictGroup
	inert bool
}

var restrictIndex = sync.OnceValue(func() map[string]map[string]restrictEntry {
	index := make(map[string]map[string]restrictEntry, len(restrictRules))
	for _, rule := range restrictRules {
		members := index[rule.module]
		if members == nil {
			members = map[string]restrictEntry{}
			index[rule.module] = members
		}
		for _, name := range strings.Fields(rule.members) {
			members[name] = restrictEntry{need: rule.need, inert: rule.inert}
		}
	}
	return index
})

// RestrictedModeText is in every denial, so a runtime binary without it predates restricted mode.
const RestrictedModeText = " is not available in restricted mode ("

func (r *Restriction) denied(what string) error {
	return &permissionError{msg: what + RestrictedModeText + r.preset + ")"}
}

// CheckMember returns a PermissionError when module.name is denied; an unclassified member always is.
func (r *Restriction) CheckMember(module, name string) error {
	entry, known := restrictIndex()[module][name]
	if known && entry.need&^r.groups == 0 {
		return nil
	}
	return r.denied(Key(module, name))
}

// CheckModule returns a PermissionError when nothing callable in the native module is allowed.
func (r *Restriction) CheckModule(module string) error {
	members, known := restrictIndex()[module]
	if known && len(members) == 0 {
		return nil
	}
	for _, entry := range members {
		if !entry.inert && entry.need&^r.groups == 0 {
			return nil
		}
	}
	return r.denied(fmt.Sprintf("module %q", module))
}

// CheckGroup returns a PermissionError naming what when group is not granted.
func (r *Restriction) CheckGroup(group RestrictGroup, what string) error {
	if group&^r.groups == 0 {
		return nil
	}
	return r.denied(what)
}

var activeRestriction atomic.Pointer[Restriction]

// ActiveRestriction is the program's policy, or nil when restricted mode is off.
func ActiveRestriction() *Restriction { return activeRestriction.Load() }

// InstallRestriction sets the program's policy. It must run before the program starts, and only once.
func InstallRestriction(r *Restriction) error {
	if !activeRestriction.CompareAndSwap(nil, r) {
		return fmt.Errorf("restricted mode is already set")
	}
	SetProcessControlEnabled(false)
	SetOnnxEnabled(false)
	SetBrowserEnabled(false)
	functions := ensureBuiltinFunctions()
	for key := range functions {
		dot := strings.LastIndexByte(key, '.')
		if err := r.CheckMember(key[:dot], key[dot+1:]); err != nil {
			functions[key] = deniedFunction(err)
		}
	}
	return nil
}

func deniedFunction(err error) Function {
	return func([]runtime.Value) (runtime.Value, error) { return nil, err }
}

// RequireRestrictGroup guards an option that reaches past the group its function belongs to.
func RequireRestrictGroup(group RestrictGroup, what string) error {
	if r := ActiveRestriction(); r != nil {
		return r.CheckGroup(group, what)
	}
	return nil
}

// RestrictedImport returns a PermissionError when the active policy denies the whole native module.
func RestrictedImport(module string) error {
	if r := ActiveRestriction(); r != nil {
		return r.CheckModule(module)
	}
	return nil
}
