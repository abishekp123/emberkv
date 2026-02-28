import { useCallback, useEffect, useState } from "react";
import {
  ArrowRight,
  Boxes,
  Gamepad2,
  HardDrive,
  ListTodo,
  Plus,
  Settings2,
  ShoppingBag,
} from "lucide-react";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { ErrorNotice, RefreshButton, useConfirm } from "@/components/workbench";
import { api, errorMessage, size, type Statistics } from "@/lib/api";
const samples = [
  {
    id: "game",
    name: "Game save data",
    detail: "Player profiles, inventory & progress",
    icon: Gamepad2,
  },
  {
    id: "settings",
    name: "Application settings",
    detail: "Themes, preferences & configuration",
    icon: Settings2,
  },
  {
    id: "commerce",
    name: "E-commerce",
    detail: "Products, cart items & inventory",
    icon: ShoppingBag,
  },
  {
    id: "tasks",
    name: "Task management",
    detail: "Tasks, statuses & notes",
    icon: ListTodo,
  },
];
export function Overview({
  stats,
  refreshStats,
}: {
  stats: Statistics | null;
  refreshStats: () => Promise<unknown>;
}) {
  const confirm = useConfirm(),
    [busy, setBusy] = useState(false),
    [dataset, setDataset] = useState<string | null>(null),
    [error, setError] = useState("");
  const refresh = useCallback(async () => {
    setBusy(true);
    setError("");
    try {
      await refreshStats();
    } catch (e) {
      setError(errorMessage(e));
    } finally {
      setBusy(false);
    }
  }, [refreshStats]);
  useEffect(() => {
    void refresh();
  }, [refresh]); // Refresh once when this section is opened.
  async function load(id: string) {
    if (
      !(await confirm({
        title: "Add sample records?",
        description:
          "Three records will be added to the active database. Existing sample keys cause the preflight to fail without overwriting them. I/O failure may leave a partial load; this is not a transaction.",
        action: "Load sample data",
      }))
    )
      return;
    setDataset(id);
    setError("");
    try {
      const result = await api<{ added: number; prefix: string }>("samples", {
        dataset: id,
        confirm: true,
      });
      await refreshStats();
      toast.success(`${result.added} records added`, {
        action: {
          label: "Browse keys",
          onClick: () => {
            location.hash = `explorer?prefix=${encodeURIComponent(result.prefix)}`;
          },
        },
      });
    } catch (e) {
      setError(errorMessage(e));
    } finally {
      setDataset(null);
    }
  }
  const share =
    stats && stats.log_bytes > 0
      ? (stats.live_bytes / stats.log_bytes) * 100
      : null;
  return (
    <div className="document-page overview-page">
      <div className="section-intro">
        <div>
          <h2>Database overview</h2>
          <p>A snapshot of your local storage engine.</p>
        </div>
        <RefreshButton
          busy={busy}
          onClick={() => void refresh()}
          label="Refresh statistics"
        />
      </div>
      {error && <ErrorNotice message={error} retry={() => void refresh()} />}
      <div className="metric-strip">
        {[
          {
            label: "Live keys",
            value: stats?.live_keys.toLocaleString(),
            detail: "Entries in the current index",
          },
          {
            label: "Logical data",
            value: stats ? size(stats.live_bytes) : undefined,
            detail: "Live key + value bytes",
          },
          {
            label: "Physical log",
            value: stats ? size(stats.log_bytes) : undefined,
            detail: "Active file, including history",
          },
          {
            label: "Payload share",
            value: share === null ? "—" : `${share.toFixed(1)}%`,
            detail: "Live payload / physical log",
          },
        ].map((m) => (
          <div key={m.label}>
            <span>{m.label}</span>
            <strong>
              {stats ? m.value : <Skeleton className="h-6 w-20" />}
            </strong>
            <small>{m.detail}</small>
          </div>
        ))}
      </div>
      {stats?.live_keys === 0 && (
        <div className="overview-empty">
          <div className="empty-symbol">
            <Boxes />
          </div>
          <div>
            <h3>A clean slate, ready for bytes.</h3>
            <p>
              Create your first key, or load a small dataset below to explore
              the engine.
            </p>
          </div>
          <Button asChild>
            <a href="#explorer">
              <Plus />
              Open Key Explorer
            </a>
          </Button>
        </div>
      )}
      <div className="overview-columns">
        <section className="flat-section">
          <div className="section-label">
            <HardDrive className="size-4" />
            <h3>Storage allocation</h3>
          </div>
          <div
            className="allocation-bar"
            role="img"
            aria-label={
              share === null
                ? "No log data"
                : `${share.toFixed(1)} percent live payload`
            }
          >
            <div style={{ width: `${share ?? 0}%` }} />
          </div>
          <div className="allocation-legend">
            <span>
              <i className="legend-swatch live" />
              Live payload <b>{stats ? size(stats.live_bytes) : "—"}</b>
            </span>
            <span>
              <i className="legend-swatch history" />
              Headers & history{" "}
              <b>{stats ? size(stats.log_bytes - stats.live_bytes) : "—"}</b>
            </span>
          </div>
          <p className="fine-print">
            The gap includes live record headers. It is not all reclaimable
            space. Compaction reports the actual difference.
          </p>
          <Button asChild variant="outline" size="sm">
            <a href="#storage">
              Inspect the log
              <ArrowRight />
            </a>
          </Button>
        </section>
        <section className="flat-section">
          <div className="section-label">
            <Settings2 className="size-4" />
            <h3>Engine configuration</h3>
          </div>
          <dl className="config-list">
            <div>
              <dt>API endpoint</dt>
              <dd className="font-mono">{location.origin}/api</dd>
            </div>
            <div>
              <dt>Record payload limit</dt>
              <dd>1 MiB combined</dd>
            </div>
            <div>
              <dt>Write acknowledgment</dt>
              <dd>Append → fsync → index</dd>
            </div>
            <div>
              <dt>Ownership</dt>
              <dd>One process per directory</dd>
            </div>
            <div>
              <dt>Database directory</dt>
              <dd>Configured in server terminal</dd>
            </div>
          </dl>
        </section>
      </div>
      <section className="samples-section">
        <div className="section-intro">
          <div>
            <h3>Explore with sample data</h3>
            <p>
              Optional records in your active database. Same engine, different
              use cases.
            </p>
          </div>
          <span className="quiet-label">3 records per dataset</span>
        </div>
        <div className="sample-grid">
          {samples.map((s) => (
            <button
              key={s.id}
              className="sample-option"
              disabled={dataset !== null}
              onClick={() => void load(s.id)}
            >
              <s.icon className="size-4" />
              <span>
                <strong>{dataset === s.id ? "Loading…" : s.name}</strong>
                <small>{s.detail}</small>
              </span>
              <Plus className="size-3.5 ml-auto" />
            </button>
          ))}
        </div>
        <p className="fine-print">
          Namespaced under <code>sample:</code>. Confirmation required. Existing
          keys are never overwritten.
        </p>
      </section>
      <div className="workflow-link">
        <span>Understand why writes survive a process restart.</span>
        <Button asChild variant="ghost" size="sm">
          <a href="#architecture">
            Explore the architecture
            <ArrowRight />
          </a>
        </Button>
      </div>
    </div>
  );
}
