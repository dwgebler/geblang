# geo

<!-- doctest:strict -->

Calculate distances, bearings, midpoints and destination coordinates by
treating Earth as a sphere with a mean radius of 6371 km. Coordinates are
latitude and longitude in decimal degrees.

<!-- doctest:run -->
```gb
import geo;
import io;

let d = geo.haversineDistance(51.5074, -0.1278, 48.8566, 2.3522);
io.println("${d:.2f} km");
```

```text
343.56 km
```

## Functions

### haversineDistance

Call shape: `geo.haversineDistance(lat1, lon1, lat2, lon2, unit?)`.

Returns the great-circle distance between two points using the Haversine
formula. `lat1`, `lon1`, `lat2`, `lon2` are in decimal degrees. `unit` is
an optional string defaulting to `"km"`.

<!-- doctest:run -->
```gb
import io;
import geo;

io.println("${geo.haversineDistance(51.5074, -0.1278, 48.8566, 2.3522):.2f}");         /* km */
io.println("${geo.haversineDistance(51.5074, -0.1278, 48.8566, 2.3522, "mi"):.2f}");   /* miles */
io.println("${geo.haversineDistance(51.5074, -0.1278, 48.8566, 2.3522, "m"):.2f}");    /* metres */
io.println("${geo.haversineDistance(51.5074, -0.1278, 48.8566, 2.3522, "nmi"):.2f}");  /* nautical miles */
```

```text
343.56
213.48
343556.06
185.51
```

### bearing

Call shape: `geo.bearing(lat1, lon1, lat2, lon2)`.

Returns the initial bearing in degrees (0 to 360, clockwise from north)
from point 1 to point 2.

<!-- doctest:run -->
```gb
import io;
import geo;

io.println("${geo.bearing(51.5074, -0.1278, 48.8566, 2.3522):.2f}");
```

```text
148.12
```

### midpoint

Call shape: `geo.midpoint(lat1, lon1, lat2, lon2)`.

Returns the geographic midpoint on the great-circle path as a dict
`{"lat": ..., "lon": ...}` in decimal degrees.

<!-- doctest:run -->
```gb
import io;
import geo;

let mid = geo.midpoint(51.5074, -0.1278, 48.8566, 2.3522);
io.println("${(mid["lat"] as float):.2f}");
io.println("${(mid["lon"] as float):.2f}");
```

```text
50.19
1.15
```

### destination

Call shape: `geo.destination(lat, lon, bearing, distance, unit?)`.

Returns the destination point `{"lat": ..., "lon": ...}` reached by
travelling `distance` at the given `bearing` (degrees, clockwise from north)
from the starting point `(lat, lon)`. `unit` defaults to `"km"`.

<!-- doctest:run -->
```gb
import io;
import geo;

/* 100 km due east of London. */
let dest = geo.destination(51.5074, -0.1278, 90.0, 100.0);
io.println("${(dest["lat"] as float):.2f}");
io.println("${(dest["lon"] as float):.2f}");

/* 200 miles due south of London. */
let south = geo.destination(51.5074, -0.1278, 180.0, 200.0, "mi");
io.println("${(south["lat"] as float):.2f}");
io.println("${(south["lon"] as float):.2f}");
```

```text
51.50
1.32
48.61
-0.13
```

## Distance units

| Unit string | Meaning |
|-------------|---------|
| `"km"` (default) | kilometres |
| `"m"` | metres |
| `"mi"` | statute miles |
| `"nmi"` | nautical miles |

## Error handling

- A latitude outside `[-90, 90]` raises `RuntimeError` with the message
  `<function>: latitude must be in [-90, 90]`.
- An unrecognised unit string raises `RuntimeError` with the message
  `geo: unknown distance unit "..."`.

<!-- doctest:run -->
```gb
import io;
import geo;

try {
    geo.haversineDistance(91.0, 0.0, 0.0, 0.0);
} catch (RuntimeError e) {
    io.println(e.message); /* geo.haversineDistance: latitude must be in [-90, 90] */
}
```

```text
geo.haversineDistance: latitude must be in [-90, 90]
```
