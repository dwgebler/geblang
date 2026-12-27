package main

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"geblang/internal/bundle"
	"geblang/internal/limits"
	"geblang/internal/modules"
	"geblang/internal/native"
	"geblang/internal/privdir"
	"geblang/internal/profiling"
	"geblang/internal/runtime"
)

// restrictFlags collects --restrict, --grant, the --max-* limits and any --allow-* flag from one command line.
type restrictFlags struct {
	preset    string
	set       bool
	grants    []string
	allowFlag string
	limits    limits.Set
}

// take consumes the restricted-mode flag at args[i], if there is one, and returns the index of its last argument.
func (f *restrictFlags) take(args []string, i int) (last int, ok bool, err error) {
	name, value, inline := strings.Cut(args[i], "=")
	if strings.HasPrefix(name, "--allow-") {
		f.allowFlag = name
		return i, false, nil
	}
	limit := limitFlag(name)
	if name != "--restrict" && name != "--grant" && limit == "" {
		return i, false, nil
	}
	if limit != "" {
		if !inline && i+1 < len(args) {
			i++
			value = args[i]
		}
		if _, err := f.limits.Add(limit, value); err != nil {
			return i, true, fmt.Errorf("%s %w", name, err)
		}
		return i, true, nil
	}
	if !inline {
		if i+1 >= len(args) {
			return i, true, restrictUsage(name)
		}
		i++
		value = args[i]
	}
	if value == "" || strings.HasPrefix(value, "-") {
		return i, true, restrictUsage(name)
	}
	if name == "--grant" {
		f.grants = append(f.grants, value)
		return i, true, nil
	}
	if f.set && f.preset != value {
		return i, true, errors.New("--restrict is given twice with different presets")
	}
	f.preset, f.set = value, true
	return i, true, nil
}

// limitFlag is the limit a --max-* flag sets, or "".
func limitFlag(flag string) string {
	name, ok := strings.CutPrefix(flag, "--max-")
	if !ok || !slices.Contains(limits.Names(), name) {
		return ""
	}
	return name
}

func restrictUsage(name string) error {
	if name == "--grant" {
		return fmt.Errorf("--grant expects a group (%s)", strings.Join(native.RestrictGroupNames(), ", "))
	}
	return fmt.Errorf("--restrict expects a preset (%s)", native.RestrictPresetPure)
}

// takeOrExit is take for the commands that report usage errors themselves.
func (f *restrictFlags) takeOrExit(args []string, i int) (int, bool) {
	last, ok, err := f.take(args, i)
	if err != nil {
		exitRestrict(err)
	}
	return last, ok
}

func exitRestrict(err error) {
	fmt.Fprintf(os.Stderr, "geblang: %v\n", err)
	profiling.Exit(2)
}

func (f *restrictFlags) policy() (*native.Restriction, error) {
	if !f.set {
		if len(f.grants) > 0 {
			return nil, errors.New("--grant needs --restrict")
		}
		return nil, nil
	}
	if f.allowFlag != "" {
		return nil, fmt.Errorf("%s cannot be used with --restrict", f.allowFlag)
	}
	return native.NewRestriction(f.preset, f.grants)
}

// resolve combines the flags with GEBLANG_RESTRICT and the manifests governing entries.
func (f *restrictFlags) resolve(entries []string) (modules.Launch, error) {
	policy, err := f.policy()
	if err != nil {
		return modules.Launch{}, err
	}
	launch, source, err := modules.CombineRestriction(modules.Launch{Policy: policy, Limits: f.limits}, entries, os.Stderr)
	if err != nil {
		return modules.Launch{}, err
	}
	if launch.Policy != nil && f.allowFlag != "" {
		return modules.Launch{}, fmt.Errorf("%s cannot be used in restricted mode, which %s asks for", f.allowFlag, source)
	}
	return launch, nil
}

// install puts the resolved policy and limits in force for the program at entry.
func (f *restrictFlags) install(entry string) error {
	launch, err := f.resolve([]string{entry})
	if err != nil {
		return err
	}
	if launch.Policy != nil {
		if err := native.InstallRestriction(launch.Policy); err != nil {
			return err
		}
	}
	return applyLimits(launch.Limits)
}

// applyLimits enforces set for the rest of the process; the policy must be in force already.
func applyLimits(set limits.Set) error {
	if !set.Any() {
		return nil
	}
	if depth := set[limits.Depth]; depth > 0 {
		runtime.SetCallDepthLimit(int(depth))
	}
	runtime.SetTaskLimit(set[limits.Tasks])
	if value := set[limits.Value]; value > 0 {
		native.LowerValueLimit(value)
	}
	if memory := set[limits.Memory]; memory > 0 {
		// One value larger than the whole limit could never fit.
		native.LowerValueLimit(memory)
		native.ReleaseHeapFloor()
	}
	policy := native.ActiveRestriction()
	sole := policy != nil && policy.CheckGroup(native.GroupProcess, "") != nil
	if err := limits.Start(set, limits.Options{SoleProcess: sole}); err != nil {
		return err
	}
	limits.OnExit(profiling.Finish)
	limits.OnExit(privdir.RemoveTemps)
	return nil
}

// launchArgs are the flags that give another geblang process the same policy and limits.
func launchArgs(launch modules.Launch) []string {
	var args []string
	if policy := launch.Policy; policy != nil {
		args = append(args, "--restrict", policy.Preset())
		for _, group := range policy.Grants() {
			args = append(args, "--grant", group)
		}
	}
	return append(args, launch.Limits.Args()...)
}

// refuseRestriction reports an error when anything asks for restricted mode in a command that does not support it.
func refuseRestriction(command string, entry string) error {
	launch, source, err := modules.CombineRestriction(modules.Launch{}, manifestEntries(entry), nil)
	if err != nil {
		return err
	}
	if launch.Policy != nil {
		return fmt.Errorf("%s does not support restricted mode, which %s asks for", command, source)
	}
	return nil
}

func manifestEntries(entry string) []string {
	if entry == "" {
		return nil
	}
	return []string{entry}
}

// applyBundledLimits enforces the limits baked into a built binary.
func applyBundledLimits(m bundle.Manifest) error {
	set, err := limits.FromValues(m.Limits)
	if err != nil {
		return err
	}
	return applyLimits(set)
}

// installBundledRestriction puts a built binary's baked policy in force; only GEBLANG_RESTRICT can tighten it.
func installBundledRestriction(m bundle.Manifest) error {
	var baked *native.Restriction
	if m.Restrict != nil {
		var err error
		if baked, err = native.NewRestriction(m.Restrict.Preset, m.Restrict.Grants); err != nil {
			return err
		}
	}
	launch, _, err := modules.CombineRestriction(modules.Launch{Policy: baked}, nil, os.Stderr)
	if err != nil || launch.Policy == nil {
		return err
	}
	if m.Serve {
		return errors.New("a server binary does not support restricted mode")
	}
	return native.InstallRestriction(launch.Policy)
}

func bundledRestriction(policy *native.Restriction) *bundle.Restrict {
	if policy == nil {
		return nil
	}
	return &bundle.Restrict{Preset: policy.Preset(), Grants: policy.Grants()}
}
