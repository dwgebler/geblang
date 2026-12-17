# ndarray

Numeric arrays with any number of dimensions. Use them for arithmetic across
whole arrays, row or column summaries, matrix calculations and reproducible
random samples. Views can share the original array's storage.

```gb
import ndarray as nd;
import io;

let a = nd.array([[1.0, 2.0], [3.0, 4.0]]);
io.println(a.shape());        # [2, 2]
io.println(a.sum());          # 10
io.println(a.matmul(nd.eye(2)).toList());
```

An array's element type (its dtype) is `float64` or `int64`. `nd.array` infers
the dtype from its input - any float element gives `float64`, an all-int
input gives `int64`; `astype` converts explicitly. Mixed-dtype binary
operations promote `int64` to `float64`, and `div` and `pow` always
produce `float64`.

## Constructors

| Function | Result |
|----------|--------|
| `array(values)` | Array from a (possibly nested) numeric list |
| `zeros(shape)` / `ones(shape)` | float64 array of zeros / ones |
| `full(shape, value)` | Filled array; dtype follows the fill value |
| `eye(n)` | n x n float64 identity |
| `arange(start, stop, step = 1)` | int64 range `[start, stop)` |
| `linspace(start, stop, count)` | `count` evenly spaced float64 values, inclusive |
| `random(shape, opts = {})` | Uniform `[0, 1)` float64 samples |
| `randn(shape, opts = {})` | Standard normal float64 samples |

Constructors, `reshape`, broadcasting and `matmul` raise `ValueError` when
the result would exceed 134217728 elements (1 GiB).

`random` and `randn` accept `{"seed": n}` for reproducible sequences
(the same generator family as the `random` module; not cryptographic - use `secrets` for keys and tokens).

## Shape, access, and views

`shape()`, `dtype()`, `size()`, `get(index)`, `set(index, value)`
(index is one position per dimension: `a.get([1, 0])`).

`slice([[start, stop], ...])`, `t()` (transpose), and `reshape(shape)`
on a contiguous array return views that share its storage. Writing through a
view changes the original array. Use `copy()` for independent storage;
`toList()` converts to nested lists. `clone.deep`, `deepCopy()` and
`store.Store` snapshots also copy the storage; views copied together with
their array stay views of the copy.

```gb
let row = a.slice([[1, 2]]);   # second row, as a view
row.set([0, 0], 99.0);         # a.get([1, 0]) is now 99.0
```

## Elementwise operations and broadcasting

`add`, `sub`, `mul`, `div`, `pow` accept an array or a scalar and
combine compatible shapes by broadcasting: compare dimensions from the right,
allowing a size of 1 to repeat across the other array's dimension. For example,
a `[2, 1]` column and a `[1, 3]` row combine to `[2, 3]`. `addScalar` / `subScalar` /
`mulScalar` / `divScalar` are scalar conveniences. Unary: `neg`, `abs`,
`sqrt`, `exp`, `log`, `clip(lo, hi)`.

Comparisons `gt`, `lt`, `gte`, `lte`, `eq`, `ne` produce an int64 0/1
mask, with 1 for true and 0 for false. `where(mask)` returns the selected
elements in a one-dimensional array:

```gb
let big = a.where(a.gt(2.0));
```

### Operators

The arithmetic operators map to the elementwise methods, with scalars
on either side, and unary minus negates:

```gb
let c = a + b;        # a.add(b), broadcasting included
let d = 2 * a - 1;    # scalars mix on either side
let e = a ** 2;       # a.pow(2)
let f = -a;           # a.neg()
```

Ordering operators also return masks, so you can use them directly in
`where`:

```gb
let big = a.where(a > 2.0);
```

`==` and `!=` keep their language-wide meaning; use `eq()` / `ne()` for
elementwise equality masks.

## Reductions

`sum`, `mean`, `min`, `max` reduce the whole array, or along one axis
with `{"axis": n}` (`a.sum({"axis": 0})` is column sums). `std` and
`variance` are sample statistics over the whole array. `argmin` /
`argmax` return the flat index of the extreme; `cumsum` returns the
running sum flattened to 1-D. Integer arrays keep `int64` for `sum` /
`min` / `max`; `mean`, `std`, and axis reductions produce `float64`.

## Linear algebra

| Call | Result |
|------|--------|
| `a.matmul(b)` | Matrix product (blocked float64 kernel) |
| `a.dot(v)` | Dot product of two 1-D arrays (use matmul for matrix / matrix-vector products) |
| `solve(a, b)` | Solves `a x = b` (Gaussian elimination, partial pivoting) |
| `inv(a)` | Matrix inverse |
| `det(a)` | Determinant (`0.0` for a singular matrix) |

`solve` and `inv` throw a catchable `RuntimeError` on a singular
matrix. The implementations run in Go. Benchmark your own matrix sizes when
choosing whether they meet your performance needs.
