package limits

import (
	"slices"
	"testing"
	"time"
)

func TestSetReadsBackEveryValueItWrites(t *testing.T) {
	cases := []struct{ name, text, written string }{
		{"time", "90s", "1m30s"},
		{"time", "2h", "2h"},
		{"time", "10m", "10m"},
		{"cpu", "1500ms", "1.5s"},
		{"memory", "128M", "128M"},
		{"memory", "1024m", "1G"},
		{"memory", "64MiB", "64M"},
		{"output", "64kb", "64K"},
		{"output", "1000", "1000"},
		{"tasks", "16", "16"},
		{"depth", "10000", "10000"},
		{"value", "1G", "1G"},
	}
	for _, c := range cases {
		var set Set

		known, err := set.Add(c.name, c.text)
		again, againErr := FromValues(set.Values())

		if !known || err != nil || set.Values()[c.name] != c.written {
			t.Fatalf("%s %s: known %v, error %v, wrote %v, want %q", c.name, c.text, known, err, set.Values(), c.written)
		}
		if againErr != nil || again != set || !slices.Equal(set.Args(), []string{"--max-" + c.name, c.written}) {
			t.Fatalf("%s %s: read back %v (%v), args %v", c.name, c.text, again, againErr, set.Args())
		}
	}
}

func TestSetRefusesValuesThatWouldNotLimit(t *testing.T) {
	for _, c := range [][2]string{
		{"time", "0"}, {"time", "-5s"}, {"time", "5"}, {"time", "forever"}, {"cpu", ""},
		{"memory", "0"}, {"memory", "-1M"}, {"memory", "1.5G"}, {"memory", "M"}, {"memory", "9999999999G"}, {"output", "1 K"},
		{"tasks", "0"}, {"tasks", "99999999999999999999"}, {"depth", "10001"}, {"value", "1025M"},
	} {
		var set Set

		known, err := set.Add(c[0], c[1])

		if !known || err == nil || set.Any() {
			t.Fatalf("%s %q was accepted: known %v, set %v", c[0], c[1], known, set)
		}
	}
}

func TestTightenKeepsTheLowerOfEachLimit(t *testing.T) {
	a, b := Set{Time: 5, Memory: 100, Tasks: 3}, Set{Time: 9, Memory: 50, Output: 7}
	want := Set{Time: 5, Memory: 50, Output: 7, Tasks: 3}

	if ab, ba := a.Tighten(b), b.Tighten(a); ab != want || ba != want {
		t.Fatalf("got %v and %v, want %v", ab, ba, want)
	}
}

func TestExitReasonOnlyNamesALimitThatWasSet(t *testing.T) {
	set := Set{Time: int64(5 * time.Second)}

	reason, ok := set.ExitReason(120)
	_, otherLimit := set.ExitReason(121)
	_, ordinary := set.ExitReason(1)

	if !ok || reason != "time limit exceeded (5s)" || otherLimit || ordinary {
		t.Fatalf("reason %q %v, other limit %v, ordinary exit %v", reason, ok, otherLimit, ordinary)
	}
}

func TestOutputBudgetIsExactAcrossWriters(t *testing.T) {
	g := &guard{set: Set{Output: 1000}}
	granted := make(chan int)
	for range 8 {
		go func() {
			total := 0
			for range 100 {
				total += g.take(3)
			}
			granted <- total
		}()
	}

	total := 0
	for range 8 {
		total += <-granted
	}

	if total != 1000 {
		t.Fatalf("granted %d bytes, want 1000", total)
	}
}

func TestMemoryWatchCollectsGarbageBeforeItGivesUp(t *testing.T) {
	limit := mappedMemory() * 4
	watch := memoryWatch{limit: limit}

	under := watch.over(limit)
	first := watch.over(limit + 1)
	<-watch.collected
	afterCollection := watch.over(limit + 1)
	far := watch.over(limit * 2)

	if under || first || afterCollection || !far {
		t.Fatalf("under %v, first %v, after a collection %v, far over %v", under, first, afterCollection, far)
	}
}
