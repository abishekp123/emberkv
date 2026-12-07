# EmberKV resume and interview notes

## Resume bullets

- Built a persistent key-value engine from scratch in Go, implementing a checksummed append-only log, sync-before-acknowledgment writes, startup replay, and crash-aware compaction. [Engine design](../DESIGN.md)
- Cut prefix-scan time 8.3× (947 µs to 113 µs) and allocated bytes 99.6% for a 20-key page across 10,000 matching keys by replacing a full sort with a bounded max-heap. [Benchmark methodology](BENCHMARKS.md#prefix-scan-before--after)
- Built a React/TypeScript workbench served from a standalone Go executable, with physical log inspection and live-data compaction verification. Validated end-to-end behavior with 13 Chromium tests, including keyboard and automated accessibility checks. [Walkthrough](../WALKTHROUGH.md) · [Verification](VERIFICATION.md)

## Systems interview talking points

- **Write acknowledgment.** Trace append → length check → file sync → in-memory update. Explain why an I/O error can leave an uncertain outcome, how the handle stops normal operations, and what reopening can reveal. [Write contract](../DESIGN.md#write-acknowledgment-and-handle-state)
- **Recovery classification.** The shared decoder validates record metadata before allocating the payload. A structurally consistent incomplete tail can be truncated and synced. Corrupt records fail open with their offset. Describe the incomplete-tail fixture and the independent subprocess-kill test, then state the filesystem assumptions. [Recovery policy](../DESIGN.md#creation-and-recovery)
- **Compaction and crash boundaries.** Walk through file sync, backup rename, active-log install, directory sync, and cleanup. Explain how startup chooses the active file or restores the backup if the active name is missing. [Compaction protocol](../DESIGN.md#compaction-and-interrupted-startup)
- **Scan and contention trade-offs.** A heap retains at most the page limit while traversing the whole map under one mutex. Explain the allocation win and how larger datasets, selective prefixes, or competing writers would change what you benchmark. [Scan evidence](BENCHMARKS.md#prefix-scan-before--after)
