package main

import (
	"bufio"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	_ "github.com/go-sql-driver/mysql"
	"log"
	"os"
	"strconv"
	"time"
)

func main() {
	const DSN = "root:admin@tcp(127.0.0.1:3307)/test"

	if len(os.Args) < 2 {
		fmt.Println("Usage: db2json <number-rows>")
		os.Exit(1)
	}
	numbRows, _ := strconv.ParseInt(os.Args[1], 10, 64)
	db, err := sql.Open("mysql", DSN)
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

	var counter int64
	var dmy Dummy        // reused for every row, Scan overwrites all fields
	var row bytes.Buffer // reused for every row
	encoder := json.NewEncoder(&row)

	writer.WriteByte('[')
	for rs.Next() {
		if err := rs.Scan(
			&dmy.ID,
			&dmy.Product,
			&dmy.Description,
			&dmy.Price,
			&dmy.Qty,
			&dmy.Date); err != nil {
			log.Fatalf("fault scan: %v", err)
		}
		row.Reset()
		if counter > 0 {
			row.WriteByte(',')
		}
		if err := encoder.Encode(&dmy); err != nil {
			log.Fatalf("fault encode: %v", err)
		}
		row.Truncate(row.Len() - 1) // Encode ends every value with a newline
		if _, err := writer.Write(row.Bytes()); err != nil {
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

	_, _ = os.Stderr.WriteString(fmt.Sprintf("Elapsed time: %v ms, ", endTime.Sub(startTime).Milliseconds()))
	_, _ = os.Stderr.WriteString(printMemUsage())
	_, _ = os.Stderr.WriteString(fmt.Sprintf("%d records read\n", counter))
}
