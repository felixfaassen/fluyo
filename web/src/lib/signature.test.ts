import { describe, expect, it } from "vitest";
import { renderSignature } from "./signature";

const tpl = "{name}\n{role} · Bakker Advies\n{phone}\nbakker-advies.nl";

describe("signature", () => {
  it("fills in the fields as the server does", () => {
    expect(renderSignature(tpl, { name: "Noor Bakker", role: "Adviseur", phone: "+31 30 123 45 67" }))
      .toBe("Noor Bakker\nAdviseur · Bakker Advies\n+31 30 123 45 67\nbakker-advies.nl");
  });

  it("leaves out a line with an empty field, its separator included", () => {
    expect(renderSignature(tpl, { name: "Noor Bakker", phone: " " })).toBe("Noor Bakker\nbakker-advies.nl");
    expect(renderSignature("{name}\n", {})).toBe("");
  });
});
