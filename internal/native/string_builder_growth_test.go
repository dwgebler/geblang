package native

import (
	"strings"
	"testing"
)

func TestGrowFor_ManySmallAppends_CopiesEachByteAboutOnce(t *testing.T) {
	var b strings.Builder
	allocated, last := 0, 0

	for range 100_000 {
		growFor(&b, 1)
		b.WriteByte('x')
		if b.Cap() != last {
			last = b.Cap()
			allocated += last
		}
	}

	if allocated > 4*b.Len() {
		t.Fatalf("building %d bytes allocated %d", b.Len(), allocated)
	}
}
