package main

import "testing"

func TestRecoverInternalError_GoPanic_RendersUncaughtRuntimeError(t *testing.T) {
	run := func() (code int, err error) {
		defer recoverInternalError(&code, &err)
		var values []int
		_ = values[3]
		return 0, nil
	}

	code, err := run()

	want := "uncaught RuntimeError: internal error: runtime error: index out of range [3] with length 0\n  at <top level>"
	if code != 1 || err == nil || err.Error() != want {
		t.Fatalf("code %d, err %v; want code 1, err %q", code, err, want)
	}
}

func TestRecoverInternalError_NoPanic_KeepsResult(t *testing.T) {
	run := func() (code int, err error) {
		defer recoverInternalError(&code, &err)
		return 3, nil
	}

	code, err := run()

	if code != 3 || err != nil {
		t.Fatalf("code %d, err %v; want 3, nil", code, err)
	}
}
