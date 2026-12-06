package runtime

import "testing"

func TestCopyAndFreezeWalksLockInstanceFields(t *testing.T) {
	AsyncEnter()
	defer AsyncLeave()
	instance := &Instance{Class: &Class{Name: "C"}, Fields: map[string]Value{"a": String{Value: "x"}}}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 2000; i++ {
			instance.SetField("a", String{Value: "y"})
			instance.SetField("b", String{Value: "z"})
			instance.DeleteField("b")
		}
	}()
	for i := 0; i < 2000; i++ {
		CloneValue(instance)
		CloneSnapshot(instance)
		IsDeepFrozen(instance)
		FreezeShallowCopy(instance)
	}
	<-done
	DeepFreeze(instance)
	if !instance.Frozen {
		t.Fatalf("instance not frozen")
	}
}
