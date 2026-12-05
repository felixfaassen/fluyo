import { expect, test, type Page, type Route } from "@playwright/test";

const json = (route: Route, body: unknown, status = 200) =>
  route.fulfill({ status, contentType: "application/json", body: JSON.stringify(body) });

const now = new Date().toISOString();
// Long enough that one update fills more than a screen, so scrolling passes them one by one.
const long = (about: string) => Array.from({ length: 24 }, (_, i) => `Paragraph ${i + 1} about ${about}.`).join("\n\n");
const update = (id: string, name: string, email: string, subject: string) =>
  ({ id, threadId: id, receivedAt: now, from: [{ name, email }], subject, unread: true, text: long(subject), pictures: 0 });

// The stubbed mail store behind the reading view: updates, the hidden senders, and every call made.
async function stub(page: Page) {
  const s = {
    updates: [
      update("u1", "Stadslab Utrecht", "news@stadslab.test", "Five street experiments for 2027"),
      update("u2", "Stadslab Utrecht", "news@stadslab.test", "The Lombok school street stays"),
      update("u3", "Pakhuis Agenda", "agenda@pakhuis.test", "December at the Pakhuis"),
      update("u4", "Mobiliteitsplatform", "weekly@mobiliteit.test", "Freight routes and the new zone"),
    ],
    hidden: [] as string[],
    cleared: [] as ReturnType<typeof update>[],
    calls: [] as string[],
  };
  const summary = (u: ReturnType<typeof update>) => ({ ...u, preview: u.subject });
  await page.route("**/auth/me", (r) => json(r, { user: "felix" }));
  await page.route("**/api/v1/mail/streams/*", (r) => {
    const name = new URL(r.request().url()).pathname.split("/").pop();
    return json(r, { items: name === "updates" ? s.updates.map(summary) : [] });
  });
  await page.route("**/api/v1/mail/updates?*", (r) => {
    const q = new URL(r.request().url()).searchParams;
    const offset = Number(q.get("offset"));
    const shown = s.updates.filter((u) => !s.hidden.includes(u.from[0].email));
    return json(r, { items: shown.slice(offset, offset + Number(q.get("limit"))) });
  });
  await page.route("**/api/v1/mail/updates/read", (r) => {
    const ids: string[] = r.request().postDataJSON().ids;
    s.calls.push(`read ${ids.join(",")}`);
    const undo = s.updates.filter((u) => ids.includes(u.id) && u.unread).map((u) => ({ id: u.id, mailboxIds: ["updates"], seen: false }));
    for (const u of s.updates) if (ids.includes(u.id)) u.unread = false;
    return json(r, { undo });
  });
  await page.route("**/api/v1/mail/undo", (r) => {
    const undo: { id: string }[] = r.request().postDataJSON().undo;
    s.calls.push(`undo ${undo.map((b) => b.id).join(",")}`);
    for (const u of s.updates) if (undo.some((b) => b.id === u.id)) u.unread = true;
    return r.fulfill({ status: 204 });
  });
  await page.route("**/api/v1/mail/updates/hidden", (r) => {
    const m = r.request().method();
    if (m === "GET") return json(r, { senders: s.hidden });
    const sender = r.request().postDataJSON().sender;
    s.calls.push(`${m === "PUT" ? "hide" : "show"} ${sender}`);
    s.hidden = m === "PUT" ? [...s.hidden, sender] : s.hidden.filter((h) => h !== sender);
    return r.fulfill({ status: 204 });
  });
  await page.route("**/api/v1/mail/streams/updates/clear", (r) => {
    s.calls.push("clear updates");
    [s.cleared, s.updates] = [s.updates, []];
    return json(r, { ids: s.cleared.map((u) => u.id) });
  });
  await page.route("**/api/v1/mail/streams/updates/restore", (r) => {
    s.calls.push("restore updates");
    s.updates = s.cleared;
    return json(r, { ids: [] });
  });
  await page.route("**/api/v1/mail/messages/*", (r) =>
    r.request().method() === "PUT" ? r.fulfill({ status: 204 }) : json(r, { ...summary(s.updates[3]), to: [], cc: [], replyTo: [], attachments: [], streams: ["updates"] }),
  );
  await page.route("**/api/v1/mail/threads/*", (r) =>
    json(r, { items: [{ ...summary(s.updates[3]), to: [], cc: [], replyTo: [], attachments: [], streams: ["updates"] }], to: [], cc: [] }),
  );
  return s;
}

test("the reading view marks what was scrolled past in one batch that z undoes, and n, hide, ↵ and Clear all work", async ({ page }) => {
  const s = await stub(page);
  await page.goto("/stream/updates?view=reading");
  const updates = page.getByTestId("update");
  await expect(updates).toHaveCount(4);
  await expect(page.getByRole("navigation", { name: "Jump to a sender" })).toContainText("4 unread of 4");

  // Scroll until the third update is at the top: the two above it were on screen and passed.
  await page.mouse.move(700, 400);
  for (let i = 0; i < 60 && (await updates.nth(2).boundingBox())!.y > 120; i++) await page.mouse.wheel(0, 300);
  await expect(page.getByTestId("status-line")).toContainText("2 updates marked read.");
  expect(s.calls).toEqual(["read u1,u2"]);
  await expect(updates.nth(0)).toContainText("Marked read");
  await expect(updates.nth(1)).toContainText("Marked read");
  await expect(updates.nth(2)).toContainText("Unread");

  // z takes back that batch alone.
  await page.keyboard.press("z");
  await expect.poll(() => s.calls).toEqual(["read u1,u2", "undo u1,u2"]);
  await expect(updates.nth(0)).toContainText("Unread");

  // The undone updates stay unread when the column changes: hiding a sender (and its Undo) sends no second batch for them.
  await updates.nth(3).getByRole("button", { name: "Hide Mobiliteitsplatform here" }).click();
  await expect(updates).toHaveCount(3);
  await page.waitForTimeout(2500);
  expect(s.calls.filter((c) => c.startsWith("read"))).toEqual(["read u1,u2"]);
  await page.getByTestId("status-line").getByRole("button", { name: "Undo" }).click();
  await expect(updates).toHaveCount(4);
  await page.waitForTimeout(2500);
  expect(s.calls.filter((c) => c.startsWith("read"))).toEqual(["read u1,u2"]);

  // Space on a Jump to chip clicks it: the update the jump moves past the top stays unread.
  await updates.nth(0).focus();
  await page.getByRole("navigation", { name: "Jump to a sender" }).getByRole("button", { name: /Pakhuis Agenda/ }).focus();
  await page.keyboard.press(" ");
  await expect(updates.nth(2)).toBeFocused();
  await page.waitForTimeout(2500);
  expect(s.calls.filter((c) => c.startsWith("read"))).toEqual(["read u1,u2"]);

  // j scrolls to the next update, so the one it leaves above the top was read.
  await updates.nth(0).focus();
  await page.keyboard.press("j");
  await expect(updates.nth(1)).toBeFocused();
  await expect.poll(() => s.calls.filter((c) => c.startsWith("read"))).toEqual(["read u1,u2", "read u1"]);

  // n jumps to the next sender: from Stadslab Utrecht's first update past its second, to Pakhuis Agenda.
  await updates.nth(0).focus();
  await page.keyboard.press("n");
  await expect(updates.nth(2)).toBeFocused();
  await page.keyboard.press("n");
  await expect(updates.nth(3)).toBeFocused();

  // Hide a sender here, then Undo: Pakhuis Agenda leaves the column and comes back.
  await updates.nth(2).getByRole("button", { name: "Hide Pakhuis Agenda here" }).click();
  await expect(page.getByTestId("status-line")).toContainText("Pakhuis Agenda is hidden from the reading view. Their updates stay in the list.");
  await expect(updates).toHaveCount(3);
  await expect(page.getByText("Hidden from the reading view: agenda@pakhuis.test.")).toBeVisible();
  await page.getByTestId("status-line").getByRole("button", { name: "Undo" }).click();
  await expect(updates).toHaveCount(4);
  await expect(updates.nth(2)).toContainText("December at the Pakhuis");
  expect(s.calls.slice(-2)).toEqual(["hide agenda@pakhuis.test", "show agenda@pakhuis.test"]);

  // ↵ opens the focused update as a conversation; esc comes back to the reading view.
  await updates.nth(3).focus();
  await page.keyboard.press("Enter");
  await expect(page).toHaveURL(/\/message\/u4\?from=reading$/);
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("Freight routes and the new zone");
  await page.keyboard.press("Escape");
  await expect(page).toHaveURL(/\/stream\/updates\?view=reading$/);
  await expect(updates).toHaveCount(4);

  // Clear all, then Undo, still works from the reading view.
  await page.getByRole("button", { name: "Clear all" }).first().click();
  await expect(page.getByTestId("status-line")).toContainText("4 updates cleared.");
  await expect(page.getByText("Nothing to read yet")).toBeVisible();
  await page.getByTestId("status-line").getByRole("button", { name: "Undo" }).click();
  await expect(updates).toHaveCount(4);
  expect(s.calls).toContain("restore updates");
});

test("the end of the column marks the updates on screen read, and then says every update is read", async ({ page }) => {
  const s = await stub(page);
  for (const u of s.updates.slice(0, 2)) u.unread = false;
  // The two-second flush runs on Playwright's clock: everything scrolled past goes out as one batch.
  await page.clock.install();
  await page.goto("/stream/updates?view=reading");
  const updates = page.getByTestId("update");
  await expect(updates).toHaveCount(4);

  const end = page.getByText(/That is every update|You have read every update/);
  await page.mouse.move(700, 400);
  for (let i = 0; i < 80 && !(await end.isVisible()); i++) await page.mouse.wheel(0, 600);
  await expect(end).toHaveText("That is every update");
  await page.mouse.wheel(0, 600);
  await page.clock.runFor(2500);
  await expect.poll(() => s.calls).toEqual(["read u3,u4"]);
  await expect(end).toHaveText("You have read every update");
  await expect(page.getByTestId("status-line")).toContainText("2 updates marked read.");
});

test("the reading view says when there is nothing to read", async ({ page }) => {
  const s = await stub(page);
  s.updates = [];
  await page.goto("/stream/updates");
  await page.getByRole("link", { name: "Reading view" }).click();
  await expect(page.getByText("Nothing to read yet")).toBeVisible();
  // esc goes back to the list.
  await page.keyboard.press("Escape");
  await expect(page).toHaveURL(/\/stream\/updates$/);
});
