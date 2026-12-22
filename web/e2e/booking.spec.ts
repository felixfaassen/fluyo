import { expect, test, type Page, type Route } from "@playwright/test";
import type { Booking, BookingPage, Made } from "../src/lib/api";

const json = (route: Route, body: unknown, status = 200) =>
  route.fulfill({ status, contentType: "application/json", body: JSON.stringify(body) });

const link = "abcdefghijklmnopqrstuvwxyz";

// A stubbed booking page: Noor's free times on Monday 14 December in Amsterdam, one of which
// someone else takes while the visitor types. A booked time leaves the list, as the server's does.
async function visitorStub(page: Page) {
  const free = new Set(["2026-12-14T08:00:00Z", "2026-12-14T08:45:00Z", "2026-12-14T09:30:00Z", "2026-12-14T12:00:00Z", "2026-12-15T08:00:00Z"]);
  const takenByOthers = new Set(["2026-12-14T08:45:00Z"]);
  const booked: { start: string; name: string; email: string }[] = [];
  const asked: string[] = []; // the months asked for, as after..before
  let signIns = 0;
  await page.route("**/auth/me", (r) => { signIns++; return json(r, { detail: "sign in" }, 401); });
  await page.route(`**/api/v1/book/${link}**`, (r) => {
    const req = r.request();
    const q = new URL(req.url()).searchParams;
    const minutes = Number(q.get("minutes")) || 30;
    if (req.method() === "GET") {
      asked.push(`${q.get("after")}..${q.get("before")}`);
      const [after, before] = [new Date(q.get("after") ?? 0), new Date(q.get("before") ?? "2100-01-01")];
      return json(r, {
        name: "Noor Bakker", title: "Intro call with Noor", timeZone: "Europe/Amsterdam", lengths: [30, 60], minutes, until: "2027-01-20T00:00:00Z",
        slots: [...free].sort().filter((start) => new Date(start) >= after && new Date(start) < before)
          .map((start) => ({ start, end: new Date(new Date(start).getTime() + minutes * 60_000).toISOString() })),
      });
    }
    const b = req.postDataJSON();
    if (takenByOthers.has(b.start)) {
      free.delete(b.start);
      return json(r, { detail: "That time is not free any more. Pick another one." }, 409);
    }
    if (!free.has(b.start)) return json(r, { detail: "That time is not free any more." }, 409);
    free.delete(b.start);
    booked.push(b);
    return json(r, { start: b.start, end: new Date(new Date(b.start).getTime() + b.minutes * 60_000).toISOString(), email: b.email, title: `Intro call with Noor: ${b.name}` }, 201);
  });
  return { booked, free, asked, signIns: () => signIns };
}

test.beforeEach(async ({ page }) => {
  await page.clock.setFixedTime(new Date("2026-12-01T08:00:00Z"));
});

test("a visitor without an account books a time; a taken time is said plainly and the booked one leaves the page", async ({ page }) => {
  const s = await visitorStub(page);
  await page.goto(`/book/${link}`);
  await expect(page.getByRole("heading", { name: "Intro call with Noor" })).toBeVisible();
  await expect(page).toHaveURL(`/book/${link}`); // never sent to the login screen
  await expect(page.getByText("Times in Amsterdam time")).toBeVisible();
  await expect(page.getByRole("heading", { name: "December 2026" })).toBeVisible();
  await expect(page.getByRole("button", { name: "Monday 14 December, picked" })).toBeVisible();
  await expect(page.getByRole("button", { name: "Tuesday 15 December" })).toBeVisible();
  await expect(page.getByRole("button", { name: "13", exact: true })).toHaveCount(0); // no free time that day
  // One month per request, a day to spare on either side; Next month asks for January.
  expect(s.asked[0]).toBe("2026-11-30T00:00:00.000Z..2027-01-02T00:00:00.000Z");
  await page.getByRole("button", { name: "Next month" }).click();
  await expect(page.getByRole("heading", { name: "January 2027" })).toBeVisible();
  await expect(page.getByText("No free times this month.")).toBeVisible();
  expect(s.asked.at(-1)).toBe("2026-12-31T00:00:00.000Z..2027-02-02T00:00:00.000Z");
  await page.getByRole("button", { name: "Previous month" }).click();
  await expect(page.getByRole("button", { name: "Monday 14 December, picked" })).toBeVisible();

  // Times in Amsterdam: 09:00, 09:45, 10:30 in the morning, 13:00 in the afternoon.
  for (const t of ["09:00", "09:45", "10:30", "13:00"]) await expect(page.getByRole("button", { name: t, exact: true })).toBeVisible();
  await page.getByRole("button", { name: "09:45", exact: true }).click();
  await page.getByRole("button", { name: "Next: your details" }).click();
  await page.getByLabel("Your name").fill("Yara Haddad");
  await page.getByLabel("Your mail address").fill("yara@example.com");
  await page.getByRole("button", { name: "Book 09:45" }).click();

  // Someone booked 09:45 meanwhile: the page says so and offers what is left.
  await expect(page.getByRole("status").filter({ hasText: "Monday 09:45 is no longer free" })).toBeVisible();
  await expect(page.getByRole("button", { name: "09:45", exact: true })).toHaveCount(0);
  await page.getByRole("button", { name: "10:30", exact: true }).click();
  await page.getByRole("button", { name: "Next: your details" }).click();
  await expect(page.getByLabel("Your name")).toHaveValue("Yara Haddad");
  await page.getByRole("button", { name: "Book 10:30" }).click();

  await expect(page.getByTestId("booked")).toHaveText("Booked: Monday 14 December, 10:30–11:00");
  await expect(page.getByText("An invitation is on its way to yara@example.com.")).toBeVisible();
  expect(s.booked).toEqual([{ start: "2026-12-14T09:30:00Z", minutes: 30, name: "Yara Haddad", email: "yara@example.com" }]);
  expect(s.signIns()).toBe(0);

  // The next visitor no longer sees 10:30.
  await page.reload();
  await expect(page.getByRole("button", { name: "09:00", exact: true })).toBeVisible();
  await expect(page.getByRole("button", { name: "10:30", exact: true })).toHaveCount(0);
});

test("a visitor picks the other length, on a phone and in dark mode", async ({ page }) => {
  await visitorStub(page);
  await page.setViewportSize({ width: 390, height: 844 });
  await page.emulateMedia({ colorScheme: "dark" });
  await page.goto(`/book/${link}`);
  await page.getByRole("button", { name: "1 hour" }).click();
  await expect(page.getByRole("button", { name: "1 hour" })).toHaveAttribute("aria-pressed", "true");
  await page.getByRole("button", { name: "09:00", exact: true }).click();
  await page.getByRole("button", { name: "Next: your details" }).click();
  await expect(page.getByRole("heading", { name: "Monday 14 December, 09:00–10:00" })).toBeVisible();
});

test("an unknown or switched-off page says so without detail", async ({ page }) => {
  await page.route("**/auth/me", (r) => json(r, {}, 401));
  await page.route("**/api/v1/book/**", (r) => json(r, { detail: "no such booking page" }, 404));
  await page.goto(`/book/${link}`);
  await expect(page.getByRole("heading", { name: "This booking page is not available" })).toBeVisible();
});

test("the host turns the page on, picks lengths and hours, and sees who booked", async ({ page }) => {
  const st: BookingPage = {
    on: false, title: "", lengths: [30], timeZone: "Europe/Amsterdam", bufferBefore: 15, bufferAfter: 15, noticeMinutes: 1440, aheadDays: 28, maxPerDay: 3,
    hours: { mon: [{ start: "09:00", end: "17:00" }], tue: [{ start: "09:00", end: "17:00" }], wed: [], thu: [], fri: [], sat: [], sun: [] },
    link: "", ready: false, name: "Noor Bakker", policy: { allowed: true, maxAheadDays: 56, minNoticeMinutes: 0, outsideAgents: true },
    own: { aheadDays: 28, noticeMinutes: 1440 },
  };
  const saves: Booking[] = [];
  const made: Made[] = [
    { event: "e1", start: "2026-12-15T08:00:00Z", end: "2026-12-15T08:30:00Z", name: "Yara Haddad", email: "yara@example.com", by: "page", at: "2026-12-01T08:00:00Z" },
    { event: "e2", start: "2026-12-16T12:30:00Z", end: "2026-12-16T13:00:00Z", name: "Jasper Okafor", email: "jasper@example.com", via: "Assistant of Okafor Studio", by: "page", at: "2026-12-01T08:00:00Z" },
  ];
  await page.route("**/auth/me", (r) => json(r, { user: "noor@x.test" }));
  await page.route("**/api/v1/mail/**", (r) => json(r, { items: [] }));
  await page.route("**/api/v1/calendar/bookings", (r) => json(r, { items: made }));
  await page.route("**/api/v1/settings/booking/style", (r) => json(r, { css: "", allowed: false, org: "", domains: [] }));
  await page.route("**/api/v1/settings/booking", (r) => {
    if (r.request().method() === "GET") return json(r, st);
    const b = r.request().postDataJSON() as Booking;
    saves.push(b);
    Object.assign(st, b, { own: { aheadDays: b.aheadDays, noticeMinutes: b.noticeMinutes } }, b.on ? { link: `https://fluyo.test/book/${link}`, ready: true } : {});
    return json(r, st);
  });
  await page.route("**/api/v1/settings/booking/link", (r) => json(r, Object.assign(st, { link: "https://fluyo.test/book/newlinknewlinknewlinknewli" })));
  await page.goto("/settings/booking");
  await expect(page.getByRole("heading", { name: "Booking link", exact: true })).toBeVisible();
  await expect(page.getByText("Turn the page on to get your link.")).toBeVisible();
  await page.getByRole("switch", { name: "Booking link on" }).click();
  await expect(page.getByTestId("booking-link")).toHaveValue(`https://fluyo.test/book/${link}`);
  await page.getByRole("button", { name: "1 hour" }).click();
  await page.getByRole("switch", { name: "Bookable on Friday" }).click();
  await page.getByLabel("Shortest notice").selectOption({ label: "4 hours" });
  await expect.poll(() => saves.at(-1)).toMatchObject({ on: true, lengths: [30, 60], noticeMinutes: 240, hours: { fri: [{ start: "09:00", end: "17:00" }] } });
  await expect(page.getByText("Yara Haddad")).toBeVisible();
  await expect(page.getByText("Assistant of Okafor Studio")).toBeVisible();
  await expect(page.getByText("Booked for Jasper Okafor")).toBeVisible();
  await expect(page.getByRole("link", { name: "See your page as a visitor" })).toHaveAttribute("href", `https://fluyo.test/book/${link}`);

  // A new link, after a confirmation that the old one stops working.
  await page.getByRole("button", { name: "Get a new link" }).click();
  await expect(page.getByRole("alertdialog")).toContainText("The old link stops working");
  await page.getByRole("alertdialog").getByRole("button", { name: "Get a new link" }).click();
  await expect(page.getByTestId("booking-link")).toHaveValue("https://fluyo.test/book/newlinknewlinknewlinknewli");
});

test("under the organisation's policy a buffer change saves, and sends back the person's own window and notice", async ({ page }) => {
  // The person saved 4 weeks and a day's notice; the policy cuts them to a week and two days, and does not allow links now.
  const st: BookingPage = {
    on: true, title: "Intro call", lengths: [30], timeZone: "Europe/Amsterdam", bufferBefore: 15, bufferAfter: 15, noticeMinutes: 2880, aheadDays: 7, maxPerDay: 3,
    hours: { mon: [{ start: "09:00", end: "17:00" }], tue: [], wed: [], thu: [], fri: [], sat: [], sun: [] },
    link: "", ready: true, name: "Noor Bakker", policy: { allowed: false, maxAheadDays: 7, minNoticeMinutes: 2880, outsideAgents: true },
    own: { aheadDays: 28, noticeMinutes: 1440 },
  };
  const saves: Booking[] = [];
  await page.route("**/auth/me", (r) => json(r, { user: "noor@x.test" }));
  await page.route("**/api/v1/mail/**", (r) => json(r, { items: [] }));
  await page.route("**/api/v1/calendar/bookings", (r) => json(r, { items: [] }));
  await page.route("**/api/v1/settings/booking/style", (r) => json(r, { css: "", allowed: false, org: "", domains: [] }));
  await page.route("**/api/v1/settings/booking", (r) => {
    if (r.request().method() === "GET") return json(r, st);
    const b = r.request().postDataJSON() as Booking;
    saves.push(b);
    st.bufferBefore = b.bufferBefore;
    return json(r, st);
  });
  await page.goto("/settings/booking");
  await expect(page.getByTestId("booking-not-allowed")).toBeVisible();
  await expect(page.getByLabel("How far ahead")).toHaveValue("7");
  await page.getByLabel("Free time before").selectOption({ label: "30 min" });
  await expect.poll(() => saves.at(-1)).toMatchObject({ on: true, bufferBefore: 30, aheadDays: 28, noticeMinutes: 1440 });
  await expect(page.getByRole("alert")).toHaveCount(0);
  await expect(page.getByLabel("How far ahead")).toHaveValue("7");
  // Picking the window that applies now is a choice of its own: 1 week is stored, the notice stays the person's.
  await page.getByLabel("How far ahead").selectOption({ label: "1 week" });
  await expect.poll(() => saves.at(-1)).toMatchObject({ aheadDays: 7, noticeMinutes: 1440 });

  // Links allowed again, the page on and its key not made yet: the page says how to finish.
  Object.assign(st, { policy: { ...st.policy, allowed: true }, ready: false });
  await page.reload();
  await expect(page.getByTestId("booking-not-ready")).toHaveText("Save once in the web app to finish turning your page on.");
  await expect(page.getByTestId("booking-not-allowed")).toHaveCount(0);
});
