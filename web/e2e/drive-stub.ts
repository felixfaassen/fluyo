import type { Page, Route } from "@playwright/test";

const json = (route: Route, body: unknown, status = 200) =>
  route.fulfill({ status, contentType: "application/json", body: JSON.stringify(body) });

export const me = "noor@x.test";
export const ago = (min: number) => new Date(Date.now() - min * 60_000).toISOString();

interface Node { dir: boolean; size: number; modified: string; lockedBy?: string; lockedSince?: string; inBrowser?: boolean; body?: string }
type Group = { group: string; access: "read" | "write" };
export interface Version { id: string; size: number; time: string; by?: string }

/**
 * The drive stubbed in the browser: a tree in memory behind list-drive, the upload in parts,
 * WebDAV and a file's versions, so the page's writes show in its next listing. Folders under /Closed
 * answer 403; a restore answers 423 on a locked file and 403 where the folder is read only.
 */
export class Drive {
  nodes = new Map<string, Node>();
  groups: Record<string, Group[]> = {
    Projects: [{ group: "projects@x.test", access: "write" }],
    Sales: [{ group: "sales@x.test", access: "write" }],
    Archive: [{ group: "everyone@x.test", access: "read" }],
  };
  parts = new Map<string, number>();
  /** While set, every part waits for it: an upload stays in flight. */
  hold: Promise<void> | null = null;
  requests: string[] = [];
  /** Each file's versions, oldest first. */
  versions = new Map<string, Version[]>();
  keep = { days: 365, max: 100 };

  constructor() {
    for (const d of ["/Projects", "/Projects/Havenkwartier", "/Projects/Havenkwartier/Drawings", "/Sales", "/Archive", "/People", `/People/${me}`]) this.dir(d, 600);
    this.file("/Projects/Havenkwartier/offer-havenkwartier.docx", 86_000, 32, { lockedBy: "daan@x.test", lockedSince: ago(40) });
    this.file("/Projects/Havenkwartier/offer-havenkwartier (conflict ben@x.test 2026-12-22 10.31 UTC).docx", 86_500, 20);
    this.file("/Projects/Havenkwartier/site-plan.pdf", 2_400_000, 90);
    this.file("/Projects/Havenkwartier/notes.txt", 120, 300, { body: "Meeting notes\nThe quay wall goes first." });
    this.file("/Projects/Havenkwartier/facade.png", 412_000, 2000);
    this.file(`/People/${me}/budget.xlsx`, 18_000, 3000);
    this.file("/Archive/handbook-2026.pdf", 640_000, 9000);
    const by = ["noor@x.test", "noor@x.test", "daan.mulder@x.test", "noor@x.test", "femke.hoogland@x.test", "daan.mulder@x.test", "femke.hoogland@x.test", "femke.hoogland@x.test"];
    this.versions.set("/Projects/Havenkwartier/site-plan.pdf", by.map((b, i) => ({ id: String(1000 + i), size: 2_000_000 + i * 50_000, time: ago(90 + (by.length - 1 - i) * 1440 * 3), by: b })));
    this.versions.set("/Projects/Havenkwartier/offer-havenkwartier.docx", [{ id: "2000", size: 79_000, time: ago(4000), by: me }, { id: "2001", size: 86_000, time: ago(32), by: "daan@x.test" }]);
    this.versions.set("/Projects/Havenkwartier/notes.txt", [{ id: "3000", size: 90, time: ago(2000), by: me }, { id: "3001", size: 120, time: ago(300), by: "daan@x.test" }]);
    this.versions.set("/Archive/handbook-2026.pdf", [{ id: "4000", size: 600_000, time: ago(20000), by: "femke.hoogland@x.test" }, { id: "4001", size: 640_000, time: ago(9000) }]);
  }
  dir(p: string, min = 5) {
    this.nodes.set(p, { dir: true, size: 0, modified: ago(min) });
  }
  file(p: string, size: number, min = 5, extra: Partial<Node> = {}) {
    this.nodes.set(p, { dir: false, size, modified: ago(min), ...extra });
  }
  children(p: string) {
    const pre = p === "/" ? "/" : p + "/";
    return [...this.nodes.keys()].filter((k) => k.startsWith(pre) && !k.slice(pre.length).includes("/"));
  }
  access(p: string) {
    const s = p.split("/").filter(Boolean);
    if (!s.length || (s[0] === "People" && s.length === 1)) return { write: false, own: false, groups: [] };
    if (s[0] === "People") return { write: true, own: true, groups: [] };
    const groups = this.groups[s[0]] ?? [];
    return { write: groups.some((g) => g.access === "write"), own: false, groups };
  }

  async install(page: Page) {
    await page.route("**/auth/me", (r) => json(r, { user: me, admin: true }));
    await page.route("**/api/v1/mail/streams/*", (r) => json(r, { items: [] }));
    await page.route("**/api/v1/mail/folders", (r) => json(r, { items: [] }));
    await page.route("**/api/v1/drive/list?*", (r) => this.list(r));
    await page.route("**/api/v1/drive/upload?*", (r) => this.upload(r));
    await page.route("**/api/v1/drive/versions**", (r) => this.version(r));
    await page.route("**/api/v1/drive/search?*", (r) => {
      const q = (new URL(r.request().url()).searchParams.get("q") ?? "").toLowerCase();
      return json(r, { items: [...this.nodes.keys()].filter((k) => (k.split("/").at(-1) ?? "").toLowerCase().includes(q)).sort() });
    });
    await page.route("**/dav/drive/**", (r) => this.dav(r));
    await page.route("**/dav/drive", (r) => this.dav(r));
  }
  list(r: Route) {
    const p = new URL(r.request().url()).searchParams.get("path") ?? "/";
    if (p.startsWith("/Closed")) return json(r, { title: "Forbidden", status: 403, detail: "no access" }, 403);
    if (p === "/Broken") return json(r, { title: "Internal Server Error", status: 500, detail: "x" }, 500);
    if (!this.nodes.has(p) && p !== "/") return json(r, { title: "Not Found", status: 404, detail: "not found" }, 404);
    const items = this.children(p).map((k) => {
      const n = this.nodes.get(k)!;
      return { name: k.split("/").at(-1), dir: n.dir, size: n.size, modified: n.modified, items: n.dir ? this.children(k).length : undefined, lockedBy: n.lockedBy, lockedSince: n.lockedSince, inBrowser: n.inBrowser };
    });
    return json(r, { items, access: this.access(p) });
  }
  async upload(r: Route) {
    if (this.hold && r.request().method() === "PUT") await this.hold;
    const u = new URL(r.request().url());
    const path = u.searchParams.get("path")!;
    const size = Number(u.searchParams.get("size"));
    const got = this.parts.get(path) ?? 0;
    // As the drive does: a name with one of : * ? " < > | or ending in a dot is refused.
    if (/[:*?"<>|]|\.$/.test(path.split("/").at(-1) ?? "")) return json(r, { title: "Bad Request", status: 400, detail: "a name holds none of / \\ : * ? \" < > |" }, 400);
    if (r.request().method() === "GET") return json(r, { received: got });
    const offset = Number(u.searchParams.get("offset"));
    this.requests.push(`part ${path} ${offset}`);
    if (offset !== got) return json(r, { title: "Conflict", status: 409, detail: `the upload stands at ${got} bytes` }, 409);
    const now = got + (r.request().postDataBuffer()?.length ?? 0);
    if (now < size) {
      this.parts.set(path, now);
      return json(r, { received: now });
    }
    this.parts.delete(path);
    this.file(path, size, 0);
    return json(r, { received: now, done: { path } });
  }
  version(r: Route) {
    const req = r.request();
    const u = new URL(req.url());
    const path = u.searchParams.get("path") ?? "";
    const vs = this.versions.get(path) ?? [];
    const id = u.pathname.split("/")[5];
    if (!id) return json(r, { items: vs, keep: this.keep });
    const v = vs.find((x) => x.id === id);
    if (!v) return json(r, { title: "Not Found", status: 404, detail: "not found" }, 404);
    if (req.method() === "GET") return r.fulfill({ status: 200, contentType: "application/octet-stream", body: `version ${id}` });
    this.requests.push(`restore ${path} ${id}`);
    const n = this.nodes.get(path);
    if (n?.lockedBy) return json(r, { title: "Locked", status: 423, detail: "a program has this file open and locked" }, 423);
    if (!this.access(path.slice(0, path.lastIndexOf("/"))).write) return json(r, { title: "Forbidden", status: 403, detail: "no access to this folder" }, 403);
    const made = { id: String(Number(vs.at(-1)!.id) + 1), size: v.size, time: new Date().toISOString(), by: me };
    this.versions.set(path, [...vs, made]);
    this.file(path, v.size, 0);
    return json(r, made);
  }
  dav(r: Route) {
    const req = r.request();
    const path = decodeURIComponent(new URL(req.url()).pathname.replace(/^\/dav\/drive/, "")) || "/";
    this.requests.push(`${req.method()} ${path}`);
    if (req.method() !== "GET" && req.headers()["fluyo-client"] !== "web") return r.fulfill({ status: 403 });
    const n = this.nodes.get(path);
    switch (req.method()) {
      case "GET":
        return n ? r.fulfill({ status: 200, contentType: path.endsWith(".txt") ? "text/plain" : "application/octet-stream", body: n.body ?? "x" }) : r.fulfill({ status: 404 });
      case "MKCOL":
        if (n) return r.fulfill({ status: 405 });
        this.dir(path, 0);
        return r.fulfill({ status: 201 });
      case "MOVE": {
        const to = decodeURIComponent(new URL(req.headers()["destination"], "http://x.test").pathname.replace(/^\/dav\/drive/, ""));
        if (!n) return r.fulfill({ status: 404 });
        if (this.nodes.has(to)) return r.fulfill({ status: 412 });
        for (const k of [...this.nodes.keys()]) {
          if (k === path || k.startsWith(path + "/")) {
            this.nodes.set(to + k.slice(path.length), this.nodes.get(k)!);
            this.nodes.delete(k);
          }
        }
        return r.fulfill({ status: 201 });
      }
      case "DELETE":
        // As the drive does: a folder stays while a file in it is locked.
        if ([...this.nodes].some(([k, x]) => k.startsWith(path + "/") && x.lockedBy)) return r.fulfill({ status: 423 });
        for (const k of [...this.nodes.keys()]) if (k === path || k.startsWith(path + "/")) this.nodes.delete(k);
        return r.fulfill({ status: 204 });
      case "PUT":
        this.file(path, req.postDataBuffer()?.length ?? 0, 0);
        return r.fulfill({ status: 201 });
    }
    return r.fulfill({ status: 405 });
  }
}
