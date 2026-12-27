// Package limits stops the process when a program reaches a limit set at launch.
package limits

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

// Kind names one limit.
type Kind int

const (
	Time Kind = iota
	CPU
	Memory
	Output
	Tasks
	Depth
	Value
	kindCount
)

const (
	// MaxDepth and MaxValue are the engine's own caps, which a limit can only lower.
	MaxDepth = 10000
	MaxValue = 1 << 30
)

type unit int

const (
	duration unit = iota
	size
	count
)

var kinds = [kindCount]struct {
	name     string
	unit     unit
	max      int64
	exitCode int
	reached  string
}{
	Time:   {name: "time", unit: duration, exitCode: 120, reached: "time"},
	CPU:    {name: "cpu", unit: duration, exitCode: 121, reached: "CPU time"},
	Memory: {name: "memory", unit: size, exitCode: 122, reached: "memory"},
	Output: {name: "output", unit: size, exitCode: 123, reached: "output"},
	Tasks:  {name: "tasks", unit: count},
	Depth:  {name: "depth", unit: count, max: MaxDepth},
	Value:  {name: "value", unit: size, max: MaxValue},
}

// Set holds a value for each limit; zero means that limit is not set.
type Set [kindCount]int64

// Names lists the limits as the manifest spells them; the flags put --max- in front.
func Names() []string {
	names := make([]string, kindCount)
	for kind := range kinds {
		names[kind] = kinds[kind].name
	}
	return names
}

// Any reports whether a limit is set.
func (s Set) Any() bool { return s != Set{} }

// Duration is the value of a time limit.
func (s Set) Duration(kind Kind) time.Duration { return time.Duration(s[kind]) }

// Tighten is the lower of s and other for every limit.
func (s Set) Tighten(other Set) Set {
	for kind, value := range other {
		if value > 0 && (s[kind] == 0 || value < s[kind]) {
			s[kind] = value
		}
	}
	return s
}

// Add sets the named limit from text, keeping a lower value already set; known is false for a name that is not a limit.
func (s *Set) Add(name, text string) (known bool, err error) {
	for kind := range kinds {
		if kinds[kind].name != name {
			continue
		}
		value, err := parse(Kind(kind), text)
		if err != nil {
			return true, err
		}
		*s = s.Tighten(only(Kind(kind), value))
		return true, nil
	}
	return false, nil
}

func only(kind Kind, value int64) Set {
	var s Set
	s[kind] = value
	return s
}

func parse(kind Kind, text string) (int64, error) {
	k := kinds[kind]
	var value int64
	want := "a whole number above 0"
	switch k.unit {
	case duration:
		want = "a duration such as 5s or 500ms"
		if d, err := time.ParseDuration(text); err == nil {
			value = int64(d)
		}
	case size:
		want = "a size such as 64K, 128M or 1G"
		value = parseSize(text)
	case count:
		if n, err := strconv.ParseInt(text, 10, 64); err == nil {
			value = n
		}
	}
	if value <= 0 {
		return 0, fmt.Errorf("expects %s, got %q", want, text)
	}
	if k.max > 0 && value > k.max {
		return 0, fmt.Errorf("can be at most %s, got %q", format(kind, k.max), text)
	}
	return value, nil
}

var sizeUnits = []struct {
	suffix string
	bytes  int64
}{{"G", 1 << 30}, {"M", 1 << 20}, {"K", 1 << 10}}

// parseSize returns 0 for text that is not a size.
func parseSize(text string) int64 {
	number, unit := strings.ToUpper(text), int64(1)
	for _, u := range sizeUnits {
		for _, suffix := range []string{u.suffix + "IB", u.suffix + "B", u.suffix} {
			if trimmed, ok := strings.CutSuffix(number, suffix); ok && unit == 1 {
				number, unit = trimmed, u.bytes
			}
		}
	}
	n, err := strconv.ParseInt(number, 10, 64)
	if err != nil || n <= 0 || n > math.MaxInt64/unit {
		return 0
	}
	return n * unit
}

// format writes a value the way parse reads it.
func format(kind Kind, value int64) string {
	switch kinds[kind].unit {
	case duration:
		return formatDuration(time.Duration(value))
	case size:
		for _, u := range sizeUnits {
			if value%u.bytes == 0 {
				return strconv.FormatInt(value/u.bytes, 10) + u.suffix
			}
		}
	}
	return strconv.FormatInt(value, 10)
}

func formatDuration(d time.Duration) string {
	text := d.String()
	if strings.HasSuffix(text, "m0s") {
		text = strings.TrimSuffix(text, "0s")
	}
	if strings.HasSuffix(text, "h0m") {
		text = strings.TrimSuffix(text, "0m")
	}
	return text
}

// Values maps the name of each limit that is set to its text.
func (s Set) Values() map[string]string {
	values := map[string]string{}
	for kind, value := range s {
		if value > 0 {
			values[kinds[kind].name] = format(Kind(kind), value)
		}
	}
	return values
}

// FromValues reads what Values wrote.
func FromValues(values map[string]string) (Set, error) {
	var s Set
	for name, text := range values {
		known, err := s.Add(name, text)
		if err == nil && !known {
			err = fmt.Errorf("is unknown")
		}
		if err != nil {
			return Set{}, fmt.Errorf("limit %s %w", name, err)
		}
	}
	return s, nil
}

// Args are the flags that give another geblang process the same limits.
func (s Set) Args() []string {
	var args []string
	for kind, value := range s {
		if value > 0 {
			args = append(args, "--max-"+kinds[kind].name, format(Kind(kind), value))
		}
	}
	return args
}

// String lists the limits that are set, for reports.
func (s Set) String() string {
	var parts []string
	for kind, value := range s {
		if value > 0 {
			parts = append(parts, kinds[kind].name+" "+format(Kind(kind), value))
		}
	}
	return strings.Join(parts, ", ")
}

// ExceededText marks a runtime binary that knows limits.
const ExceededText = " limit exceeded ("

func (s Set) exceeded(kind Kind) string {
	return kinds[kind].reached + ExceededText + format(kind, s[kind]) + ")"
}

// ExitReason says which limit in s a geblang process ended at, from its exit code.
func (s Set) ExitReason(code int) (string, bool) {
	for kind, k := range kinds {
		if k.exitCode != 0 && k.exitCode == code && s[kind] > 0 {
			return s.exceeded(Kind(kind)), true
		}
	}
	return "", false
}
