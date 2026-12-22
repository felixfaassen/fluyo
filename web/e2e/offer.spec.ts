import { expect, test, type Page, type Route } from "@playwright/test";
import type { OfferMade, OfferPage } from "../src/lib/api";
import { people, server, stub } from "./calendar-stub";

const json = (route: Route, body: unknown, status = 200) =>
  route.fulfill({ status, contentType: "application/json", body: JSON.stringify(body) });

const link = "abcdefghijklmnopqrstuvwxyz";
// The preview server's origin (baseURL in playwright.config.ts: its port comes from E2E_PORT).
let origin = "";

// Offer times (Calendar canvas row 7): Noor draws three times in a new mail to Tomás, and Tomás, without an account,
// books the second from the link in it. The API is stubbed the way the server answers.

test.beforeEach(async ({ page, baseURL }) => {
  origin = baseURL ?? "";
  await page.clock.setFixedTime(new Date("2026-12-01T08:00:00Z"));
});

test.describe("Noor, in Amsterdam", () => {
  test.use({ timezoneId: "Europe/Amsterdam" });

  test("draws three times beside a new mail, inserts them and sends them as links", async ({ page }) => {
    const sent: Record<string, unknown>[] = [];
    const offered: { minutes: number; starts: string[]; timeZone: string; guest?: { email: string } }[] = [];
    await page.route("**/auth/me", (r) => json(r, { user: "noor@x.test" }));
    await page.route("**/api/v1/mail/streams/*", (r) => json(r, { items: [] }));
    await page.route("**/api/v1/mail/folders", (r) => json(r, { items: [] }));
    await page.route("**/api/v1/mail/compose", (r) => json(r, { people: [], maxUpload: 60 }));
    await page.route("**/api/v1/mail/drafts**", (r) => json(r, r.request().method() === "GET" ? { items: [] } : { id: "d1" }, r.request().method() === "GET" ? 200 : 201));
    await page.route("**/api/v1/mail/messages", (r) => {
      sent.push(r.request().postDataJSON());
      return json(r, { id: "sent-1" }, 201);
    });
    // Noor's own week: busy on Wednesday from 13:00 to 14:00, Amsterdam time.
    await page.route("**/api/v1/calendar/free-time", (r) =>
      json(r, { people: [{ email: "noor@x.test", busy: [{ start: "2026-12-02T12:00:00Z", end: "2026-12-02T13:00:00Z" }] }], slots: [] }));
    await page.route("**/api/v1/calendar/offers", (r) => {
      const b = r.request().postDataJSON();
      offered.push(b);
      const urls = b.starts.map((_: string, i: number) => `${origin}/t/${link}/${i + 1}`);
      const made: OfferMade = {
        link, urls, options: b.starts, minutes: b.minutes, title: "A 30-minute call with Noor", expires: "2026-12-04T00:00:00+01:00",
        text: `A 30-minute call with Noor, Amsterdam time:\n\nWednesday 2 December\n10:00  ${urls[0]}\n10:30  ${urls[1]}\n\nThursday 3 December\n14:00  ${urls[2]}\n\nOne click books it. The links work until 3 December.`,
        html: "",
      };
      return json(r, made, 201);
    });

    await page.goto("/compose");
    await page.getByRole("combobox", { name: "To" }).fill("tomas@ferreira.pt,");
    await page.getByTestId("subject").fill("Kitchen plans");
    await page.getByTestId("body").fill("Hi Tomás,\n\nShall we go through the plans? Pick a time that suits you:");
    await page.keyboard.press("Control+Shift+O");
    const panel = page.getByTestId("offer-panel");
    await expect(panel).toBeVisible();
    await expect(page.getByTestId("offer-times")).toHaveAttribute("aria-pressed", "true");

    // Draw 10:00–11:00 on Wednesday: two half-hour options. Then 14:00–14:30 on Thursday: one more.
    await drawIn(page, 2, 10, 11);
    await drawIn(page, 3, 14, 14.5);
    await expect(page.getByTestId("offer-summary")).toHaveText("3 options on 2 days");
    await expect(panel.getByTestId("option")).toHaveCount(3);
    await panel.getByRole("button", { name: "Insert 3 times" }).click();

    await expect(panel).toBeHidden();
    const block = page.getByTestId("offer-block");
    await expect(block).toContainText("A 30-minute call with Noor");
    for (const t of ["10:00", "10:30", "14:00"]) await expect(block.getByRole("link", { name: t, exact: true })).toBeVisible();
    await expect(block.getByRole("link", { name: "10:30", exact: true })).toHaveAttribute("href", `${origin}/t/${link}/2`);
    expect(offered).toEqual([{
      minutes: 30, starts: ["2026-12-02T09:00:00.000Z", "2026-12-02T09:30:00.000Z", "2026-12-03T13:00:00.000Z"], timeZone: "Europe/Amsterdam", guest: { email: "tomas@ferreira.pt" }, subject: "Kitchen plans",
    }]);

    await page.getByTestId("body-after").fill("Talk soon,\nNoor");
    await page.getByRole("button", { name: "Send" }).click();
    await expect.poll(() => sent.length).toBe(1);
    const text = String(sent[0].text);
    expect(text).toContain("Pick a time that suits you:\n\nA 30-minute call with Noor, Amsterdam time:");
    for (const n of [1, 2, 3]) expect(text).toContain(`${origin}/t/${link}/${n}`);
    expect(text.endsWith("The links work until 3 December.\n\nTalk soon,\nNoor")).toBe(true);
  });
});

// Drags from one hour to another in the n-th day of the week shown, as a mouse does.
async function drawIn(page: Page, n: number, from: number, to: number) {
  const col = page.getByTestId("grid-col").nth(n);
  await page.locator(".hour", { hasText: `${String(Math.floor(to)).padStart(2, "0")}:00` }).first().scrollIntoViewIfNeeded();
  const box = (await col.boundingBox())!;
  // The hour labels sit at the same height as the hours in the columns.
  const at = async (h: number) => {
    const top = await page.locator(".hour", { hasText: `${String(Math.floor(h)).padStart(2, "0")}:00` }).first().evaluate((e) => parseFloat((e as HTMLElement).style.top));
    const hourPct = (await page.locator(".hour").nth(1).evaluate((e) => parseFloat((e as HTMLElement).style.top))) - (await page.locator(".hour").nth(0).evaluate((e) => parseFloat((e as HTMLElement).style.top)));
    return box.y + ((top + (h % 1) * hourPct) / 100) * box.height;
  };
  const x = box.x + box.width / 2;
  await page.mouse.move(x, (await at(from)) + 2);
  await page.mouse.down();
  await page.mouse.move(x, (await at(to)) - 2, { steps: 6 });
  await page.mouse.up();
}

// The server's answer for the offer: three times, Wednesday 09:00, 09:30 and Thursday 13:00 UTC.
async function visitorStub(page: Page, opts: { firstTaken?: boolean } = {}) {
  const booked: { start: string; name: string; email: string }[] = [];
  let signIns = 0;
  const starts = ["2026-12-02T09:00:00Z", "2026-12-02T09:30:00Z", "2026-12-03T13:00:00Z"];
  await page.route("**/auth/me", (r) => { signIns++; return json(r, { detail: "sign in" }, 401); });
  await page.route(`**/api/v1/offer/${link}`, (r) => {
    const req = r.request();
    if (req.method() === "GET") {
      const p: OfferPage = {
        name: "Noor Bakker", title: "A call with Noor", subject: "Kitchen plans", sent: "2026-12-01T07:30:00Z", timeZone: "Europe/Amsterdam", minutes: 30,
        expires: "2026-12-04T00:00:00+01:00", booked: booked.length > 0, guest: { name: "Tomás Ferreira", email: "tomas@ferreira.pt" },
        options: starts.map((start, i) => ({ start, end: new Date(new Date(start).getTime() + 30 * 60_000).toISOString(), free: !booked.length && !(opts.firstTaken && i === 0) })),
      };
      return json(r, p);
    }
    const b = req.postDataJSON();
    // Booking one releases the others: from then on every time answers 409, as the server's does.
    if (booked.length || (opts.firstTaken && b.start === starts[0])) return json(r, { detail: "That time is not free any more." }, 409);
    booked.push(b);
    return json(r, { start: b.start, end: new Date(new Date(b.start).getTime() + 30 * 60_000).toISOString(), email: b.email, title: `Kitchen plans: ${b.name}` }, 201);
  });
  return { booked, signIns: () => signIns };
}

test.describe("Tomás, in Lisbon", () => {
  test.use({ timezoneId: "Europe/Lisbon" });

  test("books the second time from the link without an account; the other two no longer book", async ({ page }) => {
    const s = await visitorStub(page);
    await page.goto(`/t/${link}/2`);
    await expect(page.getByRole("heading", { name: "A call with Noor" })).toBeVisible();
    await expect(page).toHaveURL(`/t/${link}/2`); // never sent to the login screen
    await expect(page.getByText("Times in your time, Lisbon. Noor is in Amsterdam, an hour later.")).toBeVisible();
    await expect(page.getByText("From Noor’s mail of 1 December, “Kitchen plans”")).toBeVisible();
    await expect(page.getByRole("heading", { name: "Times from Noor’s mail" })).toBeVisible();
    // Lisbon is on UTC in December: 09:00, 09:30 and 13:00; the second is chosen from the link.
    await expect(page.getByRole("button", { name: "09:30", exact: true })).toHaveAttribute("aria-pressed", "true");
    await expect(page.getByRole("button", { name: "13:00", exact: true })).toHaveAttribute("aria-pressed", "false");
    await expect(page.getByLabel("Your name")).toHaveValue("Tomás Ferreira");
    await expect(page.getByLabel("Your mail address")).toHaveValue("tomas@ferreira.pt");
    await page.getByRole("button", { name: "Book Wednesday 09:30" }).click();

    await expect(page.getByTestId("booked")).toHaveText("Booked: Wednesday 2 December, 09:30–10:00");
    await expect(page.getByText("Your time, Lisbon. For Noor it is 10:30 in Amsterdam.")).toBeVisible();
    await expect(page.getByText("An invitation is on its way to tomas@ferreira.pt.")).toBeVisible();
    await expect(page.getByText("Noor’s calendar has it already. The other times in the mail are released.")).toBeVisible();
    expect(s.booked).toEqual([{ start: "2026-12-02T09:30:00Z", name: "Tomás Ferreira", email: "tomas@ferreira.pt" }]);
    expect(s.signIns()).toBe(0);

    // The other two no longer book, and the page says the offer is done.
    for (const start of ["2026-12-02T09:00:00Z", "2026-12-03T13:00:00Z"]) {
      const status = await page.evaluate(async (start) => (await fetch(`/api/v1/offer/abcdefghijklmnopqrstuvwxyz`, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ start, name: "X", email: "x@example.com" }) })).status, start);
      expect(status).toBe(409);
    }
    await page.goto(`/t/${link}/1`);
    await expect(page.getByRole("heading", { name: "One of these times is booked" })).toBeVisible();
    await expect(page.getByRole("button", { name: /^Book/ })).toHaveCount(0);
  });

  test("a time no longer free leaves the rest of the mail's times to pick, on a phone", async ({ page }) => {
    await visitorStub(page, { firstTaken: true });
    await page.setViewportSize({ width: 390, height: 844 });
    await page.goto(`/t/${link}/1`);
    await expect(page.getByRole("status").filter({ hasText: "Wednesday 09:00 is no longer free" })).toBeVisible();
    await expect(page.getByRole("heading", { name: "Still open from Noor’s mail" })).toBeVisible();
    await expect(page.getByRole("button", { name: "09:00", exact: true })).toBeDisabled();
    await expect(page.getByRole("button", { name: "Pick a time" })).toBeDisabled();
    await page.getByRole("button", { name: "13:00", exact: true }).click();
    await page.getByRole("button", { name: "Book Thursday 13:00" }).click();
    await expect(page.getByTestId("booked")).toHaveText("Booked: Thursday 3 December, 13:00–13:30");
  });

  test("an offer whose last day has passed says so", async ({ page }) => {
    await page.route("**/auth/me", (r) => json(r, {}, 401));
    await page.route("**/api/v1/offer/**", (r) => json(r, { detail: "These times have passed." }, 410));
    await page.goto(`/t/${link}/1`);
    await expect(page.getByRole("heading", { name: "These times have passed" })).toBeVisible();
  });
});

test.describe("Daan, a colleague in Fluyo", () => {
  test.use({ timezoneId: "Europe/Amsterdam" });

  test("sees the times as a card in the mail, with his own clashes, and books one with one click", async ({ page }) => {
    const s = server();
    s.who = "daan";
    s.meetings.push({ id: "st", title: "Team standup", start: "2026-12-02T09:00:00.000Z", end: "2026-12-02T09:30:00.000Z", privacy: "public", organizer: "daan", attendees: [] });
    await stub(page, s);
    const v = await visitorStub(page);
    await page.route("**/auth/me", (r) => json(r, { user: people.daan.email }));
    const urls = [1, 2, 3].map((n) => `${origin}/t/${link}/${n}`);
    const mail = {
      id: "offer", threadId: "offer", receivedAt: "2026-12-01T07:30:00Z", unread: false, streams: ["inbox"], from: [people.noor], to: [people.daan], cc: [],
      subject: "Kitchen plans", preview: "Pick a time",
      text: `Hi Daan,\n\nA 30-minute call with Noor, Amsterdam time:\n\nWednesday 2 December\n10:00  ${urls[0]}\n10:30  ${urls[1]}\n\nThursday 3 December\n14:00  ${urls[2]}\n\nOne click books it.`,
      attachments: [],
    };
    await page.route("**/api/v1/mail/messages/offer*", (r) => (r.request().url().includes("/seen") ? r.fulfill({ status: 204 }) : json(r, mail)));
    await page.route("**/api/v1/mail/threads/offer", (r) => json(r, { items: [mail], to: [], cc: [] }));
    await page.goto("/message/offer");

    const card = page.getByTestId("offer-card");
    await expect(card.getByRole("heading", { name: "Noor offers three times" })).toBeVisible();
    await expect(card).toContainText("30 minutes · Amsterdam time");
    const rows = card.getByRole("listitem");
    await expect(rows.nth(0)).toContainText("Wednesday 2 December, 10:00–10:30");
    await expect(rows.nth(0)).toContainText("Clashes with Team standup, 10:00–10:30");
    await expect(rows.nth(0).getByRole("button")).toHaveText("Book anyway");
    await expect(rows.nth(1)).toContainText("You are free");
    await rows.nth(1).getByRole("button", { name: "Book" }).click();
    await expect(card.getByRole("status")).toContainText("Booked: Wednesday 2 December, 10:30–11:00.");
    expect(v.booked).toEqual([{ start: "2026-12-02T09:30:00Z", name: "Daan Mulder", email: "daan@bakker.test" }]);
  });

  test("Noor's own sent copy shows the times as links, without a card to book herself", async ({ page }) => {
    await stub(page, server());
    // The offer answers, so without the guard the card would show.
    await visitorStub(page);
    await page.route("**/auth/me", (r) => json(r, { user: people.noor.email }));
    const mail = {
      id: "sent", threadId: "sent", receivedAt: "2026-12-01T07:30:00Z", unread: false, streams: [], from: [people.noor], to: [people.daan], cc: [],
      subject: "Kitchen plans", preview: "Pick a time", text: `Hi Daan,\n\n10:00  ${origin}/t/${link}/1\n\nOne click books it.`, attachments: [],
    };
    await page.route("**/api/v1/mail/messages/sent*", (r) => (r.request().url().includes("/seen") ? r.fulfill({ status: 204 }) : json(r, mail)));
    await page.route("**/api/v1/mail/threads/sent", (r) => json(r, { items: [mail], to: [], cc: [] }));
    await page.goto("/message/sent");
    await expect(page.getByText(`${origin}/t/${link}/1`)).toBeVisible();
    await expect(page.getByTestId("offer-card")).toHaveCount(0);
  });
});
