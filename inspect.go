package emberkv

import (
	"bytes"
	"container/heap"
	"errors"
	"fmt"
	"sort"
	"strings"
)

const MaxScanLimit = 1000

var (
	ErrInvalidLimit  = errors.New("emberkv: scan limit must be between 1 and 1000")
	ErrInvalidCursor = errors.New("emberkv: scan cursor must start with the prefix")
)

// Statistics is a snapshot taken under the DB mutex. LiveBytes counts key and
// value bytes, excluding Go allocation overhead and obsolete log records.
type Statistics struct {
	LiveKeys  int   `json:"live_keys"`
	LiveBytes int64 `json:"live_bytes"`
	LogBytes  int64 `json:"log_bytes"`
}

// Stats computes live bytes by visiting the index and reads the active file's
// size. It is O(number of live keys) and does not maintain performance counters.
func (db *DB) Stats() (Statistics, error) {
	if db == nil {
		return Statistics{}, ErrClosed
	}
	db.mu.Lock()
	defer db.mu.Unlock()
	if err := db.stateError(); err != nil {
		return Statistics{}, err
	}
	info, err := db.log.Stat()
	if err != nil {
		return Statistics{}, fmt.Errorf("stat active log: %w", err)
	}
	stats := Statistics{LiveKeys: len(db.index), LogBytes: info.Size()}
	for key, value := range db.index {
		stats.LiveBytes += int64(len(key)) + int64(len(value))
	}
	return stats, nil
}

// Entry owns copies of a key and value returned by Scan.
type Entry struct{ Key, Value []byte }

// Scan returns at most limit entries in bytewise lexicographic order, matching
// prefix and strictly after after. Empty prefix matches all keys; empty after
// starts at the beginning. A nonempty after must match prefix but need not exist.
// Use the last returned key as the next cursor. Pages across mutations are not
// a transactional snapshot. A bounded max-heap costs O(N log limit) time and
// O(limit) key references, without a second persistent index or write overhead.
func (db *DB) Scan(prefix, after []byte, limit int) ([]Entry, error) {
	if db == nil {
		return nil, ErrClosed
	}
	db.mu.Lock()
	defer db.mu.Unlock()
	if err := db.stateError(); err != nil {
		return nil, err
	}
	if limit < 1 || limit > MaxScanLimit {
		return nil, ErrInvalidLimit
	}
	if len(prefix) > maxKeyBytes || len(after) > maxKeyBytes {
		return nil, ErrKeyTooLarge
	}
	if len(after) > 0 && !bytes.HasPrefix(after, prefix) {
		return nil, ErrInvalidCursor
	}
	p, a := string(prefix), string(after)
	keys := make(keyHeap, 0, limit)
	for key := range db.index {
		if strings.HasPrefix(key, p) && key > a {
			if len(keys) < limit {
				heap.Push(&keys, key)
			} else if key < keys[0] {
				keys[0] = key
				heap.Fix(&keys, 0)
			}
		}
	}
	sort.Strings([]string(keys))
	if len(keys) > limit {
		keys = keys[:limit]
	}
	entries := make([]Entry, 0, len(keys))
	for _, key := range keys {
		entries = append(entries, Entry{Key: []byte(key), Value: bytes.Clone(db.index[key])})
	}
	return entries, nil
}

// The largest selected key stays at the root, ready to evict.
type keyHeap []string

func (h keyHeap) Len() int           { return len(h) }
func (h keyHeap) Less(i, j int) bool { return h[i] > h[j] }
func (h keyHeap) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *keyHeap) Push(x any)        { *h = append(*h, x.(string)) }
func (h *keyHeap) Pop() any          { a := *h; x := a[len(a)-1]; *h = a[:len(a)-1]; return x }
