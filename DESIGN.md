# EmberKV design

The engine stores an append-only log and an in-memory map. One small Go package owns persistence; the optional HTTP Studio is an application of that package. There are no background workers, external database dependencies, or custom network protocols.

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

`Scan(prefix, after, limit)` visits the map and retains at most L matching keys in a max-heap, where L is the requested limit (1–1,000). The largest retained key is replaced when a smaller candidate appears; the final page is sorted in bytewise order and copied. A nonempty cursor must match the prefix but need not still exist. Each call is consistent under the mutex; pages across mutations are not a snapshot.

Worst-case selection is O(N log L), final sorting O(L log L), temporary references O(L), plus returned byte copies. It keeps no persistent ordered index and adds no write-path maintenance. Measurements and the allocation-count tradeoff are recorded in [docs/BENCHMARKS.md](docs/BENCHMARKS.md).

`InspectLog(offset, limit)` shares the recovery decoder but never repairs a file. It validates the complete active log under the mutex, selects up to 100 records starting at an exact record boundary, and tracks the latest offset for selected keys. This accurately identifies current values, superseded records, and latest tombstones without retaining a second complete index. Previews are limited to 64 key bytes / 128 value bytes; actual lengths and offsets remain visible. Work is capped at a 64 MiB active log, otherwise inspection returns an explicit limit error. Cursors can become stale after compaction or other mutations; refresh from zero. This is a diagnostic path, not a low-latency query API.

## Studio application

The UI lives in `frontend/`: React, TypeScript, Vite, Tailwind, and official shadcn/ui components. Production assets are compiled into the existing Go embed directory and checked in, so running Studio requires only Go. Development uses Vite's localhost proxy with the browser's Host/Origin preserved. See [frontend/README.md](frontend/README.md).

React state is local to each section. Explorer and Console stay mounted across navigation to preserve drafts and command history. Overview, Storage, and Architecture load as separate chunks. Scan requests are abortable; record reads use a sequence guard so an older response cannot replace a newer selection. Mutations capture the selected key and disable conflicting editor actions until completion. A shared confirmation dialog restores focus to its caller when dismissed. Lists remain bounded to 20 entries by the API, so virtualization would add complexity without reducing current rendering work.

`cmd/emberkv-studio` opens one DB shared by the Key Explorer, Developer Console, statistics, and storage inspection. Every key and value is generic data. There is no schema-specific storage path or hidden product index. The engine API remains independent of HTTP.

One application mutation mutex coordinates existence-check/write/delete sequences, sample preflight/insertion, and compaction measurements. A concurrent create cannot overwrite an existing key; replace cannot resurrect a deleted key. Console SET is an explicit upsert. Updates are full replacements with last-writer-wins semantics, not optimistic concurrency control. This application coordination assumes Studio exclusively owns the DB handle it creates.

Compaction uses TryLock to reject conflicting mutation/compaction work rather than queue another compaction already in progress. All other mutations wait on the same lock. Before and after, Studio reads every live value and hashes length-framed keys/values with SHA-256. This checks accessibility and equality while excluding mutations; it does not prove a fresh replay or re-read live values from disk. Repeated scan pages make this verification expensive for large databases. Statistics include active log bytes only, not backups or filesystem block allocation. Log minus live payload includes live headers, so it is not labeled reclaimable bytes.

The JSON API uses explicit text, JSON, hex, and standard padded base64 inputs, and canonical base64 output. Text is UTF-8; malformed surrogate escapes are rejected rather than letting Go's JSON decoder substitute U+FFFD. Keys never pass through URL decoding. Request bodies are capped at 3 MiB; decoded key + value are bounded by the engine's 1 MiB limit. Listing selects at most 21 entries including lookahead, returns at most 20, applies a 2 MiB raw-key output budget, and returns only 128-byte value previews. Large input keys therefore have a bounded but nontrivial per-request memory cost. No total connection or process memory quota is implemented.

HTTP responses use consistent success/error envelopes and status codes. Unknown fields and extra JSON values fail. No CORS permission is granted. Host checks accept localhost/loopback literals, Origin and Fetch Metadata checks reject cross-site requests, and a restrictive CSP permits only same-origin scripts/fonts/assets. Inline styles are allowed because Radix portals, resizable panels, and Sonner require runtime style attributes; inline JavaScript and eval remain blocked. These are browser/local-development defenses, not authentication. Bind to localhost; do not publish the service.

The console parser accepts bare tokens or JSON double-quoted strings, limits argument count, dispatches only eight fixed commands, and never executes shell commands or user code. All operations use the same service methods as the Explorer. Browser history/output is bounded to 100 entries and stays in the page. History also has a 256 Ki-character budget, command display is capped at 4,096 characters, and output at 65,536 characters per entry; truncation is labeled. Delayed save/delete acknowledgments cannot replace a newer editor selection. Byte representation changes are checked for reversibility. The JSON formatter preserves lexical numeric tokens rather than parsing and reserializing potentially lossy JavaScript numbers. User content enters DOM text or form values, never HTML.

Samples are explicit additions to the active database. All dataset keys are checked for collision before the first write; the same mutation lock excludes races. An I/O failure can leave earlier records committed. There is no claim of atomic multi-key insertion.

The recovery endpoint accepts no filesystem path. It creates a temporary database, commits binary data, closes normally, appends a valid incomplete header fixture, reopens and verifies repair, writes again, and verifies both values after another reopen. Cleanup closes the current handle before removing the temporary directory. It is labeled a fixture, not an actual crash. The test suite separately kills a subprocess after a synced write and verifies recovery and lock release. Neither establishes hardware power-loss guarantees.

Shutdown stops admitting requests, asks the HTTP server to drain, closes connections if the shutdown deadline expires, waits for admitted handlers to finish storage calls, then closes the DB. An unresponsive filesystem can delay shutdown: closing a socket cannot safely cancel an in-progress fsync.

## Scope and filesystem assumptions

The contract assumes a local Linux/macOS filesystem with exclusive `flock`, append semantics, atomic individual renames, file fsync, and directory fsync, backed by storage that honors those operations. Process-restart and fault-injection tests cannot establish universal power-loss safety. Hardware failures, dishonest write caches, network filesystems, Windows, and external mutation of the database files are outside the contract.

All live values occupy RAM, startup is proportional to log size, scans visit all map keys, and compaction blocks operations. Per-write sync limits throughput. There are no multi-key transactions, SQL, replication, background compaction, authentication, or distributed coordination features.
