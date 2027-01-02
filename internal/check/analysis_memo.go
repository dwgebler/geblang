package check

import (
	"crypto/sha256"
	"path/filepath"
	"reflect"
	"strings"

	"geblang/internal/ast"
	"geblang/internal/modules"
)

type analysisKey struct {
	path       string
	source     [sha256.Size]byte
	searchKey  string
	natives    uintptr
	lint       bool
	runErrors  bool
	crossCheck bool
	// importCheck marks importedModuleErrors' filtered result rather than the full analysis.
	importCheck bool
}

type memoAnalysis struct {
	file  string
	diags []Diagnostic
}

// EnableAnalysisMemo reuses each module's analysis for the rest of the process; only for runs whose sources do not change while they execute.
func (c *ModuleCache) EnableAnalysisMemo() {
	c.mu.Lock()
	if c.analyses == nil {
		c.analyses = map[analysisKey]memoAnalysis{}
	}
	c.mu.Unlock()
}

// ResetAnalysisMemo forgets every memoised analysis and held parse, for a process whose sources changed since they were made.
func (c *ModuleCache) ResetAnalysisMemo() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.analyses != nil {
		c.analyses = map[analysisKey]memoAnalysis{}
	}
	c.entries = map[string]moduleCacheEntry{}
	c.parsed = nil
}

func newAnalysisKey(file string, source []byte, opts Options) analysisKey {
	return analysisKey{
		path:       absPath(file),
		source:     sha256.Sum256(source),
		searchKey:  resolverKey(opts.Resolver),
		natives:    reflect.ValueOf(opts.NativeSymbols).Pointer(),
		lint:       opts.Lint,
		runErrors:  opts.RunErrors,
		crossCheck: opts.CrossModule,
	}
}

// resolverKey drops repeated module paths, which cannot change a first-match search.
func resolverKey(r *modules.Resolver) string {
	if r == nil {
		return ""
	}
	var b strings.Builder
	seen := map[string]bool{}
	for _, p := range r.ModulePaths {
		p = filepath.Clean(p)
		if seen[p] {
			continue
		}
		seen[p] = true
		b.WriteString("\x00m")
		b.WriteString(p)
	}
	for _, p := range r.StdlibPaths {
		b.WriteString("\x00s")
		b.WriteString(p)
	}
	if r.DisableStdlib {
		b.WriteString("\x00nostdlib")
	}
	return b.String()
}

func (c *ModuleCache) lookupAnalysis(key analysisKey, file string) ([]Diagnostic, bool) {
	if c == nil {
		return nil, false
	}
	c.mu.Lock()
	memo, ok := c.analyses[key]
	c.mu.Unlock()
	if !ok {
		return nil, false
	}
	out := make([]Diagnostic, len(memo.diags))
	for i, d := range memo.diags {
		if d.File == memo.file {
			d.File = file
		}
		out[i] = d
	}
	return out, true
}

func (c *ModuleCache) storeAnalysis(key analysisKey, file string, diags []Diagnostic) {
	if c == nil {
		return
	}
	c.mu.Lock()
	if c.analyses != nil {
		c.analyses[key] = memoAnalysis{file: file, diags: append([]Diagnostic(nil), diags...)}
	}
	c.mu.Unlock()
}

// ModuleAnalysis is CrossModuleAnalysis of a module compiled from source, reusing an earlier analysis of the same source and search paths.
func ModuleAnalysis(file string, source []byte, program *ast.Program, opts Options) []Diagnostic {
	if opts.ModuleCache == nil || !opts.ModuleCache.memoEnabled() {
		return CrossModuleAnalysis(file, program, opts)
	}
	key := newAnalysisKey(file, source, opts)
	if diags, ok := opts.ModuleCache.lookupAnalysis(key, file); ok {
		return diags
	}
	diags := CrossModuleAnalysis(file, program, opts)
	opts.ModuleCache.storeAnalysis(key, file, diags)
	return diags
}

func (c *ModuleCache) memoEnabled() bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.analyses != nil
}
