package evaluator

import (
	"math/big"
	"reflect"
	"strings"
	"testing"

	"geblang/internal/runtime"
)

func TestDBArgForBindsListsAsPostgresArrays(t *testing.T) {
	list := func(values ...runtime.Value) *runtime.List { return &runtime.List{Elements: values} }
	cases := []struct {
		value runtime.Value
		want  any
	}{
		{list(runtime.NewInt64(1), runtime.NewInt64(2)), []int64{1, 2}},
		{list(runtime.String{Value: "a"}), []string{"a"}},
		{list(runtime.Float{Value: 0.5}), []float64{0.5}},
		{list(runtime.Bool{Value: true}), []bool{true}},
		{list(runtime.Decimal{Value: big.NewRat(5, 2)}), []string{"2.5000000000"}},
		{list(), []string{}},
	}
	for _, c := range cases {
		got, err := dbArgFor("pgx", c.value)
		if err != nil || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %#v, %v; want %#v", c.value.Inspect(), got, err, c.want)
		}
	}
	for driver, want := range map[string]string{"sqlite": "with SQLite", "mysql": "with MySQL"} {
		_, err := dbArgFor(driver, list(runtime.NewInt64(1)))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: want error mentioning %q, got %v", driver, want, err)
		}
	}
	if _, err := dbArgFor("pgx", list(runtime.NewInt64(1), runtime.String{Value: "a"})); err == nil {
		t.Error("mixed element kinds must be rejected")
	}
}
