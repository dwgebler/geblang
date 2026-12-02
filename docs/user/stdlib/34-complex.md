# complex

<!-- doctest:strict -->

`complex.of` and `complex.fromPolar` create complex numbers with real and
imaginary parts. Their `Complex` values support arithmetic methods and
operators such as `+` and `*`.

<!-- doctest:run -->
```gb
import complex;
import io;

let z = complex.of(3.0, 4.0);
io.println("${z}");
io.println(z.abs());
io.println("${z.arg():.4f}");
```

```text
3+4i
5
0.9273
```

## Constructors

Call shape: `complex.of(re, im)`.

Returns a `Complex` with the given real and imaginary parts. Both arguments
must be numeric (int, decimal, or float).

Call shape: `complex.fromPolar(r, theta)`.

Returns a `Complex` from polar form `r * e^(i*theta)`. `theta` is in radians.

<!-- doctest:run -->
```gb
import math;
import io;
import complex;

let z = complex.fromPolar(5.0, math.pi() / (4.0 as float));
io.println("${z.re():.4f}+${z.im():.4f}i");
```

```text
3.5355+3.5355i
```

## Rendering

A `Complex` value renders as `a+bi` or `a-bi` using the most compact
decimal representation for each part. For example, `complex.of(1.0, -2.0)`
renders as `1-2i`.

## Methods

Unary methods return a new `Complex` or float; they take no arguments.
Binary arithmetic methods accept either a `Complex` or a plain number; the
number is treated as a `Complex` value with zero imaginary part.

| Method | Returns | Description |
|--------|---------|-------------|
| `re()` | float | real part |
| `im()` | float | imaginary part |
| `abs()` | float | modulus (magnitude) |
| `arg()` | float | argument (phase angle) in radians |
| `conj()` | Complex | complex conjugate |
| `neg()` | Complex | negation (unary minus) |
| `exp()` | Complex | e raised to the power of z |
| `sqrt()` | Complex | principal square root |
| `add(other)` | Complex | addition |
| `sub(other)` | Complex | subtraction |
| `mul(other)` | Complex | multiplication |
| `div(other)` | Complex | division |
| `pow(other)` | Complex | exponentiation |
| `equals(other)` | bool | exact equality (promotes numbers) |

<!-- doctest:run -->
```gb
import io;
import complex;

let a = complex.of(1.0, 2.0);
let b = complex.of(3.0, 4.0);

io.println(a.add(b));
io.println(a.mul(b));
io.println(a.conj());
io.println(a.equals(complex.of(1.0, 2.0)));
```

```text
4+6i
-5+10i
1-2i
true
```

## Operator overloads

The operators `+`, `-`, `*`, `/`, and `**` are overloaded for `Complex`
values and are interchangeable with the corresponding methods. Unary `-`
is also supported. The `==` operator tests exact equality.

<!-- doctest:run -->
```gb
import io;
import complex;

let z = complex.of(1.0, 2.0);
let w = complex.of(3.0, 4.0);

io.println(z + w);
io.println(z * w);
let square = z ** 2.0;
io.println("${square.re():.4f}+${square.im():.4f}i");
io.println(-z);
io.println(z == w);
```

```text
4+6i
-5+10i
-3.0000+4.0000i
-1-2i
false
```

A plain number on either side of a binary operator is promoted to `Complex`
with zero imaginary part:

<!-- doctest:run -->
```gb
import io;
import complex;

let z = complex.of(1.0, 2.0);

io.println(z + 2.0);
io.println(3 * z);
```

```text
3+2i
3+6i
```

## Error handling

- `complex.of` and `complex.fromPolar` raise `RuntimeError` if either
  argument is not numeric or the wrong number of arguments is supplied.
- Binary methods (`add`, `sub`, ...) raise `RuntimeError` if the argument
  cannot be promoted (e.g. a string).

A known bad argument is a static error. Pass dynamic input through `any`
to demonstrate handling the runtime failure:

<!-- doctest:run -->
```gb
import io;
import complex;

try {
    any imaginary = "x";
    complex.of(1.0, imaginary);
} catch (RuntimeError e) {
    io.println(e.message);
}
```

```text
expected numeric value, got string
```
