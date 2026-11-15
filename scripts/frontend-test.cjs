// Optional development check: node --test scripts/frontend-test.cjs
// Studio itself and Go builds do not require Node or npm packages.
const { test } = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const vm = require("node:vm");
const codec = require("../cmd/emberkv-studio/web/codec.js");

test("all byte values survive base64 and hex round trips", () => {
  const values = [
    new Uint8Array(),
    Uint8Array.from({ length: 256 }, (_, i) => i),
    new Uint8Array(1048576).fill(255),
  ];
  for (const value of values)
    for (const encoding of ["hex", "base64"])
      assert.deepEqual(
        codec.decode(codec.encode(value, encoding), encoding),
        value,
      );
});
test("UTF-8 preserves BOM, NUL, astral codepoints and rejects malformed bytes", () => {
  for (const text of [
    "",
    "\ufeffhello",
    "a\0b",
    "你好 🦊",
    '{"n":9007199254740993}',
  ])
    assert.equal(codec.encode(codec.decode(text, "text"), "text"), text);
  assert.throws(() => codec.encode(new Uint8Array([255]), "text"));
  assert.throws(() => codec.decode("\ud800", "text"));
  assert.throws(() => codec.decode("\udc00", "text"));
});
test("invalid encodings and invalid JSON fail clearly", () => {
  for (const input of ["a", "gg", "aa bb"])
    assert.throws(() => codec.decode(input, "hex"));
  for (const input of ["/x==", "AA", "AA==\n", "-_=="])
    assert.throws(() => codec.decode(input, "base64"));
  assert.throws(() => codec.decode("{", "json"));
  assert.throws(() => codec.encode(new TextEncoder().encode("plain"), "json"));
  assert.equal(codec.preferred(new Uint8Array([255, 0])), "hex");
  assert.equal(
    codec.preferred(new TextEncoder().encode('{"ok":true}')),
    "json",
  );
});
test("application syntax and JSON formatter preserve exact numeric tokens", () => {
  const source = fs.readFileSync(
    require.resolve("../cmd/emberkv-studio/web/app.js"),
    "utf8",
  );
  new vm.Script(source);
  const start = source.indexOf("function formatJSONText("),
    end = source.indexOf("\nfunction setField", start);
  assert(start > 0 && end > start);
  const context = {};
  vm.createContext(context);
  vm.runInContext(source.slice(start, end), context);
  for (const original of [
    '{"n":9007199254740993,"exp":1e100,"d":1.2300}',
    '{"s":"quote\\\" and slash\\\\","a":[{},[],true,null]}',
  ]) {
    const formatted = context.formatJSONText(original);
    assert.deepEqual(JSON.parse(formatted), JSON.parse(original));
    if (original.includes("9007199254740993")) {
      assert(formatted.includes("9007199254740993"));
      assert(formatted.includes("1.2300"));
    }
  }
});

// Exercise delayed operation responses without a browser dependency. These are
// controller tests, not substitutes for real layout/accessibility verification.
function controller() {
  const nodes = new Map();
  const get = (id) => {
    if (!nodes.has(id))
      nodes.set(id, {
        value: "",
        textContent: "",
        hidden: false,
        disabled: false,
        readOnly: false,
        focus() {},
        classList: { add() {}, remove() {}, toggle() {} },
      });
    return nodes.get(id);
  };
  const context = {
    EmberCodec: codec,
    document: { getElementById: get, querySelectorAll: () => [] },
  };
  vm.createContext(context);
  const source = fs.readFileSync(
    require.resolve("../cmd/emberkv-studio/web/app.js"),
    "utf8",
  );
  const end = source.indexOf('$("host").textContent = location.host;');
  assert(end > 0);
  vm.runInContext(source.slice(0, end), context);
  vm.runInContext(
    "originalLoadKeys = loadKeys; loadKeys = async () => {}; refreshStats = async () => {};",
    context,
  );
  return { context, get, run: (code) => vm.runInContext(code, context) };
}

test("late save acknowledgement cannot adopt a different editor draft", async () => {
  const ui = controller();
  ui.get("record-key").value = "key-a";
  ui.get("key-encoding").value = "text";
  ui.get("record-value").value = "value-a";
  ui.get("value-encoding").value = "text";
  let finish;
  ui.context.pending = new Promise((resolve) => {
    finish = resolve;
  });
  ui.run("api = async () => pending");
  const saving = ui.run("saveRecord({preventDefault(){}})");
  ui.run("newRecord()");
  ui.get("record-key").value = "key-b";
  ui.get("record-value").value = "new draft";
  finish({
    key: { encoding: "base64", data: "a2V5LWE=" },
    key_bytes: 5,
    value_bytes: 7,
  });
  await saving;
  assert.equal(ui.run("state.selected"), null);
  assert.equal(ui.get("record-key").value, "key-b");
  assert.equal(ui.get("record-value").value, "new draft");
  assert.equal(ui.get("record-key").readOnly, false);
  assert.equal(ui.get("save-record").textContent, "Create record");
});

test("late deletion acknowledgement does not clear a new editor draft", async () => {
  const ui = controller();
  ui.run(
    'state.selected = {encoding:"text",data:"key-a"}; confirmAction = async () => true',
  );
  let finish;
  ui.context.pending = new Promise((resolve) => {
    finish = resolve;
  });
  ui.run("api = async () => pending");
  const deleting = ui.run("deleteRecord()");
  await Promise.resolve();
  ui.run("newRecord()");
  ui.get("record-key").value = "key-b";
  ui.get("record-value").value = "keep me";
  finish({ deleted: true });
  await deleting;
  assert.equal(ui.get("record-key").value, "key-b");
  assert.equal(ui.get("record-value").value, "keep me");
  assert.equal(ui.get("delete-record").disabled, true);
});

test("failed refreshes replace loading state and disable stale next cursors", async () => {
  const ui = controller();
  ui.run(
    'api = async () => { throw new Error("storage unavailable") }; loadKeys = originalLoadKeys',
  );
  await assert.rejects(ui.run("loadKeys()"), /storage unavailable/);
  assert.match(ui.get("key-count").textContent, /Refresh failed/);
  assert.equal(ui.get("keys-next").disabled, true);
  await assert.rejects(ui.run("loadLog()"), /storage unavailable/);
  assert.match(ui.get("log-position").textContent, /Refresh failed/);
  assert.equal(ui.get("log-next").disabled, true);
});
