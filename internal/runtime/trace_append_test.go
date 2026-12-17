package runtime

import (
	"fmt"
	"sync"
	"testing"
)

func frameNames(frames []StackFrame) string {
	out := ""
	for _, f := range frames {
		out += f.Name + ","
	}
	return out
}

func TestAppendOuterFrames_RepeatedAppends_KeepEveryFrameInOrder(t *testing.T) {
	// Arrange
	err := Error{TraceFrames: []StackFrame{{Name: "f0"}}}

	// Act
	for i := 1; i <= 200; i++ {
		err.AppendOuterFrames([]StackFrame{{Name: fmt.Sprintf("f%d", i)}})
	}

	// Assert
	if len(err.TraceFrames) != 201 || err.TraceFrames[0].Name != "f0" || err.TraceFrames[200].Name != "f200" {
		t.Fatalf("frames %d: first %q last %q", len(err.TraceFrames), err.TraceFrames[0].Name, err.TraceFrames[len(err.TraceFrames)-1].Name)
	}
}

func TestAppendOuterFrames_ForkedCopies_DoNotOverwriteEachOther(t *testing.T) {
	// Arrange
	base := Error{TraceFrames: []StackFrame{{Name: "inner"}}}
	base.AppendOuterFrames([]StackFrame{{Name: "mid"}})
	left, right := base, base

	// Act
	left.AppendOuterFrames([]StackFrame{{Name: "left"}})
	right.AppendOuterFrames([]StackFrame{{Name: "right"}})
	base.AppendOuterFrames([]StackFrame{{Name: "base"}})

	// Assert
	if got := frameNames(left.TraceFrames); got != "inner,mid,left," {
		t.Fatalf("left = %s", got)
	}
	if got := frameNames(right.TraceFrames); got != "inner,mid,right," {
		t.Fatalf("right = %s", got)
	}
	if got := frameNames(base.TraceFrames); got != "inner,mid,base," {
		t.Fatalf("base = %s", got)
	}
}

func TestAppendOuterFrames_CopyTakenBeforeLaterAppends_StaysUnchanged(t *testing.T) {
	// Arrange
	err := Error{TraceFrames: []StackFrame{{Name: "a"}}}
	err.AppendOuterFrames([]StackFrame{{Name: "b"}})
	saved := err

	// Act
	err.AppendOuterFrames([]StackFrame{{Name: "c"}})
	saved.AppendOuterFrames([]StackFrame{{Name: "d"}})

	// Assert
	if got := frameNames(err.TraceFrames); got != "a,b,c," {
		t.Fatalf("err = %s", got)
	}
	if got := frameNames(saved.TraceFrames); got != "a,b,d," {
		t.Fatalf("saved = %s", got)
	}
}

func TestAppendOuterFrames_ConcurrentForks_EachKeepItsOwnFrames(t *testing.T) {
	// Arrange
	base := Error{TraceFrames: []StackFrame{{Name: "root"}}}
	base.AppendOuterFrames([]StackFrame{{Name: "shared"}})
	results := make([]Error, 32)
	var wg sync.WaitGroup

	// Act
	for i := range results {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			own := base
			for j := 0; j < 50; j++ {
				own.AppendOuterFrames([]StackFrame{{Name: fmt.Sprintf("g%d", i)}})
			}
			results[i] = own
		}(i)
	}
	wg.Wait()

	// Assert
	for i, r := range results {
		want := fmt.Sprintf("g%d", i)
		if len(r.TraceFrames) != 52 || r.TraceFrames[1].Name != "shared" {
			t.Fatalf("fork %d: %s", i, frameNames(r.TraceFrames))
		}
		for _, f := range r.TraceFrames[2:] {
			if f.Name != want {
				t.Fatalf("fork %d holds %q", i, f.Name)
			}
		}
	}
}
