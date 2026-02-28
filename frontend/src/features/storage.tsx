import { useCallback, useEffect, useState } from "react";
import {
  ArrowDownToLine,
  ArrowRight,
  Check,
  ChevronRight,
  FileStack,
  Layers3,
  Loader2,
  RotateCcw,
} from "lucide-react";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { Skeleton } from "@/components/ui/skeleton";
import { ErrorNotice, RefreshButton, useConfirm } from "@/components/workbench";
import {
  api,
  errorMessage,
  size,
  type Compaction,
  type LogPage,
  type Statistics,
} from "@/lib/api";
import { decode, preview } from "@/lib/bytes";
export function Storage({
  stats,
  refreshStats,
}: {
  stats: Statistics | null;
  refreshStats: () => Promise<unknown>;
}) {
  const confirm = useConfirm(),
    [offset, setOffset] = useState(0),
    [revision, setRevision] = useState(0),
    [page, setPage] = useState<LogPage | null>(null),
    [busy, setBusy] = useState(false),
    [compacting, setCompacting] = useState(false),
    [error, setError] = useState(""),
    [result, setResult] = useState<Compaction | null>(null);
  const refresh = useCallback(() => {
    setOffset(0);
    setRevision((v) => v + 1);
    void refreshStats().catch((e) => setError(errorMessage(e)));
  }, [refreshStats]);
  useEffect(() => {
    const c = new AbortController();
    setBusy(true);
    setError("");
    api<LogPage>("log", { offset, limit: 20 }, c.signal)
      .then(setPage)
      .catch((e) => {
        if (!c.signal.aborted) setError(errorMessage(e));
      })
      .finally(() => {
        if (!c.signal.aborted) setBusy(false);
      });
    return () => c.abort();
  }, [offset, revision]);
  async function compact() {
    if (
      !(await confirm({
        title: "Compact the active log?",
        description:
          "The log will be rewritten with live values only. Superseded records and tombstones will be removed. Other storage operations may wait while compaction and verification run.",
        action: "Compact database",
      }))
    )
      return;
    setCompacting(true);
    setError("");
    try {
      const value = await api<Compaction>("compact", { confirm: true });
      setResult(value);
      refresh();
      toast.success("Compaction complete. Live data verified.");
    } catch (e) {
      setError(errorMessage(e));
    } finally {
      setCompacting(false);
    }
  }
  return (
    <div className="document-page storage-page">
      <div className="section-intro">
        <div>
          <h2>The append-only log</h2>
          <p>
            Actual records, validated from disk. One consistent view per
            request.
          </p>
        </div>
        <div className="flex items-center gap-2">
          <RefreshButton busy={busy} onClick={refresh} label="Refresh log" />
          <Button disabled={compacting || busy} onClick={() => void compact()}>
            {compacting ? <Loader2 className="animate-spin" /> : <Layers3 />}
            {compacting ? "Compacting & verifying…" : "Compact"}
          </Button>
        </div>
      </div>
      <div className="storage-facts">
        <span>
          Physical log <b>{stats ? size(stats.log_bytes) : "—"}</b>
        </span>
        <ArrowRight className="size-3.5 text-muted-foreground" />
        <span>
          Logical payload <b>{stats ? size(stats.live_bytes) : "—"}</b>
        </span>
        <span className="ml-auto text-muted-foreground">
          {stats?.live_keys ?? "—"} live keys
        </span>
      </div>
      {error && <ErrorNotice message={error} retry={refresh} />}
      {result && (
        <section className="compaction-report" aria-label="Compaction result">
          <div className="flex items-center gap-2">
            <Check className="size-4" />
            <h3>Compaction complete</h3>
            <span className="ml-auto font-mono text-xs">
              {result.duration_ms} ms
            </span>
          </div>
          <div className="compaction-comparison">
            <div>
              <span>Before</span>
              <strong>{result.before.log_bytes.toLocaleString()} B</strong>
            </div>
            <ArrowRight />
            <div>
              <span>After</span>
              <strong>{result.after.log_bytes.toLocaleString()} B</strong>
            </div>
            <div className="ml-auto">
              <span>Reclaimed</span>
              <strong>{result.reclaimed_bytes.toLocaleString()} B</strong>
            </div>
          </div>
          <p>
            {result.after.live_keys} live keys checked with reads and a
            length-framed SHA-256 digest. This verifies current accessibility,
            not a fresh disk replay.
          </p>
          <details>
            <summary>Verification digest</summary>
            <code className="break-all">{result.sha256}</code>
          </details>
        </section>
      )}
      <section className="log-section">
        <div className="section-label">
          <FileStack className="size-4" />
          <h3>Record sequence</h3>
          <span className="ml-auto source-label">ON-DISK DATA</span>
        </div>
        <div className="log-legend">
          <span>
            <i className="record-dot current" />
            Current value
          </span>
          <span>
            <i className="record-dot superseded" />
            Superseded
          </span>
          <span>
            <i className="record-dot tombstone" />
            Latest tombstone
          </span>
        </div>
        <div
          className="record-timeline"
          role="group"
          tabIndex={0}
          aria-label="Record timeline"
        >
          {page?.records.map((r, i) => (
            <div key={r.offset} className={`timeline-record ${r.state}`}>
              <span className="timeline-offset">
                #{i + 1} · {r.offset}
              </span>
              <strong>{r.operation === "DELETE" ? "DEL" : "SET"}</strong>
              <code>
                {preview(decode(r.key_preview ?? "", "base64")).slice(0, 20)}
              </code>
              <span>{r.size} B</span>
            </div>
          ))}
          {busy &&
            !page &&
            Array.from({ length: 5 }, (_, i) => (
              <Skeleton key={i} className="h-23 min-w-30" />
            ))}
          {page?.records.length === 0 && (
            <div className="empty-log">
              <FileStack className="size-5" />
              <span>No physical records. Create a key to begin the log.</span>
            </div>
          )}
        </div>
        <Table className="log-table">
          <TableHeader>
            <TableRow>
              <TableHead>Offset</TableHead>
              <TableHead>Operation</TableHead>
              <TableHead>Key / value preview</TableHead>
              <TableHead className="text-right">Record size</TableHead>
              <TableHead>State</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {page?.records.map((r) => (
              <TableRow key={r.offset}>
                <TableCell className="font-mono text-muted-foreground">
                  {r.offset}
                </TableCell>
                <TableCell>
                  <code
                    className={
                      r.operation === "DELETE" ? "text-destructive" : ""
                    }
                  >
                    {r.operation}
                  </code>
                  <span className="ml-2 text-muted-foreground text-[10px]">
                    v{r.version}
                  </span>
                </TableCell>
                <TableCell className="log-preview">
                  <code>{preview(decode(r.key_preview ?? "", "base64"))}</code>
                  <small>
                    {r.operation === "DELETE"
                      ? "No value · tombstone"
                      : preview(decode(r.value_preview ?? "", "base64"))}
                  </small>
                  <small className="sizes">
                    {r.key_bytes} key bytes · {r.value_bytes} value bytes
                    {r.key_bytes > 64 || r.value_bytes > 128
                      ? " · preview truncated"
                      : ""}
                  </small>
                </TableCell>
                <TableCell className="font-mono text-right">
                  {r.size} B
                </TableCell>
                <TableCell>
                  <span className="record-state">
                    <i className={`record-dot ${r.state}`} />
                    {r.state}
                  </span>
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
        <div className="pagination-bar">
          <span>
            {busy
              ? "Reading log…"
              : error
                ? "Refresh failed — records may be stale"
                : `Offset ${offset} · ${page?.records.length ?? 0} records`}
          </span>
          <div>
            <Button
              size="sm"
              variant="ghost"
              disabled={busy || offset === 0}
              onClick={refresh}
            >
              <RotateCcw />
              Start of log
            </Button>
            <Button
              size="sm"
              variant="outline"
              disabled={busy || !!error || !page || page.next_offset < 0}
              onClick={() => page && setOffset(page.next_offset)}
            >
              Next records
              <ChevronRight />
            </Button>
          </div>
        </div>
        <p className="fine-print">
          Previews are limited to 64 key bytes and 128 value bytes. Inspection
          scans and validates up to 64 MiB under the engine lock. Refresh
          offsets after compaction.
        </p>
      </section>
      <div className="technical-note">
        <ArrowDownToLine className="size-4" />
        <div>
          <h3>Logical changes, physical history</h3>
          <p>
            Run <code>SET score 10</code>, <code>SET score 20</code>, then{" "}
            <code>DELETE score</code> in the console. Refresh here to inspect
            the three appended records. These commands change your active
            database; nothing runs automatically.
          </p>
        </div>
        <Button asChild variant="ghost" size="sm">
          <a href="#console">
            Open console
            <ArrowRight />
          </a>
        </Button>
      </div>
    </div>
  );
}
