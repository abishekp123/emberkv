package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/abishekp123/emberkv"
)

func testBackend(t *testing.T, dir string) (*emberkv.DB, http.Handler) {
	t.Helper()
	db, err := emberkv.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	return db, newCatalog(db).handler()
}
func request(t *testing.T, h http.Handler, method, path, body string, status int) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != status {
		t.Fatalf("%s %s: got %d, want %d: %s", method, path, w.Code, status, w.Body.String())
	}
	return w
}
func decode[T any](t *testing.T, w *httptest.ResponseRecorder) T {
	t.Helper()
	var result T
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	return result
}
func createProduct(t *testing.T, h http.Handler, name string) product {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"name": name, "description": "A useful product", "price_cents": 2400})
	w := request(t, h, "POST", "/api/products", string(body), 201)
	p := decode[product](t, w)
	if !validID(p.ID) || w.Header().Get("Location") != "/api/products/"+p.ID {
		t.Fatal("invalid generated ID or Location")
	}
	return p
}

func TestCRUDRestartAndCompaction(t *testing.T) {
	dir := t.TempDir()
	db, h := testBackend(t, dir)
	p := createProduct(t, h, "Notebook")
	got := decode[product](t, request(t, h, "GET", "/api/products/"+p.ID, "", 200))
	if got != p {
		t.Fatalf("get: %+v", got)
	}
	for i := 0; i < 3; i++ {
		request(t, h, "PUT", "/api/products/"+p.ID, fmt.Sprintf("{\"name\":\"Notebook revised\",\"description\":\"Edition %d\",\"price_cents\":1800}", i), 200)
	}
	removed := createProduct(t, h, "Temporary")
	request(t, h, "DELETE", "/api/products/"+removed.ID, "", 204)
	request(t, h, "GET", "/api/products/"+removed.ID, "", 404)
	stats := decode[emberkv.Statistics](t, request(t, h, "GET", "/api/stats", "", 200))
	if stats.LiveKeys != 1 || stats.LiveBytes <= 0 || stats.LogBytes <= stats.LiveBytes {
		t.Fatalf("stats: %+v", stats)
	}
	result := decode[struct{ Before, After emberkv.Statistics }](t, request(t, h, "POST", "/api/compact", "", 200))
	if result.Before.LogBytes != stats.LogBytes || result.After.LogBytes >= stats.LogBytes || result.After.LiveKeys != 1 {
		t.Fatalf("compaction: %+v", result)
	}
	after := createProduct(t, h, "After compaction")
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	_, h = testBackend(t, dir)
	got = decode[product](t, request(t, h, "GET", "/api/products/"+p.ID, "", 200))
	if got.Name != "Notebook revised" || got.PriceCents != 1800 {
		t.Fatalf("restart: %+v", got)
	}
	request(t, h, "GET", "/api/products/"+after.ID, "", 200)
	request(t, h, "GET", "/api/products/"+removed.ID, "", 404)
	request(t, h, "PUT", "/api/products/"+removed.ID, `{"name":"Resurrection","price_cents":0}`, 404)
	request(t, h, "DELETE", "/api/products/"+removed.ID, "", 404)
}

func TestListingPagination(t *testing.T) {
	db, h := testBackend(t, t.TempDir())
	page := decode[productPage](t, request(t, h, "GET", "/api/products?limit=2", "", 200))
	if len(page.Products) != 0 || page.Products == nil || page.NextAfter != "" {
		t.Fatalf("empty page: %+v", page)
	}
	if err := db.Set([]byte("unrelated"), []byte("value")); err != nil {
		t.Fatal(err)
	}
	ids := make(map[string]bool)
	for i := 0; i < 5; i++ {
		p := createProduct(t, h, fmt.Sprintf("Product %d", i))
		ids[p.ID] = true
	}
	after, previous := "", ""
	count := 0
	for pageNumber := 0; pageNumber < 3; pageNumber++ {
		page = decode[productPage](t, request(t, h, "GET", "/api/products?limit=2&after="+after, "", 200))
		if len(page.Products) > 2 {
			t.Fatal("limit exceeded")
		}
		for _, p := range page.Products {
			if !ids[p.ID] || p.ID <= previous {
				t.Fatal("duplicate, missing or unordered product")
			}
			delete(ids, p.ID)
			previous = p.ID
			count++
		}
		after = page.NextAfter
		if pageNumber < 2 && after == "" {
			t.Fatal("missing next cursor")
		}
	}
	if count != 5 || len(ids) != 0 || after != "" {
		t.Fatalf("incomplete pagination: count=%d remaining=%v", count, ids)
	}
}

func TestProductValidation(t *testing.T) {
	_, h := testBackend(t, t.TempDir())
	for _, body := range []string{
		"{", "null", "[]", "{}", `{"name":" ","price_cents":1}`,
		`{"name":"Product"}`, `{"name":"Product","price_cents":null}`,
		`{"name":"Product","price_cents":1.2}`, `{"name":"Product","price_cents":-1}`,
		`{"name":"Product","price_cents":1000000001}`, `{"name":"Product","price_cents":"100"}`,
		`{"name":"Product","price_cents":1,"extra":true}`, `{"name":"Product","price_cents":1} {}`,
		`{"name":"` + strings.Repeat("x", 121) + `","price_cents":1}`,
		`{"name":"Product","description":"` + strings.Repeat("x", 2001) + `","price_cents":1}`,
	} {
		w := request(t, h, "POST", "/api/products", body, 400)
		if decode[map[string]string](t, w)["error"] == "" {
			t.Fatal("missing error message")
		}
	}
	request(t, h, "POST", "/api/products", strings.Repeat("x", maxRequestBytes+1), 413)
	request(t, h, "POST", "/api/products", `{"name":"Free","price_cents":0}`, 201)
	request(t, h, "POST", "/api/products", `{"name":"Maximum","price_cents":1000000000}`, 201)
	for _, path := range []string{"/api/products?limit=0", "/api/products?limit=101", "/api/products?limit=no", "/api/products?after=bad", "/api/products/bad"} {
		request(t, h, "GET", path, "", 400)
	}
	request(t, h, "GET", "/api/products/"+strings.Repeat("0", 32), "", 404)
	r := httptest.NewRequest("POST", "/api/products", strings.NewReader(`{"name":"Wrong media","price_cents":1}`))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 415 {
		t.Fatalf("media type: %d", w.Code)
	}
	r.Header.Set("Origin", "https://elsewhere.example")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatalf("cross origin: %d", w.Code)
	}
}

func TestConcurrentUpdateDeleteDoesNotResurrect(t *testing.T) {
	_, h := testBackend(t, t.TempDir())
	for i := 0; i < 10; i++ {
		p := createProduct(t, h, "Race")
		start := make(chan struct{})
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			r := httptest.NewRequest("PUT", "/api/products/"+p.ID, strings.NewReader(`{"name":"Updated","price_cents":1}`))
			r.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != 200 && w.Code != 404 {
				t.Errorf("update: %d", w.Code)
			}
		}()
		go func() { defer wg.Done(); <-start; request(t, h, "DELETE", "/api/products/"+p.ID, "", 204) }()
		close(start)
		wg.Wait()
		request(t, h, "GET", "/api/products/"+p.ID, "", 404)
	}
}

func TestAssetsAndClosedStorage(t *testing.T) {
	db, h := testBackend(t, t.TempDir())
	for _, path := range []string{"/", "/app.js", "/style.css"} {
		w := request(t, h, "GET", path, "", 200)
		if w.Body.Len() == 0 {
			t.Fatal("empty asset")
		}
	}
	p := createProduct(t, h, "<img src=x onerror=alert(1)>")
	got := decode[product](t, request(t, h, "GET", "/api/products/"+p.ID, "", 200))
	if got.Name != p.Name {
		t.Fatal("product text not preserved")
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/api/stats", "/api/products", "/api/products/" + p.ID} {
		request(t, h, "GET", path, "", 503)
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
	if err := serve(context.Background(), listener.Addr().String(), dir); err == nil {
		t.Fatal("expected address conflict")
	}
	db, err = emberkv.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
}

// Use actual HTTP connections as well as the focused handler tests above.
func TestLiveHTTPRestart(t *testing.T) {
	dir := t.TempDir()
	db, h := testBackend(t, dir)
	server := httptest.NewServer(h)
	defer func() { server.Close() }()
	call := func(method, path, body string, status int) []byte {
		t.Helper()
		r, err := http.NewRequest(method, server.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		if body != "" {
			r.Header.Set("Content-Type", "application/json")
		}
		response, err := server.Client().Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		data, err := io.ReadAll(response.Body)
		if err != nil {
			t.Fatal(err)
		}
		if response.StatusCode != status {
			t.Fatalf("%s %s: %d %s", method, path, response.StatusCode, data)
		}
		return data
	}
	body := `{"name":"Live HTTP notebook","description":"Verified through a real connection","price_cents":2400}`
	var p product
	if err := json.Unmarshal(call("POST", "/api/products", body, 201), &p); err != nil {
		t.Fatal(err)
	}
	call("PUT", "/api/products/"+p.ID, strings.Replace(body, "2400", "1800", 1), 200)
	var removed product
	if err := json.Unmarshal(call("POST", "/api/products", body, 201), &removed); err != nil {
		t.Fatal(err)
	}
	call("DELETE", "/api/products/"+removed.ID, "", 204)
	call("GET", "/api/products?limit=1", "", 200)
	var compacted struct{ Before, After emberkv.Statistics }
	if err := json.Unmarshal(call("POST", "/api/compact", "", 200), &compacted); err != nil {
		t.Fatal(err)
	}
	if compacted.After.LogBytes >= compacted.Before.LogBytes {
		t.Fatal("live compaction did not shrink log")
	}
	server.Close()
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, h = testBackend(t, dir)
	server = httptest.NewServer(h)
	var got product
	if err := json.Unmarshal(call("GET", "/api/products/"+p.ID, "", 200), &got); err != nil {
		t.Fatal(err)
	}
	if got.PriceCents != 1800 {
		t.Fatalf("persisted price: %d", got.PriceCents)
	}
	call("GET", "/api/products/"+removed.ID, "", 404)
	call("GET", "/api/stats", "", 200)
	call("GET", "/", "", 200)
}
