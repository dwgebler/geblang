# physics

<!-- doctest:strict -->

Physical constants and unit conversion (1.27.0). Constants are zero-argument
functions returning a float. `convert` scales or transforms a value between
units measuring the same quantity, such as length or mass. Results are floats; the examples use
interpolation format specifiers when rounding for display.

<!-- doctest:run -->
```gb
import io;
import physics;

let speed = physics.c();             /* speed of light in m/s */
let km = physics.convert(100.0, "mi", "km");  /* convert 100 miles to km */
io.println("${speed:.0f}");
io.println("${km:.6f}");
```

```text
299792458
160.934400
```

## Constants

| Name | Value | Units |
|------|-------|-------|
| `c()` | 299792458 | m/s (speed of light) |
| `G()` | 6.6743e-11 | m^3 kg^-1 s^-2 (gravitational constant) |
| `planck()` | 6.62607015e-34 | J*s (Planck constant) |
| `hbar()` | 1.054571817e-34 | J*s (reduced Planck constant) |
| `avogadro()` | 6.02214076e23 | mol^-1 (Avogadro constant) |
| `boltzmann()` | 1.380649e-23 | J/K (Boltzmann constant) |
| `gasConstant()` | 8.314462618 | J mol^-1 K^-1 (ideal gas constant) |
| `elementaryCharge()` | 1.602176634e-19 | C (elementary charge) |
| `electronMass()` | 9.1093837015e-31 | kg |
| `protonMass()` | 1.67262192369e-27 | kg |
| `stefanBoltzmann()` | 5.670374419e-8 | W m^-2 K^-4 (Stefan-Boltzmann constant) |
| `gravity()` | 9.80665 | m/s^2 (standard gravity) |

## convert

Call shape: `physics.convert(value, fromUnit, toUnit)`.

Converts `value` from `fromUnit` to `toUnit`. Both units must belong to the
same physical dimension.

### Length

Units: `"m"`, `"km"`, `"cm"`, `"mm"`, `"mi"`, `"yd"`, `"ft"`, `"in"`, `"nmi"`

<!-- doctest:run -->
```gb
import io;
import physics;

io.println(physics.convert(1.0, "mi", "km"));
io.println(physics.convert(100.0, "cm", "m"));
```

```text
1.609344
1
```

### Mass

Units: `"kg"`, `"g"`, `"mg"`, `"lb"`, `"oz"`, `"t"`

<!-- doctest:run -->
```gb
import io;
import physics;

io.println(physics.convert(1.0, "lb", "kg"));
```

```text
0.45359237
```

### Time

Units: `"s"`, `"ms"`, `"us"`, `"ns"`, `"min"`, `"h"`, `"day"`

<!-- doctest:run -->
```gb
import io;
import physics;

io.println(physics.convert(1.0, "h", "s"));
```

```text
3600
```

### Temperature

Units: `"C"`, `"F"`, `"K"` (conversion includes an offset as well as a scale factor)

<!-- doctest:run -->
```gb
import io;
import physics;

io.println(physics.convert(100.0, "C", "F"));
io.println(physics.convert(0.0, "C", "K"));
io.println(physics.convert(32.0, "F", "C"));
```

```text
212
273.15
0
```

## Error handling

- An unknown unit string raises `RuntimeError` with the message
  `physics.convert: unknown unit "..."`.
- Mixing units from different dimensions (e.g. `"km"` and `"kg"`) raises
  `RuntimeError` with the message
  `physics.convert: dimension mismatch (km is length, kg is mass)`.
- Mixing temperature units with scale units raises `RuntimeError`.

<!-- doctest:run -->
```gb
import io;
import physics;

try {
    physics.convert(1.0, "km", "kg");
} catch (RuntimeError e) {
    io.println(e.message); /* physics.convert: dimension mismatch ... */
}
```

```text
physics.convert: dimension mismatch (km is length, kg is mass)
```
