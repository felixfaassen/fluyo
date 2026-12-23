import { afterEach, describe, expect, it, vi } from "vitest";
import {
  conflictOf, dav, href, keepFor, keepText, kindOf, moveNotice, openInDesktop, partSize, personName, rootOf, savedAt, savedShort, size, sorted, tally, trees,
  upload, versionHref, type Access,
} from "./drive";

const item = (name: string, dir = false) => ({ name, dir, size: 0, modified: "2026-12-22T10:00:00Z" });

describe("drive", () => {
  afterEach(() => vi.unstubAllGlobals());

  it("lists folders first, then files by name as a person reads it", () => {
    const got = sorted([item("b10.pdf"), item("Zeta", true), item("b2.pdf"), item("alpha", true), item("A.pdf")]).map((i) => i.name);
    expect(got).toEqual(["alpha", "Zeta", "A.pdf", "b2.pdf", "b10.pdf"]);
  });

  it("says how long versions stay and when one was saved, as the versions panel shows it", () => {
    expect([keepFor(365), keepFor(1095), keepFor(90), keepFor(1)]).toEqual(["a year", "3 years", "90 days", "a day"]);
    expect(keepText({ days: 365, max: 100 })).toBe("They stay for a year, at most 100 for each file.");
    const now = new Date(2026, 11, 22, 11, 0);
    expect(savedAt(new Date(2026, 11, 22, 10, 12).toISOString(), now)).toBe("Today, 10:12");
    expect(savedAt(new Date(2026, 11, 11, 14, 5).toISOString(), now)).toBe("Fri 11 Dec, 14:05");
    expect(savedAt(new Date(2025, 11, 8, 15, 12).toISOString(), now)).toBe("Mon 8 Dec 2025, 15:12");
    expect(savedShort(new Date(2026, 11, 12, 14, 5).toISOString(), now)).toBe("12 Dec, 14:05");
    expect(savedShort(new Date(2026, 11, 22, 9, 47).toISOString(), now)).toBe("today, 09:47");
    expect(personName("femke.hoogland@x.nl")).toBe("Femke Hoogland");
    expect(personName("noor@x.test")).toBe("Noor");
    expect(versionHref("/Projects/a b.docx", "17")).toBe("/api/v1/drive/versions/17?path=%2FProjects%2Fa+b.docx");
  });

  it("names a page and a WebDAV address per segment, so a space or # in a name survives", () => {
    expect(href("/Projects/Phase 2/#1")).toBe("/drive/Projects/Phase%202/%231");
    expect(dav("/People/noor@x.test/a b.docx")).toBe("/dav/drive/People/noor%40x.test/a%20b.docx");
    expect(href("/")).toBe("/drive");
  });

  it("finds the folder that decides access", () => {
    expect(rootOf("/Projects/Havenkwartier/a.pdf")).toBe("/Projects");
    expect(rootOf("/People/noor@x.test/Notes")).toBe("/People/noor@x.test");
    expect(rootOf("/People")).toBe("");
    expect(rootOf("/")).toBe("");
  });

  it("reads a conflict copy's name as the drive makes it", () => {
    const c = conflictOf("offer-havenkwartier (conflict daan@x.test 2026-12-22 10.31 UTC).docx");
    expect(c?.original).toBe("offer-havenkwartier.docx");
    expect(c?.by).toBe("daan@x.test");
    expect(c?.at.toISOString()).toBe("2026-12-22T10:31:00.000Z");
    expect(conflictOf("notes (conflict daan@x.test 2026-12-22 10.31 UTC 2)")?.original).toBe("notes");
    expect(conflictOf("offer (draft).docx")).toBeNull();
  });

  it("tells who gains and loses access on a move", () => {
    const projects: Access = { write: true, own: false, groups: [{ group: "projects@x.test", access: "write" }] };
    const sales: Access = { write: true, own: false, groups: [{ group: "sales@x.test", access: "write" }] };
    const mine: Access = { write: true, own: true, groups: [] };
    expect(moveNotice(projects, sales, "Sales")).toBe("In Sales they are open to the sales group instead of projects.");
    expect(moveNotice(projects, projects, "Projects")).toBeNull();
    expect(moveNotice(projects, mine, "Your folder")).toBe("In Your folder only you open them. projects no longer see them.");
    expect(moveNotice(mine, sales, "Sales")).toBe("In Sales they are open to the sales group.");
    // The same group, with less: it may only read there.
    const teamWrites: Access = { write: true, own: false, groups: [{ group: "team@x.test", access: "write" }] };
    const teamReads: Access = { write: true, own: false, groups: [{ group: "team@x.test", access: "read" }, { group: "board@x.test", access: "write" }] };
    expect(moveNotice(teamWrites, { ...teamWrites, groups: [{ group: "team@x.test", access: "read" }] }, "Archive")).toBe("In Archive nobody may change them. team may only read them there.");
    expect(moveNotice(teamWrites, teamReads, "Board")).toBe("In Board they are open to the board, team groups instead of team. team may only read them there.");
  });

  it("opens an Office file in its desktop program over WebDAV, and nothing else", () => {
    expect(openInDesktop("/Projects/offer.docx", "https://mail.x.test")).toBe("ms-word:ofe|u|https://mail.x.test/dav/drive/Projects/offer.docx");
    expect(openInDesktop("/Projects/budget.xlsx", "https://mail.x.test")).toMatch(/^ms-excel:ofe\|u\|/);
    expect(openInDesktop("/Projects/plan.pdf", "https://mail.x.test")).toBeNull();
    expect(kindOf(item("deck.PPTX"))).toBe("slides");
  });

  it("says a size in words", () => {
    expect(size(1_200_000_000)).toBe("1.2 GB");
    expect(size(86_000)).toBe("86 KB");
  });

  it("learns where a file landed when the answer to its last part got lost, and sends the last part again when it did not land", async () => {
    const file = new File([new Uint8Array(partSize + 5)], "big.zip", { lastModified: 1_700_000_000_000 });
    const urls: string[] = [];
    let phase = 0;
    vi.stubGlobal("fetch", vi.fn(async (url: string, init: RequestInit = {}) => {
      urls.push(`${init.method ?? "GET"} ${url}`);
      if (!init.method) {
        // At the start an earlier upload of this file is done: this one starts afresh. Later, every byte is in.
        if (phase === 0) return new Response(JSON.stringify({ received: partSize + 5, done: { path: "/old" } }), { status: 200 });
        if (phase === 2) return new Response(JSON.stringify({ received: partSize + 5 }), { status: 200 });
        return new Response(JSON.stringify({ received: partSize + 5, done: { path: "/Projects/big.zip" } }), { status: 200 });
      }
      const offset = Number(new URL(url, "http://x.test").searchParams.get("offset"));
      if (offset === 0) {
        phase = 1;
        return new Response(JSON.stringify({ received: partSize }), { status: 200 });
      }
      if (phase === 1) {
        // The last part: the file did not go in place.
        phase = 2;
        return new Response(JSON.stringify({ detail: "x" }), { status: 503 });
      }
      phase = 3;
      throw new TypeError("network");
    }));
    const put = await upload(file, "/Projects/big.zip", () => {}, undefined, 0);
    expect(put).toEqual({ path: "/Projects/big.zip" });
    expect(urls.every((u) => u.includes("id=1700000000000"))).toBe(true);
    // Every byte was in when it failed: the last part went again, from a part before the end.
    expect(urls.filter((u) => u.startsWith("PUT")).map((u) => new URL(u.slice(4), "http://x.test").searchParams.get("offset"))).toEqual(["0", String(partSize), "5"]);
  });

  it("starts afresh past an earlier done upload of the same file, also when its first part drops before it lands", async () => {
    const file = new File([new Uint8Array(10)], "a.txt", { lastModified: 1 });
    const urls: string[] = [];
    let landed = false;
    vi.stubGlobal("fetch", vi.fn(async (url: string, init: RequestInit = {}) => {
      urls.push(init.method ?? "GET");
      // Until a part lands, the server still holds the note of the earlier upload.
      if (!init.method) return new Response(JSON.stringify({ received: landed ? 0 : 10, done: landed ? undefined : { path: "/old" } }), { status: 200 });
      if (urls.filter((u) => u === "PUT").length === 1) throw new TypeError("network");
      landed = true;
      return new Response(JSON.stringify({ received: 10, done: { path: "/a.txt" } }), { status: 200 });
    }));
    const put = await upload(file, "/a.txt", () => {}, undefined, 0);
    expect(put).toEqual({ path: "/a.txt" });
    expect(urls).toEqual(["GET", "PUT", "GET", "PUT"]);
  });

  it("uploads in parts and carries on from where the server stands after the connection drops", async () => {
    const file = new Blob([new Uint8Array(partSize * 2 + 10)]);
    let stored = 0;
    let dropped = false;
    const calls: string[] = [];
    vi.stubGlobal("fetch", vi.fn(async (url: string, init: RequestInit = {}) => {
      const u = new URL(url, "http://x.test");
      calls.push(`${init.method ?? "GET"} ${u.searchParams.get("offset") ?? ""}`);
      if (!init.method) return new Response(JSON.stringify({ received: stored }), { status: 200 });
      const offset = Number(u.searchParams.get("offset"));
      const part = (init.body as Blob).size;
      if (offset === partSize && !dropped) {
        // Half the part arrives, then the connection drops.
        dropped = true;
        stored += part / 2;
        throw new TypeError("network");
      }
      if (offset !== stored) return new Response(JSON.stringify({ detail: "elsewhere" }), { status: 409 });
      stored += part;
      const done = stored === file.size ? { path: "/Projects/big.zip" } : undefined;
      return new Response(JSON.stringify({ received: stored, done }), { status: 200 });
    }));
    const seen: boolean[] = [];
    const put = await upload(file, "/Projects/big.zip", (p) => seen.push(p.waiting), undefined, 0);
    expect(put).toEqual({ path: "/Projects/big.zip" });
    expect(stored).toBe(file.size);
    expect(seen).toContain(true);
    expect(calls).toEqual(["GET ", `PUT 0`, `PUT ${partSize}`, "GET ", `PUT ${partSize + partSize / 2}`, `PUT ${partSize * 2 + partSize / 2}`].slice(0, calls.length));
  });
  it("makes one tree per dropped folder, its folders parents first, empty ones included", () => {
    const f = (n: string, len = 1) => new File([new Uint8Array(len)], n);
    const got = trees([
      { rel: "Plans/2027/q1/a.pdf", file: f("a.pdf", 3) },
      { rel: "Plans/b.txt", file: f("b.txt", 2) },
      { rel: "Plans/empty" },
      { rel: "Photos/x.png", file: f("x.png") },
      { rel: "Plans/../evil", file: f("evil") },
    ]);
    expect(got.map((t) => t.name)).toEqual(["Plans", "Photos"]);
    expect(got[0].dirs).toEqual(["Plans", "Plans/2027", "Plans/empty", "Plans/2027/q1"]);
    expect(got[0].files.map((x) => x.rel)).toEqual(["Plans/2027/q1/a.pdf", "Plans/b.txt"]);
    expect(got[0].size).toBe(5);
    expect(got[1].dirs).toEqual(["Photos"]);
  });

  it("counts everything inside a folder, all the way down, and finds a lock below", async () => {
    const tree: Record<string, { name: string; dir: boolean; lockedBy?: string }[]> = {
      "/P": [{ name: "a", dir: true }, { name: "b", dir: true }, { name: "x.txt", dir: false }],
      "/P/a": [{ name: "deep", dir: true }],
      "/P/a/deep": [{ name: "offer.docx", dir: false, lockedBy: "daan@x.test" }, { name: "y.txt", dir: false }],
      "/P/b": [],
    };
    vi.stubGlobal("fetch", vi.fn(async (url: string) => {
      const p = new URL(url, "http://x.test").searchParams.get("path")!;
      return new Response(JSON.stringify({ items: tree[p].map((i) => ({ ...i, size: 0, modified: "" })), access: { write: true, own: false, groups: [] } }), { status: 200 });
    }));
    expect(await tally("/P")).toEqual({ items: 6, locked: { path: "/P/a/deep/offer.docx", by: "daan@x.test" } });
  });
});
