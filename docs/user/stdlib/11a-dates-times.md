# Dates and times

<!-- docsite:split-from 11-math-datetime.md -->

Three modules deal with time, and each answers a different question.

| You want to | Use |
|---|---|
| Work with dates, times of day and time zones | [`datetime`](#datetime) |
| Read or write a date as text | [Parsing and formatting](#parsing-and-formatting) |
| Add days, or find the difference between dates | [The `Instant` object](#the-instant-object) |
| Add months, or repeat something on a calendar | [Calendar periods](#calendar-periods-and-recurrence) |
| Measure how long something takes | [`time`](#time---elapsed-durations) |
| Find when a cron schedule next runs | [`cron`](#cron---schedule-expressions-160) |

To run code on a schedule, see
[Timer, Ticker and Interval](05-async.md#scheduling-timer-ticker-interval).

## Datetime

```gb
import datetime;
```

The `datetime` module offers two ways to work with a moment in time:

- **`Instant`** - the canonical datetime object. It is immutable: every
  operation returns a new `Instant`, never mutating in place. Construct one
  directly with `datetime.Instant(...)` (see below), then format it, shift it
  into a timezone, read its parts, do arithmetic, or compare it. This is the
  representation to reach for in most code.
- **Unix seconds** (`int`) - a raw integer timestamp. Lightweight and
  interoperable. The module-level functions (`datetime.make`, `datetime.parse`,
  `datetime.addDays`, `datetime.diff`, ...) take and return Unix seconds, which
  is handy when you are passing a timestamp through storage or an API boundary.

The two are interchangeable: `instant.unix()` gives the Unix seconds, and
`datetime.Instant(unixSeconds)` wraps an integer back into an `Instant`. Both
representations are exact to the second. Sub-second precision is not currently
supported.

### Current time

```gb
import datetime;
import io;

let ts = datetime.nowUnix();             # int: current Unix seconds
let parts = datetime.now();              # dict with year, month, day, etc.
let instant = datetime.Instant();        # Instant object for the current moment
let same = datetime.nowInstant();        # equivalent to datetime.Instant()

io.println(ts);
io.println(parts["year"]);
io.println(instant.formatRFC3339());
```

`datetime.now()` returns a dict with these keys:

| Key | Type | Meaning |
|---|---|---|
| `timestamp` | int | Unix seconds |
| `year` | int | Full year, e.g. 2025 |
| `month` | int | 1-12 |
| `day` | int | 1-31 |
| `hour` | int | 0-23 |
| `minute` | int | 0-59 |
| `second` | int | 0-59 |
| `weekday` | int | 0 (Sunday) - 6 (Saturday) |
| `zone` | string | IANA timezone name (`"UTC"` by default) |

### Timezone-aware now

`datetime.now(zoneName)` returns the same parts dict shifted into the
given IANA timezone (e.g. `"Europe/London"`, `"America/New_York"`,
`"Asia/Tokyo"`). The `zone` key reflects the requested timezone:

```gb
let london = datetime.now("Europe/London");
io.println("${london["hour"]} ${london["zone"]}");
```

### Parts at a specific timezone for a known unix timestamp

`datetime.partsInZone(unixSeconds, zoneName)` is the equivalent
constructor when you already have a Unix timestamp:

```gb
let parts = datetime.partsInZone(1700000000, "America/New_York");
io.println(parts["hour"]);   # 17 (5pm EST)
```

### HTTP-date / RFC1123 formatting

`datetime.formatHTTP(unixSeconds)` produces an RFC1123 GMT timestamp
suitable for HTTP headers (`Last-Modified`, `Date`, `Expires`,
`Set-Cookie expires=`):

```gb
io.println(datetime.formatHTTP(1700000000));
# Tue, 14 Nov 2023 22:13:20 GMT
```

### Constructing an `Instant`

`datetime.Instant(...)` is overloaded; it is the one entry point for building a
datetime object, in the style of a constructor:

```gb
let now      = datetime.Instant();                    # current moment
let cal      = datetime.Instant(2025, 12, 25);        # year, month, day (UTC midnight)
let calTime  = datetime.Instant(2025, 12, 25, 9, 30); # ... + hour, minute (second optional)
let fromUnix = datetime.Instant(1735128600);          # from Unix seconds
let fromStr  = datetime.Instant("2025-12-25T09:30:00Z");  # from an RFC3339 string
let copy     = datetime.Instant(now);                 # copy of another Instant
let fromMs   = datetime.fromUnixMillis(1735119000250);   # from Unix milliseconds
let fromNs   = datetime.fromUnixNanos(1735119000250000000);  # from Unix nanoseconds
```

The calendar-component form (3 to 6 ints: `year, month, day`, optionally
followed by `hour`, `minute` and `second`) is interpreted in **UTC**.
Out-of-range components roll into adjacent months, days, or years rather than
being rejected or clamped. Month 13 becomes January of the next year; day 0
is the last day of the previous month. Excess days continue into the next
month, and excess hours, minutes, and seconds carry into larger units.
`datetime.make` applies the same rules.

<!-- doctest:run -->
```gb
import datetime;
import io;

io.println(datetime.Instant(2024, 13, 1).formatRFC3339());
io.println(datetime.Instant(2025, 2, 31).formatRFC3339());
io.println(datetime.Instant(2025, 3, 0).formatRFC3339());
io.println(datetime.Instant(2025, 1, 1, 25, 0, 0).formatRFC3339());
io.println(datetime.unix(datetime.make(2025, 2, 31)));
```

```text
2025-01-01T00:00:00Z
2025-03-03T00:00:00Z
2025-02-28T00:00:00Z
2025-01-02T01:00:00Z
2025-03-03T00:00:00Z
```

Because an `Instant` is immutable, passing one to `datetime.Instant(other)`
simply returns an equal `Instant`. The same is available as a method:

```gb
let snapshot = original.copy();
```

### Constructing a Unix timestamp

When you want a raw `int` instead of an object, `datetime.make(year, month,
day)` or `datetime.make(year, month, day, hour, minute, second)` builds a Unix
timestamp from components (UTC, same normalization as `Instant`):

```gb
let ts = datetime.make(2025, 12, 25);            # midnight UTC
let ts2 = datetime.make(2025, 12, 25, 9, 30, 0); # 09:30 UTC
```

`datetime.unix(seconds)` converts a Unix timestamp to an RFC3339 string:

```gb
io.println(datetime.unix(0));   # 1970-01-01T00:00:00Z
```

`datetime.Duration(seconds)` wraps a number of seconds as a `Duration` object:

```gb
let oneDay = datetime.Duration(86400);
let oneHour = datetime.Duration(3600);
```

`datetime.Zone(name)` creates a `Zone` object from an IANA timezone name:

```gb
let london = datetime.Zone("Europe/London");
let tokyo  = datetime.Zone("Asia/Tokyo");
```

### Parsing and formatting

`datetime.parse(s)` parses an RFC3339 string and returns Unix seconds.
A second argument supplies a custom layout (see the layout forms below);
`datetime.parseRFC3339(s)` is the RFC3339-only equivalent:

```gb
let ts  = datetime.parse("2025-06-01T12:00:00Z");
let ts2 = datetime.parseRFC3339("2025-06-01T12:00:00Z");
let ts3 = datetime.parse("2025-06-01 12:00", "%Y-%m-%d %H:%M");
let ts4 = datetime.parse("2025-06-01", "date");
```

`datetime.format(unixSeconds, layout)` formats a timestamp. The `layout`
argument accepts three forms:

- **strftime tokens** when it contains `%` (e.g. `%Y-%m-%d`). Supported:
  `%Y %y %m %d %H %I %M %S %p %A %a %B %b %j %z %Z %%`.
- **a preset name**: `iso` (RFC3339), `date`, `time`, `datetime`, `http`.
- **a Go reference-time layout** otherwise (`2006-01-02T15:04:05Z07:00`),
  for full back-compatibility.

```gb
io.println(datetime.format(ts, "%Y-%m-%d"));             # 2025-06-01  (strftime)
io.println(datetime.format(ts, "%a %b %d %H:%M"));       # Sun Jun 01 12:00
io.println(datetime.format(ts, "datetime"));             # 2025-06-01 12:00:00  (preset)
io.println(datetime.format(ts, "2006-01-02"));           # 2025-06-01  (Go layout)
io.println(datetime.format(ts, "Jan 2, 2006"));          # Jun 1, 2025
```

The same three layout forms apply anywhere a layout is taken, including
`Instant.format(layout)`.

Convenience formatters:

```gb
io.println(datetime.formatRFC3339(ts));  # 2025-06-01T12:00:00Z
io.println(datetime.formatDate(ts));     # 2025-06-01
io.println(datetime.formatTime(ts));     # 12:00:00
```

`datetime.toUtc(ts)` and `datetime.toLocal(ts, tz)` format to RFC3339, with
`toLocal` converting to the given timezone:

```gb
let tokyo = "Asia/Tokyo";
io.println(datetime.toLocal(ts, tokyo));   # 2025-06-01T21:00:00+09:00
io.println(datetime.toUtc(ts));            # 2025-06-01T12:00:00Z
```

The timezone can be a string name or a `datetime.Zone` object.

### Arithmetic with Unix seconds

All arithmetic functions take and return Unix timestamps (`int`):

```gb
let now = datetime.nowUnix();
let tomorrow  = datetime.addDays(now, 1);
let nextMonth = datetime.addMonths(now, 1);
let nextYear  = datetime.addYears(now, 1);
let inOneHour = datetime.addSeconds(now, 3600);
```

`datetime.diff(start, end)` returns a dict:

```gb
let start = datetime.make(2025, 1, 1);
let end   = datetime.make(2025, 6, 15);
let d = datetime.diff(start, end);

io.println(d["days"]);     # 165
io.println(d["hours"]);    # 0
io.println(d["minutes"]);  # 0
io.println(d["seconds"]);  # 0
```

The `diff` result is always non-negative; the order of arguments does not
matter.

### The `Instant` object

`Instant` is the canonical datetime object (construct it with
`datetime.Instant(...)`, above). It is **immutable**: arithmetic and conversion
methods always return a new `Instant` or a plain value, never mutating the
receiver. That makes instants safe to share and lets calls chain cleanly:

```gb
let appt = datetime.Instant()
    .addDays(7)
    .addSeconds(3600);

io.println(appt.formatRFC3339());   # one week and one hour from now
io.println(appt.unix());            # as Unix seconds
```

Use `.copy()` when you want an explicit, independent copy of an instant
(equivalent to `datetime.Instant(other)`):

```gb
let snapshot = appt.copy();
```

`dir` lists the full method surface of any instant:

```gb
io.println("${dir(datetime.Instant(0))}");
# ["add", "addDays", "addMonths", "addSeconds", "addYears", "copy", "day",
# "dayOfYear", "diff", "equals", "format", "formatHTTP", "formatRFC3339",
# "hour", "inZone", "isAfter", "isBefore", "isWeekend", "minute", "month",
# "parts", "second", "sub", "toLocal", "toString", "toUnix", "toUnixMillis",
# "toUnixNanos", "toUtc", "unix", "weekday", "year"]
```

**Formatting methods:**

```gb
let i = datetime.Instant("2025-12-25T09:30:00Z");

i.toString();           # "2025-12-25T09:30:00Z"  (same as formatRFC3339)
i.formatRFC3339();      # "2025-12-25T09:30:00Z"
i.formatHTTP();         # "Thu, 25 Dec 2025 09:30:00 GMT"  (RFC1123 GMT)
i.toUtc();              # "2025-12-25T09:30:00Z"
i.format("Jan 2, 2006 15:04");          # "Dec 25, 2025 09:30"
i.toLocal("America/New_York");          # "2025-12-25T04:30:00-05:00"
```

`format` accepts the same three layout forms as `datetime.format` (strftime
tokens, a preset name, or a Go reference-time layout).

**Arithmetic methods** (the instant is immutable, so each returns a new
`Instant` and leaves the receiver unchanged):

```gb
i.add(datetime.Duration(3600));   # add one hour
i.addSeconds(3600);               # same
i.addDays(1);
i.addMonths(1);
i.addYears(1);
```

`addMonths` and `addYears` keep the day of the month and let an impossible
date roll over into the next month: 31 January plus one month is 3 March
(31 February normalised), and 29 February 2024 plus one year is 1 March 2025.
The Unix-seconds `datetime.addMonths` and `addYears` behave the same way. To
stay at the end of the shorter month instead (31 January plus one month is
28 February), use `datetime.period.Period`, described under
[Calendar periods and recurrence](#calendar-periods-and-recurrence).

**Unix accessors:**

```gb
i.unix();          # int: Unix seconds (toUnix() is an alias)
i.toUnixMillis();  # int: Unix milliseconds
i.toUnixNanos();   # int: Unix nanoseconds
```

**Part accessors** read individual UTC fields directly, without indexing a
dict. `weekday()` follows ISO 8601 (1 = Monday .. 7 = Sunday):

```gb
i.year();        # 2025
i.month();       # 12  (1-12)
i.day();         # 25
i.hour();        # 9
i.minute();      # 30
i.second();      # 0
i.weekday();     # 4  (Thursday, ISO 1=Mon..7=Sun)
i.dayOfYear();   # 359
i.isWeekend();   # false
i.parts();       # dict with year, month, day, hour, minute, second, weekday, timestamp
i.inZone("America/New_York");                 # parts dict shifted into the zone
i.inZone(datetime.Zone("America/New_York"));  # ... a Zone object works too
```

**Comparison** methods return `bool`; `diff` returns an absolute `Duration`:

```gb
a.isBefore(b);   # bool
a.isAfter(b);    # bool
a.equals(b);     # bool
a.diff(b);       # Duration (absolute difference)
a.sub(datetime.Duration(3600));   # Instant one hour earlier
```

Full chained example - schedule a reminder for 9 AM next Monday:

```gb
import datetime;
import io;

func nextMonday(datetime.Instant from): datetime.Instant {
    let parts = from.parts();
    let daysUntilMonday = (8 - parts["weekday"]) % 7;
    if (daysUntilMonday == 0) {
        daysUntilMonday = 7;
    }
    return from.addDays(daysUntilMonday)
        .add(datetime.Duration(9 * 3600 - (parts["hour"] * 3600 + parts["minute"] * 60 + parts["second"])));
}

let reminder = nextMonday(datetime.Instant());
io.println(reminder.formatRFC3339());
```

### Fractions of a second

An `Instant` and a `Duration` keep fractions of a second down to the
nanosecond. A fraction comes from an RFC 3339 string that has one, from
`datetime.fromUnixMillis` or `datetime.fromUnixNanos`, from database
timestamp columns, and from arithmetic on such values. `datetime.Instant()`
and `nowInstant()` give the current time in whole seconds, and every
whole-second value prints exactly as it always has.

<!-- doctest:run -->
```gb
import datetime;
import io;

let start = datetime.Instant("2026-01-31T10:20:30.125Z");
let end = datetime.fromUnixMillis(start.toUnixMillis() + 1500);
let took = start.diff(end);

io.println(end);
io.println([end]);
io.println([start.unix(), start.toUnixMillis()]);
io.println([took.toString(), took.inMillis(), took.seconds()]);
```

```text
2026-01-31T10:20:31.625Z
[<datetime.Instant 1769854831.625>]
[1769854830, 1769854830125]
["1.5s", 1500, 1]
```

- `unix()` and `toUnix()` give whole seconds, rounding a fraction down;
  `toUnixMillis()` and `toUnixNanos()` include it.
- `toString()`, `formatRFC3339()` and `toLocal()` add the fraction, with
  trailing zeros trimmed, only when there is one.
- Comparisons (`isBefore`, `isAfter`, `equals`, `==`) and `diff`, `add` and
  `sub` are exact.
- On a `Duration`, `seconds()`, `inSeconds()` and `inMillis()` truncate
  toward zero, and `inNanos()` is exact.
- `parts()`, `inZone()` and `Duration.toDict()` add a `nanos` entry only
  when there is a fraction.

### Instants as text

Wherever an `Instant` becomes text, it is its RFC 3339 form:
interpolation (`"${instant}"`), `instant as string`, `io.println(instant)`,
and template output. A `Duration` becomes its `toString()` form, such as
`90s`. Inside a printed list or dict, values keep their inspection form
(`<datetime.Instant 1769854830.5>`), which shows the exact Unix value.

`json.stringify`, `yaml.stringify` and `toml.stringify` write an `Instant`
as its RFC 3339 string, and `parseAs` turns such a string back into an
`Instant` for a field or constructor parameter declared `datetime.Instant`.
A `Duration` cannot be serialised; store `inMillis()` or `toString()`
instead.

### The `Duration` class

`datetime.Duration(seconds)` wraps a number of seconds. Use it with
`Instant.add()` for semantic arithmetic.

```gb
let d = datetime.Duration(90061);   # 1 day + 1 hour + 1 minute + 1 second

io.println(d.seconds());    # 90061  (inSeconds() is an alias)
io.println(d.inMillis());   # 90061000
io.println(d.inNanos());    # 90061000000000
io.println(d.toString());   # "90061s"

let parts = d.toDict();
io.println(parts["days"]);     # 1
io.println(parts["hours"]);    # 1
io.println(parts["minutes"]);  # 1
io.println(parts["seconds"]);  # 1
```

Durations support arithmetic, each returning a new `Duration`:

```gb
datetime.Duration(60).add(datetime.Duration(30));   # 90s
datetime.Duration(60).sub(datetime.Duration(30));   # 30s
datetime.Duration(-90).abs();                        # 90s
datetime.Duration(90).negate();                      # -90s
```

**Predefined durations** using `datetime.Duration`:

```gb
let oneMinute = datetime.Duration(60);
let oneHour   = datetime.Duration(3600);
let oneDay    = datetime.Duration(86400);
let oneWeek   = datetime.Duration(604800);
```

### The `Zone` class

`datetime.Zone(name)` validates and wraps an IANA timezone identifier:

```gb
let tz = datetime.Zone("America/Los_Angeles");

io.println(tz.name());           # "America/Los_Angeles"
io.println(tz.toString());       # "America/Los_Angeles"
io.println(tz.offset());         # current offset in seconds (accounts for DST now)

let now = datetime.Instant();
let offset = tz.offsetAt(now);   # offset in seconds, e.g. -28800 (UTC-8)
io.println(offset / 3600);       # -8.0 (`/` gives a decimal; `//` gives the int -8)
```

`Zone.offset()` is the offset at the current moment; `Zone.offsetAt(instant)`
is the offset at a specific instant.

`Zone.offsetAt(instant)` returns the UTC offset in seconds at the given instant
(accounts for DST):

```gb
let summerTs = datetime.Instant("2025-07-01T00:00:00Z");
let winterTs = datetime.Instant("2025-01-01T00:00:00Z");
let la = datetime.Zone("America/Los_Angeles");

io.println(la.offsetAt(summerTs) // 3600);   # -7  (PDT)
io.println(la.offsetAt(winterTs) // 3600);   # -8  (PST)
```

### Labels

```gb
io.println(datetime.weekdayName(0));   # Sunday  (0=Sunday, 1=Monday, ...)
io.println(datetime.weekdayName(1));   # Monday
io.println(datetime.monthName(1));     # January
io.println(datetime.monthName(12));    # December
```

Pull the day name from a timestamp:

```gb
let parts = datetime.now();
io.println(datetime.weekdayName(parts["weekday"]));
io.println(datetime.monthName(parts["month"]));
```

### Sleeping

`datetime.sleep(ms)` pauses execution for the given number of milliseconds:

```gb
datetime.sleep(1000);   # wait 1 second
```

### Complete example

```gb
import datetime;
import io;

# Build a human-readable countdown to a deadline
func countdown(string deadline): string {
    let target = datetime.Instant(deadline);
    let now    = datetime.Instant();
    let diff   = now.diff(target);
    let parts  = diff.toDict();

    if (parts["days"] > 0) {
        return "${parts["days"]} days, ${parts["hours"]} hours";
    }
    if (parts["hours"] > 0) {
        return "${parts["hours"]} hours, ${parts["minutes"]} minutes";
    }
    return "${parts["minutes"]} minutes";
}

io.println(countdown("2026-01-01T00:00:00Z"));
```

---

### Calendar periods and recurrence

Import `datetime.period` as a separate source module:

```gb
import datetime;
import datetime.period as period;
import io;

let lastJanuary = datetime.Instant(2024, 1, 31, 9, 0, 0);
io.println(period.Period(0, 1).addTo(lastJanuary).formatRFC3339());
```

`Period(years = 0, months = 0, days = 0)` adds calendar fields in that order
in the requested IANA zone (UTC by default). Years and months clamp dates at
the end of a shorter target month: 31 January 2025 plus one month becomes
28 February. In contrast, `Instant.addMonths` and `addYears` carry excess
days into the following month, so `datetime.Instant(2025, 1, 31).addMonths(1)` becomes
3 March. A calendar day
can last 23 or 25 hours across daylight saving transitions. A nonexistent
local time resolves to the first valid instant after the gap; a repeated time
uses the earlier occurrence.

`Recurrence(start, frequency, opts = {})` describes a daily, weekly, monthly,
or yearly wall-time schedule. `opts` accepts positive `interval` (default 1),
`zone` (default UTC), positive total `count`, inclusive `until` Instant, and
`weekdays` for weekly rules (unique ISO weekday integers 1-7). The start is
the first occurrence when it matches the rule. Monthly and yearly schedules
skip invalid dates rather than clamping them.

`occurrences(limit)` lazily yields at most a positive number of Instants.
`between(from, to, limit)` yields only those in the half-open interval
`[from, to)`. Both require a positive safety limit.

```gb
let schedule = period.Recurrence(
    datetime.Instant(2024, 1, 31, 9, 0, 0),
    "monthly",
    {"count": 3, "zone": "Europe/London"}
);
for (instant in schedule.occurrences(3)) {
    io.println(instant.formatRFC3339());
}
```

`isBusinessDay(instant, zone = "UTC", holidays = [])` checks Monday-Friday
outside the specified local holiday dates. Holidays are strict `YYYY-MM-DD`
strings. `addBusinessDays(instant, count, zone = "UTC", holidays = [])` moves
forward or backward by business days while retaining local time of day. Zero
returns the original Instant.

## Time - Elapsed durations

```gb
import time;
```

The `time` module exposes simple monotonic-style timing primitives for
measuring elapsed wall-clock durations, throttling, debouncing and
blocking sleeps. It is distinct from `datetime`, which models
calendar-aware moments in time.

Reach for `time` when you want to time how long something took, profile
a block, throttle a loop, or pause execution synchronously. Reach for
`datetime` when you need a zone-aware timestamp or a formatted date.

### Functions

| Function | Returns | Description |
|----------|---------|-------------|
| `time.now()` | `int` | Wall-clock milliseconds since the Unix epoch. Good for timestamps; can jump backwards on clock correction, so do not use it to measure durations. |
| `time.monotonic()` | `int` | Monotonic milliseconds since process start; never decreases (1.7.0). The correct source for measuring durations, timeouts, and TTLs - immune to wall-clock jumps. |
| `time.monotonicNs()` | `int` | Monotonic nanoseconds since process start; high-resolution duration source for sub-millisecond timing (1.14.0). |
| `time.elapsed(start)` | `int` | Convenience for `time.now() - start`. Returns milliseconds elapsed since the `start` value (also in ms). |
| `time.sleep(ms)` | `null` | Pauses the current thread for `ms` milliseconds. Use `async.sleep` instead inside async tasks where you want cooperative scheduling. |
| `time.humanize(ms)` | `string` | Compact human-readable duration: `45ms`, `1.5s`, `3m 4s`, `2h 5m`, `1d 1h`. Shows the largest one or two units. |

```gb
import time;
import io;

let start = time.now();
# ... work ...
io.println("took " + time.humanize(time.elapsed(start)));
```

### Stopwatch

For lap timing, the `time.stopwatch` module provides a monotonic
`Stopwatch` so you don't have to juggle timestamps by hand. It is backed
by `time.monotonic()`, so it is immune to wall-clock jumps.

```gb
import time.stopwatch as sw;
import io;
import time;

let s = sw.Stopwatch();
# ... work block A ...
io.println("lap A: " + time.humanize(s.lap()));
# ... work block B ...
io.println("lap B: " + time.humanize(s.lap()));
io.println("total: " + time.humanize(s.elapsed()));
```

| Method | Returns | Description |
|--------|---------|-------------|
| `elapsed()` | `int` | Milliseconds since creation or the last `reset()`. |
| `elapsedFloat()` | `float` | Fractional seconds since creation or the last `reset()`. |
| `lap()` | `int` | Milliseconds since the previous lap (or creation); advances the lap marker. |
| `reset()` | `void` | Restarts the stopwatch from zero. |

### Unix time precision

`time.now()` returns milliseconds since the Unix epoch, matching most
JS / Node code. For PHP / Python ergonomics and sub-millisecond
precision, the `time` module also exposes:

| Function | Returns | Equivalent |
|----------|---------|------------|
| `time.unix()` | `int` whole seconds | PHP `time()`, `int(time.time())` |
| `time.unixMilli()` | `int` milliseconds | alias of `time.now()` |
| `time.unixMicro()` | `int` microseconds | |
| `time.unixNano()` | `int` nanoseconds | Python `time.time_ns()` |
| `time.unixFloat()` | `float` fractional seconds | PHP `microtime(true)`, Python `time.time()` |
| `time.unixDecimal()` | `decimal` lossless seconds | full nanosecond precision |
| `time.elapsedFloat(start)` | `float` seconds elapsed | float-seconds analogue of `time.elapsed` |

Pick by what your data looks like:

- **Whole seconds**: `time.unix()` (or the existing `datetime.nowUnix()`,
  same value).
- **Web-tier wall clock / 99% of cases**: `time.now()` /
  `time.unixMilli()`. Whole-millisecond timestamps log cleanly and
  fit in `int` without precision concerns.
- **Microbenchmarks**: `time.unixMicro()` or `time.unixNano()` -
  integer math, no float rounding.
- **Sub-second wall clock you'll log or do math on**:
  `time.unixFloat()`. Float64 covers microsecond precision; sub-
  microsecond bits round off.
- **Lossless for cryptographic timestamps / cross-host correlation**:
  `time.unixDecimal()`. Backed by `(seconds * 1e9 + nanos) / 1e9`
  via `decimal`'s big.Rat, so nanosecond precision survives
  arithmetic.

```gb
import time;
import io;

let start = time.unixFloat();
# ... fast work ...
io.println("took " + (time.elapsedFloat(start) as string) + " s");

# Lossless when nanoseconds matter:
let ts = time.unixDecimal();   # e.g. 1779882656.123456789
```

Everything else in Geblang (the `time.scheduler` Timer / Ticker /
Interval, `async.sleep`, and HTTP / DB / SSH `timeoutMs`) continues to use
milliseconds.

---

## Cron - schedule expressions (1.6.0)

The `cron` module parses standard 5-field cron expressions and
computes their next firing times. Hand-rolled, no Go dependency.

<!-- doctest:check -->
```gb
import cron;
import time;
import io;

string userSpec = "0 9 * * 1-5";

if (cron.isValid(userSpec)) {
    let next = cron.nextAfter(userSpec, time.unix());
    io.println("next fires at " + (next as string));
}
```

### Functions

| Function | Returns | Description |
|----------|---------|-------------|
| `cron.parse(spec)` | `dict<string, any>` | `{spec, special, minute, hour, dayOfMonth, month, dayOfWeek}`. Each field is a sorted list of valid integers. `special` is the shortcut name (e.g. `"@daily"`) or `null`. Throws on malformed input. |
| `cron.isValid(spec)` | `bool` | Cheap parse check; returns `false` instead of throwing. |
| `cron.nextAfter(spec, t, opts = {})` | `int` | The next firing time **strictly after** unix-seconds `t`. Throws if no firing falls within 5 years (a guard against pathological specs like Feb 30). |
| `cron.nextN(spec, t, n, opts = {})` | `list<int>` | The next `n` firing times in ascending order. |

### Field syntax

Standard Vixie cron form: `minute hour day-of-month month day-of-week`.

| Field | Range | Names accepted |
|-------|-------|----------------|
| minute | 0-59 | - |
| hour | 0-23 | - |
| day-of-month | 1-31 | - |
| month | 1-12 | `jan`-`dec` (case-insensitive) |
| day-of-week | 0-6 (Sun-Sat) | `sun`-`sat` (case-insensitive); `7` is also Sunday |

Each field accepts:

- `*` for "every value"
- A single integer or name
- Comma-separated lists: `1,15,30`
- Ranges: `8-18`
- Step expressions: `*/15`, `0-30/5`, `5/3` (last form means "from 5 to max, step 3")

Day-of-month and day-of-week use **OR** semantics when both are
restricted: a date matches if **either** field matches (this is
Vixie cron's behaviour; `0 0 1 * 1` fires on the 1st of every
month and on every Monday).

### Special strings

| Spec | Equivalent |
|------|------------|
| `@hourly` | `0 * * * *` |
| `@daily` (or `@midnight`) | `0 0 * * *` |
| `@weekly` | `0 0 * * 0` |
| `@monthly` | `0 0 1 * *` |
| `@yearly` (or `@annually`) | `0 0 1 1 *` |
| `@reboot` | **rejected** - it has no scheduled firing time |

Cron options accept `dayMatch: "or"` (default) or `"and"` when day-of-month
and day-of-week are both restricted. All next-fire calculations use UTC.
