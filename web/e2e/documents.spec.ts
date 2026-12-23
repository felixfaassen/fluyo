import { expect, test, type Page, type Route } from "@playwright/test";
import { ago, Drive, me } from "./drive-stub";

// Drive canvas row 8, opening a document: the choice, the editor page around a stubbed Collabora on
// its own host, Settings › Opening documents, Admin › Documents and a mail attachment.

const json = (route: Route, body: unknown, status = 200) => route.fulfill({ status, contentType: "application/json", body: JSON.stringify(body) });
const editorHost = "http://editor.test";
const folder = "/Projects/Havenkwartier";
const offer = `${folder}/offer-havenkwartier.docx`;

type How = "ask" | "browser" | "desktop";

/** Where files open (get-settings-opening, get-admin-documents) and the editor in the browser (open-drive-document), stubbed. */
class Docs {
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
        status: 200, contentType: "text/html", body: `<!doctype html><html><body><p data-testid="frame-token">${r.request().method()} ${form.get("access_token")} ${form.get("access_token_ttl") ? "ttl" : ""}</p>
<p>Bakker Advies · Offer 2026-031</p><button id="save">Save</button><script>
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

async function setup(page: Page, f?: (d: Docs) => void) {
  const docs = new Docs(new Drive());
  f?.(docs);
  await docs.install(page);
  return docs;
}

/** What the Settings and Admin pages read besides where files open. */
async function pages(page: Page) {
  await page.route("**/api/v1/admin/booking/style", (r) => json(r, { css: "", peopleMayAdd: false, domains: [] }));
  await page.route("**/api/v1/admin/booking", (r) => json(r, { allowed: true, maxAheadDays: 56, minNoticeMinutes: 0, outsideAgents: true }));
  await page.route("**/api/v1/admin/calendar**", (r) => json(r, { detail: "this instance has no groups for everyone yet" }, 409));
  await page.route("**/api/v1/admin/drive/**", (r) => json(r, r.request().url().endsWith("retention") ? { days: 365, max: 100 } : { items: [] }));
  await page.route("**/api/v1/settings/signature**", (r) => json(r, {
    template: "{name}", name: "", role: "", phone: "", accountName: "Noor Bakker", email: me, booking: "", signature: "Noor Bakker", html: { mode: "" }, signatureHtml: "", admin: true, addToNew: true, addToReplies: true,
  }));
}

const row = (page: Page, name: string) => page.getByTestId("drive-list").locator("a.name").filter({ hasText: new RegExp(`^${name.replace(/[.()]/g, "\\$&")}$`) });

test("Opening a Word file asks where, remembers the answer, and opens the editor page with who is in it", async ({ page }) => {
  const docs = await setup(page, (d) => {
    // Daan edits it in the browser now: the lock is the editor's.
    d.drive.nodes.get(offer)!.inBrowser = true;
  });
  await page.goto(`/drive${folder}`);
  await row(page, "offer-havenkwartier.docx").click();

  const dialog = page.getByRole("dialog", { name: "Open offer-havenkwartier.docx" });
  await expect(dialog).toContainText("Where do you want to work on it?");
  await expect(dialog.getByRole("radio", { name: /Edit in the browser/ })).toBeChecked();
  await expect(dialog).toContainText("Daan is in it now");
  await expect(dialog.getByRole("radio", { name: /Open in Word on this computer/ })).toBeVisible();
  await expect(dialog).toContainText("while Daan edits in the browser, Word opens it to read");
  await dialog.getByTestId("doc-open-remember").check();
  await dialog.getByRole("link", { name: "Open in the browser" }).click();

  await expect(page).toHaveURL(/\/document\/Projects\/Havenkwartier\/offer-havenkwartier\.docx$/);
  expect(docs.puts).toEqual(["word browser"]);
  await expect(page.getByTestId("status-line")).toContainText("Word files open in the browser from now on");
  const bar = page.getByTestId("document-page");
  await expect(bar.getByRole("heading", { level: 1 })).toHaveText("offer-havenkwartier.docx");
  await expect(bar.getByRole("navigation", { name: "Where this file is" }).getByRole("link")).toHaveText(["Drive", "Projects", "Havenkwartier"]);
  // The form went into the frame on the editor's own host, with the token.
  const frame = page.frameLocator("[data-testid=editor-frame]");
  await expect(frame.getByTestId("frame-token")).toHaveText("POST tok-1 ttl");
  await expect(page.getByTestId("presence")).toContainText("Daan Mulder is editing with you");
  await expect(bar.getByTestId("editor-open-desktop")).toHaveAttribute("href", /^ms-word:ofe\|u\|http:\/\/[^/]+\/dav\/drive\/Projects\/Havenkwartier\/offer-havenkwartier\.docx$/);

  // A save in the editor shows in the bar.
  await frame.getByRole("button", { name: "Save" }).click();
  await expect(page.getByTestId("saved-state")).toHaveText(/^Saved \d\d:\d\d$/);

  // Full screen with F, back with Esc; the bar stays one slim line.
  await page.getByTestId("document-page").getByRole("heading").click();
  await page.keyboard.press("f");
  await expect(page.getByTestId("editor-exit-full")).toBeVisible();
  await expect(page.getByRole("navigation", { name: "Where this file is" })).toHaveCount(0);
  await page.keyboard.press("Escape");
  await expect(page.getByTestId("editor-full")).toBeVisible();

  // Versions opens over the editor; back goes to the folder.
  await bar.getByTestId("editor-versions").click();
  await expect(page.getByRole("dialog", { name: "Versions of offer-havenkwartier.docx" }).getByTestId("version")).toHaveCount(2);
  await page.keyboard.press("Escape");
  await bar.getByRole("link", { name: "Back to Havenkwartier" }).click();
  await expect(page).toHaveURL(new RegExp(`/drive/Projects/Havenkwartier$`));

  // Remembered: the next click goes straight to the editor.
  await row(page, "offer-havenkwartier.docx").click();
  await expect(page).toHaveURL(/\/document\/Projects\/Havenkwartier\/offer-havenkwartier\.docx$/);
});

test("Open in Word says what Word asks the first time; a desktop choice opens Word without asking", async ({ page }) => {
  const docs = await setup(page, (d) => d.drive.nodes.get(offer)!.lockedBy = undefined);
  await page.goto(`/drive${folder}`);
  await row(page, "offer-havenkwartier.docx").click();
  const dialog = page.getByRole("dialog");
  await dialog.getByRole("radio", { name: /Open in Word on this computer/ }).check();
  const go = dialog.getByTestId("doc-open-go");
  await expect(go).toHaveText("Open in Word");
  await expect(go).toHaveAttribute("href", /^ms-word:ofe\|u\|/);
  await go.click();
  await expect(dialog.getByRole("heading")).toHaveText("Word is opening offer-havenkwartier.docx");
  await expect(dialog.getByTestId("doc-open-signin")).toContainText(`User name${me}`);
  await expect(dialog.getByTestId("doc-open-signin")).toContainText("fluyo app-password new");
  await expect(dialog).toContainText("Nothing happened? Word may not be installed here.");
  await dialog.getByRole("button", { name: "Done" }).click();
  await expect(dialog).toHaveCount(0);
  expect(docs.puts).toEqual([]);

  docs.own.word = "desktop";
  await page.reload();
  await row(page, "offer-havenkwartier.docx").click();
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await expect(page.getByTestId("status-line")).toHaveText("Word is opening offer-havenkwartier.docx from the drive.");
  expect(docs.opened).toEqual([]);

  // The ⋯ menu always offers both ways.
  const r = page.getByTestId("drive-row").filter({ has: page.locator("a.name", { hasText: /^offer-havenkwartier\.docx$/ }) });
  await r.locator("summary").click();
  await expect(r.getByTestId("menu-edit-browser")).toHaveAttribute("href", "/document/Projects/Havenkwartier/offer-havenkwartier.docx");
  await expect(r.getByTestId("menu-open-desktop")).toHaveText("Open in Word");
});

test("Someone has it open in Word: the browser opens it to read and switches to editing once the lock ends", async ({ page }) => {
  await page.clock.install();
  const docs = await setup(page, (d) => {
    const n = d.drive.nodes.get(offer)!;
    [n.lockedBy, n.lockedSince] = ["femke.hoogland@x.test", ago(30)];
  });
  await page.goto(`/drive${folder}`);
  await row(page, "offer-havenkwartier.docx").click();
  const dialog = page.getByRole("dialog");
  await expect(dialog).toContainText("Femke Hoogland has it open in Word since");
  await expect(dialog.getByRole("radio", { name: /Read in the browser/ })).toBeChecked();
  await expect(dialog.getByRole("radio", { name: /Edit in the browser/ })).toBeDisabled();
  await expect(dialog.getByRole("radio", { name: /Open in Word to read/ })).toBeVisible();
  await dialog.getByRole("link", { name: "Read in the browser" }).click();

  await expect(page.getByTestId("editor-read-only")).toHaveText("Read only: Femke Hoogland has it open in Word. Editing opens by itself once the file is closed there.");
  await expect(page.getByTestId("document-page").getByText("Read only", { exact: true })).toBeVisible();
  await expect(page.getByTestId("presence")).toContainText("Femke Hoogland has it open in Word");

  // Femke closes it: the next look opens the file again, to edit.
  docs.drive.nodes.get(offer)!.lockedBy = undefined;
  await page.clock.fastForward(16_000);
  await expect(page.getByTestId("editor-read-only")).toHaveCount(0);
  await expect(page.frameLocator("[data-testid=editor-frame]").getByTestId("frame-token")).toHaveText("POST tok-2 ttl");
  expect(docs.opened).toEqual([offer, offer]);
});

test("Without the editor in the browser a file opens in Word or downloads; a type the browser can't edit opens in its own app", async ({ page }) => {
  const docs = await setup(page, (d) => {
    d.editor = false;
    d.drive.nodes.get(offer)!.lockedBy = undefined;
    d.drive.file(`${folder}/planning-phase-2.mpp`, 40_000, 60);
  });
  await page.goto(`/drive${folder}`);
  await row(page, "offer-havenkwartier.docx").click();
  let dialog = page.getByRole("dialog");
  await expect(dialog).toContainText("Editing in the browser is not set up here, so files open in your desktop app.");
  await expect(dialog.getByRole("radio", { name: /Open in Word on this computer/ })).toBeChecked();
  await expect(dialog.getByRole("radio", { name: /Download a copy/ })).toBeVisible();
  await expect(dialog.getByRole("radio", { name: /Edit in the browser/ })).toHaveCount(0);
  await expect(dialog).toContainText("Admin › Documents then shows it");
  await page.keyboard.press("Escape");
  await expect(dialog).toHaveCount(0);

  await row(page, "planning-phase-2.mpp").click();
  dialog = page.getByRole("dialog", { name: "Open planning-phase-2.mpp" });
  await expect(dialog).toContainText("A Microsoft Project file. The browser edits Word, Excel and PowerPoint files");
  await expect(dialog.getByTestId("doc-open-go")).toHaveText("Open in Project");
  await expect(dialog.getByTestId("doc-open-go")).toHaveAttribute("href", /^ms-project:ofe\|u\|/);
  await page.keyboard.press("Escape");

  // The editor page itself says so when the instance has no editor.
  await page.goto(`/document${offer}`);
  await expect(page.getByRole("heading", { name: "Editing in the browser is not set up here" })).toBeVisible();
  expect(docs.opened).toEqual([offer]);
});

test("A conflict copy beside the file shows as one line in the editor, and goes after asking", async ({ page }) => {
  const docs = await setup(page, (d) => (d.drive.nodes.get(offer)!.lockedBy = undefined));
  docs.others = [];
  await page.goto(`/document${offer}`);
  const line = page.getByTestId("editor-conflict");
  await expect(line).toContainText("A conflict copy sits beside this file. Ben saved at");
  await expect(line.getByRole("link", { name: "Open the copy beside this one" })).toHaveAttribute("href", /offer-havenkwartier%20\(conflict%20ben%40x\.test%202026-12-22%2010\.31%20UTC\)\.docx$/);
  await expect(page.getByTestId("presence")).toHaveCount(0);
  await line.getByRole("button", { name: "Delete the copy" }).click();
  await page.getByRole("alertdialog").getByRole("button", { name: "Delete" }).click();
  await expect(line).toHaveCount(0);
  expect(docs.drive.requests).toContain("DELETE /Projects/Havenkwartier/offer-havenkwartier (conflict ben@x.test 2026-12-22 10.31 UTC).docx");
});

test("Settings › Opening documents: a choice per kind of file, back to the default, none while the admin decides for everyone", async ({ page }) => {
  const docs = await setup(page, (d) => (d.how.word = "browser"));
  await pages(page);
  await page.goto("/settings/signature");
  await page.getByTestId("opening-settings-link").click();
  await expect(page).toHaveURL(/\/settings\/documents$/);
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("Opening documents");
  await expect(page.getByTestId("opening-default")).toContainText("Femke Hoogland set that default.");
  const word = page.getByRole("combobox", { name: "Word documents" });
  await expect(word).toHaveValue("browser");
  await expect(page.getByTestId("opening-kind").first()).toContainText("Your organisation's default");
  await page.getByRole("combobox", { name: "Excel sheets" }).selectOption("desktop");
  await expect(page.getByTestId("opening-kind").nth(1)).toContainText("You chose this on");
  await page.getByTestId("opening-kind").nth(1).getByRole("button", { name: "Use the default (ask each time)" }).click();
  await expect(page.getByRole("combobox", { name: "Excel sheets" })).toHaveValue("ask");
  expect(docs.puts).toEqual(["excel desktop", "excel "]);

  docs.choose = false;
  await page.reload();
  await expect(word).toBeDisabled();
  await expect(page.getByTestId("opening-default")).toContainText("Your organisation opens these files the same way for everyone.");
});

test("Admin › Documents: the default per kind and whether people may choose", async ({ page }) => {
  const docs = await setup(page);
  await pages(page);
  await page.goto("/admin#adm-docs");
  const s = page.getByTestId("admin-documents");
  await expect(s.getByTestId("admin-documents-editor")).toHaveText("Editing in the browser is running");
  await s.getByTestId("admin-documents-word").selectOption("browser");
  await expect(page.getByTestId("status-line")).toContainText("Word files open in the browser for everyone who did not choose their own.");
  await expect(s).toContainText("3 people chose their own.");
  const sw = s.getByRole("switch", { name: "People may choose for themselves" });
  await expect(sw).toHaveAttribute("aria-checked", "true");
  await sw.click();
  await expect(sw).toHaveAttribute("aria-checked", "false");
  expect(docs.puts).toEqual(["org browser ask ask true", "org browser ask ask false"]);
});

test("A Word attachment is saved to the drive first, in the folder Alma suggests, then opens in the browser", async ({ page }) => {
  const docs = await setup(page);
  const from = [{ name: "Jeroen Smit", email: "jeroen@utrecht.test" }];
  const full = { id: "m9", threadId: "t9", receivedAt: new Date().toISOString(), from, subject: "Re: Harbour quarter, phase 2", preview: "", to: [], cc: [], replyTo: [], text: "Our comments are in the attached copy.",
    attachments: [{ blobId: "b9", name: "offer-havenkwartier-comments.docx", type: "application/vnd.openxmlformats-officedocument.wordprocessingml.document", size: 12 }], streams: ["inbox"] };
  await page.route("**/api/v1/mail/threads/*", (r) => json(r, { items: [full], to: [], cc: [] }));
  await page.route("**/api/v1/mail/messages/**", (r) => (r.request().method() === "GET" ? json(r, full) : r.fulfill({ status: 204 })));
  await page.route("**/api/v1/mail/files/b9?*", (r) => r.fulfill({ status: 200, contentType: "application/octet-stream", body: "the comments" }));
  await page.goto("/message/m9");
  await page.getByTestId("attachment-open").click();

  const dialog = page.getByTestId("open-attachment").getByRole("dialog", { name: "Open offer-havenkwartier-comments.docx" });
  await expect(dialog).toContainText("To edit it, Fluyo first saves a copy to the drive");
  await expect(dialog.getByTestId("open-attachment-folder")).toHaveValue(folder);
  await expect(dialog).toContainText("suggests Projects › Havenkwartier: offer-havenkwartier.docx lives there");
  await expect(dialog.getByRole("radio", { name: /Edit in the browser/ })).toBeChecked();
  await dialog.getByTestId("open-attachment-save").click();

  await expect(page).toHaveURL(/\/document\/Projects\/Havenkwartier\/offer-havenkwartier-comments\.docx$/);
  expect(docs.drive.nodes.get(`${folder}/offer-havenkwartier-comments.docx`)?.size).toBe(12);
  await expect(page.getByTestId("status-line")).toContainText("Saved offer-havenkwartier-comments.docx in Projects › Havenkwartier.");
});

test("On a phone a Word file opens in the browser or downloads, and the phone remembers the browser", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  const docs = await setup(page, (d) => (d.own.word = "desktop"));
  docs.drive.nodes.get(offer)!.lockedBy = undefined;
  await page.goto(`/drive${folder}`);
  await row(page, "offer-havenkwartier.docx").click();
  const sheet = page.getByRole("dialog", { name: "Open offer-havenkwartier.docx" });
  await expect(sheet.getByTestId("doc-open-browser")).toContainText("Here in Fluyo. Best for small changes on a phone.");
  await expect(sheet.getByTestId("doc-open-download")).toContainText("Changes stay on the phone until you upload them.");
  await sheet.getByRole("checkbox", { name: "Always edit Word files in the browser on this phone" }).check();
  await sheet.getByTestId("doc-open-browser").click();
  await expect(page).toHaveURL(/\/document\//);
  await expect(page.frameLocator("[data-testid=editor-frame]").getByTestId("frame-token")).toHaveText("POST tok-1 ttl");
  await page.getByRole("link", { name: "Back to Havenkwartier" }).click();
  await row(page, "offer-havenkwartier.docx").click();
  await expect(page).toHaveURL(/\/document\//);
  expect(docs.puts).toEqual([]);
});
