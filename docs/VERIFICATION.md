# Verification record

Local environment: Apple M3, macOS 27.2 arm64, Go 1.27.3; Node 26.13.1 used only for frontend development checks. Normal startup and Go builds require no Node installation or npm packages.

Executed during the November 14, 2026 implementation:

- Baseline `go test ./...` passed before changes.
- `go test ./...` passed with the new Studio API and embedded assets.
- `go test -race ./...` passed after catalog removal and process-crash tests.
- `go vet ./...` passed.
- `make check` passed vet, the full Go suite, race tests, frontend checks, and both builds.
- `make recovery-demo` passed the disposable truncated-tail/reopen/compaction fixture.
- `go test -cover ./...` measured 91.3% engine, 93.5% CLI, and 83.6% Studio statement coverage.
- `make dev` started successfully at `http://127.0.0.1:8080/` with the default `./studio-data` directory; a real HTTP statistics request succeeded.
- `node --test scripts/frontend-test.cjs` passed seven tests: every byte / large binary round trips, UTF-8/BOM/surrogate handling, invalid encodings, and precision-preserving JSON formatting/application syntax, two delayed-response editor-state regressions, and failed-refresh states.
- Four fuzz targets passed with 10 seconds and two workers each: FuzzParseHeader, FuzzRecordRoundTrip, FuzzRecovery, FuzzConsoleTokens. The recovery and console runs took roughly 11 seconds including shutdown.
- Full benchmarks ran with `-benchtime=100ms -benchmem`; scan comparisons ran three times at 300 ms before and after optimization. See [BENCHMARKS.md](BENCHMARKS.md).
- Live HTTP tests used actual localhost connections to create/read binary records, serve embedded assets, close/reopen, and verify persistence. Lifecycle tests cover shutdown and port conflicts without leaking the DB lock.
- The process-crash test kills an isolated child only after acknowledged synced writes; recovery, tombstones, later writes, compaction, and reopening pass.

## Targeted security and integrity checks

These are scoped engineering checks, not a penetration test or security certification:

- `go list -m all` shows only this module: no third-party Go dependencies or external storage backend.
- API tests reject cross-origin requests, non-loopback hostnames, incorrect methods/content types, unknown fields, excess JSON values, malformed Unicode, invalid encodings, oversized bodies, and oversized records.
- Create collisions, concurrent creates, explicit replacement, missing keys, destructive confirmations, busy compaction, and closed handles have tests.
- Browser values enter text nodes and form controls; CSP excludes external scripts, inline scripts, objects, and framing. No eval, shell endpoint, or request-supplied file path exists.
- Log inspection validates records, bounds work, rejects invalid cursors/corruption, and preserves malformed files unchanged. Existing recovery/failure-injection coverage remains enabled.
- The UI recovery fixture and sample loader are tested for active-database isolation and no-overwrite behavior respectively.

## Verification limits

Browser automation connected far enough to create a tab but navigation and inspection failed inside the browser connector. Therefore **visual layout, real browser interactions, clipboard permissions, responsive rendering, and keyboard focus behavior have not been verified through an actual browser**, and no screenshots are included. The manual checklist is in [WALKTHROUGH.md](../WALKTHROUGH.md). JavaScript unit checks and live HTTP tests do not replace visual/end-to-end browser testing.

The remote default branch was confirmed as `master`. CI is configured for `master` and `main` on Ubuntu/macOS, with Go checks, race tests, fuzzing, benchmark smoke checks, builds, the recovery script, and Node 22 frontend tests. Local macOS results do not establish a hosted Linux CI result; check the Actions run for the pushed commit.

No power failure, hardware fault campaign, cold-cache benchmark, or multi-client load test was performed. No claim of production readiness is made.
