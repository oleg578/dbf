# dbf

Three ways to turn a SQL result set into JSON in Go, and what each one costs in
time, memory and allocations.

Every approach lives in its own branch. All of them use `database/sql` with
[go-sql-driver/mysql](https://github.com/go-sql-driver/mysql) and produce the
same output, a JSON array of objects, from the same table.

## Approaches

| Branch | Idea | Library API | Schema known in advance |
|---|---|---|---|
| [`main`](https://github.com/oleg578/dbf/tree/main) | Scan rows into a typed struct, collect a slice, call `json.Marshal` | `AnyToJson(any) ([]byte, error)` | Yes |
| [`mapping`](https://github.com/oleg578/dbf/tree/mapping) | Scan into `[]interface{}`, build a `map[string]interface{}` per row, call `json.Marshal` | `Row2Map`, `Row2Json` | No |
| [`slicing`](https://github.com/oleg578/dbf/tree/slicing) | Scan into reusable `sql.RawBytes`, write JSON by hand, stream row by row | `Row2Json([]*sql.ColumnType, []sql.RawBytes) (string, error)` | No |

`main` and `mapping` hold the whole result set in memory before encoding it.
`slicing` holds one row at a time.

## Performance

**`slicing` is the fastest on large result sets and runs in constant memory.**
`main` is slightly faster on 1,000 rows and makes the fewest allocations per
query, but its memory grows with the result set. `mapping` is the slowest and the
most memory-hungry.

### Whole program, 1,000,000 rows

The unmodified `example` program of each branch, output sent to `/dev/null`
(120 MB of JSON). Median of 5 runs, measured with `/usr/bin/time`.

| Branch | Wall time | CPU time (user + sys) | Peak RSS |
|---|---:|---:|---:|
| `main` | 1.05 s | 1.43 s | 736 MiB |
| `mapping` | 2.93 s | 3.95 s | 1221 MiB |
| `slicing` | **0.80 s** | **0.85 s** | **14 MiB** |

### Query to JSON

One operation is the query, the scan of all rows and the JSON encoding.
Median of 8 runs.

| Rows | Metric | `main` | `mapping` | `slicing` |
|---:|---|---:|---:|---:|
| 1 | time | 80.8 µs | 85.8 µs | 83.8 µs |
| 1 | memory | **1.5 KiB** | 2.3 KiB | 6.3 KiB |
| 1 | allocations | **32** | 61 | 39 |
| 1,000 | time | **0.94 ms** | 2.93 ms | 1.01 ms |
| 1,000 | memory | 499 KiB | 1115 KiB | **411 KiB** |
| 1,000 | allocations | **4,042** | 32,569 | 5,528 |
| 100,000 | time | 96.7 ms | 290.8 ms | **77.0 ms** |
| 100,000 | memory | 127.1 MiB | 161.2 MiB | **40.5 MiB** |
| 100,000 | allocations | **400,100** | 3,278,600 | 575,000 |

Memory here is the total allocated per operation, not the peak.
The time difference between `main` and `slicing` at 1 row is not statistically
significant.

### Encoding a single row

One row already scanned, no database access. Median of 8 runs.

| Branch | Function | Time | Memory | Allocations |
|---|---|---:|---:|---:|
| `main` | `AnyToJson` | 617 ns | **304 B** | 3 |
| `mapping` | `Row2Json` | 2368 ns | 1008 B | 28 |
| `slicing` | `Row2Json` | **355 ns** | 432 B | **2** |

### Reading the results

- `main` makes the fewest allocations per query (about 4 per row), but growing
  the result slice and buffering the full JSON dominate its memory use.
- `mapping` pays for a map, boxed values and sorted keys on every row: about
  33 allocations per row.
- `slicing` makes more allocations than `main` (about 6 per row), but they are
  small and short-lived, so its peak memory does not grow with the number of rows.
- `slicing` escapes strings straight into the row buffer. Escaping through a
  temporary buffer per value (`cda36c7`) cost 2 more allocations per row, and a
  100,000-row query took 99 ms instead of 77 ms.
- For a handful of rows the database round trip dominates and speed is not a
  reason to choose between the branches.

### Method

- Commits: `main` `25c84d4`, `mapping` `c25ba56`, `slicing` `ecdf746`.
- Intel Core i5-1135G7, Linux 7.3, Go 1.27.5, MariaDB 13.1.2 in a local container.
- The table is the one created by `db/filldb.go`. `description` is always `NULL`.
- Branches were run in turn, not one after another, to even out thermal and
  background noise. Go benchmark results were compared with `benchstat`.
- The outputs of all three programs for 1,000,000 rows were parsed and are equal.
- The query and single-row tables come from a common benchmark written for this
  comparison; it is not part of the repository. The benchmarks inside each branch
  use different input data, so do not compare their numbers across branches.
- Do not compare the `Elapsed time` printed by the examples either: `mapping`
  stops its timer before `json.Marshal`, the other two include encoding.

## Limitations

| Branch | Behaviour to know about |
|---|---|
| `main` | Needs a Go struct for every query. Memory grows with the result set. An empty result is encoded as `null`, not `[]`. |
| `mapping` | Any `[]byte` value that parses as a number becomes `float64`: the string `"007"` turns into `7`, long `DECIMAL` values lose precision, and the string `"NaN"` makes encoding fail. Keys are sorted, so column order is lost. Memory grows with the result set. |
| `slicing` | Column names are not escaped, and bytes that are not valid UTF-8 (such as `BLOB` data) are written as they are. Empty strings become `null`. `UNSIGNED` integers are written as strings. The example exits with an error on an empty result set. |

## Which one to choose

- **The schema is known and the result fits in memory:** `main`.
- **The schema is dynamic and the result is small:** `mapping`, if its number
  conversion is acceptable.
- **Large exports, or a dynamic schema where values must stay exact:** `slicing`.

## Getting started

Requirements: Go 1.27.5 or newer, and Docker or Podman with Compose.

Start MariaDB on port 3307 and create the `dummy` table:

```bash
cd db
docker compose -f mariadb-compose.yml up -d
```

Fill it with 1,000,000 rows. This **truncates** `dummy` first:

```bash
go run .
```

Run the example from the repository root. The argument is the number of rows;
JSON goes to stdout and statistics go to stderr:

```bash
cd ..
go run ./example 1000 > out.json
```

Switch branches to try another approach. The `db` directory exists only in
`main`; the running database works for all three.

```bash
git switch slicing
go run ./example 1000 > out.json
```

To repeat the whole-program measurement on any branch:

```bash
go build -o /tmp/dbf-example ./example
/usr/bin/time -v /tmp/dbf-example 1000000 > /dev/null
```

Run the tests and the branch's own benchmarks:

```bash
go test ./...
go test -run '^$' -bench . -benchmem ./...
```

The credentials in the compose file and the examples are for local use only.

## Project layout

| Path | Contents |
|---|---|
| `sql2json.go` | The conversion functions of the current branch |
| `sql2json_test.go` | Unit tests and benchmarks |
| `example/` | Command-line program that reads `dummy` and prints JSON |
| `db/` | Compose file, table schema and data generator (`main` only) |

## License

[MIT](LICENSE)
