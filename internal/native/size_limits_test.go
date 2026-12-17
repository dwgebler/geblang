package native

import (
	"math/big"
	"strings"
	"testing"

	"geblang/internal/runtime"
)

func TestTemplateRender_OutputBeyondLimit_RaisesValueError(t *testing.T) {
	saved := templateOutputLimit
	templateOutputLimit = 16
	defer func() { templateOutputLimit = saved }()
	r := NewRegistry()
	registerTemplate(r)

	_, overErr := r.Call("template", "renderString", []runtime.Value{runtime.String{Value: "{{range 20}}x{{end}}"}, runtime.NewDict()})
	under, underErr := r.Call("template", "renderString", []runtime.Value{runtime.String{Value: "{{range 16}}x{{end}}"}, runtime.NewDict()})

	if overErr == nil || overErr.Error() != "template.renderString: result exceeds 1 GiB" || runtime.RecoverableErrorClass(overErr) != "ValueError" {
		t.Fatalf("over limit: got %v", overErr)
	}
	if underErr != nil || under.(runtime.String).Value != strings.Repeat("x", 16) {
		t.Fatalf("at limit: got %v, %v", under, underErr)
	}
}

func TestCheckPowBits_ResultAtLimit_IsAllowed(t *testing.T) {
	two := big.NewInt(2)

	atLimit := CheckPowBits(two, big.NewInt(MaxIntBits-1))
	overLimit := CheckPowBits(two, big.NewInt(MaxIntBits))

	if atLimit != nil || overLimit == nil {
		t.Fatalf("at limit: %v, over limit: %v", atLimit, overLimit)
	}
}

func TestCheckRangeList_CountAtLimit_IsAllowed(t *testing.T) {
	limit := big.NewInt(MaxValueBytes / ListSlotBytes)
	one := big.NewInt(1)

	inclusive := CheckRangeList("range", one, limit, one, false)
	exclusive := CheckRangeList("zrange", big.NewInt(0), limit, one, true)
	over := CheckRangeList("range", big.NewInt(0), limit, one, false)

	if inclusive != nil || exclusive != nil || over == nil {
		t.Fatalf("inclusive: %v, exclusive: %v, over: %v", inclusive, exclusive, over)
	}
}
