# Verification record

## Portfolio pass — December 6, 2026

The starting checkout and GitHub default branch both pointed to [`cee2546`](https://github.com/abishekp123/emberkv/commit/cee25465df6402e2175a9627267f4d48b9a1e066). Its November 15 hosted CI run completed successfully with both the Ubuntu and macOS jobs passing. Ubuntu also ran Chromium and accessibility checks. [Verified baseline run](https://github.com/abishekp123/emberkv/actions/runs/43683420241) · [Current master CI](https://github.com/abishekp123/emberkv/actions/workflows/ci.yml?query=branch%3Amaster) · [Release workflow runs](https://github.com/abishekp123/emberkv/actions/workflows/release.yml)

The pass ran in a clean source snapshot on Apple M3, macOS 27.2.1 arm64, Go 1.27.3, Node 26.13.1 and npm 11.20.0. The browser suite refreshed screenshots in the disposable snapshot, preserving the repository's existing captures.

| Check | Observed result |
| --- | --- |
| `go test -count=1 -cover ./...` | 46 top-level tests and 182 subtests, plus 4 fuzz seed suites and 14 seed cases. Statement coverage was 91.3% engine, 93.5% CLI and 83.6% Studio. |
| `go test -count=1 -race ./...` and `go vet ./...` | Passed across all three Go packages. |
| Active fuzzing, 10 seconds per target with two workers | Header parser 639,199 executions, record round trip 801,943, recovery 1,243 and console grammar 92,916. All four passed. |
| `make recovery-demo` and isolated process-kill test | Controlled tail repair, subsequent writes, compaction and reopen passed. The separate subprocess test passed after killing a child with acknowledged writes. |
| Clean `npm ci`, `make test-ui`, `make build` | TypeScript and 5 Vitest tests passed, both binaries built and production frontend output matched checked-in assets byte-for-byte. |
| `npm --prefix frontend run test:e2e` | 13 Chromium tests passed against the live Go server with a temporary database. They include keyboard, responsive layout and automated axe checks. |
| Benchmarks | The existing suite completed, including durable writes, scans, reopen and compaction. [Methodology and results](BENCHMARKS.md) |
| Release packaging | All four local archives passed checksum and executable-format checks. macOS arm64 also passed the extracted-binary smoke test locally. macOS amd64 and both Linux local artifacts were cross-compiled. The release workflow runs each archive's smoke test on a matching native host. [Install and release validation](INSTALL.md) |

The connected browser could not attach to the local page. Repository-owned Playwright Chromium ran the browser suite and captured the captioned video against live Studio. The walkthrough's recovery fixture preserved active database statistics. [Recording and live demo steps](../WALKTHROUGH.md)

Local environment: Apple M3, macOS 27.2 arm64, Go 1.27.3; Node 26.13.1 and npm 11.20.0 used for frontend development. Normal startup and `make build-go` need only Go; rebuilding the frontend requires Node 22.12+ and npm dependencies.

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

## React/shadcn redesign — November 15, 2026

The engine and API semantics were preserved. The only HTTP implementation adjustment permits inline styles for Radix positioning, resizable panels, and Sonner; inline scripts and eval remain forbidden. Embedded asset tests now discover Vite's hashed files from the built index.

The new frontend uses official shadcn CLI-generated components, React/TypeScript, Vite, Tailwind, and Lucide. Normal startup still serves committed embedded assets with Go alone. The old plain-JavaScript unit harness was replaced by typed codec tests and real browser integration tests.

Verified locally with Go 1.27.3, Node 26.13.1, npm 11.20.0, and Playwright Chromium:

- Clean `npm ci` from the lockfile succeeded; `npm audit` reported **0 vulnerabilities** in the installed dependency tree.
- TypeScript checks include application source, tests, and build/browser configuration.
- Five Vitest tests cover all-byte and 1 MiB round trips, Unicode/BOM/surrogates, invalid encodings, representation selection, and precision-preserving JSON formatting.
- `make check` and `make recovery-demo` passed. Production Vite assets build and are served by the actual Go server in browser tests, with the production CSP enabled.
- `go test ./...`, `go test -race ./...`, and `go vet ./...` passed after the UI integration. The existing storage corruption, process-crash, fault injection, binary handling, and persistence tests remain enabled.
- Thirteen Chromium tests cover real CRUD, arbitrary binary keys/values, empty values, prefix paging, protected drafts, console/history/clipboard, delete confirmations, actual log inspection/compaction, sample collisions, and isolated recovery. Delayed read/write acknowledgments verify locked selection and correct key targeting. A controlled HTTP 503 tests failed-refresh handling; it is explicitly a test response.
- Viewports checked: 1440×900, 1280×800, 1024×768, and 390×844. Tests assert no document horizontal overflow and exercise keyboard navigation and the mobile sidebar.
- Automated axe WCAG A/AA checks pass on all five main sections and a destructive confirmation dialog. Keyboard panel resizing and focus restoration on Escape are asserted. That workflow also checks for browser console errors and uncaught exceptions.
- Actual screenshots are in [screenshots](screenshots/); they depict real records in a disposable test database. These are visual review artifacts, not image-difference golden tests.

The tests caught and fixed confirmation focus restoration, a transient tooltip contrast problem, insufficient contrast on console examples/diagram labels, missing roles on labeled visualization containers, and keyboard focusability for overflowing log timelines.

## Verification limits

The connected-browser plugin could create a tab but failed navigation internally. The repository-owned headless Playwright runner provided actual Chromium rendering and interaction testing instead. Screenshots were inspected directly. Safari, Firefox, assistive-technology user testing, and a complete manual WCAG audit were not performed; automated axe results do not establish universal accessibility.

Vite reports its default warning for the approximately 510 kB initial script (about 160 kB gzip for comparison; Go currently serves uncompressed static assets). Three other page modules load lazily. Oxlint exits successfully with advisory warnings for intentional control-byte detection, generated mixed exports, and effects that synchronize browser/server state; these warnings are not disabled.

CI targets `master` and `main` on Ubuntu/macOS with frontend type/unit/build checks, committed-asset consistency, Go tests/race/vet, fuzzing, benchmark smoke checks, binaries, and recovery. Linux additionally installs Chromium and runs browser/accessibility tests.

No power failure, hardware fault campaign, cold-cache benchmark, or multi-client load test was performed. This frontend iteration made no engine performance changes and does not claim new benchmark results. Prior measured results remain in [BENCHMARKS.md](BENCHMARKS.md).

## History and build provenance

Before this redesign, the branch/remote were `master` and `origin` at `https://github.com/abishekp123/emberkv.git`. The latest commit was `958c467`, with both author and committer date **2026-11-14T23:07:51-05:00**. The full local history was inspected before new commits. Historical commits were preserved; new commits use their actual timestamps. No history rewrite or force push is part of this iteration.

A repeat production build matched the committed generated assets byte-for-byte. The final documentation review corrected the conceptual write path to reflect the actual engine order: acquire the mutex/check handle state, then validate/encode, append, sync, and update the map. The affected architecture, responsive, recovery, and accessibility browser checks were rerun after that correction.
