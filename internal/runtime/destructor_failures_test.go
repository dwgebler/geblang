package runtime

import (
	"errors"
	"testing"
)

type exitCode int

func (e exitCode) Error() string    { return "exit" }
func (e exitCode) SysExitCode() int { return int(e) }

func TestDestructorFailures_SeveralErrors_RaisesTheFirstAndKeepsTheRest(t *testing.T) {
	first, second := errors.New("first"), errors.New("second")

	raised, contained := DestructorFailures{{Class: "B", Err: first}, {Class: "A", Err: second}}.Outcome()

	if raised != first || len(contained) != 1 || contained[0].Class != "A" {
		t.Fatalf("raised %v, contained %v", raised, contained)
	}
}

func TestDestructorFailures_SeveralExits_RaisesTheLastExit(t *testing.T) {
	failures := DestructorFailures{{Class: "C", Err: errors.New("c")}, {Class: "B", Err: exitCode(3)}, {Class: "A", Err: exitCode(4)}}

	raised, contained := failures.Outcome()

	if code, ok := SysExitCode(raised); !ok || code != 4 || len(contained) != 1 || contained[0].Class != "C" {
		t.Fatalf("raised %v, contained %v", raised, contained)
	}
}
