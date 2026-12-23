// The drive in the browser (Drive canvas rows 1, 2, 5 and 7): its listing and upload operations from the
// API, its writes over WebDAV with the session cookie, and the words and shapes the page shows.
// Only the drive's page chunk and the Admin page's drive section import it.

import { ApiError, call } from "./api";
import { fileSize } from "./files";

/** One entry of a folder, as list-drive gives it. */
export interface Item {
  name: string;
  dir: boolean;
  size: number;
  modified: string;
  /** For a folder: what it holds directly. */
  items?: number;
  /** The account whose program has the file open, such as Word. */
  lockedBy?: string;
  lockedSince?: string;
  /** The lock is the editor in the browser's: lockedBy is editing it there, and others can join. */
  inBrowser?: boolean;
}

export interface GroupLink {
  group: string;
  access: "read" | "write";
}

/** What the person may do in a folder, and the groups that open its top-level folder. */
export interface Access {
  write: boolean;
  own: boolean;
  groups: GroupLink[];
}

export interface Listing {
  items: Item[];
  access: Access;
}

/** Where a finished upload landed: a conflict copy beside the file when someone had it open. */
export interface Put {
  path: string;
  conflictOf?: string;
}

/** A top-level folder on the Admin page. */
export interface TopFolder {
  name: string;
  groups: GroupLink[];
  links: boolean;
}

export interface FileLock {
  path: string;
  depth: "0" | "infinity";
  user: string;
  owner: string;
  expires: string;
  since?: string;
}

/** One kept content of a file, as list-drive-versions gives it. */
export interface FileVersion {
  id: string;
  size: number;
  time: string;
  /** The account that saved it; absent when the drive does not know. */
  by?: string;
}

/** How long the drive keeps versions: the admin's rule. */
export interface Retention {
  days: number;
  max: number;
}

export interface Handed {
  folder: string;
  owner: string;
  items: number;
}

const base = "/api/v1/drive";
const admin = "/api/v1/admin/drive";

/** The folder that holds each person's own folder. */
export const People = "People";

/** The path joined from a folder and a name: join("/Projects", "a.pdf") is /Projects/a.pdf. */
export const join = (dir: string, name: string) => (dir === "/" ? "" : dir) + "/" + name;

/** The segments of a path: /Projects/Havenkwartier is Projects and Havenkwartier. */
export const segments = (path: string) => path.split("/").filter(Boolean);

/** The folder a path is in. */
export const parent = (path: string) => "/" + segments(path).slice(0, -1).join("/");

/** The last segment of a path, or "" for the root. */
export const baseName = (path: string) => segments(path).at(-1) ?? "";

/** The page of the drive for a path: /drive/Projects/Havenkwartier. */
export const href = (path: string) => "/drive" + segments(path).map((s) => "/" + encodeURIComponent(s)).join("");

/** The WebDAV address of a path, which the browser reads and writes with its session cookie. */
export const dav = (path: string) => "/dav/drive" + segments(path).map((s) => "/" + encodeURIComponent(s)).join("");

/** The top-level folder that decides access to a path: /Projects, or /People/<person>; "" for the root and People. */
export function rootOf(path: string): string {
  const s = segments(path);
  if (!s.length) return "";
  if (s[0] !== People) return "/" + s[0];
  return s.length > 1 ? `/${People}/${s[1]}` : "";
}

/** Folders first, then files, each by name as a person reads it (2 before 10, case ignored). */
export function sorted(items: Item[]): Item[] {
  return [...items].sort((a, b) => Number(b.dir) - Number(a.dir) || a.name.localeCompare(b.name, undefined, { numeric: true, sensitivity: "base" }));
}

/** 1.2 GB, 2.4 MB, 96 KB. */
export function size(n: number): string {
  return n >= 1e9 ? `${(n / 1e9).toFixed(1)} GB` : fileSize(n);
}

/** How long versions stay, in words: "a year", "3 years", "90 days". */
export function keepFor(days: number): string {
  if (days % 365 === 0) return days === 365 ? "a year" : `${days / 365} years`;
  return days === 1 ? "a day" : `${days} days`;
}

/** What the rule keeps, as a sentence: "They stay for a year, at most 100 for each file." */
export const keepText = (r: Retention) => `They stay for ${keepFor(r.days)}, at most ${r.max.toLocaleString("en-GB")} for each file.`;

const clock = (d: Date) => d.toLocaleTimeString("en-GB", { hour: "2-digit", minute: "2-digit" });
const sameDay = (a: Date, b: Date) => a.toDateString() === b.toDateString();

/** When a version was saved: "Today, 10:12", "Fri 12 Dec, 14:05", "Mon 8 Dec 2025, 15:12". */
export function savedAt(iso: string, now = new Date()): string {
  const d = new Date(iso);
  if (sameDay(d, now)) return `Today, ${clock(d)}`;
  const year = d.getFullYear() === now.getFullYear() ? "" : ` ${d.getFullYear()}`;
  return `${d.toLocaleDateString("en-GB", { weekday: "short" })} ${d.getDate()} ${d.toLocaleDateString("en-GB", { month: "short" })}${year}, ${clock(d)}`;
}

/** A version's time in a sentence: "12 Dec, 14:05", "today, 10:12". */
export function savedShort(iso: string, now = new Date()): string {
  const d = new Date(iso);
  if (sameDay(d, now)) return `today, ${clock(d)}`;
  const year = d.getFullYear() === now.getFullYear() ? "" : ` ${d.getFullYear()}`;
  return `${d.getDate()} ${d.toLocaleDateString("en-GB", { month: "short" })}${year}, ${clock(d)}`;
}

/** Where the browser downloads one version of the file at path. */
export const versionHref = (path: string, id: string) => `${base}/versions/${encodeURIComponent(id)}?${new URLSearchParams({ path })}`;

/** "12 items", "1 item", "Empty". */
export const itemCount = (n: number) => (n === 0 ? "Empty" : n === 1 ? "1 item" : `${n.toLocaleString("en-GB")} items`);

export type Kind = "folder" | "pdf" | "image" | "sheet" | "doc" | "slides" | "text" | "other";

const kinds: Record<string, Kind> = {
  pdf: "pdf", png: "image", jpg: "image", jpeg: "image", gif: "image", webp: "image", svg: "image", avif: "image",
  xls: "sheet", xlsx: "sheet", ods: "sheet", csv: "sheet", doc: "doc", docx: "doc", odt: "doc", rtf: "doc",
  ppt: "slides", pptx: "slides", odp: "slides", txt: "text", md: "text", json: "text", log: "text", xml: "text",
};

/** What a file is, by its extension. */
export function kindOf(it: Pick<Item, "name" | "dir">): Kind {
  if (it.dir) return "folder";
  return kinds[extension(it.name)] ?? "other";
}

/** The three letters on a file's tile. */
export const tiles: Record<Kind, string> = { folder: "", pdf: "PDF", image: "IMG", sheet: "XLS", doc: "DOC", slides: "PPT", text: "TXT", other: "FILE" };

function extension(name: string): string {
  const i = name.lastIndexOf(".");
  return i > 0 ? name.slice(i + 1).toLowerCase() : "";
}

/** How the browser previews a file: a picture, text, a PDF, an Office card, or nothing. */
export function previewOf(name: string): "image" | "text" | "pdf" | "office" | "none" {
  const e = extension(name);
  if (["png", "jpg", "jpeg", "gif", "webp", "avif"].includes(e)) return "image";
  if (["txt", "md", "csv", "json", "log", "xml"].includes(e)) return "text";
  if (e === "pdf") return "pdf";
  if (office(name)) return "office";
  return "none";
}

/** The desktop program that opens a file over WebDAV, with its URL scheme and what it calls the file. */
export function office(name: string): { app: string; scheme: string; what: string } | null {
  const e = extension(name);
  if (["doc", "docx", "odt", "rtf"].includes(e)) return { app: "Word", scheme: "ms-word", what: "A Word document" };
  if (["xls", "xlsx", "ods"].includes(e)) return { app: "Excel", scheme: "ms-excel", what: "An Excel workbook" };
  if (["ppt", "pptx", "odp"].includes(e)) return { app: "PowerPoint", scheme: "ms-powerpoint", what: "A PowerPoint deck" };
  return null;
}

/**
 * Where "Open in Word" (or Excel, PowerPoint) goes: the program opens the file from the drive over WebDAV
 * and saves back there. Whether a click opens the file here or in the editor in the browser is
 * lib/opening.ts's decide.
 */
export function openInDesktop(path: string, origin = location.origin): string | null {
  const o = office(baseName(path));
  return o ? `${o.scheme}:ofe|u|${origin}${dav(path)}` : null;
}

/** A conflict copy's name, as the drive makes it: `offer (conflict ben@x.test 2026-12-22 10.31 UTC).docx`. */
const conflictName = /^(.*) \(conflict (\S+) (\d{4}-\d{2}-\d{2}) (\d{2})\.(\d{2}) UTC(?: \d+)?\)(\.[^.]*)?$/;

/** The original's name, who saved the copy and when, for a conflict copy; null for any other name. */
export function conflictOf(name: string): { original: string; by: string; at: Date } | null {
  const m = name.match(conflictName);
  if (!m) return null;
  return { original: m[1] + (m[6] ?? ""), by: m[2], at: new Date(`${m[3]}T${m[4]}:${m[5]}:00Z`) };
}

/** A person's name from their account: femke.hoogland@x.nl is Femke Hoogland. */
export function personName(account: string): string {
  const words = account.split("@")[0].split(/[._-]/).filter(Boolean);
  return words.length ? words.map((w) => w[0].toUpperCase() + w.slice(1)).join(" ") : account;
}

/** The group a link names, as people say it: projects@bakker.nl is projects. */
export const groupName = (g: string) => g.split("@")[0];

/** Who opens a folder, in a few words. */
export function openTo(a: Access): string {
  if (a.own) return "Only you";
  if (!a.groups.length) return "";
  return `Open to ${a.groups.map((g) => groupName(g.group)).join(", ")}`;
}

/** What a move does to who opens the items and who may change them: null when nothing changes. */
export function moveNotice(from: Access, to: Access, toName: string): string | null {
  const names = (a: Access) => a.groups.map((g) => groupName(g.group)).sort();
  const links = (a: Access) => a.groups.map((g) => `${groupName(g.group)}:${g.access}`).sort().join();
  if (from.own && to.own) return null;
  if (to.own) return `In ${toName} only you open them. ${from.groups.length ? `${names(from).join(", ")} no longer see them.` : ""}`.trim();
  const was = names(from), now = names(to);
  if (!from.own && links(from) === links(to)) return null;
  const readers = to.groups.filter((g) => g.access === "read").map((g) => groupName(g.group)).sort();
  const reads = readers.length ? ` ${readers.join(", ")} may only read them there.` : "";
  if (!from.own && was.join() === now.join()) {
    const writers = to.groups.filter((g) => g.access === "write").map((g) => groupName(g.group)).sort();
    return `In ${toName} ${writers.length ? `${writers.join(", ")} may change them` : "nobody may change them"}.${reads}`;
  }
  const whom = now.length ? `the ${now.join(", ")} group${now.length > 1 ? "s" : ""}` : "nobody but the admins";
  return (from.own ? `In ${toName} they are open to ${whom}.` : `In ${toName} they are open to ${whom} instead of ${was.join(", ") || "you alone"}.`) + reads;
}

// The API.

export const drive = {
  list: (path: string, signal?: AbortSignal) => call<Listing>(`${base}/list?${new URLSearchParams({ path })}`, { signal }),
  search: (q: string, limit = 10) => call<{ items: string[] }>(`${base}/search?${new URLSearchParams({ q, limit: String(limit) })}`).then((r) => r.items),
  folders: () => call<{ items: TopFolder[] }>(`${admin}/folders`).then((r) => r.items),
  putFolder: (name: string, groups: GroupLink[], links: boolean) =>
    call<TopFolder>(`${admin}/folders/${encodeURIComponent(name)}`, { method: "PUT", body: JSON.stringify({ groups, links }) }),
  locks: () => call<{ items: FileLock[] }>(`${admin}/locks`).then((r) => r.items),
  breakLock: (path: string) => call<{ broken: number }>(`${admin}/locks?${new URLSearchParams({ path })}`, { method: "DELETE" }),
  leavers: () => call<{ items: Handed[] }>(`${admin}/people`).then((r) => r.items),
  handOver: (name: string) => call<{ folder: string }>(`${admin}/people/${encodeURIComponent(name)}/hand-over`, { method: "POST" }),
  versions: (path: string, signal?: AbortSignal) => call<{ items: FileVersion[]; keep: Retention }>(`${base}/versions?${new URLSearchParams({ path })}`, { signal }),
  restore: (path: string, id: string) => call<FileVersion>(`${base}/versions/${encodeURIComponent(id)}/restore?${new URLSearchParams({ path })}`, { method: "POST" }),
  retention: () => call<Retention>(`${admin}/retention`),
  setRetention: (r: Retention) => call<Retention>(`${admin}/retention`, { method: "PUT", body: JSON.stringify(r) }),
};

/** What a WebDAV write that failed says to the person. */
function davError(status: number, what: string): string {
  switch (status) {
    case 401:
      return "You are signed out. Sign in again and try once more.";
    case 403:
      return `You can't change things in ${what}.`;
    case 404:
    case 409:
      return `${what} is not there any more. Someone may have moved or deleted it.`;
    case 405:
    case 412:
      return "Something by that name is already there. Pick another name.";
    case 423:
      return `${what} is open in a program on someone's computer. Try again once it is closed.`;
    case 507:
      return "The drive is full. Ask your admin for room.";
  }
  return "Fluyo could not reach the drive. Try again in a moment.";
}

/** One WebDAV write with the session cookie and Fluyo-Client: web, the CSRF guard. */
async function davWrite(method: string, path: string, what: string, headers: Record<string, string> = {}, body?: BodyInit): Promise<void> {
  let res: Response;
  try {
    res = await fetch(dav(path), { method, body, credentials: "same-origin", headers: { "Fluyo-Client": "web", ...headers } });
  } catch {
    throw new ApiError(0, davError(0, what), "");
  }
  if (!res.ok) throw new ApiError(res.status, davError(res.status, what), res.headers.get("Fluyo-Request-Id") ?? "");
}

/** Makes the folder at path. */
export const mkdir = (path: string) => davWrite("MKCOL", path, baseName(parent(path)) || "this folder");

/** Moves or renames from to to; nothing already at to is overwritten. */
export const move = (from: string, to: string) => davWrite("MOVE", from, baseName(from), { Destination: dav(to), Overwrite: "F" });

/** Deletes the file or folder at path, with everything in it. */
export const remove = (path: string) => davWrite("DELETE", path, baseName(path));

/** The size of one part of an upload; the server takes at most 8 MiB. */
export const partSize = 8 * 1024 * 1024;

/** How an upload is doing, for its row in the upload tray. */
export interface Progress {
  sent: number;
  /** The connection dropped and the upload waits to carry on. */
  waiting: boolean;
}

const wait = (ms: number, signal?: AbortSignal) =>
  new Promise<void>((done, fail) => {
    const t = setTimeout(done, ms);
    signal?.addEventListener("abort", () => {
      clearTimeout(t);
      fail(new DOMException("aborted", "AbortError"));
    });
  });

/**
 * Uploads file to path in parts. A part that fails on the connection is tried again after a pause,
 * from where the server says the upload stands, so a dropped connection carries on where it stopped.
 * The file's last-modified time is the upload's id: another file by the same name and size starts
 * afresh. When every byte is in but the file did not go in place, the last part goes again; when the
 * answer to the last part got lost, the server says where the file landed. An empty file has no parts
 * and goes with one WebDAV PUT.
 */
export async function upload(file: Blob, path: string, onprogress: (p: Progress) => void, signal?: AbortSignal, pause = 2000): Promise<Put> {
  if (file.size === 0) {
    await davWrite("PUT", path, baseName(path), {}, file);
    onprogress({ sent: 0, waiting: false });
    return { path };
  }
  const where = new URLSearchParams({ path, size: String(file.size) });
  if (file instanceof File) where.set("id", String(file.lastModified));
  type State = { received: number; done?: Put };
  const at = (s: State) => (s.received >= file.size ? Math.max(0, file.size - partSize) : s.received);
  const first = await call<State>(`${base}/upload?${where}`, { signal });
  // A done upload of this very file is an earlier one: this one starts afresh. Until a part of it lands,
  // which removes that note on the server, a done answer still names the earlier upload.
  let startedAfresh = !!first.done;
  let sent = startedAfresh ? 0 : at(first);
  let tries = 0;
  for (;;) {
    onprogress({ sent, waiting: false });
    const part = file.slice(sent, Math.min(sent + partSize, file.size));
    try {
      const r = await call<{ received: number; done?: Put }>(`${base}/upload?${where}&offset=${sent}`, {
        method: "PUT", body: part, headers: { "Content-Type": "application/octet-stream" }, signal,
      });
      tries = 0;
      startedAfresh = false;
      sent = r.received;
      if (r.done) {
        onprogress({ sent: file.size, waiting: false });
        return r.done;
      }
    } catch (err) {
      const e = err as ApiError;
      // The connection dropped, or the server and this page disagree on where the upload stands: ask and carry on.
      if (signal?.aborted || !(e instanceof ApiError) || !(e.status === 0 || e.status === 409 || e.status >= 500) || ++tries > 8) throw err;
      onprogress({ sent, waiting: true });
      await wait(pause * Math.min(tries, 4), signal);
      const now = await call<State>(`${base}/upload?${where}`, { signal }).catch((): State => ({ received: sent }));
      if (now.done && !startedAfresh) {
        onprogress({ sent: file.size, waiting: false });
        return now.done;
      }
      sent = startedAfresh ? 0 : at(now);
    }
  }
}

// Folders: what a delete takes along, and the tree a dropped or picked folder makes.

/** What is inside a folder, all the way down, and a lock found on the way. */
export interface Tally {
  items: number;
  locked?: { path: string; by: string };
}

/** Counts the files and folders inside the folder at path, reading a few folders at a time. */
export async function tally(path: string, signal?: AbortSignal): Promise<Tally> {
  const out: Tally = { items: 0 };
  const queue = [path];
  while (queue.length) {
    const batch = queue.splice(0, 4);
    const lists = await Promise.all(batch.map((dir) => drive.list(dir, signal)));
    lists.forEach(({ items }, i) => {
      out.items += items.length;
      for (const it of items) {
        if (it.dir) queue.push(join(batch[i], it.name));
        else if (it.lockedBy && !out.locked) out.locked = { path: join(batch[i], it.name), by: it.lockedBy };
      }
    });
  }
  return out;
}

/** A file or a folder of a dropped or picked folder, by its path from the folder's parent: Plans/2027/a.pdf. */
export interface Entry {
  rel: string;
  file?: File;
}

/** One folder to upload: its folders, parents first, and its files, each by its path from the folder's parent. */
export interface Tree {
  name: string;
  dirs: string[];
  files: { rel: string; file: File }[];
  size: number;
}

/** The folders to upload from the entries of a drop or of a folder picker, one per top folder, in the order given. */
export function trees(entries: Entry[]): Tree[] {
  const out = new Map<string, Tree>();
  for (const e of entries) {
    const s = segments(e.rel);
    if (!s.length || s.some((x) => x === "." || x === "..")) continue;
    let t = out.get(s[0]);
    if (!t) out.set(s[0], (t = { name: s[0], dirs: [], files: [], size: 0 }));
    const upto = e.file ? s.length - 1 : s.length;
    for (let i = 1; i <= upto; i++) {
      const d = s.slice(0, i).join("/");
      if (!t.dirs.includes(d)) t.dirs.push(d);
    }
    if (e.file) {
      t.files.push({ rel: s.join("/"), file: e.file });
      t.size += e.file.size;
    }
  }
  for (const t of out.values()) t.dirs.sort((a, b) => segments(a).length - segments(b).length);
  return [...out.values()];
}

/** The entries of folders dropped on the page, read from the browser's directory entries. */
export async function readEntries(roots: FileSystemEntry[]): Promise<Entry[]> {
  const out: Entry[] = [];
  const walk = async (e: FileSystemEntry): Promise<void> => {
    const rel = e.fullPath.replace(/^\/+/, "");
    if (e.isFile) {
      out.push({ rel, file: await new Promise<File>((done, fail) => (e as FileSystemFileEntry).file(done, fail)) });
      return;
    }
    out.push({ rel });
    const reader = (e as FileSystemDirectoryEntry).createReader();
    // A reader hands out a folder's entries in batches until it hands out none.
    for (;;) {
      const batch = await new Promise<FileSystemEntry[]>((done, fail) => reader.readEntries(done, fail));
      if (!batch.length) break;
      for (const c of batch) await walk(c);
    }
  };
  for (const r of roots) await walk(r);
  return out;
}

/**
 * Makes the folder at path; one that is already there is used as it is, as an upload onto a file adds
 * a version. A file by that name is in the way: that fails.
 */
export async function ensureDir(path: string): Promise<void> {
  try {
    await mkdir(path);
  } catch (e) {
    if (!(e instanceof ApiError && e.status === 405)) throw e;
    const name = baseName(path);
    const there = (await drive.list(parent(path))).items.find((i) => i.name === name);
    if (!there?.dir) throw new ApiError(405, `A file named ${name} is already in ${baseName(parent(path)) || "this folder"}, so the folder can't be made there.`, e.requestId);
  }
}
