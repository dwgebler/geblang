package runtime

// DestructorFailure is an error raised by the destructor class declares.
type DestructorFailure struct {
	Class string
	Err   error
}

// DestructorFailures holds what the destructors of one object raised, in run order.
type DestructorFailures []DestructorFailure

// Outcome picks what `del` or parent() raises: the last sys.exit, else the first error; contained lists the errors left to report.
func (f DestructorFailures) Outcome() (raised error, contained []DestructorFailure) {
	chosen := -1
	for i, failure := range f {
		if _, exits := SysExitCode(failure.Err); exits || chosen < 0 {
			chosen = i
		}
	}
	for i, failure := range f {
		if _, exits := SysExitCode(failure.Err); i != chosen && !exits {
			contained = append(contained, failure)
		}
	}
	if chosen >= 0 {
		raised = f[chosen].Err
	}
	return raised, contained
}
