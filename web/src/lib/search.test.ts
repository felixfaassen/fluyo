import { describe, expect, it } from "vitest";
import { ApiError } from "./api";
import { latest, marks, placeName, tokens, withoutOperators, words } from "./search";

/** A task that answers when told to, and records whether it was aborted. */
function later<T>() {
  let answer!: (v: T) => void;
  let fail!: (e: unknown) => void;
  const t = { aborted: false, answer: (v: T) => answer(v), fail: (e: unknown) => fail(e) };
  const task = (signal: AbortSignal) =>
    new Promise<T>((res, rej) => {
      [answer, fail] = [res, rej];
      signal.addEventListener("abort", () => (t.aborted = true));
    });
  return { t, task };
}

describe("latest", () => {
  it("never lets a slow first answer replace a newer one", async () => {
    const run = latest<string>();
    const a = later<string>();
    const b = later<string>();
    const first = run(a.task);
    const second = run(b.task);
    expect(a.t.aborted).toBe(true);
    b.t.answer("pakhuis");
    a.t.answer("pak");
    expect(await second).toBe("pakhuis");
    expect(await first).toBeUndefined();
  });

  it("retries once after a 429, after the server's Retry-After", async () => {
    const waited: number[] = [];
    const run = latest<string>(async (ms) => void waited.push(ms));
    let calls = 0;
    let slow = false;
    const got = await run(async () => {
      if (++calls === 1) throw new ApiError(429, "Too many requests", "", 2);
      return "pak";
    }, () => (slow = true));
    expect([got, calls, slow, waited]).toEqual(["pak", 2, true, [2000]]);
  });

  it("gives up after the second try, and waits a second without Retry-After", async () => {
    const waited: number[] = [];
    const run = latest<string>(async (ms) => void waited.push(ms));
    let calls = 0;
    await expect(run(async () => (calls++, Promise.reject(new ApiError(0, "Fluyo could not be reached.", ""))))).rejects.toThrow("could not be reached");
    expect([calls, waited]).toEqual([2, [1000]]);
  });

  it("does not retry an answer that says the search is wrong", async () => {
    const run = latest<string>(async () => undefined);
    let calls = 0;
    await expect(run(async () => (calls++, Promise.reject(new ApiError(422, "in: takes a stream", ""))))).rejects.toThrow("in: takes");
    expect(calls).toBe(1);
  });

  it("drops a retry that a newer search overtook", async () => {
    // The wait ends only when the newer search aborts it.
    const run = latest<string>((_, signal) => new Promise<void>((r) => signal.addEventListener("abort", () => r())));
    const first = run(async () => Promise.reject(new ApiError(429, "", "", 1)));
    await new Promise((r) => setTimeout(r));
    const second = run(async () => "pakh");
    expect(await first).toBeUndefined();
    expect(await second).toBe("pakh");
  });
});

describe("search", () => {
  it("reads words and operators as the API does", () => {
    expect(tokens(`pakhuis from:"ruben de wit"  in:archive`)).toEqual(["pakhuis", 'from:"ruben de wit"', "in:archive"]);
    expect(words(`Pakhuis from:ruben has:attachment in:archive "upper room" has:photo subject:x`)).toEqual(["pakhuis", "upper", "room", "has:photo", "subject:x"]);
    expect(withoutOperators("pakhuis from:ruben has:attachment roadmap")).toBe("pakhuis roadmap");
    expect(words("from:")).toEqual(["from:"]);
  });

  it("marks the searched words", () => {
    expect(marks("Open evening at the Pakhuis.", ["pakhuis"])).toEqual([
      { t: "Open evening at the ", hit: false },
      { t: "Pakhuis", hit: true },
      { t: ".", hit: false },
    ]);
    expect(marks("pakhuis-floorplan.pdf", ["pakhuis", "a.b"])).toEqual([{ t: "pakhuis", hit: true }, { t: "-floorplan.pdf", hit: false }]);
    expect(marks("No words", [])).toEqual([{ t: "No words", hit: false }]);
    expect(marks("", ["x"])).toEqual([]);
  });

  it("names the place", () => {
    expect(placeName({ in: "archive" })).toBe("Archive");
    expect(placeName({ in: "spam" })).toBe("Junk");
    expect(placeName({ in: "folder", folder: "Havenkwartier" })).toBe("Havenkwartier");
  });
});
