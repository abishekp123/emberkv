# A five-minute EmberKV Studio walkthrough

[Watch the short, captioned Studio recording](https://github.com/abishekp123/emberkv/releases/download/v0.1.0/emberkv-studio-walkthrough.mp4). It uses a local Studio instance and disposable data. The recovery scene shows the isolated incomplete-tail fixture. The separate process-kill test is covered below.

Run `make dev`, keep the terminal running, and open the printed localhost URL. Use a fresh directory for a disposable demonstration:

```bash
make dev ADDR=127.0.0.1:8081 DB_DIR="$(mktemp -d)"
```

The directory created here is not removed automatically. The recovery fixture below manages its own separate temporary directory.

## 1. Show the storage model

Open **Key Explorer**, create `user:1001`, choose JSON, and enter `{"name":"Alex","age":21}`. Read it back. Select hex or base64: these are representations of the same stored bytes, not different database types. Switch back to JSON; the value remains unchanged until explicitly saved.

Create another record with a hex key `ff00` and a hex value `00ff80`. Invalid UTF-8 stays intact. Refresh, open the binary key, and inspect the byte counts. A duplicate create is rejected; choosing **Edit** on an existing record explains that saving replaces the stored value. Copy buttons copy the displayed encoding.

Use **Overview → Explore with sample data** to add game, settings, commerce, or task records. Explain the confirmation and `sample:` namespace. Loading the same dataset again fails rather than overwriting keys. Samples are ordinary KV records, not separate databases.

## 2. Connect logical state to physical history

In **Developer Console**, run:

```text
SET score 10
SET score 20
GET score
DELETE score
SET score 30
```

Confirm the delete. Open **Storage Inspector** and refresh. Both earlier values and the tombstone are superseded; the final set is current. A delete at the end of a key's history appears as a latest tombstone. Offsets and lengths come from validated disk records, not a simulated timeline.

Compact with explicit confirmation. Explain the measured before/after bytes and live-data verification. Refresh the log: only current values remain. The operation holds a lock and creates/syncs a new log before installing it. A header upgrade can increase the file size for some legacy databases; compaction is not guaranteed to save space on every call.

## 3. Demonstrate three different recovery cases

- **Normal restart:** stop Studio with Ctrl-C and restart with the same directory. The map is rebuilt from disk.
- **Incomplete-tail fixture:** Architecture → Run recovery fixture. Read the five actual steps and measured repaired length. It creates its own temporary database and never modifies the active one. It closes normally before adding a deliberately incomplete header.
- **Actual process crash:** run `go test -run TestAcknowledgedWriteSurvivesProcessKill -v .`. The test waits for a child to acknowledge synced records, kills that child without Close, reopens, checks binary data and tombstones, writes again, compacts, and reopens.

Neither a process kill nor an injected fixture proves power-loss safety. Discuss file sync, directory sync, and filesystem assumptions explicitly.

## 4. Explain the engineering decisions

Walk through `writeRecord` in `db.go`: lock/check state → validate/encode → append/check length → sync → update map. Explain why updating the map before sync would acknowledge uncertain state. Failed writes can survive a restart, so the handle is poisoned rather than pretending a rollback occurred.

`readLogRecord` in `log_reader.go` is shared by recovery and inspection. Lengths and their sum are validated before allocation; the v2 header checksum helps distinguish an incomplete payload from damaged metadata. Unknown versions and checksum failures include the record offset and preserve the log.

`Scan` in `inspect.go` keeps the smallest requested page in a bounded heap. It still visits every map key. This makes memory proportional to page size without maintaining another index on every write. Use the measured before/after results in `docs/BENCHMARKS.md`, including the small increase in allocation count.

The HTTP layer owns one shared database and coordinates compound mutations. The console is a fixed grammar calling the same service methods; no shell is involved. All live values reside in memory, writes sync individually, and one mutex serializes operations. These are deliberate simplifications, not hidden distributed-database features.

## 5. Show evidence, then limits

```bash
make test
make test-race
make vet
make build-go
make frontend-install  # Node 22.12+, once
make test-ui
make test-e2e          # install Chromium first; see frontend/README.md
make recovery-demo
make bench
```

Describe measured read performance as an in-memory lookup plus copy. Describe mutation performance as a durable append with sync. Do not compare those as equivalent workloads. Point out no transactions, replication, authentication, or automatic background compaction. The database must fit in memory, and long compaction/inspection operations block other engine operations.

## Manual browser acceptance checklist

This list is a reproducible procedure, not a claim that every step was automated:

1. Empty database: meaningful empty state and zero real statistics.
2. Create text/JSON/hex/base64 data; exact lookup; update; cancel/confirm delete.
3. Confirm JSON formatting preserves `9007199254740993` and does not alter stored bytes without Save.
4. Create more than 20 keys; page forward/back; filter prefix; refresh after deletion.
5. Load samples twice; observe collision without overwrite.
6. Run the console sequence, use ↑/↓ and Ctrl+L, and inspect results in Explorer after refresh.
7. Inspect actual log history; cancel/confirm compaction; verify before/after and read values again.
8. Run recovery fixture; active DB statistics remain unchanged.
9. Check keyboard focus, dialog cancel/Escape, narrow viewport stacking, and long/binary keys.
10. Stop the server; refresh to see a connection error. Restart with the same directory and verify persistence.
