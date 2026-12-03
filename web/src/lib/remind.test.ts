import { describe, expect, it } from "vitest";
import { byDue, choices, confirmLabel, monthGrid, moment, nextInPile, picked, pileSummary } from "./remind";

// Wednesday 2 December 2026, 09:30 local time.
const now = new Date(2026, 11, 2, 9, 30);

describe("choices", () => {
  it("offers later today, tomorrow and next Monday", () => {
    expect(choices(now).map((c) => [c.id, c.when, c.at.getDate(), c.at.getHours()])).toEqual([
      ["later", "17:00", 2, 17],
      ["tomorrow", "Thu 3 Dec, 08:00", 3, 8],
      ["week", "Mon 7 Dec, 08:00", 7, 8],
    ]);
  });
  it("drops later today in the evening, and next week on a Monday is the Monday after", () => {
    expect(choices(new Date(2026, 11, 2, 18)).map((c) => c.id)).toEqual(["tomorrow", "week"]);
    expect(choices(new Date(2026, 11, 7, 9))[2].at.getDate()).toBe(14);
  });
});

describe("moment and confirmLabel", () => {
  it("reads like the canvas", () => {
    expect(moment(new Date(2026, 11, 2, 17), now)).toBe("today at 17:00");
    expect(moment(new Date(2026, 11, 3, 8), now)).toBe("tomorrow at 08:00");
    expect(moment(new Date(2026, 11, 14, 8), now)).toBe("Mon 14 Dec at 08:00");
    expect(confirmLabel(new Date(2026, 11, 2, 17), now)).toBe("Remind me at 17:00");
    expect(confirmLabel(new Date(2026, 11, 3, 8), now)).toBe("Remind me tomorrow");
    expect(confirmLabel(new Date(2026, 11, 14, 8), now)).toBe("Remind me Mon 14 Dec");
    expect(confirmLabel(new Date(2026, 11, 14, 13, 30), now)).toBe("Remind me Mon 14 Dec at 13:30");
  });
});

describe("picked and monthGrid", () => {
  it("joins a date and a time, and refuses an empty one", () => {
    expect(picked("2026-12-14", "08:00")).toEqual(new Date(2026, 11, 14, 8));
    expect(picked("", "08:00")).toBeNull();
  });
  it("starts December 2026 on a Tuesday", () => {
    const g = monthGrid(2026, 11);
    expect(g[0]).toBeNull();
    expect(g[1]?.getDate()).toBe(1);
    expect(g.length).toBe(32);
  });
});

describe("pileSummary", () => {
  const m = (receivedAt: string, remindAt?: string) => ({ receivedAt, remindAt });
  it("counts To reply and names the oldest day", () => {
    expect(pileSummary("toreply", [m("2026-12-02T08:00:00"), m("2026-11-30T09:00:00")], now)).toBe(
      "2 messages wait for your answer. The oldest is from Monday.",
    );
    expect(pileSummary("toreply", [m("2026-12-02T08:00:00")], now)).toBe("1 message waits for your answer. The oldest is from today.");
  });
  it("counts Keep", () => {
    expect(pileSummary("keep", [m("2026-12-01T08:00:00")], now)).toBe("1 message you want to hold on to.");
  });
  it("names the next reminder, whatever the order", () => {
    const items = [m("2026-12-01T08:00:00", new Date(2026, 11, 14, 8).toISOString()), m("2026-12-01T08:00:00", new Date(2026, 11, 2, 17).toISOString())];
    expect(pileSummary("remind", items, now)).toBe("2 messages are out of your Inbox until their moment. The next one is back today at 17:00.");
    expect(byDue(items)[0]).toBe(items[1]);
  });
});

describe("nextInPile", () => {
  it("opens the next one down, wraps to the first, and ends on an empty pile", () => {
    expect(nextInPile(["a", "b", "c"], "b", ["a", "c"])).toBe("c");
    expect(nextInPile(["a", "b", "c"], "c", ["a", "b"])).toBe("a");
    expect(nextInPile(["a", "b"], "a", ["b", "new"])).toBe("b");
    expect(nextInPile(["a"], "a", [])).toBeUndefined();
  });
});
