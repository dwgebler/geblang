package evaluator

import (
	"reflect"
	"testing"
)

func TestDBNormalizeQueryRespectsDialectSyntax(t *testing.T) {
	cases := []struct {
		driver, query, want string
		names               []string
	}{
		{"pgx", "select '7'::int", "select '7'::int", []string{}},
		{"pgx", "select :id::int", "select $1::int", []string{"id"}},
		{"pgx", "select ?::int, ?", "select $1::int, $2", []string{}},
		{"pgx", "select $tag$ :not ? $tag$, :x", "select $tag$ :not ? $tag$, $1", []string{"x"}},
		{"pgx", "select $$ :a $$, $1", "select $$ :a $$, $1", []string{}},
		{"pgx", "select 'C:\\', :x", "select 'C:\\', $1", []string{"x"}},
		{"pgx", "select E'it\\'s :no', :y", "select E'it\\'s :no', $1", []string{"y"}},
		{"sqlite", "select 'C:\\' as p, :x", "select 'C:\\' as p, ?", []string{"x"}},
		{"sqlite", "select 'a '':b''', :y -- :z\n", "select 'a '':b''', ? -- :z\n", []string{"y"}},
		{"sqlite", "select :a # :b", "select ? # ?", []string{"a", "b"}},
		{"mysql", "select :a # :b\n, :c", "select ? # :b\n, ?", []string{"a", "c"}},
		{"mysql", "select 'it\\'s :no', :d", "select 'it\\'s :no', ?", []string{"d"}},
		{"mysql", "select 3 as `:col`", "select 3 as `:col`", []string{}},
		{"pgx", "select data ?? 'a', data ??| ?, data ??& :keys", "select data ? 'a', data ?| $1, data ?& $2", []string{"keys"}},
		{"pgx", "select ?, 'x??y', ? -- ??\n", "select $1, 'x??y', $2 -- ??\n", []string{}},
		{"pgx", "select $$ ?? $$, ??", "select $$ ?? $$, ?", []string{}},
		{"sqlite", "select ??, ?", "select ?, ?", []string{}},
		{"mysql", "select 1 as `C:\\`, :x", "select 1 as `C:\\`, ?", []string{"x"}},
		{"mysql", "select \"a\\\":no\", :x", "select \"a\\\":no\", ?", []string{"x"}},
		{"pgx", "select a$b$, :x", "select a$b$, $1", []string{"x"}},
		{"pgx", "select x1$$ :y", "select x1$$ $1", []string{"y"}},
		{"pgx", "select $tag$ :x", "select $tag$ $1", []string{"x"}},
		{"pgx", "select $$ :x", "select $$ $1", []string{"x"}},
		{"pgx", "select 1 where s like'C:\\', :x", "select 1 where s like'C:\\', $1", []string{"x"}},
		{"pgx", "select case when false then 'x' else'C:\\' end, :x", "select case when false then 'x' else'C:\\' end, $1", []string{"x"}},
		{"pgx", "select (E'a\\'b :no'), :y", "select (E'a\\'b :no'), $1", []string{"y"}},
		{"pgx", "select e'\\':no', :y", "select e'\\':no', $1", []string{"y"}},
		{"pgx", "E'\\'', :y", "E'\\'', $1", []string{"y"}},
	}
	for _, c := range cases {
		got, names, err := dbNormalizeQuery(c.query, c.driver)
		if err != nil || got != c.want || !reflect.DeepEqual(names, c.names) {
			t.Errorf("%s %q:\n got  %q %v %v\n want %q %v", c.driver, c.query, got, names, err, c.want, c.names)
		}
	}
}
