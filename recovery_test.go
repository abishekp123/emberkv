package emberkv

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMalformedTailIsNotRepaired(t *testing.T) {
	record, err := encodeRecord(opSet, []byte("key"), []byte("value"))
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name   string
		length int
		mutate func([]byte)
	}{
		{"bad-magic-short", 3, func(p []byte) { copy(p, "BAD") }},
		{"bad-magic-incomplete-v2-header", 20, func(p []byte) { p[0] = 'X' }},
		{"unsupported-version-short", 5, func(p []byte) { p[4] = 99 }},
		{"invalid-op-short", 6, func(p []byte) { p[5] = 99 }},
		{"reserved-byte-short", 7, func(p []byte) { p[6] = 1 }},
		{"empty-key-short", 12, func(p []byte) { binary.LittleEndian.PutUint32(p[8:12], 0) }},
		{"oversized-key-short", 12, func(p []byte) { binary.LittleEndian.PutUint32(p[8:12], maxKeyBytes+1) }},
		{"oversized-sum-short", 16, func(p []byte) { binary.LittleEndian.PutUint32(p[8:12], maxEntryBytes) }},
		{"delete-with-value-short", 16, func(p []byte) { p[5] = opDelete }},
		{"unsupported-version-complete", len(record), func(p []byte) { p[4] = 99 }},
		{"header-checksum", len(record), func(p []byte) { p[20] ^= 1 }},
		{"payload-checksum", len(record), func(p []byte) { p[len(p)-1] ^= 1 }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			db := openTestDB(t, dir)
			setTestValue(t, db, "original", "value")
			closeTestDB(t, db)
			path := filepath.Join(dir, "emberkv.log")
			original, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			tail := bytes.Clone(record[:tc.length])
			tc.mutate(tail)
			data := append(bytes.Clone(original), tail...)
			if err := os.WriteFile(path, data, 0600); err != nil {
				t.Fatal(err)
			}
			broken, err := Open(dir)
			if broken != nil {
				broken.Close()
			}
			if !errors.Is(err, ErrInvalidRecord) || !strings.Contains(err.Error(), fmt.Sprintf("offset %d:", len(original))) {
				t.Fatalf("Open() = %v; want corruption at offset %d", err, len(original))
			}
			after, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(data, after) {
				t.Fatalf("corrupt log changed: %v", err)
			}
			if err := os.WriteFile(path, original, 0600); err != nil {
				t.Fatal(err)
			}
			assertValue(t, openTestDB(t, dir), "original", "value", true)
		})
	}
}

func TestCleanEOFDoesNotModifyLog(t *testing.T) {
	for _, populated := range []bool{false, true} {
		t.Run(fmt.Sprint(populated), func(t *testing.T) {
			dir := t.TempDir()
			db := openTestDB(t, dir)
			if populated {
				setTestValue(t, db, "original", "value")
			}
			closeTestDB(t, db)
			path := filepath.Join(dir, "emberkv.log")
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			db = openTestDB(t, dir)
			after, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(before, after) {
				t.Fatalf("clean log changed: %v", err)
			}
			setTestValue(t, db, "new", "value")
			closeTestDB(t, db)
			db = openTestDB(t, dir)
			assertValue(t, db, "new", "value", true)
			if populated {
				assertValue(t, db, "original", "value", true)
			}
		})
	}
}

func TestOpenFailuresReleaseLogAndLock(t *testing.T) {
	for _, stage := range []string{"open-log", "truncate-tail", "sync-repair", "sync-open", "sync-directory"} {
		t.Run(stage, func(t *testing.T) {
			dir := t.TempDir()
			record, err := encodeRecord(opSet, []byte("original"), []byte("value"))
			if err != nil {
				t.Fatal(err)
			}
			if stage == "truncate-tail" || stage == "sync-repair" {
				record = append(record, []byte("EMB")...)
			}
			if err := os.WriteFile(filepath.Join(dir, "emberkv.log"), record, 0600); err != nil {
				t.Fatal(err)
			}
			fs := defaultFileOps()
			normalOpen := fs.openFile
			opened, closed := 0, 0
			fs.openFile = func(path string, flags int, mode os.FileMode) (logFile, error) {
				if stage == "open-log" {
					return nil, errInjected
				}
				f, err := normalOpen(path, flags, mode)
				if err != nil {
					return nil, err
				}
				opened++
				wrapped := &failingFile{logFile: f, close: func() error { closed++; return f.Close() }}
				if stage == "truncate-tail" {
					wrapped.truncate = func(int64) error { return errInjected }
				}
				if stage == "sync-repair" || stage == "sync-open" {
					wrapped.sync = func() error { return errInjected }
				}
				return wrapped, nil
			}
			if stage == "sync-directory" {
				fs.syncDir = func(string) error { return errInjected }
			}
			db, err := openWithFileOps(dir, fs)
			if db != nil {
				db.Close()
				t.Fatal("failed Open returned a usable handle")
			}
			if !errors.Is(err, errInjected) {
				t.Fatalf("Open = %v", err)
			}
			if opened != closed {
				t.Fatalf("opened %d log handles, closed %d", opened, closed)
			}
			assertValue(t, openTestDB(t, dir), "original", "value", true)
		})
	}
}

func TestUnavailableHandleErrorsTakePrecedence(t *testing.T) {
	dir := t.TempDir()
	closed := openTestDB(t, dir)
	closeTestDB(t, closed)
	failed := openTestDB(t, dir)
	failed.log = &failingFile{logFile: failed.log, sync: func() error { return errInjected }}
	if err := failed.Set([]byte("key"), []byte("value")); !errors.Is(err, ErrNeedsRecovery) {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		db   *DB
		want error
	}{
		{"nil", nil, ErrClosed}, {"zero", &DB{}, ErrClosed}, {"closed", closed, ErrClosed}, {"failed", failed, ErrNeedsRecovery},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, _, getErr := tc.db.Get(nil)
			for name, err := range map[string]error{
				"set": tc.db.Set(nil, nil), "delete": tc.db.Delete(nil), "get": getErr, "compact": tc.db.Compact(),
			} {
				if !errors.Is(err, tc.want) {
					t.Errorf("%s = %v, want %v", name, err, tc.want)
				}
			}
		})
	}
}

func TestOpenRejectsUninspectableBackup(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "emberkv.log")
	backup := path + ".bak"
	// A symlink loop makes Stat fail independently of user permission settings.
	if err := os.Symlink(backup, backup); err != nil {
		t.Fatal(err)
	}
	db, err := Open(dir)
	if db != nil {
		db.Close()
	}
	if err == nil || !strings.Contains(err.Error(), "inspect backup") {
		t.Fatalf("Open = %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("created active log despite backup error: %v", err)
	}
	if err := os.Remove(backup); err != nil {
		t.Fatal(err)
	}
	openTestDB(t, dir)
}

func TestCompactionStartupStates(t *testing.T) {
	oldRecord, err := encodeRecord(opSet, []byte("key"), []byte("old"))
	if err != nil {
		t.Fatal(err)
	}
	newRecord, err := encodeRecord(opSet, []byte("key"), []byte("new"))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name                 string
		active, backup, temp bool
		corrupt              bool
		want                 string
	}{
		{"active", true, false, false, false, "new"},
		{"before-backup", true, false, true, false, "new"},
		{"after-backup", false, true, true, false, "old"},
		{"after-install", true, true, false, false, "new"},
		{"leftover-temp-and-backup", true, true, true, false, "new"},
		{"corrupt-active-with-backup", true, true, false, true, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "emberkv.log")
			active := bytes.Clone(newRecord)
			if tc.corrupt {
				active[len(active)-1] ^= 1
			}
			for name, present := range map[string]bool{path: tc.active, path + ".bak": tc.backup, path + ".tmp": tc.temp} {
				if !present {
					continue
				}
				data := oldRecord
				if name == path {
					data = active
				}
				if err := os.WriteFile(name, data, 0600); err != nil {
					t.Fatal(err)
				}
			}
			if tc.corrupt {
				db, err := Open(dir)
				if db != nil {
					db.Close()
				}
				if !errors.Is(err, ErrInvalidRecord) {
					t.Fatalf("Open = %v", err)
				}
				for name, want := range map[string][]byte{path: active, path + ".bak": oldRecord} {
					got, err := os.ReadFile(name)
					if err != nil || !bytes.Equal(got, want) {
						t.Fatalf("%s modified after failed recovery", name)
					}
				}
				return
			}
			db := openTestDB(t, dir)
			assertValue(t, db, "key", tc.want, true)
			setTestValue(t, db, "after", "durable")
			if err := db.Compact(); err != nil {
				t.Fatal(err)
			}
			setTestValue(t, db, "post-compact", "durable")
			closeTestDB(t, db)
			db = openTestDB(t, dir)
			assertValue(t, db, "key", tc.want, true)
			assertValue(t, db, "after", "durable", true)
			assertValue(t, db, "post-compact", "durable", true)
		})
	}
}

// The parent kills a separate process only after Set has acknowledged its sync.
// This verifies process-crash recovery and OS lock release, not a power failure.
func TestAcknowledgedWriteSurvivesProcessKill(t *testing.T) {
	if dir := os.Getenv("EMBERKV_CRASH_TEST_DIR"); dir != "" {
		db, err := Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		if err = db.Set([]byte{255, 0}, []byte{0, 128, 255}); err != nil {
			t.Fatal(err)
		}
		if err = db.Set([]byte("updated"), []byte("old")); err != nil {
			t.Fatal(err)
		}
		if err = db.Set([]byte("updated"), []byte("new")); err != nil {
			t.Fatal(err)
		}
		if err = db.Set([]byte("deleted"), []byte("gone")); err != nil {
			t.Fatal(err)
		}
		if err = db.Delete([]byte("deleted")); err != nil {
			t.Fatal(err)
		}
		fmt.Fprintln(os.Stdout, "SYNCED")
		// Parent owns the pipe's write end. No deferred Close runs before SIGKILL.
		var b [1]byte
		_, _ = os.Stdin.Read(b[:])
		os.Exit(2)
	}
	dir := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestAcknowledgedWriteSurvivesProcessKill$")
	cmd.Env = append(os.Environ(), "EMBERKV_CRASH_TEST_DIR="+dir)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer stdin.Close()
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	ready := make(chan bool, 1)
	go func() { scanner := bufio.NewScanner(stdout); ready <- scanner.Scan() && scanner.Text() == "SYNCED" }()
	select {
	case ok := <-ready:
		if !ok {
			cmd.Process.Kill()
			cmd.Wait()
			t.Fatalf("child did not acknowledge: %s", stderr.String())
		}
	case <-ctx.Done():
		cmd.Wait()
		t.Fatal("timed out waiting for durable write")
	}
	if err = cmd.Process.Kill(); err != nil {
		cmd.Wait()
		t.Fatal(err)
	}
	if err = cmd.Wait(); err == nil {
		t.Fatal("child unexpectedly exited normally")
	}
	db := openTestDB(t, dir)
	got, ok, err := db.Get([]byte{255, 0})
	if err != nil || !ok || !bytes.Equal(got, []byte{0, 128, 255}) {
		t.Fatalf("binary recovery: %x %v %v", got, ok, err)
	}
	assertValue(t, db, "updated", "new", true)
	assertValue(t, db, "deleted", "", false)
	setTestValue(t, db, "after-crash", "survives")
	if err = db.Compact(); err != nil {
		t.Fatal(err)
	}
	closeTestDB(t, db)
	db = openTestDB(t, dir)
	assertValue(t, db, "after-crash", "survives", true)
	assertValue(t, db, "updated", "new", true)
}
