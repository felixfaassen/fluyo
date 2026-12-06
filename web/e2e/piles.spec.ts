import { expect, test, type Page, type Route } from "@playwright/test";

const json = (route: Route, body: unknown, status = 200) =>
  route.fulfill({ status, contentType: "application/json", body: JSON.stringify(body) });

const now = new Date().toISOString();
type Msg = { id: string; threadId: string; receivedAt: string; from: { name: string; email: string }[]; subject: string; preview: string; unread: boolean; remindAt?: string };
const msg = (id: string, name: string, email: string, subject: string): Msg =>
  ({ id, threadId: id, receivedAt: now, from: [{ name, email }], subject, preview: `About ${subject}`, unread: false });

// A stubbed mail store: the streams, changed by the pile calls the way the API changes them.
async function stub(page: Page, opts: { forbidden?: boolean } = {}) {
  const store: Record<string, Msg[]> = { inbox: [], newsenders: [], updates: [], receipts: [], toreply: [], keep: [], remind: [] };
  const all = [msg("m1", "Ruben de Wit", "ruben@x.test", "Workshop on the 14th"), msg("m2", "Mark Jansen", "mark@x.test", "Quote for the mobility scan")];
  store.inbox = [...all];
  const calls: string[] = [];
  const find = (id: string) => all.find((m) => m.id === id)!;
  const streamsOf = (id: string) => Object.keys(store).filter((s) => store[s].some((m) => m.id === id));
  const full = (m: Msg) => ({ ...m, to: [], cc: [], replyTo: [], text: "Could you send the agenda?", attachments: [], streams: streamsOf(m.id) });
  const put = (s: string, m: Msg) => (store[s] = [m, ...store[s].filter((x) => x.id !== m.id)]);
  const drop = (s: string, id: string) => (store[s] = store[s].filter((x) => x.id !== id));

  await page.route("**/auth/me", (r) => json(r, { user: "felix" }));
  await page.route("**/api/v1/mail/streams/*", (r) => json(r, { items: store[new URL(r.request().url()).pathname.split("/").pop()!] }));
  await page.route("**/api/v1/mail/threads/*", (r) => json(r, { items: [full(find(new URL(r.request().url()).pathname.split("/").pop()!))] }));
  await page.route("**/api/v1/mail/messages/**", (r) => {
    const [, id, action] = new URL(r.request().url()).pathname.match(/messages\/([^/]+)\/?(.*)$/)!;
    if (!action) return json(r, full(find(id)));
    // A plain-text message has no article: it shows its text.
    if (action === "article") return json(r, { id, html: "", images: "none", hero: "" });
    calls.push(`${r.request().method()} ${action} ${id}`);
    if (action === "reply") return json(r, { id: "sent1" }, 201);
    return r.fulfill({ status: 204 });
  });
  // The piles take a selection: one result per id and an undo list of where each was.
  await page.route("**/api/v1/mail/conversations/*", (r) => {
    const action = new URL(r.request().url()).pathname.split("/").pop()!;
    const method = r.request().method();
    const body = r.request().postDataJSON();
    const ids: string[] = body.ids;
    calls.push(`${method} ${action} ${ids.join(",")}`);
    if (action === "remind" && method === "PUT" && opts.forbidden) {
      return json(r, { title: "Forbidden", status: 403, detail: "Sign in again to let Fluyo bring messages back." }, 403);
    }
    const undo = ids.map((id) => ({ id, mailboxIds: [], seen: true, marks: streamsOf(id), remind: find(id).remindAt }));
    for (const id of ids) {
      const pile = { "to-reply": "toreply", keep: "keep" }[action];
      if (pile && method === "PUT") put(pile, find(id));
      if (pile && method === "DELETE") drop(pile, id);
      if (action === "remind" && method === "PUT") {
        find(id).remindAt = body.at;
        drop("inbox", id);
        put("remind", find(id));
      }
      if (action === "remind" && method === "DELETE") {
        delete find(id).remindAt;
        drop("remind", id);
        put("inbox", find(id));
      }
    }
    return json(r, { results: ids.map((id) => ({ id })), undo });
  });
  // Undo puts each message back in the streams it was in, with its reminder.
  await page.route("**/api/v1/mail/undo", (r) => {
    const undo: { id: string; marks: string[]; remind?: string }[] = r.request().postDataJSON().undo;
    calls.push(`undo ${undo.map((b) => b.id).join(",")}`);
    for (const b of undo) {
      for (const s of Object.keys(store)) drop(s, b.id);
      for (const s of b.marks) put(s, find(b.id));
      if (b.remind) find(b.id).remindAt = b.remind;
      else delete find(b.id).remindAt;
    }
    return r.fulfill({ status: 204 });
  });
  return calls;
}

test("a message goes on To reply, is answered in focused mode and leaves the pile", async ({ page }) => {
  const calls = await stub(page);
  const nav = page.getByRole("navigation", { name: "Mail" });

  await page.goto("/message/m1");
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("Workshop on the 14th");
  await page.getByRole("button", { name: "To reply" }).click();
  await expect(page.getByRole("button", { name: "To reply" })).toHaveAttribute("aria-pressed", "true");
  await expect(nav.getByRole("link", { name: /To reply/ })).toContainText("1");

  await nav.getByRole("link", { name: /To reply/ }).click();
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("To reply");
  await expect(page.getByText("1 message waits for your answer. The oldest is from today.")).toBeVisible();
  await page.getByTestId("pile-item").getByRole("link", { name: "Reply" }).click();

  // Focused mode: the thread with the reply box already open.
  await expect(page).toHaveURL(/\/reply\/m1$/);
  await expect(page.getByText("1 of 1 on To reply")).toBeVisible();
  await page.getByLabel("Message", { exact: true }).fill("The agenda follows on Thursday.");
  await page.getByRole("button", { name: "Send" }).click();

  await expect(page).toHaveURL(/\/stream\/toreply$/);
  await expect(page.getByText("All caught up")).toBeVisible();
  await expect(page.getByRole("status")).toContainText("That was the last one on To reply.");
  expect(calls).toEqual(["PUT to-reply m1", "POST reply m1", "PUT keep m1", "DELETE to-reply m1"]);
});

test("Remind me takes a message out of the Inbox until tomorrow, and Bring back now cancels it", async ({ page }) => {
  const calls = await stub(page);
  const nav = page.getByRole("navigation", { name: "Mail" });

  await page.goto("/message/m2");
  await page.getByRole("button", { name: "Remind me" }).click();
  const picker = page.getByRole("dialog", { name: "Remind me" });
  await picker.getByRole("button", { name: /Tomorrow/ }).click();
  await picker.getByRole("button", { name: "Remind me tomorrow" }).click();

  await expect(page).toHaveURL(/\/$/);
  await expect(page.getByRole("status")).toContainText("The conversation with Mark Jansen comes back tomorrow at 08:00.");
  await expect(page.getByRole("link", { name: /Quote for the mobility scan/ })).toHaveCount(0);
  await expect(nav.getByRole("link", { name: /Remind me/ })).toContainText("1");

  await nav.getByRole("link", { name: /Remind me/ }).click();
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("Remind me");
  await expect(page.getByTestId("pile-item")).toContainText("Comes back tomorrow at 08:00");
  await page.getByRole("button", { name: "Bring back now" }).click();
  await expect(page.getByText("No reminders waiting")).toBeVisible();
  await expect(page.getByRole("status")).toContainText("Mark Jansen's message is back in your Inbox.");

  await nav.getByRole("link", { name: /Inbox/ }).click();
  await expect(page.getByRole("link", { name: /Quote for the mobility scan/ })).toBeVisible();
  expect(calls).toEqual(["PUT remind m2", "DELETE remind m2"]);
});

test("a web session from before Remind me is asked to sign in again", async ({ page }) => {
  const calls = await stub(page, { forbidden: true });

  await page.goto("/message/m2");
  await page.getByRole("button", { name: "Remind me" }).click();
  const picker = page.getByRole("dialog", { name: "Remind me" });
  await picker.getByRole("button", { name: "Remind me tomorrow" }).click();

  await expect(page.getByRole("status")).toContainText("Sign in again to let Fluyo bring messages back.");
  await page.getByRole("status").getByRole("button", { name: "Sign in" }).click();
  await expect(page).toHaveURL(/\/auth\/login$/);
  expect(calls).toEqual(["PUT remind m2"]);
});

const tick = (page: Page, who: string) => page.getByLabel(`Select the conversation with ${who}`).check();

test("two ticked conversations go on To reply from the bar, show the pill, and z takes it off", async ({ page }) => {
  const calls = await stub(page);
  await page.goto("/");
  await tick(page, "Ruben de Wit");
  await tick(page, "Mark Jansen");
  await page.getByRole("toolbar", { name: "2 selected" }).getByRole("button", { name: "To reply" }).click();

  await expect(page.getByRole("status")).toContainText("2 conversations on To reply. Undo with z.");
  await expect(page.getByTestId("message-row").filter({ hasText: "To reply" })).toHaveCount(2);
  await expect(page.getByRole("toolbar")).toHaveCount(0);

  await page.keyboard.press("z");
  await expect(page.getByRole("status")).toContainText("Back as it was.");
  await expect(page.getByTestId("message-row").filter({ hasText: "To reply" })).toHaveCount(0);
  expect(calls).toEqual(["PUT to-reply m1,m2", "undo m1,m2"]);
});

test("two ticked conversations wait in Remind me until tomorrow, picked from the bar", async ({ page }) => {
  const calls = await stub(page);
  await page.goto("/");
  await tick(page, "Ruben de Wit");
  await tick(page, "Mark Jansen");
  await page.getByRole("toolbar", { name: "2 selected" }).getByRole("button", { name: "Remind me" }).click();
  const picker = page.getByRole("dialog", { name: "Remind me" });
  await picker.getByRole("button", { name: /Tomorrow/ }).click();
  await picker.getByRole("button", { name: "Remind me tomorrow" }).click();

  await expect(page.getByRole("status")).toContainText("2 conversations come back tomorrow at 08:00.");
  await expect(page.getByTestId("message-row")).toHaveCount(0);
  await expect(page.getByRole("navigation", { name: "Mail" }).getByRole("link", { name: /Remind me/ })).toContainText("2");
  expect(calls[0]).toMatch(/^PUT remind m1,m2$/);
});

test("in Keep one ticked conversation is taken off from the bar", async ({ page }) => {
  const calls = await stub(page);
  await page.goto("/message/m1");
  await page.getByRole("button", { name: "Keep" }).click();
  await expect(page.getByRole("button", { name: "Keep" })).toHaveAttribute("aria-pressed", "true");
  await page.goto("/stream/keep");
  await expect(page.getByTestId("pile-item")).toHaveCount(1);

  await tick(page, "Ruben de Wit");
  // Take off Keep stands in Keep's place among the piles.
  const bar = page.getByRole("toolbar", { name: "1 selected" });
  await expect(bar.getByRole("button")).toHaveText(["To reply", "Take off Keep", "Remind me", "Archive", "Delete", "Clear"]);
  await bar.getByRole("button", { name: "Take off Keep" }).click();
  await expect(page.getByRole("status")).toContainText("1 conversation taken off Keep.");
  await expect(page.getByText("Nothing kept yet")).toBeVisible();
  expect(calls).toEqual(["PUT keep m1", "DELETE keep m1"]);
});

test("s, j, s and t put both ticked conversations on To reply", async ({ page }) => {
  const calls = await stub(page);
  await page.goto("/");
  await expect(page.locator("[data-row].row-sel")).toHaveAttribute("data-row", "m1");
  await page.keyboard.press("s");
  await page.keyboard.press("j");
  await page.keyboard.press("s");
  await expect(page.getByRole("toolbar", { name: "2 selected" })).toBeVisible();
  await page.keyboard.press("t");

  await expect(page.getByRole("status")).toContainText("2 conversations on To reply.");
  await expect(page.getByTestId("message-row").filter({ hasText: "To reply" })).toHaveCount(2);
  expect(calls).toEqual(["PUT to-reply m1,m2"]);
});

test("Remind me left open closes with Clear, so the next selection shows the bar alone", async ({ page }) => {
  await stub(page);
  await page.goto("/");
  await tick(page, "Ruben de Wit");
  await page.getByRole("toolbar", { name: "1 selected" }).getByRole("button", { name: "Remind me" }).click();
  await expect(page.getByRole("dialog", { name: "Remind me" })).toBeVisible();
  await page.getByRole("button", { name: "Clear" }).click();
  await tick(page, "Mark Jansen");
  await expect(page.getByRole("toolbar", { name: "1 selected" })).toBeVisible();
  await expect(page.getByRole("dialog", { name: "Remind me" })).toHaveCount(0);
});
