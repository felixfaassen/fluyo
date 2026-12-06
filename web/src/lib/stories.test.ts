import { describe, expect, it } from "vitest";
import type { Story } from "./api";
import { dayName, finished, leadOf, sections, storyHref } from "./stories";

const now = new Date(2026, 11, 6, 12, 0);
const at = (daysAgo: number) => new Date(2026, 11, 6 - daysAgo, 9, 0).toISOString();
const s = (id: string, ago = 0, picture: string | null = null, unread = true): Story => ({
  id, messageId: id.split(".")[0], sender: { name: "Stadslab", email: "lab@stadslab.test" }, receivedAt: at(ago), unread, subject: "",
  title: id, lead: "", picture, link: "", site: "", images: "none", whole: false, plain: false,
});

describe("magazine", () => {
  it("groups the last seven days and leaves older stories out", () => {
    const got = sections([s("a.0"), s("b.0", 1), s("c.0", 3), s("d.0", 6), s("e.0", 7)], now);
    expect(got.map((x) => [x.label, x.items.map((i) => i.id)])).toEqual([
      ["Today", ["a.0"]], ["Yesterday", ["b.0"]], ["Earlier this week", ["c.0", "d.0"]],
    ]);
  });

  it("names the day under a story", () => {
    expect(dayName(at(0), now)).toBe("Today");
    expect(dayName(at(1), now)).toBe("Yesterday");
    expect(dayName(at(3), now)).toBe("Thursday");
  });

  it("leads with the newest story that has a picture", () => {
    expect(leadOf([s("a.0"), s("a.1", 0, "p"), s("b.0", 0, "q")])?.id).toBe("a.1");
    expect(leadOf([s("a.0")])).toBeUndefined();
  });

  it("marks a newsletter read once every story of it was seen and all of them are loaded", () => {
    const items = [s("a.0"), s("a.1"), s("b.0"), s("b.1"), s("c.0", 0, null, false)];
    expect(finished(items, new Set(["a.0"]), false)).toEqual([]);
    expect(finished(items, new Set(["a.0", "a.1", "b.0", "b.1", "c.0"]), false)).toEqual(["a", "b"]);
    // b's last loaded story ends the page: more of b may follow, until the list ends.
    const page = items.slice(0, 4);
    expect(finished(page, new Set(["a.0", "a.1", "b.0", "b.1"]), false)).toEqual(["a"]);
    expect(finished(page, new Set(["a.0", "a.1", "b.0", "b.1"]), true)).toEqual(["a", "b"]);
  });

  it("links to the opened story", () => {
    expect(storyHref("m 1.2")).toBe("/updates/story/m%201.2");
  });
});
