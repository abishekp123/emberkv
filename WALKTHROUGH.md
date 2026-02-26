# A short EmberKV walkthrough

1. **Why append-only updates?** Each set or delete adds a complete record instead of editing an old value in place. Old versions remain until compaction. This makes the write path easy to inspect and gives recovery a sequence of records to validate.

2. **How do reads find data?** Open replays the log into a Go map. Get looks up the key in that map and returns a copy. Every live value is in RAM; fast reads trade memory for simplicity.

3. **When is a write acknowledged?** Only after the full append and file sync succeed. Then the map changes. This assumes the local filesystem and storage device honor sync. If an I/O error occurs, the handle stops serving normal operations; a complete failed write might still appear after reopening.

4. **How does recovery distinguish an incomplete write from corruption?** It tracks the end of the last fully validated record. A consistent partial header or a short payload after a validated header is truncated and synced. Bad metadata, an unsupported version, or a checksum mismatch is a descriptive error, not permission to discard data. A second header checksum lets the decoder validate lengths before trusting them.

5. **Why is compaction careful?** It writes and syncs a fresh log, installs it through separate backup and active renames with directory syncs, then switches the writer handle and cleans up. A filename and an open file descriptor can point to different files during replacement. Any uncertain transition blocks new operations so no acknowledged write can go into the backup by mistake.

6. **What are the remaining tradeoffs?** One owner, one mutex, per-write sync, all live data in RAM, full log replay on startup, sorting for scans, and blocking compaction. These are deliberate limits of a small teaching engine. It has no transactions or replication, and the catalog has no accounts or payments.

## Five-minute demonstration

From the repository root:

```bash
go build -o emberkv-demo ./cmd/emberkv-demo
./emberkv-demo -dir ./catalog-data -addr 127.0.0.1:8080
```

- Open http://127.0.0.1:8080/ and create a product with a price of 2400 cents.
- Edit it several times. Live data stays roughly stable while the append-only log grows.
- Add and delete another product. Deletion adds a record; it does not immediately shrink the log.
- Compact and compare the real before/after file sizes.
- Stop with Ctrl-C, restart with the same directory, and retrieve the remaining product.
- In a separate terminal, run `./scripts/recovery-demo.sh`. It proves recovery followed by a new write and another reopen using disposable data.

Useful files to show: `db.go` for durability and recovery, `inspect.go` for stats/scanning, `durability_test.go` for failure injection, and `cmd/emberkv-demo/catalog.go` for the application boundary.
