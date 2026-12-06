import { expect, test, type Page, type Route } from "@playwright/test";

const json = (route: Route, body: unknown, status = 200) =>
  route.fulfill({ status, contentType: "application/json", body: JSON.stringify(body) });

// A 2×2 PNG, made for this test.
const png = "e2e/fixtures/picture.png";
const now = new Date().toISOString();
const sender = "news@stadslab.test";
const update = { id: "u1", threadId: "u1", receivedAt: now, from: [{ name: "Stadslab Utrecht", email: sender }], subject: "Five street experiments", unread: false, text: "Five street experiments", pictures: 2 };

// The frame's own style, as baseCSS in internal/mail/article.go sends it.
const baseCSS = "html,body{margin:0!important}body{overflow-wrap:break-word;display:flow-root}img{max-width:100%;height:auto}";

// The document the server sends, with a script and an onerror left in as if the sanitiser had
// missed them: the frame's sandbox and CSP must stop both.
function doc(origin: string, allowed: boolean) {
  const cid = `${origin}/api/v1/mail/messages/u1/pictures/`;
  const csp = `default-src 'none'; script-src 'none'; style-src 'unsafe-inline'; img-src data: ${cid}${allowed ? " https:" : ""}`;
  const street = allowed ? `src="https://pics.example.test/street.png"` : "data-blocked";
  return `<!doctype html><html><head><meta charset="utf-8"><meta http-equiv="Content-Security-Policy" content="${csp}"><meta name="referrer" content="no-referrer"><style>${baseCSS}</style></head><body>` +
    // A sender's own margin on body: baseCSS overrides it, so the measured height holds everything.
    `<style>body{margin:16px}</style>` +
    `<h1>Stadslab</h1><img id="logo" src="${cid}logo%40stadslab" width="120" height="40" alt="Stadslab logo">` +
    `<img id="street" ${street} alt="The school street" onerror="parent.ran = 'onerror'">` +
    `<script>parent.ran = 'script'</script><p>Five experiments, <a href="https://stadslab.test/2027">read more</a>.</p></body></html>`;
}

async function stub(page: Page, origin: string) {
  const s = { allowed: false, calls: [] as string[], remote: 0 };
  await page.route("**/auth/me", (r) => json(r, { user: "felix" }));
  await page.route("**/api/v1/mail/streams/*", (r) => json(r, { items: [] }));
  // A newsletter that did not split: its one story shows the mail in its own layout.
  const story = { id: "u1.0", messageId: "u1", sender: update.from[0], receivedAt: now, unread: false, subject: update.subject, title: update.subject,
    lead: "", picture: null, link: "", site: "", images: "blocked", whole: true, plain: false, text: "" };
  await page.route("**/api/v1/mail/messages/u1/stories", (r) => json(r, { items: [story] }));
  await page.route("**/api/v1/mail/updates/hidden", (r) => json(r, { senders: [] }));
  await page.route("**/api/v1/mail/messages/u1/article", (r) =>
    json(r, { id: "u1", html: doc(origin, s.allowed), images: s.allowed ? "allowed" : "blocked", hero: "" }),
  );
  await page.route("**/api/v1/mail/messages/u1/pictures/*", (r) => r.fulfill({ status: 200, contentType: "image/png", path: png }));
  await page.route("https://pics.example.test/**", (r) => {
    s.remote++;
    return r.fulfill({ status: 200, contentType: "image/png", path: png });
  });
  await page.context().route("https://stadslab.test/**", (r) => r.fulfill({ status: 200, contentType: "text/html", body: "<p>Stadslab</p>" }));
  await page.route("**/api/v1/mail/senders/images", (r) => {
    const m = r.request().method();
    s.calls.push(`${m} ${r.request().postDataJSON().sender}`);
    s.allowed = m === "PUT";
    return r.fulfill({ status: 204 });
  });
  const message = { ...update, preview: "", to: [], cc: [], replyTo: [], attachments: [], streams: ["updates"] };
  await page.route("**/api/v1/mail/messages/u1", (r) => json(r, message));
  await page.route("**/api/v1/mail/threads/*", (r) => json(r, { items: [message], to: [], cc: [] }));
  return s;
}

const loaded = (page: Page, id: string) =>
  page.frameLocator('[data-testid="article-frame"]').locator(`#${id}`).evaluate((img: HTMLImageElement) => img.complete && img.naturalWidth > 0);

test("a newsletter that did not split shows in its own layout: nothing runs, web pictures wait for Show images, z blocks them again, and the conversation page shows the same", async ({ page, baseURL }) => {
  const s = await stub(page, new URL(baseURL ?? "").origin);
  await page.goto("/updates/story/u1.0");
  await expect(page.getByText("Fluyo found no separate stories in this newsletter, so it shows as Stadslab Utrecht sent it.")).toBeVisible();

  const frame = page.frameLocator('[data-testid="article-frame"]');
  await expect(frame.getByRole("heading", { name: "Stadslab" })).toBeVisible();
  await expect(page.getByTestId("article-frame")).toHaveAttribute("sandbox", "allow-same-origin");
  // The picture of the message itself shows; the one on the web waits.
  await expect.poll(() => loaded(page, "logo")).toBe(true);
  await expect(page.getByTestId("images-blocked")).toContainText("Images from Stadslab Utrecht are not loaded");
  expect(s.remote).toBe(0);

  // A link opens in a new tab, from this page.
  const [tab] = await Promise.all([page.waitForEvent("popup"), frame.getByRole("link", { name: "read more" }).click()]);
  await expect.poll(() => tab.url()).toContain("stadslab.test/2027");
  await tab.close();

  await page.getByRole("button", { name: "Show images from this sender" }).click();
  await expect.poll(() => s.calls).toEqual([`PUT ${sender}`]);
  await expect.poll(() => loaded(page, "street")).toBe(true);
  expect(s.remote).toBeGreaterThan(0);
  await expect(page.getByTestId("images-blocked")).toHaveCount(0);
  await expect(page.getByText("Images from Stadslab Utrecht load from now on.")).toBeVisible();

  // z takes the choice back: the picture is blocked again.
  await page.locator("body").press("z");
  await expect.poll(() => s.calls).toEqual([`PUT ${sender}`, `DELETE ${sender}`]);
  await expect(page.getByTestId("images-blocked")).toBeVisible();
  await expect(frame.locator("#street")).not.toHaveAttribute("src", /.+/);

  // Neither the script nor the onerror ran, and the frame is as tall as its content.
  expect(await page.evaluate(() => (window as unknown as { ran?: string }).ran)).toBeUndefined();
  const box = await page.getByTestId("article-frame").boundingBox();
  expect(box?.height ?? 0).toBeGreaterThan(100);
  // The h1 first has a top margin: the frame still holds the whole document, nothing is cut off at the bottom.
  expect(await frame.locator("html").evaluate((el) => el.scrollHeight <= el.clientHeight)).toBe(true);

  await page.goto("/message/u1");
  await expect(frame.getByRole("heading", { name: "Stadslab" })).toBeVisible();
  await expect.poll(() => loaded(page, "logo")).toBe(true);
  await expect(page.getByTestId("images-blocked")).toBeVisible();
  expect(await page.evaluate(() => (window as unknown as { ran?: string }).ran)).toBeUndefined();
});
