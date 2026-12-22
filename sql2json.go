package dbf

import (
	"bytes"
	"database/sql"
	"errors"
	"unicode/utf8"
)

func isDigit(c *sql.ColumnType) bool {
	switch c.DatabaseTypeName() {
	case "TINYINT", "UNSIGNED TINYINT":
		return true
	case "SMALLINT", "UNSIGNED SMALLINT":
		return true
	case "MEDIUMINT", "UNSIGNED MEDIUMINT":
		return true
	case "BIGINT", "UNSIGNED BIGINT":
		return true
	case "INT", "UNSIGNED INT":
		return true
	case "INT1":
		return true
	case "INT2":
		return true
	case "INT3":
		return true
	case "INT4":
		return true
	case "INT8":
		return true
	case "BOOL":
		return true
	case "BOOLEAN":
		return true
	case "DECIMAL":
		return true
	case "DEC":
		return true
	case "NUMERIC":
		return true
	case "FIXED":
		return true
	case "NUMBER":
		return true
	case "FLOAT":
		return true
	case "DOUBLE":
		return true
	default:
		return false
	}
}

func isNum(c *sql.ColumnType) bool {
	t := c.ScanType().Kind()
	if t > 1 && t < 15 {
		return true
	}
	return false
}

const hexDigits = "0123456789abcdef"

// writeEscaped writes value to buff as the content of a JSON string, without the quotes.
// Bytes that need no escaping are copied in whole runs. Bytes that are not valid UTF-8
// are replaced with U+FFFD, as encoding/json does.
func writeEscaped(buff *bytes.Buffer, value []byte) {
	start := 0
	for i := 0; i < len(value); {
		b := value[i]
		if b >= utf8.RuneSelf {
			r, size := utf8.DecodeRune(value[i:])
			if r == utf8.RuneError && size == 1 {
				buff.Write(value[start:i])
				buff.WriteString(`\ufffd`)
				start = i + 1
			}
			i += size
			continue
		}
		i++
		if b >= 0x20 && b != '"' && b != '\\' && b != '/' && b != 0x7f {
			continue
		}
		buff.Write(value[start : i-1])
		start = i
		buff.WriteByte('\\')
		switch b {
		case '"', '\\', '/':
			buff.WriteByte(b)
		case '\n':
			buff.WriteByte('n')
		case '\r':
			buff.WriteByte('r')
		case '\t':
			buff.WriteByte('t')
		case '\b':
			buff.WriteByte('b')
		case '\f':
			buff.WriteByte('f')
		default:
			buff.WriteString("u00")
			buff.WriteByte(hexDigits[b>>4])
			buff.WriteByte(hexDigits[b&0xf])
		}
	}
	buff.Write(value[start:])
}

// writeNumber writes value to buff as a JSON number. ZEROFILL columns arrive with
// leading zeros, which JSON does not allow.
func writeNumber(buff *bytes.Buffer, value []byte) {
	for len(value) > 1 && value[0] == '0' && value[1] >= '0' && value[1] <= '9' {
		value = value[1:]
	}
	buff.Write(value)
}

// WriteRowJson appends one row to buff as a JSON object. Reuse the same buffer for
// all rows to avoid allocating memory for each of them. SQL NULL (a nil value) is
// written as null. Nothing is written when an error is returned.
func WriteRowJson(buff *bytes.Buffer, columns []*sql.ColumnType, values []sql.RawBytes) error {
	if len(values) == 0 {
		return errors.New("no data in values")
	}
	if len(columns) != len(values) {
		return errors.New("columns not corresponding to values")
	}

	// Estimate buffer size more accurately
	var estimatedSize int
	for i, val := range values {
		estimatedSize += len(columns[i].Name()) + len(val) + 6 // 6 is an overhead for JSON syntax
	}
	buff.Grow(estimatedSize * 2) // double the estimated size to reduce reallocations and have enough buffer space for escaped characters

	buff.WriteByte('{')
	for i, val := range values {
		if i > 0 {
			buff.WriteByte(',')
		}
		buff.WriteByte('"')
		writeEscaped(buff, []byte(columns[i].Name()))
		buff.WriteString(`":`)
		isNumber := isDigit(columns[i])
		switch {
		case val == nil, isNumber && len(val) == 0:
			buff.WriteString("null")
		case isNumber:
			writeNumber(buff, val)
		default:
			buff.WriteByte('"')
			writeEscaped(buff, val)
			buff.WriteByte('"')
		}
	}
	buff.WriteByte('}')

	return nil
}

// Row2Json returns one row as a JSON object. Use WriteRowJson to convert many rows.
func Row2Json(columns []*sql.ColumnType, values []sql.RawBytes) (string, error) {
	var buff bytes.Buffer
	if err := WriteRowJson(&buff, columns, values); err != nil {
		return "", err
	}
	return buff.String(), nil
}
