# EmberKV · Studio

**An embedded, persistent key-value storage engine in Go, with a local developer workbench.** EmberKV owns its storage: an append-only, checksummed log and an in-memory index. Studio makes that engine inspectable through a React and TypeScript workbench served by the Go application. No other database sits underneath it.

Store arbitrary key and value bytes—not just products or JSON. Read the complete format, recovery policy, and failure model in [DESIGN.md](DESIGN.md). This is an educational engineering project, not a claim of production readiness.

## Start locally

Requirements: Go **1.27.3**, macOS or Linux, and a local filesystem. No external services, npm install, or frontend build are needed.

```bash
git clone https://github.com/abishekp123/emberkv.git
cd emberkv
go version
make dev
```

Open **http://127.0.0.1:8080/**. Keep the terminal running. The server prints its actual listening URL and database directory. Ctrl-C drains active requests and closes the database; rerun with the same directory to restore your data.

```bash
# Different port or database directory:
make dev ADDR=127.0.0.1:8081 DB_DIR=./studio-data

# Standalone executables using the checked-in frontend assets:
make build-go
./emberkv-studio -addr 127.0.0.1:8080 -dir ./studio-data
```

Defaults are `127.0.0.1:8080` and `./studio-data`. Local database directories and binaries are ignored by Git. A port conflict prints a listen error; choose another port or stop the process using that port. `ERR_CONNECTION_REFUSED` means the server is not reachable at the URL—building the binary alone does not start it.

Only one process may open a database directory. Stop Studio before using the CLI on that same directory. Old `catalog-data` directories remain readable with `-dir ./catalog-data`; old product keys become ordinary records. The obsolete catalog server and product-specific API have been removed.

## The workbench

| Section | Real functionality |
| --- | --- |
| **Overview** | Live key count, logical bytes, physical log bytes, storage contract, optional samples |
| **Key Explorer** | Create, inspect, replace, delete, exact lookup, prefix filter, cursor pagination, size inspection, copy, and refresh |
| **Storage Inspector** | Validated physical records, offsets, v1/v2 formats, current/superseded records, latest tombstones, compaction and verification |
| **Developer Console** | Safe `SET`, `GET`, `DELETE`, `SCAN`, `STATS`, `COMPACT`, `HELP`, `CLEAR`; history navigation |
| **Architecture** | Record layout, ordering decisions, limitations, isolated recovery fixture |

The dark workbench uses official shadcn/ui components, a collapsible sidebar, resizable Explorer panels, self-hosted Geist typography, and keyboard-accessible controls. Existing records open read-only; choose **Edit** before replacing their value. Unsaved drafts and console history survive section navigation. Text, JSON, hexadecimal, and base64 are representations of the same bytes. Switching representations preserves bytes or reports an error. JSON formatting is explicit, preserves numeric tokens, and never happens automatically on save. Invalid UTF-8 remains accessible through hex/base64.

Samples cover game saves, application settings, e-commerce, and tasks. Loading requires confirmation and adds three records under `sample:<dataset>:` to the active database. All keys are checked before writing; collisions add nothing. An I/O failure can leave a partially loaded dataset because the engine has no multi-key transactions.

No UI metrics are simulated. Storage inspection reads the actual log; key/value previews are bounded and labeled. The recovery sandbox is explicitly a controlled fixture, not a crash or power-loss simulation. The browser suite exercises the real Go server with a temporary database, including keyboard interaction, clipboard access, responsive layouts, and automated accessibility checks; see [verification notes](docs/VERIFICATION.md).

![EmberKV Studio Key Explorer](docs/screenshots/key-explorer.png)

Actual Chromium captures using disposable test data: [Overview](docs/screenshots/overview.png), [Storage Inspector](docs/screenshots/storage-inspector.png), [Console](docs/screenshots/console.png), [Architecture](docs/screenshots/architecture.png), and [1280px laptop layout](docs/screenshots/laptop.png).

## Architecture

```mermaid
flowchart LR
    Browser[Studio: React + TypeScript / shadcn] --> HTTP[Go HTTP API + command grammar]
    HTTP --> DB[One shared DB handle]
    CLI[Text CLI / Go application] --> DB
    DB --> Mutex[Engine mutex]
    Mutex --> Append[Append checksummed record]
    Append --> Sync[File sync]
    Sync --> Map[Update in-memory map]
    Log[(Local append-only log)] --> Replay[Validate and replay on Open]
    Append --> Log
    Replay --> Map
```

The CLI and Studio are alternative owners, not simultaneous processes opening one directory. Studio's Explorer and Console share the same handle. Refresh to observe changes across sections or browser sessions.

Key decisions:

- **Sync before acknowledgment.** The map changes only after the complete append and required sync succeed.
- **Conservative failure state.** An uncertain write, short write, sync failure, or compaction transition disables normal operations until close and reopen. A failed write may still replay; errors do not promise rollback.
- **Explicit recovery.** A consistent incomplete final record is truncated and the repair synced. Arbitrary corruption fails with its record offset; the engine never presents a silently shortened database as healthy.
- **Bounded prefix selection.** Scans walk the map and keep a bounded max-heap, avoiding a second index and write-maintenance overhead. [Measured comparison](docs/BENCHMARKS.md): a 20-key page over 10,000 keys improved from about 947 µs to 113 µs in this environment.
- **Simple concurrency.** One engine mutex; one application mutation mutex for existence checks, samples, and consistent compaction measurements. Reads return copies. Updates are last-writer-wins, with no edit-version protection.

## Go library

```go
db, err := emberkv.Open("./data")
if err != nil { return err }
defer db.Close() // applications should handle Close errors too

if err := db.Set([]byte("user:1001"), []byte(`{"name":"Alex","age":21}`)); err != nil {
    return err
}
value, found, err := db.Get([]byte("user:1001"))
entries, err := db.Scan([]byte("user:"), nil, 20)
stats, err := db.Stats()
```

Import `github.com/abishekp123/emberkv`. Keys must be nonempty; empty values are valid. Keys, values, and their combined payload are limited to **1 MiB**. `Scan(prefix, after, limit)` returns copies in bytewise order, strictly after the cursor; limit is 1–1,000. A nonempty cursor must match the prefix but need not still exist. Pages across mutations are not a snapshot.

`Stats()` counts live payload bytes, excluding Go heap overhead and record headers. `InspectLog(offset, limit)` returns real validated records with 64-byte key and 128-byte value previews; it scans at most 64 MiB and allows 1–100 records per page. Inspecting and scanning hold the mutex and can delay other operations.

## CLI and console

The CLI accepts text arguments and opens/closes the database on every invocation:

```bash
make build-go
./emberkv -dir /tmp/emberkv-example -cmd set -key greeting -value hello
./emberkv -dir /tmp/emberkv-example -cmd get -key greeting
./emberkv -dir /tmp/emberkv-example -cmd delete -key greeting
./emberkv -dir /tmp/emberkv-example -cmd compact
```

The browser console uses its own bounded grammar, never a shell or evaluator:

```text
SET user:1001 "{\"name\":\"Alex\",\"age\":21}" json
SET settings:theme dark
SET binary ff0080 hex
SET /wA= AAEC base64 base64
GET /wA= base64
SCAN user: 20
STATS
DELETE binary
COMPACT
HELP
CLEAR
```

`SET key value [value-encoding] [key-encoding]` is an explicit upsert. `GET`/`DELETE` accept an optional key encoding. `SCAN [prefix] [limit] [after-base64] [prefix-encoding]` uses an exclusive base64 cursor. Encodings default to `text`; use `json`, `hex`, or standard padded `base64` as needed. Use double-quoted JSON strings for spaces and escapes; `SET empty ""` stores an empty value. Single quotes, shell syntax, and executable code are not supported. `DELETE` and `COMPACT` ask for confirmation. `CLEAR` clears output only. History is page-local, capped at 100 commands and 256 Ki characters, with ↑/↓ navigation and Ctrl+L to clear output. Large command/output displays are explicitly truncated; use Explorer for full values.

## HTTP API

All responses use `{"data": ...}` or `{"error":{"code":"...","message":"..."}}`. POST requests require a single UTF-8 JSON object and `Content-Type: application/json`, at most 3 MiB. Unknown fields, malformed Unicode escapes, invalid encodings, and oversize decoded entries are rejected. Text requiring large JSON escapes can use base64 instead.

A byte field is `{"encoding":"text|json|hex|base64","data":"..."}`. Returned keys and values always use base64; lengths count decoded bytes. Binary keys go in request bodies rather than URL paths.

| Method | Path | Request / response |
| --- | --- | --- |
| GET | `/api/stats` | Live keys, logical payload bytes, active log bytes |
| POST | `/api/read` | `key`; full record or 404 |
| POST | `/api/write` | `key`, `value`, `mode`: `create`, `replace`, or `upsert`; 201 new / 200 replaced |
| POST | `/api/delete` | `key`, `confirm:true`; 404 if absent |
| POST | `/api/scan` | Optional `prefix`, `after`, `limit`; records and `next_after` |
| POST | `/api/log` | `offset`, `limit`; records and `next_offset` (-1 at end) |
| POST | `/api/compact` | `confirm:true`; before/after stats, reclaimed bytes, duration, verification digest |
| POST | `/api/console` | `command`, optional `confirm`; same operations and database |
| POST | `/api/samples` | `dataset`: `game`, `settings`, `commerce`, `tasks`; `confirm:true` |
| POST | `/api/recovery` | `{}`; isolated controlled fixture results |

Scan pages default to 20, maximum 20. A 2 MiB raw-key budget may shorten a page; list values are previews of at most 128 bytes, with original lengths and a `preview` flag. Use `/api/read` for full values. Follow `next_after` until empty. Cursors are not snapshots; refresh physical log offsets after compaction.

```bash
curl http://127.0.0.1:8080/api/stats
curl http://127.0.0.1:8080/api/write -H 'Content-Type: application/json' \
  -d '{"key":{"encoding":"text","data":"settings:theme"},"value":{"encoding":"json","data":"\"dark\""},"mode":"create"}'
curl http://127.0.0.1:8080/api/read -H 'Content-Type: application/json' \
  -d '{"key":{"encoding":"text","data":"settings:theme"}}'
curl http://127.0.0.1:8080/api/scan -H 'Content-Type: application/json' \
  -d '{"prefix":{"encoding":"text","data":"settings:"},"limit":20}'
curl http://127.0.0.1:8080/api/compact -H 'Content-Type: application/json' \
  -d '{"confirm":true}'
```

Errors: 400 invalid input, 403 host/origin rejection, 404 missing key/route, 405 wrong method, 409 collision/confirmation/busy, 413 request or inspection limit, 415 content type, 500 storage error, 503 unusable handle. After an uncertain operation, restart and inspect state before retrying.

Studio binds to loopback by default, rejects non-loopback hostnames and cross-origin browser requests, and embeds only its static assets. It has no arbitrary filesystem or shell endpoint. These protections are **not authentication**; do not expose this administration interface publicly.

## Recovery and compaction

Normal restart replays the validated log. An incomplete final header or payload is repaired before accepting writes. A checksum failure, impossible length, unsupported version, or other malformed record fails explicitly with its offset. Failed Open releases resources and locks.

New records use v2: CRC32 IEEE over metadata/payload plus a separate header CRC checked before allocating the payload. V1 remains readable with its original payload-only protection. Compaction upgrades live records to v2. **Do not use v1-only binaries after v2 writes.**

Compaction writes/syncs a new log of sorted live entries, persists a backup rename, installs/syncs the new active name, reopens it, and removes the backup. Interrupted startup chooses the active file when present, otherwise restores the backup; it never promotes a temporary file or silently falls back from a corrupt active log. Studio excludes concurrent mutations from its before/after measurement and checks every live value with reads and a length-framed SHA-256 digest. That verification checks current accessibility, not a fresh disk replay; reopening is covered by tests. Legacy header upgrades can make a small log larger, producing negative reclaimed bytes.

Three different demonstrations are kept distinct:

1. **Normal restart:** stop/start Studio with the same directory.
2. **Controlled truncated-tail fixture:** Architecture → Run recovery fixture, or `make recovery-demo`; only a temporary database is modified.
3. **Actual process crash:** `go test -run TestAcknowledgedWriteSurvivesProcessKill -v .` kills a subprocess after an acknowledged write, reopens, verifies binary values/deletes/updates, writes again, compacts, and reopens.

None establishes universal power-loss durability. The contract assumes a local filesystem and hardware that honor file/directory sync and individual atomic renames.

## Test and benchmark

```bash
make test
make test-race
make vet
make build-go
make recovery-demo
make bench

# Frontend development and integration checks (Node 22.12+):
make frontend-install
make test-ui
make build
cd frontend && npx playwright install chromium && cd ..
make test-e2e
```

The suite covers corruption, every truncation boundary, injected write/sync/rename/cleanup failures, locks, binary data, copy isolation, concurrency, pagination, HTTP validation and live connections, compaction, process crashes, shutdown, and reopening. Four fuzz targets exercise headers, records, recovery, and command parsing. CI targets the actual default branch `master` (also accepts `main`) on Linux and macOS. Local checks passed; a new hosted CI run is not claimed before these commits are pushed.

[Benchmark methodology and measured results](docs/BENCHMARKS.md) include sequential writes, updates, random reads, deletes, prefix scans, mixed workloads, recovery, and compaction. A short Apple M3 run measured 2.51 ms per durable 256-byte update, 68.3 ns per random in-memory read, 14.0 ms to reopen 10,000 256-byte values, and 13.0 ms to compact the stale fixture. These are local measurements, not production throughput promises.

## Frontend development

Normal `make dev` uses checked-in assets and needs only Go. To edit the interface:

```bash
make frontend-install  # npm ci from the lockfile; Node 22.12+
make dev               # API server, leave running
# In another terminal:
make dev-ui            # Vite at http://127.0.0.1:5173; proxies /api to :8080
```

`make build` type-checks and compiles the frontend into `cmd/emberkv-studio/web`, then builds both Go binaries. Commit source and generated assets together. `make build-go` uses existing assets without Node. There is no Node server in production, external font request, frontend router, or global state dependency. [Frontend architecture and component workflow](frontend/README.md) explain the build, shadcn provenance, and security tradeoffs.

## Limits worth understanding

All live data must fit in RAM. Startup replays the whole log. One mutex serializes reads, writes, inspection, and compaction. Prefix scans are O(N log L) in the worst case for page limit L; they do not seek through an ordered persistent index. Per-write sync limits throughput. Studio's full compaction verification uses repeated scans and can be expensive for large databases. There are no transactions, replication, SQL, encryption, authentication, Windows support, or network-filesystem guarantees. An unresponsive filesystem can delay shutdown even after HTTP connections close.

See [DESIGN.md](DESIGN.md), [the demonstration walkthrough](WALKTHROUGH.md), and [verification notes](docs/VERIFICATION.md). New implementation commits use their actual author and committer timestamps; existing history is preserved.
