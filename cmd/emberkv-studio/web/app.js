"use strict";
const $ = (id) => document.getElementById(id);
const codec = EmberCodec;
const state = {
  view: "",
  selected: null,
  cursor: "",
  cursors: [],
  next: "",
  prefix: { encoding: "text", data: "" },
  logNext: -1,
  logOffset: 0,
  logVersion: 0,
  history: [],
  historyIndex: 0,
  draft: "",
  keyEncoding: "text",
  valueEncoding: "text",
  listVersion: 0,
  selectVersion: 0,
};
const sections = {
  overview: "Overview",
  explorer: "Key Explorer",
  storage: "Storage Inspector",
  console: "Developer Console",
  learning: "Architecture",
};
function message(text, error = false) {
  $("notice-text").textContent = text;
  $("notice").classList.toggle("error", error);
  $("notice").hidden = false;
}
function validation(text) {
  $("validation").textContent = text;
  $("validation").hidden = !text;
}
function clearMessages() {
  $("notice").hidden = true;
  validation("");
}
async function api(operation, data) {
  let response;
  try {
    response = await fetch(
      "/api/" + operation,
      data === undefined
        ? {}
        : {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify(data),
          },
    );
  } catch {
    $("connection").textContent = "Server unreachable";
    $("status-dot").classList.add("offline");
    throw new Error(
      "Cannot reach Studio. Keep the server running and check its terminal output.",
    );
  }
  const result = await response.json();
  if (!response.ok) {
    if (response.status >= 500) {
      $("connection").textContent = "Storage unavailable";
      $("status-dot").classList.add("offline");
    }
    const error = new Error(result.error?.message || "Request failed");
    error.code = result.error?.code;
    throw error;
  }
  $("connection").textContent = "Connected · local";
  $("status-dot").classList.remove("offline");
  return result.data;
}
async function busy(button, label, action) {
  const old = button.textContent;
  button.disabled = true;
  button.textContent = label;
  try {
    return await action();
  } catch (error) {
    message(error.message, true);
  } finally {
    button.disabled = false;
    button.textContent = old;
  }
}
function confirmAction(title, text) {
  const dialog = $("confirm-dialog");
  if (dialog.open) return Promise.resolve(false);
  $("confirm-title").textContent = title;
  $("confirm-message").textContent = text;
  dialog.returnValue = "";
  return new Promise((resolve) => {
    dialog.addEventListener(
      "close",
      () => resolve(dialog.returnValue === "confirm"),
      { once: true },
    );
    dialog.showModal();
    dialog.querySelector('button[value="cancel"]').focus();
  });
}
function bytes(n) {
  return n.toLocaleString() + " B";
}
function metric(n) {
  if (n < 1024) return n + " B";
  if (n < 1048576) return (n / 1024).toFixed(1) + " KiB";
  return (n / 1048576).toFixed(2) + " MiB";
}
async function refreshStats() {
  const stats = await api("stats");
  $("metric-keys").textContent = stats.live_keys.toLocaleString();
  $("metric-live").textContent = metric(stats.live_bytes);
  $("metric-live").title = bytes(stats.live_bytes);
  $("metric-log").textContent = metric(stats.log_bytes);
  $("metric-log").title = bytes(stats.log_bytes);
  $("metric-extra").textContent = metric(stats.log_bytes - stats.live_bytes);
  $("storage-physical").textContent = bytes(stats.log_bytes);
  $("storage-logical").textContent = bytes(stats.live_bytes);
  return stats;
}
async function navigate() {
  const name = location.hash.slice(1);
  state.view = sections[name] ? name : "overview";
  document.querySelectorAll(".view").forEach((v) => {
    v.hidden = v.id !== state.view;
  });
  document.querySelectorAll("nav a").forEach((a) => {
    if (a.dataset.view === state.view) a.setAttribute("aria-current", "page");
    else a.removeAttribute("aria-current");
  });
  $("section-name").textContent = sections[state.view];
  document.title = sections[state.view] + " · EmberKV Studio";
  try {
    await refreshStats();
    if (state.view === "explorer") await loadKeys();
    if (state.view === "storage") await loadLog(0);
    if (state.view === "console") {
      $("command-input").focus();
      if (!$("command-help").textContent)
        $("command-help").textContent = (
          await api("console", { command: "HELP" })
        ).help;
    }
  } catch (error) {
    message(error.message, true);
  }
}
function keyLabel(base64) {
  const data = codec.decode(base64, "base64");
  return codec.preview(data.subarray(0, 96)) + (data.length > 96 ? "…" : "");
}
function cell(row, text, className) {
  const td = document.createElement("td");
  td.textContent = text;
  if (className) td.className = className;
  row.append(td);
  return td;
}
async function loadKeys() {
  const version = ++state.listVersion;
  $("key-count").textContent = "Loading…";
  let page;
  try {
    page = await api("scan", {
      prefix: state.prefix,
      after: state.cursor,
      limit: 20,
    });
  } catch (error) {
    if (version !== state.listVersion) return;
    $("key-count").textContent =
      "Refresh failed · displayed records may be stale";
    state.next = "";
    $("keys-next").disabled = true;
    throw error;
  }
  if (version !== state.listVersion) return;
  state.next = page.next_after;
  $("key-rows").replaceChildren();
  for (const record of page.records) {
    const tr = document.createElement("tr");
    tr.dataset.key = record.key.data;
    tr.classList.toggle("selected", state.selected?.data === record.key.data);
    const td = document.createElement("td");
    const button = document.createElement("button");
    button.className = "key-link";
    button.textContent = keyLabel(record.key.data);
    button.title = "Open record · key is " + bytes(record.key_bytes);
    button.addEventListener("click", () =>
      openRecord(record.key).catch((e) => message(e.message, true)),
    );
    td.append(button);
    tr.append(td);
    cell(tr, record.key_bytes.toLocaleString(), "numeric");
    cell(tr, record.value_bytes.toLocaleString(), "numeric");
    $("key-rows").append(tr);
  }
  $("keys-empty").hidden = page.records.length !== 0;
  $("key-count").textContent =
    page.records.length + " records on page " + (state.cursors.length + 1);
  $("keys-prev").disabled = !state.cursors.length;
  $("keys-first").disabled = !state.cursor;
  $("keys-next").disabled = !state.next;
}
function updateEditorMode() {
  const editing = !!state.selected;
  $("editor-heading").textContent = editing
    ? "Record inspector"
    : "Create record";
  $("editor-mode").textContent = editing ? "REPLACE VALUE" : "NEW KEY";
  $("record-key").readOnly = editing;
  $("key-encoding").disabled = editing;
  $("delete-record").disabled = !editing;
  $("edit-warning").hidden = !editing;
  $("save-record").textContent = editing ? "Replace value" : "Create record";
}
function showJSON(value) {
  try {
    const text = codec.encode(value, "text");
    JSON.parse(text);
    $("json-inspector").textContent = formatJSONText(text);
  } catch {
    $("json-inspector").textContent =
      "This value is not valid UTF-8 JSON. Choose hex or base64 to inspect its bytes.";
  }
}
// Pretty-print lexical tokens, preserving numbers (including >2^53) and string escapes.
function formatJSONText(text) {
  JSON.parse(text);
  let out = "",
    indent = 0,
    inString = false,
    escaped = false;
  for (let i = 0; i < text.length; i++) {
    const c = text[i];
    if (inString) {
      out += c;
      if (escaped) escaped = false;
      else if (c === "\\") escaped = true;
      else if (c === '"') inString = false;
      continue;
    }
    if (c === '"') {
      inString = true;
      out += c;
    } else if (/\s/.test(c)) continue;
    else if (c === "{" || c === "[") {
      out += c;
      indent++;
      if (text.slice(i + 1).trimStart()[0] !== (c === "{" ? "}" : "]"))
        out += "\n" + "  ".repeat(indent);
    } else if (c === "}" || c === "]") {
      indent--;
      if (!/[{[]$/.test(out)) out += "\n" + "  ".repeat(indent);
      out += c;
    } else if (c === ",") out += ",\n" + "  ".repeat(indent);
    else if (c === ":") out += ": ";
    else out += c;
  }
  return out;
}
function setField(id, select, data, encoding) {
  $(id).value = codec.encode(data, encoding);
  $(select).value = encoding;
}
async function openRecord(key) {
  const version = ++state.selectVersion;
  const record = await api("read", { key });
  if (version !== state.selectVersion) return;
  const keyBytes = codec.decode(record.key.data, "base64"),
    valueBytes = codec.decode(record.value.data, "base64");
  state.selected = record.key;
  state.keyEncoding = codec.preferred(keyBytes) === "hex" ? "hex" : "text";
  state.valueEncoding = codec.preferred(valueBytes);
  setField("record-key", "key-encoding", keyBytes, state.keyEncoding);
  setField("record-value", "value-encoding", valueBytes, state.valueEncoding);
  $("record-sizes").textContent =
    record.key_bytes + " key bytes · " + record.value_bytes + " value bytes";
  validation("");
  updateEditorMode();
  showJSON(valueBytes);
  document
    .querySelectorAll("#key-rows tr")
    .forEach((tr) =>
      tr.classList.toggle("selected", tr.dataset.key === record.key.data),
    );
}
function newRecord() {
  ++state.selectVersion;
  state.selected = null;
  state.keyEncoding = "text";
  state.valueEncoding = "text";
  $("record-key").value = "";
  $("record-value").value = "";
  $("key-encoding").value = "text";
  $("value-encoding").value = "text";
  $("record-sizes").textContent = "Combined key + value limit: 1 MiB";
  $("json-inspector").textContent = "Select a JSON value to inspect it.";
  clearMessages();
  updateEditorMode();
  $("record-key").focus();
}
function switchEncoding(kind) {
  const select = $(kind + "-encoding"),
    field = $("record-" + kind),
    old = state[kind + "Encoding"];
  try {
    const data = codec.decode(field.value, old);
    field.value = codec.encode(data, select.value);
    state[kind + "Encoding"] = select.value;
    validation("");
  } catch (error) {
    select.value = old;
    validation("Cannot switch representation: " + error.message);
  }
}
async function saveRecord(event) {
  event.preventDefault();
  validation("");
  try {
    const key = state.selected || {
      encoding: $("key-encoding").value,
      data: $("record-key").value,
    };
    const value = {
      encoding: $("value-encoding").value,
      data: $("record-value").value,
    };
    const kb = codec.decode(key.data, key.encoding),
      vb = codec.decode(value.data, value.encoding);
    if (!kb.length) throw new Error("A key must contain at least one byte.");
    if (kb.length + vb.length > 1048576)
      throw new Error("Combined key and value exceed 1 MiB.");
    const selectionVersion = ++state.selectVersion;
    await busy($("save-record"), "Saving…", async () => {
      const record = await api("write", {
        key,
        value,
        mode: state.selected ? "replace" : "create",
      });
      if (selectionVersion === state.selectVersion) {
        state.selected = record.key;
        updateEditorMode();
        $("record-sizes").textContent =
          record.key_bytes +
          " key bytes · " +
          record.value_bytes +
          " value bytes";
        showJSON(vb);
      }
      message("Record synced successfully.");
      await loadKeys();
      await refreshStats();
    });
    updateEditorMode();
  } catch (error) {
    validation(error.message);
  }
}
async function deleteRecord() {
  if (!state.selected) return;
  const key = state.selected;
  if (
    !(await confirmAction(
      "Delete this key?",
      "A tombstone will be appended. The key will no longer be accessible. This cannot be undone in Studio.",
    ))
  )
    return;
  const selectionVersion = ++state.selectVersion;
  await busy($("delete-record"), "Deleting…", async () => {
    await api("delete", { key, confirm: true });
    if (selectionVersion === state.selectVersion) newRecord();
    message("Key deleted and tombstone synced.");
    await loadKeys();
    await refreshStats();
  });
  updateEditorMode();
}
async function loadLog(offset = 0) {
  const version = ++state.logVersion;
  state.logOffset = offset;
  $("log-position").textContent = "Reading and validating log…";
  let page;
  try {
    page = await api("log", { offset, limit: 20 });
  } catch (error) {
    if (version !== state.logVersion) return;
    $("log-position").textContent =
      "Refresh failed · displayed records may be stale";
    state.logNext = -1;
    $("log-next").disabled = true;
    throw error;
  }
  if (version !== state.logVersion) return;
  $("log-rows").replaceChildren();
  state.logNext = page.next_offset;
  for (const record of page.records) {
    const row = document.createElement("tr");
    const pos = cell(row, String(record.offset));
    const small = document.createElement("small");
    small.textContent = record.size + " bytes · v" + record.version;
    pos.append(small);
    cell(row, record.operation);
    for (const kind of ["key", "value"]) {
      const preview = codec.decode(record[kind + "_preview"] || "", "base64");
      const td = cell(row, codec.preview(preview));
      const size = document.createElement("small");
      size.textContent =
        record[kind + "_bytes"] +
        " bytes" +
        (record[kind + "_bytes"] > preview.length
          ? " · truncated preview"
          : "");
      td.append(size);
    }
    const td = cell(row, "");
    const badge = document.createElement("span");
    badge.className = "state " + record.state;
    badge.textContent = record.state;
    td.append(badge);
    $("log-rows").append(row);
  }
  $("log-empty").hidden = page.records.length > 0;
  $("log-position").textContent =
    "Offset " +
    offset +
    " · " +
    page.records.length +
    " records · " +
    bytes(page.log_bytes) +
    " total";
  $("log-next").disabled = page.next_offset < 0;
}
async function compact() {
  if (
    !(await confirmAction(
      "Compact the active database?",
      "Compaction rewrites the log with live values only. Operations may wait while it runs. Historical records and tombstones will be removed.",
    ))
  )
    return;
  await busy($("compact"), "Compacting & verifying…", async () => {
    const result = await api("compact", { confirm: true });
    $("compaction-result").hidden = false;
    $("compaction-result").textContent =
      "Before " +
      bytes(result.before.log_bytes) +
      " → after " +
      bytes(result.after.log_bytes) +
      " · reclaimed " +
      bytes(result.reclaimed_bytes) +
      " · " +
      result.after.live_keys +
      " live keys verified (SHA-256 + reads) · " +
      result.duration_ms +
      " ms";
    await refreshStats();
    await loadLog(0);
    message("Compaction complete. Live values remain accessible.");
  });
}
function appendOutput(command, data, error = false) {
  const entry = document.createElement("div");
  entry.className = "console-entry" + (error ? " error" : "");
  const prompt = document.createElement("div");
  prompt.className = "prompt";
  prompt.textContent =
    "❯ " +
    (command.length > 4096
      ? command.slice(0, 4096) + "… [command display truncated]"
      : command);
  const pre = document.createElement("pre");
  const output =
    typeof data === "string" ? data : JSON.stringify(data, null, 2);
  pre.textContent =
    output.length > 65536
      ? output.slice(0, 65536) +
        "\n[Output truncated at 64 KiB of text. Use Key Explorer for the full value.]"
      : output;
  entry.append(prompt, pre);
  $("console-output").append(entry);
  while ($("console-output").children.length > 100)
    $("console-output").firstElementChild.remove();
  $("console-output").scrollTop = $("console-output").scrollHeight;
}
async function runCommand(event) {
  event.preventDefault();
  const input = $("command-input");
  const command = input.value.trim();
  if (!command) return;
  state.history.push(command);
  while (
    state.history.length > 100 ||
    state.history.reduce((n, command) => n + command.length, 0) > 262144
  )
    state.history.shift();
  state.historyIndex = state.history.length;
  state.draft = "";
  input.value = "";
  const button = $("console-form").querySelector("button");
  await busy(button, "Running…", async () => {
    try {
      let result;
      try {
        result = await api("console", { command });
      } catch (error) {
        if (error.code !== "confirmation_required") throw error;
        if (
          !(await confirmAction("Confirm console operation", error.message))
        ) {
          appendOutput(command, "Cancelled; no operation performed.");
          return;
        }
        result = await api("console", { command, confirm: true });
      }
      if (result.clear) $("console-output").replaceChildren();
      else appendOutput(command, result.help || result);
      await refreshStats();
    } catch (error) {
      appendOutput(command, error.message, true);
    }
  });
  input.focus();
}
function historyKey(event) {
  const input = $("command-input");
  if (event.ctrlKey && event.key.toLowerCase() === "l") {
    event.preventDefault();
    $("console-output").replaceChildren();
    return;
  }
  if (event.key !== "ArrowUp" && event.key !== "ArrowDown") return;
  event.preventDefault();
  if (state.historyIndex === state.history.length) state.draft = input.value;
  state.historyIndex = Math.max(
    0,
    Math.min(
      state.history.length,
      state.historyIndex + (event.key === "ArrowUp" ? -1 : 1),
    ),
  );
  input.value =
    state.historyIndex === state.history.length
      ? state.draft
      : state.history[state.historyIndex];
  input.setSelectionRange(input.value.length, input.value.length);
}
function click(id, action) {
  $(id).addEventListener("click", () =>
    Promise.resolve()
      .then(action)
      .catch((error) => message(error.message, true)),
  );
}
$("host").textContent = location.host;
click("dismiss", clearMessages);
click("clear-validation", clearMessages);
click("overview-refresh", () =>
  busy($("overview-refresh"), "Refreshing…", refreshStats),
);
click("new-record", newRecord);
$("record-form").addEventListener("submit", saveRecord);
click("delete-record", deleteRecord);
$("key-encoding").addEventListener("change", () => switchEncoding("key"));
$("value-encoding").addEventListener("change", () => switchEncoding("value"));
click("format-json", () => {
  try {
    const value = codec.encode(
      codec.decode($("record-value").value, state.valueEncoding),
      "text",
    );
    $("record-value").value = formatJSONText(value);
    $("value-encoding").value = "json";
    state.valueEncoding = "json";
    validation("");
  } catch (error) {
    validation("Cannot format JSON: " + error.message);
  }
});
for (const kind of ["key", "value"])
  click("copy-" + kind, async () => {
    await navigator.clipboard.writeText($("record-" + kind).value);
    message("Copied " + kind + " in its displayed encoding.");
  });
$("search-form").addEventListener("submit", (event) => {
  event.preventDefault();
  state.prefix = {
    encoding: $("query-encoding").value,
    data: $("query").value,
  };
  state.cursor = "";
  state.cursors = [];
  loadKeys().catch((error) => message(error.message, true));
});
click("exact-search", () =>
  openRecord({ encoding: $("query-encoding").value, data: $("query").value }),
);
click("keys-refresh", () => busy($("keys-refresh"), "Refreshing…", loadKeys));
click("keys-first", () => {
  state.cursor = "";
  state.cursors = [];
  return loadKeys();
});
click("keys-prev", () => {
  state.cursor = state.cursors.pop() || "";
  return loadKeys();
});
click("keys-next", () => {
  if (state.next) {
    state.cursors.push(state.cursor);
    state.cursor = state.next;
    return loadKeys();
  }
});
click("log-refresh", () =>
  busy($("log-refresh"), "Reading…", () => loadLog(0)),
);
click("log-next", () => {
  if (state.logNext >= 0)
    return busy($("log-next"), "Reading…", () =>
      loadLog(state.logNext),
    ).finally(() => {
      $("log-next").disabled = state.logNext < 0;
    });
});
click("compact", compact);
$("console-form").addEventListener("submit", runCommand);
$("command-input").addEventListener("keydown", historyKey);
click("console-clear", () => {
  $("console-output").replaceChildren();
  $("command-input").focus();
});
click("load-samples", async () => {
  const dataset = $("dataset").value;
  if (
    !(await confirmAction(
      "Add sample records?",
      "This adds three " +
        dataset +
        " records to the active database. Existing keys cause the entire preflight to fail. An I/O failure can leave a partially loaded dataset.",
    ))
  )
    return;
  await busy($("load-samples"), "Loading…", async () => {
    const result = await api("samples", { dataset, confirm: true });
    message(result.added + " sample records synced. Prefix: " + result.prefix);
    await refreshStats();
  });
});
click("run-recovery", () =>
  busy($("run-recovery"), "Running isolated fixture…", async () => {
    const result = await api("recovery", {});
    const output = $("recovery-output");
    output.replaceChildren();
    output.hidden = false;
    const list = document.createElement("ol");
    for (const step of result.steps) {
      const li = document.createElement("li");
      li.textContent = step;
      list.append(li);
    }
    const summary = document.createElement("pre");
    summary.textContent =
      "Verified: " +
      result.verified +
      "\nCommitted log: " +
      result.committed_log_bytes +
      " B\nWith incomplete tail: " +
      result.damaged_log_bytes +
      " B\nAfter repair: " +
      result.repaired_log_bytes +
      " B\n\n" +
      result.limitations;
    output.append(list, summary);
  }),
);
window.addEventListener("hashchange", navigate);
navigate();
