package main

import (
	"bytes"
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/abishekp123/emberkv"
)

const (
	productPrefix   = "product:"
	maxRequestBytes = 16 << 10
	maxPriceCents   = 1_000_000_000
)

//go:embed web/*
var assets embed.FS

type product struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	PriceCents  int64  `json:"price_cents"`
}
type productInput struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	PriceCents  *int64 `json:"price_cents"`
}
type productPage struct {
	Products  []product `json:"products"`
	NextAfter string    `json:"next_after"`
}
type catalog struct {
	db *emberkv.DB
	// Coordinates check/write operations and before/after compaction statistics.
	// The engine still protects individual reads and writes with its own mutex.
	mutations sync.Mutex
}

func newCatalog(db *emberkv.DB) *catalog { return &catalog{db: db} }

func (c *catalog) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/products", c.list)
	mux.HandleFunc("POST /api/products", c.create)
	mux.HandleFunc("GET /api/products/{id}", c.get)
	mux.HandleFunc("PUT /api/products/{id}", c.update)
	mux.HandleFunc("DELETE /api/products/{id}", c.delete)
	mux.HandleFunc("GET /api/stats", c.stats)
	mux.HandleFunc("POST /api/compact", c.compact)
	web, _ := fs.Sub(assets, "web")
	mux.Handle("GET /", http.FileServerFS(web))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set("Cache-Control", "no-store")
		}
		// Local demo, not an authenticated service. Reject cross-origin browser
		// mutations; no CORS access is enabled. Non-browser API clients are allowed.
		if r.Method != "GET" && r.Method != "HEAD" {
			origin := r.Header.Get("Origin")
			scheme := "http"
			if r.TLS != nil {
				scheme = "https"
			}
			if (origin != "" && origin != scheme+"://"+r.Host) || r.Header.Get("Sec-Fetch-Site") == "cross-site" {
				apiError(w, http.StatusForbidden, "Use the catalog from its own local URL.")
				return
			}
		}
		mux.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
func apiError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}
func storageError(w http.ResponseWriter, err error) {
	log.Printf("catalog storage: %v", err)
	status := http.StatusInternalServerError
	message := "Storage operation failed. Check the server log before retrying."
	if errors.Is(err, emberkv.ErrNeedsRecovery) || errors.Is(err, emberkv.ErrClosed) {
		status = http.StatusServiceUnavailable
		message = "Storage needs recovery. Restart the demo and check the product before retrying; the write outcome may be uncertain."
	}
	apiError(w, status, message)
}
func validID(id string) bool {
	if len(id) != 32 {
		return false
	}
	for _, r := range id {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f') {
			return false
		}
	}
	return true
}
func requestID(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := r.PathValue("id")
	if !validID(id) {
		apiError(w, 400, "Product ID must be 32 lowercase hexadecimal characters.")
		return "", false
	}
	return id, true
}

func readProduct(w http.ResponseWriter, r *http.Request) (product, bool) {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		apiError(w, 415, "Send Content-Type: application/json.")
		return product{}, false
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxRequestBytes))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			apiError(w, 413, "Product request must be at most 16 KiB.")
		} else {
			apiError(w, 400, "Could not read the request body.")
		}
		return product{}, false
	}
	if !utf8.Valid(body) {
		apiError(w, 400, "JSON must contain valid UTF-8 text.")
		return product{}, false
	}
	var input productInput
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&input); err != nil {
		apiError(w, 400, "Use a JSON object with name, description, and integer price_cents; unknown fields are not allowed.")
		return product{}, false
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		apiError(w, 400, "Send exactly one JSON object.")
		return product{}, false
	}
	input.Name = strings.TrimSpace(input.Name)
	input.Description = strings.TrimSpace(input.Description)
	if n := utf8.RuneCountInString(input.Name); n < 1 || n > 120 {
		apiError(w, 400, "Name is required and must contain 1–120 characters.")
		return product{}, false
	}
	if utf8.RuneCountInString(input.Description) > 2000 {
		apiError(w, 400, "Description must contain at most 2,000 characters.")
		return product{}, false
	}
	if input.PriceCents == nil || *input.PriceCents < 0 || *input.PriceCents > maxPriceCents {
		apiError(w, 400, "price_cents is required and must be an integer from 0 to 1000000000.")
		return product{}, false
	}
	return product{Name: input.Name, Description: input.Description, PriceCents: *input.PriceCents}, true
}

func (c *catalog) load(id string) (product, bool, error) {
	data, ok, err := c.db.Get([]byte(productPrefix + id))
	if err != nil || !ok {
		return product{}, ok, err
	}
	var p product
	if err := json.Unmarshal(data, &p); err != nil {
		return product{}, false, fmt.Errorf("decode product %s: %w", id, err)
	}
	if p.ID != id {
		return product{}, false, fmt.Errorf("product %s has inconsistent ID", id)
	}
	return p, true, nil
}
func (c *catalog) save(p product) error {
	data, err := json.Marshal(p)
	if err != nil {
		return err
	}
	return c.db.Set([]byte(productPrefix+p.ID), data)
}
func (c *catalog) create(w http.ResponseWriter, r *http.Request) {
	p, ok := readProduct(w, r)
	if !ok {
		return
	}
	c.mutations.Lock()
	defer c.mutations.Unlock()
	for attempt := 0; attempt < 4; attempt++ {
		var id [16]byte
		if _, err := rand.Read(id[:]); err != nil {
			apiError(w, 500, "Could not generate a product ID.")
			return
		}
		p.ID = hex.EncodeToString(id[:])
		_, exists, err := c.db.Get([]byte(productPrefix + p.ID))
		if err != nil {
			storageError(w, err)
			return
		}
		if exists {
			continue
		}
		if err := c.save(p); err != nil {
			storageError(w, err)
			return
		}
		w.Header().Set("Location", "/api/products/"+p.ID)
		writeJSON(w, 201, p)
		return
	}
	apiError(w, 500, "Could not allocate a unique product ID; retry the request.")
}
func (c *catalog) get(w http.ResponseWriter, r *http.Request) {
	id, ok := requestID(w, r)
	if !ok {
		return
	}
	p, exists, err := c.load(id)
	if err != nil {
		storageError(w, err)
		return
	}
	if !exists {
		apiError(w, 404, "Product not found.")
		return
	}
	writeJSON(w, 200, p)
}
func (c *catalog) update(w http.ResponseWriter, r *http.Request) {
	id, ok := requestID(w, r)
	if !ok {
		return
	}
	p, ok := readProduct(w, r)
	if !ok {
		return
	}
	c.mutations.Lock()
	defer c.mutations.Unlock()
	_, exists, err := c.load(id)
	if err != nil {
		storageError(w, err)
		return
	}
	if !exists {
		apiError(w, 404, "Product not found.")
		return
	}
	p.ID = id
	if err := c.save(p); err != nil {
		storageError(w, err)
		return
	}
	writeJSON(w, 200, p)
}
func (c *catalog) delete(w http.ResponseWriter, r *http.Request) {
	id, ok := requestID(w, r)
	if !ok {
		return
	}
	c.mutations.Lock()
	defer c.mutations.Unlock()
	_, exists, err := c.load(id)
	if err != nil {
		storageError(w, err)
		return
	}
	if !exists {
		apiError(w, 404, "Product not found.")
		return
	}
	if err := c.db.Delete([]byte(productPrefix + id)); err != nil {
		storageError(w, err)
		return
	}
	w.WriteHeader(204)
}
func (c *catalog) list(w http.ResponseWriter, r *http.Request) {
	limit := 20
	if r.URL.Query().Has("limit") {
		n, err := strconv.Atoi(r.URL.Query().Get("limit"))
		if err != nil || n < 1 || n > 100 {
			apiError(w, 400, "limit must be an integer from 1 to 100.")
			return
		}
		limit = n
	}
	cursor := r.URL.Query().Get("after")
	var after []byte
	if cursor != "" {
		if !validID(cursor) {
			apiError(w, 400, "after must be a product ID returned by a previous page.")
			return
		}
		after = []byte(productPrefix + cursor)
	}
	entries, err := c.db.Scan([]byte(productPrefix), after, limit+1)
	if err != nil {
		storageError(w, err)
		return
	}
	page := productPage{Products: make([]product, 0, min(limit, len(entries)))}
	if len(entries) > limit {
		page.NextAfter = string(entries[limit-1].Key[len(productPrefix):])
		entries = entries[:limit]
	}
	for _, entry := range entries {
		var p product
		if err := json.Unmarshal(entry.Value, &p); err != nil || !validID(p.ID) || string(entry.Key) != productPrefix+p.ID {
			storageError(w, fmt.Errorf("invalid stored product %q", entry.Key))
			return
		}
		page.Products = append(page.Products, p)
	}
	writeJSON(w, 200, page)
}
func (c *catalog) stats(w http.ResponseWriter, r *http.Request) {
	stats, err := c.db.Stats()
	if err != nil {
		storageError(w, err)
		return
	}
	writeJSON(w, 200, stats)
}
func (c *catalog) compact(w http.ResponseWriter, r *http.Request) {
	c.mutations.Lock()
	defer c.mutations.Unlock()
	before, err := c.db.Stats()
	if err != nil {
		storageError(w, err)
		return
	}
	if err := c.db.Compact(); err != nil {
		storageError(w, err)
		return
	}
	after, err := c.db.Stats()
	if err != nil {
		storageError(w, err)
		return
	}
	writeJSON(w, 200, struct {
		Before emberkv.Statistics `json:"before"`
		After  emberkv.Statistics `json:"after"`
	}{before, after})
}
