// SPDX-License-Identifier: MIT
package main

import (
	"fmt"
	"os"
	"sort"
	"strconv"
	"time"
)

const batch = 128
const rounds = 64

type record struct {
	key     int
	payload []byte
}

func work(worker int) uint64 {
	var sum uint64
	for r := 0; r < rounds; r++ {
		rows := make([]record, 0, batch)
		for i := 0; i < batch; i++ {
			k := (i*13 + r*7 + worker) % 64
			buf := make([]byte, 64+k*32)
			for j := range buf {
				buf[j] = byte((i + r + worker + j) % 256)
			}
			rows = append(rows, record{k, buf})
		}
		sort.SliceStable(rows, func(i, j int) bool { return rows[i].key < rows[j].key })
		for _, row := range rows {
			sum += uint64(row.payload[0]) + uint64(row.key)
		}
	}
	return sum
}
func main() {
	if len(os.Args) != 2 {
		os.Exit(2)
	}
	n, e := strconv.Atoi(os.Args[1])
	if e != nil || n < 1 || n > 4 {
		os.Exit(2)
	}
	start := time.Now()
	results := make(chan uint64, n)
	for i := 0; i < n; i++ {
		go func(worker int) { results <- work(worker) }(i)
	}
	var total uint64
	for i := 0; i < n; i++ {
		total += <-results
	}
	fmt.Printf("records=%d checksum=%d elapsed_ns=%d\n", n*batch*rounds, total, time.Since(start).Nanoseconds())
}
