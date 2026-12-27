package modules

import (
	"fmt"
	"io"
	"os"
	goruntime "runtime"
	"sync"

	"geblang/internal/native"
	"geblang/internal/privdir"
)

var permissionWarnings sync.Map

// PermissionScope says which directories count as inside the project when deciding whether a manifest's permissions apply.
type PermissionScope int

const (
	// ScopeModuleRoots accepts entries under the source and paths roots.
	ScopeModuleRoots PermissionScope = iota
	// ScopeManifestDir also accepts entries anywhere under the manifest's directory.
	ScopeManifestDir
)

// ProjectPermissions returns the permissions block of the manifest nearest to entry, or nil when there is none or it is not honoured.
func ProjectPermissions(entry string, scope PermissionScope, warn io.Writer) (*Manifest, *ManifestPermissions) {
	if entry == "" {
		return nil, nil
	}
	manifest, err := NewResolver([]string{absOrClean(entry)}).FindManifest(entry)
	if err != nil || manifest == nil {
		return manifest, nil
	}
	return manifest, ManifestPermissionsFor(manifest, entry, scope, warn)
}

// ManifestPermissionsFor returns manifest's permissions when PermissionsDecision accepts them; otherwise it warns once and returns nil.
func ManifestPermissionsFor(manifest *Manifest, entry string, scope PermissionScope, warn io.Writer) *ManifestPermissions {
	perms, reason := PermissionsDecision(manifest, entry, scope)
	if reason == "" {
		return perms
	}
	if _, seen := permissionWarnings.LoadOrStore(manifest.Path+"\x00"+reason, true); !seen && warn != nil {
		fmt.Fprintf(warn, "warning: ignoring the permissions block of %s: %s\n", manifest.Path, reason)
	}
	return nil
}

// PermissionsDecision returns the manifest's permissions, or nil and the reason they are ignored for entry; both are empty when there is no block.
func PermissionsDecision(manifest *Manifest, entry string, scope PermissionScope) (*ManifestPermissions, string) {
	if manifest == nil || manifest.Permissions == (ManifestPermissions{}) {
		return nil, ""
	}
	if native.ActiveRestriction() != nil || manifest.Restrict != nil {
		return nil, "restricted mode is on"
	}
	if reason := untrustedPermissionsReason(manifest, entry, scope); reason != "" {
		return nil, reason
	}
	return &manifest.Permissions, ""
}

func untrustedPermissionsReason(manifest *Manifest, entry string, scope PermissionScope) string {
	realEntry, err := native.RealPath(absOrClean(entry))
	if err != nil {
		return "the entry script cannot be resolved"
	}
	roots := manifest.ModuleRoots()
	if scope == ScopeManifestDir {
		roots = append(roots, manifest.Root)
	}
	inside := false
	for _, root := range roots {
		if realRoot, err := native.RealPath(root); err == nil && pathWithin(realEntry, realRoot) {
			inside = true
			break
		}
	}
	if !inside {
		if scope == ScopeManifestDir {
			return realEntry + " is outside the project directory"
		}
		return realEntry + " is outside the project's module roots"
	}
	if link, err := os.Lstat(manifest.Path); err != nil {
		return "the manifest cannot be read"
	} else if link.Mode()&os.ModeSymlink != 0 {
		return "the file is a symbolic link"
	}
	if goruntime.GOOS == "windows" {
		return ""
	}
	info, err := os.Stat(manifest.Path)
	if err != nil {
		return "the manifest cannot be read"
	}
	if !privdir.Owned(info) {
		return "the file is not owned by the current user"
	}
	if info.Mode().Perm()&0o022 != 0 {
		return "the file is writable by other users"
	}
	return ""
}
