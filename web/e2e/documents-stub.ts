import type { Page, Route } from "@playwright/test";
import { ago, Drive, me } from "./drive-stub";

// Where Office files open, the editor in the browser and Collabora's page in its frame, stubbed
// for documents.spec.ts.

export const json = (route: Route, body: unknown, status = 200) => route.fulfill({ status, contentType: "application/json", body: JSON.stringify(body) });
export const editorHost = "http://editor.test";
export const folder = "/Projects/Havenkwartier";
export const offer = `${folder}/offer-havenkwartier.docx`;

type How = "ask" | "browser" | "desktop";

/** Where files open (get-settings-opening, get-admin-documents) and the editor in the browser (open-drive-document), stubbed. */
export class Docs {
  how: Record<"word" | "excel" | "powerpoint", How> = { word: "ask", excel: "ask", powerpoint: "ask" };
  own: Partial<Record<"word" | "excel" | "powerpoint", How>> = {};
  choose = true;
  editor = true;
  puts: string[] = [];
  opened: string[] = [];
  /** Who the editor's stub says is in the document besides you. */
  others = ["Daan Mulder"];
  constructor(public drive: Drive) {}

  opening() {
    const kind = (k: "word" | "excel" | "powerpoint") => ({ how: (this.choose && this.own[k]) || this.how[k], default: this.how[k], own: this.choose && !!this.own[k], at: ago(60 * 24) });
    return { word: kind("word"), excel: kind("excel"), powerpoint: kind("powerpoint"), choose: this.choose, editor: this.editor, setBy: "femke.hoogland@x.test" };
  }
  org() {
    return { ...this.how, choose: this.choose, chosen: Object.keys(this.own).length ? 4 : 3, editor: this.editor, setBy: "femke.hoogland@x.test" };
  }

  async install(page: Page) {
    await this.drive.install(page);
    await page.route("**/api/v1/settings/opening", (r) => {
      if (r.request().method() === "PUT") {
        const b = r.request().postDataJSON() as { kind: "word"; how: How | "" };
        this.puts.push(`${b.kind} ${b.how}`);
        if (b.how) this.own[b.kind] = b.how;
        else delete this.own[b.kind];
      }
      return json(r, this.opening());
    });
    await page.route("**/api/v1/admin/documents", (r) => {
      if (r.request().method() === "PUT") {
        const b = r.request().postDataJSON();
        this.puts.push(`org ${b.word} ${b.excel} ${b.powerpoint} ${b.choose}`);
        this.how = { word: b.word, excel: b.excel, powerpoint: b.powerpoint };
        this.choose = b.choose;
      }
      return json(r, this.org());
    });
    await page.route("**/api/v1/drive/open", (r) => {
      const { path } = r.request().postDataJSON() as { path: string };
      this.opened.push(path);
      if (!this.editor) return json(r, { title: "Not Implemented", status: 501, detail: "the editor in the browser is off on this instance" }, 501);
      const n = this.drive.nodes.get(path);
      const word = n?.lockedBy && !n.inBrowser ? n.lockedBy : undefined;
      return json(r, {
        fileId: "f1", url: `${editorHost}/browser/dist/cool.html?WOPISrc=${encodeURIComponent("http://fluyo.test/wopi/files/f1")}`, accessToken: `tok-${this.opened.length}`,
        accessTokenTtl: Date.now() + 36_000_000, expires: new Date(Date.now() + 36_000_000).toISOString(), readOnly: !!word, lockedBy: word,
      });
    });
    // Collabora's page in the frame: it says it is ready, answers Get_Views, and shows the token it was given.
    await page.route(`${editorHost}/**`, async (r) => {
      const form = new URLSearchParams(r.request().postData() ?? "");
      const views = [{ ViewId: 0, UserName: "Noor Bakker", IsCurrentView: true }, ...this.others.map((n, i) => ({ ViewId: i + 1, UserName: n }))];
      await r.fulfill({
        status: 200, contentType: "text/html", body: `<!doctype html><html><head><meta charset="utf-8"><style>body{margin:0;background:#e9ebee;font:15px system-ui;color:#222}.tb{background:#f7f7f7;border-bottom:1px solid #ddd;padding:8px 16px;font-size:13px;color:#555}.pg{background:#fff;width:680px;margin:24px auto;min-height:760px;padding:64px 72px;box-sizing:border-box;box-shadow:0 1px 3px rgba(0,0,0,.15)}h1{font-size:22px;margin:0 0 16px}</style></head><body><div class="tb">File · Home · Insert · Layout · Review · View <button id="save">Save</button></div><div class="pg"><p data-testid="frame-token" style="font-size:11px;color:#aaa">${r.request().method()} ${form.get("access_token")} ${form.get("access_token_ttl") ? "ttl" : ""}</p>
<h1>Offer 2026-031: Havenkwartier, phase 2</h1><p>Bakker Advies proposes the mobility plan for the harbour quarter in three parts.</p></div><script>
const post = (id, v) => parent.postMessage(JSON.stringify({ MessageId: id, Values: v }), "*");
addEventListener("message", (e) => { const m = JSON.parse(e.data);
  if (m.MessageId === "Host_PostmessageReady") post("App_LoadingStatus", { Status: "Document_Loaded" });
  if (m.MessageId === "Get_Views") post("Get_Views_Resp", ${JSON.stringify(views)}); });
document.getElementById("save").onclick = () => { post("Doc_ModifiedStatus", { Modified: true }); setTimeout(() => post("Doc_ModifiedStatus", { Modified: false }), 50); };
post("App_LoadingStatus", { Status: "Frame_Ready" });
</script></body></html>`,
      });
    });
  }
}

export async function setup(page: Page, f?: (d: Docs) => void) {
  const docs = new Docs(new Drive());
  f?.(docs);
  await docs.install(page);
  return docs;
}

/** What the Settings and Admin pages read besides where files open. */
export async function pages(page: Page) {
  await page.route("**/api/v1/admin/booking/style", (r) => json(r, { css: "", peopleMayAdd: false, domains: [] }));
  await page.route("**/api/v1/admin/booking", (r) => json(r, { allowed: true, maxAheadDays: 56, minNoticeMinutes: 0, outsideAgents: true }));
  await page.route("**/api/v1/admin/calendar**", (r) => json(r, { detail: "this instance has no groups for everyone yet" }, 409));
  await page.route("**/api/v1/admin/drive/**", (r) => json(r, r.request().url().endsWith("retention") ? { days: 365, max: 100 } : { items: [] }));
  await page.route("**/api/v1/settings/signature**", (r) => json(r, {
    template: "{name}", name: "", role: "", phone: "", accountName: "Noor Bakker", email: me, booking: "", signature: "Noor Bakker", html: { mode: "" }, signatureHtml: "", admin: true, addToNew: true, addToReplies: true,
  }));
}
