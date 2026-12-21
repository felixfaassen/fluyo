import { expect, test, type Page, type Route } from "@playwright/test";

const json = (route: Route, body: unknown, status = 200) =>
  route.fulfill({ status, contentType: "application/json", body: JSON.stringify(body) });

const now = new Date().toISOString();
type Msg = { id: string; threadId: string; receivedAt: string; from: { name: string; email: string }[]; subject: string; preview: string; unread: boolean };
const msg = (id: string, name: string, subject: string): Msg => ({
  id, threadId: `t-${id}`, receivedAt: now, from: [{ name, email: `${name.split(" ")[0].toLowerCase()}@x.test` }], subject, preview: `About ${subject}`, unread: true,
});

// A stubbed mail store: the streams, the Archive and the trash, changed by the calls the way the API changes them.
async function stub(page: Page) {
  const box: Record<string, Msg[]> = {
    inbox: [msg("m1", "Ruben de Wit", "Workshop on the 14th"), msg("m2", "Lotte Smeets", "Draft report v3"), msg("m3", "Jasper Okafor", "Lunch next week?"), msg("m4", "Femke Hoogland", "Q4 VAT return")],
    newsenders: [msg("n1", "Groenrijk Weekly", "Three cities"), msg("n2", "Stadslab Utrecht", "Five street experiments")],
    archive: [], trash: [],
  };
  const calls: string[] = [];
  const where = (id: string) => Object.keys(box).find((b) => box[b].some((m) => m.id === id));
  const move = (id: string, to: string) => {
    const from = where(id);
    if (!from) return;
    const m = box[from].find((x) => x.id === id)!;
    box[from] = box[from].filter((x) => x.id !== id);
    box[to] = [m, ...(box[to] ?? [])];
  };
  await page.route("**/auth/me", (r) => json(r, { user: "noor@x.test" }));
  await page.route("**/api/v1/audit*", (r) => json(r, { items: [] }));
  await page.route("**/api/v1/mail/folders", (r) => json(r, { items: [{ id: "b-inbox", name: "Inbox", role: "inbox" }, { id: "b-archive", name: "Archive", role: "archive" }] }));
  await page.route("**/api/v1/mail/streams/*", (r) => json(r, { items: box[new URL(r.request().url()).pathname.split("/").pop()!] ?? [] }));
  await page.route("**/api/v1/mail/senders/decide", async (r) => {
    const b = r.request().postDataJSON();
    calls.push(`decide ${b.sender} ${b.decision}`);
    await new Promise((done) => setTimeout(done, 300)); // a decision takes a moment, as on a real server
    box.newsenders = box.newsenders.filter((m) => m.from[0].email !== b.sender);
    return r.fulfill({ status: 204 });
  });
  await page.route("**/api/v1/mail/conversations/*", (r) => {
    const action = new URL(r.request().url()).pathname.split("/").pop()!;
    const ids: string[] = r.request().postDataJSON().ids;
    calls.push(`${action} ${ids.join(",")}`);
    const undo = ids.map((id) => ({ id, mailboxIds: [`b-${where(id)}`], seen: false }));
    for (const id of ids) move(id, action === "archive" ? "archive" : "trash");
    return json(r, { results: ids.map((id) => ({ id })), undo });
  });
  await page.route("**/api/v1/mail/undo", (r) => {
    const undo: { id: string; mailboxIds: string[] }[] = r.request().postDataJSON().undo;
    calls.push(`undo ${undo.map((b) => b.id).join(",")}`);
    for (const b of undo) move(b.id, b.mailboxIds[0].slice(2));
    return r.fulfill({ status: 204 });
  });
  return calls;
}

const rows = (page: Page) => page.getByTestId("message-row");
const said = (page: Page) => page.getByTestId("selection-said");

test("a new sender is decided with j and y from page load, without a click", async ({ page }) => {
  const calls = await stub(page);
  await page.goto("/stream/newsenders");
  await expect(page.getByTestId("sender")).toHaveCount(2);
  await page.keyboard.press("j");
  await expect(page.getByTestId("sender").nth(1)).toBeFocused();
  await expect(said(page)).toHaveText("Stadslab Utrecht, Five street experiments, 2 of 2");
  // x right after y, while the first decision is on its way, sends nothing more.
  await page.keyboard.press("y");
  await page.keyboard.press("x");
  await expect(page.getByRole("status")).toContainText("Mail from Stadslab Utrecht");
  expect(calls).toEqual(["decide stadslab@x.test in"]);
  await expect(page.getByTestId("sender")).toHaveCount(1);
});

test("on New senders the name link in the selected card keeps its own focus ring", async ({ page }) => {
  await stub(page);
  await page.goto("/stream/newsenders");
  await expect(page.getByTestId("sender")).toHaveCount(2);
  await page.keyboard.press("j");
  const card = page.getByTestId("sender").nth(1);
  await expect(card).toHaveClass(/row-sel/);
  await page.keyboard.press("Tab");
  const name = card.getByRole("link", { name: "Stadslab Utrecht" });
  await expect(name).toBeFocused();
  expect(await name.evaluate((el) => getComputedStyle(el).boxShadow)).not.toBe("none");
});

test("j, a and z archive the selected conversation, select the next and bring it back", async ({ page }) => {
  const calls = await stub(page);
  await page.goto("/");
  await expect(rows(page)).toHaveCount(4);
  // Selected on load, focus left where it was: Tab order is the page's own.
  await expect(page.locator("[data-row].row-sel")).toHaveAttribute("data-row", "m1");
  expect(await page.evaluate(() => document.activeElement === document.body)).toBe(true);

  await page.keyboard.press("j");
  await expect(rows(page).nth(1)).toBeFocused();
  await expect(said(page)).toHaveText("Lotte Smeets, Draft report v3, 2 of 4");
  // Tab goes on from the selected row, in the page's order: the next row's checkbox.
  await page.keyboard.press("Tab");
  await expect(page.getByTestId("select-row").nth(2)).toBeFocused();
  await page.keyboard.press("Shift+Tab");

  await page.keyboard.press("a");
  await expect(page.getByRole("status")).toContainText("1 conversation archived. Search still finds it. Undo with z.");
  await expect(rows(page)).toHaveCount(3);
  await expect(page.locator("[data-row].row-sel")).toHaveAttribute("data-row", "m3");
  await expect(rows(page).nth(1)).toBeFocused();
  await expect(said(page)).toHaveText("Jasper Okafor, Lunch next week?, 2 of 3");

  await page.keyboard.press("z");
  await expect(rows(page)).toHaveCount(4);
  await expect(rows(page).filter({ hasText: "Lotte Smeets" })).toHaveCount(1);
  expect(calls).toEqual(["archive m2", "undo m2"]);
});

test("v with nothing ticked moves the selected row, and esc takes its tick away again", async ({ page }) => {
  const calls = await stub(page);
  // Move to lists the folders, which load after the streams.
  const folders = page.waitForResponse("**/api/v1/mail/folders");
  await page.goto("/");
  await expect(rows(page)).toHaveCount(4);
  await folders;
  await page.keyboard.press("v");
  await expect(page.getByRole("toolbar", { name: "1 selected" })).toBeVisible();
  await expect(page.getByRole("menu", { name: "Move to" }).getByRole("menuitem").first()).toBeFocused();
  await page.keyboard.press("Escape");
  await expect(page.getByTestId("selection-bar")).toHaveCount(0);
  await page.keyboard.press("j");
  await page.keyboard.press("a");
  await expect(rows(page)).toHaveCount(3);
  expect(calls).toEqual(["archive m2"]);
});

test("a and d on an open conversation go back to the list with the next one selected", async ({ page }) => {
  await stub(page);
  await page.route("**/api/v1/mail/messages/*", (r) => json(r, { ...msg("m2", "Lotte Smeets", "Draft report v3"), to: [], cc: [], text: "v3", attachments: [], streams: ["inbox"] }));
  await page.route("**/api/v1/mail/threads/*", (r) => json(r, { items: [{ ...msg("m2", "Lotte Smeets", "Draft report v3"), text: "v3", attachments: [], streams: ["inbox"] }], to: [], cc: [] }));
  await page.goto("/");
  await expect(rows(page)).toHaveCount(4);
  await page.keyboard.press("j");
  await expect(rows(page).nth(1)).toBeFocused();
  await page.keyboard.press("Enter");
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("Draft report v3");
  await page.keyboard.press("d");
  await expect(rows(page)).toHaveCount(3);
  await expect(rows(page).nth(1)).toBeFocused();
  await expect(said(page)).toHaveText("Back in Inbox. Jasper Okafor, Lunch next week?, 2 of 3");
});

test("? opens the key sheet, esc closes it and focus goes back; / still searches", async ({ page }) => {
  await stub(page);
  await page.goto("/");
  await expect(rows(page)).toHaveCount(4);
  await page.keyboard.press("j");
  await page.keyboard.press("?");
  const sheet = page.getByRole("dialog", { name: "Keys" });
  await expect(sheet).toBeVisible();
  await expect(sheet).toContainText("Undo the last action");
  await expect(sheet.getByRole("region", { name: "In a new message" })).toContainText("Offer times");
  await expect(sheet.getByRole("button", { name: "Close" })).toBeFocused();
  // Keys rest while the sheet is open, and Tab stays inside it.
  await page.keyboard.press("j");
  await page.keyboard.press("Tab");
  await expect(sheet.getByRole("button", { name: "Close" })).toBeFocused();
  await page.keyboard.press("Escape");
  await expect(sheet).toHaveCount(0);
  await expect(rows(page).nth(1)).toBeFocused();

  await page.getByRole("button", { name: "All keys" }).click();
  await expect(sheet).toBeVisible();
  await sheet.getByRole("button", { name: "Close" }).click();
  await expect(sheet).toHaveCount(0);

  // Keys rest in a field and with a modifier held: the Search chip opens search, a key typed there searches, and esc comes back.
  await page.getByRole("link", { name: "Search all mail" }).click();
  await expect(page.getByRole("searchbox", { name: "Search all mail" })).toBeFocused();
  await page.keyboard.press("a");
  await expect(page).toHaveURL(/\/search\?q=a$/);
  await expect(page.locator("#search-q")).toHaveValue("a");
  await page.keyboard.press("Escape");
  await expect(page).toHaveURL(/\/$/);
  await page.keyboard.press("Control+a");
  await expect(rows(page)).toHaveCount(4);

  await page.keyboard.press("/");
  await expect(page.getByRole("searchbox", { name: "Search all mail" }).first()).toBeFocused();
});
