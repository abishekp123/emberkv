package emberkv

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sort"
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

func TestLogInspectionHistory(t *testing.T) {
	db := openTestDB(t, t.TempDir())
	setTestValue(t, db, "score", "10")
	setTestValue(t, db, "score", "20")
	if err := db.Delete([]byte("score")); err != nil {
		t.Fatal(err)
	}
	page, err := db.InspectLog(0, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Records) != 2 || page.Records[0].State != "superseded" || page.Records[1].State != "superseded" || page.NextOffset < 0 {
		t.Fatalf("%+v", page)
	}
	tail, err := db.InspectLog(page.NextOffset, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(tail.Records) != 1 || tail.Records[0].State != "tombstone" || tail.NextOffset != -1 {
		t.Fatalf("%+v", tail)
	}
	setTestValue(t, db, "score", "30")
	page, err = db.InspectLog(0, 100)
	if err != nil {
		t.Fatal(err)
	}
	if page.Records[2].State != "superseded" || page.Records[3].State != "current" {
		t.Fatalf("%+v", page)
	}
	if _, err = db.InspectLog(1, 10); !errors.Is(err, ErrLogCursor) {
		t.Fatal(err)
	}
	if err = db.Compact(); err != nil {
		t.Fatal(err)
	}
	page, err = db.InspectLog(0, 100)
	if err != nil || len(page.Records) != 1 || page.Records[0].State != "current" {
		t.Fatalf("%+v %v", page, err)
	}
	closeTestDB(t, db)
	if _, err = db.InspectLog(0, 1); !errors.Is(err, ErrClosed) {
		t.Fatal(err)
	}
}

func TestBoundedScanMatchesSortedReference(t *testing.T) {
	db := openTestDB(t, t.TempDir())
	// Non-text keys and reverse insertion exercise heap replacement and byte order.
	var want []string
	for i := 255; i >= 0; i-- {
		k := []byte{0xff, byte(i)}
		if err := db.Set(k, []byte{}); err != nil {
			t.Fatal(err)
		}
		want = append(want, string(k))
	}
	sort.Strings(want)
	for _, limit := range []int{1, 7, 100, 1000} {
		var got []string
		var after []byte
		for {
			page, err := db.Scan([]byte{0xff}, after, limit)
			if err != nil {
				t.Fatal(err)
			}
			if len(page) == 0 {
				break
			}
			for _, e := range page {
				got = append(got, string(e.Key))
			}
			after = page[len(page)-1].Key
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("pagination mismatch at limit %d", limit)
		}
	}
}

func TestInspectionLimitsAndCorruption(t *testing.T) {
	dir := t.TempDir()
	db := openTestDB(t, dir)
	setTestValue(t, db, "key", "value")
	for _, tc := range []struct {
		offset int64
		limit  int
		want   error
	}{{-1, 1, ErrLogCursor}, {0, 0, ErrInvalidLimit}, {0, 101, ErrInvalidLimit}, {999, 1, ErrLogCursor}} {
		if _, err := db.InspectLog(tc.offset, tc.limit); !errors.Is(err, tc.want) {
			t.Fatalf("%+v: %v", tc, err)
		}
	}
	path := filepath.Join(dir, "emberkv.log")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	damaged := append([]byte(nil), data...)
	damaged[len(damaged)-1] ^= 1
	if err = os.WriteFile(path, damaged, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = db.InspectLog(0, 1); !errors.Is(err, ErrInvalidRecord) {
		t.Fatal(err)
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(after, damaged) {
		t.Fatal("inspection modified corruption")
	}
	if err = os.Truncate(path, MaxInspectBytes+1); err != nil {
		t.Fatal(err)
	}
	if _, err = db.InspectLog(0, 1); !errors.Is(err, ErrInspectionLimit) {
		t.Fatal(err)
	}
}
