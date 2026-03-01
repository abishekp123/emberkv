# EmberKV Studio frontend

React + TypeScript + Vite + Tailwind CSS, using official shadcn/ui (Radix) components and Lucide icons. The Go process still owns the database, API, persistence, and production HTTP server. There is no Node service in production.

## Run and build

Normal usage from the repository root needs only Go:

```bash
make dev
# http://127.0.0.1:8080 — keep this terminal running
```

For frontend development, install Node **22.12+** and use npm's committed lockfile:

```bash
make frontend-install
make dev                  # terminal 1: real Go API at :8080
make dev-ui               # terminal 2: Vite at :5173
make test-ui              # TypeScript + byte-codec unit tests
make build                # frontend build, then both Go executables
```

Vite proxies `/api` to `http://127.0.0.1:8080`. `changeOrigin: false` preserves the browser's matching Host and Origin for the backend's existing same-origin checks. If you change the API port, update `vite.config.ts` accordingly. Vite's development URL is distinct from the production Go URL; it prints its actual port if 5173 is occupied.

Build output goes directly to `../cmd/emberkv-studio/web` and is embedded by Go. That directory contains generated assets only. Commit it with frontend changes so a clone can start with Go alone. `make build-go` uses those existing assets without npm; rebuilding the UI requires `make build`. Do not edit generated JavaScript or CSS.

## Design and structure

- `src/App.tsx`: compact sidebar, navigation, connection state, shared confirmation provider, and section lifecycle. Hash navigation needs no router or server-side route fallback. Explorer and Console stay mounted to retain drafts/history; the other three sections are lazy-loaded.
- `src/features/`: one component per section. Key Explorer uses resizable table/inspector panels; Storage shows actual bounded log pages; Console calls the backend's fixed grammar; Overview reports real metrics; Architecture distinguishes diagrams from the actual isolated recovery fixture.
- `src/components/ui/`: official CLI-installed shadcn primitives. Sidebar, Button, Input, Textarea, Table, Tabs, AlertDialog, Dialog, Select, Tooltip, Separator, Sheet, Skeleton, Sonner, and Resizable are used where needed.
- `src/components/workbench.tsx`: shared confirmations, copy controls, error notices, encoding select, and safe JSON highlighting. Imperative confirmations explicitly return focus to their caller.
- `src/lib/api.ts`: typed API envelopes and consistent transport errors. Operations retain the existing backend contract.
- `src/lib/bytes.ts`: reversible text/JSON/hex/base64 views, strict UTF-8 and base64 validation, and lexical JSON formatting that preserves large numeric tokens. No arbitrary data is inserted as HTML.
- `src/index.css`: shadcn tokens and compact workbench layouts. Graphite/slate surfaces, restrained amber actions, self-hosted Geist/Geist Mono Latin fonts with system fallbacks, visible focus, reduced-motion support, and responsive panels. There is no external font request or theme framework.

Lists are bounded to 20 records by the API, so virtualization would not reduce current work. Abortable scans and sequence-guarded reads prevent stale responses replacing a newer view. Saves/deletes capture the original key and lock conflicting editor controls. Drafts warn before unload and require confirmation before selection changes. Read-only inspection is distinct from editing/replacing a value. State remains local rather than adding a store or query library.

The CSP continues to block inline JavaScript, eval, framing, and external scripts. `style-src 'self' 'unsafe-inline'` permits runtime styles used by Radix positioning, resizable panels, and Sonner; this is the only backend behavior change needed for the redesign. The API and engine are unchanged.

## Official shadcn workflow

Setup followed the [official Vite instructions](https://ui.shadcn.com/docs/installation/vite) and [CLI](https://ui.shadcn.com/docs/cli). CLI **4.23.0** generated the Radix **nova** preset (`components.json` records `radix-nova`), neutral base, CSS variables, and Lucide icons:

```bash
# Already completed; do not rerun init over project customizations.
npx shadcn@4.23.0 init --template vite --base radix --preset nova --no-monorepo
# Add a genuinely needed official component from this directory:
npx shadcn@4.23.0 add <component>
```

Generated primitives are checked-in source, with local formatting and dark Sonner configuration. `src/components/ui/shadcn.css` vendors the CLI package's official Tailwind utility stylesheet. This avoids retaining the generator and its transitive dependencies in every install. Update that stylesheet when updating generated component conventions. MIT attribution is in `LICENSE.shadcn`; bundled font licenses are in `public/licenses`. The runtime uses Radix, react-resizable-panels, Sonner, class-variance-authority, cn, and tw-animate-css. React/DOM, Tailwind, Vite, TypeScript, and all exact resolved dependencies are locked in `package-lock.json`.

## Browser and accessibility verification

```bash
# From repository root, after make frontend-install:
cd frontend
npx playwright install chromium
cd ..
make test-e2e
```

Playwright builds/starts the real Go server on **127.0.0.1:8097** with a newly created temporary database. It refuses to reuse an existing server, removes its database on exit, and never points at `studio-data`. Tests run serially against that disposable fixture. Screenshots in `docs/screenshots` are refreshed by this run; they are actual rendered application captures, not mockups or pixel-golden assertions. Failed runs retain screenshots/traces in ignored `frontend/test-results`.

Tests exercise JSON and binary CRUD, accurate formatting, pagination, draft protection, console history/copy, confirmations, compaction with live reads, sample collisions, recovery isolation, network errors, keyboard resize/focus, and desktop/laptop/mobile layouts. Axe checks WCAG A/AA rules on all five sections and a destructive dialog. These automated checks do not establish complete screen-reader or cross-browser accessibility.

`npm run lint` is an additional advisory Oxlint pass. Its current warnings concern deliberate control-byte detection, generated Fast Refresh export patterns, and effects synchronizing server/browser state. TypeScript, unit tests, and browser assertions are required checks; lint warnings are not suppressed.

The initial production script is about **510 kB minified / 160 kB gzip** before transport compression. Vite reports its default 500 kB chunk warning; it is not hidden. Three secondary pages load separately. The Go static server does not currently compress responses, so gzip sizes are a comparison metric, not measured transfer sizes. The application favors a single local server and readable code over adding a chunking/cache infrastructure. The test suite currently covers Chromium; Safari and Firefox are not verified.
