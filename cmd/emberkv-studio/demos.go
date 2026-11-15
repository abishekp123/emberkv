package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/abishekp123/emberkv"
)

type sampleEntry struct{ key, value string }

var datasets = map[string][]sampleEntry{
	"game":     {{"sample:game:player:42", `{"name":"Alex","level":18,"coins":750}`}, {"sample:game:inventory:42", `["compass","health-potion","iron-key"]`}, {"sample:game:progress:42", `{"chapter":4,"checkpoint":"north-gate"}`}},
	"settings": {{"sample:settings:theme", `"dark"`}, {"sample:settings:preferences", `{"language":"en","notifications":false}`}, {"sample:settings:config", `{"cacheTTL":300,"pageSize":20}`}},
	"commerce": {{"sample:commerce:product:1001", `{"name":"Mechanical keyboard","priceCents":9900}`}, {"sample:commerce:cart:42", `[{"productId":1001,"quantity":2}]`}, {"sample:commerce:inventory:1001", "37"}},
	"tasks":    {{"sample:tasks:task:1", `{"title":"Read the log format","status":"in-progress"}`}, {"sample:tasks:status:2", "done"}, {"sample:tasks:notes:1", "Check CRCs before trusting lengths. Values are just bytes."}},
}

func (s *studio) samples(req request) (any, int, error) {
	entries, ok := datasets[req.Dataset]
	if !ok {
		return nil, 0, fail(400, "dataset", "Choose game, settings, commerce, or tasks.")
	}
	if !req.Confirm {
		return nil, 0, fail(409, "confirmation_required", "Samples add records to the active database. Existing keys will not be overwritten.")
	}
	s.mutations.Lock()
	defer s.mutations.Unlock()
	for _, e := range entries {
		_, exists, err := s.db.Get([]byte(e.key))
		if err != nil {
			return nil, 0, err
		}
		if exists {
			return nil, 0, fail(409, "key_exists", "No samples added: key already exists: "+e.key)
		}
	}
	for i, e := range entries {
		if err := s.db.Set([]byte(e.key), []byte(e.value)); err != nil {
			return nil, 0, fmt.Errorf("sample load stopped after %d durable records (not a transaction): %w", i, err)
		}
	}
	return map[string]any{"added": len(entries), "prefix": "sample:" + req.Dataset + ":"}, 201, nil
}

// This controlled fixture demonstrates partial-tail recovery, not a power loss
// or actual process crash. Actual abrupt termination is tested in a subprocess.
// No path from the request or active DB is used here.
func (s *studio) recoveryDemo() (result any, status int, resultErr error) {
	if !s.recovery.TryLock() {
		return nil, 0, fail(409, "busy", "A recovery demonstration is already running.")
	}
	defer s.recovery.Unlock()
	dir, err := os.MkdirTemp("", "emberkv-recovery-")
	if err != nil {
		return nil, 0, err
	}
	defer os.RemoveAll(dir)
	db, err := emberkv.Open(dir)
	if err != nil {
		return nil, 0, err
	}
	defer func() { resultErr = errors.Join(resultErr, db.Close()) }()
	original := []byte{0, 255, 1, 128}
	if err = db.Set([]byte("committed"), original); err != nil {
		return nil, 0, err
	}
	before, err := db.Stats()
	if err != nil {
		return nil, 0, err
	}
	if err = db.Close(); err != nil {
		return nil, 0, err
	}
	f, err := os.OpenFile(filepath.Join(dir, "emberkv.log"), os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return nil, 0, err
	}
	_, writeErr := f.Write([]byte("EMB"))
	err = errors.Join(writeErr, f.Sync(), f.Close())
	if err != nil {
		return nil, 0, err
	}
	reopened, err := emberkv.Open(dir)
	if err != nil {
		return nil, 0, err
	}
	db = reopened
	repaired, err := db.Stats()
	if err != nil {
		return nil, 0, err
	}
	if err = db.Set([]byte("after-recovery"), []byte("durable")); err != nil {
		return nil, 0, err
	}
	if err = db.Close(); err != nil {
		return nil, 0, err
	}
	reopened, err = emberkv.Open(dir)
	if err != nil {
		return nil, 0, err
	}
	db = reopened
	for k, v := range map[string][]byte{"committed": original, "after-recovery": []byte("durable")} {
		got, ok, e := db.Get([]byte(k))
		if e != nil {
			return nil, 0, e
		}
		if !ok || !bytes.Equal(got, v) {
			return nil, 0, fmt.Errorf("recovery verification failed for %s", k)
		}
	}
	return map[string]any{"kind": "controlled truncated-tail fixture", "isolated": true, "verified": true, "committed_log_bytes": before.LogBytes, "damaged_log_bytes": before.LogBytes + 3, "repaired_log_bytes": repaired.LogBytes, "steps": []string{"Synced a binary record in a new temporary database.", "Closed the handle normally, then appended a three-byte incomplete header fixture.", "Reopened: replayed the valid record, truncated the incomplete tail, and synced the repair.", "Wrote a new key successfully and closed the database.", "Reopened again and verified both values byte for byte."}, "limitations": "This is not an actual crash or power-loss test. The Go suite separately kills a subprocess after an acknowledged durable write."}, 200, nil
}
