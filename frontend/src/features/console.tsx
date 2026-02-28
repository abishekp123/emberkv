import { useEffect, useRef, useState } from "react";
import {
  ArrowUp,
  Check,
  CircleHelp,
  Copy,
  Loader2,
  TerminalSquare,
  Trash2,
} from "lucide-react";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from "@/components/ui/dialog";
import { CopyButton, JsonCode, useConfirm } from "@/components/workbench";
import { api, ApiError, errorMessage } from "@/lib/api";
interface Output {
  id: number;
  command: string;
  text: string;
  error: boolean;
  json: boolean;
}
export function Console({
  active,
  refreshStats,
}: {
  active: boolean;
  refreshStats: () => Promise<unknown>;
}) {
  const confirm = useConfirm(),
    [input, setInput] = useState(""),
    [busy, setBusy] = useState(false),
    [entries, setEntries] = useState<Output[]>([]),
    [help, setHelp] = useState(""),
    [helpError, setHelpError] = useState("");
  const history = useRef<string[]>([]),
    historyIndex = useRef(0),
    draft = useRef(""),
    nextId = useRef(0),
    end = useRef<HTMLDivElement>(null),
    inputRef = useRef<HTMLInputElement>(null);
  useEffect(() => {
    if (!active || help) return;
    const c = new AbortController();
    api<{ help: string }>("console", { command: "HELP" }, c.signal)
      .then((r) => {
        setHelp(r.help);
        setHelpError("");
      })
      .catch((e) => {
        if (!c.signal.aborted) setHelpError(errorMessage(e));
      });
    return () => c.abort();
  }, [active, help]);
  useEffect(() => {
    if (active) end.current?.scrollIntoView({ block: "nearest" });
  }, [entries, active]);
  function output(command: string, result: unknown, isError = false) {
    const value = result as { help?: string };
    let text =
      typeof result === "string"
        ? result
        : (value?.help ?? JSON.stringify(result, null, 2));
    const truncated = text.length > 65536;
    if (truncated)
      text =
        text.slice(0, 65536) +
        "\n[Output truncated at 65,536 characters. Open Key Explorer for the full value.]";
    setEntries((old) => [
      ...old.slice(-99),
      {
        id: ++nextId.current,
        command:
          command.length > 4096
            ? command.slice(0, 4096) + "… [command display truncated]"
            : command,
        text,
        error: isError,
        json:
          !isError && !truncated && typeof result !== "string" && !value?.help,
      },
    ]);
  }
  async function run() {
    const command = input.trim();
    if (!command || busy) return;
    setInput("");
    setBusy(true);
    history.current.push(command);
    while (
      history.current.length > 100 ||
      history.current.reduce((n, s) => n + s.length, 0) > 262144
    )
      history.current.shift();
    historyIndex.current = history.current.length;
    draft.current = "";
    try {
      let result;
      try {
        result = await api<{ clear?: boolean }>("console", { command });
      } catch (e) {
        if (!(e instanceof ApiError) || e.code !== "confirmation_required")
          throw e;
        if (
          !(await confirm({
            title: "Confirm console operation",
            description: e.message,
            action: "Execute command",
            destructive: command.toUpperCase().startsWith("DELETE"),
          }))
        ) {
          output(command, "Cancelled. No operation performed.");
          return;
        }
        result = await api<{ clear?: boolean }>("console", {
          command,
          confirm: true,
        });
      }
      if (result.clear) setEntries([]);
      else output(command, result);
      await refreshStats();
    } catch (e) {
      output(command, errorMessage(e), true);
    } finally {
      setBusy(false);
      inputRef.current?.focus();
    }
  }
  function navigateHistory(event: React.KeyboardEvent<HTMLInputElement>) {
    if (event.ctrlKey && event.key.toLowerCase() === "l") {
      event.preventDefault();
      setEntries([]);
      return;
    }
    if (event.key !== "ArrowUp" && event.key !== "ArrowDown") return;
    event.preventDefault();
    if (historyIndex.current === history.current.length) draft.current = input;
    historyIndex.current = Math.max(
      0,
      Math.min(
        history.current.length,
        historyIndex.current + (event.key === "ArrowUp" ? -1 : 1),
      ),
    );
    setInput(
      historyIndex.current === history.current.length
        ? draft.current
        : history.current[historyIndex.current],
    );
  }
  return (
    <div className="console-page">
      <div className="page-toolbar">
        <div className="toolbar-caption">
          <TerminalSquare className="size-4" />
          <span>Command session</span>
          <span className="quiet-label">Connected to the active database</span>
        </div>
        <div className="flex gap-1">
          <Dialog>
            <DialogTrigger asChild>
              <Button variant="ghost" size="sm">
                <CircleHelp />
                Reference
              </Button>
            </DialogTrigger>
            <DialogContent className="sm:max-w-2xl">
              <DialogHeader>
                <DialogTitle>Command reference</DialogTitle>
                <DialogDescription>
                  Explicit grammar, real storage operations. No shell
                  evaluation.
                </DialogDescription>
              </DialogHeader>
              <pre className="reference-code">
                {help || helpError || "Loading command reference…"}
              </pre>
            </DialogContent>
          </Dialog>
          <Button
            variant="ghost"
            size="sm"
            disabled={entries.length === 0}
            onClick={() =>
              navigator.clipboard
                .writeText(
                  entries.map((e) => `> ${e.command}\n${e.text}`).join("\n\n"),
                )
                .then(() => toast.success("Session copied"))
                .catch(() => toast.error("Clipboard permission denied"))
            }
          >
            <Copy />
            Copy session
          </Button>
          <Button variant="ghost" size="sm" onClick={() => setEntries([])}>
            <Trash2 />
            Clear
          </Button>
        </div>
      </div>
      <div
        className="terminal-output"
        role="log"
        aria-label="Command output"
        aria-live="polite"
      >
        <div className="terminal-welcome">
          <span className="terminal-mark">emberkv</span>
          <span>Interactive command session</span>
          <p>
            <code>SET</code> replaces existing values. <code>DELETE</code> and{" "}
            <code>COMPACT</code> require confirmation.
          </p>
        </div>
        {entries.length === 0 && (
          <div className="command-examples">
            <span>Start with a command</span>
            {["STATS", "SCAN", "HELP"].map((command) => (
              <Button
                key={command}
                variant="outline"
                size="sm"
                onClick={() => {
                  setInput(command);
                  inputRef.current?.focus();
                }}
              >
                {command}
                <ArrowUp className="size-3 rotate-45" />
              </Button>
            ))}
          </div>
        )}
        {entries.map((entry) => (
          <article
            className={`terminal-entry ${entry.error ? "failed" : ""}`}
            key={entry.id}
          >
            <div className="terminal-command">
              <span className="prompt-marker">❯</span>
              <code>{entry.command}</code>
              <span className="ml-auto">
                {entry.error ? "ERROR" : <Check className="size-3" />}
              </span>
              <CopyButton text={entry.text} label="Copy command output" />
            </div>
            <pre>
              {entry.json ? <JsonCode text={entry.text} /> : entry.text}
            </pre>
          </article>
        ))}
        {busy && (
          <div className="terminal-pending">
            <Loader2 className="size-3 animate-spin" />
            Waiting for the database…
          </div>
        )}
        <div ref={end} />
      </div>
      <form
        className="command-input-bar"
        onSubmit={(e) => {
          e.preventDefault();
          void run();
        }}
      >
        <label htmlFor="command-input" className="prompt-marker">
          ❯<span className="sr-only">Command</span>
        </label>
        <Input
          ref={inputRef}
          id="command-input"
          aria-label="Command"
          value={input}
          onChange={(e) => setInput(e.target.value)}
          onKeyDown={navigateHistory}
          placeholder='SET user:1001 "hello"'
          spellCheck={false}
          autoComplete="off"
        />
        <Button disabled={busy || !input.trim()} type="submit">
          {busy ? <Loader2 className="animate-spin" /> : <ArrowUp />}Run
        </Button>
      </form>
      <div className="console-footer">
        <span>
          <kbd>↑</kbd>
          <kbd>↓</kbd> history{" "}
          <span className="ml-3">
            <kbd>Ctrl L</kbd> clear output
          </span>
        </span>
        <span>History stays in this page · no shell execution</span>
      </div>
    </div>
  );
}
