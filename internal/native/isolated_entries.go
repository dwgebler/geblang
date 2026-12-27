package native

// IsolatedEntry is a built-in whose handler runs once per server entry (a request, a connection, a signal delivery) on its own copy of program state, owning the objects it makes.
type IsolatedEntry struct {
	Module     string
	Function   string
	HandlerArg int
	// OptionsArg is the position of the options dict whose shareHandler opts out; -1 when the entry never shares.
	OptionsArg int
}

// IsolatedEntries lists every such built-in: the VM isolates these handler arguments and the evaluator opens an entry scope for each.
var IsolatedEntries = []IsolatedEntry{
	{Module: "http", Function: "serve", HandlerArg: 1, OptionsArg: 2},
	{Module: "http", Function: "listen", HandlerArg: 1, OptionsArg: 2},
	{Module: "net", Function: "serve", HandlerArg: 2, OptionsArg: 3},
	{Module: "sys", Function: "onSignal", HandlerArg: 1, OptionsArg: -1},
}

// CallsBackShared reports a built-in that runs a callback against program state on its own goroutine.
func CallsBackShared(module, function string) bool {
	return module == "watch" && function == "start"
}

func IsolatedEntryFor(module, function string) (IsolatedEntry, bool) {
	for _, entry := range IsolatedEntries {
		if entry.Module == module && entry.Function == function {
			return entry, true
		}
	}
	return IsolatedEntry{}, false
}
