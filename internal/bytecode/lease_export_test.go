package bytecode

// ModuleLeases counts the workers of modules that are leased now, and those leased since the process started.
func ModuleLeases(modules ...string) (live, taken int64) {
	for _, module := range modules {
		tally := leaseTallyFor(module)
		live += tally.live.Load()
		taken += tally.taken.Load()
	}
	return live, taken
}
