package emberkv

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
)

// Inspection intentionally bounds work while holding the storage mutex.
const MaxInspectBytes = 64 << 20

var ErrInspectionLimit = errors.New("emberkv: log inspection is limited to 64 MiB; compact or inspect offline")
var ErrLogCursor = errors.New("emberkv: log cursor is not a record boundary; refresh after compaction")

type LogEntry struct {
	Offset       int64  `json:"offset"`
	Size         int64  `json:"size"`
	Version      byte   `json:"version"`
	Operation    string `json:"operation"`
	State        string `json:"state"`
	KeyBytes     int    `json:"key_bytes"`
	ValueBytes   int    `json:"value_bytes"`
	KeyPreview   []byte `json:"key_preview"`
	ValuePreview []byte `json:"value_preview"`
}
type LogPage struct {
	Records    []LogEntry `json:"records"`
	NextOffset int64      `json:"next_offset"`
	LogBytes   int64      `json:"log_bytes"`
}

// InspectLog reads actual validated records. Previews are at most 64/128 bytes.
// It scans the whole log to determine the latest record for each selected key.
// The mutex makes this one consistent snapshot, not a snapshot across pages.
// No data is repaired or changed. Callers must refresh cursors after compaction.
func (db *DB) InspectLog(offset int64, limit int) (LogPage, error) {
	out := LogPage{Records: make([]LogEntry, 0), NextOffset: -1}
	if db == nil {
		return out, ErrClosed
	}
	db.mu.Lock()
	defer db.mu.Unlock()
	if err := db.stateError(); err != nil {
		return out, err
	}
	if limit < 1 || limit > 100 {
		return out, ErrInvalidLimit
	}
	if offset < 0 {
		return out, ErrLogCursor
	}
	info, err := db.log.Stat()
	if err != nil {
		return out, err
	}
	out.LogBytes = info.Size()
	if info.Size() > MaxInspectBytes {
		return out, ErrInspectionLimit
	}
	f, err := os.Open(db.logPath)
	if err != nil {
		return out, err
	}
	defer f.Close()
	latest := make(map[string]int64)
	selected := make([]string, 0, limit)
	boundary := false
	var pos int64
	for {
		if pos == offset {
			boundary = true
		}
		rec, err := readLogRecord(f)
		if err == io.EOF {
			break
		}
		if err != nil {
			return out, fmt.Errorf("%w at offset %d: %w", ErrInvalidRecord, pos, err)
		}
		key := string(rec.key)
		if pos >= offset && len(out.Records) < limit {
			operation := "SET"
			if rec.op == opDelete {
				operation = "DELETE"
			}
			out.Records = append(out.Records, LogEntry{pos, rec.size, rec.version, operation, "superseded", len(rec.key), len(rec.value), bytes.Clone(rec.key[:min(64, len(rec.key))]), bytes.Clone(rec.value[:min(128, len(rec.value))])})
			selected = append(selected, key)
			latest[key] = pos
			out.NextOffset = pos + rec.size
		}
		if _, ok := latest[key]; ok {
			latest[key] = pos
		}
		pos += rec.size
	}
	if !boundary {
		return out, ErrLogCursor
	}
	for i, key := range selected {
		if latest[key] == out.Records[i].Offset {
			out.Records[i].State = "current"
			if out.Records[i].Operation == "DELETE" {
				out.Records[i].State = "tombstone"
			}
		}
	}
	if out.NextOffset >= pos {
		out.NextOffset = -1
	}
	return out, nil
}
