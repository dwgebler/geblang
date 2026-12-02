package bytecode

// LeasesTaken counts every lease taken since the process started.
func LeasesTaken() int64 { return leasesTaken.Load() }
