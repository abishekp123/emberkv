# emberkv design

emberkv is a small local key-value store built around an append-only log. The design favors auditable recovery and explicit failure handling.

## Record layout and compatibility

New records use version 2 with a 24-byte header. Integers are unsigned little-endian:

| Offset | Size | Field |
| --- | --- | --- |
| 0 | 4 | Magic: ASCII `EMBK` |
| 4 | 1 | Version: `2` |
| 5 | 1 | Operation: `1` set, `2` delete |
| 6 | 2 | Reserved: zero |
| 8 | 4 | Key length |
| 12 | 4 | Value length |
| 16 | 4 | Record CRC32 IEEE: header bytes 0–15 followed by payload |
| 20 | 4 | Header CRC32 IEEE: header bytes 0–19 |
| 24 | variable | Key followed by value |

The header checksum is verified before trusting lengths, allocating a payload, or treating a short payload as a truncated write. The record checksum also binds the operation and lengths to the payload. Empty keys, nonzero reserved bytes, unknown operations/versions, delete records containing values, and entries over 1 MiB are rejected.

Version 1 records have a 20-byte header and a payload-only CRC32 IEEE at offset 16. They remain readable, including in logs containing both versions. All new writes use version 2; successful compaction rewrites every live entry as version 2. Old metadata corruption cannot be detected retroactively: version 1 retains its original checksum limitations until compaction. Older emberkv binaries must not open a log after version 2 records have been written; their recovery behavior can silently ignore the newer records.

CRC detects accidental corruption; it is not authentication against intentional modification.

## Concurrency and ownership

A database directory has one open owner, enforced by a nonblocking OS file lock. Calls on a DB may come from multiple goroutines; a mutex serializes reads, mutations, compaction, and close. Set copies its inputs into the index, and Get returns a copy. Callers must not mutate input slices during a call. The index retains all live keys and values in memory.

## Durability and uncertain writes

A successful Set or Delete has appended its complete record and synced the log. Open also syncs the log and database directory, including after restoring a backup. Newly created directory entries are synced in their parents.

If an append is partial, a write fails, or a record sync fails, the DB enters a failed state. Reads, writes, and compaction then return an error matching `ErrNeedsRecovery`. Close releases all handles and the process lock, including when closing a log reports an error. The caller must close and reopen before continuing. Use `errors.Is(err, emberkv.ErrNeedsRecovery)` to recognize this state; the returned error also wraps the underlying write or sync failure. Handle-state errors take precedence over invalid input errors, so the failed handle consistently reports its state. Nil, zero-value, and closed handles report `ErrClosed`.

A failed write has an uncertain outcome: a complete record may be recovered even if its sync returned an error. Applications must reconcile that outcome after reopen. The API does not promise rollback of failed writes.

These guarantees assume a local Linux/macOS filesystem and storage stack honoring file and directory fsync and atomic rename. Tests exercise process behavior and injected errors; they are not proof against every hardware or power-loss failure.

## Recovery

Open scans records and tracks the end of the last valid record. EOF on a record boundary is clean. An incomplete final header is recoverable only if every available field is consistent with a supported record: a visible bad magic prefix, unsupported version, invalid operation, reserved byte, or invalid complete length field is corruption even when later header bytes are missing. A consistent incomplete header or an incomplete payload following a validated header is truncated to the last valid boundary and synced before Open succeeds. New writes therefore cannot become hidden behind a trailing fragment.

A complete invalid header or a checksum mismatch returns an error matching `ErrInvalidRecord`, with the record offset. Open releases its handles and leaves the corrupt log unchanged. There is no automatic salvage or repair API for complete corruption; restore from a trusted backup or investigate a copy of the log separately. Recovery does not skip invalid records to find later data.

## Compaction

Under the DB mutex, compaction writes the live index in sorted key order to `emberkv.log.tmp`, syncs it, and closes it. It then:

1. Removes any old backup and renames the active log to `.bak`.
2. Syncs the directory to persist the backup name.
3. Renames the temporary log to the active name and syncs the directory.
4. Closes the old log handle and reopens the new active log for append.
5. Removes the backup and syncs the directory again.

Before the first rename, a failure leaves the active log usable. From the first rename attempt onward, any failure marks the DB as needing recovery; it cannot acknowledge writes through a stale backup handle. On reopen, a missing active log is restored from `.bak`. An error inspecting either file aborts Open rather than assuming the database is empty. If an active log exists, it is validated normally; a corrupt active log is not silently replaced by a potentially stale backup. Abandoned temporary files are never replayed.

The rename sequence has multiple steps, not a single atomic transaction. File and directory syncs, backup recovery, and refusal to continue after uncertain errors define the protocol.

## Verification and limits

Tests cover truncation boundaries followed by new writes and reopen, header/payload corruption, legacy/mixed-version logs, compaction failure stages, partial writes and failed syncs, lock release, concurrent operations, copy isolation, randomized operations including reopen, and CLI behavior. Fuzzing checks accepted header invariants and record round trips.

Replication, transactions, multi-key atomic writes, Windows/network-filesystem semantics, bounded-latency writes, and salvage after arbitrary corruption remain out of scope.
