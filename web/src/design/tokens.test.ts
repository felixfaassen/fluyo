import { describe, expect, it } from "vitest";
import { tokensCSS } from "./tokens";

describe("tokensCSS", () => {
  const css = tokensCSS({
    color: { tokens: [{ name: "ink", value: { light: "#1c2120", dark: "#e9ece9" } }, { name: "toast", value: "{ink}" }] },
    space: { tokens: [{ name: "space-1", value: "4px" }] },
    type: { families: {}, groups: [] },
  } as unknown as Parameters<typeof tokensCSS>[0]);
  const block = (sel: string) => css.split("\n").find((l) => l.startsWith(sel)) ?? "";

  it("writes light on :root and dark under data-theme and the device setting", () => {
    expect(block(":root{")).toContain("--ink:#1c2120;");
    expect(block(":root[data-theme=dark]{")).toContain("--ink:#e9ece9;");
    expect(block("@media (prefers-color-scheme: dark){:root:not([data-theme=light]){")).toContain("--ink:#e9ece9;");
  });

  it("pins the light values and the references in .mode-light, and leaves the rest out", () => {
    const pin = block(".mode-light{");
    expect(pin).toContain("--ink:#1c2120;");
    expect(pin).toContain("--toast:var(--ink);");
    expect(pin).not.toContain("--space-1");
  });
});
