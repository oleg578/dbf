package main

import (
	"bufio"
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

	writer := bufio.NewWriter(os.Stdout)

	startTime := time.Now()

	// get a columnTypes list
	columns, err := rs.ColumnTypes()
	if err != nil {
		log.Fatalf("fault columns: %v", err)
	}
	values := make([]interface{}, len(columns))
	valuePointers := make([]interface{}, len(values))
	for i := range values {
		valuePointers[i] = &values[i]
	}
	var counter int64

	writer.WriteByte('[')
	for rs.Next() {
		if err := rs.Scan(valuePointers...); err != nil {
			log.Fatalf("fault scan: %v", err)
		}
		row, errRow := dbf.Row2Json(columns, values)
		if errRow != nil {
			log.Fatalf("fault row2json: %v", errRow)
		}
		if counter > 0 {
			writer.WriteByte(',')
		}
		if _, err := writer.Write(row); err != nil {
			log.Fatalf("fault write row: %v", err)
		}
		counter++
	}
	if err := rs.Err(); err != nil {
		log.Fatalf("rows row: %v", err)
	}
	writer.WriteByte(']')
	if err := writer.Flush(); err != nil {
		log.Fatalf("flush out error: %v", err)
	}

	endTime := time.Now()

	_, _ = os.Stderr.WriteString(
		fmt.Sprintf("Elapsed time: %v ms, ", endTime.Sub(startTime).Milliseconds()))
	_, _ = os.Stderr.WriteString(printMemUsage())
	_, _ = os.Stderr.WriteString(
		fmt.Sprintf("%d records read\n", counter))

}
