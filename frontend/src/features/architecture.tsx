import { useState } from "react";
import {
  ArrowRight,
  Check,
  CheckCheck,
  CircleCheck,
  FileCheck2,
  FileStack,
  GitBranch,
  HardDrive,
  ListTree,
  Loader2,
  LockKeyhole,
  Play,
  RotateCcw,
  ShieldCheck,
  TerminalSquare,
} from "lucide-react";
import { Button } from "@/components/ui/button";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { ErrorNotice } from "@/components/workbench";
import { api, errorMessage, type Recovery } from "@/lib/api";
const stages = [
  {
    icon: LockKeyhole,
    title: "Lock",
    sub: "One engine mutex",
    detail: "Serialize with reads, scans, and compaction; check handle state.",
  },
  {
    icon: TerminalSquare,
    title: "Validate",
    sub: "Key + value ≤ 1 MiB",
    detail:
      "Reject empty keys and invalid lengths before allocating the record.",
  },
  {
    icon: FileStack,
    title: "Append",
    sub: "Header → key → value",
    detail: "Write a checksummed v2 record and verify the complete byte count.",
  },
  {
    icon: HardDrive,
    title: "Sync",
    sub: "Durability boundary",
    detail: "Sync the active log before changing the in-memory state.",
  },
  {
    icon: ListTree,
    title: "Index",
    sub: "Update the live map",
    detail: "Apply the mutation, then acknowledge success to the caller.",
  },
];
export function Architecture() {
  const [busy, setBusy] = useState(false),
    [result, setResult] = useState<Recovery | null>(null),
    [error, setError] = useState("");
  async function recover() {
    setBusy(true);
    setError("");
    try {
      setResult(await api<Recovery>("recovery", {}));
    } catch (e) {
      setError(errorMessage(e));
    } finally {
      setBusy(false);
    }
  }
  return (
    <div className="document-page architecture-page">
      <div className="section-intro">
        <div>
          <h2>A small engine, explicit guarantees.</h2>
          <p>Follow a write from the caller to disk, then back into memory.</p>
        </div>
        <span className="source-label">ENGINE REFERENCE</span>
      </div>
      <Tabs defaultValue="write" className="architecture-tabs">
        <TabsList variant="line">
          <TabsTrigger value="write">Write path</TabsTrigger>
          <TabsTrigger value="recovery">Recovery</TabsTrigger>
          <TabsTrigger value="compaction">Compaction</TabsTrigger>
        </TabsList>
        <TabsContent value="write">
          <section className="diagram-section">
            <div className="diagram-caption">
              <span>01 / DURABLE MUTATION</span>
              <span>Real engine ordering · conceptual diagram</span>
            </div>
            <div className="write-pipeline">
              {stages.map((stage, i) => (
                <div className="pipeline-step" key={stage.title}>
                  <span className="step-index">0{i + 1}</span>
                  <stage.icon />
                  <h3>{stage.title}</h3>
                  <code>{stage.sub}</code>
                  {i < stages.length - 1 && (
                    <ArrowRight className="pipeline-arrow" />
                  )}
                </div>
              ))}
            </div>
            <div className="guarantee-line">
              <ShieldCheck />
              <p>
                The map changes <strong>only after sync succeeds.</strong> An
                uncertain append or sync failure disables the handle until close
                and reopen. A failed write may still replay.
              </p>
            </div>
            <div className="stage-details">
              {stages.map((s) => (
                <div key={s.title}>
                  <h4>{s.title}</h4>
                  <p>{s.detail}</p>
                </div>
              ))}
            </div>
          </section>
        </TabsContent>
        <TabsContent value="recovery">
          <section className="diagram-section">
            <div className="diagram-caption">
              <span>02 / REBUILD THE INDEX</span>
              <span>Conceptual recovery flow</span>
            </div>
            <div className="recovery-flow">
              <div>
                <HardDrive />
                <strong>Read the active log</strong>
                <small>Validate metadata and checksums</small>
              </div>
              <ArrowRight />
              <div>
                <ListTree />
                <strong>Replay in file order</strong>
                <small>SET updates · DELETE removes</small>
              </div>
              <ArrowRight />
              <div>
                <CircleCheck />
                <strong>Expose the live map</strong>
                <small>Only after successful recovery</small>
              </div>
            </div>
            <div className="recovery-cases">
              <div>
                <CheckCheck />
                <h3>Clean EOF</h3>
                <p>A complete record boundary requires no repair.</p>
              </div>
              <div>
                <FileCheck2 />
                <h3>Incomplete final record</h3>
                <p>
                  Truncate to the last validated offset and sync the repair
                  before accepting writes.
                </p>
              </div>
              <div>
                <ShieldCheck />
                <h3>Corruption</h3>
                <p>
                  Fail with the record offset. Never silently expose a partial
                  database as healthy.
                </p>
              </div>
            </div>
          </section>
        </TabsContent>
        <TabsContent value="compaction">
          <section className="diagram-section">
            <div className="diagram-caption">
              <span>03 / RECLAIM HISTORY</span>
              <span>Conceptual file transition</span>
            </div>
            <div className="compaction-flow">
              <div>
                <code>emberkv.log.tmp</code>
                <strong>Write live entries</strong>
                <small>Sorted keys · sync and close</small>
              </div>
              <ArrowRight />
              <div>
                <code>emberkv.log.bak</code>
                <strong>Persist backup name</strong>
                <small>Rename active → backup · sync directory</small>
              </div>
              <ArrowRight />
              <div>
                <code>emberkv.log</code>
                <strong>Install new log</strong>
                <small>Rename temp → active · sync · reopen</small>
              </div>
            </div>
            <p className="guarantee-line">
              <GitBranch className="size-4 shrink-0" />
              Startup prefers a validated active log. If the active name is
              missing, it restores the backup. Temporary files are never
              promoted automatically. A corrupt active log fails rather than
              silently reverting.
            </p>
          </section>
        </TabsContent>
      </Tabs>
      <div className="architecture-columns">
        <section className="flat-section">
          <div className="section-label">
            <FileStack className="size-4" />
            <h3>Record layout · version 2</h3>
          </div>
          <div className="format-layout">
            {[
              ["Magic", "4 B"],
              ["Version + op", "2 B"],
              ["Reserved", "2 B"],
              ["Lengths", "8 B"],
              ["CRCs", "8 B"],
            ].map(([title, length]) => (
              <div key={title}>
                <strong>{title}</strong>
                <span>{length}</span>
              </div>
            ))}
          </div>
          <div className="payload-layout">
            <code>24-byte header</code>
            <ArrowRight className="size-3" />
            <code>key bytes</code>
            <ArrowRight className="size-3" />
            <code>value bytes</code>
          </div>
          <p className="fine-print">
            Little-endian lengths. CRC32 IEEE checks the header before
            allocation and metadata + payload before replay. V1 logs remain
            readable. Do not use older v1-only binaries after v2 writes.
          </p>
        </section>
        <section className="flat-section">
          <div className="section-label">
            <ListTree className="size-4" />
            <h3>Deliberate tradeoffs</h3>
          </div>
          <dl className="tradeoff-list">
            <div>
              <dt>In-memory map</dt>
              <dd>Live data must fit in RAM. Reads return copies.</dd>
            </div>
            <div>
              <dt>Bounded prefix scan</dt>
              <dd>
                Visit every key; retain a page-sized heap. No second index.
              </dd>
            </div>
            <div>
              <dt>One mutex</dt>
              <dd>Simple ordering. Long compactions block other operations.</dd>
            </div>
            <div>
              <dt>Local ownership</dt>
              <dd>
                macOS / Linux, local filesystem, one process per directory.
              </dd>
            </div>
          </dl>
        </section>
      </div>
      <section className="recovery-sandbox">
        <div className="section-intro">
          <div className="flex gap-3">
            <div className="sandbox-icon">
              <RotateCcw />
            </div>
            <div>
              <h3>Recovery sandbox</h3>
              <p>
                Run a deterministic fixture in an isolated temporary database.
              </p>
            </div>
          </div>
          <Button disabled={busy} onClick={() => void recover()}>
            {busy ? <Loader2 className="animate-spin" /> : <Play />}
            {busy ? "Running fixture…" : "Run recovery fixture"}
          </Button>
        </div>
        <p className="fine-print">
          This fixture closes normally, then appends an incomplete header. It is
          not an actual crash or power-loss test and never modifies your active
          database. The Go suite separately kills a subprocess after an
          acknowledged write.
        </p>
        {error && <ErrorNotice message={error} />}
        {result && (
          <div className="recovery-result">
            <ol>
              {result.steps.map((step, i) => (
                <li key={step}>
                  <span>{i + 1}</span>
                  <p>{step}</p>
                  <Check className="size-3.5" />
                </li>
              ))}
            </ol>
            <div className="fixture-metrics">
              <span>
                Committed <b>{result.committed_log_bytes} B</b>
              </span>
              <ArrowRight className="size-3" />
              <span>
                With tail <b>{result.damaged_log_bytes} B</b>
              </span>
              <ArrowRight className="size-3" />
              <span>
                Repaired <b>{result.repaired_log_bytes} B</b>
              </span>
              <strong>
                {result.verified ? "Verified" : "Verification failed"}
              </strong>
            </div>
          </div>
        )}
      </section>
      <p className="scope-note">
        No transactions, replication, authentication, or external database. File
        and directory sync depend on the local filesystem and hardware honoring
        those operations; tests do not prove universal power-loss durability.
      </p>
    </div>
  );
}
