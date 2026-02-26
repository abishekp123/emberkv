# EmberKV

EmberKV is a small persistent key-value engine written in Go, plus a local product-catalog demo. It is an educational project: the storage format, recovery rules, and failure handling are small enough to read and explain. It is not a production database.

The engine is **embedded**: your Go program opens a directory and calls methods directly. It does not run a network server. The optional catalog demo adds a normal HTTP server so a browser can use it:

```text
Browser → Go HTTP handlers → one shared EmberKV handle → local log files
```

There are no external Go dependencies, frontend frameworks, or other database backends. All live keys and values are kept in RAM. One mutex serializes engine operations, and an OS file lock gives one open handle exclusive ownership of a database directory.

## Build and use the CLI

Run these commands from the repository root. The module and CI use Go 1.27.3; Linux and macOS with local filesystems are supported.

```bash
go version
go build -o emberkv ./cmd/emberkv
go build -o emberkv-demo ./cmd/emberkv-demo

db_dir="$(mktemp -d)"
./emberkv -dir "$db_dir" -cmd set -key greeting -value hello
./emberkv -dir "$db_dir" -cmd get -key greeting
./emberkv -dir "$db_dir" -cmd compact
./emberkv -dir "$db_dir" -cmd delete -key greeting
./emberkv -dir "$db_dir" -cmd get -key greeting
```

The two reads print `hello` and `<missing>`. Each invocation closes and reopens the database, so this also exercises persistence. Empty values are allowed; empty keys are not. Keys, values, and their combined payload are each limited to 1 MiB. The CLI accepts text; the library accepts arbitrary bytes.

## Run the catalog

```bash
go build -o emberkv-demo ./cmd/emberkv-demo
./emberkv-demo -addr 127.0.0.1:8080 -dir ./catalog-data
```

Open **http://127.0.0.1:8080/**. Add products, edit their descriptions and prices, page through the list, delete a product, and compact the log. The page shows actual live-key, logical-byte, and log-size statistics. Compaction reports the measured size before and after; a legacy format upgrade can increase a small log's size.

Stop with Ctrl-C, then run the same command and directory to see the saved catalog again. Shutdown stops admitting requests, drains handlers, and then closes the database. A second process cannot open the same directory while the demo owns it.

This is a local demonstration without authentication. The default address is loopback. Changing `-addr` can expose it to other machines; it has no accounts or access control. Cross-origin browser mutations are rejected, but this is not authentication. Fault injection is confined to the recovery script and tests, never the web UI.

### HTTP API

Each product is one JSON value at `product:<id>`. IDs are generated from 128 random bits. There is no separate persistent ID list. Products have `id`, `name`, `description`, and `price_cents`; writes supply only the latter three fields.

| Method | Path | Result |
| --- | --- | --- |
| POST | `/api/products` | Create; `201`, product JSON, and `Location` |
| GET | `/api/products/{id}` | Retrieve; `200`, or `404` if absent |
| PUT | `/api/products/{id}` | Replace fields on an existing product; `200` |
| DELETE | `/api/products/{id}` | Delete an existing product; `204` |
| GET | `/api/products?limit=20&after=ID` | `{products, next_after}` in ID order |
| GET | `/api/stats` | `{live_keys, live_bytes, log_bytes}` |
| POST | `/api/compact` | `{before, after}` statistics |

`limit` defaults to 20 and must be 1–100. Use the returned `next_after` as the next page's `after`; an empty value means there is no next page. IDs sort lexicographically, not by creation time. Pages across concurrent edits are not a transactionally consistent snapshot.

Names are required, trimmed, and limited to 120 Unicode code points. Descriptions are optional, trimmed, and limited to 2,000 code points. `price_cents` is required and must be an integer from 0 through 1,000,000,000. The UI displays cents as dollar amounts. Requests must be a single UTF-8 JSON object, at most 16 KiB, with `Content-Type: application/json`; unknown fields and malformed JSON are rejected.

```bash
curl -i http://127.0.0.1:8080/api/products \
  -H 'Content-Type: application/json' \
  -d '{"name":"Everyday notebook","description":"Plain paper, sturdy cover","price_cents":2400}'
curl 'http://127.0.0.1:8080/api/products?limit=10'
curl http://127.0.0.1:8080/api/stats
curl -X POST http://127.0.0.1:8080/api/compact
```

Validation failures use `400`, oversized requests `413`, and incorrect content type `415`. Storage failures produce an error message; an unusable handle returns `503` and requires restarting the demo. Check the saved product after restart before retrying an uncertain mutation.

## Use the Go library

```go
package main

import (
    "fmt"
    "log"

    "github.com/abishekp123/emberkv"
)

func main() {
    db, err := emberkv.Open("./example-data")
    if err != nil { log.Fatal(err) }
    defer func() { if err := db.Close(); err != nil { log.Print(err) } }()

    if err := db.Set([]byte("product:demo"), []byte("notebook")); err != nil {
        log.Print(err)
        return
    }
    value, found, err := db.Get([]byte("product:demo"))
    if err != nil { log.Print(err); return }
    fmt.Println(string(value), found)

    entries, err := db.Scan([]byte("product:"), nil, 20)
    if err != nil { log.Print(err); return }
    fmt.Println("page entries:", len(entries))
    stats, err := db.Stats()
    if err != nil { log.Print(err); return }
    fmt.Printf("keys=%d live=%d log=%d\n", stats.LiveKeys, stats.LiveBytes, stats.LogBytes)
}
```

`Stats` computes live bytes by walking the map and obtains log size from the active file, all under the mutex. Logical bytes include keys and values, not Go allocation overhead. `Scan(prefix, after, limit)` requires a limit of 1–1,000. It returns copies, strictly after the cursor in bytewise order. Empty prefix matches everything. A nonempty cursor must match the prefix but need not still exist. Use the last returned key to continue; an empty page marks the end.

Scanning visits all N live keys and sorts M matches: O(N + M log M) time and O(M) temporary key references, plus returned copies. The result limit bounds the returned data, not total sorting work. This keeps the map design simple and is intended for small datasets.

## Storage guarantees and compatibility

Successful Set/Delete means the complete record was appended and the file sync succeeded, under the local filesystem assumptions in [DESIGN.md](DESIGN.md). The map changes only after that success. Creation, recovery repair, and compaction also sync the relevant directory entries.

After an uncertain write, short write, failed sync, or compaction transition, normal operations return an error matching `emberkv.ErrNeedsRecovery`. Use `errors.Is` to check it. Close and reopen; a failed mutation may still be present after replay. An I/O error does **not** promise rollback. Close attempts all cleanup and is idempotent.

Recovery truncates and syncs a consistent incomplete final record before allowing new writes. Visibly malformed headers, invalid lengths, unknown versions, and checksum mismatches return `ErrInvalidRecord` with the record offset. A corrupt log is not silently presented as a healthy partial database or overwritten with a potentially stale backup.

New records use version 2: a CRC32 IEEE header checksum and a CRC32 IEEE checksum covering record metadata and payload. Version 1 records remain readable with their original payload-only protection. New writes use v2; compaction rewrites live records as v2. **Do not reopen a log with an older EmberKV binary after v2 writes.** Old metadata damage cannot be detected retroactively. There is no automatic salvage tool for arbitrary corruption; preserve the log and restore trusted data separately.

## Verify and demonstrate recovery

```bash
test -z "$(gofmt -l .)"
go vet ./...
go test ./...
go test -race ./...
go test -run '^$' -fuzz '^FuzzParseHeader$' -fuzztime=10s -parallel=2
go test -run '^$' -fuzz '^FuzzRecordRoundTrip$' -fuzztime=10s -parallel=2
go test -run '^$' -fuzz '^FuzzRecovery$' -fuzztime=10s -parallel=2
go test -run TestLiveHTTPRestart -v ./cmd/emberkv-demo
./scripts/recovery-demo.sh
```

The script creates and cleans up its own disposable directory. It appends a valid incomplete header, recovers, writes new data, and checks both old and new values after additional reopen and compaction. It exits nonzero if any check fails. It accepts no directory argument and cannot be pointed at an existing database.

Tests include every truncation boundary, header/payload corruption, filesystem failure injection, startup file combinations, lock behavior across processes, copy isolation, concurrent access, randomized operations with reopen/compaction, operational APIs, and HTTP behavior. Live HTTP tests check CRUD, compaction, and restart persistence over real localhost connections. CI runs formatting, vet, tests, race checks, bounded fuzzing, and benchmarks on Linux/macOS; no timing threshold is a correctness gate.

### Benchmarks

```bash
go test -run '^$' -bench . -benchtime=100ms -benchmem ./...
```

Fixtures and cleanup are outside measured regions. Set measures durable overwrites over 1,000 precomputed keys with one sync per write, at 32/256/4,096-byte values. Get reads the in-memory map and copies the result. Reopen measures Open/index rebuilding at 100 and 10,000 keys. Compaction separates restored stale logs from repeated compaction of an already compacted log. OS caches are not cleared; these are not cold-disk measurements.

One short local run on Apple M3, macOS 27.2 arm64, Go 1.27.3 using the command above measured:

| Workload | Time/op | Bytes/op | Allocs/op |
| --- | ---: | ---: | ---: |
| Set, 256-byte value | 2.529 ms | 592 | 3 |
| Get, 1,000 keys, 256-byte value | 69.86 ns | 256 | 1 |
| Reopen, 10,000 keys, 256-byte value | 22.84 ms | 7,410,355 | 40,102 |
| Compact stale log, 1,000 original keys, 256-byte values | 14.98 ms | 255,384 | 785 |
| Compact already compacted log, same live contents | 16.52 ms | 255,576 | 785 |

The stale fixture writes each key twice and deletes every fourth key, leaving 750 live keys. Short runs vary with the filesystem and other activity; the ordering of the two compaction times is not evidence that stale logs are faster.

## Remaining tradeoffs

- All live data must fit in RAM; startup replays the entire active log.
- A single mutex means writes, reads, scans, and compaction block each other.
- Per-write sync favors a simple durability contract over throughput.
- The demo uses a mutation mutex for check/write sequences; edits are last-writer-wins, without version checks.
- No transactions, replication, authentication, Windows support, or network-filesystem guarantees.
- File and directory sync assumptions are not proof against every hardware or power-loss failure.

See [DESIGN.md](DESIGN.md) for the format and ordering argument, and [WALKTHROUGH.md](WALKTHROUGH.md) for a short interview explanation. Original staged commits through `94c8b65` have reconstructed February 2026 timestamps; later commits retain their actual dates. Existing history has not been rewritten.
