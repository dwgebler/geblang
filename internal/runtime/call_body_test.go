package runtime

import "testing"

func TestCallBody_Base_CountsOnlySpawnersStillRunning(t *testing.T) {
	var program *CallBody
	first := program.Spawn(3, 100)
	second := first.Spawn(first.Base()+2, 100)
	if first.Base() != 3 || second.Base() != 5 || second.Ended() != 0 {
		t.Fatalf("got bases %d, %d and %d ended", first.Base(), second.Base(), second.Ended())
	}

	first.End()

	third := second.Spawn(second.Base()+2, 100)
	if second.Ended() != 5 || third.Base() != 2 {
		t.Fatalf("after the first body ended: %d of the second's base ended, third starts from %d", second.Ended(), third.Base())
	}
}

func TestCallBody_ParkedSpawner_CountsAgainWhenItResumes(t *testing.T) {
	var program *CallBody
	outer := program.Spawn(4, 100)
	pipe := NewGeneratorPipe().ForBody(outer)
	inner := outer.Spawn(outer.Base()+1, 100)

	pipe.parked.Store(true)
	parked := inner.Ended()
	pipe.parked.Store(false)

	if parked != 5 || inner.Ended() != 0 {
		t.Fatalf("got %d ended while parked and %d after it resumed", parked, inner.Ended())
	}
}

func TestCallBody_DeepChainWithEndedAncestor_StartsFromTheRunningPart(t *testing.T) {
	var program *CallBody
	oldest := program.Spawn(16, 20)
	middle := oldest.Spawn(oldest.Base()+1, 20)
	newest := middle.Spawn(middle.Base()+1, 20)
	oldest.End()

	next := newest.Spawn(newest.Base()+1, 20)

	if next.Base() != 2 {
		t.Fatalf("got base %d, want the two running spawners", next.Base())
	}
}

func TestCallBody_DeepRunningChain_IsCountedAgainOnlyRarely(t *testing.T) {
	var body *CallBody
	recounts, recheck := 0, 0
	for depth := 1; depth <= 10000; depth++ {
		body = body.Spawn(depth, 10000)
		if body.Base() != depth {
			t.Fatalf("base %d at depth %d", body.Base(), depth)
		}
		if body.recheck != recheck {
			recounts, recheck = recounts+1, body.recheck
		}
	}

	if recounts > 20 {
		t.Fatalf("counted the whole chain %d times", recounts)
	}
}
