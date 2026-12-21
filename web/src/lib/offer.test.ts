import { describe, expect, it } from "vitest";
import { around, joined, offerLinks } from "./offer";
import { compared, merged, offset, slotsOf } from "./offertime";

const t = (s: string) => new Date(`2026-12-15T${s}:00Z`);

describe("slotsOf", () => {
  it("cuts a long block into options of the length", () => {
    expect(slotsOf(t("09:00"), t("10:15"), 30).map((d) => d.toISOString().slice(11, 16))).toEqual(["09:00", "09:30"]);
  });
  it("makes a short block one option", () => {
    expect(slotsOf(t("09:00"), t("09:15"), 30)).toEqual([t("09:00")]);
  });
});

describe("merged", () => {
  it("keeps each start once, in order, at most max", () => {
    expect(merged([t("10:00"), t("09:00"), t("10:00")], 12)).toEqual([t("09:00"), t("10:00")]);
    expect(merged([t("10:00"), t("09:00")], 1)).toEqual([t("09:00")]);
  });
});

describe("offerLinks", () => {
  const link = "ya2yn6lqn7lwqvgmamuaoj7ya4";
  it("finds each offer once, on this origin only", () => {
    const text = `10:00  https://fluyo.test/t/${link}/1\n10:30  https://fluyo.test/t/${link}/2\nhttps://else.test/t/${link}/3`;
    expect(offerLinks(text, "https://fluyo.test")).toEqual([{ link, n: 1 }]);
    expect(offerLinks("https://fluyo.test/t/short/1", "https://fluyo.test")).toEqual([]);
  });
});

describe("around and joined", () => {
  it("takes a block out of a text and puts it back", () => {
    const text = joined("Hi Tomás,", "BLOCK", "Noor");
    expect(text).toBe("Hi Tomás,\n\nBLOCK\n\nNoor");
    expect(around(text, "BLOCK")).toEqual({ before: "Hi Tomás,", after: "Noor" });
    expect(around(text, "OTHER")).toBeNull();
    expect(joined("", "BLOCK", "")).toBe("BLOCK");
  });
});

describe("zones", () => {
  it("compares two clocks", () => {
    expect(offset("Europe/Amsterdam", t("12:00"))).toBe(60);
    expect(compared("Europe/Lisbon", "Europe/Amsterdam", t("12:00"))).toBe("an hour later");
    expect(compared("Europe/Amsterdam", "Europe/Lisbon", t("12:00"))).toBe("an hour earlier");
    expect(compared("Europe/Amsterdam", "Europe/Paris", t("12:00"))).toBe("the same time");
    expect(compared("Europe/Amsterdam", "Asia/Kolkata", t("12:00"))).toBe("4 h 30 min later");
  });
});
