import { describe, expect, it } from "vitest";
import { marks, placeName, tokens, withoutOperators, words } from "./search";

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
