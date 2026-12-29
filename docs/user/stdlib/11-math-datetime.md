# Maths

The `math` module has the usual mathematical functions, constants, simple
statistics and number theory. For sample statistics, regression and distributions
use [`stats`](32-stats.md); for arrays and matrices use
[`ndarray`](30-ndarray.md).

Related pages: [Dates and times](11a-dates-times.md) covers `datetime`, `time` and
`cron`, and [UUIDs](11b-uuid.md) covers `uuid`.

| You want to | See |
|---|---|
| Round a number, or keep it in a range | [Rounding and clamping](#rounding-and-clamping) |
| Take a root or a power, or find a distance | [Roots, powers and geometry](#roots-powers-and-geometry) |
| Work with angles | [Trigonometry](#trigonometry) |
| Find a mean, median or percentile | [Statistics](#statistics) |
| Test for primes, or count combinations | [Combinatorics](#combinatorics-and-number-theory) |

## Math

```gb
import math;
```

The `math` module provides numeric helpers, rounding functions, trigonometry,
roots, exponentiation, logarithms, and constants. Most functions accept `int`,
`float`, or `decimal` and return either `int` or `float` depending on the
operation.

### Rounding and clamping

`math.floor(n)`, `math.ceil(n)`, and `math.round(n)` accept any numeric value
and return `int`; a float result of any size converts exactly, and a `NaN` or
infinite float raises `ValueError`. `math.trunc(n)` truncates toward zero and
returns `float`.

```gb
import math;
import io;

io.println(math.floor(2.9));    # 2
io.println(math.ceil(2.1));     # 3
io.println(math.round(2.5));    # 3
io.println(math.round(2.4));    # 2
io.println(math.trunc(-2.9f));  # -2 (a float; whole floats print without ".0")

# floor/ceil/round also accept decimal
decimal price = 4.0 / 3.0;
io.println(math.floor(price));  # 1
io.println(math.ceil(price));   # 2
io.println(math.round(price));  # 1
```

These functions return `int` (dropping all fractional precision). When you
want to round to a number of decimal places and keep the value's type, use
the `round`, `floor`, `ceil`, and `truncate` methods on `decimal` and
`float` instead; each takes an optional precision and returns the same type
(`(2.567).round(2)` -> `2.57`). The `sign` and `clamp` helpers are also
numeric methods. See the syntax-basics chapter for details.

`math.abs(n)` returns the absolute value, preserving the type of the argument:

```gb
io.println(math.abs(-5));     # 5      (int)
io.println(math.abs(-3.7f));  # 3.7    (float)
io.println(math.abs(-2.5));   # 2.5  (decimal)
```

`math.clamp(value, min, max)` constrains a value to the range `[min, max]`:

```gb
io.println(math.clamp(12, 0, 10));   # 10
io.println(math.clamp(-5, 0, 10));   # 0
io.println(math.clamp(7, 0, 10));    # 7
```

`math.min(a, ...)` and `math.max(a, ...)` accept one or more numeric arguments:

```gb
io.println(math.min(3, 1, 4, 1, 5));   # 1
io.println(math.max(3, 1, 4, 1, 5));   # 5
```

`min`, `max` and `clamp` also compare strings, lexically:
`math.max("apple", "pear")` is `"pear"`. Mixing strings and numbers in one call
is an error.

### Linear interpolation

`math.lerp(a, b, t)` interpolates between `a` and `b` by `t` (`a + (b - a) * t`).
`math.remap(x, inLow, inHigh, outLow, outHigh)` linearly maps `x` from the input
range onto the output range (`outLow + (x - inLow) * (outHigh - outLow) /
(inHigh - inLow)`).

Both preserve precision the way Geblang's arithmetic operators do: `int` and
`decimal` inputs are computed exactly and return a `decimal` (no float
round-trip), `float` inputs return a `float`, and mixing `float` with
`int`/`decimal` is an error. `remap` raises an error if the input range has zero
width (`inLow == inHigh`). Neither clamps, so values of `t` outside `[0, 1]` (or
`x` outside the input range) extrapolate; wrap with `math.clamp` if you want
clamping.

```gb
io.println(math.lerp(10, 20, 0.25));                 # 12.5 (exact decimal)
io.println(math.remap(450000, 400000, 500000, 11500, 10000));  # 10750.0

# exact: 1/3 stays a rational, so three thirds sum back to exactly 1
let third = math.remap(1, 0, 3, 0, 1);
io.println(third + third + third);                   # 1.0

io.println(math.lerp(0.0f, 1.0f, 0.5f));             # 0.5 (float in, float out)
```

This is the precision-safe way to interpolate a value from a lookup table - a
fee schedule, a rate band, a price curve - where rounding error before the final
`ceil`/`round` would be a bug.

`math.sign(n)` returns `-1`, `0`, or `1` as `int`:

```gb
io.println(math.sign(-7));    # -1
io.println(math.sign(0));     # 0
io.println(math.sign(3.5f));  # 1
```

### Roots, powers, and geometry

`math.sqrt(n)`, `math.cbrt(n)` - square root and cube root, return `float`:

```gb
io.println(math.sqrt(16.0f));    # 4
io.println(math.cbrt(27.0f));    # 3
```

`math.pow(base, exponent)` - raise to a power, returns `float`:

```gb
io.println(math.pow(2.0f, 10.0f));   # 1024
io.println(math.pow(9.0f, 0.5f));    # 3
```

`math.hypot(a, b)` - length of the hypotenuse, returns `float`:

```gb
io.println(math.hypot(3.0f, 4.0f));   # 5
```

### Trigonometry

All trig functions work in radians and return `float`:

```gb
io.println(math.sin(math.pi() / 2.0f));   # 1
io.println(math.cos(0.0f));               # 1
io.println(math.tan(math.pi() / 4.0f));   # ~1.0

io.println(math.asin(1.0f));              # ~1.5707963...  (pi/2)
io.println(math.acos(1.0f));              # 0
io.println(math.atan(1.0f));              # ~0.7853...      (pi/4)
io.println(math.atan2(1.0f, 1.0f));       # ~0.7853...      (pi/4)
```

Convert degrees to radians and back:

```gb
let deg = 90.0f;
let rad = deg * math.pi() / 180.0f;
io.println(math.sin(rad));   # 1

let back = rad * 180.0f / math.pi();
io.println(back);   # 90
```

### Logarithms and exponentials

`math.log(n)` - natural logarithm (base e), `math.log2(n)`, `math.log10(n)`,
`math.exp(n)` - all accept numeric and return `float`:

```gb
io.println(math.log(math.e()));    # 1
io.println(math.log2(8.0f));       # 3
io.println(math.log10(1000.0f));   # 3
io.println(math.exp(1.0f));        # ~2.71828...
```

### Constants

`math.pi()` and `math.e()` return the constant as `float`. Geblang 1.6.0
adds the following additional zero-arg constant functions:

| Constant | Value |
|----------|-------|
| `math.tau()` | `2 * pi` |
| `math.ln2()` | natural log of 2 |
| `math.ln10()` | natural log of 10 |
| `math.sqrt2()` | square root of 2 |
| `math.phi()` | golden ratio `(1 + sqrt(5)) / 2` |
| `math.sqrt2Pi()` | sqrt(2 * pi); used in normal-distribution formulas |
| `math.log2Pi()` | log(2 * pi) |
| `math.maxInt()` | largest representable int64 |
| `math.minInt()` | smallest representable int64 |
| `math.maxFloat()` | largest finite float64 |
| `math.minFloat()` | smallest positive non-zero float64 |
| `math.epsilon()` | smallest float `eps` such that `1 + eps != 1` |

```gb
io.println(math.pi());        # 3.141592653589793
io.println(math.tau());       # 6.283185307179586
io.println(math.phi());       # 1.618033988749895
io.println(math.maxInt());    # 9223372036854775807
```

`math.inf()` returns positive infinity. `math.nan()` returns a not-a-number
value. Use `math.isNaN(n)` and `math.isInf(n)` to test:

```gb
let inf = math.inf();
let nan = math.nan();

io.println(math.isInf(inf));   # true
io.println(math.isNaN(nan));   # true
io.println(math.isNaN(42.0f)); # false
io.println(inf > 1000000.0f);  # true
```

`math.isPrime(n)` tests an integer for primality. Returns `false` for
`n < 2`. Uses Baillie-PSW plus 20 rounds of Miller-Rabin under the
hood, so it's deterministic for inputs that fit in an `int64` and
effectively certain for larger values.

```gb
io.println(math.isPrime(2));       # true
io.println(math.isPrime(97));      # true
io.println(math.isPrime(1000003)); # true
io.println(math.isPrime(1));       # false
io.println(math.isPrime(561));     # false (Carmichael number)
```

### Statistics

Aggregate stats over a numeric list. `percentile` / `quantile` use R's
type-7 linear-interpolation algorithm - the most common default
across numpy, pandas, R, and Excel.

| Function | Returns | Description |
|----------|---------|-------------|
| `math.sum(xs)` | `int`, `decimal` or `float` | Sum of a list or set (1.35.0). Follows `+` promotion: all ints stay an exact `int`, any decimal makes it `decimal`, any float makes it `float`; mixing decimal and float is a `RuntimeError`. `0` when empty. |
| `math.mean(xs)` | `float` | Arithmetic mean of a list or set (1.35.0). |
| `math.median(xs)` | `float` | 50th percentile, equivalent to `math.quantile(xs, 0.5f)`. |
| `math.percentile(xs, p)` | `float` | p-th percentile, `p` in `[0, 100]`. |
| `math.quantile(xs, q)` | `float` | q-quantile, `q` in `[0, 1]`. |
| `math.mode(xs)` | `float` | Most-frequent value; ties broken by lowest value (deterministic). |

```gb
let xs = [0, 10, 20, 30, 40];
io.println(math.median(xs));            # 20
io.println(math.percentile(xs, 25));    # 10
io.println(math.percentile(xs, 75));    # 30
io.println(math.mode([1, 1, 2, 2, 3])); # 1
io.println(math.sum(xs));               # 100
io.println(math.mean(xs));              # 20
```

`median`, `percentile`, `quantile` and `mode` take a list; `sum` and `mean`
also accept a set (pass `dict.values()` for a dict). Every function except
`sum` raises `RuntimeError` on an empty input, and all of them raise on a
non-numeric element. Variance, standard deviation and other descriptive
statistics live in the [`stats`](32-stats.md) module.

### Special functions

| Function | Description |
|----------|-------------|
| `gamma(x)` | Gamma function. |
| `lgamma(x)` | Natural log of the absolute value of Gamma. |
| `beta(a, b)` / `lbeta(a, b)` | Beta function and its natural log. |
| `erf(x)` / `erfc(x)` / `erfinv(x)` | Error function, complement, and inverse. |
| `j0(x)` / `j1(x)` / `jn(n, x)` | Bessel functions of the first kind. |
| `y0(x)` / `y1(x)` / `yn(n, x)` | Bessel functions of the second kind. |

All take `float` arguments and return `float`. `gamma(n)` satisfies
`gamma(n) == (n-1)!` for positive integer `n`. `erf` and `erfc` sum to 1.
`erfinv` is the inverse of `erf`. `jn` and `yn` take an integer order `n`
followed by `x`.

```gb
io.println(math.gamma(5.0f));   # 24  (== 4!)
io.println(math.erf(1.0f));     # ~0.8427
io.println(math.erfc(1.0f));    # ~0.1573  (1 - erf(1))
io.println(math.j0(1.0f));      # ~0.7652
io.println(math.jn(2, 1.0f));   # ~0.1149
```

### Combinatorics and number theory

| Function | Description |
|----------|-------------|
| `factorial(n)` | n! as an exact integer (no overflow). |
| `comb(n, k)` / `perm(n, k)` | Binomial coefficient and permutations, exact. |
| `gcd(a, b)` / `lcm(a, b)` | Greatest common divisor and least common multiple. |
| `lcomb(n, k)` | Log of the binomial coefficient (float). |

All combinatorics functions require integer arguments. `factorial`, `comb`,
and `perm` return an exact big integer (no floating-point approximation);
`lcomb` returns `float`. Inputs `n` > 100000 raise an error. `comb(n, k)`
returns 0 when `k > n`. `lcm(a, 0)` or `lcm(0, b)` returns 0. `gcd`
handles negative inputs by returning the positive GCD. `gcd` and `lcm`
accept integers of any size, so they can reduce the big results of
`factorial`, `comb`, `perm`, or `**`.

```gb
io.println(math.factorial(25));    # 15511210043330985984000000
io.println(math.comb(50, 25));     # 126410606437752
io.println(math.perm(20, 10));     # 670442572800
io.println(math.gcd(48, 36));      # 12
io.println(math.lcm(4, 6));        # 12
io.println(math.gcd(2 ** 100, 6 ** 50));   # 1125899906842624
io.println(math.lcomb(50, 25));    # 32.47055650581197
```

---
