package emberkv

import (
	"bytes"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"testing"
)

// Build a valid synced log outside the timer without paying per-record Set
// syncs for fixture generation. This does not clear the OS page cache.
func benchmarkFixture(b *testing.B, count, size int, stale bool) (string, [][]byte, []byte) {
	b.Helper()
	dir := b.TempDir()
	keys := make([][]byte, count)
	value := bytes.Repeat([]byte{'v'}, size)
	var data []byte
	appendRecord := func(op byte, key, value []byte) {
		record, err := encodeRecord(op, key, value)
		if err != nil {
			b.Fatal(err)
		}
		data = append(data, record...)
	}
	for i := range keys {
		keys[i] = []byte(fmt.Sprintf("key-%08d", i))
		appendRecord(opSet, keys[i], value)
		if stale {
			appendRecord(opSet, keys[i], value)
			if i%4 == 0 {
				appendRecord(opDelete, keys[i], nil)
			}
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "emberkv.log"), data, 0600); err != nil {
		b.Fatal(err)
	}
	db, err := Open(dir) // syncs the fixture and directory
	if err != nil {
		b.Fatal(err)
	}
	if err := db.Close(); err != nil {
		b.Fatal(err)
	}
	return dir, keys, data
}

// Set measures durable overwrites over 1,000 keys with one fsync per mutation.
func BenchmarkSet(b *testing.B) {
	for _, size := range []int{32, 256, 4096} {
		b.Run(fmt.Sprintf("bytes-%d", size), func(b *testing.B) {
			dir, keys, _ := benchmarkFixture(b, 1000, size, false)
			db, err := Open(dir)
			if err != nil {
				b.Fatal(err)
			}
			defer db.Close()
			value := bytes.Repeat([]byte{'x'}, size)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if err := db.Set(keys[i%len(keys)], value); err != nil {
					b.Fatal(err)
				}
			}
			b.StopTimer()
		})
	}
}

// Get reads the in-memory map, including copying the returned value.
func BenchmarkGet(b *testing.B) {
	for _, size := range []int{32, 256, 4096} {
		b.Run(fmt.Sprintf("keys-1000/bytes-%d", size), func(b *testing.B) {
			dir, keys, _ := benchmarkFixture(b, 1000, size, false)
			db, err := Open(dir)
			if err != nil {
				b.Fatal(err)
			}
			defer db.Close()
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, ok, err := db.Get(keys[i%len(keys)]); err != nil || !ok {
					b.Fatalf("Get: %v, exists=%v", err, ok)
				}
			}
			b.StopTimer()
		})
	}
}

// Reopen measures only Open/index rebuild, with fixture setup and Close excluded.
func BenchmarkReopen(b *testing.B) {
	for _, count := range []int{100, 10000} {
		for _, size := range []int{32, 256} {
			b.Run(fmt.Sprintf("keys-%d/bytes-%d", count, size), func(b *testing.B) {
				dir, _, _ := benchmarkFixture(b, count, size, false)
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					db, err := Open(dir)
					if err != nil {
						b.Fatal(err)
					}
					b.StopTimer()
					if err := db.Close(); err != nil {
						b.Fatal(err)
					}
					b.StartTimer()
				}
				b.StopTimer()
			})
		}
	}
}

func BenchmarkCompact(b *testing.B) {
	for _, stale := range []bool{true, false} {
		name := "already-compacted"
		if stale {
			name = "stale-log"
		}
		b.Run(name, func(b *testing.B) {
			dir, _, fixture := benchmarkFixture(b, 1000, 256, true)
			db, err := Open(dir)
			if err != nil {
				b.Fatal(err)
			}
			defer func() { db.Close() }()
			if !stale {
				if err := db.Compact(); err != nil {
					b.Fatal(err)
				}
			}
			b.ReportAllocs()
			b.ResetTimer()
			b.StopTimer()
			for i := 0; i < b.N; i++ {
				if stale {
					if err := db.Close(); err != nil {
						b.Fatal(err)
					}
					if err := os.WriteFile(filepath.Join(dir, "emberkv.log"), fixture, 0600); err != nil {
						b.Fatal(err)
					}
					db, err = Open(dir)
					if err != nil {
						b.Fatal(err)
					}
				}
				b.StartTimer()
				if err := db.Compact(); err != nil {
					b.Fatal(err)
				}
				b.StopTimer()
			}
		})
	}
}

// Scan uses a broad prefix to expose sorting costs; fixture setup is untimed.
func BenchmarkScan(b *testing.B) {
	for _, count := range []int{1000, 10000} {
		b.Run(fmt.Sprintf("keys-%d/page-20", count), func(b *testing.B) {
			dir, _, _ := benchmarkFixture(b, count, 32, false)
			db, err := Open(dir)
			if err != nil {
				b.Fatal(err)
			}
			defer db.Close()
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := db.Scan([]byte("key-"), nil, 20); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func reportThroughput(b *testing.B, db *DB) {
	b.Helper()
	if elapsed := b.Elapsed().Seconds(); elapsed > 0 {
		b.ReportMetric(float64(b.N)/elapsed, "ops/s")
	}
	stats, err := db.Stats()
	if err != nil {
		b.Fatal(err)
	}
	b.ReportMetric(float64(stats.LogBytes), "log-bytes")
}

func BenchmarkSequentialWrites(b *testing.B) {
	for _, size := range []int{32, 256, 4096} {
		b.Run(fmt.Sprintf("bytes-%d", size), func(b *testing.B) {
			db, err := Open(b.TempDir())
			if err != nil {
				b.Fatal(err)
			}
			defer db.Close()
			value := bytes.Repeat([]byte{'v'}, size)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if err := db.Set([]byte(fmt.Sprintf("seq:%012d", i)), value); err != nil {
					b.Fatal(err)
				}
			}
			b.StopTimer()
			reportThroughput(b, db)
		})
	}
}

func BenchmarkRandomReads(b *testing.B) {
	dir, keys, _ := benchmarkFixture(b, 10000, 256, false)
	db, err := Open(dir)
	if err != nil {
		b.Fatal(err)
	}
	defer db.Close()
	rng := rand.New(rand.NewSource(42))
	order := make([]int, 4096)
	for i := range order {
		order[i] = rng.Intn(len(keys))
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, ok, err := db.Get(keys[order[i%len(order)]]); err != nil || !ok {
			b.Fatalf("read: %v %v", ok, err)
		}
	}
	b.StopTimer()
	reportThroughput(b, db)
}

func BenchmarkDelete(b *testing.B) {
	// Delete an existing key each time. Restore batches outside the measured time.
	dir, keys, fixture := benchmarkFixture(b, 10000, 256, false)
	db, err := Open(dir)
	if err != nil {
		b.Fatal(err)
	}
	defer func() { db.Close() }()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if i > 0 && i%len(keys) == 0 {
			b.StopTimer()
			if err = db.Close(); err != nil {
				b.Fatal(err)
			}
			if err = os.WriteFile(filepath.Join(dir, "emberkv.log"), fixture, 0600); err != nil {
				b.Fatal(err)
			}
			db, err = Open(dir)
			if err != nil {
				b.Fatal(err)
			}
			b.StartTimer()
		}
		if err = db.Delete(keys[i%len(keys)]); err != nil {
			b.Fatal(err)
		}
	}
	b.StopTimer()
	reportThroughput(b, db)
}

func BenchmarkMixed(b *testing.B) {
	dir, keys, _ := benchmarkFixture(b, 1000, 256, false)
	db, err := Open(dir)
	if err != nil {
		b.Fatal(err)
	}
	defer db.Close()
	value := bytes.Repeat([]byte{'m'}, 256)
	rng := rand.New(rand.NewSource(42))
	order := make([]int, 4096)
	for i := range order {
		order[i] = rng.Intn(len(keys))
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		key := keys[order[i%len(order)]]
		switch i % 10 {
		case 0, 1:
			err = db.Set(key, value)
		case 2:
			err = db.Delete(key)
		default:
			_, _, err = db.Get(key)
		}
		if err != nil {
			b.Fatal(err)
		}
	}
	b.StopTimer()
	reportThroughput(b, db)
}
