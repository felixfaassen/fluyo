import { expect, test, type Page, type Route } from "@playwright/test";

const json = (route: Route, body: unknown, status = 200) =>
  route.fulfill({ status, contentType: "application/json", body: JSON.stringify(body) });

type Draft = { id: string; savedAt: string; to: { name?: string; email: string }[]; cc: unknown[]; bcc: unknown[]; subject: string; text: string; attachments: unknown[] };

// A stubbed mail server for New message: the people to suggest, Drafts (each save a new id in place of
// the one it names), uploads up to 60 bytes, and sending, which takes the draft out of Drafts.
async function stub(page: Page, opts: { failSend?: boolean } = {}) {
  const drafts: Draft[] = [];
  const calls: { op: string; body?: Record<string, unknown> }[] = [];
  let n = 0;
  await page.route("**/auth/me", (r) => json(r, { user: "noor@x.test" }));
  await page.route("**/api/v1/mail/streams/*", (r) => json(r, { items: [] }));
  await page.route("**/api/v1/mail/folders", (r) => json(r, { items: [] }));
  await page.route((u) => /\/api\/v1\/mail\/(compose|drafts|attachments|messages$)/.test(u.pathname), async (r) => {
    const req = r.request();
    const path = new URL(req.url()).pathname.replace("/api/v1/mail/", "");
    const body = req.headers()["content-type"] === "application/json" ? req.postDataJSON() : undefined;
    if (path === "compose")
      return json(r, { people: [{ name: "Femke Hoogland", email: "femke@hoogland.nl" }, { name: "Ruben de Wit", email: "ruben@dewit.nl" }], maxUpload: 60 });
    if (path === "attachments") {
      const name = new URL(req.url()).searchParams.get("name")!;
      const size = req.postDataBuffer()?.length ?? 0;
      calls.push({ op: `upload ${name}` });
      return json(r, { blobId: `blob-${name}`, name, type: req.headers()["content-type"], size }, 201);
    }
    if (path === "messages") {
      calls.push({ op: "send", body });
      if (opts.failSend) return json(r, { detail: "busy" }, 502);
      const i = drafts.findIndex((d) => d.id === body.draft);
      if (body.draft && i < 0) return json(r, { detail: "not found" }, 404);
      if (i >= 0) drafts.splice(i, 1);
      return json(r, { id: "sent-1" }, 201);
    }
    if (path === "drafts" && req.method() === "GET")
      return json(r, { items: drafts.map((d) => ({ id: d.id, savedAt: d.savedAt, to: d.to, subject: d.subject, preview: d.text })) });
    if (path === "drafts") {
      calls.push({ op: "save", body });
      const i = drafts.findIndex((d) => d.id === body.draft);
      if (body.draft && i < 0) return json(r, { detail: "not found" }, 404);
      if (i >= 0) drafts.splice(i, 1);
      const d = { cc: [], bcc: [], to: [], subject: "", text: "", attachments: [], ...body, id: `d${++n}`, savedAt: new Date().toISOString() } as Draft;
      drafts.unshift(d);
      return json(r, { id: d.id }, 201);
    }
    const id = decodeURIComponent(path.split("/")[1]);
    if (req.method() === "DELETE") {
      calls.push({ op: `delete ${id}` });
      drafts.splice(drafts.findIndex((d) => d.id === id), 1);
      return r.fulfill({ status: 204 });
    }
    return json(r, drafts.find((d) => d.id === id) ?? {}, drafts.some((d) => d.id === id) ? 200 : 404);
  });
  return { drafts, calls };
}

// Picks a file of n bytes in the file picker, as the browser hands it to the page.
const attach = (page: Page, name: string, type: string, n: number) =>
  page.getByTestId("file-picker").evaluate((el: HTMLInputElement, [name, type, n]) => {
    const dt = new DataTransfer();
    dt.items.add(new File(["x".repeat(Number(n))], String(name), { type: String(type) }));
    el.files = dt.files;
    el.dispatchEvent(new Event("change", { bubbles: true }));
  }, [name, type, n] as const);

test("c opens New message: a suggestion picked, saved as a draft, opened again from Drafts, a file added and removed, ctrl+enter sends", async ({ page }) => {
  const s = await stub(page);
  await page.goto("/");
  await expect(page.getByTestId("write")).toBeVisible();
  await page.keyboard.press("c");
  await expect(page.getByRole("heading", { name: "New message" })).toBeVisible();

  await page.getByRole("combobox", { name: "To" }).fill("fem");
  await expect(page.getByRole("listbox", { name: "People you mailed with" }).getByRole("option")).toHaveCount(1);
  await expect(page.getByRole("option", { name: /Femke Hoogland/ })).toContainText("femke@hoogland.nl");
  await page.keyboard.press("Enter");
  await expect(page.getByRole("button", { name: "Remove Femke Hoogland" })).toBeVisible();
  await page.getByTestId("subject").fill("Travel costs November");
  await page.getByTestId("body").fill("Hi Femke,\n\nHere are the travel costs.");
  await expect(page.getByTestId("saved")).toContainText("Draft saved");
  expect(s.drafts).toHaveLength(1);
  expect(s.drafts[0].to).toEqual([{ name: "Femke Hoogland", email: "femke@hoogland.nl" }]);

  // Leave and open it again from Drafts.
  await page.getByRole("link", { name: "Inbox" }).first().click();
  await page.getByRole("link", { name: /Drafts/ }).click();
  await page.getByTestId("draft-row").click();
  await expect(page.getByTestId("subject")).toHaveValue("Travel costs November");
  await expect(page.getByRole("button", { name: "Remove Femke Hoogland" })).toBeVisible();

  // A file attached and removed, another kept; one over the limit is not attached.
  await attach(page, "wrong.pdf", "application/pdf", 10);
  await expect(page.getByTestId("attachment")).toContainText("10 bytes");
  await page.getByRole("button", { name: "Remove wrong.pdf" }).click();
  await expect(page.getByTestId("attachment")).toHaveCount(0);
  await attach(page, "ns-november.pdf", "application/pdf", 20);
  await expect(page.getByTestId("attachment")).toContainText("20 bytes");
  await attach(page, "dashcam.mp4", "video/mp4", 50);
  await expect(page.getByTestId("compose-problem")).toContainText("Too large to attach.");
  await page.getByRole("button", { name: "Remove dashcam.mp4" }).click();
  await expect(page.getByTestId("compose-problem")).toHaveCount(0);

  await page.getByTestId("body").press("Control+Enter");
  await expect(page.getByTestId("status-line")).toHaveText("Sent to Femke.");
  const sent = s.calls.find((c) => c.op === "send")!.body!;
  expect(sent.attachments).toEqual([{ blobId: "blob-ns-november.pdf", name: "ns-november.pdf", type: "application/pdf", size: 20 }]);
  expect(sent.draft).toMatch(/^d\d+$/);
  expect(s.drafts).toHaveLength(0);
});

test("an address that is not one blocks Send with the reason", async ({ page }) => {
  const s = await stub(page);
  await page.goto("/compose");
  await page.getByRole("combobox", { name: "To" }).fill("daan@mulder");
  await page.keyboard.press("Enter");
  await expect(page.getByTestId("bad-address")).toContainText("daan@mulder");
  await page.getByTestId("body").fill("Hi");
  await page.getByTestId("body").press("Control+Enter");
  await expect(page.getByTestId("compose-problem")).toHaveText("Not sent yet. “daan@mulder” is not a mail address. Correct it or remove it, then send.");
  expect(s.calls.some((c) => c.op === "send")).toBe(false);
});

test("a send that fails keeps the message and offers Try again", async ({ page }) => {
  await stub(page, { failSend: true });
  await page.goto("/compose");
  await page.getByRole("combobox", { name: "To" }).fill("ruben@dewit.nl,");
  await page.getByTestId("body").fill("Agenda attached.");
  await page.getByRole("button", { name: "Send" }).click();
  await expect(page.getByTestId("compose-problem")).toContainText("Your message is kept in Drafts");
  await expect(page.getByRole("button", { name: "Try again" })).toBeVisible();
  await expect(page.getByTestId("body")).toHaveValue("Agenda attached.");
});

test("Discard and esc ask first when something was written", async ({ page }) => {
  const s = await stub(page);
  await page.goto("/compose");
  await page.getByTestId("body").fill("Half a thought");
  await expect(page.getByTestId("saved")).toContainText("Draft saved");

  await page.getByTestId("body").press("Escape");
  await expect(page.getByRole("alertdialog", { name: "Leave this message?" })).toBeVisible();
  await page.getByRole("button", { name: "Keep writing" }).click();
  await expect(page.getByTestId("body")).toHaveValue("Half a thought");

  await page.getByRole("button", { name: "Discard" }).click();
  const dialog = page.getByRole("alertdialog", { name: "Discard this draft?" });
  await expect(dialog).toBeVisible();
  await dialog.getByRole("button", { name: "Discard" }).click();
  await expect(page.getByTestId("status-line")).toHaveText("Draft discarded.");
  expect(s.calls.map((c) => c.op)).toContain("delete d1");
  expect(s.drafts).toHaveLength(0);
});

test("a draft deleted elsewhere is saved anew, and sending it still works", async ({ page }) => {
  const s = await stub(page);
  await page.goto("/compose");
  await page.getByRole("combobox", { name: "To" }).fill("ruben@dewit.nl,");
  await page.getByTestId("body").fill("Agenda");
  await expect(page.getByTestId("saved")).toContainText("Draft saved");
  s.drafts.splice(0); // deleted in another mail app

  await page.getByTestId("body").fill("Agenda for the 14th");
  await expect.poll(() => s.drafts.map((d) => d.text)).toEqual(["Agenda for the 14th"]);
  await expect(page.getByTestId("saved")).toContainText("Draft saved");
  s.drafts.splice(0); // and again, just before sending

  await page.getByTestId("body").press("Control+Enter");
  await expect(page.getByTestId("status-line")).toHaveText("Sent to ruben.");
  const sends = s.calls.filter((c) => c.op === "send");
  expect(sends).toHaveLength(2);
  expect(sends[1].body!.draft).toBe("d3");
  expect(s.drafts).toHaveLength(0);
});

test("Write on an open draft starts a new message and keeps the draft", async ({ page }) => {
  const s = await stub(page);
  await page.goto("/compose");
  await page.getByTestId("subject").fill("Agenda for the 14th");
  await expect(page).toHaveURL(/\/compose\/d1$/);
  await page.getByTestId("write").click();
  await expect(page).toHaveURL(/\/compose$/);
  await expect(page.getByTestId("subject")).toHaveValue("");
  await expect(page.getByTestId("saved")).toHaveText("");
  await page.waitForTimeout(2000); // a pause: nothing written, nothing saved
  expect(s.drafts.map((d) => d.subject)).toEqual(["Agenda for the 14th"]);
});
