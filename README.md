# dbf

Three ways to turn a SQL result set into JSON in Go, and what each one costs in
time, memory and allocations.

Every approach lives in its own branch. All of them use `database/sql` with
[go-sql-driver/mysql](https://github.com/go-sql-driver/mysql) and produce the
same output, a JSON array of objects, from the same table.

## Approaches

| Branch | Idea | Library API | Schema known in advance |
|---|---|---|---|
| [`main`](https://github.com/oleg578/dbf/tree/main) | Scan into a typed struct, encode it with `encoding/json`, stream row by row | `AnyToJson(any) ([]byte, error)` | Yes |
| [`mapping`](https://github.com/oleg578/dbf/tree/mapping) | Scan into `[]interface{}`, build a `map[string]interface{}` per row, encode it with `encoding/json`, stream row by row | `Row2Json([]*sql.ColumnType, []interface{}) ([]byte, error)`, `Row2Map` | No |
| [`slicing`](https://github.com/oleg578/dbf/tree/slicing) | Scan into reusable `sql.RawBytes`, write JSON by hand, stream row by row | `WriteRowJson(*bytes.Buffer, []*sql.ColumnType, []sql.RawBytes) error`, `Row2Json` | No |

All three stream the result: they hold one row at a time, not the whole result set.

## Performance

**`slicing` is the fastest, `main` is close behind and makes the fewest
allocations.** `mapping` takes three to four times as long. All three run in
constant memory.

### Whole program, 1,000,000 rows

The unmodified `example` program of each branch, output sent to `/dev/null`
(120 MB of JSON). Median of 5 runs, measured with `/usr/bin/time`.

| Branch | Wall time | CPU time (user + sys) | Peak RSS |
|---|---:|---:|---:|
| `main` | 0.91 s | 0.92 s | 14 MiB |
| `mapping` | 3.11 s | 3.27 s | 14 MiB |
| `slicing` | **0.75 s** | **0.75 s** | 13 MiB |

### Query to JSON

One operation is the query, the scan of all rows and the JSON encoding.
Median of 8 runs.

| Rows | Metric | `main` | `mapping` | `slicing` |
|---:|---|---:|---:|---:|
| 1 | time | 89.3 µs | 92.8 µs | 92.1 µs |
| 1 | memory | **5.4 KiB** | 6.8 KiB | 6.1 KiB |
| 1 | allocations | **31** | 66 | 38 |
| 1,000 | time | 1.14 ms | 3.32 ms | **1.01 ms** |
| 1,000 | memory | 77 KiB | 1036 KiB | **49 KiB** |
| 1,000 | allocations | **3,030** | 33,555 | 3,530 |
| 100,000 | time | 86.0 ms | 304.0 ms | **72.0 ms** |
| 100,000 | memory | 7.0 MiB | 101.2 MiB | **4.4 MiB** |
| 100,000 | allocations | **300,000** | 3,379,600 | 375,000 |

Memory here is the total allocated per operation, not the peak.
The time differences at 1 row are not statistically significant.

### Encoding a single row

One row already scanned, no database access. Median of 8 runs.

| Branch | Function | Time | Memory | Allocations |
|---|---|---:|---:|---:|
| `main` | `AnyToJson` | 602 ns | 272 B | 3 |
| `mapping` | `Row2Json` | 2466 ns | 1184 B | 27 |
| `slicing` | `Row2Json` | 424 ns | 432 B | 2 |
| `slicing` | `WriteRowJson`, reused buffer | **263 ns** | **0 B** | **0** |

### Reading the results

- `main` reuses one struct, one encoder and one buffer for all rows, which leaves
  about 3 allocations per row. Compared with the previous version, which collected
  all rows and encoded them at once (`25c84d4`), a 100,000-row query is 13% faster
  and allocates 7 MiB instead of 127 MiB, but a 1,000-row query is 21% slower
  (0.93 → 1.13 ms).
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

- Commits: `main` `1c3acdc`, `mapping` `054ac16`, `slicing` `03b7d58`.
- Intel Core i5-1135G7, Linux 7.3, Go 1.27.5, MariaDB 13.1.2 in a local container.
- The table is the one created by `db/filldb.go`. `description` is always `NULL`.
- Branches were run in turn, not one after another, to even out thermal and
  background noise. Go benchmark results were compared with `benchstat`.
- The outputs of all three programs for 1,000,000 rows were parsed and are equal.
- The query and single-row tables come from a common benchmark written for this
  comparison; it is not part of the repository. The benchmarks inside each branch
  use different input data, so do not compare their numbers across branches.

## Limitations

| Branch | Behaviour to know about |
|---|---|
| `main` | Needs a Go struct for every query, by design. Nullable columns need a pointer field (`*string`); an `interface{}` field receives `[]byte` from the driver, which `encoding/json` writes as base64. |
| `mapping` | Fails with an error when two columns have the same name, because a map keeps only one of them; use aliases in the query. `Row2Map` has no column order, `Row2Json` keeps it. Binary data and column types behave as in `slicing`. |
| `slicing` | Bytes that are not valid UTF-8 are replaced with U+FFFD, as `encoding/json` does, so binary `BLOB` data does not survive; encode it in the query, for example with `TO_BASE64`. Column types are recognised by their MySQL names; numbers of other types are written as strings. |

## Conclusions

**How the result set is processed matters more than how it is encoded.** The
largest memory saving came from not collecting rows, not from hand-written JSON.

1. **Streaming decides memory use.** While `main` and `mapping` collected the whole
   result set, 1,000,000 rows took 736 and 1209 MiB. Writing row by row, all three
   need 13–14 MiB. Streaming has a price: `main` became 21% slower on 1,000 rows,
   and an error halfway through leaves partial JSON already sent.
2. **Flexibility is expensive when every row pays for it.** `mapping` is three to
   four times slower, with about 34 allocations per row against 3–4. `slicing` does
   not know the schema in advance either, yet it is the fastest. The cost comes from
   maps, values boxed in `interface{}` and reflection, not from a dynamic schema.
3. **Hand-written JSON gains less than it seems.** `slicing` is 16–18% faster than
   `main` on 100,000 rows and more. In return, escaping, `NULL`, UTF-8 and
   `UNSIGNED` numbers become your responsibility, and early versions got each of
   them wrong.
4. **Fast code has to be correct first.** `slicing` was fast partly because it did
   not escape strings. The first version with escaping made a 100,000-row query 37%
   slower; writing straight into a shared buffer won the time back.
5. **Take types from the schema, do not guess them from values.** Guessing turned
   the string `"007"` into `7` and cost `DECIMAL` values their precision. An
   `interface{}` field in a struct is risky too: `main` wrote text as base64.
6. **Test data can hide bugs.** In the test table `description` is always `NULL`,
   and there are no control characters or `UNSIGNED` columns. The outputs of all
   three branches matched while each of them had bugs.

These results come from one machine, a local database, one table with 6 columns and
no concurrent load. Over a network the relative difference is likely to be smaller,
and wide tables or long texts may change the ratio.

## Which one to choose

Start with `main`, and move to another approach when the schema or a profiler gives
a reason to.

- **The schema is known:** `main`. It is the simplest, the compiler checks the types,
  and its speed is close to the best.
- **The schema is dynamic and rows have to be inspected or changed before
  encoding:** `mapping`, through `Row2Map`.
- **The schema is dynamic with no processing in between, or speed matters most:**
  `slicing`.

## Getting started

Requirements: Go 1.27.5 or newer, and Docker or Podman with Compose.

Start MariaDB on port 3307 and create the `dummy` table. The `db` directory exists
only in `main`; the running database works for all three branches:

```bash
git switch main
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

Switch branches to try another approach:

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
