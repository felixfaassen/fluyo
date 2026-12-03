import { describe, expect, it } from "vitest";
import type { AuditEntry, Summary } from "./api";
import { byMonth, clearedText, counts, decidedToday, waiting } from "./triage";

const msg = (id: string, email: string, receivedAt = "2026-12-03T09:00:00Z", unread = true): Summary => ({
  id, threadId: id, receivedAt, from: [{ name: id, email }], subject: id, preview: "", unread,
});

const entry = (operation: string, time: string, targets: string[], status = 204): AuditEntry => ({ operation, time, targets, status });

describe("waiting", () => {
  it("groups by sender, case-insensitive, with the oldest message as the first", () => {
    const w = waiting([msg("c", "Eva@x.test"), msg("b", "news@y.test"), msg("a", "eva@x.test")]);
    expect(w.map((x) => [x.addr, x.first.id, x.count])).toEqual([["eva@x.test", "a", 2], ["news@y.test", "b", 1]]);
  });
});

describe("decidedToday", () => {
  it("keeps the latest decision per sender and drops undone ones and failures", () => {
    const decides = [
      entry("decide-sender", "2026-12-03T08:00:00Z", ["eva@x.test", "updates"]),
      entry("decide-sender", "2026-12-03T09:00:00Z", ["eva@x.test", "in"]),
      entry("decide-sender", "2026-12-03T08:30:00Z", ["marco@z.test", "block"]),
      entry("decide-sender", "2026-12-03T08:40:00Z", ["fail@z.test", "in"], 502),
    ];
    const undecides = [entry("undecide-sender", "2026-12-03T08:45:00Z", ["marco@z.test"])];
    expect(decidedToday(decides, undecides)).toEqual([{ addr: "eva@x.test", decision: "in", agent: undefined }]);
  });
});

describe("byMonth", () => {
  it("labels this year's months by name and older ones with the year", () => {
    const g = byMonth([msg("a", "r@x", "2026-12-02T09:00:00Z"), msg("b", "r@x", "2026-12-01T09:00:00Z"), msg("c", "r@x", "2025-11-20T09:00:00Z")], new Date("2026-12-03T12:00:00Z"));
    expect(g.map((x) => [x.label, x.items.length])).toEqual([["December", 2], ["November 2025", 1]]);
  });
});

describe("counts and clearedText", () => {
  it("say how many are unread and cleared", () => {
    expect(counts([msg("a", "r@x"), msg("b", "r@x", undefined, false)])).toBe("1 unread, 2 in all.");
    expect(counts([msg("b", "r@x", undefined, false)])).toBe("1 in all.");
    expect(clearedText(6, "updates")).toBe("6 updates cleared. You can still find them in search.");
    expect(clearedText(1, "receipts")).toBe("1 receipt cleared. You can still find them in search.");
  });
});
