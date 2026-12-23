// Opening a document (Drive canvas row 8): where a Word, Excel or PowerPoint file opens, in the editor
// in the browser (Collabora Online behind Fluyo's WOPI host) or in the desktop program over WebDAV.
// The person's choice per kind of file lives on the server (get-settings-opening), within the
// default an admin sets (get-admin-documents). On a phone the choice is per device, in this browser.
// Only the drive's chunks, the editor page, Settings › Opening documents and the Admin page import it.

import { call } from "./api";
import { baseName, dav, openInDesktop, type Item } from "./drive";

export type How = "ask" | "browser" | "desktop";
export type OfficeKind = "word" | "excel" | "powerpoint";

/** The kinds in the order the pages show them. */
export const officeKinds: OfficeKind[] = ["word", "excel", "powerpoint"];

/** Each kind of Office file: what people call it, its program, its URL scheme and its extensions. */
export const kindInfo: Record<OfficeKind, { name: string; files: string; app: string; scheme: string; tile: string; exts: string[] }> = {
  word: { name: "Word documents", files: "Word files", app: "Word", scheme: "ms-word", tile: "DOC", exts: ["docx", "doc", "odt", "rtf"] },
  excel: { name: "Excel sheets", files: "Excel files", app: "Excel", scheme: "ms-excel", tile: "XLS", exts: ["xlsx", "xls", "ods"] },
  powerpoint: { name: "PowerPoint presentations", files: "PowerPoint files", app: "PowerPoint", scheme: "ms-powerpoint", tile: "PPT", exts: ["pptx", "ppt", "odp"] },
};

/** Files only their own desktop program opens: the browser does not edit them, the program does over WebDAV. */
const desktopOnly: Record<string, { app: string; scheme: string; what: string }> = {
  mpp: { app: "Project", scheme: "ms-project", what: "A Microsoft Project file" },
  vsd: { app: "Visio", scheme: "ms-visio", what: "A Visio drawing" },
  vsdx: { app: "Visio", scheme: "ms-visio", what: "A Visio drawing" },
  pub: { app: "Publisher", scheme: "ms-publisher", what: "A Publisher file" },
  accdb: { app: "Access", scheme: "ms-access", what: "An Access database" },
  mdb: { app: "Access", scheme: "ms-access", what: "An Access database" },
};

export const howLabel: Record<How, string> = { ask: "Ask each time", browser: "In the browser", desktop: "In the desktop app" };

function extension(name: string): string {
  const i = name.lastIndexOf(".");
  return i > 0 ? name.slice(i + 1).toLowerCase() : "";
}

/** The kind of Office file a name is, or null for any other file. */
export function officeKind(name: string): OfficeKind | null {
  const e = extension(name);
  return officeKinds.find((k) => kindInfo[k].exts.includes(e)) ?? null;
}

/** A file the browser does not edit but a desktop program of Office opens: Project, Visio, Publisher, Access. */
export function desktopApp(name: string): { app: string; scheme: string; what: string } | null {
  return desktopOnly[extension(name)] ?? null;
}

/** The address that has the desktop program open the file from the drive and save back there. */
export function desktopHref(path: string, origin = location.origin): string | null {
  const other = desktopApp(baseName(path));
  return openInDesktop(path, origin) ?? (other ? `${other.scheme}:ofe|u|${origin}${dav(path)}` : null);
}

/** The editor page of the file at path: /document/Projects/Havenkwartier/offer.docx. */
export const editorHref = (path: string) => "/document" + path.split("/").filter(Boolean).map((s) => "/" + encodeURIComponent(s)).join("");

export interface OpenKind {
  how: How;
  default: How;
  own: boolean;
  at?: string;
}

/** Where each kind opens for the person signed in. */
export interface Opening {
  word: OpenKind;
  excel: OpenKind;
  powerpoint: OpenKind;
  choose: boolean;
  /** The instance has the editor in the browser. */
  editor: boolean;
  setBy?: string;
}

/** The organisation's default, on the Admin page. */
export interface OrgOpening {
  word: How;
  excel: How;
  powerpoint: How;
  choose: boolean;
  chosen: number;
  editor: boolean;
  setBy?: string;
}

export const opening = {
  get: () => call<Opening>("/api/v1/settings/opening"),
  set: (kind: OfficeKind, how: How | "") => call<Opening>("/api/v1/settings/opening", { method: "PUT", body: JSON.stringify({ kind, how }) }),
  org: () => call<OrgOpening>("/api/v1/admin/documents"),
  setOrg: (o: Pick<OrgOpening, OfficeKind | "choose">) =>
    call<OrgOpening>("/api/v1/admin/documents", { method: "PUT", body: JSON.stringify({ word: o.word, excel: o.excel, powerpoint: o.powerpoint, choose: o.choose }) }),
};

/** What the editor in the browser gives for one file: the form to post into its frame, and whether it opens to read. */
export interface Editing {
  fileId: string;
  url: string;
  accessToken: string;
  accessTokenTtl: number;
  expires: string;
  readOnly: boolean;
  lockedBy?: string;
}

export const openInEditor = (path: string, signal?: AbortSignal) => call<Editing>("/api/v1/drive/open", { method: "POST", body: JSON.stringify({ path }), signal });

/** What opening the file asks: the choice, the file open in Word elsewhere, no editor here, or a type the browser cannot edit. */
export type Stage = "choice" | "locked" | "noeditor" | "cantedit";

/** What a click on a file does: go to the editor, have the desktop program open it, or ask in the dialog. */
export type Decision = { act: "browser" } | { act: "desktop" } | { act: "ask"; stage: Stage } | { act: "preview" };

/** Whether a lock on the file is someone else's desktop program (Word), which makes the browser read only. */
export const lockedInWord = (it: Pick<Item, "lockedBy" | "inBrowser">, me: string) => !!it.lockedBy && !it.inBrowser && it.lockedBy.toLowerCase() !== me.toLowerCase();

/**
 * What a click on a file does, for the person's choice for its kind. A file someone has open in Word
 * always asks (it opens to read); without the editor in the browser a file goes to the desktop program
 * or asks between that and a download. On a phone there is no desktop program: the sheet offers the
 * browser or a download, unless this phone remembers the browser.
 */
export function decide(it: Pick<Item, "name" | "dir" | "lockedBy" | "inBrowser">, o: Opening | null, me: string, phone: boolean, device: Partial<Record<OfficeKind, "browser">> = {}): Decision {
  if (it.dir) return { act: "preview" };
  const k = officeKind(it.name);
  if (!k) return desktopApp(it.name) && !phone ? { act: "ask", stage: "cantedit" } : { act: "preview" };
  const editor = !!o?.editor;
  if (phone) return editor && device[k] === "browser" && !lockedInWord(it, me) ? { act: "browser" } : { act: "ask", stage: editor ? "choice" : "noeditor" };
  if (lockedInWord(it, me)) return { act: "ask", stage: editor ? "locked" : "noeditor" };
  const how = o?.[k].how ?? "ask";
  if (!editor) return how === "desktop" ? { act: "desktop" } : { act: "ask", stage: "noeditor" };
  if (how === "browser") return { act: "browser" };
  if (how === "desktop") return { act: "desktop" };
  return { act: "ask", stage: "choice" };
}

/** Where the phone keeps its choice: per kind, in this browser only. */
const deviceKey = "fluyo.opening.phone";

export function deviceChoice(): Partial<Record<OfficeKind, "browser">> {
  try {
    return JSON.parse(localStorage.getItem(deviceKey) ?? "{}");
  } catch {
    return {};
  }
}

export function rememberOnDevice(kind: OfficeKind) {
  localStorage.setItem(deviceKey, JSON.stringify({ ...deviceChoice(), [kind]: "browser" }));
}

/** Whether the app is in its phone layout: the tab bar, shown only there, is on screen. */
export function isPhone(): boolean {
  const bar = document.querySelector<HTMLElement>("nav.tabbar");
  return !!bar && getComputedStyle(bar).display !== "none";
}

/** Posts the access token into the editor's frame, as WOPI asks: a form with access_token and access_token_ttl. */
export function postToFrame(e: Editing, frame: string) {
  const f = document.createElement("form");
  f.method = "post";
  f.action = e.url;
  f.target = frame;
  f.style.display = "none";
  for (const [name, value] of [["access_token", e.accessToken], ["access_token_ttl", String(e.accessTokenTtl)]]) {
    const i = document.createElement("input");
    i.type = "hidden";
    i.name = name;
    i.value = value;
    f.append(i);
  }
  document.body.append(f);
  f.submit();
  f.remove();
}

/** The message the editor in the frame sent (Collabora's PostMessage API): its id and values, or null for any other message. */
export function editorMessage(data: unknown): { id: string; values: Record<string, unknown> } | null {
  let m = data;
  if (typeof m === "string") {
    try {
      m = JSON.parse(m);
    } catch {
      return null;
    }
  }
  if (!m || typeof m !== "object" || typeof (m as { MessageId?: unknown }).MessageId !== "string") return null;
  const x = m as { MessageId: string; Values?: Record<string, unknown> };
  return { id: x.MessageId, values: x.Values ?? {} };
}

/** One person in the document, from the editor's View_Added and Get_Views_Resp. */
export interface Viewer {
  id: string;
  name: string;
  self: boolean;
}

/** The people in the document from the editor's list of views. */
export function viewers(list: unknown): Viewer[] {
  if (!Array.isArray(list)) return [];
  return list
    .filter((v): v is Record<string, unknown> => !!v && typeof v === "object")
    .map((v) => ({ id: String(v.ViewId ?? ""), name: String(v.UserName ?? ""), self: !!v.IsCurrentView }));
}

/** Who else is in the document, as a line: "Daan Mulder is editing with you", "Femke Hoogland and Daan Mulder are in it". */
export function presence(names: string[]): string {
  if (!names.length) return "Only you are in it";
  if (names.length === 1) return `${names[0]} is editing with you`;
  if (names.length === 2) return `${names[0]} and ${names[1]} are in it`;
  return `${names[0]}, ${names[1]} and ${names.length - 2} more are in it`;
}
