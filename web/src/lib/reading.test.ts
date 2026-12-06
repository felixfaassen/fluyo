import { describe, expect, it } from "vitest";
import { Batch, markedText, maxBatch } from "./reading";

describe("reading view", () => {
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
