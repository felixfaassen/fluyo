import { describe, expect, it } from "vitest";
import { aheadLabel, byDay, choices, city, clock, dayHeading, dayLong, lengthLabel, monthGrid, monthName, monthSpan, noticeLabel } from "./booking";

describe("booking", () => {
  it("reads lengths, notice and reach as people say them", () => {
    expect([15, 30, 60, 90, 120].map(lengthLabel)).toEqual(["15 min", "30 min", "1 hour", "1 hour 30 min", "2 hours"]);
    expect([240, 1440, 2880, 45].map(noticeLabel)).toEqual(["4 hours", "1 day", "2 days", "45 min"]);
    expect([7, 28, 10].map(aheadLabel)).toEqual(["1 week", "4 weeks", "10 days"]);
    expect(city("America/New_York")).toBe("New York");
    expect(choices([0, 5, 15], 20)).toEqual([0, 5, 15, 20]);
  });

  it("groups slots by the host's day, across midnight and a clock change", () => {
    const slots = [
      { start: "2026-12-14T08:00:00Z", end: "2026-12-14T08:30:00Z" },
      { start: "2026-12-14T12:30:00Z", end: "2026-12-14T13:00:00Z" },
      { start: "2026-12-14T23:30:00Z", end: "2026-12-15T00:00:00Z" },
      { start: "2026-10-25T09:00:00Z", end: "2026-10-25T09:30:00Z" },
    ];
    const ams = byDay(slots, "Europe/Amsterdam");
    expect([...ams.keys()]).toEqual(["2026-12-14", "2026-12-15", "2026-10-25"]);
    expect(ams.get("2026-12-14")?.map((s) => [s.time, s.afternoon])).toEqual([["09:00", false], ["13:30", true]]);
    expect(ams.get("2026-12-15")?.[0].time).toBe("00:30");
    expect(ams.get("2026-10-25")?.[0].time).toBe("10:00"); // winter time from that night
    expect(clock("2026-12-14T23:30:00Z", "America/New_York")).toBe("18:30");
  });

  it("lays out a month from Monday", () => {
    const g = monthGrid(2026, 11); // December 2026 starts on a Tuesday
    expect(g.slice(0, 2)).toEqual([null, "2026-12-01"]);
    expect(g.length % 7).toBe(0);
    expect(g.filter(Boolean).length).toBe(31);
    expect(monthName(2026, 11)).toBe("December 2026");
    expect(dayHeading("2026-12-14")).toBe("Monday 14");
    expect(dayLong("2026-12-15")).toBe("Tuesday 15 December");
  });

  it("asks a month's slots with a day to spare on either side", () => {
    const [after, before] = monthSpan(2026, 11);
    expect(after.toISOString()).toBe("2026-11-30T00:00:00.000Z");
    expect(before.toISOString()).toBe("2027-01-02T00:00:00.000Z");
  });
});
