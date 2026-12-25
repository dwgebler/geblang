package bytecode

import "testing"

func TestExpectBody_ExpectedTwice_IsClaimedOnceAndLeavesNothingBehind(t *testing.T) {
	vm := &VM{}
	outer := vm.expectBody()
	inner := vm.expectBody()

	first, second := vm.claimTaskBody(), vm.claimTaskBody()
	vm.withdrawBody(inner)
	vm.withdrawBody(outer)

	if !first || second || !inner.claimed || outer.claimed {
		t.Fatalf("claims = %v, %v by inner %v, outer %v; want true, false by inner only", first, second, inner.claimed, outer.claimed)
	}
	if vm.expected != nil {
		t.Fatalf("an expected body was left behind")
	}
}

func TestExpectBody_OrdinaryBodyEntered_LeavesLaterAsyncBodiesAlone(t *testing.T) {
	vm := &VM{}
	expected := vm.expectBody()

	vm.enterRun()
	claimed := vm.claimTaskBody()
	vm.withdrawBody(expected)

	if claimed || expected.claimed {
		t.Fatalf("a body started by an ordinary function was claimed")
	}
	if vm.expected != nil {
		t.Fatalf("an expected body was left behind")
	}
}

func TestHoldExpectation_CodeOutsideTheCall_NeitherClaimsNorEndsIt(t *testing.T) {
	vm := &VM{}
	expected := vm.expectBody()

	held := vm.holdExpectation()
	vm.enterRun()
	during := vm.claimTaskBody()
	vm.resumeExpectation(held)
	after := vm.claimTaskBody()
	vm.withdrawBody(expected)

	if during || !after {
		t.Fatalf("claimed during %v, after %v; want false, true", during, after)
	}
	if vm.expected != nil {
		t.Fatalf("an expected body was left behind")
	}
}

func TestRelayBody_ReachedAnOrdinaryBody_IsNotClaimed(t *testing.T) {
	vm := &VM{}
	for _, entered := range []bool{false, true} {
		expected := vm.expectBody()

		relay := &VM{relaysCall: true}
		relay.linkCall(nil, vm)
		relay.enterRun()
		if entered {
			relay.frames = append(relay.frames, callFrame{})
		}
		claimed := vm.claimTaskBody()
		vm.withdrawBody(expected)

		if claimed == entered || expected.claimed == entered {
			t.Fatalf("entered %v: claimed %v", entered, claimed)
		}
		if vm.expected != nil {
			t.Fatalf("an expected body was left behind")
		}
	}
}
