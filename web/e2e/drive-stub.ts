import type { Page, Route } from "@playwright/test";

const json = (route: Route, body: unknown, status = 200) =>
  route.fulfill({ status, contentType: "application/json", body: JSON.stringify(body) });

export const me = "noor@x.test";
export const ago = (min: number) => new Date(Date.now() - min * 60_000).toISOString();

interface Node { dir: boolean; size: number; modified: string; lockedBy?: string; lockedSince?: string; body?: string }
type Group = { group: string; access: "read" | "write" };

/**
 * The drive stubbed in the browser: a tree in memory behind list-drive, the upload in parts and
 * WebDAV, so the page's writes show in its next listing. Folders under /Closed answer 403.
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

  constructor() {
    for (const d of ["/Projects", "/Projects/Havenkwartier", "/Projects/Havenkwartier/Drawings", "/Sales", "/Archive", "/People", `/People/${me}`]) this.dir(d, 600);
    this.file("/Projects/Havenkwartier/offer-havenkwartier.docx", 86_000, 32, { lockedBy: "daan@x.test", lockedSince: ago(40) });
    this.file("/Projects/Havenkwartier/offer-havenkwartier (conflict ben@x.test 2026-12-22 10.31 UTC).docx", 86_500, 20);
    this.file("/Projects/Havenkwartier/site-plan.pdf", 2_400_000, 90);
    this.file("/Projects/Havenkwartier/notes.txt", 120, 300, { body: "Meeting notes\nThe quay wall goes first." });
    this.file("/Projects/Havenkwartier/facade.png", 412_000, 2000);
    this.file(`/People/${me}/budget.xlsx`, 18_000, 3000);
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
      return { name: k.split("/").at(-1), dir: n.dir, size: n.size, modified: n.modified, items: n.dir ? this.children(k).length : undefined, lockedBy: n.lockedBy, lockedSince: n.lockedSince };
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
        this.file(path, 0, 0);
        return r.fulfill({ status: 201 });
    }
    return r.fulfill({ status: 405 });
  }
}
