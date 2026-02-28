import {
  test,
  expect,
  type APIRequestContext,
  type Page,
} from "@playwright/test";
import AxeBuilder from "@axe-core/playwright";

async function write(request: APIRequestContext, key: string, value: string) {
  const r = await request.post("/api/write", {
    data: {
      key: { encoding: "text", data: key },
      value: { encoding: "text", data: value },
      mode: "upsert",
    },
  });
  expect(r.ok()).toBeTruthy();
}
async function selectEncoding(page: Page, label: string, value: string) {
  await page.getByRole("combobox", { name: label, exact: true }).click();
  await page.getByRole("option", { name: value, exact: true }).click();
}
async function exact(page: Page, key: string) {
  await page
    .getByRole("textbox", { name: "Key or prefix", exact: true })
    .fill(key);
  await page.getByRole("button", { name: "Exact lookup", exact: true }).click();
}
async function command(page: Page, text: string) {
  await page.getByRole("textbox", { name: "Command", exact: true }).fill(text);
  await page.getByRole("button", { name: "Run", exact: true }).click();
}
async function noPageOverflow(page: Page) {
  expect(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= window.innerWidth,
    ),
  ).toBe(true);
}

test("empty state, UI JSON CRUD, representation changes, precise formatting and deletion", async ({
  page,
}) => {
  const errors: string[] = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.goto("/#explorer");
  await expect(page.getByText("Connected", { exact: true })).toBeVisible();
  await expect(page.getByText("Your database is empty")).toBeVisible();
  await page
    .getByRole("button", { name: "Create record", exact: true })
    .first()
    .click();
  await page.getByRole("textbox", { name: "KEY", exact: true }).fill("ui:json");
  await page
    .getByRole("textbox", { name: "Record value" })
    .fill('{"name":"Alex","n":9007199254740993}');
  await page.getByRole("tab", { name: "JSON", exact: true }).click();
  await page.getByRole("button", { name: "Format JSON" }).click();
  await expect(
    page.getByRole("textbox", { name: "Record value" }),
  ).toContainText("9007199254740993");
  await page
    .getByRole("button", { name: "Create record", exact: true })
    .last()
    .click();
  await expect(page.getByLabel("JSON value")).toContainText("9007199254740993");
  await page.getByRole("tab", { name: "Hex", exact: true }).click();
  await expect(page.getByRole("textbox", { name: "Record value" })).toHaveValue(
    /^7b/,
  );
  await page.getByRole("tab", { name: "JSON", exact: true }).click();
  await page.getByRole("button", { name: "Edit", exact: true }).click();
  await page.getByRole("textbox", { name: "Record value" }).fill('{"n":42}');
  await page.getByRole("button", { name: "Save changes" }).click();
  await expect(page.getByLabel("JSON value")).toContainText("42");
  await page
    .getByRole("button", { name: "Delete record", exact: true })
    .click();
  await page.getByRole("button", { name: "Cancel", exact: true }).click();
  await expect(page.getByLabel("JSON value")).toContainText("42");
  await page
    .getByRole("button", { name: "Delete record", exact: true })
    .click();
  await page
    .getByRole("alertdialog")
    .getByRole("button", { name: "Delete record", exact: true })
    .click();
  await expect(page.getByText("Select a key to inspect")).toBeVisible();
  expect(errors).toEqual([]);
});

test("binary keys and values, invalid UTF-8 rejection, empty values, draft protection", async ({
  page,
  request,
}) => {
  await page.goto("/#explorer");
  await page
    .getByRole("button", { name: "Create record", exact: true })
    .first()
    .click();
  await selectEncoding(page, "Key encoding", "Hex");
  await page.getByRole("textbox", { name: "KEY", exact: true }).fill("ff00");
  await page.getByRole("tab", { name: "Hex", exact: true }).click();
  await page.getByRole("textbox", { name: "Record value" }).fill("00ff80");
  await page
    .getByRole("button", { name: "Create record", exact: true })
    .last()
    .click();
  await expect(page.getByRole("textbox", { name: "Record value" })).toHaveValue(
    "00ff80",
  );
  await page.getByRole("tab", { name: "Text", exact: true }).click();
  await expect(page.getByRole("alert")).toContainText(
    "Cannot switch representation",
  );
  await page.getByRole("button", { name: "Clear validation message" }).click();
  await page.getByRole("tab", { name: "Base64", exact: true }).click();
  await expect(page.getByRole("textbox", { name: "Record value" })).toHaveValue(
    "AP+A",
  );
  await page.getByRole("button", { name: "Edit", exact: true }).click();
  await page.getByRole("textbox", { name: "Record value" }).fill("");
  await page
    .getByRole("button", { name: "Create record", exact: true })
    .first()
    .click();
  await expect(page.getByRole("alertdialog")).toBeVisible();
  await page
    .getByRole("button", { name: "Cancel", exact: true })
    .last()
    .click();
  await expect(page.getByRole("textbox", { name: "Record value" })).toHaveValue(
    "",
  );
  await page.getByRole("button", { name: "Save changes" }).click();
  const r = await request.post("/api/read", {
    data: { key: { encoding: "hex", data: "ff00" } },
  });
  expect((await r.json()).data.value.data).toBe("");
});

test("prefix paging, refresh, selection, drafts survive navigation and screenshot", async ({
  page,
  request,
}) => {
  for (let i = 0; i < 25; i++)
    await write(
      request,
      `user:${1000 + i}`,
      JSON.stringify({
        name: i === 1 ? "Alex" : `User ${i}`,
        age: 21 + i,
        preferences: { theme: "dark", notifications: true },
      }),
    );
  await page.goto("/#explorer?prefix=user:");
  await expect(
    page.getByRole("button", { name: "Open user:1000", exact: true }),
  ).toBeVisible();
  await page.getByRole("button", { name: "Next page", exact: true }).click();
  await expect(
    page.getByRole("button", { name: "Open user:1024", exact: true }),
  ).toBeVisible();
  await page.getByRole("button", { name: "Previous page" }).click();
  await page
    .getByRole("button", { name: "Open user:1001", exact: true })
    .click();
  await expect(page.getByLabel("JSON value")).toContainText("Alex");
  await page.evaluate(() => document.fonts.ready);
  await noPageOverflow(page);
  await page.screenshot({ path: "../docs/screenshots/key-explorer.png" });
  await page.getByRole("button", { name: "Edit", exact: true }).click();
  await page
    .getByRole("textbox", { name: "Record value" })
    .fill('{"draft":true}');
  await page.getByRole("link", { name: "Overview", exact: true }).click();
  await page.getByRole("link", { name: "Key Explorer", exact: true }).click();
  await expect(page.getByRole("textbox", { name: "Record value" })).toHaveValue(
    '{"draft":true}',
  );
  await page
    .getByRole("button", { name: "Open user:1002", exact: true })
    .click();
  await page.getByRole("button", { name: "Discard draft" }).click();
  await expect(page.getByLabel("JSON value")).toContainText("User 2");
});

test("console uses the same DB, history, confirmation, copy and clear", async ({
  page,
  context,
}) => {
  await context.grantPermissions(["clipboard-read", "clipboard-write"]);
  await page.goto("/#console");
  await command(page, 'SET console:key "hello world"');
  await expect(page.getByRole("log")).toContainText("aGVsbG8gd29ybGQ=");
  await command(page, "GET console:key");
  await expect(page.getByRole("log")).toContainText("GET console:key");
  await page
    .getByRole("textbox", { name: "Command", exact: true })
    .press("ArrowUp");
  await expect(
    page.getByRole("textbox", { name: "Command", exact: true }),
  ).toHaveValue("GET console:key");
  await page
    .getByRole("button", { name: "Copy command output" })
    .last()
    .click();
  expect(await page.evaluate(() => navigator.clipboard.readText())).toContain(
    "aGVsbG8gd29ybGQ=",
  );
  await page.getByRole("link", { name: "Key Explorer", exact: true }).click();
  await exact(page, "console:key");
  await expect(page.getByRole("textbox", { name: "Record value" })).toHaveValue(
    "hello world",
  );
  await page
    .getByRole("link", { name: "Developer Console", exact: true })
    .click();
  await command(page, "DELETE console:key");
  await expect(page.getByRole("alertdialog")).toBeVisible();
  await page.getByRole("button", { name: "Execute command" }).click();
  await expect(page.getByRole("log")).toContainText('"deleted": true');
  await command(page, "NOT_A_COMMAND");
  await expect(page.getByRole("log")).toContainText("Unknown command");
  await page.screenshot({ path: "../docs/screenshots/console.png" });
  await page
    .getByRole("textbox", { name: "Command", exact: true })
    .press("Control+l");
  await expect(page.getByRole("log")).not.toContainText("NOT_A_COMMAND");
});

test("actual log history, confirmed compaction and live data verification", async ({
  page,
  request,
}) => {
  await write(request, "score", "10");
  await write(request, "score", "20");
  await request.post("/api/delete", {
    data: { key: { encoding: "text", data: "score" }, confirm: true },
  });
  await write(request, "score", "30");
  await page.goto("/#storage");
  await expect(
    page.getByRole("heading", { name: "The append-only log" }),
  ).toBeVisible();
  await expect(page.getByLabel("Record timeline")).toBeVisible();
  await page.screenshot({ path: "../docs/screenshots/storage-inspector.png" });
  await page.getByRole("button", { name: "Compact", exact: true }).click();
  await page
    .getByRole("button", { name: "Compact database", exact: true })
    .click();
  await expect(
    page.getByRole("heading", { name: "Compaction complete" }),
  ).toBeVisible();
  await expect(page.getByLabel("Compaction result")).toContainText(
    "live keys checked",
  );
  const r = await request.post("/api/read", {
    data: { key: { encoding: "text", data: "score" } },
  });
  expect((await r.json()).data.value.data).toBe("MzA=");
});

test("sample confirmation, no-overwrite errors and safe recovery fixture", async ({
  page,
  request,
}) => {
  await page.goto("/#overview");
  await page.getByRole("button", { name: /Game save data/ }).click();
  await page.getByRole("button", { name: "Load sample data" }).click();
  await expect(page.getByText("3 records added")).toBeVisible();
  await page.getByRole("button", { name: /Game save data/ }).click();
  await page.getByRole("button", { name: "Load sample data" }).click();
  await expect(page.getByRole("alert")).toContainText("No samples added");
  await page.getByRole("button", { name: "Refresh statistics" }).click();
  await expect(page.getByRole("alert")).toHaveCount(0);
  await expect(page.locator("[data-sonner-toast]")).toHaveCount(0, {
    timeout: 7000,
  });
  await page.screenshot({ path: "../docs/screenshots/overview.png" });
  const before = await (await request.get("/api/stats")).json();
  await page.getByRole("link", { name: "Architecture", exact: true }).click();
  await page.getByRole("tab", { name: "Recovery", exact: true }).click();
  await expect(
    page.getByRole("heading", { name: "Incomplete final record" }),
  ).toBeVisible();
  await page.getByRole("button", { name: "Run recovery fixture" }).click();
  await expect(page.getByText("Verified", { exact: true })).toBeVisible();
  const after = await (await request.get("/api/stats")).json();
  expect(after).toEqual(before);
  await page.getByRole("tab", { name: "Write path" }).click();
  await page.screenshot({
    path: "../docs/screenshots/architecture.png",
    fullPage: true,
  });
});

test("network errors clear loading states and stale cursors", async ({
  page,
  request,
}) => {
  await write(request, "race:a", "first");
  await write(request, "race:b", "second");
  await page.goto("/#explorer?prefix=race:");
  await page.route("**/api/scan", (route) =>
    route.fulfill({
      status: 503,
      contentType: "application/json",
      body: JSON.stringify({
        error: {
          code: "needs_recovery",
          message: "Storage unavailable for test",
        },
      }),
    }),
  );
  await page.getByRole("button", { name: "Refresh keys" }).click();
  await expect(page.getByRole("alert")).toContainText(
    "Storage unavailable for test",
  );
  await expect(
    page.getByRole("button", { name: "Refresh keys" }),
  ).toBeEnabled();
  await expect(
    page.getByRole("button", { name: "Next page", exact: true }),
  ).toBeDisabled();
  await page.unroute("**/api/scan");
  await page.getByRole("button", { name: "Refresh keys" }).click();
  await expect(page.getByRole("alert")).toHaveCount(0);
});

for (const viewport of [
  { width: 1440, height: 900 },
  { width: 1280, height: 800 },
  { width: 1024, height: 768 },
  { width: 390, height: 844 },
])
  test(`responsive layout and keyboard navigation ${viewport.width}`, async ({
    page,
  }) => {
    await page.setViewportSize(viewport);
    await page.goto("/#explorer");
    await expect(page.getByText("Connected", { exact: true })).toBeVisible();
    await noPageOverflow(page);
    await page.keyboard.press("Tab");
    await expect(
      page.getByRole("link", { name: "Skip to workspace" }),
    ).toBeFocused();
    await page.keyboard.press("Enter");
    if (viewport.width < 768) {
      await page.getByRole("button", { name: "Toggle Sidebar" }).click();
      await page
        .getByRole("link", { name: "Architecture", exact: true })
        .click();
    } else
      await page
        .getByRole("link", { name: "Architecture", exact: true })
        .click();
    await expect(
      page.getByRole("heading", {
        name: "A small engine, explicit guarantees.",
      }),
    ).toBeVisible();
    await noPageOverflow(page);
    if (viewport.width === 1280)
      await page.screenshot({ path: "../docs/screenshots/laptop.png" });
  });

test("keyboard resize, dialog focus return and accessibility across all sections", async ({
  page,
  request,
}) => {
  const browserErrors: string[] = [];
  page.on("pageerror", (error) => browserErrors.push(error.message));
  page.on("console", (message) => {
    if (message.type() === "error") browserErrors.push(message.text());
  });
  await write(request, "accessibility:key", '{"name":"Accessible record"}');
  await page.goto("/#explorer");
  await exact(page, "accessibility:key");
  await expect(page.getByLabel("JSON value")).toBeVisible();
  const separator = page.getByRole("separator", {
    name: "Resize key list and value inspector",
  });
  const before = (await page
    .getByRole("region", { name: "Key list", exact: true })
    .boundingBox())!.width;
  await separator.focus();
  await separator.press("ArrowRight");
  const after = (await page
    .getByRole("region", { name: "Key list", exact: true })
    .boundingBox())!.width;
  expect(after).toBeGreaterThan(before);
  await page
    .getByRole("button", { name: "Delete record", exact: true })
    .click();
  await expect(page.getByRole("alertdialog")).toBeVisible();
  const dialogAccessibility = await new AxeBuilder({ page })
    .withTags(["wcag2a", "wcag2aa", "wcag21aa"])
    .analyze();
  expect(dialogAccessibility.violations).toEqual([]);
  await page.keyboard.press("Escape");
  await expect(page.getByRole("alertdialog")).toHaveCount(0);
  await expect(
    page.getByRole("button", { name: "Delete record", exact: true }),
  ).toBeFocused();
  for (const [name, heading] of [
    ["Key Explorer", "Key Explorer"],
    ["Overview", "Database overview"],
    ["Storage Inspector", "The append-only log"],
    ["Developer Console", "Developer Console"],
    ["Architecture", "A small engine, explicit guarantees."],
  ]) {
    await page.getByRole("link", { name, exact: true }).click();
    await expect(
      page.getByRole("heading", { name: heading, exact: true }),
    ).toBeVisible();
    const accessibility = await new AxeBuilder({ page })
      .withTags(["wcag2a", "wcag2aa", "wcag21aa"])
      .analyze();
    expect
      .soft(
        accessibility.violations.map((v) => ({
          id: v.id,
          nodes: v.nodes.map((n) => ({
            target: n.target,
            summary: n.failureSummary,
          })),
        })),
        name,
      )
      .toEqual([]);
  }
  expect(browserErrors).toEqual([]);
});

test("pending reads and mutations lock selection and retain their original key", async ({
  page,
  request,
}) => {
  await write(request, "ordering:a", "first");
  await write(request, "ordering:b", "second");
  await page.goto("/#explorer?prefix=ordering:");
  let releaseRead!: () => void;
  const readGate = new Promise<void>((resolve) => {
    releaseRead = resolve;
  });
  let markRead!: () => void;
  const readStarted = new Promise<void>((resolve) => {
    markRead = resolve;
  });
  await page.route("**/api/read", async (route) => {
    const response = await route.fetch();
    if (route.request().postDataJSON().key.data === btoa("ordering:a")) {
      markRead();
      await readGate;
    }
    await route.fulfill({ response });
  });
  await page
    .getByRole("button", { name: "Open ordering:a", exact: true })
    .click();
  await readStarted;
  await expect(
    page.getByRole("button", { name: "Open ordering:b", exact: true }),
  ).toBeDisabled();
  releaseRead();
  await page.unrouteAll({ behavior: "wait" });
  await expect(page.getByRole("textbox", { name: "Record value" })).toHaveValue(
    "first",
  );
  await page
    .getByRole("button", { name: "Open ordering:b", exact: true })
    .click();
  await expect(page.getByRole("textbox", { name: "Record value" })).toHaveValue(
    "second",
  );
  await page.getByRole("button", { name: "Edit", exact: true }).click();
  await page
    .getByRole("textbox", { name: "Record value" })
    .fill("updated second");
  let releaseWrite!: () => void;
  const writeGate = new Promise<void>((resolve) => {
    releaseWrite = resolve;
  });
  let markWrite!: () => void;
  const writeStarted = new Promise<void>((resolve) => {
    markWrite = resolve;
  });
  await page.route("**/api/write", async (route) => {
    const response = await route.fetch();
    markWrite();
    await writeGate;
    await route.fulfill({ response });
  });
  await page.getByRole("button", { name: "Save changes" }).click();
  await writeStarted;
  await expect(
    page.getByRole("button", { name: "Create record", exact: true }),
  ).toBeDisabled();
  await expect(
    page.getByRole("button", { name: "Open ordering:a", exact: true }),
  ).toBeDisabled();
  releaseWrite();
  await page.unrouteAll({ behavior: "wait" });
  await expect(page.getByRole("textbox", { name: "Record value" })).toHaveValue(
    "updated second",
  );
  await expect(
    page.getByRole("button", { name: "Edit", exact: true }),
  ).toBeVisible();
  for (const [key, value] of [
    ["ordering:a", "first"],
    ["ordering:b", "updated second"],
  ]) {
    const response = await request.post("/api/read", {
      data: { key: { encoding: "text", data: key } },
    });
    expect((await response.json()).data.value.data).toBe(btoa(value));
  }
});
