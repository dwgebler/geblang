package runtime

import "testing"

func TestFreezeShallowCopyKeepsInstanceState(t *testing.T) {
	class := &Class{Name: "E"}
	original := &Instance{Class: class, Fields: map[string]Value{"id": String{Value: "a"}}, TypeBindings: map[string]string{"T": "int"}}
	original.LockField("id")
	original.Err = &Error{Class: "E", Message: "boom", Parents: []string{"RuntimeError", "Error"}}
	original.Err.Object = original

	copy, ok := FreezeShallowCopy(original).(*Instance)
	if !ok || copy == original || !copy.Frozen {
		t.Fatalf("want a distinct frozen instance, got %#v", copy)
	}
	if copy.Err == nil || copy.Err == original.Err || copy.Err.Message != "boom" || copy.Err.Object != copy {
		t.Fatalf("error state not copied: %#v", copy.Err)
	}
	if !copy.LockedFields["id"] {
		t.Fatalf("locked fields dropped: %#v", copy.LockedFields)
	}
	copy.TypeBindings["T"] = "string"
	if original.TypeBindings["T"] != "int" {
		t.Fatalf("type bindings shared with the original")
	}
	if original.Frozen {
		t.Fatalf("original frozen")
	}
}
