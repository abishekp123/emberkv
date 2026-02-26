# emberkv

A small persistent key-value database in Go that demonstrates append-only logging, in-memory indexing, crash recovery, and safe compaction.

This project is intentionally compact and auditable so it can be explained in a software engineering interview.

## Quick start

```bash
go build -o emberkv ./cmd/emberkv
./emberkv -dir /tmp/emberkv-demo -cmd set -key first -value hello
./emberkv -dir /tmp/emberkv-demo -cmd get -key first
./emberkv -dir /tmp/emberkv-demo -cmd delete -key first
```

## Basic usage

```go
package main

import (
    "fmt"

    "github.com/abishekp123/emberkv"
)

func main() {
    db, err := emberkv.Open("/tmp/emberkv")
    if err != nil {
        panic(err)
    }
    defer db.Close()

    if err := db.Set([]byte("user:1"), []byte("alice")); err != nil {
        panic(err)
    }
    value, ok, err := db.Get([]byte("user:1"))
    if err != nil {
        panic(err)
    }
    fmt.Println(ok, string(value))
}
```

## Architecture

The database has four small moving parts:

1. append-only log: `emberkv.log` stores complete binary records in order
2. in-memory hash map: the live state is rebuilt from the log on open
3. file lock: a single local writer is allowed to hold the lock file
4. compaction: a fresh log is written from the live index and installed with a synced backup/replacement protocol

Each mutation is a versioned record with magic bytes, operation, key/value lengths, header and record checksums, and payload. Recovery truncates and syncs an incomplete final record before accepting writes. Complete invalid records cause Open to return `ErrInvalidRecord` without modifying the log. See [DESIGN.md](DESIGN.md) for the format and durability contract.

## Crash-recovery demo

```bash
chmod +x ./scripts/recovery-demo.sh
./scripts/recovery-demo.sh
```

## Benchmarks

Run reproducible local checks with:

```bash
go test -run '^$' -bench . -benchtime=100ms -benchmem ./...
```

Set measures durable writes with a sync per mutation. Get uses precomputed keys and includes copying the result. Reopen measures Open/index rebuild on an existing 500-record database; fixture creation and Close are outside the timer. Compact restores the same 2,000-set/200-delete log before each timed compaction. The OS page cache is not cleared, so these are not cold-disk benchmarks.

Earlier published reopen figures included writing the fixture and leaked reopened handles; those numbers have been removed. Measure on your target filesystem before comparing performance.

## Verification guarantees

The test suite checks the following behaviors:

- `Set`, `Get`, `Delete`, and `Compact` behave correctly for the expected path
- missing keys and empty values are distinguished properly
- invalid or oversized keys and values are rejected before allocation
- reopen and index rebuild preserve the last valid state
- valid incomplete tails are truncated and synced; malformed short headers are rejected
- complete header corruption and checksum failures reject Open without modifying the log
- writes after incomplete-tail recovery survive another reopen
- failed appends and uncertain compaction failures block operations until close/reopen
- legacy and mixed-version logs remain readable; compaction upgrades live records
- concurrent callers, process locking, and returned-value isolation behave correctly
- CLI operations and argument/error paths are exercised
- compaction removes stale entries without reintroducing deleted keys
- the store rejects operations after `Close`

Fault injection tests do not simulate every power-loss or hardware failure. The remaining design assumptions are explicit: there is still a single-process writer model, no replication, and no guarantee beyond local single-host durability on a normal filesystem.

## Public API

```go
import "github.com/abishekp123/emberkv"

db, err := emberkv.Open("/tmp/emberkv")
if err != nil { panic(err) }
defer db.Close()

if err := db.Set([]byte("user:1"), []byte("alice")); err != nil { panic(err) }
value, ok, err := db.Get([]byte("user:1"))
if err != nil { panic(err) }
if ok {
    fmt.Println(string(value))
}
```

## Format upgrade and storage errors

New writes use version 2, which protects header metadata as well as payloads. Existing version 1 logs remain readable; Compact upgrades live records. Do not use an older emberkv binary after writing version 2 records. Legacy records retain their original payload-only checksum protection until rewritten.

After a partial write, failed sync, or uncertain compaction error, operations return an error matching `ErrNeedsRecovery` (check with `errors.Is(err, emberkv.ErrNeedsRecovery)`). Close and reopen before continuing. A failed mutation may still appear after recovery, so reconcile its outcome before retrying. Complete corruption returns `ErrInvalidRecord`; preserve the log and restore from a trusted backup rather than appending past it.

## Limitations

- single-process writer model
- local-filesystem durability only
- no replication or transactions
- no multi-key atomic operations
- complete corruption is reported rather than automatically salvaged
- failed writes can have an uncertain outcome; close/reopen and reconcile before retrying
- compaction is intentionally conservative and does not try to recover from concurrent file mutation

## Interview questions

1. Why is the design append-only instead of in-place updates?
   - The append-only log keeps crash recovery simple: the last valid state is reconstructed by replaying valid records from the beginning, and recovery only needs to remove an incomplete trailing record; complete corruption is reported.

2. How do you prevent stale values from reappearing after compaction?
   - Compaction rebuilds a fresh log from the current in-memory index and never replays tombstoned or deleted entries. The active log is replaced via a synced backup-first rename sequence. An error after the swap begins blocks further operations until close/reopen.

3. What happens when the process crashes mid-write?
   - Recovery truncates and syncs the incomplete final record before allowing new writes. Complete corrupt records instead cause Open to fail.

4. Why not just keep the log as the source of truth and skip the hash index?
   - The in-memory map makes lookups cheap and keeps reads O(1) for common key access, while still allowing recovery by rebuilding the map from the log on open.

5. What is the main tradeoff of the current implementation?
   - It is simple and auditable, but it is intentionally not a distributed or highly concurrent database. It assumes a single local writer and ordinary filesystem semantics.

## Release review checklist

- Go toolchain: 1.27.3 confirmed locally
- storage semantics: tests cover set/get/delete, reopen, corruption, compaction, and random map comparison
- recovery demo: run from `./scripts/recovery-demo.sh`
- CI: Linux/macOS jobs on `main` and `master` check formatting, vet, tests, race detection, fuzzing, and benchmark execution
- remote: `origin` is configured; publication and remote CI status must be checked separately

The original staged commits through `94c8b65` used reconstructed February 2026 timestamps. Later commits keep their actual creation dates; existing history has not been rewritten.
