package main

import (
	"strings"
	"testing"
)

func TestWorker_ForwardsEverythingAfterTheSeparator(t *testing.T) {
	// Arrange
	isolatedBytecodeCache(t)
	dir := writeProject(t, map[string]string{"app.gb": `module app;
import io;
export func main(list<string> args): int { io.println(args.join("|")); return 0; }
`})
	bin := buildGeblangBinary(t, false)
	cases := []struct {
		name string
		args []string
		want string
		code int
	}{
		{"limit after", []string{"--entry", "app", "--", "--max-time", "3600"}, "--max-time|3600\n", 0},
		{"geblang options after", []string{"--entry", "app", "--", "--restrict", "pure", "--grant=x", "--disable-vm", "--entry", "b", "--help"}, "--restrict|pure|--grant=x|--disable-vm|--entry|b|--help\n", 0},
		{"options on both sides", []string{"--disable-vm", "--once", "--entry", "app", "--queue", "high", "--", "--max-cpu=5"}, "--once|--queue|high|--max-cpu=5\n", 0},
		{"second separator", []string{"--entry", "app", "--", "a", "--", "b"}, "a|--|b\n", 0},
		{"nothing after", []string{"--entry", "app", "--"}, "\n", 0},
		{"limit before", []string{"--entry", "app", "--max-time", "3600", "--", "x"}, "limits are not supported; write an option of the program after --", 2},
		{"grant before", []string{"--entry", "app", "--grant", "admin"}, "restricted mode is not supported; write an option of the program after --", 2},
		{"entry only after", []string{"--", "--entry", "app"}, "specify --entry", 2},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			// Act
			out, code := runBinary(t, bin, dir, nil, append([]string{"worker"}, c.args...)...)

			// Assert
			if code != c.code || code == 0 && out != c.want || !strings.Contains(out, c.want) {
				t.Fatalf("got %q (exit %d), want %q (exit %d)", out, code, c.want, c.code)
			}
		})
	}
}
