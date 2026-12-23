package runtime

import "testing"

func TestReaches_ErrorHoldingItselfInItsFields_Terminates(t *testing.T) {
	// Arrange
	fields := map[string]Value{"note": String{Value: "n"}}
	err := Error{Class: "ValueError", Message: "m", Fields: fields}
	fields["self"] = err
	target := &List{}

	// Act
	found := Reaches(err, target, nil)
	foundNote := Reaches(err, String{Value: "n"}, nil)

	// Assert
	if found || !foundNote {
		t.Fatalf("Reaches = %v, %v; want false, true", found, foundNote)
	}
}

func TestReaches_ErrorObject_IsWalked(t *testing.T) {
	// Arrange
	target := &List{}
	object := &Instance{}
	object.SetField("data", target)
	err := Error{Class: "AppError", Message: "m", Object: object}

	// Act
	found := Reaches(err, target, nil)

	// Assert
	if !found {
		t.Fatal("Reaches did not follow the error's object")
	}
}
