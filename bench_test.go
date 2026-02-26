package emberkv

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func BenchmarkSet(b *testing.B) {
	for _, size := range []int{32, 256} {
		b.Run(fmt.Sprintf("value-%d", size), func(b *testing.B) {
			dir := filepath.Join(b.TempDir(), "bench")
			db, err := Open(dir)
			if err != nil {
				b.Fatal(err)
			}
			defer db.Close()
			value := make([]byte, size)
			for i := range value {
				value[i] = byte(i)
			}
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				key := []byte(fmt.Sprintf("k-%d", i))
				if err := db.Set(key, value); err != nil {
					b.Fatal(err)
				}
			}
			b.StopTimer()
		})
	}
}

func BenchmarkGet(b *testing.B) {
	dir := filepath.Join(b.TempDir(), "bench")
	db, err := Open(dir)
	if err != nil {
		b.Fatal(err)
	}
	defer db.Close()
	keys := make([][]byte, 1000)
	for i := 0; i < 1000; i++ {
		keys[i] = []byte(fmt.Sprintf("k-%d", i))
		if err := db.Set(keys[i], []byte("value-value-value")); err != nil {
			b.Fatal(err)
		}
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, _, err := db.Get(keys[i%len(keys)]); err != nil {
			b.Fatal(err)
		}
	}
	b.StopTimer()
}

// BenchmarkReopen measures Open/index rebuild on an existing 500-record log.
// The OS page cache is not cleared, so this is not a cold-disk benchmark.
func BenchmarkReopen(b *testing.B) {
	dir := filepath.Join(b.TempDir(), "bench")
	db, err := Open(dir)
	if err != nil {
		b.Fatal(err)
	}
	for j := 0; j < 500; j++ {
		if err := db.Set([]byte(fmt.Sprintf("k-%d", j)), []byte("value-value-value")); err != nil {
			db.Close()
			b.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		b.Fatal(err)
	}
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
}

func BenchmarkCompact(b *testing.B) {
	dir := filepath.Join(b.TempDir(), "bench")
	db, err := Open(dir)
	if err != nil {
		b.Fatal(err)
	}
	defer func() { db.Close() }()
	for i := 0; i < 2000; i++ {
		if err := db.Set([]byte(fmt.Sprintf("k-%d", i)), []byte("hello-world-hello-world")); err != nil {
			b.Fatal(err)
		}
		if i%10 == 0 {
			if err := db.Delete([]byte(fmt.Sprintf("k-%d", i/2))); err != nil {
				b.Fatal(err)
			}
		}
	}
	if err := db.Close(); err != nil {
		b.Fatal(err)
	}
	logPath := filepath.Join(dir, "emberkv.log")
	fixture, err := os.ReadFile(logPath)
	if err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	b.StopTimer()
	for i := 0; i < b.N; i++ {
		// Each iteration starts with the same stale entries and tombstones.
		if err := os.WriteFile(logPath, fixture, 0o644); err != nil {
			b.Fatal(err)
		}
		db, err = Open(dir)
		if err != nil {
			b.Fatal(err)
		}
		b.StartTimer()
		if err := db.Compact(); err != nil {
			b.Fatal(err)
		}
		b.StopTimer()
		if err := db.Close(); err != nil {
			b.Fatal(err)
		}
	}
}
