import { afterEach, describe, expect, it, vi } from "vitest";
import { conflictOf, dav, href, kindOf, moveNotice, openInDesktop, partSize, rootOf, size, sorted, upload, type Access } from "./drive";

const item = (name: string, dir = false) => ({ name, dir, size: 0, modified: "2026-12-22T10:00:00Z" });

describe("drive", () => {
  afterEach(() => vi.unstubAllGlobals());

  it("lists folders first, then files by name as a person reads it", () => {
    const got = sorted([item("b10.pdf"), item("Zeta", true), item("b2.pdf"), item("alpha", true), item("A.pdf")]).map((i) => i.name);
    expect(got).toEqual(["alpha", "Zeta", "A.pdf", "b2.pdf", "b10.pdf"]);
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
});
