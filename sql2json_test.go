package dbf

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"io"
	"reflect"
	"testing"
)

// column describes a result set column served by fakeRows.
type column struct {
	name     string
	typeName string
}

// fakeRows is an empty result set. With fakeConnector it is the smallest driver
// that yields real *sql.ColumnType values without a database.
type fakeRows struct{ columns []column }

func (r fakeRows) Columns() []string {
	names := make([]string, len(r.columns))
	for i, col := range r.columns {
		names[i] = col.name
	}
	return names
}
func (r fakeRows) Close() error                                { return nil }
func (r fakeRows) Next([]driver.Value) error                   { return io.EOF }
func (r fakeRows) ColumnTypeDatabaseTypeName(index int) string { return r.columns[index].typeName }

type fakeConnector struct{ rows fakeRows }

func (c fakeConnector) Connect(context.Context) (driver.Conn, error) { return fakeConn(c), nil }
func (c fakeConnector) Driver() driver.Driver                        { return nil }

type fakeConn struct{ rows fakeRows }

func (c fakeConn) Prepare(string) (driver.Stmt, error) { return nil, driver.ErrSkip }
func (c fakeConn) Close() error                        { return nil }
func (c fakeConn) Begin() (driver.Tx, error)           { return nil, driver.ErrSkip }
func (c fakeConn) QueryContext(context.Context, string, []driver.NamedValue) (driver.Rows, error) {
	return c.rows, nil
}

func fetchColumnTypes(tb testing.TB, columns ...column) []*sql.ColumnType {
	tb.Helper()
	db := sql.OpenDB(fakeConnector{fakeRows{columns}})
	defer db.Close()
	rows, err := db.Query("")
	if err != nil {
		tb.Fatalf("fake query: %v", err)
	}
	defer rows.Close()
	types, err := rows.ColumnTypes()
	if err != nil {
		tb.Fatalf("fake column types: %v", err)
	}
	return types
}

func TestRow2Json(t *testing.T) {
	tests := []struct {
		name     string
		columns  []column
		values   []interface{}
		expected string
		isErr    bool
	}{
		{"should write empty object when there are no columns", nil, nil, `{}`, false},
		{"should fail when columns and values differ in length", []column{{"id", "BIGINT"}, {"name", "VARCHAR"}}, []interface{}{1}, "", true},
		{"should fail when column names repeat", []column{{"id", "BIGINT"}, {"id", "BIGINT"}}, []interface{}{1, 2}, "", true},
		{"should keep column order when names are not sorted",
			[]column{{"id", "BIGINT"}, {"name", "VARCHAR"}, {"foo_bar", "VARCHAR"}, {"price", "DOUBLE"}, {"qty", "BIGINT"}},
			[]interface{}{int64(1), []byte("foo"), []byte("baz"), 1.23, int64(10)},
			`{"id":1,"name":"foo","foo_bar":"baz","price":1.23,"qty":10}`, false},
		{"should escape column name when it has special characters", []column{{"a\"\n", "BIGINT"}}, []interface{}{int64(1)}, `{"a\"\n":1}`, false},
		{"should keep string when text looks like a number", []column{{"v", "VARCHAR"}}, []interface{}{[]byte("007")}, `{"v":"007"}`, false},
		{"should keep string when text is NaN", []column{{"v", "VARCHAR"}}, []interface{}{[]byte("NaN")}, `{"v":"NaN"}`, false},
		{"should keep empty string when text is empty", []column{{"v", "VARCHAR"}}, []interface{}{[]byte{}}, `{"v":""}`, false},
		{"should write null when value is NULL", []column{{"v", "DECIMAL"}}, []interface{}{nil}, `{"v":null}`, false},
		{"should keep every digit when DECIMAL is long", []column{{"v", "DECIMAL"}}, []interface{}{[]byte("12345678901234567.89")}, `{"v":12345678901234567.89}`, false},
		{"should drop leading zeros when DECIMAL is ZEROFILL", []column{{"v", "DECIMAL"}}, []interface{}{[]byte("000001.50")}, `{"v":1.50}`, false},
		{"should keep one zero when DECIMAL is below one", []column{{"v", "DECIMAL"}}, []interface{}{[]byte("000.50")}, `{"v":0.50}`, false},
		{"should write number when integer arrives as bytes", []column{{"v", "UNSIGNED BIGINT"}}, []interface{}{[]byte("18446744073709551615")}, `{"v":18446744073709551615}`, false},
		{"should fail when numeric column holds text", []column{{"v", "DECIMAL"}}, []interface{}{[]byte("abc")}, "", true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			output, err := Row2Json(fetchColumnTypes(t, test.columns...), test.values)
			if (err != nil) != test.isErr {
				t.Fatalf("Got unexpected error: %v", err)
			}
			if string(output) != test.expected {
				t.Errorf("Expected %s, but got %s", test.expected, output)
			}
		})
	}
}

func TestRow2Map(t *testing.T) {
	tests := []struct {
		name     string
		columns  []column
		values   []interface{}
		expected map[string]interface{}
		isErr    bool
	}{
		{"should return empty map when there are no columns", nil, nil, map[string]interface{}{}, false},
		{"should fail when columns and values differ in length", []column{{"id", "BIGINT"}, {"name", "VARCHAR"}}, []interface{}{1}, nil, true},
		{"should fail when column names repeat", []column{{"id", "BIGINT"}, {"id", "BIGINT"}}, []interface{}{1, 2}, nil, true},
		{"should convert bytes by column type when both types are present",
			[]column{{"id", "BIGINT"}, {"code", "VARCHAR"}, {"price", "DECIMAL"}, {"note", "VARCHAR"}},
			[]interface{}{int64(1), []byte("007"), []byte("1.50"), nil},
			map[string]interface{}{"id": int64(1), "code": "007", "price": json.Number("1.50"), "note": nil}, false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			output, err := Row2Map(fetchColumnTypes(t, test.columns...), test.values)
			if (err != nil) != test.isErr {
				t.Fatalf("Got unexpected error: %v", err)
			}
			if !reflect.DeepEqual(output, test.expected) {
				t.Errorf("Expected %v, but got %v", test.expected, output)
			}
		})
	}
}

func benchmarkRow(b *testing.B) ([]*sql.ColumnType, []interface{}) {
	columns := fetchColumnTypes(b, column{"id", "BIGINT"}, column{"name", "VARCHAR"}, column{"foo_bar", "VARCHAR"},
		column{"price", "DOUBLE"}, column{"qty", "BIGINT"})
	return columns, []interface{}{int64(1), []byte("foo"), []byte("baz"), 1.23, int64(10)}
}

func BenchmarkRow2Json(b *testing.B) {
	columns, values := benchmarkRow(b)
	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if _, err := Row2Json(columns, values); err != nil {
			b.Fatalf("unexpected error: %v", err)
		}
	}
}

func BenchmarkRow2Map(b *testing.B) {
	columns, values := benchmarkRow(b)
	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if _, err := Row2Map(columns, values); err != nil {
			b.Fatalf("unexpected error: %v", err)
		}
	}
}
