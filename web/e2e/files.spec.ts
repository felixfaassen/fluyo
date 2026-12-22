import { expect, test, type Page, type Route } from "@playwright/test";

const json = (route: Route, body: unknown, status = 200) =>
  route.fulfill({ status, contentType: "application/json", body: JSON.stringify(body) });

const now = new Date().toISOString();
const file = (n: number, name: string, kind: string, sender: string, subject: string) => ({
  blobId: `b${n}`, name, type: kind === "pdf" ? "application/pdf" : "image/png", kind, size: 2_400_000, messageId: `m${n}`, threadId: `t${n}`,
  from: [{ name: sender, email: `${sender.split(" ")[0].toLowerCase()}@x.test` }], subject, receivedAt: now,
});
const all = [
  file(1, "pakhuis-floorplan.png", "image", "Ruben de Wit", "Workshop on the 14th: room and timing"),
  file(2, "freight-report-v3.pdf", "pdf", "Lotte Smeets", "Draft report v3, comments by Friday?"),
  file(3, "invoice-2026-118.pdf", "pdf", "Drukkerij Van Os", "Invoice 2026-118 for the workshop agendas"),
];

// The API stubbed in the browser: Files answers by kind and by name; Spreadsheets takes one page
// without files before it finds one, as a rare type does on a big mailbox.
async function stub(page: Page) {
  await page.route("**/auth/me", (r) => json(r, { user: "noor@x.test" }));
  await page.route("**/api/v1/mail/streams/*", (r) => json(r, { items: [] }));
  await page.route("**/api/v1/mail/folders", (r) => json(r, { items: [] }));
  await page.route("**/api/v1/mail/files?*", (r) => {
    const p = new URL(r.request().url()).searchParams;
    const q = p.get("q") ?? "";
    if (p.get("kind") === "sheet") {
      return p.get("cursor") === "500"
        ? json(r, { files: [{ ...file(9, "travel-costs.xlsx", "sheet", "Noor Bakker", "Travel costs"), type: "text/csv" }] })
        : json(r, { files: [], next: "500" });
    }
    return json(r, { files: all.filter((f) => (!p.get("kind") || f.kind === p.get("kind")) && f.name.includes(q)) });
  });
  await page.route("**/api/v1/mail/files/b2?*", (r) =>
    r.fulfill({ status: 200, contentType: "application/pdf", headers: { "Content-Disposition": 'attachment; filename="freight-report-v3.pdf"' }, body: "%PDF-1.4" }));
  const full = { id: "m2", threadId: "t2", receivedAt: now, from: all[1].from, subject: all[1].subject, preview: "", to: [], cc: [], replyTo: [], text: "v3 attached.", attachments: [{ blobId: "b2", name: "freight-report-v3.pdf", type: "application/pdf", size: 8 }], streams: ["inbox"] };
  await page.route("**/api/v1/mail/threads/*", (r) => json(r, { items: [full], to: [], cc: [] }));
  await page.route("**/api/v1/mail/messages/**", (r) => (r.request().method() === "GET" ? json(r, full) : r.fulfill({ status: 204 })));
}

test("Attachments: filter to PDFs, search a name with /, ↵ opens the conversation, a file downloads", async ({ page }) => {
  await stub(page);
  await page.goto("/");
  await page.getByRole("navigation", { name: "Mail" }).getByRole("link", { name: "Attachments" }).click();
  await expect(page).toHaveURL(/\/attachments$/);
  await expect(page.getByTestId("file-row")).toHaveCount(3);

  await page.getByRole("button", { name: "PDFs" }).click();
  await expect(page).toHaveURL(/\/attachments\?kind=pdf$/);
  await expect(page.getByRole("heading", { name: "PDFs, newest first" })).toBeVisible();
  await expect(page.getByTestId("file-row")).toHaveCount(2);

  await page.locator("main").click({ position: { x: 1, y: 1 } });
  await page.keyboard.press("/");
  await expect(page.getByRole("searchbox", { name: "Search attachments" })).toBeFocused();
  await page.keyboard.type("freight");
  await expect(page).toHaveURL(/\/attachments\?q=freight&kind=pdf$/);
  const rows = page.getByTestId("file-row");
  await expect(rows).toHaveCount(1);
  await expect(rows.first().locator("mark")).toHaveText("freight");

  const download = page.waitForEvent("download");
  await rows.first().getByRole("link", { name: "Download freight-report-v3.pdf" }).click();
  expect((await download).suggestedFilename()).toBe("freight-report-v3.pdf");

  await page.getByRole("searchbox", { name: "Search attachments" }).focus();
  await page.keyboard.press("ArrowDown");
  await expect(rows.first().getByRole("link", { name: "freight-report-v3.pdf", exact: true })).toBeFocused();
  await page.keyboard.press("Enter");
  await expect(page).toHaveURL(/\/message\/m2$/);
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("Draft report v3, comments by Friday?");

  // The file in the message is the same download as on Files.
  const inMail = page.getByRole("link", { name: "Download freight-report-v3.pdf" });
  await expect(inMail).toHaveAttribute("href", "/api/v1/mail/files/b2?name=freight-report-v3.pdf&type=application%2Fpdf");
  const again = page.waitForEvent("download");
  await inMail.click();
  expect((await again).suggestedFilename()).toBe("freight-report-v3.pdf");
});

test("Attachments: a rare type looks further through older mail until it finds one; j walks the files", async ({ page }) => {
  await stub(page);
  await page.goto("/attachments?kind=sheet");
  await expect(page.getByTestId("file-row")).toHaveCount(1);
  await expect(page.getByTestId("file-row")).toContainText("travel-costs.xlsx");

  await page.goto("/attachments");
  await expect(page.getByTestId("file-row")).toHaveCount(3);
  await page.locator("main").click({ position: { x: 1, y: 1 } });
  await page.keyboard.press("j"); // the first file is selected on arrival
  await expect(page.getByTestId("selection-said")).toHaveText("freight-report-v3.pdf, from Lotte Smeets, 2 of 3");
});

test("Attachments: the old /files address lands on Attachments", async ({ page }) => {
  await stub(page);
  await page.goto("/files?kind=pdf");
  await expect(page).toHaveURL(/\/attachments\?kind=pdf$/);
  await expect(page.getByRole("heading", { level: 1, name: "Attachments" })).toBeVisible();
});

test("Attachments: a search without a match says so and clears", async ({ page }) => {
  await stub(page);
  await page.goto("/attachments?q=kwartaalcijfers");
  await expect(page.getByRole("heading", { name: "No files match “kwartaalcijfers”" })).toBeVisible();
  await page.getByRole("link", { name: "Clear the search" }).click();
  await expect(page).toHaveURL(/\/attachments$/);
  await expect(page.getByTestId("file-row")).toHaveCount(3);
});

test("Attachments: an older page that fails says so, and Try again loads it", async ({ page }) => {
  await stub(page);
  let refused = 0; // latest() retries a 429 once by itself, so page 2 fails twice
  await page.route("**/api/v1/mail/files?*", (r) => {
    if (new URL(r.request().url()).searchParams.get("cursor") !== "p2") return json(r, { files: all, next: "p2" });
    if (refused++ < 2) return r.fulfill({ status: 429, headers: { "Retry-After": "1" }, contentType: "application/problem+json", body: JSON.stringify({ detail: "slow down" }) });
    return json(r, { files: [file(4, "zone-map-2027.jpg", "image", "Marloes Visser", "Zones")] });
  });
  await page.goto("/attachments");
  await expect(page.getByTestId("file-row")).toHaveCount(3);
  await expect(page.getByText("Older files did not load.")).toBeVisible();
  await page.getByRole("button", { name: "Try again" }).click();
  await expect(page.getByTestId("file-row")).toHaveCount(4);
  await expect(page.getByText("Older files did not load.")).toBeHidden();
});
