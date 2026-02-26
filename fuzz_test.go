package emberkv

import (
	"bytes"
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
