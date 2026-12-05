import { describe, expect, it } from "vitest";
import type { Reading } from "./api";
import { Batch, chips, markedText, maxBatch, nextSender } from "./reading";

const r = (id: string, email: string, unread = true, name = ""): Reading => ({
  id, threadId: id, receivedAt: "2026-12-04T07:30:00Z", from: [{ name, email }], subject: id, unread, text: "", pictures: 0,
});

describe("reading view", () => {
  const items = [r("u1", "lab@stadslab.example", false, "Stadslab"), r("u2", "Lab@Stadslab.example"), r("u3", "news@pakhuis.example"), r("u4", "lab@stadslab.example")];

  it("jumps to the next sender, past more of the same one", () => {
    expect(nextSender(items, 0)).toBe(2);
    expect(nextSender(items, 2)).toBe(3);
    expect(nextSender(items, 3)).toBe(-1);
  });

  it("names each sender once, at their first update, unread when any of theirs is", () => {
    expect(chips(items)).toEqual([
      { addr: "lab@stadslab.example", name: "Stadslab", index: 0, unread: true },
      { addr: "news@pakhuis.example", name: "news@pakhuis.example", index: 2, unread: true },
    ]);
  });

  it("sends what was scrolled past in batches of at most the API's limit, each id once", () => {
    const b = new Batch();
    b.add("a");
    b.add("a");
    b.add("b");
    expect(b.take()).toEqual(["a", "b"]);
    expect(b.take()).toEqual([]);
    for (let i = 0; i < maxBatch + 5; i++) b.add(`m${i}`);
    expect(b.take()).toHaveLength(maxBatch);
    expect(b.size).toBe(5);
  });

  it("says how many it marked", () => {
    expect(markedText(1)).toBe("1 update marked read.");
    expect(markedText(3)).toBe("3 updates marked read.");
  });
});
