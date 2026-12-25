package runtime

import (
	"slices"
	"testing"
)

func TestLifetime_RequestTaskEndsWhileTheRequestRuns_RequestDestroysItsObjects(t *testing.T) {
	request := NewRequestLifetime()
	first, fromTask, last := &Instance{}, &Instance{}, &Instance{}
	request.Track(first)
	task := request.ForTask()
	task.Track(fromTask)
	request.Track(last)

	atTaskEnd := task.End()
	atRequestEnd := request.End()

	if len(atTaskEnd) != 0 {
		t.Fatalf("task end destroys %d objects, want none", len(atTaskEnd))
	}
	if !slices.Equal(atRequestEnd, []*Instance{first, fromTask, last}) {
		t.Fatalf("request end gives %v, want all three in creation order", atRequestEnd)
	}
}

func TestLifetime_RequestEndsFirst_TaskKeepsItsObjectsUntilItEnds(t *testing.T) {
	request := NewRequestLifetime()
	outer := request.ForTask()
	inner := outer.ForTask()
	object := &Instance{}
	inner.Track(object)

	atRequestEnd := request.End()
	atInnerEnd := inner.End()
	atOuterEnd := outer.End()

	if len(atRequestEnd) != 0 || len(atInnerEnd) != 0 {
		t.Fatalf("destroyed early: request %d, inner task %d", len(atRequestEnd), len(atInnerEnd))
	}
	if !slices.Equal(atOuterEnd, []*Instance{object}) {
		t.Fatalf("outer task end gives %v, want the object", atOuterEnd)
	}
}

func TestLifetime_ProgramTask_SharesTheProgramsLifetime(t *testing.T) {
	program := NewProgramLifetime()

	task := program.ForTask()

	if task != program {
		t.Fatal("a program's task has a lifetime of its own")
	}
}
