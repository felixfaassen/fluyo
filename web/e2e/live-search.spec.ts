import { expect, test, type Page, type Route } from "@playwright/test";

// Live search: typing shows the matching conversations without Enter (row 13 of the Mail canvas).

const json = (route: Route, body: unknown, status = 200, headers: Record<string, string> = {}) =>
  route.fulfill({ status, contentType: "application/json", headers, body: JSON.stringify(body) }).catch(() => {}); // an aborted search has no one to answer

const now = new Date().toISOString();
const msg = (id: string, name: string, subject: string, preview: string) => ({
  id, threadId: `t-${id}`, receivedAt: now, from: [{ name, email: `${name.split(" ")[0].toLowerCase()}@x.test` }], subject, preview, unread: false, in: "inbox",
});
const mail = [
  msg("m1", "Ruben de Wit", "Workshop at the Pakhuis", "The upper room is ours."),
  msg("m2", "Sanne Vos", "Your parcel", "The pakket arrives on Friday."),
  msg("m3", "Jeroen Kramer", "Open evening at the Pakhuis", "Doors open at 19:00."),
];
// Like the server: the last word matches the start of a word.
const found = (q: string) =>
  mail.filter((m) => q.toLowerCase().split(/\s+/).filter(Boolean).every((w) => `${m.subject} ${m.preview}`.toLowerCase().split(/\W+/).some((x) => x.startsWith(w))));

type Answer = (route: Route, q: string) => Promise<void> | void;

/** The API stubbed in the browser; answer decides how a search replies, by its q. */
async function stub(page: Page, answer: Answer = (r, q) => json(r, { items: found(q) })) {
  const asked: string[] = [];
  await page.route("**/auth/me", (r) => json(r, { user: "noor@x.test" }));
  await page.route("**/api/v1/mail/streams/*", (r) => json(r, { items: [] }));
  await page.route("**/api/v1/mail/folders", (r) => json(r, { items: [] }));
  await page.route("**/api/v1/mail/search?*", (r) => {
    const q = new URL(r.request().url()).searchParams.get("q") ?? "";
    asked.push(q);
    return answer(r, q);
  });
  const full = { ...mail[0], to: [], cc: [], replyTo: [], text: "The upper room is ours.", attachments: [], streams: ["inbox"] };
  await page.route("**/api/v1/mail/threads/*", (r) => json(r, { items: [full], to: [], cc: [] }));
  await page.route("**/api/v1/mail/messages/**", (r) => (r.request().method() === "GET" ? json(r, full) : r.fulfill({ status: 204 })));
  return asked;
}

const field = (page: Page) => page.locator("#search-q");
const rows = (page: Page) => page.getByTestId("search-row");

// Search opens from the Search chip in the page head (or /), with the focus in the results page's field.
async function fromStream(page: Page) {
  await page.goto("/stream/updates");
  await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
  await page.getByRole("link", { name: "Search all mail" }).click();
  await expect(field(page)).toBeFocused();
}

test("the sidebar has no search field; the Search chip sits in the head of every page with one", async ({ page }) => {
  await stub(page);
  for (const path of ["/", "/stream/updates", "/stream/toreply", "/stream/newsenders", "/stream/archive", "/stream/trash", "/message/m1"]) {
    await page.goto(path);
    await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
    const chip = page.getByRole("link", { name: "Search all mail" });
    await expect(chip, path).toBeVisible();
    await expect(chip).toHaveAttribute("aria-keyshortcuts", "/");
    await expect(page.locator("nav[aria-label=Mail] input")).toHaveCount(0);
  }
  await page.goto("/search?q=pak");
  await expect(rows(page)).toHaveCount(3);
  await expect(page.getByRole("link", { name: "Search all mail" })).toHaveCount(0); // the field is right there
});

test("on a phone the magnifier in the top bar opens search with its field focused", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await stub(page);
  await page.goto("/");
  await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
  await expect(page.getByRole("link", { name: "Search all mail" })).toHaveCount(1); // the head's chip is for desktop
  await page.locator(".topbar").getByRole("link", { name: "Search all mail" }).click();
  await expect(page).toHaveURL(/\/search$/);
  await expect(field(page)).toBeFocused();
});

test("the Search chip opens search, typing shows the results without Enter, the field keeps focus, and more letters narrow the list", async ({ page }) => {
  await stub(page);
  await fromStream(page);
  await page.keyboard.type("pak");
  await expect(rows(page)).toHaveCount(3);
  await expect(field(page)).toBeFocused();
  await expect(field(page)).toHaveValue("pak");
  expect(await field(page).evaluate((e: HTMLInputElement) => e.selectionStart)).toBe(3);
  await expect(page.getByRole("heading", { name: "3 conversations with “pak”, newest first" })).toBeVisible();

  await page.keyboard.type("h");
  await expect(rows(page)).toHaveCount(2);
  await expect(page).toHaveURL(/\/search\?q=pakh$/);
  await expect(field(page)).toBeFocused();
});

test("a slow answer for older text never replaces the newer one", async ({ page }) => {
  let slow: Route | undefined;
  await stub(page, (r, q) => (q === "pak" ? void (slow = r) : json(r, { items: found(q) })));
  await page.goto("/search?q=pak");
  await expect.poll(() => slow).toBeTruthy();
  await field(page).focus();
  await page.keyboard.press("End");
  await page.keyboard.type("h");
  await expect(rows(page)).toHaveCount(2);
  await json(slow!, { items: found("pak") }); // the first answer arrives last
  await page.waitForTimeout(300);
  await expect(rows(page)).toHaveCount(2);
});

test("a 429 keeps the last results with a quiet note, and the search tries once more", async ({ page }) => {
  let held: Route | undefined;
  let tries = 0;
  await stub(page, (r, q) => {
    if (q !== "pakh") return json(r, { items: found(q) });
    if (++tries === 1) return json(r, { title: "Too Many Requests", detail: "Slow down." }, 429, { "Retry-After": "1" });
    held = r;
  });
  await page.goto("/search?q=pak");
  await expect(rows(page)).toHaveCount(3);
  await field(page).focus();
  await page.keyboard.press("End");
  await page.keyboard.type("h");
  await expect(page.getByRole("heading", { name: "Still searching…" })).toBeVisible();
  await expect(rows(page)).toHaveCount(3);
  await expect(page.getByText("Search did not finish")).toHaveCount(0);
  await expect.poll(() => held, { timeout: 3000 }).toBeTruthy();
  await json(held!, { items: found("pakh") });
  await expect(rows(page)).toHaveCount(2);
  await expect(page.getByRole("heading", { name: "2 conversations with “pakh”, newest first" })).toBeVisible();
});

test("↓ then ↵ opens a result, Back returns to the results and Back again to the stream", async ({ page }) => {
  await stub(page);
  await fromStream(page);
  await page.keyboard.type("pakh");
  await expect(rows(page)).toHaveCount(2);
  await page.keyboard.press("ArrowDown");
  await expect(rows(page).first()).toBeFocused();
  await page.keyboard.press("j");
  await expect(rows(page).nth(1)).toBeFocused();
  await page.keyboard.press("k");
  await page.keyboard.press("Enter");
  await expect(page).toHaveURL(/\/message\/m1$/);

  await page.goBack();
  await expect(page).toHaveURL(/\/search\?q=pakh$/);
  await expect(rows(page)).toHaveCount(2);
  await page.goBack();
  await expect(page).toHaveURL(/\/stream\/updates$/);
});

test("↓ before the answer for the typed text moves into that answer once it is on screen", async ({ page }) => {
  let held: Route | undefined;
  await stub(page, (r, q) => (q === "pakh" ? void (held = r) : json(r, { items: found(q) })));
  await page.goto("/search?q=pak");
  await expect(rows(page)).toHaveCount(3);
  await field(page).focus();
  await page.keyboard.press("End");
  await page.keyboard.type("h");
  await page.keyboard.press("ArrowDown"); // within the pause: the three rows on screen are for "pak"
  await expect(field(page)).toBeFocused();
  await expect.poll(() => held).toBeTruthy();
  await json(held!, { items: found("pakh") });
  await expect(rows(page)).toHaveCount(2);
  await expect(rows(page).first()).toBeFocused();
});

test("esc in the field goes back to the stream page, without a new history entry", async ({ page }) => {
  await stub(page);
  await fromStream(page);
  await page.keyboard.type("pak");
  await expect(page).toHaveURL(/\/search\?q=pak$/);
  await expect(rows(page)).toHaveCount(3);
  await page.keyboard.press("Escape");
  await expect(page).toHaveURL(/\/stream\/updates$/);
  await page.goForward();
  await expect(page).toHaveURL(/\/search\?q=pak$/);
});

test("/ on a page opens search with the focus in its field", async ({ page }) => {
  await stub(page);
  await page.goto("/stream/updates");
  await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
  await page.keyboard.press("/");
  await expect(page).toHaveURL(/\/search$/);
  await expect(field(page)).toBeFocused();
  await page.keyboard.type("pak");
  await expect(rows(page)).toHaveCount(3);
});

test("esc on a search opened from its address goes to the Inbox", async ({ page }) => {
  await stub(page);
  await page.goto("/search?q=pak");
  await expect(rows(page)).toHaveCount(3);
  await field(page).focus();
  await page.keyboard.press("Escape");
  await expect(page).toHaveURL(/\/$/);
});

test("esc on a search opened from its address stays in Fluyo after a result and Back, and follows the back link", async ({ page }) => {
  await stub(page);
  await page.goto("/search?q=pak");
  await expect(rows(page)).toHaveCount(3);
  await rows(page).first().click();
  await expect(page).toHaveURL(/\/message\/m1$/);
  await page.goBack();
  await expect(rows(page)).toHaveCount(3);
  const back = await page.locator("[data-back]").getAttribute("href");
  await field(page).focus();
  await page.keyboard.press("Escape");
  await expect.poll(() => page.url()).toMatch(new RegExp(`^http://[^/]+${back}$`)); // history.back() here would leave the app
});
