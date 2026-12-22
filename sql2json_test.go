package dbf

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"github.com/DATA-DOG/go-sqlmock"
	"log"
	"reflect"
	"strings"
	"testing"
)

func TestRow2Json(t *testing.T) {
	// define test cases
	tests := []struct {
		name     string
		columns  []*sql.ColumnType
		values   []sql.RawBytes
		expected string
		isErr    bool
	}{
		{
			name:     "Empty input",
			columns:  []*sql.ColumnType{},
			values:   []sql.RawBytes{},
			expected: "",
			isErr:    true,
		},
		{
			name: "Single column with single value",
			columns: []*sql.ColumnType{
				mockColumnType("id", "INT"),
			},
			values:   []sql.RawBytes{[]byte{'1'}},
			expected: `{"id":1}`,
			isErr:    false,
		},
		{ // assuming error occurs when column and value numbers are mismatched
			name:    "Mismatched column and value count",
			columns: []*sql.ColumnType{},
			values:  []sql.RawBytes{[]byte{'1'}},
			isErr:   true,
		},
		{ // normal behavior
			name: "Mismatched column and value count",
			columns: []*sql.ColumnType{
				mockColumnType("id", "INT"),
				mockColumnType("name", "VARCHAR"),
			},
			values:   []sql.RawBytes{[]byte{'1'}, []byte{'f', 'o', 'o'}},
			expected: `{"id":1,"name":"foo"}`,
			isErr:    false,
		},
		{ // normal behavior with composite column names
			name: "Mismatched column and value count",
			columns: []*sql.ColumnType{
				mockColumnType("id", "INT"),
				mockColumnType("name", "VARCHAR"),
				mockColumnType("foo_bar", "VARCHAR"),
			},
			values:   []sql.RawBytes{[]byte{'1'}, []byte{'f', 'o', 'o'}, []byte{'b', 'a', 'z'}},
			expected: `{"id":1,"name":"foo","foo_bar":"baz"}`,
			isErr:    false,
		},
		{ // normal behavior with difference column types
			name: "Mismatched column and value count",
			columns: []*sql.ColumnType{
				mockColumnType("id", "INT"),
				mockColumnType("name", "VARCHAR"),
				mockColumnType("foo_bar", "VARCHAR"),
				mockColumnType("price", "DOUBLE"),
				mockColumnType("qty", "INT"),
			},
			values: []sql.RawBytes{
				[]byte{'1'},
				[]byte{'f', 'o', 'o'},
				[]byte{'b', 'a', 'z'},
				[]byte{'1', '.', '2', '3'},
				[]byte{'1', '0'}},
			expected: `{"id":1,"name":"foo","foo_bar":"baz","price":1.23,"qty":10}`,
			isErr:    false,
		},
	}

	// test loop
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			output, err := Row2Json(test.columns, test.values)
			if (err != nil) != test.isErr {
				t.Errorf("Got unexpected error: %v", err)
			}
			if !test.isErr && !reflect.DeepEqual(output, test.expected) {
				t.Errorf("Expected %s, but got %s", test.expected, output)
			}
		})
	}
}

func BenchmarkRow2Json(b *testing.B) {
	columns := []*sql.ColumnType{
		mockColumnType("id", "INT"),
		mockColumnType("name", "VARCHAR"),
		mockColumnType("foo_bar", "VARCHAR"),
		mockColumnType("price", "DOUBLE"),
		mockColumnType("qty", "INT"),
	}
	values := []sql.RawBytes{
		[]byte{'1'},
		[]byte{'f', 'o', 'o'},
		[]byte{'b', 'a', 'z'},
		[]byte{'1', '.', '2', '3'},
		[]byte{'1', '0'}}
	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_, err := Row2Json(columns, values)
		if err != nil {
			b.Fatalf("unexpected error: %v", err)
		}
	}
}

func TestWriteEscaped(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{"should keep text when nothing needs escaping", "Hello World", `Hello World`},
		{"should write nothing when input is empty", "", ``},
		{"should keep multibyte characters when input is UTF-8", "Hello 世界 👋🏾", `Hello 世界 👋🏾`},
		{"should use short escapes when they exist", "Test\n\t\r\b\f\"\\/", `Test\n\t\r\b\f\"\\\/`},
		{"should write four hex digits when control character has no short escape", "a\x00b\x01c\x1fd\x7f", `a\u0000b\u0001c\u001fd\u007f`},
		{"should write U+FFFD when bytes are not valid UTF-8", "a\xffb\xe4\xb8", `a\ufffdb\ufffd\ufffd`},
		{"should keep U+FFFD when input already contains it", "a\ufffdb", "a\ufffdb"},
		{"should escape both ends when special characters surround text", "\"a\"", `\"a\"`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var buff bytes.Buffer
			writeEscaped(&buff, []byte(test.input))
			if buff.String() != test.expected {
				t.Errorf("Expected %s, but got %s", test.expected, buff.String())
			}
		})
	}
}

func TestRow2JsonRoundTrip(t *testing.T) {
	columns := []*sql.ColumnType{mockColumnType("text", "VARCHAR")}
	for b := 0; b < 128; b++ {
		t.Run(fmt.Sprintf("should restore value when it contains byte 0x%02x", b), func(t *testing.T) {
			// "b" follows the byte so that a shortened \u escape would absorb it.
			value := "a" + string(rune(b)) + "b"
			output, err := Row2Json(columns, []sql.RawBytes{[]byte(value)})
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			var decoded map[string]string
			if err := json.Unmarshal([]byte(output), &decoded); err != nil {
				t.Fatalf("invalid JSON %q: %v", output, err)
			}
			if decoded["text"] != value {
				t.Errorf("Expected %q, but got %q", value, decoded["text"])
			}
		})
	}
}

func TestRow2JsonValues(t *testing.T) {
	tests := []struct {
		name       string
		columnName string
		columnType string
		value      sql.RawBytes
		expected   string
	}{
		{"should write null when string is NULL", "v", "VARCHAR", nil, `{"v":null}`},
		{"should write empty string when string is empty", "v", "VARCHAR", sql.RawBytes{}, `{"v":""}`},
		{"should write null when number is NULL", "v", "BIGINT", nil, `{"v":null}`},
		{"should write null when number is empty", "v", "BIGINT", sql.RawBytes{}, `{"v":null}`},
		{"should write number when type is UNSIGNED TINYINT", "v", "UNSIGNED TINYINT", sql.RawBytes("5"), `{"v":5}`},
		{"should write number when type is UNSIGNED SMALLINT", "v", "UNSIGNED SMALLINT", sql.RawBytes("5"), `{"v":5}`},
		{"should write number when type is UNSIGNED MEDIUMINT", "v", "UNSIGNED MEDIUMINT", sql.RawBytes("5"), `{"v":5}`},
		{"should write number when type is UNSIGNED INT", "v", "UNSIGNED INT", sql.RawBytes("5"), `{"v":5}`},
		{"should keep all digits when UNSIGNED BIGINT is at maximum", "v", "UNSIGNED BIGINT", sql.RawBytes("18446744073709551615"), `{"v":18446744073709551615}`},
		{"should drop leading zeros when DECIMAL is ZEROFILL", "v", "DECIMAL", sql.RawBytes("000001.50"), `{"v":1.50}`},
		{"should keep one zero when number is below one", "v", "DECIMAL", sql.RawBytes("000.50"), `{"v":0.50}`},
		{"should keep zero when number is zero", "v", "DECIMAL", sql.RawBytes("000"), `{"v":0}`},
		{"should keep leading zeros when type is a string", "v", "VARCHAR", sql.RawBytes("007"), `{"v":"007"}`},
		{"should escape column name when it has special characters", "a\"\n", "INT", sql.RawBytes("1"), `{"a\"\n":1}`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			columns := []*sql.ColumnType{mockColumnType(test.columnName, test.columnType)}
			output, err := Row2Json(columns, []sql.RawBytes{test.value})
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if output != test.expected {
				t.Errorf("Expected %s, but got %s", test.expected, output)
			}
			if !json.Valid([]byte(output)) {
				t.Errorf("invalid JSON: %s", output)
			}
		})
	}
}

func TestWriteRowJson(t *testing.T) {
	columns := []*sql.ColumnType{mockColumnType("id", "INT")}

	t.Run("should append rows when buffer is shared", func(t *testing.T) {
		var buff bytes.Buffer
		for _, value := range []string{"1", "2"} {
			if err := WriteRowJson(&buff, columns, []sql.RawBytes{sql.RawBytes(value)}); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		}
		if expected := `{"id":1}{"id":2}`; buff.String() != expected {
			t.Errorf("Expected %s, but got %s", expected, buff.String())
		}
	})

	t.Run("should leave buffer unchanged when columns do not match values", func(t *testing.T) {
		buff := bytes.NewBufferString("[")
		if err := WriteRowJson(buff, columns, []sql.RawBytes{nil, nil}); err == nil {
			t.Error("Expected error, but got nil")
		}
		if buff.String() != "[" {
			t.Errorf("Expected unchanged buffer, but got %s", buff.String())
		}
	})

	t.Run("should not allocate when buffer is reused", func(t *testing.T) {
		var buff bytes.Buffer
		columns := []*sql.ColumnType{mockColumnType("name_longer_than_the_32_byte_stack_buffer", "INT")}
		values := []sql.RawBytes{sql.RawBytes("1")}
		allocations := testing.AllocsPerRun(100, func() {
			buff.Reset()
			if err := WriteRowJson(&buff, columns, values); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
		if allocations != 0 {
			t.Errorf("Expected 0 allocations, but got %v", allocations)
		}
	})
}

func mockSampleValue(t string) interface{} {
	switch strings.ToUpper(t) {
	case "TINYINT":
		return 1
	case "SMALLINT":
		return 0
	case "MEDIUMINT":
		return 0
	case "BIGINT":
		return 0
	case "INT":
		return 0
	case "INT1":
		return 0
	case "INT2":
		return 0
	case "INT3":
		return 0
	case "INT4":
		return 0
	case "INT8":
		return 0
	case "BOOL":
		return 0
	case "BOOLEAN":
		return false
	case "DECIMAL":
		return 1.23
	case "DEC":
		return 1.23
	case "NUMERIC":
		return 1.23
	case "FIXED":
		return 1.23
	case "NUMBER":
		return 1.23
	case "FLOAT":
		return 1.23
	case "DOUBLE":
		return 1.23
	default:
		return ""
	}
}

// mockColumnType mock sql.ColumnType for testing
func mockColumnType(colName string, colType string) *sql.ColumnType {
	db, mock, _ := sqlmock.New()
	column1 := mock.NewColumn(colName).OfType(colType, mockSampleValue(colType)).Nullable(true)
	rows := mock.NewRowsWithColumnDefinition(column1)
	rows.AddRow("foo")
	mock.ExpectQuery("SELECT 1").WillReturnRows(rows)
	query, _ := db.Query("SELECT 1")
	columns, err := query.ColumnTypes()
	if err != nil {
		panic(err)
	}
	if len(columns) != 1 {
		log.Fatalf("unexpected column count: %d", len(columns))
	}
	return columns[0]
}

func BenchmarkWriteEscaped(b *testing.B) {
	var buff bytes.Buffer
	value := []byte("Hello World")
	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		buff.Reset()
		writeEscaped(&buff, value)
	}
}

func TestIsDigit(t *testing.T) {
	tests := []struct {
		name     string
		input    *sql.ColumnType
		expected bool
	}{
		{
			name:     "Integer Value",
			input:    mockColumnType("id", "INT"),
			expected: true,
		},
		{
			name:     "Boolean Value",
			input:    mockColumnType("active", "BOOLEAN"),
			expected: true,
		},
		{
			name:     "Float Value",
			input:    mockColumnType("percentage", "FLOAT"),
			expected: true,
		},
		{
			name:     "Numeric Value",
			input:    mockColumnType("points", "NUMERIC"),
			expected: true,
		},
		{
			name:     "Varchar Value",
			input:    mockColumnType("name", "VARCHAR"),
			expected: false,
		},
		{
			name:     "Text Value",
			input:    mockColumnType("description", "TEXT"),
			expected: false,
		},
		{
			name:     "Date Value",
			input:    mockColumnType("created_at", "DATE"),
			expected: false,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			result := isDigit(test.input)
			if result != test.expected {
				t.Errorf("Expected %v, got %v", test.expected, result)
			}
		})
	}
}

func BenchmarkIsDigit(b *testing.B) {
	column := mockColumnType("id", "INT")
	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		isDigit(column)
	}
}

func TestIsNum(t *testing.T) {
	tests := []struct {
		name     string
		input    *sql.ColumnType
		expected bool
	}{
		{
			name:     "Integer Value",
			input:    mockColumnType("id", "INT"),
			expected: true,
		},
		{
			name:     "Varchar Value",
			input:    mockColumnType("name", "VARCHAR"),
			expected: false,
		},
		{
			name:     "Boolean Value",
			input:    mockColumnType("active", "BOOLEAN"),
			expected: false,
		},
		{
			name:     "Float Value",
			input:    mockColumnType("percentage", "FLOAT"),
			expected: true,
		},
		{
			name:     "Double Value",
			input:    mockColumnType("price", "DOUBLE"),
			expected: true,
		},
		{
			name:     "Date Value",
			input:    mockColumnType("created_at", "DATE"),
			expected: false,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			result := isNum(test.input)
			if result != test.expected {
				t.Errorf("Expected %v, got %v", test.expected, result)
			}
		})
	}
}

func BenchmarkIsNum(b *testing.B) {
	column := mockColumnType("id", "INT")
	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		isNum(column)
	}
}
