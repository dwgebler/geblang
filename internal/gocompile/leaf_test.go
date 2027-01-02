package gocompile

import (
	"testing"

	"geblang/internal/native"
)

func TestPlainMethods_AgreeWithTheRuntimeOnWhatChangesTheReceiver(t *testing.T) {
	for changes, names := range plainMethods {
		for name := range names {
			if native.IsInPlaceMethod(name) != changes {
				t.Errorf("%s: compiled code takes changes = %v", name, changes)
			}
		}
	}
}
