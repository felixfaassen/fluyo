import { api, ApiError, type Action, type Address, type Before, type Decision, type DraftSummary, type Folder, type Pile, type Stream, type Summary } from "./api";
import { doneText, outcome, pileText } from "./manage";
import { moment } from "./remind";
import { decisionText, isFrom } from "./triage";

/** The page the app shows, from the address bar: /, /stream/<stream>, /folder/<id>, /message/<id>, /sender/<addr> or /login. */
export const route = $state({ path: location.pathname, search: location.search });

export function go(path: string) {
  // The mark says the entry before this one is a page of the app, so Back stays in Fluyo.
  history.pushState({ app: true }, "", path);
  route.path = location.pathname;
  route.search = location.search;
  selection.ids = [];
  window.scrollTo(0, 0);
}

/** Follows an app link in place; a modified click (new tab or window) is left to the browser. */
export function nav(e: MouseEvent, href: string) {
  if (e.metaKey || e.ctrlKey || e.shiftKey) return;
  e.preventDefault();
  go(href);
}

/** Changes the address in place, as typing in search does, without a history entry or a scroll. */
export function replace(path: string) {
  history.replaceState(history.state, "", path);
  route.path = location.pathname;
  route.search = location.search;
}

/** Where the search page's back link goes: the last page before search. */
export const searchBack = $state({ href: "/", label: "Inbox" });

window.addEventListener("popstate", () => {
  route.path = location.pathname;
  route.search = location.search;
  selection.ids = [];
});

/** The conversations ticked in the open list, by the id of the message the list shows. */
export const selection = $state<{ ids: string[] }>({ ids: [] });

/** The selection bar's More menu shows Move to in place of its actions: v opens it that way. */
export const barMenu = $state({ move: false });

/** The one selected row the keys act on: its data-row id and place in the list at path. */
export const cursor = $state({ path: "", id: "", index: 0 });

/** What the live region tells a screen reader about the selection; the status line speaks for itself. */
export const live = $state({ text: "" });
/** Bumped when the stories of Updates changed elsewhere, such as an undone hide on an opened story. */
export const stories = $state({ version: 0 });

/** Whether the key sheet is open. */
export const keySheet = $state({ open: false });

/** What the open conversation, or an opened story of Updates, does on a key, set by that page while it shows. */
export const here: { thread: Record<string, () => void> | null; reading: Record<string, () => void> | null; reply: boolean } = { thread: null, reading: null, reply: false };

/** The keys of the open Calendar or Contacts page, set by that page while it shows; they come before the list keys. */
export const pageKeys: { keys: Record<string, () => void> | null } = { keys: null };

/** Who and what a Write from a contact or an event starts New message with; New message takes it once. */
export const startWith: { to: Address[]; subject: string } = { to: [], subject: "" };

export const streams: { key: Stream; name: string }[] = [
  { key: "inbox", name: "Inbox" },
  { key: "updates", name: "Updates" },
  { key: "receipts", name: "Receipts" },
  { key: "newsenders", name: "New senders" },
  { key: "toreply", name: "To reply" },
  { key: "keep", name: "Keep" },
  { key: "remind", name: "Remind me" },
];

/** The streams and the two folders Fluyo lists like one: the Archive and the trash. */
const places: { key: Stream; name: string }[] = [...streams, { key: "archive", name: "Archive" }, { key: "trash", name: "Trash" }];

export const nameOf = (s: Stream) => places.find((x) => x.key === s)?.name ?? s;

interface List {
  items: Summary[];
  loading: boolean;
  /** At least one load finished, so an empty list means empty. */
  loaded: boolean;
  error: ApiError | null;
}

export const session = $state({ user: "", admin: false, checked: false });

export const lists = $state(
  Object.fromEntries(places.map((s) => [s.key, { items: [], loading: false, loaded: false, error: null }])) as unknown as Record<Stream, List>,
);

/** Shows message id as read in every loaded list, once the API has marked it seen. */
export function markSeen(id: string) {
  for (const l of allLists()) for (const m of l.items) if (m.id === id) [m.unread, m.back] = [false, false];
}

/** A folder made in a mail client, open at /folder/<id>. */
export const folderList = $state<List & { id: string }>({ id: "", items: [], loading: false, loaded: false, error: null });

const allLists = (): List[] => [...places.map((p) => lists[p.key]), folderList];

/** Every folder, for the sidebar and Move to. */
export const folders = $state<{ items: Folder[] }>({ items: [] });

export async function loadFolders() {
  try {
    folders.items = await api.folders();
  } catch (err) {
    handle(err); // the sidebar goes without folders until the next load
  }
}

export async function loadFolder(id: string) {
  if (folderList.id !== id) Object.assign(folderList, { id, items: [], loaded: false });
  folderList.loading = true;
  folderList.error = null;
  try {
    const items = await api.folder(id);
    if (folderList.id === id) folderList.items = items;
  } catch (err) {
    folderList.error = handle(err);
  } finally {
    folderList.loading = false;
    folderList.loaded = true;
  }
}

/** The Drafts mailbox: the sidebar counts it, the Drafts page lists it. */
export const drafts = $state<{ items: DraftSummary[]; loading: boolean; loaded: boolean; error: ApiError | null }>({ items: [], loading: false, loaded: false, error: null });

export async function loadDrafts() {
  drafts.loading = true;
  drafts.error = null;
  try {
    drafts.items = await api.drafts();
  } catch (err) {
    drafts.error = handle(err);
  } finally {
    drafts.loading = false;
    drafts.loaded = true;
  }
}

/** The invitations not answered yet: the count beside Calendar in the sidebar, like unread mail. */
export const invites = $state({ count: 0 });

export async function loadInvites() {
  try {
    invites.count = await api.invitations();
  } catch {
    // The sidebar keeps the count it had until the next load or refresh. No handle(): a token without the
    // calendar scopes answers 401 here, and a mail page should not sign out for a count; an ended
    // session shows on the lists' own loads.
  }
}

/** An invitation was answered: the count drops at once when it had no answer before and the event
 *  has not ended, as the server counts it. */
export function answered(before: string | undefined, end: string) {
  // eslint-disable-next-line svelte/prefer-svelte-reactivity -- the time of the answer, read once
  if (before === "needs-action" && new Date(end) > new Date()) invites.count = Math.max(0, invites.count - 1);
}

/** Loads every list that was loaded before, one by one: after an action or its undo, each may have changed. */
export async function refresh() {
  for (const p of places) if (lists[p.key].loaded && session.user) await load(p.key);
  if (folderList.loaded && folderList.id) await loadFolder(folderList.id);
  if (session.user) await loadInvites(); // also after a first load that failed
}

const failure = (e: ApiError, what: string) => `Fluyo could not ${what}. Try again in a moment.${e.requestId ? ` Request id ${e.requestId}.` : ""}`;

/** Puts messages back as an action's undo list says they were. */
export async function undo(before: Before[]) {
  try {
    await api.undo(before);
    announce("Back as it was.");
  } catch (err) {
    announce(failure(handle(err), "undo that"));
  }
  await refresh();
}

/** Runs action on the conversations of items, takes them out of the lists at once and offers Undo. */
export async function act(action: Action, items: Summary[], folder?: Folder): Promise<boolean> {
  try {
    const res = await api.manage(action, items.map((m) => m.id), folder?.id);
    const { done, failed } = outcome(res);
    const threads = items.filter((m) => done.includes(m.id)).map((m) => m.threadId);
    for (const l of allLists()) {
      if (action === "unread") {
        for (const m of l.items) if (threads.includes(m.threadId)) m.unread = true;
      } else l.items = l.items.filter((m) => !threads.includes(m.threadId));
    }
    selection.ids = [];
    announce(doneText(action, done.length, folder?.name) + failed, res.undo.length ? () => undo(res.undo) : null);
    void refresh();
    return done.length > 0;
  } catch (err) {
    announce(failure(handle(err), "change that"));
    return false;
  }
}

export type PileKey = "toreply" | "keep" | "remind";
const pileApi: Record<PileKey, Pile> = { toreply: "to-reply", keep: "keep", remind: "remind" };

/** Puts the conversations of items on pile s (Remind me until at) or takes them off, with Undo in the status bar. */
export async function pile(s: PileKey, items: Summary[], on: boolean, at?: Date): Promise<boolean> {
  try {
    const res = await api.piles(pileApi[s], items.map((m) => m.id), on, at);
    const { done, failed } = outcome(res);
    if (!on) {
      const threads = items.filter((m) => done.includes(m.id)).map((m) => m.threadId);
      lists[s].items = lists[s].items.filter((m) => !threads.includes(m.threadId));
    }
    selection.ids = [];
    // eslint-disable-next-line svelte/prefer-svelte-reactivity -- the time of the status line, read once
    announce(pileText(nameOf(s), on, done.length, at ? moment(at, new Date()) : "") + failed, res.undo.length ? () => undo(res.undo) : null);
    void refresh();
    return done.length > 0;
  } catch (err) {
    if (s === "remind") remindFailed(err, on ? "set the reminder" : "bring that back");
    else announce(failure(handle(err), `change ${nameOf(s)}`));
    return false;
  }
}

/** t and p: puts items on To reply or Keep, or takes them off when every one is on it already. */
export function togglePile(s: "toreply" | "keep", items: Summary[]) {
  const on = !items.every((m) => lists[s].items.some((x) => x.threadId === m.threadId));
  return pile(s, items, on);
}

// A 401 means the session ended: back to the login screen.
export function handle(err: unknown): ApiError {
  const e = err instanceof ApiError ? err : new ApiError(0, String(err), "");
  if (e.status === 401) {
    session.user = "";
    go("/login");
  }
  return e;
}

export async function load(stream: Stream) {
  const l = lists[stream];
  l.loading = true;
  l.error = null;
  try {
    l.items = await api.list(stream);
  } catch (err) {
    l.error = handle(err);
  } finally {
    l.loading = false;
    l.loaded = true;
  }
}

/** Loads the open stream first, then the others one by one: Stalwart refuses an account's calls beyond a few at once. */
export async function loadAll(first: Stream) {
  await load(first);
  for (const s of streams) {
    if (s.key !== first && session.user) await load(s.key);
  }
  if (session.user) await loadFolders();
  if (session.user) await loadDrafts();
  if (session.user) await loadInvites();
}

/** The status bar at the foot of the page: a short confirmation, with a button (Undo, or label) when undo is given. */
export const toast = $state<{ text: string; undo: (() => void) | null; label: string }>({ text: "", undo: null, label: "Undo" });
let toastTimer: ReturnType<typeof setTimeout> | undefined;

/** What z undoes: the last action that offered Undo, until it runs or another replaces it. */
export const last: { undo: (() => void) | null } = { undo: null };

export function announce(text: string, undo: (() => void) | null = null, label = "Undo") {
  if (undo && label === "Undo") last.undo = undo;
  toast.text = text;
  toast.undo = undo;
  toast.label = label;
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => {
    toast.text = "";
    toast.undo = null;
  }, undo ? 10000 : 6000);
}

const streamOf: Partial<Record<Decision, Stream>> = { in: "inbox", updates: "updates", receipts: "receipts" };

/** Decides on who, an address or "@" and a domain, and takes their mail out of New senders, with Undo in the status bar. */
/** The senders with a decision on its way, by address or "@" and a domain: the buttons and the keys check it,
 * so a quick second key cannot send a second decision. */
export const deciding = $state<Record<string, boolean>>({});

export async function decideSender(who: string, name: string, d: Decision): Promise<boolean> {
  if (deciding[who]) return false;
  deciding[who] = true;
  try {
    await api.decide(who, d);
    lists.newsenders.items = lists.newsenders.items.filter((m) => !isFrom(m, who));
    announce(`Mail from ${name} ${decisionText[d]} from now on.`, () => undecideSender(who, name, d));
    // Not awaited: the decide page leaves at once instead of showing the sender gone first.
    const s = streamOf[d];
    if (s) void load(s);
    return true;
  } catch (err) {
    const e = handle(err);
    announce(`Fluyo could not save that for ${name}. Try again in a moment.${e.requestId ? ` Request id ${e.requestId}.` : ""}`);
    return false;
  } finally {
    delete deciding[who];
  }
}

async function undecideSender(who: string, name: string, d: Decision) {
  try {
    await api.undecide(who);
    announce(`Mail from ${name} waits in New senders again.`);
    await load("newsenders");
    const s = streamOf[d];
    if (s) await load(s);
  } catch (err) {
    handle(err);
    announce(`Fluyo could not undo that for ${name}. Try again in a moment.`);
  }
}

/** A failed reminder. 403: a web session from before Remind me lacks the permission the scheduler key needs. */
export function remindFailed(err: unknown, what = "set the reminder") {
  const e = handle(err);
  if (e.status === 403) {
    announce("Sign in again to let Fluyo bring messages back.", () => location.assign("/auth/login"), "Sign in");
    return;
  }
  announce(`Fluyo could not ${what}. Try again in a moment.${e.requestId ? ` Request id ${e.requestId}.` : ""}`);
}
