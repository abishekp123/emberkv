import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  Braces,
  ChevronLeft,
  ChevronRight,
  ChevronsLeft,
  FileCode2,
  Hash,
  Loader2,
  Pencil,
  Plus,
  Save,
  Search,
  Trash2,
  X,
} from "lucide-react";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Textarea } from "@/components/ui/textarea";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { Skeleton } from "@/components/ui/skeleton";
import {
  ResizableHandle,
  ResizablePanel,
  ResizablePanelGroup,
} from "@/components/ui/resizable";
import {
  CopyButton,
  EncodingSelect,
  ErrorNotice,
  IconButton,
  JsonCode,
  RefreshButton,
  useConfirm,
} from "@/components/workbench";
import {
  api,
  errorMessage,
  size,
  type BlobData,
  type KeyPage,
  type RecordData,
} from "@/lib/api";
import {
  decode,
  encode,
  formatJSONText,
  keyLabel,
  preferred,
  type Encoding,
} from "@/lib/bytes";

export function Explorer({
  active,
  initialPrefix,
  refreshStats,
}: {
  active: boolean;
  initialPrefix: string | null;
  refreshStats: () => Promise<unknown>;
}) {
  const confirm = useConfirm();
  const [query, setQuery] = useState(initialPrefix ?? ""),
    [queryEncoding, setQueryEncoding] = useState<Encoding>("text");
  const [filter, setFilter] = useState<BlobData>({
      encoding: "text",
      data: initialPrefix ?? "",
    }),
    [cursor, setCursor] = useState(""),
    [history, setHistory] = useState<string[]>([]);
  const [page, setPage] = useState<KeyPage>({ records: [], next_after: "" }),
    [loading, setLoading] = useState(false),
    [listError, setListError] = useState(""),
    [revision, setRevision] = useState(0);
  const [record, setRecord] = useState<RecordData | null>(null),
    [creating, setCreating] = useState(false),
    [editing, setEditing] = useState(false),
    [reading, setReading] = useState(false),
    [busy, setBusy] = useState(false);
  const [key, setKey] = useState(""),
    [keyEncoding, setKeyEncoding] = useState<Encoding>("text"),
    [value, setValue] = useState(""),
    [valueEncoding, setValueEncoding] = useState<Encoding>("text"),
    [error, setError] = useState("");
  const sequence = useRef(0),
    [narrow, setNarrow] = useState(
      window.matchMedia("(max-width: 950px)").matches,
    );
  useEffect(() => {
    const media = window.matchMedia("(max-width: 950px)");
    const change = () => setNarrow(media.matches);
    media.addEventListener("change", change);
    return () => media.removeEventListener("change", change);
  }, []);
  useEffect(() => {
    if (initialPrefix === null) return;
    setQuery(initialPrefix);
    setQueryEncoding("text");
    setFilter({ encoding: "text", data: initialPrefix ?? "" });
    setCursor("");
    setHistory([]);
  }, [initialPrefix]);
  useEffect(() => {
    if (!active) return;
    const controller = new AbortController();
    setLoading(true);
    setListError("");
    api<KeyPage>(
      "scan",
      { prefix: filter, after: cursor, limit: 20 },
      controller.signal,
    )
      .then(setPage)
      .catch((e) => {
        if (!controller.signal.aborted) setListError(errorMessage(e));
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false);
      });
    return () => controller.abort();
  }, [active, filter, cursor, revision]);
  const dirty = useMemo(() => {
    if (!editing) return false;
    if (creating) return key !== "" || value !== "";
    try {
      return (
        encode(decode(value, valueEncoding), "base64") !== record?.value.data
      );
    } catch {
      return true;
    }
  }, [editing, creating, key, value, valueEncoding, record]);
  useEffect(() => {
    if (!dirty) return;
    const warn = (event: BeforeUnloadEvent) => event.preventDefault();
    window.addEventListener("beforeunload", warn);
    return () => window.removeEventListener("beforeunload", warn);
  }, [dirty]);
  const reload = () => setRevision((r) => r + 1);
  async function mayDiscard() {
    return (
      !dirty ||
      (await confirm({
        title: "Discard unsaved changes?",
        description:
          "The draft in the value editor has not been saved to the database.",
        action: "Discard draft",
        destructive: true,
      }))
    );
  }
  function adopt(data: RecordData) {
    const kb = decode(data.key.data, "base64"),
      vb = decode(data.value.data, "base64"),
      ke = preferred(kb) === "hex" ? "hex" : "text",
      ve = preferred(vb);
    setRecord(data);
    setCreating(false);
    setEditing(false);
    setKeyEncoding(ke);
    setKey(encode(kb, ke));
    setValueEncoding(ve);
    setValue(encode(vb, ve));
    setError("");
  }
  async function open(key: BlobData) {
    if (busy || !(await mayDiscard())) return;
    const seq = ++sequence.current;
    setReading(true);
    setError("");
    try {
      const result = await api<RecordData>("read", { key });
      if (seq === sequence.current) adopt(result);
    } catch (e) {
      if (seq === sequence.current) setError(errorMessage(e));
    } finally {
      if (seq === sequence.current) setReading(false);
    }
  }
  async function create() {
    if (busy || !(await mayDiscard())) return;
    ++sequence.current;
    setReading(false);
    setCreating(true);
    setRecord(null);
    setEditing(true);
    setKey("");
    setValue("");
    setKeyEncoding("text");
    setValueEncoding("text");
    setError("");
  }
  function changeValueEncoding(next: Encoding) {
    try {
      const converted = encode(decode(value, valueEncoding), next);
      setValue(converted);
      setValueEncoding(next);
      setError("");
    } catch (e) {
      setError(`Cannot switch representation: ${errorMessage(e)}`);
    }
  }
  function changeKeyEncoding(next: Encoding) {
    try {
      setKey(encode(decode(key, keyEncoding), next));
      setKeyEncoding(next);
      setError("");
    } catch (e) {
      setError(errorMessage(e));
    }
  }
  async function save() {
    setError("");
    const selected = record;
    try {
      const keyData = selected?.key ?? { encoding: keyEncoding, data: key },
        valueData = { encoding: valueEncoding, data: value };
      const kb = decode(keyData.data, keyData.encoding),
        vb = decode(value, valueEncoding);
      if (!kb.length) throw new Error("A key must contain at least one byte.");
      if (kb.length + vb.length > 1048576)
        throw new Error("Combined key and value exceed 1 MiB.");
      setBusy(true);
      const seq = ++sequence.current;
      const result = await api<RecordData>("write", {
        key: keyData,
        value: valueData,
        mode: creating ? "create" : "replace",
      });
      if (seq === sequence.current) adopt(result);
      toast.success(
        creating ? "Record created and synced" : "Value replaced and synced",
      );
      reload();
      await refreshStats();
    } catch (e) {
      setError(errorMessage(e));
    } finally {
      setBusy(false);
    }
  }
  async function remove() {
    if (!record) return;
    const selected = record;
    if (
      !(await confirm({
        title: "Delete this record?",
        description: `A tombstone will be appended for ${keyLabel(selected.key.data)}. The key will no longer be accessible. This cannot be undone in Studio.`,
        action: "Delete record",
        destructive: true,
      }))
    )
      return;
    setBusy(true);
    setError("");
    try {
      await api("delete", { key: selected.key, confirm: true });
      ++sequence.current;
      setRecord(null);
      setCreating(false);
      setEditing(false);
      setValue("");
      setKey("");
      reload();
      await refreshStats();
      toast.success("Record deleted and tombstone synced");
    } catch (e) {
      setError(errorMessage(e));
    } finally {
      setBusy(false);
    }
  }
  function applyPrefix() {
    try {
      decode(query, queryEncoding);
      setCursor("");
      setHistory([]);
      setFilter({ encoding: queryEncoding, data: query });
    } catch (e) {
      setListError(errorMessage(e));
    }
  }
  const pretty = useMemo(() => {
    if (valueEncoding !== "json" || editing) return null;
    try {
      return formatJSONText(value);
    } catch {
      return null;
    }
  }, [value, valueEncoding, editing]);
  const noSelection = !record && !creating;
  const cancelEdit = useCallback(() => {
    if (record) adopt(record);
    else {
      setCreating(false);
      setEditing(false);
    }
  }, [record]);
  return (
    <div className="explorer-page">
      <div className="page-toolbar">
        <div className="toolbar-caption">
          <Braces className="size-4" />
          <span>Keys & values</span>
          <span className="quiet-label">Schema-free storage</span>
        </div>
        <Button onClick={() => void create()} disabled={busy || reading}>
          <Plus />
          Create record
        </Button>
      </div>
      <ResizablePanelGroup
        orientation={narrow ? "vertical" : "horizontal"}
        className="explorer-panels"
      >
        <ResizablePanel defaultSize="46%" minSize={narrow ? "230px" : "30%"}>
          <section className="key-pane" aria-label="Key list">
            <form
              className="key-search"
              onSubmit={(event) => {
                event.preventDefault();
                applyPrefix();
              }}
            >
              <div className="search-input">
                <Search className="size-3.5" />
                <Input
                  aria-label="Key or prefix"
                  placeholder="Filter by prefix, or look up a key…"
                  value={query}
                  onChange={(e) => setQuery(e.target.value)}
                  spellCheck={false}
                />
              </div>
              <div className="search-actions">
                <EncodingSelect
                  label="Search encoding"
                  value={queryEncoding}
                  onChange={setQueryEncoding}
                  json={false}
                />
                <Button
                  type="submit"
                  variant="secondary"
                  size="sm"
                  disabled={loading}
                >
                  Filter prefix
                </Button>
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  disabled={reading || busy || !query}
                  onClick={() =>
                    void open({ encoding: queryEncoding, data: query })
                  }
                >
                  Exact lookup
                </Button>
                <RefreshButton
                  busy={loading}
                  onClick={reload}
                  label="Refresh keys"
                />
              </div>
            </form>
            {listError && <ErrorNotice message={listError} retry={reload} />}
            <div className="key-table-region" aria-busy={loading}>
              <Table className="key-table">
                <TableHeader>
                  <TableRow>
                    <TableHead className="w-full">Key</TableHead>
                    <TableHead className="text-right">Value size</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {loading && page.records.length === 0
                    ? Array.from({ length: 7 }, (_, i) => (
                        <TableRow key={i}>
                          <TableCell>
                            <Skeleton className="h-3 w-3/4" />
                          </TableCell>
                          <TableCell>
                            <Skeleton className="h-3 w-10" />
                          </TableCell>
                        </TableRow>
                      ))
                    : page.records.map((row) => (
                        <TableRow
                          key={row.key.data}
                          data-state={
                            record?.key.data === row.key.data
                              ? "selected"
                              : undefined
                          }
                        >
                          <TableCell>
                            <button
                              className="record-link"
                              onClick={() => void open(row.key)}
                              disabled={busy || reading}
                              aria-label={`Open ${keyLabel(row.key.data)}`}
                            >
                              <Hash className="size-3.5 shrink-0" />
                              <span>{keyLabel(row.key.data)}</span>
                              <ChevronRight className="key-chevron size-3" />
                            </button>
                          </TableCell>
                          <TableCell className="text-right font-mono text-muted-foreground">
                            {size(row.value_bytes)}
                          </TableCell>
                        </TableRow>
                      ))}
                </TableBody>
              </Table>
              {!loading && !listError && page.records.length === 0 && (
                <div className="empty-state">
                  <Braces />
                  <h2>
                    {filter.data
                      ? "No matching keys"
                      : "Your database is empty"}
                  </h2>
                  <p>
                    {filter.data
                      ? "Try a different prefix or an exact lookup."
                      : "Create a record, or load an optional sample dataset from Overview."}
                  </p>
                  <Button
                    variant="outline"
                    size="sm"
                    onClick={() => void create()}
                  >
                    <Plus />
                    Create record
                  </Button>
                </div>
              )}
            </div>
            <div className="pagination-bar">
              <span>
                {loading ? "Refreshing…" : `${page.records.length} records`}
                <span className="hidden xl:inline"> · bytewise order</span>
              </span>
              <div>
                <IconButton
                  label="First page"
                  disabled={loading || !cursor}
                  onClick={() => {
                    setCursor("");
                    setHistory([]);
                  }}
                >
                  <ChevronsLeft />
                </IconButton>
                <IconButton
                  label="Previous page"
                  disabled={loading || history.length === 0}
                  onClick={() => {
                    setCursor(history.at(-1) ?? "");
                    setHistory((h) => h.slice(0, -1));
                  }}
                >
                  <ChevronLeft />
                </IconButton>
                <span className="page-number">{history.length + 1}</span>
                <IconButton
                  label="Next page"
                  disabled={loading || !!listError || !page.next_after}
                  onClick={() => {
                    setHistory((h) => [...h, cursor]);
                    setCursor(page.next_after);
                  }}
                >
                  <ChevronRight />
                </IconButton>
              </div>
            </div>
          </section>
        </ResizablePanel>
        <ResizableHandle
          withHandle
          aria-label="Resize key list and value inspector"
        />
        <ResizablePanel defaultSize="54%" minSize={narrow ? "350px" : "35%"}>
          <section className="value-pane" aria-label="Value inspector">
            <div className="pane-heading">
              <FileCode2 className="size-4" />
              <h2>{creating ? "New record" : "Value inspector"}</h2>
              {dirty && <span className="draft-indicator">Unsaved</span>}
              <div className="ml-auto flex gap-1">
                {record && (
                  <>
                    <CopyButton
                      text={key}
                      label={`Copy key as ${keyEncoding}`}
                    />
                    <IconButton
                      label="Delete record"
                      disabled={busy || reading}
                      onClick={() => void remove()}
                    >
                      <Trash2 />
                    </IconButton>
                  </>
                )}
              </div>
            </div>
            {error && (
              <div className="editor-error">
                <ErrorNotice message={error} />
                <IconButton
                  label="Clear validation message"
                  onClick={() => setError("")}
                >
                  <X />
                </IconButton>
              </div>
            )}
            {reading ? (
              <div className="p-5 space-y-5">
                <Skeleton className="h-8 w-3/4" />
                <Skeleton className="h-60 w-full" />
              </div>
            ) : noSelection ? (
              <div className="empty-state inspector-empty">
                <FileCode2 />
                <h2>Select a key to inspect</h2>
                <p>
                  Browse the index on the left. View the same bytes as text,
                  JSON, hex, or base64.
                </p>
                <div className="empty-shortcuts">
                  <span>
                    <kbd>↵</kbd> Open focused key
                  </span>
                  <span>
                    <kbd>⌘ B</kbd> Toggle sidebar
                  </span>
                </div>
              </div>
            ) : (
              <>
                <div className="key-field">
                  <label htmlFor="record-key">
                    {creating ? "KEY" : "SELECTED KEY"}
                  </label>
                  <div className="flex items-center gap-2">
                    <Input
                      id="record-key"
                      value={key}
                      onChange={(e) => setKey(e.target.value)}
                      readOnly={!creating}
                      disabled={busy}
                      placeholder="user:1001"
                      spellCheck={false}
                      className="font-mono"
                    />
                    <EncodingSelect
                      label="Key encoding"
                      value={keyEncoding}
                      onChange={changeKeyEncoding}
                      json={false}
                      disabled={busy}
                    />
                  </div>
                </div>
                <Tabs className="value-tabs" value={valueEncoding} onValueChange={(e) => changeValueEncoding(e as Encoding)}>
                <div className="value-toolbar">
                    <TabsList variant="line" aria-label="Value representation">
                      {(["text", "json", "hex", "base64"] as Encoding[]).map(
                        (e) => (
                          <TabsTrigger key={e} value={e} disabled={busy}>
                            {e === "json"
                              ? "JSON"
                              : e === "base64"
                                ? "Base64"
                                : e === "hex"
                                  ? "Hex"
                                  : "Text"}
                          </TabsTrigger>
                        ),
                      )}
                    </TabsList>
                  <div className="ml-auto flex gap-1">
                    <CopyButton
                      text={value}
                      label={`Copy value as ${valueEncoding}`}
                    />
                    {!editing && (
                      <Button
                        size="sm"
                        variant="outline"
                        disabled={busy}
                        onClick={() => setEditing(true)}
                      >
                        <Pencil />
                        Edit
                      </Button>
                    )}
                  </div>
                </div>
                <TabsContent value={valueEncoding} className="value-content">
                  {pretty !== null ? (
                    <pre
                      className="code-view"
                      tabIndex={0}
                      aria-label="JSON value"
                    >
                      <JsonCode text={pretty} />
                    </pre>
                  ) : (
                    <Textarea
                      aria-label="Record value"
                      className="value-textarea"
                      value={value}
                      onChange={(e) => setValue(e.target.value)}
                      readOnly={!editing}
                      disabled={busy}
                      placeholder="Values can be empty. No schema required."
                      spellCheck={false}
                    />
                  )}
                </TabsContent></Tabs>
                <div className="record-meta">
                  <span>
                    {record
                      ? `${record.key_bytes.toLocaleString()} key bytes · ${record.value_bytes.toLocaleString()} value bytes`
                      : "Combined key + value limit: 1 MiB"}
                  </span>
                  <span>{editing ? "Editing" : "Read only"}</span>
                </div>
                {editing && (
                  <div className="save-bar">
                    <p>
                      {creating
                        ? "New keys only. Existing keys are never overwritten."
                        : "Saving replaces the entire value. Concurrent edits are last-writer-wins."}
                    </p>
                    <div className="flex flex-wrap gap-2">
                      {valueEncoding === "json" && (
                        <Button
                          variant="ghost"
                          size="sm"
                          disabled={busy}
                          onClick={() => {
                            try {
                              setValue(formatJSONText(value));
                              setError("");
                            } catch (e) {
                              setError(errorMessage(e));
                            }
                          }}
                        >
                          Format JSON
                        </Button>
                      )}
                      <div className="ml-auto flex gap-2">
                        <Button
                          variant="outline"
                          disabled={busy}
                          onClick={() => {
                            void mayDiscard().then((ok) => {
                              if (ok) cancelEdit();
                            });
                          }}
                        >
                          Cancel
                        </Button>
                        <Button
                          disabled={busy || (!creating && !dirty)}
                          onClick={() => void save()}
                        >
                          {busy ? (
                            <Loader2 className="animate-spin" />
                          ) : (
                            <Save />
                          )}
                          {busy
                            ? "Saving…"
                            : creating
                              ? "Create record"
                              : "Save changes"}
                        </Button>
                      </div>
                    </div>
                  </div>
                )}
              </>
            )}
          </section>
        </ResizablePanel>
      </ResizablePanelGroup>
    </div>
  );
}
