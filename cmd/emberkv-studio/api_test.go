package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/abishekp123/emberkv"
)

func testStudio(t *testing.T) (*studio, http.Handler, string) {
	t.Helper()
	dir := t.TempDir()
	db, err := emberkv.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	s := newStudio(db)
	return s, s.handler(), dir
}
func call(t *testing.T, h http.Handler, op string, req any, want int) json.RawMessage {
	t.Helper()
	body, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	method := "POST"
	if op == "stats" {
		method = "GET"
	}
	r := httptest.NewRequest(method, "http://localhost/api/"+op, bytes.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != want {
		t.Fatalf("%s: status %d want %d: %s", op, w.Code, want, w.Body.String())
	}
	var out struct {
		Data  json.RawMessage `json:"data"`
		Error *apiFailure     `json:"error"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if want >= 400 && out.Error == nil {
		t.Fatal("missing error envelope")
	}
	return out.Data
}
func decodedRecord(t *testing.T, data []byte) record {
	t.Helper()
	var r record
	if err := json.Unmarshal(data, &r); err != nil {
		t.Fatal(err)
	}
	return r
}
func TestBinaryCRUDCollisionRestart(t *testing.T) {
	s, h, dir := testStudio(t)
	key := []byte{255, 0, 128}
	value := []byte{0, 255, 254, 128, 10}
	req := request{Key: encoded(key), Value: encoded(value), Mode: "create"}
	got := decodedRecord(t, call(t, h, "write", req, 201))
	if got.Key != req.Key || got.Value != req.Value {
		t.Fatal(got)
	}
	call(t, h, "write", req, 409)
	req.Mode = "replace"
	req.Value = blob{"text", ""}
	call(t, h, "write", req, 200)
	got = decodedRecord(t, call(t, h, "read", req, 200))
	if got.ValueBytes != 0 || got.Value.Data != "" {
		t.Fatal(got)
	}
	req.Value = encoded(value)
	call(t, h, "write", req, 200)
	call(t, h, "compact", request{}, 409)
	data := call(t, h, "compact", request{Confirm: true}, 200)
	if !bytes.Contains(data, []byte(`"verified":true`)) {
		t.Fatal(string(data))
	}
	if err := s.db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err := emberkv.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	h = newStudio(db).handler()
	got = decodedRecord(t, call(t, h, "read", req, 200))
	if got.Value != req.Value {
		t.Fatal(got)
	}
	call(t, h, "delete", req, 409)
	req.Confirm = true
	call(t, h, "delete", req, 200)
	call(t, h, "read", req, 404)
	call(t, h, "write", req, 404)
}
func TestScanPaginationAndLargeValues(t *testing.T) {
	_, h, _ := testStudio(t)
	for i := 0; i < 9; i++ {
		call(t, h, "write", request{Key: blob{"text", fmt.Sprintf("p:%02d", i)}, Value: blob{"text", strings.Repeat("v", 400)}, Mode: "create"}, 201)
	}
	var cursor string
	var keys []string
	for {
		data := call(t, h, "scan", request{Prefix: blob{"text", "p:"}, After: cursor, Limit: 2}, 200)
		var page struct {
			Records []record `json:"records"`
			Next    string   `json:"next_after"`
		}
		json.Unmarshal(data, &page)
		for _, e := range page.Records {
			k, _ := e.Key.decode()
			keys = append(keys, string(k))
			if !e.Preview || e.ValueBytes != 400 {
				t.Fatal(e)
			}
		}
		cursor = page.Next
		if cursor == "" {
			break
		}
	}
	if len(keys) != 9 || keys[0] != "p:00" || keys[8] != "p:08" {
		t.Fatal(keys)
	}
	call(t, h, "scan", request{Prefix: blob{"text", "p:"}, After: encoded([]byte("wrong")).Data}, 400)
	// Largest combined key/value record, and one byte beyond it.
	req := request{Key: blob{"text", "k"}, Value: blob{"base64", encoded(bytes.Repeat([]byte{255}, (1<<20)-1)).Data}, Mode: "create"}
	call(t, h, "write", req, 201)
	got := decodedRecord(t, call(t, h, "read", req, 200))
	if got.ValueBytes != (1<<20)-1 {
		t.Fatal(got.ValueBytes)
	}
	req.Mode = "replace"
	req.Value = encoded(make([]byte, 1<<20))
	call(t, h, "write", req, 400)
}
func TestValidationAndBrowserBoundary(t *testing.T) {
	_, h, _ := testStudio(t)
	for _, r := range []request{{Key: blob{"text", ""}, Value: blob{"text", "x"}, Mode: "create"}, {Key: blob{"hex", "f"}, Value: blob{"text", "x"}, Mode: "create"}, {Key: blob{"base64", "/x=="}, Value: blob{"text", "x"}, Mode: "create"}, {Key: blob{"text", "k"}, Value: blob{"json", "{"}, Mode: "create"}, {Key: blob{"text", "k"}, Value: blob{"wat", "x"}, Mode: "create"}, {Key: blob{"text", "k"}, Value: blob{"text", "x"}}} {
		call(t, h, "write", r, 400)
	}
	for _, tc := range []struct {
		method, path, body, content, host, origin string
		status                                    int
	}{
		{"POST", "write", "{}", "text/plain", "localhost", "", 415},
		{"POST", "write", "{\"unknown\":1}", "application/json", "localhost", "", 400},
		{"POST", "write", "{} {}", "application/json", "localhost", "", 400},
		{"POST", "write", "null", "application/json", "localhost", "", 400},
		{"POST", "write", strings.Repeat("x", maxRequestBytes+1), "application/json", "localhost", "", 413},
		{"POST", "write", "{}", "application/json", "evil.example", "", 403},
		{"GET", "stats", "", "", "localhost", "https://evil.example", 403},
		{"GET", "write", "", "", "localhost", "", 405},
		{"POST", "unknown", "{}", "application/json", "localhost", "", 404},
	} {
		r := httptest.NewRequest(tc.method, "http://"+tc.host+"/api/"+tc.path, strings.NewReader(tc.body))
		r.Header.Set("Content-Type", tc.content)
		r.Header.Set("Origin", tc.origin)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Fatalf("%+v: %d %s", tc, w.Code, w.Body.String())
		}
	}
}
func TestConsoleGrammarAndSharedState(t *testing.T) {
	_, h, _ := testStudio(t)
	commands := []struct {
		command string
		status  int
	}{
		{`SET user:1001 "{\"name\":\"Alex\"}" json`, 201}, {`GET user:1001`, 200}, {`SET empty ""`, 201},
		{`SET /wA= AAEC base64 base64`, 201}, {`GET /wA= base64`, 200}, {`SCAN "" 2`, 200}, {`STATS`, 200}, {`HELP`, 200}, {`CLEAR`, 200},
		{`SET key`, 400}, {`GET "unfinished`, 400}, {`GET 'key'`, 400}, {`GET "key"junk`, 400}, {`GET "\q"`, 400}, {`GET key | sh`, 400}, {`SCAN "" 0`, 400}, {`STATS extra`, 400}, {`BOGUS`, 400}, {`COMPACT`, 409}, {`DELETE empty`, 409},
	}
	for _, c := range commands {
		call(t, h, "console", request{Command: c.command}, c.status)
	}
	call(t, h, "read", request{Key: blob{"text", "user:1001"}}, 200)
	call(t, h, "console", request{Command: "DELETE empty", Confirm: true}, 200)
	call(t, h, "read", request{Key: blob{"text", "empty"}}, 404)
	call(t, h, "console", request{Command: "COMPACT", Confirm: true}, 200)
}
func TestSamplesRecoveryAndBusyCompaction(t *testing.T) {
	s, h, _ := testStudio(t)
	before, _ := s.db.Stats()
	call(t, h, "recovery", request{}, 200)
	after, _ := s.db.Stats()
	if before != after {
		t.Fatal("recovery touched active DB")
	}
	for name, entries := range datasets {
		call(t, h, "samples", request{Dataset: name}, 409)
		call(t, h, "samples", request{Dataset: name, Confirm: true}, 201)
		call(t, h, "samples", request{Dataset: name, Confirm: true}, 409)
		for _, e := range entries {
			got, ok, err := s.db.Get([]byte(e.key))
			if err != nil || !ok || string(got) != e.value {
				t.Fatal(e)
			}
		}
	}
	call(t, h, "samples", request{Dataset: "unknown", Confirm: true}, 400)
	s.mutations.Lock()
	call(t, h, "compact", request{Confirm: true}, 409)
	s.mutations.Unlock()
	s.recovery.Lock()
	call(t, h, "recovery", request{}, 409)
	s.recovery.Unlock()
	s.db.Close()
	call(t, h, "stats", nil, 503)
}
func TestConcurrentCreateOnlyOneWins(t *testing.T) {
	s, _, _ := testStudio(t)
	var wg sync.WaitGroup
	statuses := make(chan int, 20)
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, status, err := s.execute("write", request{Key: blob{"text", "same"}, Value: blob{"text", "v"}, Mode: "create"})
			if err != nil {
				f, ok := err.(*apiFailure)
				if !ok {
					t.Error(err)
					return
				}
				status = f.Status
			}
			statuses <- status
		}()
	}
	wg.Wait()
	close(statuses)
	counts := map[int]int{}
	for status := range statuses {
		counts[status]++
	}
	if !reflect.DeepEqual(counts, map[int]int{201: 1, 409: 19}) {
		t.Fatal(counts)
	}
}
func TestServerStartupAndShutdownReleaseDatabase(t *testing.T) {
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := serve(ctx, "127.0.0.1:0", dir); err != nil {
		t.Fatal(err)
	}
	db, err := emberkv.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	if err := serve(context.Background(), listener.Addr().String(), dir); err == nil || !strings.Contains(err.Error(), "choose another port") {
		t.Fatalf("address conflict: %v", err)
	}
	db, err = emberkv.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
}
func TestLiveHTTPAndEmbeddedAssets(t *testing.T) {
	s, h, dir := testStudio(t)
	server := httptest.NewServer(h)
	body := `{"key":{"encoding":"hex","data":"ff00"},"value":{"encoding":"base64","data":"AP8B"},"mode":"create"}`
	response, err := http.Post(server.URL+"/api/write", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(io.Discard, response.Body)
	response.Body.Close()
	if response.StatusCode != 201 {
		t.Fatal(response.Status)
	}
	index, err := assets.ReadFile("web/index.html")
	if err != nil {
		t.Fatal(err)
	}
	paths := []string{"/", "/favicon.svg"}
	for _, match := range regexp.MustCompile(`(?:src|href)="(/assets/[^" ]+)"`).FindAllStringSubmatch(string(index), -1) {
		paths = append(paths, match[1])
	}
	if len(paths) < 4 {
		t.Fatal("production HTML must reference compiled JS and CSS assets")
	}
	for _, path := range paths {
		resp, err := http.Get(server.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		data, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 200 || len(data) == 0 || resp.Header.Get("Content-Security-Policy") == "" {
			t.Fatalf("asset %s: %s", path, resp.Status)
		}
	}
	server.Close()
	s.db.Close()
	db, err := emberkv.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	server = httptest.NewServer(newStudio(db).handler())
	defer server.Close()
	response, err = http.Post(server.URL+"/api/read", "application/json", strings.NewReader(`{"key":{"encoding":"hex","data":"ff00"}}`))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	data, _ := io.ReadAll(response.Body)
	if response.StatusCode != 200 || !bytes.Contains(data, []byte("AP8B")) {
		t.Fatal(string(data))
	}
}
func FuzzConsoleTokens(f *testing.F) {
	for _, s := range []string{`SET key "value"`, `GET /w== base64`, `"\q"`, ""} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if len(s) > 4096 {
			t.Skip()
		}
		tokens, err := tokenize(s)
		if err == nil && len(tokens) > 6 {
			t.Fatal("unbounded arguments")
		}
	})
}

func TestUnicodeTextNeverSilentlyReplaced(t *testing.T) {
	_, h, _ := testStudio(t)
	for _, escaped := range []string{`\ud800`, `\udc00`, `\ud800X`, `\ud800\u0041`} {
		body := `{"key":{"encoding":"text","data":"` + escaped + `"},"value":{"encoding":"text","data":"v"},"mode":"create"}`
		r := httptest.NewRequest("POST", "http://localhost/api/write", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 400 {
			t.Fatalf("%s: %d", escaped, w.Code)
		}
	}
	for _, text := range []string{`"\ud83e\udd8a"`, `"\\ud800"`, `"hello"`} {
		if err := validateUnicodeEscapes([]byte(text)); err != nil {
			t.Fatal(err)
		}
	}
	call(t, h, "console", request{Command: `SET "\ud800" value`}, 400)
	call(t, h, "write", request{Key: blob{"text", "binary"}, Value: blob{"base64", "AA==\n"}, Mode: "create"}, 400)
}
