package dbf

import (
	"bytes"
	"database/sql"
	"errors"
)

func isDigit(c *sql.ColumnType) bool {
	switch c.DatabaseTypeName() {
	case "TINYINT":
		return true
	case "SMALLINT":
		return true
	case "MEDIUMINT":
		return true
	case "BIGINT":
		return true
	case "INT":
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
// Bytes that need no escaping are copied in whole runs.
func writeEscaped(buff *bytes.Buffer, value []byte) {
	start := 0
	for i, b := range value {
		if b >= 0x20 && b != '"' && b != '\\' && b != '/' && b != 0x7f {
			continue
		}
		buff.Write(value[start:i])
		start = i + 1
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

func Row2Json(columns []*sql.ColumnType, values []sql.RawBytes) (string, error) {
	if len(values) == 0 {
		return "", errors.New("no data in values")
	}
	if len(columns) != len(values) {
		return "", errors.New("columns not corresponding to values")
	}

	// Estimate buffer size more accurately
	var estimatedSize int
	for i, val := range values {
		estimatedSize += len(columns[i].Name()) + len(val) + 6 // 6 is an overhead for JSON syntax
	}
	var buff bytes.Buffer
	buff.Grow(estimatedSize * 2) // double the estimated size to reduce reallocations and have enough buffer space for escaped characters

	buff.WriteByte('{')
	for i, val := range values {
		buff.WriteByte('"')
		buff.WriteString(columns[i].Name())
		buff.WriteString(`":`)
		if len(val) > 0 {
			if !isDigit(columns[i]) {
				buff.WriteByte('"')
				writeEscaped(&buff, val)
				buff.WriteByte('"')
			} else {
				buff.Write(val)
			}
		} else {
			buff.WriteString("null")
		}
		if i != len(values)-1 {
			buff.WriteByte(',')
		}
	}
	buff.WriteByte('}')

	return buff.String(), nil
}
