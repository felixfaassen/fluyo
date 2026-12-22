import { expect, test, type Page, type Route } from "@playwright/test";
import type { BookingPage, Offers, OwnStyle, PageStyle } from "../src/lib/api";

const json = (route: Route, body: unknown, status = 200) =>
  route.fulfill({ status, contentType: "application/json", body: JSON.stringify(body) });

const link = "abcdefghijklmnopqrstuvwxyz";
// The policy fluyo serve sends with /book/ and /t/ (internal/web PublicCSP), with cdn.example.com allowed.
const csp = "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data: https://cdn.example.com https://*.cdn.example.com; " +
  "font-src 'self' data: https://cdn.example.com https://*.cdn.example.com; connect-src 'self'; manifest-src 'self'; base-uri 'none'; " +
  "form-action 'self'; object-src 'none'; frame-ancestors 'none'";
// A red square: the logo, as a data: URL.
const logo = "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8DwHwAFBQIAX8jx0gAAAABJRU5ErkJggg==";
const brand = `.fluyo-title { color: rgb(179, 38, 30); }
.fluyo-logo { display: block; width: 120px; height: 40px; background: url(${logo}) left / contain no-repeat; }`;

// The demo person's booking page, with the organisation's sheet named in styles and served as text/css,
// the page itself under the public pages' Content-Security-Policy.
async function publicPage(page: Page, sheet: string) {
  const outside: string[] = [];
  await page.route("**/auth/me", (r) => json(r, { detail: "sign in" }, 401));
  await page.route((u) => u.pathname === `/book/${link}`, async (r) => {
    const res = await r.fetch();
    await r.fulfill({ response: res, headers: { ...res.headers(), "content-security-policy": csp } });
  });
  await page.route((u) => u.pathname === `/api/v1/book/${link}`, (r) => json(r, {
    name: "Noor Bakker", title: "Intro call with Noor", timeZone: "Europe/Amsterdam", lengths: [30, 60], minutes: 30, until: "2027-01-20T00:00:00Z",
    slots: [{ start: "2026-12-14T08:00:00Z", end: "2026-12-14T08:30:00Z" }, { start: "2026-12-14T12:00:00Z", end: "2026-12-14T12:30:00Z" }],
    styles: ["/api/v1/style/org.css"],
  } satisfies Offers));
  await page.route("**/api/v1/style/org.css", (r) => r.fulfill({ contentType: "text/css; charset=utf-8", body: sheet }));
  await page.route("https://evil.test/**", (r) => { outside.push(r.request().url()); return r.abort(); });
  const blocked: string[] = [];
  page.on("console", (m) => { if (m.type() === "error" && m.text().includes("Content Security Policy")) blocked.push(m.text()); });
  return { outside, blocked };
}

test.beforeEach(async ({ page }) => {
  await page.clock.setFixedTime(new Date("2026-12-01T08:00:00Z"));
});

test("the organisation's sheet gives the booking page its colour and logo; an outside URL is blocked by the CSP", async ({ page }) => {
  const s = await publicPage(page, `${brand}\n.fluyo-host { background-image: url(https://evil.test/track.png); }`);
  await page.goto(`/book/${link}`);
  const title = page.getByRole("heading", { name: "Intro call with Noor" });
  await expect(title).toHaveCSS("color", "rgb(179, 38, 30)");
  const mark = page.locator(".fluyo-logo").first();
  await expect(mark).toBeVisible();
  await expect(mark).toHaveCSS("background-image", /data:image\/png/);
  // The pin sheet follows the organisation's, and the app's own CSP errors are none: only the outside picture.
  await expect(page.locator('link[href="/book-pin.css"]')).toHaveCount(1);
  await expect.poll(() => s.blocked.length).toBeGreaterThan(0);
  expect(s.blocked.every((m) => m.includes("evil.test"))).toBe(true);
  expect(s.outside).toEqual([]);
  await page.screenshot({ path: "test-results/booking-style-page.png", fullPage: true });

  // Leaving the page takes the sheets with it: the app never carries them.
  await page.evaluate(() => history.pushState({}, "", "/login"));
  await page.evaluate(() => dispatchEvent(new PopStateEvent("popstate")));
  await expect(page.locator('link[href="/api/v1/style/org.css"]')).toHaveCount(0);
});

test("a sheet that hides the booking controls and the privacy notice leaves them on screen", async ({ page }) => {
  await publicPage(page, `
.fluyo-days, .fluyo-day, .fluyo-slot, .fluyo-next, .fluyo-privacy, .fluyo-length { display: none !important; visibility: hidden !important; opacity: 0 !important; }
html body .fluyo-page .fluyo-card .fluyo-times .fluyo-slots { position: absolute !important; clip-path: inset(50%) !important; }
@layer brand { .fluyo-card, .fluyo-fields, .fluyo-submit, .fluyo-input { display: none !important; } }
.fluyo-page { visibility: hidden; }`);
  await page.goto(`/book/${link}`);
  const visible = async (name: string | RegExp) => {
    const el = page.getByRole("button", { name, exact: typeof name === "string" });
    await expect(el).toBeVisible();
    await expect(el).toHaveCSS("opacity", "1");
  };
  await visible("Monday 14 December, picked");
  await visible("09:00");
  await visible("1 hour");
  await expect(page.locator(".fluyo-slots").first()).toHaveCSS("position", "static");
  await expect(page.locator(".fluyo-slots").first()).toHaveCSS("clip-path", "none");
  await expect(page.getByText("This page shows only free or taken")).toBeVisible();
  await page.getByRole("button", { name: "09:00", exact: true }).click();
  await page.getByRole("button", { name: "Next: your details" }).click();
  await expect(page.getByLabel("Your name")).toBeVisible();
  await expect(page.getByLabel("Your mail address")).toBeVisible();
  await visible("Book 09:00");
  await page.screenshot({ path: "test-results/booking-style-hidden.png", fullPage: true });
});

// The save check refuses a sheet that names fluyo-pin; this is one that got past it anyway, and the
// ways to make the controls unusable or shrink them away that the pin covers too.
test("a sheet that writes into the pin's layer, or makes the controls unusable, still leaves them on screen and working", async ({ page }) => {
  await publicPage(page, `
@layer fluyo-pin.x { .fluyo-privacy, .fluyo-slot { display: none !important; } }
@layer fluyo-pin { html body #app .fluyo-page p.fluyo-privacy, html body #app .fluyo-page button.fluyo-next { display: none !important; visibility: hidden !important; } }
.fluyo-slot, .fluyo-next, .fluyo-day, .fluyo-submit { pointer-events: none !important; }
.fluyo-card { transform: scale(0) !important; max-height: 0 !important; overflow: hidden !important; }
.fluyo-times { scale: 0 !important; filter: opacity(0) !important; }
.fluyo-days { zoom: 0.01 !important; mask: linear-gradient(transparent, transparent) !important; }`);
  await page.goto(`/book/${link}`);
  await expect(page.getByText("This page shows only free or taken")).toBeVisible();
  const card = page.locator(".fluyo-card").first();
  await expect(card).toHaveCSS("transform", "none");
  await expect(card).toHaveCSS("max-height", "none");
  await expect(card).toHaveCSS("overflow", "visible");
  await expect(page.locator(".fluyo-times")).toHaveCSS("scale", "none");
  await expect(page.locator(".fluyo-times")).toHaveCSS("filter", "none");
  await expect(page.locator(".fluyo-days")).toHaveCSS("zoom", "1");
  const slot = page.getByRole("button", { name: "09:00", exact: true });
  await expect(slot).toBeVisible();
  await expect(slot).toHaveCSS("pointer-events", "auto");
  // A real click, which Playwright refuses on an element that does not take it.
  await slot.click();
  await expect(slot).toHaveAttribute("aria-pressed", "true");
  await page.getByRole("button", { name: "Next: your details" }).click();
  await expect(page.getByLabel("Your name")).toBeVisible();
  await expect(page.getByRole("button", { name: "Book 09:00" })).toBeVisible();
});

test("the person's own sheet shows in the preview before it is saved, on top of the organisation's", async ({ page }) => {
  const st: BookingPage = {
    on: true, title: "Intro call with Noor", lengths: [30], timeZone: "Europe/Amsterdam", bufferBefore: 0, bufferAfter: 0, noticeMinutes: 240, aheadDays: 28, maxPerDay: 0,
    hours: { mon: [{ start: "09:00", end: "17:00" }], tue: [], wed: [], thu: [], fri: [], sat: [], sun: [] },
    link: `https://fluyo.test/book/${link}`, ready: true, name: "Noor Bakker", policy: { allowed: true, maxAheadDays: 56, minNoticeMinutes: 0, outsideAgents: true },
    own: { aheadDays: 28, noticeMinutes: 240 },
  };
  const own: OwnStyle = { css: "", allowed: true, org: ".fluyo-page { --accent: rgb(11, 110, 79); }", domains: [] };
  const puts: string[] = [];
  await page.route("**/auth/me", (r) => json(r, { user: "noor@x.test" }));
  await page.route("**/api/v1/mail/**", (r) => json(r, { items: [] }));
  await page.route("**/api/v1/calendar/bookings", (r) => json(r, { items: [] }));
  await page.route("**/api/v1/settings/booking", (r) => json(r, st));
  await page.route("**/api/v1/settings/booking/style", (r) => {
    if (r.request().method() === "PUT") {
      own.css = r.request().postDataJSON().css;
      puts.push(own.css);
    }
    return json(r, own);
  });
  await page.goto("/settings/booking");
  await expect(page.getByRole("heading", { name: "Your page’s look" })).toBeVisible();
  const preview = page.frameLocator('[data-testid="own-style-preview"]');
  await expect(preview.getByRole("heading", { name: "Intro call with Noor" })).toBeVisible();
  // The organisation's sheet is already in the preview.
  await expect(preview.locator(".fluyo-slot").first()).toBeVisible();
  await expect(preview.locator(".fluyo-next")).toHaveCSS("background-color", "rgb(11, 110, 79)");

  await page.getByTestId("own-style-css").fill(brand);
  await expect(page.getByText("Preview, not saved yet")).toBeVisible();
  await expect(preview.getByRole("heading", { name: "Intro call with Noor" })).toHaveCSS("color", "rgb(179, 38, 30)");
  await expect(preview.locator(".fluyo-logo").first()).toBeVisible();
  expect(puts).toEqual([]);
  await page.screenshot({ path: "test-results/booking-style-preview.png", fullPage: true });
  await page.getByRole("button", { name: "Save look" }).click();
  await expect.poll(() => puts).toEqual([brand]);
  await expect(page.getByText("Preview", { exact: true })).toBeVisible();
});

test("an admin previews the organisation’s look, is told what a refused sheet breaks, and saves it", async ({ page }) => {
  const style: PageStyle = { css: "", peopleMayAdd: false, domains: [] };
  const puts: PageStyle[] = [];
  await page.route("**/auth/me", (r) => json(r, { user: "noor@x.test", admin: true }));
  await page.route("**/api/v1/mail/**", (r) => json(r, { items: [] }));
  await page.route("**/api/v1/admin/booking", (r) => json(r, { allowed: true, maxAheadDays: 56, minNoticeMinutes: 0, outsideAgents: true }));
  await page.route("**/api/v1/settings/signature**", (r) => json(r, { template: "", name: "", role: "", phone: "", accountName: "Noor Bakker", email: "noor@x.test", booking: "", signature: "", html: { mode: "" }, signatureHtml: "", admin: true, addToNew: true, addToReplies: true }));
  await page.route("**/api/v1/admin/booking/style", (r) => {
    if (r.request().method() === "PUT") {
      const p = r.request().postDataJSON() as PageStyle;
      if (p.css.includes("@import")) return json(r, { detail: "invalid input: @import is not allowed; put the rules in this style sheet itself" }, 400);
      Object.assign(style, p);
      puts.push({ ...p });
    }
    return json(r, style);
  });
  await page.goto("/admin#adm-style");
  await expect(page.getByRole("heading", { name: "Booking page look" })).toBeVisible();
  const preview = page.frameLocator('[data-testid="org-style-preview"]');
  await expect(preview.getByRole("heading", { name: "Book a time with Noor Bakker" })).toBeVisible();
  await page.getByTestId("org-style-css").fill(`@import "https://evil.test/a.css";\n${brand}`);
  await expect(preview.locator(".fluyo-logo").first()).toBeVisible();
  await page.getByRole("button", { name: "Save look" }).click();
  await expect(page.getByRole("alert")).toContainText("@import is not allowed");
  await page.getByTestId("org-style-css").fill(brand);
  await page.getByRole("switch", { name: "People may add their own style" }).click();
  await page.getByTestId("style-domains").fill("fonts.gstatic.com, cdn.example.com");
  await page.getByRole("button", { name: "Save look" }).click();
  await expect.poll(() => puts.at(-1)).toEqual({ css: brand, peopleMayAdd: true, domains: ["fonts.gstatic.com", "cdn.example.com"] });
  await expect(page.getByRole("button", { name: "Save look" })).toBeDisabled();
});
