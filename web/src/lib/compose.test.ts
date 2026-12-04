import { describe, expect, it } from "vitest";
import { isAddress, sizeText, suggest, toAddress } from "./compose";

const people = [
  { name: "Femke Hoogland", email: "femke@hoogland.nl" },
  { name: "Ruben de Wit", email: "ruben@dewit.nl" },
  { email: "planning@jaarbeurs.nl" },
  { name: "Marloes Visser", email: "m.visser@havenkwartier.nl" },
];

describe("compose", () => {
  it("tells a mail address from one that is not", () => {
    for (const s of ["femke@hoogland.nl", "m.visser@havenkwartier.nl", "a+b@x.co.uk"]) expect(isAddress(s), s).toBe(true);
    for (const s of ["daan@mulder", "daan", "@x.nl", "a b@x.nl", "Femke <femke@hoogland.nl>", "a@x."]) expect(isAddress(s), s).toBe(false);
  });

  it("reads a typed address with or without a name", () => {
    expect(toAddress(" Ruben de Wit <ruben@dewit.nl>,")).toEqual({ name: "Ruben de Wit", email: "ruben@dewit.nl" });
    expect(toAddress('"Visser, Marloes" <m@x.nl>')).toEqual({ name: "Visser, Marloes", email: "m@x.nl" });
    expect(toAddress("noor@example.nl;")).toEqual({ email: "noor@example.nl" });
  });

  it("suggests people by the start of a name or address first, then by any part, without the ones already added", () => {
    expect(suggest("ru", people).map((a) => a.email)).toEqual(["ruben@dewit.nl"]);
    expect(suggest("Vis", people).map((a) => a.email)).toEqual(["m.visser@havenkwartier.nl"]);
    expect(suggest("jaarbeurs", people).map((a) => a.email)).toEqual(["planning@jaarbeurs.nl"]);
    expect(suggest("de", people).map((a) => a.email)).toEqual(["ruben@dewit.nl"]);
    expect(suggest("nl", people).map((a) => a.email)).toEqual(people.map((a) => a.email));
    expect(suggest("nl", people, [{ email: "FEMKE@hoogland.nl" }])).toHaveLength(3);
    expect(suggest("  ", people)).toEqual([]);
  });

  it("shows at most eight people", () => {
    const many = Array.from({ length: 20 }, (_, i) => ({ email: `p${i}@x.nl` }));
    expect(suggest("p", many)).toHaveLength(8);
    expect(suggest("p", many)[0].email).toBe("p0@x.nl");
  });

  it("puts a size in bytes, KB or MB", () => {
    expect(sizeText(820)).toBe("820 bytes");
    expect(sizeText(182_400)).toBe("182 KB");
    expect(sizeText(2_430_000)).toBe("2.4 MB");
    expect(sizeText(212_000_000)).toBe("212 MB");
  });
});
