import { describe, expect, it } from "vitest";
import type { Summary } from "./api";
import { earlier, firstName, greeting, initials, listTime, longDate, senderName, tint } from "./format";

const now = new Date(2026, 11, 2, 10, 30); // Wednesday 2 December 2026

describe("format", () => {
  it("greets by the time of day", () => {
    expect(greeting(new Date(2026, 11, 2, 9))).toBe("Good morning");
    expect(greeting(new Date(2026, 11, 2, 12))).toBe("Good afternoon");
    expect(greeting(new Date(2026, 11, 2, 18))).toBe("Good evening");
    expect(firstName("felix@fluyo.test")).toBe("Felix");
    expect(firstName("noor.bakker@x.test")).toBe("Noor");
    expect(firstName("felix")).toBe("Felix");
  });

  it("writes dates the way the design does", () => {
    expect(longDate(now)).toBe("Wednesday 2 December");
    expect(listTime(new Date(2026, 11, 2, 9, 41).toISOString(), now)).toBe("09:41");
    expect(listTime(new Date(2026, 11, 1, 9).toISOString(), now)).toBe("Yesterday");
    expect(listTime(new Date(2026, 10, 30, 9).toISOString(), now)).toBe("Mon");
    expect(listTime(new Date(2026, 10, 25, 9).toISOString(), now)).toBe("25 Nov");
  });

  it("names and paints senders", () => {
    expect(senderName([{ name: "Ruben de Wit", email: "r@x.test" }])).toBe("Ruben de Wit");
    expect(senderName([{ email: "r@x.test" }])).toBe("r@x.test");
    expect(senderName(null)).toBe("Unknown sender");
    expect(initials("Ruben de Wit")).toBe("RW");
    expect(initials("felix")).toBe("F");
    expect(tint("Ruben de Wit")).toBe(tint("Ruben de Wit"));
    expect(tint("Ruben de Wit")).toBeLessThan(5);
  });

  it("finds the earlier messages of a conversation, oldest first", () => {
    const s = (id: string, threadId: string, at: string) => ({ id, threadId, receivedAt: at }) as Summary;
    const open = s("c", "t", "2026-12-02T09:00:00Z");
    const all = [s("b", "t", "2026-12-01T09:00:00Z"), open, s("x", "u", "2026-11-01T09:00:00Z"), s("a", "t", "2026-11-28T09:00:00Z"), s("b", "t", "2026-12-01T09:00:00Z"), s("d", "t", "2026-12-03T09:00:00Z")];
    expect(earlier(all, open).map((m) => m.id)).toEqual(["a", "b"]);
  });
});
