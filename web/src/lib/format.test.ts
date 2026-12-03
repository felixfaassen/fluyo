import { describe, expect, it } from "vitest";
import { andList, firstName, folded, greeting, initials, listTime, longDate, senderName, shortName, tint } from "./format";

const now = new Date(2026, 11, 2, 10, 30); // Wednesday 2 December 2026

describe("format", () => {
  it("names the people of a conversation", () => {
    expect(andList([])).toBe("");
    expect(andList(["Ruben"])).toBe("Ruben");
    expect(andList(["Ruben", "Marloes"])).toBe("Ruben and Marloes");
    expect(andList(["Ruben", "Marloes", "Ines"])).toBe("Ruben, Marloes and Ines");
    expect(shortName({ name: "Ruben de Wit", email: "r@x.test" })).toBe("Ruben");
    expect(shortName({ email: "news@x.test" })).toBe("news");
  });

  it("folds the middle of a long conversation", () => {
    expect([1, 2, 3, 4, 5, 6].map(folded)).toEqual([0, 0, 0, 0, 2, 3]);
  });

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
});
