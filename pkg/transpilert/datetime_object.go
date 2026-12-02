package transpilert

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // bundle the IANA zone DB so named zones match the interpreter
)

// The OO datetime surface mirrors internal/native: three opaque handles over
// Go's time package. Instant stores Unix seconds, Duration stores seconds, Zone
// stores an IANA name. Methods are byte-identical to the interpreter's
// DateTimeInstantMethod / DateTimeDurationMethod / DateTimeZoneMethod (UTC base,
// strftime layouts, ISO weekday for .weekday()). Dicts insert keys sorted so the
// nil-Order interpreter dicts render identically.

// DateTimeInstant is the handle for datetime.Instant: Unix seconds plus Nanos in [0, 1e9).
type DateTimeInstant struct {
	Unix  int64
	Nanos int64
}

// DateTimeDuration is the handle for datetime.Duration, in the same floored seconds-plus-nanos form.
type DateTimeDuration struct {
	Seconds int64
	Nanos   int64
}

// DateTimeZone is the handle for datetime.Zone.
type DateTimeZone struct{ Name string }

func dtNormalize(seconds, nanos int64) (int64, int64) {
	seconds += nanos / 1_000_000_000
	nanos %= 1_000_000_000
	if nanos < 0 {
		nanos += 1_000_000_000
		seconds--
	}
	return seconds, nanos
}

func dtFormatSecondsNanos(seconds, nanos int64) string {
	if nanos == 0 {
		return strconv.FormatInt(seconds, 10)
	}
	sign := ""
	if seconds < 0 {
		sign = "-"
		seconds = -(seconds + 1)
		nanos = 1_000_000_000 - nanos
	}
	return sign + strconv.FormatInt(seconds, 10) + "." + strings.TrimRight(fmt.Sprintf("%09d", nanos), "0")
}

func (i DateTimeInstant) time() time.Time { return time.Unix(i.Unix, i.Nanos).UTC() }

func dtInstantFromTime(t time.Time) DateTimeInstant {
	return DateTimeInstant{Unix: t.Unix(), Nanos: int64(t.Nanosecond())}
}

func (i DateTimeInstant) plus(seconds, nanos int64) DateTimeInstant {
	s, n := dtNormalize(i.Unix+seconds, i.Nanos+nanos)
	return DateTimeInstant{Unix: s, Nanos: n}
}

func dtDuration(seconds, nanos int64) DateTimeDuration {
	s, n := dtNormalize(seconds, nanos)
	return DateTimeDuration{Seconds: s, Nanos: n}
}

func (d DateTimeDuration) magnitude() (bool, int64, int64) {
	if d.Seconds >= 0 {
		return false, d.Seconds, d.Nanos
	}
	if d.Nanos == 0 {
		return true, -d.Seconds, 0
	}
	return true, -(d.Seconds + 1), 1_000_000_000 - d.Nanos
}

func dtSigned(negative bool, value int64) int64 {
	if negative {
		return -value
	}
	return value
}

// NewDateTimeInstant backs datetime.Instant(...): 0 args (now), 1 arg
// (unix int / RFC3339 string / Instant copy), or 3-6 calendar ints (UTC).
func NewDateTimeInstant(args ...any) DateTimeInstant {
	switch len(args) {
	case 0:
		return DateTimeInstant{Unix: time.Now().Unix()}
	case 1:
		switch v := args[0].(type) {
		case DateTimeInstant:
			return v
		case int64:
			return DateTimeInstant{Unix: v}
		case int:
			return DateTimeInstant{Unix: int64(v)}
		case string:
			parsed, err := time.Parse(time.RFC3339Nano, v)
			if err != nil {
				panic(dtErr("datetime.Instant: " + err.Error()))
			}
			return dtInstantFromTime(parsed)
		default:
			panic(dtErr("datetime.Instant expects int, string, or datetime.Instant"))
		}
	case 3, 4, 5, 6:
		ints := make([]int64, 6)
		for i, a := range args {
			ints[i] = dtAsInt64(a, "datetime.Instant calendar arguments must be int")
		}
		t := time.Date(int(ints[0]), time.Month(ints[1]), int(ints[2]), int(ints[3]), int(ints[4]), int(ints[5]), 0, time.UTC)
		return DateTimeInstant{Unix: t.Unix()}
	default:
		panic(dtErr("datetime.Instant expects 0 args (now), 1 (unix/string/Instant), or 3-6 (year, month, day[, hour, minute, second])"))
	}
}

// NewDateTimeInstantNow backs datetime.nowInstant().
func NewDateTimeInstantNow() DateTimeInstant { return DateTimeInstant{Unix: time.Now().Unix()} }

// DateTimeFromUnixMillis backs datetime.fromUnixMillis(ms).
func DateTimeFromUnixMillis(ms int64) DateTimeInstant {
	return DateTimeInstant{}.plus(ms/1000, (ms%1000)*1_000_000)
}

// DateTimeFromUnixNanos backs datetime.fromUnixNanos(ns).
func DateTimeFromUnixNanos(ns int64) DateTimeInstant { return DateTimeInstant{}.plus(0, ns) }

// NewDateTimeDuration backs datetime.Duration(seconds).
func NewDateTimeDuration(seconds int64) DateTimeDuration { return DateTimeDuration{Seconds: seconds} }

// NewDateTimeZone backs datetime.Zone(name); an unknown zone panics.
func NewDateTimeZone(name string) DateTimeZone {
	if _, err := time.LoadLocation(name); err != nil {
		panic(dtErr("datetime.Zone: " + err.Error()))
	}
	return DateTimeZone{Name: name}
}

func dtAsInt64(v any, msg string) int64 {
	switch n := v.(type) {
	case int64:
		return n
	case int:
		return int64(n)
	default:
		panic(dtErr(msg))
	}
}

// --- Instant methods ---

func (i DateTimeInstant) Copy() DateTimeInstant { return i }

func (i DateTimeInstant) Unix_() int64 { return i.Unix }

func (i DateTimeInstant) ToUnixMillis() int64 { return i.Unix*1000 + i.Nanos/1_000_000 }

func (i DateTimeInstant) ToUnixNanos() int64 { return i.Unix*1_000_000_000 + i.Nanos }

func (i DateTimeInstant) ToString() string { return i.time().Format(time.RFC3339Nano) }

func (i DateTimeInstant) FormatHTTP() string { return i.time().Format(httpTimeFormat) }

func (i DateTimeInstant) Format(layout string) string {
	return i.time().Format(resolveDateLayout(layout))
}

func (i DateTimeInstant) ToLocal(zone any) string {
	loc := dtLocation(zone, "datetime.Instant.toLocal")
	return i.time().In(loc).Format(time.RFC3339Nano)
}

func (i DateTimeInstant) Add(d DateTimeDuration) DateTimeInstant { return i.plus(d.Seconds, d.Nanos) }

func (i DateTimeInstant) AddSeconds(seconds int64) DateTimeInstant { return i.plus(seconds, 0) }

func (i DateTimeInstant) AddDays(days int64) DateTimeInstant {
	return dtInstantFromTime(i.time().AddDate(0, 0, int(days)))
}

func (i DateTimeInstant) AddMonths(months int64) DateTimeInstant {
	return dtInstantFromTime(i.time().AddDate(0, int(months), 0))
}

func (i DateTimeInstant) AddYears(years int64) DateTimeInstant {
	return dtInstantFromTime(i.time().AddDate(int(years), 0, 0))
}

// Diff returns the absolute span between two instants as a Duration.
func (i DateTimeInstant) Diff(other DateTimeInstant) DateTimeDuration {
	return dtDuration(other.Unix-i.Unix, other.Nanos-i.Nanos).Abs()
}

func (i DateTimeInstant) Sub(d DateTimeDuration) DateTimeInstant { return i.plus(-d.Seconds, -d.Nanos) }

func (i DateTimeInstant) IsBefore(other DateTimeInstant) bool {
	return i.Unix < other.Unix || (i.Unix == other.Unix && i.Nanos < other.Nanos)
}

func (i DateTimeInstant) IsAfter(other DateTimeInstant) bool { return other.IsBefore(i) }

func (i DateTimeInstant) Equals(other DateTimeInstant) bool { return i == other }

func (i DateTimeInstant) InZone(zone any) *OrderedDict[string, any] {
	loc := dtLocation(zone, "datetime.Instant.inZone")
	return timePartsDict(i.time().In(loc), loc.String(), i.Nanos)
}

func (i DateTimeInstant) Parts() *OrderedDict[string, any] {
	return timePartsDict(i.time(), "", i.Nanos)
}

func (i DateTimeInstant) Year() int64   { return int64(i.time().Year()) }
func (i DateTimeInstant) Month() int64  { return int64(i.time().Month()) }
func (i DateTimeInstant) Day() int64    { return int64(i.time().Day()) }
func (i DateTimeInstant) Hour() int64   { return int64(i.time().Hour()) }
func (i DateTimeInstant) Minute() int64 { return int64(i.time().Minute()) }
func (i DateTimeInstant) Second() int64 { return int64(i.time().Second()) }

// Weekday returns ISO weekday: 1 (Monday) through 7 (Sunday).
func (i DateTimeInstant) Weekday() int64 {
	wd := int(i.time().Weekday())
	if wd == 0 {
		return 7
	}
	return int64(wd)
}

func (i DateTimeInstant) DayOfYear() int64 { return int64(i.time().YearDay()) }

func (i DateTimeInstant) IsWeekend() bool {
	wd := i.time().Weekday()
	return wd == time.Saturday || wd == time.Sunday
}

// --- Duration methods ---

func (d DateTimeDuration) Seconds_() int64 {
	neg, s, _ := d.magnitude()
	return dtSigned(neg, s)
}

func (d DateTimeDuration) InMillis() int64 {
	neg, s, n := d.magnitude()
	return dtSigned(neg, s*1000+n/1_000_000)
}

func (d DateTimeDuration) InNanos() int64 {
	neg, s, n := d.magnitude()
	return dtSigned(neg, s*1_000_000_000+n)
}

func (d DateTimeDuration) Abs() DateTimeDuration {
	_, s, n := d.magnitude()
	return DateTimeDuration{Seconds: s, Nanos: n}
}

func (d DateTimeDuration) Negate() DateTimeDuration { return dtDuration(-d.Seconds, -d.Nanos) }

func (d DateTimeDuration) Add(other DateTimeDuration) DateTimeDuration {
	return dtDuration(d.Seconds+other.Seconds, d.Nanos+other.Nanos)
}

func (d DateTimeDuration) Sub(other DateTimeDuration) DateTimeDuration {
	return dtDuration(d.Seconds-other.Seconds, d.Nanos-other.Nanos)
}

func (d DateTimeDuration) ToDict() *OrderedDict[string, int64] {
	_, seconds, nanos := d.magnitude()
	out := NewOrderedDict[string, int64]()
	out.Set("days", seconds/86400)
	seconds %= 86400
	out.Set("hours", seconds/3600)
	seconds %= 3600
	out.Set("minutes", seconds/60)
	if nanos != 0 {
		out.Set("nanos", nanos)
	}
	out.Set("seconds", seconds%60)
	return out
}

func (d DateTimeDuration) ToString() string { return dtFormatSecondsNanos(d.Seconds, d.Nanos) + "s" }

// --- Zone methods ---

func (z DateTimeZone) Name_() string { return z.Name }

func (z DateTimeZone) ToString() string { return z.Name }

func (z DateTimeZone) Offset() int64 {
	loc, err := time.LoadLocation(z.Name)
	if err != nil {
		panic(dtErr("datetime.Zone.offset: " + err.Error()))
	}
	_, offset := time.Now().In(loc).Zone()
	return int64(offset)
}

func (z DateTimeZone) OffsetAt(i DateTimeInstant) int64 {
	loc, err := time.LoadLocation(z.Name)
	if err != nil {
		panic(dtErr("datetime.Zone.offsetAt: " + err.Error()))
	}
	_, offset := i.time().In(loc).Zone()
	return int64(offset)
}

// dtLocation resolves a zone argument (string or DateTimeZone) to a *Location.
func dtLocation(zone any, label string) *time.Location {
	var name string
	switch z := zone.(type) {
	case string:
		name = z
	case DateTimeZone:
		name = z.Name
	default:
		panic(dtErr(label + ": timezone must be string or datetime.Zone"))
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		panic(dtErr(label + ": " + err.Error()))
	}
	return loc
}

// timePartsDict mirrors the interpreter's timePartsDictWithZone: keys inserted
// sorted (the interpreter's nil-Order dict renders alphabetically); a non-empty
// zone adds the "zone" key (inZone), parts omits it.
func timePartsDict(t time.Time, zone string, nanos int64) *OrderedDict[string, any] {
	parts := map[string]any{
		"timestamp": int64(t.Unix()),
		"year":      int64(t.Year()),
		"month":     int64(t.Month()),
		"day":       int64(t.Day()),
		"hour":      int64(t.Hour()),
		"minute":    int64(t.Minute()),
		"second":    int64(t.Second()),
		"weekday":   int64(t.Weekday()),
	}
	if zone != "" {
		parts["zone"] = zone
	}
	if nanos != 0 {
		parts["nanos"] = nanos
	}
	keys := make([]string, 0, len(parts))
	for k := range parts {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	d := NewOrderedDict[string, any]()
	for _, k := range keys {
		d.Set(k, parts[k])
	}
	return d
}
