import { describe, expect, it } from "vitest";
import { ignored, pick } from "./keys";

// A stand-in for an element: closest matches the selector against a field, or against a tick box
// that is only a field to selectors that leave checkboxes out.
const el = (field: boolean | "checkbox") =>
  ({ closest: (sel: string) => (field === "checkbox" ? (sel.includes(":not([type=checkbox])") ? null : {}) : field ? {} : null) }) as unknown as EventTarget;
const press = (over: Partial<KeyboardEvent> = {}) => ({ key: "a", metaKey: false, ctrlKey: false, altKey: false, target: el(false), ...over });

describe("keys", () => {
  it("leaves keys to fields and to the browser", () => {
    expect(ignored(press())).toBe(false);
    expect(ignored(press({ target: el(true) }))).toBe(true);
    expect(ignored(press({ metaKey: true }))).toBe(true);
    expect(ignored(press({ ctrlKey: true }))).toBe(true);
    expect(ignored(press({ altKey: true }))).toBe(true);
    expect(ignored(press({ target: null }))).toBe(false);
    // A row's tick box has focus after a click or Tab: the keys still work.
    expect(ignored(press({ target: el("checkbox") }))).toBe(false);
  });

  it("selects the row below after one leaves, the one above at the end", () => {
    // Still there: it stays selected, wherever it moved.
    expect(pick(["a", "b", "c"], "b", 0)).toBe(1);
    // The middle row left: the one below takes its place.
    expect(pick(["a", "c"], "b", 1)).toBe(1);
    // The last row left: the one above.
    expect(pick(["a", "b"], "c", 2)).toBe(1);
    // The only row left: nothing to select.
    expect(pick([], "a", 0)).toBe(-1);
  });
});
