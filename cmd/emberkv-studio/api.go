package main

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"mime"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/abishekp123/emberkv"
)

//go:embed web/*
var assets embed.FS

const maxRequestBytes = 3 << 20
const maxPageSize = 20

type blob struct {
	Encoding string `json:"encoding"`
	Data     string `json:"data"`
}

func (b blob) decode() ([]byte, error) {
	var data []byte
	var err error
	switch b.Encoding {
	case "text", "json":
		if !utf8.ValidString(b.Data) {
			return nil, fmt.Errorf("text must be UTF-8")
		}
		data = []byte(b.Data)
		if b.Encoding == "json" && !json.Valid(data) {
			return nil, fmt.Errorf("invalid JSON value")
		}
	case "hex":
		data, err = hex.DecodeString(b.Data)
	case "base64":
		if strings.ContainsAny(b.Data, "\r\n") {
			return nil, fmt.Errorf("base64 must not contain whitespace")
		}
		data, err = base64.StdEncoding.Strict().DecodeString(b.Data)
	default:
		return nil, fmt.Errorf("encoding must be text, json, hex, or base64")
	}
	if err != nil {
		return nil, fmt.Errorf("invalid %s data: %w", b.Encoding, err)
	}
	if len(data) > 1<<20 {
		return nil, fmt.Errorf("decoded data exceeds 1 MiB")
	}
	return data, nil
}
func encoded(b []byte) blob { return blob{"base64", base64.StdEncoding.EncodeToString(b)} }

type record struct {
	Key        blob `json:"key"`
	Value      blob `json:"value"`
	KeyBytes   int  `json:"key_bytes"`
	ValueBytes int  `json:"value_bytes"`
	Preview    bool `json:"preview"`
}

func wireRecord(k, v []byte, preview bool) record {
	n := len(v)
	if preview && n > 128 {
		v = v[:128]
	}
	return record{encoded(k), encoded(v), len(k), n, preview && n > 128}
}

type request struct {
	Key     blob   `json:"key"`
	Value   blob   `json:"value"`
	Prefix  blob   `json:"prefix"`
	After   string `json:"after"`
	Limit   int    `json:"limit"`
	Offset  int64  `json:"offset"`
	Mode    string `json:"mode"`
	Confirm bool   `json:"confirm"`
	Command string `json:"command"`
	Dataset string `json:"dataset"`
}
type apiFailure struct {
	Status  int    `json:"-"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *apiFailure) Error() string               { return e.Message }
func fail(status int, code, message string) error { return &apiFailure{status, code, message} }

type studio struct {
	db        *emberkv.DB
	mutations sync.Mutex
	recovery  sync.Mutex
}

func newStudio(db *emberkv.DB) *studio { return &studio{db: db} }
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func sendError(w http.ResponseWriter, err error) {
	var f *apiFailure
	if !errors.As(err, &f) {
		f = &apiFailure{500, "storage_error", "Storage operation failed. Check the server log."}
		if errors.Is(err, emberkv.ErrNeedsRecovery) || errors.Is(err, emberkv.ErrClosed) {
			f = &apiFailure{503, "needs_recovery", "Storage is unavailable. Close and reopen; the last write outcome may be uncertain."}
		}
		if errors.Is(err, emberkv.ErrInvalidKey) || errors.Is(err, emberkv.ErrKeyTooLarge) || errors.Is(err, emberkv.ErrValueTooLarge) || errors.Is(err, emberkv.ErrEntryTooLarge) || errors.Is(err, emberkv.ErrInvalidCursor) || errors.Is(err, emberkv.ErrInvalidLimit) || errors.Is(err, emberkv.ErrLogCursor) {
			f = &apiFailure{400, "invalid_input", err.Error()}
		}
		if errors.Is(err, emberkv.ErrInspectionLimit) {
			f = &apiFailure{413, "inspection_limit", err.Error()}
		}
		if f.Status >= 500 {
			log.Printf("Studio: %v", err)
		}
	}
	writeJSON(w, f.Status, map[string]any{"error": f})
}
func readRequest(w http.ResponseWriter, r *http.Request) (request, error) {
	var req request
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" {
		return req, fail(415, "content_type", "Send application/json.")
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxRequestBytes))
	if err != nil {
		var large *http.MaxBytesError
		if errors.As(err, &large) {
			return req, fail(413, "request_limit", "Request exceeds 3 MiB.")
		}
		return req, fail(400, "invalid_body", "Cannot read request.")
	}
	if !utf8.Valid(body) || len(bytes.TrimSpace(body)) == 0 || bytes.TrimSpace(body)[0] != '{' {
		return req, fail(400, "invalid_json", "Send a UTF-8 JSON object.")
	}
	if err := validateUnicodeEscapes(body); err != nil {
		return req, fail(400, "invalid_unicode", err.Error())
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		return req, fail(400, "invalid_json", err.Error())
	}
	if dec.Decode(new(any)) != io.EOF {
		return req, fail(400, "invalid_json", "Send exactly one JSON object.")
	}
	return req, nil
}
func (s *studio) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		operation := strings.TrimPrefix(r.URL.Path, "/api/")
		allowed := map[string]bool{"stats": true, "read": true, "write": true, "delete": true, "scan": true, "log": true, "compact": true, "console": true, "samples": true, "recovery": true}
		if !allowed[operation] {
			sendError(w, fail(404, "not_found", "Unknown API operation."))
			return
		}
		method := "POST"
		if operation == "stats" {
			method = "GET"
		}
		if r.Method != method {
			w.Header().Set("Allow", method)
			sendError(w, fail(405, "method", "Use "+method))
			return
		}
		var req request
		var err error
		if method == "POST" {
			req, err = readRequest(w, r)
			if err != nil {
				sendError(w, err)
				return
			}
		}
		data, status, err := s.execute(operation, req)
		if err != nil {
			sendError(w, err)
			return
		}
		writeJSON(w, status, map[string]any{"data": data})
	})
	web, _ := fs.Sub(assets, "web")
	mux.Handle("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" && r.Method != "HEAD" {
			sendError(w, fail(405, "method", "Use GET."))
			return
		}
		http.FileServerFS(web).ServeHTTP(w, r)
	}))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'")
		w.Header().Set("Referrer-Policy", "no-referrer")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set("Cache-Control", "no-store")
		}
		// Reject DNS rebinding hostnames as well as cross-site browser requests.
		host := r.Host
		if h, _, e := net.SplitHostPort(host); e == nil {
			host = h
		}
		ip := net.ParseIP(host)
		if host != "localhost" && (ip == nil || !ip.IsLoopback()) {
			sendError(w, fail(403, "host", "Use a localhost or loopback URL."))
			return
		}
		scheme := "http"
		if r.TLS != nil {
			scheme = "https"
		}
		origin := r.Header.Get("Origin")
		if (origin != "" && origin != scheme+"://"+r.Host) || r.Header.Get("Sec-Fetch-Site") == "cross-site" {
			sendError(w, fail(403, "origin", "Use Studio from its own local URL."))
			return
		}
		mux.ServeHTTP(w, r)
	})
}
func decodeInput(b blob) ([]byte, error) {
	data, err := b.decode()
	if err != nil {
		return nil, fail(400, "encoding", err.Error())
	}
	return data, nil
}
func (s *studio) execute(op string, req request) (any, int, error) {
	switch op {
	case "stats":
		stats, err := s.db.Stats()
		return stats, 200, err
	case "read", "write", "delete":
		key, err := decodeInput(req.Key)
		if err != nil {
			return nil, 0, err
		}
		if op == "read" {
			v, exists, err := s.db.Get(key)
			if err != nil {
				return nil, 0, err
			}
			if !exists {
				return nil, 0, fail(404, "not_found", "Key not found.")
			}
			return wireRecord(key, v, false), 200, nil
		}
		if op == "delete" && !req.Confirm {
			return nil, 0, fail(409, "confirmation_required", "Confirm deletion of this key.")
		}
		if op == "write" && req.Mode != "create" && req.Mode != "replace" && req.Mode != "upsert" {
			return nil, 0, fail(400, "mode", "Mode must be create, replace, or upsert.")
		}
		var value []byte
		if op == "write" {
			value, err = decodeInput(req.Value)
			if err != nil {
				return nil, 0, err
			}
		}
		s.mutations.Lock()
		defer s.mutations.Unlock()
		_, exists, err := s.db.Get(key)
		if err != nil {
			return nil, 0, err
		}
		if op == "delete" {
			if !exists {
				return nil, 0, fail(404, "not_found", "Key not found.")
			}
			err = s.db.Delete(key)
			return map[string]bool{"deleted": err == nil}, 200, err
		}
		if exists && req.Mode == "create" {
			return nil, 0, fail(409, "key_exists", "Key already exists. Open it and explicitly replace its value.")
		}
		if !exists && req.Mode == "replace" {
			return nil, 0, fail(404, "not_found", "Key no longer exists. Create it explicitly.")
		}
		err = s.db.Set(key, value)
		status := 200
		if !exists {
			status = 201
		}
		return wireRecord(key, value, false), status, err
	case "scan":
		if req.Limit == 0 {
			req.Limit = maxPageSize
		}
		if req.Limit < 1 || req.Limit > maxPageSize {
			return nil, 0, fail(400, "limit", "Page limit must be 1–20.")
		}
		if req.Prefix.Encoding == "" {
			req.Prefix.Encoding = "text"
		}
		prefix, err := decodeInput(req.Prefix)
		if err != nil {
			return nil, 0, err
		}
		after, err := decodeInput(blob{"base64", req.After})
		if err != nil {
			return nil, 0, err
		}
		entries, err := s.db.Scan(prefix, after, req.Limit+1)
		if err != nil {
			return nil, 0, err
		}
		rows := make([]record, 0, req.Limit)
		size := 0
		next := ""
		for i, e := range entries {
			if i == req.Limit || (size+len(e.Key) > 2<<20 && len(rows) > 0) {
				next = rows[len(rows)-1].Key.Data
				break
			}
			rows = append(rows, wireRecord(e.Key, e.Value, true))
			size += len(e.Key)
		}
		return map[string]any{"records": rows, "next_after": next}, 200, nil
	case "log":
		if req.Limit == 0 {
			req.Limit = 20
		}
		page, err := s.db.InspectLog(req.Offset, req.Limit)
		return page, 200, err
	case "compact":
		return s.compact(req.Confirm)
	case "console":
		return s.command(req)
	case "samples":
		return s.samples(req)
	case "recovery":
		return s.recoveryDemo()
	}
	return nil, 0, fail(404, "not_found", "Unknown operation.")
}

// Fingerprint scans every live key and checks Get while mutations are excluded.
// Length framing prevents ambiguous concatenation. This verifies accessibility,
// not a fresh on-disk replay; restart tests cover that separately.
func (s *studio) fingerprint() (string, error) {
	hash := sha256.New()
	var after []byte
	for {
		entries, err := s.db.Scan(nil, after, 100)
		if err != nil {
			return "", err
		}
		if len(entries) == 0 {
			break
		}
		for _, e := range entries {
			v, ok, err := s.db.Get(e.Key)
			if err != nil {
				return "", err
			}
			if !ok || !bytes.Equal(v, e.Value) {
				return "", fmt.Errorf("live data verification failed")
			}
			for _, b := range [][]byte{e.Key, v} {
				var n [8]byte
				binary.LittleEndian.PutUint64(n[:], uint64(len(b)))
				hash.Write(n[:])
				hash.Write(b)
			}
		}
		after = entries[len(entries)-1].Key
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}
func (s *studio) compact(confirm bool) (any, int, error) {
	if !confirm {
		return nil, 0, fail(409, "confirmation_required", "Compaction rewrites the active log. Confirm to continue.")
	}
	if !s.mutations.TryLock() {
		return nil, 0, fail(409, "busy", "A mutation or compaction is in progress. Refresh before retrying.")
	}
	defer s.mutations.Unlock()
	start := time.Now()
	before, err := s.db.Stats()
	if err != nil {
		return nil, 0, err
	}
	digest, err := s.fingerprint()
	if err != nil {
		return nil, 0, err
	}
	if err = s.db.Compact(); err != nil {
		return nil, 0, err
	}
	after, err := s.db.Stats()
	if err != nil {
		return nil, 0, err
	}
	checked, err := s.fingerprint()
	if err != nil {
		return nil, 0, err
	}
	if checked != digest {
		return nil, 0, fmt.Errorf("compaction live data mismatch")
	}
	return map[string]any{"before": before, "after": after, "reclaimed_bytes": before.LogBytes - after.LogBytes, "verified": true, "sha256": checked, "duration_ms": time.Since(start).Milliseconds()}, 200, nil
}

// encoding/json replaces unpaired UTF-16 escapes with U+FFFD. Reject them so
// the text transport never silently substitutes a different key or value.
func validateUnicodeEscapes(data []byte) error {
	inString := false
	for i := 0; i < len(data); i++ {
		if data[i] == '"' {
			inString = !inString
			continue
		}
		if !inString || data[i] != 92 {
			continue
		}
		i++
		if i >= len(data) {
			break
		}
		if data[i] != 'u' {
			continue
		}
		if i+4 >= len(data) {
			break
		}
		n, err := strconv.ParseUint(string(data[i+1:i+5]), 16, 16)
		if err != nil {
			continue
		}
		i += 4
		if n >= 0xdc00 && n <= 0xdfff {
			return fmt.Errorf("unpaired Unicode surrogate; use hex or base64 for arbitrary bytes")
		}
		if n >= 0xd800 && n <= 0xdbff {
			if i+6 >= len(data) || data[i+1] != 92 || data[i+2] != 'u' {
				return fmt.Errorf("unpaired Unicode surrogate")
			}
			low, err := strconv.ParseUint(string(data[i+3:i+7]), 16, 16)
			if err != nil || low < 0xdc00 || low > 0xdfff {
				return fmt.Errorf("unpaired Unicode surrogate")
			}
			i += 6
		}
	}
	return nil
}
