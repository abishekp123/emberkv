# EmberKV design

The engine stores an append-only log and an in-memory map. One small Go package owns persistence; the optional HTTP catalog is an application of that package. There are no background workers, external database dependencies, or custom network protocols.

## Ownership and concurrency

Open takes an exclusive nonblocking `flock` on `emberkv.lock`. One handle owns a directory until Close, including while the log is replaced by compaction. Callers may share that handle across goroutines. A single mutex serializes public operations, index updates, file writes, statistics, scans, compaction, and Close.

Set copies the input into the index after the durable write succeeds. Get and Scan return copies. Callers must not mutate input slices during a call. All live keys and values reside in RAM; neither read path loads values from disk.

## Record format

Integers are unsigned little-endian. Version 2 uses a 24-byte header:

| Offset | Size | Field |
| --- | --- | --- |
| 0 | 4 | Magic: ASCII `EMBK` |
| 4 | 1 | Version: `2` |
| 5 | 1 | Operation: `1` set, `2` delete |
| 6 | 2 | Reserved: zero |
| 8 | 4 | Key length |
| 12 | 4 | Value length |
| 16 | 4 | Record checksum: CRC32 IEEE over header bytes 0–15, then payload |
| 20 | 4 | Header checksum: CRC32 IEEE over bytes 0–19 |
| 24 | variable | Raw key followed by value |

Both checksums use Go's `hash/crc32` IEEE table (reflected polynomial `0xedb88320`), not CRC32C/Castagnoli. Metadata and payload are protected. The separate header checksum prevents a damaged length from being accepted as an incomplete payload. CRC detects accidental corruption and is not cryptographic authentication.

Empty keys, unknown operations/versions, nonzero reserved bytes, and deletes with values are rejected. Keys and values each have a 1 MiB maximum, and their sum must not exceed 1 MiB. Lengths and their sum are validated before payload allocation; the sum is checked in a wider integer type.

### Compatibility

Version 1 uses a 20-byte header with a payload-only CRC32 IEEE at offset 16. The reader supports both formats, even in one log. New appends use v2 and compaction rewrites all live entries as v2. V1 metadata retains its original protection limitations; the reader cannot retrospectively detect all old metadata corruption.

An older binary must not open a database after v2 writes: its original recovery logic can stop at a newer record and silently ignore later data. No history rewrite or implicit external migration is performed. An unsupported version is an error, including when its version byte is visible in an incomplete header.

## Write acknowledgment and handle state

A mutation follows this order under the mutex:

1. Reject a closed or failed handle and validate the input.
2. Encode one complete record.
3. Append it and check both the byte count and error.
4. Sync the log.
5. Update the in-memory map and return success.

The map never advances before step 4 succeeds. Any uncertain append, short write, or sync failure marks the handle failed. Reads, writes, scans, statistics, and compaction then return an error matching `ErrNeedsRecovery`. The error also wraps the underlying cause. Only Close followed by Open can resume operations.

A failed operation may have written a complete record that will replay on reopen. It is not a rollback promise. Applications must reconcile the result before retrying, particularly for create operations. State errors take precedence over argument errors. Nil, zero-value, and closed handles report `ErrClosed`. Close is idempotent and attempts log close, lock release, and lock-file close even when an earlier cleanup reports an error.

## Creation and recovery

Each newly created directory entry is synced in its parent. Open syncs the active log and database directory, including after restoring a backup name. This persists the file's name as well as its contents before accepting mutations.

Recovery replays validated records and tracks the byte offset immediately after the last valid record:

- EOF at a record boundary is clean.
- An incomplete final header is recoverable only if the bytes present could belong to a supported record. Visible bad magic, invalid metadata, or an unsupported version is corruption, even if later bytes are missing.
- A validated header followed by an incomplete payload is a recoverable tail.
- Recovery truncates a recoverable tail to the valid offset and syncs the repair before Open returns.
- Invalid complete headers, checksums, or payload structure return `ErrInvalidRecord` with the record offset. Recovery never skips bad bytes to find later records.

A failed Open closes its file handles and releases its lock. Corrupt logs are preserved rather than exposed as a healthy partial database. There is no arbitrary-corruption salvage API; investigate a copy or restore trusted data separately.

## Compaction and interrupted startup

Compaction keeps the mutex for the complete operation. It writes sorted live entries to `emberkv.log.tmp`, syncs and closes that file, then:

1. Removes an old backup, if present, and renames the active log to `.bak`.
2. Syncs the directory to persist the backup name.
3. Renames the synced temporary file to the active name and syncs the directory.
4. Closes the old active handle and reopens the new active file for append.
5. Removes `.bak` and syncs the directory again.

The two renames are **separate operations**. The ordering ensures a synced complete candidate exists before installation, and a persisted backup name exists before the second rename. The lock file is independent of these names.

Before the first rename attempt, an error leaves the active handle usable. From the first rename attempt onward, every error makes the handle reject normal operations until reopen. This prevents a successful write from reaching the backup through a stale file descriptor.

Installation and cleanup are different phases: a failure writing the temporary file did not install a new active log; failure removing the backup happens after the new active file was installed and synced. Error messages identify the failed step. A cleanup error does not roll back or discard the installed active file. The handle still conservatively requires reopen, including after the final directory sync fails. Temporary-file cleanup is best effort; leftover temp files are never replayed.

Startup chooses files deterministically:

| Files present | Behavior |
| --- | --- |
| Active, with or without temp/backup | Validate and replay active; do not use the others |
| No active, backup present | Restore backup to active, validate it, sync before success |
| No active or backup | Create a new empty log; a temp file is never promoted |
| Corrupt active, valid backup | Fail explicitly; do not silently revert acknowledged later writes |
| Error inspecting active or backup | Fail instead of assuming an empty database |

Compaction tests inject failures at temp creation/write/sync/close, both renames, directory syncs, old-handle close, active reopen, and backup cleanup. Startup-state tests verify recovered values and additional writes. These tests validate code behavior; they are not proof that every physical storage device obeys the assumed ordering.

## Operational API

`Stats()` holds the mutex while counting live keys, summing key/value lengths, and calling Stat on the active file. It returns `LiveKeys`, `LiveBytes`, and `LogBytes`. Live bytes are computed, not maintained; stats cost O(N) and exclude heap overhead. Log bytes include obsolete records. No latency or throughput metrics are invented.

`Scan(prefix, after, limit)` visits the map, collects matching keys strictly greater than the cursor, sorts them bytewise, and returns copied keys/values. Limit is required, 1–1,000. Empty prefix matches all keys. A nonempty cursor must match the prefix but need not exist, so deleting a prior page's last key does not invalidate it.

For N total keys and M matches after the cursor, a scan costs O(N + M log M) time and O(M) temporary key references plus copied result bytes. The limit bounds output, not the sort. Each call is consistent under the mutex; pages across concurrent mutations are not a transactional snapshot. The simplicity is intentional: an ordered index and disk-resident value index are future work, not hidden dependencies.

## Product-catalog application

`cmd/emberkv-demo` opens one DB and shares it across handlers. Product JSON lives at `product:<32 lowercase hex digits>`, using 16 bytes from `crypto/rand` for the ID. A collision check and create happen under the application's mutation mutex. There is no separate persistent product-ID list.

The same application mutex covers existence-check/update, existence-check/delete, and compaction with before/after stats. This prevents a concurrent update from resurrecting a deleted product and prevents other product mutations from distorting compaction measurements. Individual reads and scans rely on the engine mutex. Updates are full replacements with last-writer-wins semantics, not optimistic concurrency control.

HTTP input is size-bounded JSON with strict field names, required nonblank names and integer cents, text-length limits, and descriptive status/error responses. Listing uses a bounded prefix scan with one lookahead entry to determine `next_after`. HTML, CSS, and JavaScript are embedded into the binary. User-provided text is inserted with `textContent` or input values, never HTML. The server has request timeouts, defaults to loopback, and rejects cross-origin browser mutations. It is not an authenticated service.

Shutdown stops admitting requests, asks the HTTP server to drain, closes connections if the shutdown deadline expires, waits for admitted handlers to finish their storage calls, then closes the DB. An unresponsive filesystem can therefore delay shutdown: closing a socket cannot cancel an in-progress fsync safely.

## Scope and filesystem assumptions

The contract assumes a local Linux/macOS filesystem with exclusive `flock`, append semantics, atomic individual renames, file fsync, and directory fsync, backed by storage that honors those operations. Process-restart and fault-injection tests cannot establish universal power-loss safety. Hardware failures, dishonest write caches, network filesystems, Windows, and external mutation of the database files are outside the contract.

All live values occupy RAM, startup is proportional to log size, scans sort map keys, and compaction blocks operations. Per-write sync limits throughput. There are no multi-key transactions, SQL, replication, background compaction, authentication, or distributed coordination features.
