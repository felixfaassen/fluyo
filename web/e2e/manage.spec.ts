import { expect, test, type Page, type Route } from "@playwright/test";

const json = (route: Route, body: unknown, status = 200) =>
  route.fulfill({ status, contentType: "application/json", body: JSON.stringify(body) });

const now = new Date().toISOString();
const earlier = new Date(Date.now() - 86400000).toISOString();
type Msg = { id: string; threadId: string; receivedAt: string; from: { name: string; email: string }[]; subject: string; preview: string; unread: boolean };
const msg = (id: string, thread: string, name: string, subject: string, at = now): Msg => ({
  id, threadId: thread, receivedAt: at, from: [{ name, email: `${name.split(" ")[0].toLowerCase()}@x.test` }], subject, preview: `${name.split(" ")[0]} about ${subject}`, unread: false,
});

// A stubbed mail store: the Inbox, the Archive and the trash, changed by the manage calls the way the API changes them.
async function stub(page: Page) {
  const box: Record<string, Msg[]> = { inbox: [], archive: [], trash: [] };
  const older = msg("m1a", "t1", "Ruben de Wit", "Workshop on the 14th", earlier);
  const threads: Record<string, Msg[]> = {
    t1: [older, msg("m1", "t1", "Ruben de Wit", "Workshop on the 14th")],
    t2: [msg("m2", "t2", "Mark Jansen", "Quote for the mobility scan")],
    t3: [msg("m3", "t3", "Lotte Smeets", "Draft report v3")],
    t4: [msg("m4", "t4", "Sanne Vos", "Wrong attachment, sorry")],
  };
  box.inbox = [threads.t1[1], threads.t2[0], threads.t3[0]];
  box.trash = [threads.t4[0]];
  const calls: string[] = [];
  const where = (id: string) => Object.keys(box).find((b) => box[b].some((m) => m.id === id));
  const move = (id: string, to: string) => {
    const from = where(id);
    if (!from) return;
    const m = box[from].find((x) => x.id === id)!;
    box[from] = box[from].filter((x) => x.id !== id);
    box[to] = [m, ...box[to]];
  };
  const full = (m: Msg) => ({ ...m, to: [{ email: "felix@x.test" }], cc: [], replyTo: [], text: "Could you send the agenda?", attachments: [], streams: where(m.id) === "inbox" ? ["inbox"] : [] });

  await page.route("**/auth/me", (r) => json(r, { user: "felix@x.test" }));
  await page.route("**/api/v1/mail/streams/*", (r) => json(r, { items: box[new URL(r.request().url()).pathname.split("/").pop()!] ?? [] }));
  await page.route("**/api/v1/mail/folders", (r) => json(r, { items: [{ id: "b-in", name: "Inbox", role: "inbox" }, { id: "b-ar", name: "Archive", role: "archive" }, { id: "b-hk", name: "Havenkwartier" }] }));
  await page.route("**/api/v1/mail/threads/*", (r) => json(r, { items: threads[new URL(r.request().url()).pathname.split("/").pop()!].map(full), to: [], cc: [] }));
  await page.route("**/api/v1/mail/conversations/*", (r) => {
    const action = new URL(r.request().url()).pathname.split("/").pop()!;
    const ids: string[] = r.request().postDataJSON().ids;
    calls.push(`${action} ${ids.join(",")}`);
    const undo = ids.map((id) => ({ id, mailboxIds: [`b-${where(id)}`], seen: true }));
    for (const id of ids) move(id, action === "archive" ? "archive" : action === "delete" ? "trash" : "inbox");
    return json(r, { results: ids.map((id) => ({ id })), undo });
  });
  await page.route("**/api/v1/mail/undo", (r) => {
    const undo: { id: string; mailboxIds: string[] }[] = r.request().postDataJSON().undo;
    calls.push(`undo ${undo.map((b) => b.id).join(",")}`);
    for (const b of undo) {
      if (b.id === "m1a" && !threads.t1.includes(older)) threads.t1.unshift(older);
      else move(b.id, b.mailboxIds[0].slice(2));
    }
    return r.fulfill({ status: 204 });
  });
  await page.route("**/api/v1/mail/messages/**", (r) => {
    const [, id, action] = new URL(r.request().url()).pathname.match(/messages\/([^/]+)\/?(.*)$/)!;
    if (r.request().method() === "DELETE") {
      calls.push(`delete-message ${id}`);
      threads.t1 = threads.t1.filter((m) => m.id !== id);
      return json(r, { undo: [{ id, mailboxIds: ["b-inbox"], seen: true }] });
    }
    if (!action) return json(r, full(Object.values(threads).flat().find((m) => m.id === id)!));
    return r.fulfill({ status: 204 });
  });
  return calls;
}

test("two conversations are archived from the selection bar and come back with Undo", async ({ page }) => {
  const calls = await stub(page);
  await page.goto("/");
  await page.getByLabel("Select the conversation with Ruben de Wit").check();
  await page.getByLabel("Select the conversation with Mark Jansen").check();
  const bar = page.getByRole("toolbar", { name: "2 selected" });
  await expect(bar).toBeVisible();
  await bar.getByRole("button", { name: "Archive" }).click();

  await expect(page.getByRole("status")).toContainText("2 conversations archived. Search still finds them.");
  await expect(page.getByTestId("message-row")).toHaveCount(1);
  await expect(bar).toHaveCount(0);

  await page.getByRole("status").getByRole("button", { name: "Undo" }).click();
  await expect(page.getByTestId("message-row")).toHaveCount(3);
  expect(calls).toEqual(["archive m1,m2", "undo m1,m2"]);
});

test("More on the selection bar holds Mark unread, Move to and Spam, and Move to picks a folder", async ({ page }) => {
  const calls = await stub(page);
  await page.goto("/");
  await page.getByLabel("Select the conversation with Ruben de Wit").check();
  await page.getByLabel("Select the conversation with Mark Jansen").check();
  const bar = page.getByRole("toolbar", { name: "2 selected" });
  await expect(bar.getByRole("button")).toHaveText(["To reply", "Keep", "Remind me", "Archive", "Delete", "Clear"]);
  await bar.getByTitle("More").click();
  const more = page.getByRole("menu", { name: "More actions" });
  await expect(more.getByRole("menuitem")).toHaveText(["Mark unread", "Move to…", "Spam"]);
  await more.getByRole("menuitem", { name: "Move to…" }).click();
  await page.getByRole("menu", { name: "Move to" }).getByRole("menuitem", { name: "Havenkwartier" }).click();

  await expect(page.getByRole("status")).toContainText("2 conversations moved to Havenkwartier.");
  expect(calls).toEqual(["move m1,m2"]);
});

test("one message of a conversation is deleted from its menu, and Undo brings it back", async ({ page }) => {
  const calls = await stub(page);
  await page.goto("/message/m1");
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("Workshop on the 14th");
  await expect(page.getByTestId("collapsed")).toHaveCount(1);

  await page.getByTestId("message-menu").first().click();
  await page.getByRole("menuitem", { name: "Delete this message" }).click();
  await expect(page.getByRole("status")).toContainText("Message deleted. The rest of the conversation stays.");
  await expect(page.getByTestId("collapsed")).toHaveCount(0);
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("Workshop on the 14th");

  await page.getByRole("status").getByRole("button", { name: "Undo" }).click();
  await expect(page.getByTestId("collapsed")).toHaveCount(1);
  expect(calls).toEqual(["delete-message m1a", "undo m1a"]);
});

test("the Trash lists a deleted conversation and Restore puts it back", async ({ page }) => {
  const calls = await stub(page);
  await page.goto("/");
  await page.getByRole("navigation", { name: "Mail" }).getByRole("link", { name: "Trash" }).click();
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("Trash");
  await expect(page.getByRole("button", { name: "Empty trash" })).toBeVisible();
  // Restore is how mail leaves the trash: the selection bar offers no More (Move to) there.
  await page.getByLabel("Select the conversation with Sanne Vos").check();
  const bar = page.getByRole("toolbar", { name: "1 selected" });
  await expect(bar.getByRole("button", { name: "Restore" })).toBeVisible();
  await expect(bar.getByTitle("More")).toHaveCount(0);
  await bar.getByRole("button", { name: "Clear" }).click();
  await page.getByRole("button", { name: "Restore" }).click();

  await expect(page.getByRole("status")).toContainText("The conversation is back in its stream.");
  await expect(page.getByText("Nothing in the Trash")).toBeVisible();
  await page.getByRole("navigation", { name: "Mail" }).getByRole("link", { name: /Inbox/ }).click();
  await expect(page.getByTestId("message-row")).toHaveCount(4);
  expect(calls).toEqual(["restore m4"]);
});
