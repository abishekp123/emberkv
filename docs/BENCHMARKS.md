# Reproducible benchmarks

Measured on Apple M3, macOS 27.2 arm64, Go 1.27.3, default GOMAXPROCS (8 logical CPUs), November 14, 2026. Local filesystem, warm OS caches, one benchmark worker. No fsync bypass, batched durability, or cold-cache claims. Go's `ns/op` is mean measured operation time, not a tail-latency distribution. Disk figures are active log lengths, not allocated filesystem blocks or total directory usage.

```bash
go version
make bench
# The short full-suite run recorded below:
go test -run '^$' -bench . -benchtime=100ms -benchmem ./...
# The comparable scan experiment:
go test -run '^$' -bench '^BenchmarkScan$' -benchtime=300ms -count=3 -benchmem
```

## Workload definitions

Fixture creation and cleanup are untimed. Fixture files use the actual encoder and are synced through Open before measurement. This avoids spending thousands of syncs constructing fixtures while preserving the measured operation's durability contract.

- **SequentialWrites:** unique sequential keys; formatting and insertion are timed. Values 32, 256, 4,096 bytes. One sync per operation.
- **Set:** durable updates over 1,000 precomputed keys, same three value sizes.
- **Get:** cyclic reads of the in-memory map, including copying returned values.
- **RandomReads:** 10,000 keys, 256-byte values; deterministic 4,096-element random schedule, seed 42. Schedule generation is untimed.
- **Delete:** existing keys, 256-byte original values; 10,000-key fixtures restored outside timing between complete batches. Reported log bytes describe the final batch, not cumulative disk traffic.
- **Mixed:** repeating 70% reads, 20% sets, 10% deletes, 1,000 keys, 256-byte values, seed 42. Reads may miss deleted keys. One sync per mutation.
- **Scan:** broad `key-` prefix, 20-entry first page, 32-byte values, 1,000 / 10,000 keys; includes returned copies.
- **Reopen:** only Open/replay timing, Close excluded; 100 / 10,000 records with 32 / 256-byte values. Includes required Open syncs.
- **Compact:** 1,000 original keys, 256-byte values, two sets per key and deletion of every fourth key (750 live). `stale-log` restores the original fixture outside each iteration; `already-compacted` rewrites an already compacted log.

SequentialWrites, RandomReads, Delete, and Mixed also emit `ops/s` and `log-bytes`. All emit time and allocation measurements. Use longer runs and multiple repetitions for comparisons. There are no benchmark timing thresholds in CI.

## Prefix scan before / after

Same benchmark, machine, 300 ms, three repetitions. Before: collect and sort all matches. After: bounded max-heap of the smallest L matching keys, then sort the selected page. Values and write path are unchanged.

| Fixture | Before ns/op (three runs) | After ns/op (three runs) | Before B/op | After B/op | Allocs before → after |
| --- | --- | --- | ---: | ---: | ---: |
| 1,000 keys / page 20 | 70,327; 69,022; 68,980 | 16,219; 16,046; 16,055 | 37,120 | 2,648 | 50 → 63 |
| 10,000 keys / page 20 | 946,462; 945,387; 950,755 | 113,263; 113,512; 113,570 | 667,905–667,906 | 2,648–2,649 | 57 → 63 |

For 10,000 keys this is about 8.3× lower mean scan time and 99.6% fewer allocated bytes. The heap's interface introduces a few more small allocations. This deliberately avoids a second index: no per-write maintenance, retained key copies, or tree implementation. Every page still visits N keys; it does not become a logarithmic seek. Small or highly selective workloads may not see the same improvement.

### December 6 portfolio rerun

On Apple M3, macOS 27.2.1 and Go 1.27.3, the same benchmark ran for three alternating sort/heap rounds at 300 ms per workload. The sort variant used the historical `inspect.go` in a disposable copy of the current source. The fixture and harness were identical between variants. [Full-sort source](https://github.com/abishekp123/emberkv/blob/7847caef0b4447e846d47f5a88054406bf4869ce/inspect.go)

| Fixture | Full sort µs/op (three rounds) | Bounded heap µs/op (three rounds) | Median speedup | Allocated bytes/op, sort → heap |
| --- | --- | --- | ---: | ---: |
| 1,000 keys / page 20 | 127.7 / 171.0 / 128.8 | 72.4 / 30.0 / 30.0 | 4.3× | 37,122–37,125 → 2,648–2,649 |
| 10,000 keys / page 20 | 1,709.4 / 4,710.6 / 1,768.8 | 348.2 / 203.6 / 201.6 | 8.7× | 667,904–668,018 → 2,648 |

The 10,000-key allocation reduction repeated at 99.6%. Short-run timings varied, including a 4.71 ms sort round. The headline 8.3× refers to the original comparison above.

## Full-suite sample

One short run, not a statistical comparison:

| Workload | ns/op | B/op | allocs/op |
| --- | ---: | ---: | ---: |
| Set / 32 B | 2,557,134 | 128 | 3 |
| Set / 256 B | 2,514,443 | 592 | 3 |
| Set / 4,096 B | 2,836,402 | 8,976 | 3 |
| Get / 1,000 keys / 32 B | 22.74 | 32 | 1 |
| Get / 1,000 keys / 256 B | 41.33 | 256 | 1 |
| Get / 1,000 keys / 4,096 B | 347.9 | 4,096 | 1 |
| Reopen / 100 keys / 32 B | 224,418 | 24,608 | 432 |
| Reopen / 100 keys / 256 B | 199,135 | 71,008 | 432 |
| Reopen / 10,000 keys / 32 B | 12,211,398 | 2,770,268 | 40,102 |
| Reopen / 10,000 keys / 256 B | 13,973,597 | 7,410,312 | 40,102 |
| Compact / stale log | 12,984,769 | 255,384 | 785 |
| Compact / already compacted | 14,095,042 | 255,590 | 785 |
| Scan / 1,000 keys / page 20 | 16,007 | 2,648 | 63 |
| Scan / 10,000 keys / page 20 | 110,780 | 2,648 | 63 |
| SequentialWrites / 32 B | 2,024,751 | 284 | 4 |
| SequentialWrites / 256 B | 3,206,759 | 739 | 4 |
| SequentialWrites / 4,096 B | 3,486,329 | 9,123 | 4 |
| RandomReads / 10,000 keys / 256 B | 68.28 | 256 | 1 |
| Delete / existing key | 2,588,878 | 48 | 1 |
| Mixed / 70–20–10 | 741,793 | 302 | 1 |

Additional counters from that run:

| Workload | Iterations | ops/s | Final log bytes |
| --- | ---: | ---: | ---: |
| SequentialWrites / 32 B | 76 | 493.9 | 5,472 |
| SequentialWrites / 256 B | 40 | 311.8 | 11,840 |
| SequentialWrites / 4,096 B | 40 | 286.8 | 165,440 |
| RandomReads | 1,713,438 | 14,644,670 | 2,920,000 |
| Delete | 42 | 386.3 | 2,921,512 |
| Mixed | 159 | 1,348 | 301,920 |

Read throughput is an in-memory map plus copy; it is not disk or HTTP throughput. Short fsync measurements are noisy. Do not compare these values with another database without matching hardware, durability, dataset, concurrency, and cache conditions. No power-loss or latency-percentile conclusions follow from these benchmarks.
