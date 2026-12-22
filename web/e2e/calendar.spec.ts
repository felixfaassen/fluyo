import { expect, test } from "@playwright/test";
import { people, room, server, stub } from "./calendar-stub";

// The calendar (#96): Noor plans a meeting with two colleagues, moves it, Daan declines, and Noor
// sees his No; a private event is Busy in a colleague's calendar. Wednesday 9 December 2026, 10:45.
test.beforeEach(async ({ page }) => {
  await page.clock.setFixedTime(new Date("2026-12-09T10:45:00"));
});

test("create an event with two colleagues, move it, decline as a colleague and see it as the organiser", async ({ page }) => {
  const s = server();
  await stub(page, s);
  await page.goto("/calendar?view=week&date=2026-12-09");
  await expect(page.getByRole("heading", { level: 1, name: "Week 50" })).toBeVisible();

  // New event: a title, Thursday 14:00 to 15:00, Daan and Femke.
  await page.keyboard.press("n");
  const dialog = page.getByTestId("event-dialog");
  await expect(dialog).toBeVisible();
  await dialog.getByLabel("Title").fill("Quarter figures");
  await dialog.getByLabel("Day").fill("2026-12-10");
  await dialog.getByLabel("From").fill("14:00");
  await dialog.getByLabel("To").fill("15:00");
  const who = dialog.getByRole("combobox", { name: "People" });
  await who.fill("daan@bakker.test");
  await who.press("Enter");
  await who.fill("femke@bakker.test");
  await who.press("Enter");
  await expect(dialog.getByTestId("free-line")).toContainText("Free for all three");
  await dialog.getByRole("button", { name: "Send invitations" }).click();
  await expect(dialog).toBeHidden();
  expect(s.meetings).toHaveLength(1);
  expect(s.meetings[0].attendees.map((a) => a.who)).toEqual(["noor", "daan", "femke"]);

  // The panel shows all three, the colleagues not answered yet.
  const panel = page.getByTestId("event-panel");
  await expect(panel.getByRole("heading", { name: "Quarter figures" })).toBeVisible();
  await expect(panel.getByTestId("attendee")).toHaveCount(3);
  await expect(panel.getByText("1 going, 2 waiting")).toBeVisible();

  // Move it to 15:30 with Edit.
  await panel.getByRole("button", { name: "Edit" }).click();
  await expect(dialog).toBeVisible();
  await dialog.getByLabel("From").fill("15:30");
  await dialog.getByLabel("To").fill("16:30");
  await dialog.getByRole("button", { name: "Save changes" }).click();
  await expect(dialog).toBeHidden();
  expect(new Date(s.meetings[0].start).getHours()).toBe(15);
  await expect(panel).toContainText("15:30");

  // Daan opens his calendar and declines.
  s.who = "daan";
  await page.goto(`/calendar?view=week&date=2026-12-09&event=${s.meetings[0].id}`);
  await expect(panel.getByRole("heading", { name: "Quarter figures" })).toBeVisible();
  await expect(panel).toContainText(`${people.noor.name} organises this`);
  await panel.getByRole("group", { name: "Your answer" }).getByRole("button", { name: "No" }).click();
  await expect(panel.getByRole("button", { name: "No" })).toHaveAttribute("aria-pressed", "true");
  expect(s.responses).toEqual([{ who: "daan", id: s.meetings[0].id, status: "declined" }]);

  // Noor sees his No.
  s.who = "noor";
  await page.goto(`/calendar?view=week&date=2026-12-09&event=${s.meetings[0].id}`);
  const daan = panel.getByTestId("attendee").filter({ hasText: people.daan.name });
  await expect(daan).toContainText("No");
  await expect(panel.getByText("1 going, 1 no, 1 waiting")).toBeVisible();
});

test("the count beside Calendar is the invitations not answered, and drops when Noor answers", async ({ page }) => {
  const s = server();
  const at = (d: number, h: number) => new Date(`2026-12-${d}T${h}:00:00`).toISOString();
  s.meetings.push(
    { id: "q", title: "Quarter figures", start: at(10, 14), end: at(10, 15), privacy: "public", organizer: "daan",
      attendees: [{ who: "daan", status: "accepted" }, { who: "noor", status: "needs-action" }] },
    { id: "r", title: "Retro", start: at(11, 10), end: at(11, 11), privacy: "public", organizer: "femke",
      attendees: [{ who: "femke", status: "accepted" }, { who: "noor", status: "needs-action" }] },
    { id: "s", title: "Studio visit", start: at(11, 14), end: at(11, 15), privacy: "public", organizer: "femke",
      attendees: [{ who: "femke", status: "accepted" }, { who: "noor", status: "accepted" }] },
  );
  await stub(page, s);
  await page.goto("/calendar?view=week&date=2026-12-09&event=q");
  const calendar = page.getByRole("navigation", { name: "Mail" }).getByRole("link", { name: /^Calendar/ });
  await expect(calendar.locator(".count")).toHaveText("2");

  const panel = page.getByTestId("event-panel");
  await expect(panel.getByRole("heading", { name: "Quarter figures" })).toBeVisible();
  await panel.getByRole("group", { name: "Your answer" }).getByRole("button", { name: "Going" }).click();
  await expect(calendar.locator(".count")).toHaveText("1");
  // Changing an answer given already leaves the count as it is.
  await panel.getByRole("group", { name: "Your answer" }).getByRole("button", { name: "Maybe" }).click();
  await expect(panel.getByRole("button", { name: "Maybe" })).toHaveAttribute("aria-pressed", "true");
  await expect(calendar.locator(".count")).toHaveText("1");
});

test("a private event shows as busy to a colleague", async ({ page }) => {
  const s = server();
  s.meetings.push({
    id: "doc", title: "Dentist", start: new Date("2026-12-09T13:00:00").toISOString(), end: new Date("2026-12-09T14:00:00").toISOString(),
    privacy: "private", location: "Tandartspraktijk Oost", organizer: "femke", attendees: [],
  });
  s.who = "femke";
  await stub(page, s);
  await page.goto("/calendar?view=day&date=2026-12-09");
  await expect(page.getByTestId("event").filter({ hasText: "Dentist" })).toBeVisible();

  s.who = "noor";
  await page.goto("/calendar?view=day&date=2026-12-09");
  const busy = page.getByTestId("event").filter({ hasText: "Busy" });
  await expect(busy).toBeVisible();
  await expect(page.getByText("Dentist")).toHaveCount(0);
  await expect(page.getByText("Tandartspraktijk Oost")).toHaveCount(0);
  // A colleague's private block opens nothing: it is no link.
  await expect(busy).not.toHaveAttribute("href");

  // Switched off, Femke's column goes.
  await page.getByRole("button", { name: people.femke.name }).click();
  await expect(page.getByTestId("event").filter({ hasText: "Busy" })).toHaveCount(0);
});

test("the organisation's calendar shows beside yours, and a room shows when it is booked once switched on", async ({ page }) => {
  const s = server();
  s.org = true;
  s.closures.push({ id: "c1", title: "Office closed for the move", start: new Date("2026-12-09T09:00:00").toISOString(), end: new Date("2026-12-09T12:00:00").toISOString() });
  s.roomBusy.push({ start: new Date("2026-12-09T14:00:00").toISOString(), end: new Date("2026-12-09T15:00:00").toISOString() });
  await stub(page, s);
  await page.goto("/calendar?view=day&date=2026-12-09");

  const closures = page.getByRole("button", { name: "Office closures" });
  await expect(closures).toHaveAttribute("aria-pressed", "true");
  await expect(page.getByTestId("event").filter({ hasText: "Office closed for the move" })).toBeVisible();
  await expect(page.getByText("Shared with everyone")).toBeVisible();

  // A room starts off; switched on, its busy time shows, and it stays on in this browser.
  const maas = page.getByRole("button", { name: room.name });
  await expect(maas).toHaveAttribute("aria-pressed", "false");
  await expect(page.getByTestId("event").filter({ hasText: "Busy" })).toHaveCount(0);
  await maas.click();
  await expect(page.getByTestId("event").filter({ hasText: "Busy" })).toHaveCount(1);
  await page.reload();
  await expect(page.getByRole("button", { name: room.name })).toHaveAttribute("aria-pressed", "true");

  await closures.click();
  await expect(page.getByTestId("event").filter({ hasText: "Office closed for the move" })).toHaveCount(0);
});

test("the keys move through the weeks and switch the view", async ({ page }) => {
  await stub(page, server());
  await page.goto("/calendar?view=week&date=2026-12-09");
  await expect(page.getByRole("heading", { level: 1, name: "Week 50" })).toBeVisible();
  await page.keyboard.press("ArrowRight");
  await expect(page.getByRole("heading", { level: 1, name: "Week 51" })).toBeVisible();
  await page.keyboard.press("t");
  await expect(page.getByRole("heading", { level: 1, name: "Week 50" })).toBeVisible();
  await page.keyboard.press("d");
  await expect(page.getByRole("heading", { level: 1, name: "Wednesday 9 December" })).toBeVisible();
});

test.describe("in Amsterdam", () => {
  // The invitation names its zone; the browser reads it in Amsterdam whatever zone the machine is in.
  test.use({ timezoneId: "Europe/Amsterdam" });

  test("the invitation card in the mail: Stalwart's DURATION form, the clash, and Going answers", async ({ page }) => {
    const s = server();
    const t = (h: number, m = 0) => `2026-12-17T${String(h - 1).padStart(2, "0")}:${String(m).padStart(2, "0")}:00.000Z`; // Amsterdam is UTC+1 in December
    s.meetings.push(
      { id: "q", title: "Quarter figures", start: t(11), end: t(12), privacy: "public", organizer: "daan", attendees: [{ who: "daan", status: "accepted" }, { who: "noor", status: "needs-action" }] },
      { id: "call", title: "Call with Thijs", start: t(11, 30), end: t(13), privacy: "public", organizer: "noor", attendees: [] },
    );
    // The invitation as Stalwart writes it: VTIMEZONE first, the start in its zone, DURATION in place of DTEND.
    s.ics = [
      "BEGIN:VCALENDAR", "VERSION:2.0", "METHOD:REQUEST",
      "BEGIN:VTIMEZONE", "TZID:Europe/Amsterdam", "BEGIN:STANDARD", "DTSTART:19701025T030000", "TZOFFSETFROM:+0200", "TZOFFSETTO:+0100", "END:STANDARD", "END:VTIMEZONE",
      "BEGIN:VEVENT", `DTSTART;TZID=Europe/Amsterdam:20261217T110000`, "DURATION:PT1H", "UID:q@bakker.test", "SUMMARY:Quarter figures",
      "ORGANIZER;CN=Daan Mulder:mailto:daan@bakker.test", "ATTENDEE;JSID=a1;PARTSTAT=NEEDS-ACTION;RSVP=TRUE:mailto:noor@bakker.test",
      "END:VEVENT", "END:VCALENDAR",
    ].join("\r\n");
    await stub(page, s);
    await page.goto("/message/invite");

    const card = page.getByTestId("invite-card");
    await expect(card.getByRole("heading", { name: "Quarter figures" })).toBeVisible();
    await expect(card).toContainText("Invitation from Daan Mulder");
    await expect(card).toContainText("Thursday 17 December, 11:00–12:00");
    await expect(card.getByRole("note")).toContainText("Clashes with Call with Thijs, 11:30–13:00");
    const going = card.getByRole("group", { name: "Your answer" }).getByRole("button", { name: "Going" });
    const calendar = page.getByRole("navigation", { name: "Mail" }).getByRole("link", { name: /^Calendar/ });
    await expect(calendar.locator(".count")).toHaveText("1");
    await going.click();
    await expect(going).toHaveAttribute("aria-pressed", "true");
    expect(s.responses).toEqual([{ who: "noor", id: "q", status: "accepted" }]);
    // No count at zero.
    await expect(calendar.locator(".count")).toHaveCount(0);
  });
});

test("a page chunk that does not load shows the error state, and Try again loads the current version", async ({ page }) => {
  await stub(page, server());
  // As after an upgrade: the chunk the tab asks for is gone, or the connection drops.
  await page.route("**/assets/CalendarPage-*.js", (r) => r.abort());
  await page.goto("/calendar?view=week&date=2026-12-09");
  const alert = page.getByRole("alert");
  await expect(alert.getByRole("heading", { name: "This page did not load" })).toBeVisible();

  await page.unroute("**/assets/CalendarPage-*.js");
  await alert.getByRole("button", { name: "Try again" }).click();
  await expect(page.getByRole("heading", { level: 1, name: "Week 50" })).toBeVisible();
});
