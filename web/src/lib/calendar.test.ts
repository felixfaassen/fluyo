import { describe, expect, it } from "vitest";
import type { Attendee, CalEvent } from "./api";
import {
  answersLine, at, clashes, icsDuration, dateValue, dayTitle, daysOf, fromDateValue, gridHours, icsDate, layout, parseInvite, rangeOf, slotText, startOfWeek, step, timeSpan, weekNumber, weekSpan, within,
} from "./calendar";

const wed = new Date(2026, 11, 9, 10, 45);

describe("days and weeks", () => {
  it("starts a week on Monday, also from a Sunday", () => {
    expect(dateValue(startOfWeek(wed))).toBe("2026-12-07");
    expect(dateValue(startOfWeek(new Date(2026, 11, 13)))).toBe("2026-12-07");
  });
  it("shows the working week, the whole week with weekend events, or the one day", () => {
    expect(daysOf("week", wed).map(dateValue)).toEqual(["2026-12-07", "2026-12-08", "2026-12-09", "2026-12-10", "2026-12-11"]);
    expect(daysOf("week", wed, true)).toHaveLength(7);
    expect(daysOf("day", wed).map(dateValue)).toEqual(["2026-12-09"]);
  });
  it("loads the whole week, so a weekend event can widen it", () => {
    const r = rangeOf("week", wed);
    expect([dateValue(r.after), dateValue(r.before)]).toEqual(["2026-12-07", "2026-12-14"]);
  });
  it("steps a week or a day", () => {
    expect(dateValue(step("week", wed, 1))).toBe("2026-12-16");
    expect(dateValue(step("day", wed, -1))).toBe("2026-12-08");
  });
  it("numbers weeks the ISO way", () => {
    expect(weekNumber(wed)).toBe(50);
    expect(weekNumber(new Date(2027, 0, 1))).toBe(53);
    expect(weekNumber(new Date(2027, 0, 4))).toBe(1);
  });
});

describe("text", () => {
  it("names days, weeks, times and slots", () => {
    expect(dayTitle(wed)).toBe("Wednesday 9 December");
    expect(weekSpan(daysOf("week", wed))).toBe("7 to 11 December 2026");
    expect(weekSpan(daysOf("week", new Date(2026, 11, 2)))).toBe("30 November to 4 December 2026");
    expect(weekSpan(daysOf("week", new Date(2026, 11, 30), true))).toBe("28 December 2026 to 3 January 2027");
    expect(timeSpan(new Date(2026, 11, 9, 10), new Date(2026, 11, 9, 11))).toBe("10:00–11:00");
    expect(timeSpan(new Date(2026, 11, 9, 22), new Date(2026, 11, 10, 1))).toBe("22:00–Thu 01:00");
    expect(timeSpan(new Date(2026, 11, 9, 22), new Date(2026, 11, 10, 0))).toBe("22:00–00:00");
    expect(slotText({ start: new Date(2026, 11, 10, 13).toISOString(), end: new Date(2026, 11, 10, 14).toISOString() })).toBe("Thu 10 Dec, 13:00–14:00");
  });
  it("reads the date and time fields", () => {
    expect(fromDateValue("2026-12-10")?.getDate()).toBe(10);
    expect(fromDateValue("10-12-2026")).toBeNull();
    expect(at("2026-12-10", "14:30")?.getHours()).toBe(14);
    expect(at("2026-12-10", "")).toBeNull();
  });
  it("counts the answers, leaving out none", () => {
    const a = (status: string): Attendee => ({ email: `${status}@x.test`, status });
    expect(answersLine([a("accepted"), a("accepted"), a("tentative"), a("declined"), a("needs-action")])).toBe("2 going, 1 maybe, 1 no, 1 waiting");
    expect(answersLine([a("accepted"), a("needs-action"), a("needs-action")])).toBe("1 going, 2 waiting");
  });
});

describe("the grid", () => {
  it("cuts an event to the part inside a day", () => {
    const day = new Date(2026, 11, 9);
    expect(within(new Date(2026, 11, 9, 9, 30), new Date(2026, 11, 9, 11), day)).toEqual({ s: 9.5, e: 11 });
    expect(within(new Date(2026, 11, 9, 22), new Date(2026, 11, 10, 2), day)).toEqual({ s: 22, e: 24 });
    expect(within(new Date(2026, 11, 9, 22), new Date(2026, 11, 10, 2), new Date(2026, 11, 10))).toEqual({ s: 0, e: 2 });
    expect(within(new Date(2026, 11, 8, 9), new Date(2026, 11, 8, 10), day)).toBeNull();
  });
  it("shows 08:00 to 18:00, widened to whole hours around events outside it", () => {
    expect(gridHours([])).toEqual({ from: 8, to: 18 });
    expect(gridHours([{ s: 7.5, e: 9 }, { s: 17, e: 19.25 }])).toEqual({ from: 7, to: 20 });
  });
  it("puts overlapping events side by side and the rest full width", () => {
    const placed = layout([
      { item: "a", s: 9, e: 11 },
      { item: "b", s: 10, e: 12 },
      { item: "c", s: 11, e: 12 },
      { item: "d", s: 13, e: 14 },
    ]);
    const of = (x: string) => placed.find((p) => p.item === x);
    expect([of("a")?.lane, of("a")?.lanes]).toEqual([0, 2]);
    expect([of("b")?.lane, of("b")?.lanes]).toEqual([1, 2]);
    expect([of("c")?.lane, of("c")?.lanes]).toEqual([0, 2]);
    expect([of("d")?.lane, of("d")?.lanes]).toEqual([0, 1]);
  });
  it("starts a new cluster at an event that begins when the last ends", () => {
    const placed = layout([{ item: "a", s: 9, e: 10 }, { item: "b", s: 10, e: 11 }]);
    expect(placed.map((p) => p.lanes)).toEqual([1, 1]);
  });
});

describe("invitations", () => {
  it("reads the event of an invitation, unfolding long lines", () => {
    const ics = [
      "BEGIN:VCALENDAR", "METHOD:REQUEST", "BEGIN:VEVENT", "UID:abc@fluyo", "SUMMARY:Quarter figures\\, Q4",
      "LOCATION:Room 2", "ORGANIZER;CN=Noor:mailto:noor@bakker.test", "DTSTART:20261210T130000Z", "DTEND:20261210T14",
      " 0000Z", "END:VEVENT", "END:VCALENDAR",
    ].join("\r\n");
    const inv = parseInvite(ics);
    expect(inv).toMatchObject({ method: "REQUEST", uid: "abc@fluyo", title: "Quarter figures, Q4", location: "Room 2", organizer: "noor@bakker.test" });
    expect(inv.start?.toISOString()).toBe("2026-12-10T13:00:00.000Z");
    expect(inv.end?.toISOString()).toBe("2026-12-10T14:00:00.000Z");
  });
  it("reads a Stalwart invitation: VTIMEZONE first, a TZID start and DURATION instead of DTEND", () => {
    const ics = [
      "BEGIN:VCALENDAR", "PRODID:-//Stalwart Labs LLC//Stalwart Server//EN", "VERSION:2.0", "METHOD:REQUEST",
      "BEGIN:VTIMEZONE", "TZID:Europe/Amsterdam",
      "BEGIN:STANDARD", "DTSTART:19701025T030000", "TZOFFSETFROM:+0200", "TZOFFSETTO:+0100", "END:STANDARD",
      "BEGIN:DAYLIGHT", "DTSTART:19700329T020000", "TZOFFSETFROM:+0100", "TZOFFSETTO:+0200", "END:DAYLIGHT",
      "END:VTIMEZONE",
      "BEGIN:VEVENT", "DTSTART;TZID=Europe/Amsterdam:20261217T110000", "DURATION:PT1H", "UID:5c1a@bakker.test",
      "SUMMARY:Quarter figures", "ORGANIZER;CN=Noor Bakker:mailto:noor@bakker.test",
      "ATTENDEE;JSID=d41d8cd9;PARTSTAT=NEEDS-ACTION;RSVP=TRUE:mailto:daan@bakker.test",
      "END:VEVENT", "END:VCALENDAR",
    ].join("\r\n");
    const inv = parseInvite(ics);
    expect(inv).toMatchObject({ method: "REQUEST", uid: "5c1a@bakker.test", title: "Quarter figures", organizer: "noor@bakker.test" });
    expect(inv.start?.toISOString()).toBe("2026-12-17T10:00:00.000Z");
    expect(inv.end?.toISOString()).toBe("2026-12-17T11:00:00.000Z");
  });
  it("reads durations in weeks, days, hours, minutes and seconds", () => {
    expect(icsDuration("PT1H")).toBe(3_600_000);
    expect(icsDuration("PT1H30M")).toBe(5_400_000);
    expect(icsDuration("P1DT2H")).toBe(26 * 3_600_000);
    expect(icsDuration("P1W")).toBe(7 * 86_400_000);
    expect(icsDuration("PT45S")).toBe(45_000);
    expect(icsDuration("P")).toBe(0);
    expect(icsDuration("one hour")).toBe(0);
  });
  it("reads a time in its zone, and a date alone", () => {
    expect(icsDate("20261210T140000", ";TZID=Europe/Amsterdam")?.toISOString()).toBe("2026-12-10T13:00:00.000Z");
    expect(icsDate("20260710T140000", ";TZID=Europe/Amsterdam")?.toISOString()).toBe("2026-07-10T12:00:00.000Z");
    expect(dateValue(icsDate("20261210") ?? new Date(0))).toBe("2026-12-10");
    expect(icsDate("tomorrow")).toBeNull();
  });
  it("finds the clashes, leaving out the invitation itself and what you declined", () => {
    const ev = (id: string, h: number, status = "accepted"): CalEvent => ({
      id, calendarIds: ["cal"], title: id, privacy: "public",
      start: new Date(2026, 11, 10, h).toISOString(), end: new Date(2026, 11, 10, h + 1).toISOString(),
      attendees: [{ email: "me@x.test", status }],
    });
    const events = [ev("invite", 13), ev("lunch", 13), ev("call", 14), ev("skipped", 13, "declined")];
    expect(clashes(events, new Date(2026, 11, 10, 13), new Date(2026, 11, 10, 14), "invite", "me@x.test").map((e) => e.id)).toEqual(["lunch"]);
  });
});
