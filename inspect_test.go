package emberkv

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestStatsThroughMutationsAndReopen(t *testing.T) {
	dir := t.TempDir()
	db := openTestDB(t, dir)
	check := func(keys int, live int64) Statistics {
		t.Helper()
		stats, err := db.Stats()
		if err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(filepath.Join(dir, "emberkv.log"))
		if err != nil {
			t.Fatal(err)
		}
		if stats.LiveKeys != keys || stats.LiveBytes != live || stats.LogBytes != info.Size() {
			t.Fatalf("unexpected stats: %+v; keys=%d live=%d disk=%d", stats, keys, live, info.Size())
		}
		return stats
	}
	check(0, 0)
	setTestValue(t, db, "a", "123")
	check(1, 4)
	setTestValue(t, db, "a", "4")
	setTestValue(t, db, "b", "")
	check(2, 3)
	if err := db.Delete([]byte("b")); err != nil {
		t.Fatal(err)
	}
	before := check(1, 2)
	if err := db.Compact(); err != nil {
		t.Fatal(err)
	}
	after := check(1, 2)
	if after.LogBytes >= before.LogBytes {
		t.Fatal("compaction did not shrink stale log")
	}
	closeTestDB(t, db)
	db = openTestDB(t, dir)
	check(1, 2)
}

func TestScanPaginationAndCopies(t *testing.T) {
	db := openTestDB(t, t.TempDir())
	for _, key := range []string{"p:c", "other", "p:a", "p:b", "p:d"} {
		setTestValue(t, db, key, "value")
	}
	page, err := db.Scan([]byte("p:"), nil, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(page) != 2 || string(page[0].Key) != "p:a" || string(page[1].Key) != "p:b" {
		t.Fatalf("page: %v", page)
	}
	after := append([]byte(nil), page[1].Key...)
	page[0].Key[0] = 'x'
	page[0].Value[0] = 'x'
	assertValue(t, db, "p:a", "value", true)
	if err := db.Delete(after); err != nil {
		t.Fatal(err)
	}
	page, err = db.Scan([]byte("p:"), after, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(page) != 2 || string(page[0].Key) != "p:c" || string(page[1].Key) != "p:d" {
		t.Fatalf("next page: %v", page)
	}
	page, err = db.Scan([]byte("p:"), page[1].Key, 2)
	if err != nil || len(page) != 0 {
		t.Fatalf("end: %v, %v", page, err)
	}
	page, err = db.Scan(nil, nil, MaxScanLimit)
	if err != nil || len(page) != 4 {
		t.Fatalf("all: %v, %v", page, err)
	}
	for _, tc := range []struct {
		prefix, after []byte
		limit         int
		want          error
	}{
		{nil, nil, 0, ErrInvalidLimit}, {nil, nil, MaxScanLimit + 1, ErrInvalidLimit},
		{[]byte("p:"), []byte("other"), 1, ErrInvalidCursor},
		{make([]byte, maxKeyBytes+1), nil, 1, ErrKeyTooLarge},
	} {
		if _, err := db.Scan(tc.prefix, tc.after, tc.limit); !errors.Is(err, tc.want) {
			t.Fatalf("Scan = %v, want %v", err, tc.want)
		}
	}
	closeTestDB(t, db)
	if _, err := db.Stats(); !errors.Is(err, ErrClosed) {
		t.Fatal(err)
	}
	if _, err := db.Scan(nil, nil, 1); !errors.Is(err, ErrClosed) {
		t.Fatal(err)
	}
}

func TestInspectDuringWrites(t *testing.T) {
	db := openTestDB(t, t.TempDir())
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 20; i++ {
			if err := db.Set([]byte("key"), []byte("value")); err != nil {
				t.Error(err)
				return
			}
		}
	}()
	for i := 0; i < 20; i++ {
		stats, err := db.Stats()
		if err != nil {
			t.Fatal(err)
		}
		if stats.LiveBytes != int64(stats.LiveKeys*8) {
			t.Fatalf("inconsistent stats: %+v", stats)
		}
		page, err := db.Scan(nil, nil, 1)
		if err != nil {
			t.Fatal(err)
		}
		if len(page) > 0 && string(page[0].Value) != "value" {
			t.Fatal("inconsistent scan")
		}
	}
	wg.Wait()
	db.log = &failingFile{logFile: db.log, sync: func() error { return errInjected }}
	if err := db.Set([]byte("key"), []byte("new")); !errors.Is(err, ErrNeedsRecovery) {
		t.Fatal(err)
	}
	if _, err := db.Stats(); !errors.Is(err, ErrNeedsRecovery) {
		t.Fatal(err)
	}
	if _, err := db.Scan(nil, nil, 1); !errors.Is(err, ErrNeedsRecovery) {
		t.Fatal(err)
	}
}
