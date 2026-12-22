package dbf

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
)

// Row2Json returns one row as a JSON object with keys in column order.
func Row2Json(columns []*sql.ColumnType, values []interface{}) ([]byte, error) {
	rowMap, err := Row2Map(columns, values)
	if err != nil {
		return nil, err
	}
	// json.Marshal sorts map keys, so the object is written column by column.
	var buff bytes.Buffer
	encoder := json.NewEncoder(&buff)
	buff.WriteByte('{')
	for i, col := range columns {
		if i > 0 {
			buff.WriteByte(',')
		}
		if err := encoder.Encode(col.Name()); err != nil {
			return nil, fmt.Errorf("column name %q: %w", col.Name(), err)
		}
		buff.Truncate(buff.Len() - 1) // Encode ends every value with a newline
		buff.WriteByte(':')
		if err := encoder.Encode(rowMap[col.Name()]); err != nil {
			return nil, fmt.Errorf("column %q: %w", col.Name(), err)
		}
		buff.Truncate(buff.Len() - 1)
	}
	buff.WriteByte('}')
	return buff.Bytes(), nil
}

// Row2Map returns one row as a map from column name to value. It fails when two
// columns have the same name, because a map would keep only one of them.
func Row2Map(columns []*sql.ColumnType, values []interface{}) (map[string]interface{}, error) {
	if len(columns) != len(values) {
		return nil, errors.New("columns and values length not equal")
	}
	rowMap := make(map[string]interface{}, len(columns))
	for i, col := range columns {
		if _, exists := rowMap[col.Name()]; exists {
			return nil, fmt.Errorf("duplicate column name %q", col.Name())
		}
		rowMap[col.Name()] = assignCellValue(col, values[i])
	}
	return rowMap, nil
}

// assignCellValue converts raw bytes by the type of the column, not by their content.
// Numbers become json.Number, which keeps every digit. Other values are returned as is.
func assignCellValue(column *sql.ColumnType, val interface{}) interface{} {
	b, ok := val.([]byte)
	if !ok {
		return val
	}
	if b == nil {
		return nil
	}
	if isNumeric(column) {
		return json.Number(trimLeadingZeros(b))
	}
	return string(b)
}

func isNumeric(column *sql.ColumnType) bool {
	switch column.DatabaseTypeName() {
	case "TINYINT", "SMALLINT", "MEDIUMINT", "INT", "BIGINT",
		"UNSIGNED TINYINT", "UNSIGNED SMALLINT", "UNSIGNED MEDIUMINT", "UNSIGNED INT", "UNSIGNED BIGINT",
		"DECIMAL", "FLOAT", "DOUBLE":
		return true
	default:
		return false
	}
}

// trimLeadingZeros drops the zeros that ZEROFILL columns add and JSON does not allow.
func trimLeadingZeros(number []byte) []byte {
	for len(number) > 1 && number[0] == '0' && number[1] >= '0' && number[1] <= '9' {
		number = number[1:]
	}
	return number
}
