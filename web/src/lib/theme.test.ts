import { describe, expect, it } from "vitest";
import { appearanceKey, applyAppearance, readAppearance, saveAppearance } from "./theme";

const store = (init: Record<string, string> = {}) => {
  const m = new Map(Object.entries(init));
  return { getItem: (k: string) => m.get(k) ?? null, setItem: (k: string, v: string) => void m.set(k, v), removeItem: (k: string) => void m.delete(k), m };
};

describe("appearance", () => {
  it("reads light or dark, and system for anything else", () => {
    expect(readAppearance(store({ [appearanceKey]: "dark" }))).toBe("dark");
    expect(readAppearance(store({ [appearanceKey]: "light" }))).toBe("light");
    expect(readAppearance(store({ [appearanceKey]: "purple" }))).toBe("system");
    expect(readAppearance(store())).toBe("system");
    expect(readAppearance({ getItem: () => { throw new Error("off"); } })).toBe("system");
  });

  it("sets data-theme for light and dark, and removes it for system", () => {
    const root = { dataset: {} as DOMStringMap };
    applyAppearance("dark", root);
    expect(root.dataset.theme).toBe("dark");
    applyAppearance("system", root);
    expect(root.dataset.theme).toBeUndefined();
  });

  it("saves the choice and forgets it for system", () => {
    const s = store();
    const root = { dataset: {} as DOMStringMap };
    saveAppearance("light", s, root);
    expect(s.m.get(appearanceKey)).toBe("light");
    expect(root.dataset.theme).toBe("light");
    saveAppearance("system", s, root);
    expect(s.m.has(appearanceKey)).toBe(false);
    expect(root.dataset.theme).toBeUndefined();
  });
});
