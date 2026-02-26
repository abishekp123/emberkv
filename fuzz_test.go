package emberkv

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func FuzzParseHeader(f *testing.F) {
	for _, op := range []byte{opSet, opDelete} {
		record, err := encodeRecord(op, []byte("key"), nil)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(record[:headerSize])
	}
	f.Add(legacyRecord(opSet, "key", "value")[:legacyHeaderSize])
	f.Add([]byte("BAD!"))
	f.Fuzz(func(t *testing.T, in []byte) {
		op, keyLen, valueLen, _, err := parseHeader(in)
		if err != nil {
			return
		}
		if op != opSet && op != opDelete {
			t.Fatal("accepted invalid operation")
		}
		if keyLen == 0 || keyLen > maxKeyBytes || valueLen > maxValueBytes || uint64(keyLen)+uint64(valueLen) > maxEntryBytes {
			t.Fatal("accepted invalid lengths")
		}
		if op == opDelete && valueLen != 0 {
			t.Fatal("accepted delete with value")
		}
	})
}

func FuzzRecordRoundTrip(f *testing.F) {
	f.Add([]byte("key"), []byte("value"), false)
	f.Add([]byte("empty"), []byte{}, false)
	f.Add([]byte("deleted"), []byte{}, true)
	f.Fuzz(func(t *testing.T, key, value []byte, deleted bool) {
		op := byte(opSet)
		if deleted {
			op = opDelete
			value = nil
		}
		record, err := encodeRecord(op, key, value)
		if err != nil {
			if validateKeyValue(key, value) == nil {
				t.Fatalf("valid input rejected: %v", err)
			}
			return
		}
		parsedOp, k, v, checksum, err := parseHeader(record[:headerSize])
		if err != nil || parsedOp != op || int(k) != len(key) || int(v) != len(value) {
			t.Fatalf("round trip header mismatch: %v", err)
		}
		payload := record[headerSize:]
		if !bytes.Equal(payload[:k], key) || !bytes.Equal(payload[k:], value) {
			t.Fatal("round trip payload mismatch")
		}
		if recordChecksum(record[:headerSize], payload) != checksum {
			t.Fatal("checksum mismatch")
		}
		// Any one-bit corruption in a valid header must be rejected before reading payload.
		position := len(key) % headerSize
		record[position] ^= 1
		if _, _, _, _, err := parseHeader(record[:headerSize]); err == nil {
			t.Fatal("accepted corrupt header")
		}
	})
}

// FuzzRecovery exercises real log replay, repair, corruption rejection, and a
// second reopen after a durable append. Input work is bounded to 64 records.
func FuzzRecovery(f *testing.F) {
	f.Add([]byte{1, 2, 3, 4}, uint16(12), false)
	f.Add([]byte{9, 8, 7}, uint16(26), false)
	f.Add([]byte{1, 4}, uint16(0), true)
	f.Fuzz(func(t *testing.T, operations []byte, cut uint16, corrupt bool) {
		if len(operations) > 64 {
			operations = operations[:64]
		}
		expected := make(map[string][]byte)
		var data []byte
		for _, v := range operations {
			key := []byte{'k', v % 8}
			value := []byte{v}
			op := byte(opSet)
			if v%3 == 0 {
				op = opDelete
				value = nil
				delete(expected, string(key))
			} else {
				expected[string(key)] = value
			}
			record, err := encodeRecord(op, key, value)
			if err != nil {
				t.Fatal(err)
			}
			data = append(data, record...)
		}
		valid := bytes.Clone(data)
		tail, err := encodeRecord(opSet, []byte("tail"), []byte("fragment"))
		if err != nil {
			t.Fatal(err)
		}
		if corrupt {
			tail[len(tail)-1] ^= 1
		} else {
			tail = tail[:int(cut)%len(tail)]
		}
		data = append(data, tail...)
		dir := t.TempDir()
		path := filepath.Join(dir, "emberkv.log")
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		db, err := Open(dir)
		if corrupt {
			if db != nil {
				db.Close()
			}
			if !errors.Is(err, ErrInvalidRecord) {
				t.Fatalf("corrupt Open = %v", err)
			}
			after, readErr := os.ReadFile(path)
			if readErr != nil || !bytes.Equal(data, after) {
				t.Fatal("corruption was silently changed")
			}
			if err := os.WriteFile(path, valid, 0600); err != nil {
				t.Fatal(err)
			}
			db, err = Open(dir)
		}
		if err != nil {
			t.Fatal(err)
		}
		defer func() { db.Close() }()
		for k := byte(0); k < 8; k++ {
			key := []byte{'k', k}
			got, ok, err := db.Get(key)
			want, exists := expected[string(key)]
			if err != nil || ok != exists || !bytes.Equal(got, want) {
				t.Fatalf("replay mismatch for %q", key)
			}
		}
		assertValue(t, db, "tail", "", false)
		setTestValue(t, db, "after", "durable")
		closeTestDB(t, db)
		db = openTestDB(t, dir)
		assertValue(t, db, "after", "durable", true)
		for key, want := range expected {
			assertValue(t, db, key, string(want), true)
		}
	})
}
