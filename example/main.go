package main

import (
	"bufio"
	"bytes"
	"context"
	"database/sql"
	"dbf"
	"fmt"
	_ "github.com/go-sql-driver/mysql"
	"log"
	"os"
	"strconv"
	"time"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Println("Usage: db2json <number-rows>")
		os.Exit(1)
	}
	numbRows, _ := strconv.ParseInt(os.Args[1], 10, 64)
	db, err := sql.Open("mysql", "root:admin@tcp(127.0.0.1:3307)/test")
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	q := "SELECT * FROM `dummy` LIMIT ?"
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	con, errCon := db.Conn(ctx)
	if errCon != nil {
		log.Fatal(errCon)
	}
	defer con.Close()

	rs, errRs := con.QueryContext(ctx, q, numbRows)
	if errRs != nil {
		log.Fatalf("query: %v", errRs)
	}
	defer rs.Close()

	// create new buffer
	writer := bufio.NewWriter(os.Stdout)
	defer writer.Flush()

	writer.WriteByte('[')
	startTime := time.Now()

	// get a columnTypes list
	columns, err := rs.ColumnTypes()
	if err != nil {
		log.Fatalf("fault get column types: %v", err)
	}
	values := make([]sql.RawBytes, len(columns))
	valuePointers := make([]interface{}, len(values))
	for i := range values {
		valuePointers[i] = &values[i]
	}
	var counter int64
	var row bytes.Buffer // reused for every row
	for rs.Next() {
		if err := rs.Scan(valuePointers...); err != nil {
			log.Fatalf("fault scan: %v", err)
		}
		row.Reset()
		if counter > 0 {
			row.WriteByte(',')
		}
		if err := dbf.WriteRowJson(&row, columns, values); err != nil {
			log.Fatalf("fault write row json: %v", err)
		}
		if _, err := writer.Write(row.Bytes()); err != nil {
			log.Fatalf("fault write row: %v", err)
		}
		counter++
	}
	writer.WriteByte(']')
	if err := rs.Err(); err != nil {
		log.Fatalf("rows row: %v", err)
	}
	_, _ = os.Stderr.WriteString(
		fmt.Sprintf("Elapsed time: %v ms, ", time.Since(startTime).Milliseconds()))
	_, _ = os.Stderr.WriteString(printMemUsage())
	_, _ = os.Stderr.WriteString(
		fmt.Sprintf("%d records read\n", counter))
	if err := writer.Flush(); err != nil {
		log.Fatalf("flush out error: %v", err)
	}
}
