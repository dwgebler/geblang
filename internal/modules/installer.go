package modules

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"golang.org/x/mod/semver"
	yamllib "gopkg.in/yaml.v3"
)

// LockFile records the resolved commit SHA for each git dependency.
type LockFile struct {
	Dependencies map[string]LockEntry `yaml:"dependencies"`
}

// LockEntry is one vendored git dependency in geblang.lock.
type LockEntry struct {
	URL     string `yaml:"url"`
	Version string `yaml:"version,omitempty"`
	Commit  string `yaml:"commit"`
}

// Install fetches the git dependencies declared in manifestPath into
// <manifestRoot>/vendor/. A dependency already pinned in lockPath is checked
// out at its locked commit; update re-resolves every dependency and re-pins.
// Local path dependencies are skipped (they need no fetching).
func Install(manifestPath, lockPath string, update bool) error {
	r := &Resolver{Manifests: map[string]*Manifest{}}
	manifest, err := r.LoadManifest(manifestPath)
	if err != nil {
		return fmt.Errorf("install: read manifest: %w", err)
	}
	for _, name := range dependencyNames(manifest.Dependencies) {
		dependency := manifest.Dependencies[name]
		if dependency.Workspace {
			if _, err := r.workspaceDependency(manifest, name, dependency); err != nil {
				return fmt.Errorf("install: %w", err)
			}
		}
	}
	vendorDir := filepath.Join(manifest.Root, "vendor")
	lock, err := readLockFile(lockPath)
	if err != nil {
		return fmt.Errorf("install: %w", err)
	}
	changed := false

	for _, name := range dependencyNames(manifest.Dependencies) {
		dep := manifest.Dependencies[name]
		if dep.Git == "" {
			continue
		}
		if err := validateGitDependency(name, dep.Git); err != nil {
			return fmt.Errorf("install: %w", err)
		}
		destDir := filepath.Join(vendorDir, name)
		if entry, ok := lock.Dependencies[name]; ok && !update &&
			entry.URL == dep.Git && entry.Version == dep.Version {
			if err := installLocked(name, dep.Git, entry.Commit, destDir); err != nil {
				return err
			}
			continue
		}
		resolvedVersion := dep.Version
		if dep.Version == "latest" {
			tag, err := resolveLatestSemverTag(dep.Git)
			if err != nil {
				return fmt.Errorf("install %s: resolve latest: %w", name, err)
			}
			resolvedVersion = tag
			fmt.Printf("  %s: latest resolved to %s\n", name, tag)
		} else {
			resolvedVersion = publishedVersion(dep.Git, dep.Version)
		}
		fmt.Printf("  %s: fetching %s", name, dep.Git)
		if resolvedVersion != "" {
			fmt.Printf(" @ %s", resolvedVersion)
		}
		fmt.Println()

		if err := os.RemoveAll(destDir); err != nil {
			return fmt.Errorf("install %s: clean vendor dir: %w", name, err)
		}
		args := []string{"clone", "--depth", "1"}
		if resolvedVersion != "" {
			args = append(args, "--branch", resolvedVersion)
		}
		args = append(args, "--", dep.Git, destDir)
		if err := runGit(args...); err != nil {
			return fmt.Errorf("install %s: git clone: %w", name, err)
		}
		commit, err := gitHead(destDir)
		if err != nil {
			return fmt.Errorf("install %s: read commit: %w", name, err)
		}
		lock.Dependencies[name] = LockEntry{URL: dep.Git, Version: dep.Version, Commit: commit}
		changed = true
	}

	if changed {
		if err := writeLockFile(lockPath, lock); err != nil {
			return fmt.Errorf("install: write lock file: %w", err)
		}
	}
	return nil
}

func installLocked(name, gitURL, commit, destDir string) error {
	if !isCommitID(commit) {
		return fmt.Errorf("install %s: geblang.lock commit %q is not a commit id; run `geblang install --update` to re-pin", name, commit)
	}
	if head, err := gitHead(destDir); err == nil && head == commit {
		fmt.Printf("  %s: already installed (%s)\n", name, commit[:8])
		return nil
	}
	fmt.Printf("  %s: fetching %s @ %s (locked)\n", name, gitURL, commit[:8])
	if err := os.RemoveAll(destDir); err != nil {
		return fmt.Errorf("install %s: clean vendor dir: %w", name, err)
	}
	if err := runGit("clone", "--no-checkout", "--", gitURL, destDir); err != nil {
		return fmt.Errorf("install %s: git clone: %w", name, err)
	}
	if err := runGit("-C", destDir, "checkout", "-q", "--detach", commit); err != nil {
		return fmt.Errorf("install %s: locked commit %s is not available from %s: %w", name, commit, gitURL, err)
	}
	if head, err := gitHead(destDir); err != nil || head != commit {
		return fmt.Errorf("install %s: checkout did not reach locked commit %s", name, commit)
	}
	return nil
}

var (
	dependencyNamePattern = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]*$`)
	commitIDPattern       = regexp.MustCompile(`^([0-9a-f]{40}|[0-9a-f]{64})$`)
)

func isCommitID(commit string) bool {
	return commitIDPattern.MatchString(commit)
}

// validateGitDependency keeps the vendor path inside vendor/ and the URL out of git's option parsing.
func validateGitDependency(name, gitURL string) error {
	if !dependencyNamePattern.MatchString(name) || name == "." || name == ".." || !filepath.IsLocal(name) {
		return fmt.Errorf("dependency name %q must be letters, digits, '_', '.' or '-' and not start with '.' or '-'", name)
	}
	if strings.HasPrefix(strings.TrimSpace(gitURL), "-") {
		return fmt.Errorf("dependency %s: git URL %q must not start with '-'", name, gitURL)
	}
	return nil
}

func runGit(args ...string) error {
	cmd := exec.Command("git", args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

// InstallOne adds a git dependency to manifestPath, fetches it, and updates
// the lock file. If name is empty it is derived from the URL's last segment.
func InstallOne(manifestPath, lockPath, gitURL, version, name string) error {
	if name == "" {
		name = nameFromURL(gitURL)
	}
	if err := validateGitDependency(name, gitURL); err != nil {
		return fmt.Errorf("install: %w", err)
	}
	if err := addDependency(manifestPath, name, gitURL, version); err != nil {
		return fmt.Errorf("install: update manifest: %w", err)
	}
	return Install(manifestPath, lockPath, false)
}

// normalizeGitURL adds https:// to a scheme-less host/path, leaving explicit schemes and scp-like git@host:path alone.
func normalizeGitURL(u string) string {
	u = strings.TrimSpace(u)
	if u == "" || strings.Contains(u, "://") {
		return u
	}
	if colon := strings.IndexByte(u, ':'); colon >= 0 {
		if slash := strings.IndexByte(u, '/'); slash < 0 || colon < slash {
			return u
		}
	}
	return "https://" + u
}

// nameFromURL derives a package name from the last segment of a git URL.
func nameFromURL(url string) string {
	url = strings.TrimSuffix(strings.TrimRight(url, "/"), ".git")
	parts := strings.Split(url, "/")
	if len(parts) == 0 {
		return "package"
	}
	return parts[len(parts)-1]
}

func gitHead(dir string) (string, error) {
	out, err := exec.Command("git", "-C", dir, "rev-parse", "HEAD").Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

// resolveLatestSemverTag picks the highest stable semver tag from `git ls-remote --tags`.
func resolveLatestSemverTag(gitURL string) (string, error) {
	out, err := exec.Command("git", "ls-remote", "--tags", "--refs", "--", gitURL).Output()
	if err != nil {
		return "", fmt.Errorf("git ls-remote --tags %s: %w", gitURL, err)
	}
	tag, err := pickLatestSemverTag(string(out))
	if err != nil {
		return "", fmt.Errorf("%s: %w", gitURL, err)
	}
	return tag, nil
}

// publishedVersion returns version as written if the remote has that branch or tag, else the tag differing only in "v".
func publishedVersion(gitURL, version string) string {
	if !semver.IsValid(canonicalSemver(version)) {
		return version
	}
	other, hadPrefix := strings.CutPrefix(version, "v")
	if !hadPrefix {
		other = "v" + version
	}
	asWritten, otherTag, otherBranch := "refs/tags/"+version, "refs/tags/"+other, "refs/heads/"+other
	out, err := exec.Command("git", "ls-remote", "--refs", "--", gitURL, "refs/heads/"+version, asWritten, otherTag, otherBranch).Output()
	if err != nil {
		// The clone that follows reports why the remote cannot be read.
		return version
	}
	tagged, shadowed := false, false
	for _, line := range strings.Split(string(out), "\n") {
		_, ref, _ := strings.Cut(line, "\t")
		if ref == asWritten || ref == "refs/heads/"+version {
			return version
		}
		tagged = tagged || ref == otherTag
		shadowed = shadowed || ref == otherBranch
	}
	// git clone --branch prefers a branch over a tag of the same name.
	if tagged && !shadowed {
		return other
	}
	return version
}

// pickLatestSemverTag parses ls-remote output and returns the highest stable
// semver tag. Pre-release tags (-rc, -beta, ...) only win when no stable tag
// exists.
func pickLatestSemverTag(lsRemoteOutput string) (string, error) {
	var tags []string
	for _, line := range strings.Split(strings.TrimSpace(lsRemoteOutput), "\n") {
		_, ref, ok := strings.Cut(line, "refs/tags/")
		if !ok {
			continue
		}
		tag := strings.TrimSpace(ref)
		if !semver.IsValid(canonicalSemver(tag)) {
			continue
		}
		tags = append(tags, tag)
	}
	if len(tags) == 0 {
		return "", fmt.Errorf("no semver tags found")
	}
	best := tags[0]
	bestStable := semver.Prerelease(canonicalSemver(best)) == ""
	for _, t := range tags[1:] {
		stable := semver.Prerelease(canonicalSemver(t)) == ""
		switch {
		case stable && !bestStable:
			best, bestStable = t, true
		case stable == bestStable:
			if semver.Compare(canonicalSemver(t), canonicalSemver(best)) > 0 {
				best = t
			}
		}
	}
	return best, nil
}

func canonicalSemver(tag string) string {
	if strings.HasPrefix(tag, "v") {
		return tag
	}
	return "v" + tag
}

func readLockFile(path string) (LockFile, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return LockFile{Dependencies: map[string]LockEntry{}}, nil
	}
	if err != nil {
		return LockFile{}, fmt.Errorf("read %s: %w", path, err)
	}
	var lock LockFile
	if err := yamllib.Unmarshal(data, &lock); err != nil {
		return LockFile{}, fmt.Errorf("%s is not a valid lock file: %w", path, err)
	}
	if lock.Dependencies == nil {
		lock.Dependencies = map[string]LockEntry{}
	}
	return lock, nil
}

func writeLockFile(path string, lock LockFile) error {
	data, err := yamllib.Marshal(lock)
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

// addDependency updates or inserts a git dependency in manifestPath, editing the YAML tree so comments and keys it does not model survive.
func addDependency(manifestPath, name, gitURL, version string) error {
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		return err
	}
	var doc yamllib.Node
	if err := yamllib.Unmarshal(data, &doc); err != nil {
		return err
	}
	if len(doc.Content) == 0 {
		doc = yamllib.Node{Kind: yamllib.DocumentNode, Content: []*yamllib.Node{{Kind: yamllib.MappingNode, Tag: "!!map"}}}
	}
	root := doc.Content[0]
	if root.Kind != yamllib.MappingNode {
		return fmt.Errorf("%s: top level must be a mapping", manifestPath)
	}
	deps := mappingValue(root, "dependencies")
	if deps == nil {
		deps = &yamllib.Node{Kind: yamllib.MappingNode, Tag: "!!map"}
		root.Content = append(root.Content, yamlScalar("dependencies"), deps)
	} else if deps.Kind != yamllib.MappingNode {
		*deps = yamllib.Node{Kind: yamllib.MappingNode, Tag: "!!map", HeadComment: deps.HeadComment, LineComment: deps.LineComment}
	}
	entry := &yamllib.Node{Kind: yamllib.MappingNode, Tag: "!!map", Content: []*yamllib.Node{yamlScalar("git"), yamlScalar(normalizeGitURL(gitURL))}}
	if version != "" {
		entry.Content = append(entry.Content, yamlScalar("version"), yamlScalar(version))
	}
	if existing := mappingValue(deps, name); existing != nil {
		*existing = *entry
	} else {
		deps.Content = append(deps.Content, yamlScalar(name), entry)
	}
	var buf bytes.Buffer
	enc := yamllib.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(&doc); err != nil {
		return err
	}
	if err := enc.Close(); err != nil {
		return err
	}
	return os.WriteFile(manifestPath, buf.Bytes(), 0o644)
}

func mappingValue(mapping *yamllib.Node, key string) *yamllib.Node {
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == key {
			return mapping.Content[i+1]
		}
	}
	return nil
}

func yamlScalar(value string) *yamllib.Node {
	return &yamllib.Node{Kind: yamllib.ScalarNode, Tag: "!!str", Value: value}
}
