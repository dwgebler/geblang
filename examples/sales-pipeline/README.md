# Sales pipeline

A small batch job: it reads a folder of order files, one per region, checks
every row, converts the amounts to one currency and reports the totals.

It shows:

- files read in parallel, with a limit (`async.tasks.map`)
- CSV rows turned into typed objects, with bad rows listed instead of stopping the run
- exact money arithmetic, with rounding stated once per order (`money`)
- exchange rates from a file or a web service, tried again when the service is busy (`async.tasks.retry`)
- command-line options with generated help (`cli.command`)

## Run

From this directory:

```sh
geblang -m main
```

```text
Region  Orders  Units     Revenue
------  ------  -----  ----------
south        3      8  GBP 675.23
north        4     10  GBP 580.42
online       3      9  GBP 445.62
Product   Orders  Units     Revenue
--------  ------  -----  ----------
Monitor        3      4  GBP 737.79
Keyboard       2      7  GBP 349.30
Headset        3      7  GBP 345.13
Webcam         2      9  GBP 269.05
Total: GBP 1701.27
Rejected north.csv row 4: quantity must be a whole number above zero, got 'ten'
Rejected online.csv row 4: no CHF exchange rate
Rejected online.csv row 5: quantity must be a whole number above zero, got '-1'
Rejected south.csv row 3: date does not exist: '2026-02-30'
```

It also writes `out/report.json` and `out/rejected.csv`. The sample files
contain mistakes on purpose.

| Option | Default | Meaning |
| --- | --- | --- |
| `--data` | `data` | Folder of `<region>.csv` files |
| `--rates` | `data/rates.json` | Exchange rates: a file or a URL |
| `--out` | `out` | Folder for the reports |
| `--jobs` | `4` | Files to read at once |

## Test

```sh
geblang test tests/
```

The retry tests use a real local HTTP server.

## Build

```sh
geblang build --entry main --out build/sales-pipeline .
./build/sales-pipeline --data data --rates data/rates.json
```

The executable needs no Geblang installation.
