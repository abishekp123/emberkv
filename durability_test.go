package emberkv

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
)

func openTestDB(t *testing.T, dir string) *DB {
	t.Helper()
	db, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	return db
}

func setTestValue(t *testing.T, db *DB, key, value string) {
	t.Helper()
	if err := db.Set([]byte(key), []byte(value)); err != nil {
		t.Fatal(err)
	}
}

func closeTestDB(t *testing.T, db *DB) {
	t.Helper()
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
}

func assertValue(t *testing.T, db *DB, key, want string, exists bool) {
	t.Helper()
	got, ok, err := db.Get([]byte(key))
	if err != nil || ok != exists || string(got) != want {
		t.Fatalf("Get(%q) = (%q,%v,%v), want (%q,%v)", key, got, ok, err, want, exists)
	}
}

func TestWriteAfterEveryTruncatedRecordBoundary(t *testing.T) {
	for _, op := range []byte{opSet, opDelete} {
		value := []byte("value")
		if op == opDelete {
			value = nil
		}
		tail, err := encodeRecord(op, []byte("tail"), value)
		if err != nil {
			t.Fatal(err)
		}
		for cut := 1; cut < len(tail); cut++ {
			t.Run(fmt.Sprintf("op%d/cut%d", op, cut), func(t *testing.T) {
				dir := t.TempDir()
				db := openTestDB(t, dir)
				setTestValue(t, db, "keep", "original")
				setTestValue(t, db, "tail", "original")
				closeTestDB(t, db)
				path := filepath.Join(dir, "emberkv.log")
				original, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, append(original, tail[:cut]...), 0600); err != nil {
					t.Fatal(err)
				}
				db = openTestDB(t, dir)
				info, err := os.Stat(path)
				if err != nil || info.Size() != int64(len(original)) {
					t.Fatalf("tail not removed: %v, %v", info, err)
				}
				assertValue(t, db, "tail", "original", true)
				setTestValue(t, db, "new", "durable")
				if err := db.Delete([]byte("keep")); err != nil {
					t.Fatal(err)
				}
				closeTestDB(t, db)
				db = openTestDB(t, dir)
				assertValue(t, db, "new", "durable", true)
				assertValue(t, db, "tail", "original", true)
				assertValue(t, db, "keep", "", false)
			})
		}
	}
}

func TestCorruptionRejectedWithoutModifyingLog(t *testing.T) {
	// Flipping each byte covers op, lengths (including lengths beyond EOF),
	// both checksums, and payload. Include an empty-value record so set/delete
	// op corruption would otherwise remain structurally valid.
	for _, value := range []string{"", "value"} {
		good, err := encodeRecord(opSet, []byte("key"), []byte(value))
		if err != nil {
			t.Fatal(err)
		}
		for i := range good {
			t.Run(fmt.Sprintf("value%d/byte%d", len(value), i), func(t *testing.T) {
				bad := bytes.Clone(good)
				if i == 5 {
					bad[i] = opDelete
				} else {
					bad[i] ^= 1
				}
				dir := t.TempDir()
				path := filepath.Join(dir, "emberkv.log")
				if err := os.WriteFile(path, bad, 0600); err != nil {
					t.Fatal(err)
				}
				db, err := Open(dir)
				if db != nil {
					db.Close()
				}
				if !errors.Is(err, ErrInvalidRecord) {
					t.Fatalf("Open() = %v, want ErrInvalidRecord", err)
				}
				after, err := os.ReadFile(path)
				if err != nil || !bytes.Equal(after, bad) {
					t.Fatal("corrupt log was modified")
				}
				// Failed Open must release its lock, so an explicit restore can reopen.
				if err := os.WriteFile(path, good, 0600); err != nil {
					t.Fatal(err)
				}
				assertValue(t, openTestDB(t, dir), "key", value, true)
			})
		}
	}
}

func TestHeaderValidation(t *testing.T) {
	for _, tc := range []struct {
		name       string
		key, value uint32
		want       error
	}{
		{"empty-key", 0, 0, ErrInvalidKey},
		{"large-key", maxKeyBytes + 1, 0, ErrKeyTooLarge},
		{"large-value", 1, maxValueBytes + 1, ErrValueTooLarge},
		{"large-entry", maxEntryBytes, 1, ErrEntryTooLarge},
	} {
		t.Run(tc.name, func(t *testing.T) {
			record, err := encodeRecord(opSet, []byte("k"), nil)
			if err != nil {
				t.Fatal(err)
			}
			binary.LittleEndian.PutUint32(record[8:12], tc.key)
			binary.LittleEndian.PutUint32(record[12:16], tc.value)
			binary.LittleEndian.PutUint32(record[20:24], crc32.ChecksumIEEE(record[:20]))
			_, _, _, _, err = parseHeader(record[:headerSize])
			if !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
		})
	}
}

func legacyRecord(op byte, key, value string) []byte {
	payload := []byte(key + value)
	record := make([]byte, legacyHeaderSize+len(payload))
	copy(record, "EMBK")
	record[4], record[5] = 1, op
	binary.LittleEndian.PutUint32(record[8:12], uint32(len(key)))
	binary.LittleEndian.PutUint32(record[12:16], uint32(len(value)))
	binary.LittleEndian.PutUint32(record[16:20], crc32.ChecksumIEEE(payload))
	copy(record[legacyHeaderSize:], payload)
	return record
}

func TestLegacyLogUpgradeAndMixedVersions(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "emberkv.log")
	data := append(legacyRecord(opSet, "legacy", "old"), legacyRecord(opSet, "gone", "old")...)
	data = append(data, legacyRecord(opDelete, "gone", "")...)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	db := openTestDB(t, dir)
	assertValue(t, db, "legacy", "old", true)
	assertValue(t, db, "gone", "", false)
	setTestValue(t, db, "new", "v2")
	closeTestDB(t, db)
	db = openTestDB(t, dir)
	assertValue(t, db, "legacy", "old", true)
	assertValue(t, db, "new", "v2", true)
	if err := db.Compact(); err != nil {
		t.Fatal(err)
	}
	closeTestDB(t, db)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for len(data) != 0 {
		if len(data) < headerSize || data[4] != versionByte {
			t.Fatal("compaction did not upgrade to v2")
		}
		_, k, v, _, err := parseHeader(data[:headerSize])
		if err != nil {
			t.Fatal(err)
		}
		size := headerSize + int(k) + int(v)
		if size > len(data) {
			t.Fatal("truncated compacted record")
		}
		data = data[size:]
	}
	db = openTestDB(t, dir)
	assertValue(t, db, "legacy", "old", true)
	assertValue(t, db, "new", "v2", true)
	assertValue(t, db, "gone", "", false)
}

var errInjected = errors.New("injected filesystem failure")

type failingFile struct {
	logFile
	write    func([]byte) (int, error)
	sync     func() error
	close    func() error
	truncate func(int64) error
}

func (f *failingFile) Write(p []byte) (int, error) {
	if f.write != nil {
		return f.write(p)
	}
	return f.logFile.Write(p)
}
func (f *failingFile) Sync() error {
	if f.sync != nil {
		return f.sync()
	}
	return f.logFile.Sync()
}
func (f *failingFile) Close() error {
	if f.close != nil {
		return f.close()
	}
	return f.logFile.Close()
}
func (f *failingFile) Truncate(n int64) error {
	if f.truncate != nil {
		return f.truncate(n)
	}
	return f.logFile.Truncate(n)
}

func assertNeedsRecovery(t *testing.T, db *DB) {
	t.Helper()
	_, _, getErr := db.Get([]byte("keep"))
	for name, err := range map[string]error{
		"get":     getErr,
		"set":     db.Set([]byte("after"), []byte("value")),
		"delete":  db.Delete([]byte("keep")),
		"compact": db.Compact(),
	} {
		if !errors.Is(err, ErrNeedsRecovery) {
			t.Fatalf("%s after failure = %v", name, err)
		}
	}
}

func TestCompactionFailureStages(t *testing.T) {
	stages := []struct {
		name     string
		poisoned bool
	}{
		{"create-temp", false}, {"write-temp", false}, {"short-write-temp", false},
		{"sync-temp", false}, {"close-temp", false}, {"remove-old-backup", false},
		{"rename-backup", true}, {"sync-backup", true}, {"rename-active", true},
		{"sync-active", true}, {"close-active", true}, {"reopen-active", true},
		{"remove-backup", true}, {"sync-cleanup", true},
	}
	for _, stage := range stages {
		t.Run(stage.name, func(t *testing.T) {
			dir := t.TempDir()
			db := openTestDB(t, dir)
			setTestValue(t, db, "keep", "value")
			setTestValue(t, db, "gone", "value")
			if err := db.Delete([]byte("gone")); err != nil {
				t.Fatal(err)
			}
			normal := db.fs
			db.fs.openFile = func(path string, flags int, mode os.FileMode) (logFile, error) {
				temp := path == db.logPath+".tmp"
				if (temp && stage.name == "create-temp") || (!temp && stage.name == "reopen-active") {
					return nil, errInjected
				}
				f, err := normal.openFile(path, flags, mode)
				if err != nil || !temp {
					return f, err
				}
				wrapped := &failingFile{logFile: f}
				switch stage.name {
				case "write-temp":
					wrapped.write = func(p []byte) (int, error) { n, _ := f.Write(p[:3]); return n, errInjected }
				case "short-write-temp":
					wrapped.write = func(p []byte) (int, error) { return f.Write(p[:3]) }
				case "sync-temp":
					wrapped.sync = func() error { return errInjected }
				case "close-temp":
					wrapped.close = func() error { return errors.Join(f.Close(), errInjected) }
				}
				return wrapped, nil
			}
			renames, syncs, removes := 0, 0, 0
			db.fs.rename = func(from, to string) error {
				renames++
				if (stage.name == "rename-backup" && renames == 1) || (stage.name == "rename-active" && renames == 2) {
					return errInjected
				}
				return normal.rename(from, to)
			}
			db.fs.syncDir = func(dir string) error {
				syncs++
				if (stage.name == "sync-backup" && syncs == 1) || (stage.name == "sync-active" && syncs == 2) || (stage.name == "sync-cleanup" && syncs == 3) {
					return errInjected
				}
				return normal.syncDir(dir)
			}
			db.fs.remove = func(path string) error {
				if path == db.logPath+".bak" {
					removes++
					if (stage.name == "remove-old-backup" && removes == 1) || (stage.name == "remove-backup" && removes == 2) {
						return errInjected
					}
				}
				return normal.remove(path)
			}
			if stage.name == "close-active" {
				f := db.log
				once := false
				db.log = &failingFile{logFile: f, close: func() error {
					if !once {
						once = true
						return errors.Join(f.Close(), errInjected)
					}
					return f.Close()
				}}
			}
			err := db.Compact()
			want := errInjected
			if stage.name == "short-write-temp" {
				want = io.ErrShortWrite
			}
			if !errors.Is(err, want) {
				t.Fatalf("Compact() = %v, want %v", err, want)
			}
			if stage.poisoned {
				assertNeedsRecovery(t, db)
			} else {
				setTestValue(t, db, "after", "value")
			}
			closeTestDB(t, db)
			db = openTestDB(t, dir)
			assertValue(t, db, "keep", "value", true)
			assertValue(t, db, "gone", "", false)
			if !stage.poisoned {
				assertValue(t, db, "after", "value", true)
			}
			setTestValue(t, db, "recovered", "value")
			closeTestDB(t, db)
			assertValue(t, openTestDB(t, dir), "recovered", "value", true)
		})
	}
}

func TestAppendFailuresRequireRecovery(t *testing.T) {
	for _, operation := range []string{"insert", "overwrite", "delete"} {
		for _, stage := range []string{"write-error", "partial-write", "short-write", "full-write-error", "sync"} {
			t.Run(operation+"/"+stage, func(t *testing.T) {
				dir := t.TempDir()
				db := openTestDB(t, dir)
				setTestValue(t, db, "keep", "original")
				f := db.log
				wrapper := &failingFile{logFile: f}
				if stage == "sync" {
					wrapper.sync = func() error { return errInjected }
				} else {
					wrapper.write = func(p []byte) (int, error) {
						if stage == "write-error" {
							return 0, errInjected
						}
						end := len(p) - 1
						if stage == "full-write-error" {
							end = len(p)
						}
						n, err := f.Write(p[:end])
						if err == nil && stage != "short-write" {
							err = errInjected
						}
						return n, err
					}
				}
				db.log = wrapper
				var err error
				switch operation {
				case "insert":
					err = db.Set([]byte("new"), []byte("value"))
				case "overwrite":
					err = db.Set([]byte("keep"), []byte("changed"))
				case "delete":
					err = db.Delete([]byte("keep"))
				}
				cause := errInjected
				if stage == "short-write" {
					cause = io.ErrShortWrite
				}
				if !errors.Is(err, ErrNeedsRecovery) || !errors.Is(err, cause) {
					t.Fatalf("mutation = %v, want recovery error wrapping %v", err, cause)
				}
				// The map must stay at the last acknowledged state, even though
				// the public API refuses reads until recovery.
				if len(db.index) != 1 || string(db.index["keep"]) != "original" {
					t.Fatalf("failed mutation changed index: %v", db.index)
				}
				assertNeedsRecovery(t, db)
				closeTestDB(t, db)
				db = openTestDB(t, dir)
				complete := stage == "sync" || stage == "full-write-error"
				want := "original"
				if complete && operation == "overwrite" {
					want = "changed"
				}
				if complete && operation == "delete" {
					assertValue(t, db, "keep", "", false)
				} else {
					assertValue(t, db, "keep", want, true)
				}
				if complete && operation == "insert" {
					assertValue(t, db, "new", "value", true)
				} else {
					assertValue(t, db, "new", "", false)
				}
				setTestValue(t, db, "after", "value")
				closeTestDB(t, db)
				assertValue(t, openTestDB(t, dir), "after", "value", true)
			})
		}
	}
}

func TestRecoveryRepairFailures(t *testing.T) {
	for _, stage := range []string{"truncate", "sync"} {
		t.Run(stage, func(t *testing.T) {
			dir := t.TempDir()
			db := openTestDB(t, dir)
			if _, err := db.log.Write([]byte("EMB")); err != nil {
				t.Fatal(err)
			}
			f := &failingFile{logFile: db.log}
			if stage == "truncate" {
				f.truncate = func(int64) error { return errInjected }
			} else {
				f.sync = func() error { return errInjected }
			}
			db.log = f
			if err := db.rebuildIndex(); !errors.Is(err, errInjected) {
				t.Fatalf("recovery = %v", err)
			}
		})
	}
}

func TestCloseErrorStillReleasesLock(t *testing.T) {
	dir := t.TempDir()
	db := openTestDB(t, dir)
	f := db.log
	db.log = &failingFile{logFile: f, close: func() error { return errors.Join(f.Close(), errInjected) }}
	if err := db.Close(); !errors.Is(err, errInjected) {
		t.Fatalf("Close() = %v", err)
	}
	openTestDB(t, dir)
}

func TestCopyIsolation(t *testing.T) {
	dir := t.TempDir()
	db := openTestDB(t, dir)
	key, value := []byte("key"), []byte("value")
	if err := db.Set(key, value); err != nil {
		t.Fatal(err)
	}
	key[0], value[0] = 'X', 'X'
	got, _, err := db.Get([]byte("key"))
	if err != nil {
		t.Fatal(err)
	}
	got[0] = 'X'
	assertValue(t, db, "key", "value", true)
	closeTestDB(t, db)
	assertValue(t, openTestDB(t, dir), "key", "value", true)
}

func TestConcurrentOperationsAndReopen(t *testing.T) {
	dir := t.TempDir()
	db := openTestDB(t, dir)
	var wg sync.WaitGroup
	for worker := 0; worker < 4; worker++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			key := []byte(fmt.Sprintf("worker%d", worker))
			for i := 0; i < 12; i++ {
				if err := db.Set(key, []byte("value")); err != nil {
					t.Error(err)
					return
				}
				got, ok, err := db.Get(key)
				if err != nil || !ok || string(got) != "value" {
					t.Errorf("Get = %q,%v,%v", got, ok, err)
					return
				}
				if err := db.Delete(key); err != nil {
					t.Error(err)
					return
				}
			}
			if err := db.Set(key, []byte("final")); err != nil {
				t.Error(err)
			}
		}(worker)
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 4; i++ {
			if err := db.Compact(); err != nil {
				t.Error(err)
				return
			}
		}
	}()
	wg.Wait()
	closeTestDB(t, db)
	db = openTestDB(t, dir)
	for worker := 0; worker < 4; worker++ {
		assertValue(t, db, fmt.Sprintf("worker%d", worker), "final", true)
	}
}

func TestLockAcrossProcesses(t *testing.T) {
	if dir := os.Getenv("EMBERKV_TEST_LOCK_DIR"); dir != "" {
		db, err := Open(dir)
		if db != nil {
			db.Close()
		}
		if !errors.Is(err, ErrLocked) {
			t.Fatalf("child Open() = %v", err)
		}
		return
	}
	dir := t.TempDir()
	db := openTestDB(t, dir)
	other, err := Open(dir)
	if other != nil {
		other.Close()
	}
	if !errors.Is(err, ErrLocked) {
		t.Fatalf("second Open() = %v", err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestLockAcrossProcesses$")
	cmd.Env = append(os.Environ(), "EMBERKV_TEST_LOCK_DIR="+dir)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("child: %v\n%s", err, out)
	}
	closeTestDB(t, db)
	openTestDB(t, dir)
}
