package modules

import (
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"sync"

	yamllib "gopkg.in/yaml.v3"

	"geblang/internal/limits"
	"geblang/internal/native"
)

// RestrictEnv names the environment variable that turns restricted mode on.
const RestrictEnv = "GEBLANG_RESTRICT"

// parseRestrict reads the geblang.yaml restrict block; a nil policy means there is none.
func parseRestrict(node yamllib.Node) (policy *native.Restriction, set limits.Set, err error) {
	if node.IsZero() {
		return nil, set, nil
	}
	if node.Kind == yamllib.AliasNode {
		node = *node.Alias
	}
	if node.Kind != yamllib.MappingNode {
		return nil, set, errors.New("restrict must be a mapping such as {preset: pure}")
	}
	preset := ""
	for i := 0; i+1 < len(node.Content); i += 2 {
		key, value := node.Content[i].Value, node.Content[i+1]
		switch key {
		case "preset":
			if value.Kind != yamllib.ScalarNode {
				return nil, set, errors.New("restrict.preset must be a preset name")
			}
			preset = value.Value
		case "limits":
			parsed, err := parseLimits(value)
			if err != nil {
				return nil, set, err
			}
			set = set.Tighten(parsed)
		case "grant", "grants":
			return nil, set, fmt.Errorf("restrict.%s is not allowed in a manifest; grants are given with --grant on the command line", key)
		default:
			return nil, set, fmt.Errorf("unknown key restrict.%s; the keys are preset and limits", key)
		}
	}
	if policy, err = native.NewRestriction(preset, nil); err != nil {
		return nil, set, fmt.Errorf("restrict.preset: %w", err)
	}
	return policy, set, nil
}

func parseLimits(node *yamllib.Node) (limits.Set, error) {
	var set limits.Set
	if node.Kind == yamllib.AliasNode {
		node = node.Alias
	}
	if node.Kind != yamllib.MappingNode {
		return set, errors.New("restrict.limits must be a mapping such as {time: 5s, memory: 128M}")
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		name, value := node.Content[i].Value, node.Content[i+1]
		if value.Kind == yamllib.AliasNode {
			value = value.Alias
		}
		known, err := set.Add(name, value.Value)
		if !known {
			return set, fmt.Errorf("unknown key restrict.limits.%s; the keys are %s", name, strings.Join(limits.Names(), ", "))
		}
		if err != nil {
			return set, fmt.Errorf("restrict.limits.%s %w", name, err)
		}
	}
	return set, nil
}

var restrictKeyPattern = sync.OnceValue(func() *regexp.Regexp {
	return regexp.MustCompile(`(?m)^[\s{,]*["']?restrict["']?\s*:`)
})

// ManifestRestriction is the policy the manifest nearest to entry asks for, whether or not its permissions are trusted.
func ManifestRestriction(entry string) (*Manifest, error) {
	resolver := &Resolver{Manifests: map[string]*Manifest{}}
	manifest, err := resolver.FindManifest(entry)
	if err == nil {
		return manifest, nil
	}
	// A manifest that does not load is otherwise ignored here, but not when it asks for restricted mode.
	if data, readErr := os.ReadFile(nearestManifestPath(absOrClean(entry))); readErr == nil && restrictKeyPattern().Match(data) {
		return nil, err
	}
	return nil, nil
}

// Launch is what a program runs under; a nil Policy means restricted mode is off.
type Launch struct {
	Policy *native.Restriction
	Limits limits.Set
}

// CombineRestriction is the strictest of launch, GEBLANG_RESTRICT and the manifests governing entries; only launch can carry grants. source names what asked for restricted mode, if not launch.
func CombineRestriction(launch Launch, entries []string, warn io.Writer) (combined Launch, source string, err error) {
	var requests []string
	combined.Limits = launch.Limits
	if preset, set := os.LookupEnv(RestrictEnv); set {
		if _, err := native.NewRestriction(preset, nil); err != nil {
			return Launch{}, "", fmt.Errorf("%s: %w", RestrictEnv, err)
		}
		requests = append(requests, RestrictEnv)
	}
	for _, entry := range entries {
		manifest, err := ManifestRestriction(entry)
		if err != nil {
			return Launch{}, "", err
		}
		if manifest != nil && manifest.Restrict != nil {
			combined.Limits = combined.Limits.Tighten(manifest.Limits)
			requests = append(requests, manifest.Path)
		}
	}
	if len(requests) == 0 {
		combined.Policy = launch.Policy
		return combined, "", nil
	}
	if launch.Policy == nil {
		combined.Policy, err = native.NewRestriction(native.RestrictPresetPure, nil)
		return combined, requests[0], err
	}
	grants := launch.Policy.Grants()
	if _, seen := permissionWarnings.LoadOrStore("grants\x00"+requests[0], true); len(grants) > 0 && !seen && warn != nil {
		fmt.Fprintf(warn, "warning: ignoring the restricted mode grants (%s): %s asks for restricted mode without them\n", strings.Join(grants, ", "), requests[0])
	}
	combined.Policy = launch.Policy.WithoutGrants()
	return combined, requests[0], nil
}

// environmentModulePath is GEBLANG_PATH, which restricted mode ignores.
func environmentModulePath() string {
	if native.ActiveRestriction() != nil {
		return ""
	}
	return os.Getenv("GEBLANG_PATH")
}
