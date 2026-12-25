package runtime

import (
	"slices"
	"testing"
)

func TestLifetime_ObjectMadeAfterItsEntryClosed_IsDestroyedByTheProgram(t *testing.T) {
	program := NewProgramLifetime()
	entry := program.ForEntry()
	entry.End()
	entry.Close()
	late := &Instance{}

	entry.Track(late)
	atEntryEnd := entry.End()
	atProgramEnd := program.End()

	if len(atEntryEnd) != 0 {
		t.Fatalf("closed entry holds %d objects, want none", len(atEntryEnd))
	}
	if !slices.Equal(atProgramEnd, []*Instance{late}) {
		t.Fatalf("program end gives %v, want the late object", atProgramEnd)
	}
}

func TestLifetime_ObjectMadeWhileItsEntrySweeps_IsDestroyedByTheNextRound(t *testing.T) {
	program := NewProgramLifetime()
	entry := program.ForEntry()
	first, fromDestructor := &Instance{}, &Instance{}
	entry.Track(first)

	firstRound := entry.End()
	entry.Track(fromDestructor)
	secondRound := entry.End()
	atProgramEnd := program.End()

	if !slices.Equal(firstRound, []*Instance{first}) {
		t.Fatalf("first round gives %v, want the first object", firstRound)
	}
	if !slices.Equal(secondRound, []*Instance{fromDestructor}) {
		t.Fatalf("second round gives %v, want the destructor's object", secondRound)
	}
	if len(atProgramEnd) != 0 {
		t.Fatalf("program end destroys %d objects, want none", len(atProgramEnd))
	}
}

func TestLifetime_ObjectLeftWhenASweepCloses_IsDestroyedByTheProgram(t *testing.T) {
	program := NewProgramLifetime()
	entry := program.ForEntry()
	entry.End()
	left := &Instance{}
	entry.Track(left)

	entry.Close()
	atProgramEnd := program.End()

	if !slices.Equal(atProgramEnd, []*Instance{left}) {
		t.Fatalf("program end gives %v, want the object the sweep left", atProgramEnd)
	}
}

func TestLifetime_TaskOutlivingItsEntry_DestroysItsOwnObjects(t *testing.T) {
	program := NewProgramLifetime()
	entry := program.ForEntry()
	task := entry.ForTask()
	object := &Instance{}
	task.Track(object)
	entry.End()
	entry.Close()

	atTaskEnd := task.End()
	atProgramEnd := program.End()

	if !slices.Equal(atTaskEnd, []*Instance{object}) {
		t.Fatalf("task end gives %v, want its object", atTaskEnd)
	}
	if len(atProgramEnd) != 0 {
		t.Fatalf("program end destroys %d objects, want none", len(atProgramEnd))
	}
}

func TestLifetime_ObjectMadeAfterItsTaskClosed_GoesToTheRunningEntry(t *testing.T) {
	program := NewProgramLifetime()
	entry := program.ForEntry()
	task := entry.ForTask()
	task.End()
	task.Close()
	late := &Instance{}

	task.Track(late)
	atEntryEnd := entry.End()

	if !slices.Equal(atEntryEnd, []*Instance{late}) {
		t.Fatalf("entry end gives %v, want the late object", atEntryEnd)
	}
}

func TestLifetime_EntryOfAnEntry_BelongsToTheProgram(t *testing.T) {
	program := NewProgramLifetime()
	outer := program.ForEntry()
	inner := outer.ForTask().ForEntry()
	outer.End()
	outer.Close()
	inner.End()
	inner.Close()
	late := &Instance{}

	inner.Track(late)
	atProgramEnd := program.End()

	if !slices.Equal(atProgramEnd, []*Instance{late}) {
		t.Fatalf("program end gives %v, want the late object", atProgramEnd)
	}
}
