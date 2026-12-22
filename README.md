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
| [`mapping`](https://github.com/oleg578/dbf/tree/mapping) | Scan into `[]interface{}`, build a `map[string]interface{}` per row, encode it with `encoding/json`, stream row by row | `Row2Json([]*sql.ColumnType, []interface{}) ([]byte, error)`, `Row2Map` | No |
| [`slicing`](https://github.com/oleg578/dbf/tree/slicing) | Scan into reusable `sql.RawBytes`, write JSON by hand, stream row by row | `WriteRowJson(*bytes.Buffer, []*sql.ColumnType, []sql.RawBytes) error`, `Row2Json` | No |

`main` holds the whole result set in memory before encoding it. `mapping` and
`slicing` hold one row at a time.

## Performance

**`slicing` is the fastest on large result sets, runs in constant memory and
allocates the least.** `main` is as fast on 1,000 rows, but its memory grows with
the result set. `mapping` also runs in constant memory, but takes about three times
as long as `main`.

### Whole program, 1,000,000 rows

The unmodified `example` program of each branch, output sent to `/dev/null`
(120 MB of JSON). Median of 5 runs, measured with `/usr/bin/time`.

| Branch | Wall time | CPU time (user + sys) | Peak RSS |
|---|---:|---:|---:|
| `main` | 1.13 s | 1.59 s | 736 MiB |
| `mapping` | 3.16 s | 3.31 s | 15 MiB |
| `slicing` | **0.78 s** | **0.78 s** | **13 MiB** |

### Query to JSON

One operation is the query, the scan of all rows and the JSON encoding.
Median of 8 runs.

| Rows | Metric | `main` | `mapping` | `slicing` |
|---:|---|---:|---:|---:|
| 1 | time | 83.9 µs | 87.8 µs | 86.3 µs |
| 1 | memory | **1.5 KiB** | 6.9 KiB | 6.1 KiB |
| 1 | allocations | **32** | 66 | 38 |
| 1,000 | time | 0.96 ms | 3.33 ms | 0.97 ms |
| 1,000 | memory | 503 KiB | 1036 KiB | **49 KiB** |
| 1,000 | allocations | 4,042 | 33,555 | **3,530** |
| 100,000 | time | 97.8 ms | 299.9 ms | **73.6 ms** |
| 100,000 | memory | 127.1 MiB | 101.2 MiB | **4.4 MiB** |
| 100,000 | allocations | 400,100 | 3,379,600 | **375,000** |

Memory here is the total allocated per operation, not the peak.
The time differences between `main` and `slicing` at 1 and 1,000 rows are not
statistically significant.

### Encoding a single row

One row already scanned, no database access. Median of 8 runs.

| Branch | Function | Time | Memory | Allocations |
|---|---|---:|---:|---:|
| `main` | `AnyToJson` | 604 ns | 304 B | 3 |
| `mapping` | `Row2Json` | 2493 ns | 1184 B | 27 |
| `slicing` | `Row2Json` | 424 ns | 432 B | 2 |
| `slicing` | `WriteRowJson`, reused buffer | **263 ns** | **0 B** | **0** |

### Reading the results

- `main` makes about 4 allocations per row, but growing the result slice and
  buffering the full JSON dominate its memory use.
- `mapping` pays for a map, boxed values and reflection on every row: about
  34 allocations per row. They are short-lived, so its peak memory does not grow
  with the number of rows.
- `slicing` writes every row into one reused buffer, so encoding allocates nothing.
  The remaining allocations (about 4 per row) come from the driver and `Scan`.
  Its peak memory does not grow with the number of rows.
- Use `Row2Json` in `slicing` for single rows only: it allocates a buffer and a
  string on every call.
- For a handful of rows the database round trip dominates and speed is not a
  reason to choose between the branches.

### Method

- Commits: `main` `25c84d4`, `mapping` `054ac16`, `slicing` `03b7d58`.
- Intel Core i5-1135G7, Linux 7.3, Go 1.27.5, MariaDB 13.1.2 in a local container.
- The table is the one created by `db/filldb.go`. `description` is always `NULL`.
- Branches were run in turn, not one after another, to even out thermal and
  background noise. Go benchmark results were compared with `benchstat`.
- The outputs of all three programs for 1,000,000 rows were parsed and are equal.
- The query and single-row tables come from a common benchmark written for this
  comparison; it is not part of the repository. The benchmarks inside each branch
  use different input data, so do not compare their numbers across branches.
- Do not compare the `Elapsed time` printed by the examples either: `main` stops
  its timer before writing the output, the other two include it.

## Limitations

| Branch | Behaviour to know about |
|---|---|
| `main` | Needs a Go struct for every query. Memory grows with the result set. An empty result is encoded as `null`, not `[]`. |
| `mapping` | Fails with an error when two columns have the same name, because a map keeps only one of them; use aliases in the query. `Row2Map` has no column order, `Row2Json` keeps it. Binary data and column types behave as in `slicing`. |
| `slicing` | Bytes that are not valid UTF-8 are replaced with U+FFFD, as `encoding/json` does, so binary `BLOB` data does not survive; encode it in the query, for example with `TO_BASE64`. Column types are recognised by their MySQL names; numbers of other types are written as strings. |

## Which one to choose

- **The schema is known and the result fits in memory:** `main`.
- **The schema is dynamic and rows have to be inspected or changed before
  encoding:** `mapping`, through `Row2Map`.
- **Large exports, or a dynamic schema with no processing in between:** `slicing`.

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
