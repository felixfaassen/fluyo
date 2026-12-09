import { describe, expect, it } from "vitest";
import { breakpointProblems, definedNames, missingDark, problems } from "./check-tokens.js";

const defined = definedNames(
  { color: { tokens: [{ name: "ink" }, { name: "status.reply.bg" }] }, type: { families: { sans: "x" }, groups: [{ styles: [{ name: "body" }] }] } },
  ":root { --hairline: 1px; }",
);

describe("check-tokens", () => {
  it("accepts tokens and layout dimensions", () => {
    expect(problems("color: var(--ink); background: var(--status-reply-bg); border: var(--hairline) solid; font: var(--body-size) var(--font-sans);", defined)).toEqual([]);
    expect(problems("{#each items as m}{/each} <a href=\"#top\">", defined)).toEqual([]);
    expect(problems("width: 30%; opacity: .55; z-index: 5; flex: 1 1 0;", defined)).toEqual([]);
  });

  it("finds literal colours, sizes, durations and curves", () => {
    const found = (s) => problems(s, defined).map(([, m]) => m);
    expect(found("color: #2b5f7a;")).toEqual(["a literal colour: #2b5f7a"]);
    expect(found("box-shadow: 0 0 0 3px rgba(0,0,0,.3);")).toHaveLength(2);
    expect(found("padding: 12px;")).toEqual(["a literal size or duration: 12px"]);
    expect(found("transition: opacity 140ms;")).toEqual(["a literal size or duration: 140ms"]);
    expect(found("transition-timing-function: cubic-bezier(.2,1,.3,1);")).toEqual(["a literal easing: cubic-bezier("]);
    expect(found("transition: opacity var(--hairline) ease-in-out;")).toEqual(["a literal easing: ease-in-out"]);
  });

  it("finds a var() that no token defines", () => {
    expect(problems("color: var(--inc);", defined)).toEqual([[1, "var(--inc) is not a token or layout dimension"]]);
  });

  it("checks media query widths against layout.breakpoint-phone", () => {
    const tokens = { layout: { tokens: [{ name: "breakpoint-phone", value: "720px" }] } };
    expect(breakpointProblems("@media (max-width: 720px) {", tokens)).toEqual([]);
    expect(breakpointProblems("@media (prefers-reduced-motion: reduce) {", tokens)).toEqual([]);
    expect(breakpointProblems("a\n@media (max-width: 760px) {", tokens)).toEqual([[2, "media query width 760px is not layout.breakpoint-phone (720px)"]]);
  });

  it("finds a colour without its dark value", () => {
    const tokens = {
      color: { tokens: [{ name: "ink", value: { light: "#1c2120", dark: "#e9ece9" } }, { name: "toast", value: "{ink}" }, { name: "ground", value: "#f6f6f3" }, { name: "half", value: { light: "#fff" } }] },
      shadow: { tokens: [{ name: "shadow-raised", value: "0 12px 28px -10px rgba(28, 33, 32, 0.22)" }] },
      space: { tokens: [{ name: "space-1", value: "4px" }] },
      type: { families: {}, groups: [] },
    };
    expect(missingDark(tokens)).toEqual(["ground", "half", "shadow-raised"]);
  });
});
