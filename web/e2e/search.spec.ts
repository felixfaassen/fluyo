import { expect, test, type Page, type Route } from "@playwright/test";

const json = (route: Route, body: unknown, status = 200) =>
  route.fulfill({ status, contentType: "application/json", body: JSON.stringify(body) });

const now = new Date().toISOString();
const msg = (id: string, name: string, subject: string, preview: string, extra: object = {}) => ({
  id, threadId: `t-${id}`, receivedAt: now, from: [{ name, email: `${name.split(" ")[0].toLowerCase()}@x.test` }], subject, preview, unread: false, ...extra,
});
const results = [
  msg("m1", "Ruben de Wit", "Workshop on the 14th: room and timing", "Good news: the upper room at the Pakhuis is ours.", { count: 6, in: "inbox", piles: ["toreply"], matches: ["pakhuis-floorplan.pdf"] }),
  msg("m2", "Sanne Vos", "Photos from the Pakhuis session", "The last batch is in the shared folder now.", { in: "archive" }),
  msg("m3", "Jeroen Kramer", "Open evening at the Pakhuis", "Doors open at 19:00.", { in: "trash" }),
];

// The API stubbed in the browser: search answers by its filters, and has=attachment with "roadmap" finds nothing.
async function stub(page: Page) {
  const asked: string[] = [];
  await page.route("**/auth/me", (r) => json(r, { user: "noor@x.test" }));
  await page.route("**/api/v1/mail/streams/*", (r) => json(r, { items: [] }));
  await page.route("**/api/v1/mail/folders", (r) => json(r, { items: [{ id: "b-hk", name: "Havenkwartier" }] }));
  await page.route("**/api/v1/mail/search?*", (r) => {
    const p = new URL(r.request().url()).searchParams;
    asked.push(p.toString());
    if (p.get("q")?.includes("roadmap") && p.get("hasAttachment")) return json(r, { items: [] });
    return json(r, { items: p.get("q")?.includes("pakhuis") ? results : [] });
  });
  const full = { ...results[0], to: [], cc: [], replyTo: [], text: "The upper room is ours.", attachments: [], streams: ["inbox"] };
  await page.route("**/api/v1/mail/threads/*", (r) => json(r, { items: [full], to: [], cc: [] }));
  await page.route("**/api/v1/mail/messages/**", (r) => (r.request().method() === "GET" ? json(r, full) : r.fulfill({ status: 204 })));
  return asked;
}

test("/ opens search from a stream page; the results carry their pills and open the conversation", async ({ page }) => {
  await stub(page);
  await page.goto("/");
  await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
  await page.keyboard.press("/");
  await expect(page.getByRole("searchbox", { name: "Search all mail" }).first()).toBeFocused();
  await page.keyboard.type("pakhuis");
  await page.keyboard.press("Enter");

  await expect(page).toHaveURL(/\/search\?q=pakhuis$/);
  await expect(page.getByRole("heading", { name: "3 conversations with “pakhuis”, newest first" })).toBeVisible();
  const rows = page.getByTestId("search-row");
  await expect(rows).toHaveCount(3);
  await expect(page.getByTestId("place-pill")).toHaveText(["In Inbox", "In Archive", "In Trash"]);
  await expect(rows.first()).toContainText("To reply");
  await expect(rows.first()).toContainText("pakhuis-floorplan.pdf");
  await expect(rows.first().locator("mark").first()).toHaveText("Pakhuis");
  await expect(page.getByRole("link", { name: "Inbox" }).first()).toHaveAttribute("href", "/");

  await rows.first().click();
  await expect(page).toHaveURL(/\/message\/m1$/);
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("Workshop on the 14th: room and timing");
});

test("a search that finds nothing says so, and its button clears the filter", async ({ page }) => {
  const asked = await stub(page);
  await page.goto("/search?q=pakhuis+roadmap&has=attachment");
  await expect(page.getByRole("heading", { name: "Nothing found for “pakhuis roadmap”" })).toBeVisible();
  await expect(page.getByRole("button", { name: "Has an attachment" })).toHaveAttribute("aria-pressed", "true");

  await page.getByRole("link", { name: "Clear the attachment filter" }).click();
  await expect(page).toHaveURL(/\/search\?q=pakhuis\+roadmap$/);
  await expect(page.getByRole("button", { name: "Has an attachment" })).toHaveAttribute("aria-pressed", "false");
  await expect(page.getByTestId("search-row")).toHaveCount(3);
  expect(asked).toEqual(["q=pakhuis+roadmap&limit=50&hasAttachment=true", "q=pakhuis+roadmap&limit=50"]);
});

test("a result opened right after typing stays open", async ({ page }) => {
  await stub(page);
  await page.goto("/search?q=pakhuis");
  await expect(page.getByTestId("search-row")).toHaveCount(3);
  await page.getByRole("searchbox", { name: "Search all mail" }).last().pressSequentially(" ");
  await page.getByTestId("search-row").first().click();
  await page.waitForTimeout(400); // past the typing delay
  await expect(page).toHaveURL(/\/message\/m1$/);
});

test("the selected last result is framed inside the results card, by an inset shadow", async ({ page }) => {
  await stub(page);
  await page.goto("/search?q=pakhuis");
  const rows = page.getByTestId("search-row");
  await expect(rows).toHaveCount(3);
  await page.evaluate(() => (document.activeElement as HTMLElement | null)?.blur()); // the keys act when no field has focus
  await page.keyboard.press("j");
  await page.keyboard.press("j");
  const last = rows.last();
  await expect(last).toHaveClass(/row-sel/);
  expect(await last.evaluate((el) => getComputedStyle(el).boxShadow)).toContain("inset");
  const row = (await last.boundingBox())!;
  const card = (await page.locator(".results").boundingBox())!;
  expect(row.x).toBeGreaterThanOrEqual(card.x);
  expect(row.y + row.height).toBeLessThanOrEqual(card.y + card.height);
  expect(row.x + row.width).toBeLessThanOrEqual(card.x + card.width);
});
