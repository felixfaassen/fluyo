import { describe, expect, it } from "vitest";
import type { Contact } from "./api";
import { colleague, countLine, groupOf, groups, letterOf, lettered, lines, rowLine } from "./contacts";

const c = (name: string, email = "", organization = ""): Contact => ({ id: name, name, emails: email ? [email] : [], phones: [], ...(organization ? { organization } : {}) });

describe("contacts", () => {
  it("has six letter groups, A–D to U–Z", () => {
    expect(groups.map((g) => g.label)).toEqual(["A–D", "E–H", "I–L", "M–P", "Q–T", "U–Z"]);
  });
  it("lists a name under its first letter without accents, and anything else under #", () => {
    expect(letterOf("Émile Laurent")).toBe("E");
    expect(letterOf("  ruben")).toBe("R");
    expect(letterOf("123 Taxi")).toBe("#");
    expect(groupOf("R")).toBe(4);
    expect(groupOf("#")).toBe(0);
  });
  it("sorts by name and marks the first row of each letter", () => {
    const rows = lettered([c("Bram"), c("anouk"), c("Bas"), c("Daan")]);
    expect(rows.map((r) => [r.contact.name, r.letter])).toEqual([["anouk", "A"], ["Bas", "B"], ["Bram", ""], ["Daan", "D"]]);
  });
  it("counts colleagues by the domain of the person signed in", () => {
    const cs = [c("Daan", "daan@bakker.test"), c("Ruben", "ruben@dewit.nl"), c("Femke", "FEMKE@Bakker.test")];
    expect(colleague(cs[2], "noor@bakker.test")).toBe(true);
    expect(countLine(cs, "noor@bakker.test")).toBe("3 people, 2 of them colleagues");
    expect(countLine([cs[0]], "noor@bakker.test")).toBe("1 person, a colleague");
    expect(countLine([cs[1]], "noor@bakker.test")).toBe("1 person");
  });
  it("shows the company and the address on a row", () => {
    expect(rowLine(c("Ruben", "ruben@dewit.nl", "De Wit Logistiek"))).toBe("De Wit Logistiek · ruben@dewit.nl");
    expect(rowLine(c("Bram", "bram@visser.nl"))).toBe("bram@visser.nl");
  });
  it("splits a field on lines, commas and semicolons", () => {
    expect(lines(" a@x.nl\n\nb@x.nl, c@x.nl;")).toEqual(["a@x.nl", "b@x.nl", "c@x.nl"]);
  });
});
