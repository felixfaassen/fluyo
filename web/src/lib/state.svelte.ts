import { api, ApiError, type Decision, type Stream, type Summary } from "./api";
import { decisionText, isFrom } from "./triage";

/** The page the app shows, from the address bar: /, /stream/<stream>, /message/<id>, /sender/<addr> or /login. */
export const route = $state({ path: location.pathname, search: location.search });

export function go(path: string) {
  history.pushState(null, "", path);
  route.path = location.pathname;
  route.search = location.search;
  window.scrollTo(0, 0);
}

window.addEventListener("popstate", () => {
  route.path = location.pathname;
  route.search = location.search;
});

export const streams: { key: Stream; name: string }[] = [
  { key: "inbox", name: "Inbox" },
  { key: "updates", name: "Updates" },
  { key: "receipts", name: "Receipts" },
  { key: "newsenders", name: "New senders" },
  { key: "toreply", name: "To reply" },
  { key: "keep", name: "Keep" },
  { key: "remind", name: "Remind me" },
];

export const nameOf = (s: Stream) => streams.find((x) => x.key === s)?.name ?? s;

interface List {
  items: Summary[];
  loading: boolean;
  /** At least one load finished, so an empty list means empty. */
  loaded: boolean;
  error: ApiError | null;
}

export const session = $state({ user: "", checked: false });

export const lists = $state(
  Object.fromEntries(streams.map((s) => [s.key, { items: [], loading: false, loaded: false, error: null }])) as unknown as Record<Stream, List>,
);

/** Shows message id as read in every loaded list, once the API has marked it seen. */
export function markSeen(id: string) {
  for (const s of streams) for (const m of lists[s.key].items) if (m.id === id) [m.unread, m.back] = [false, false];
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
}

/** The status bar at the foot of the page: a short confirmation, with a button (Undo, or label) when undo is given. */
export const toast = $state<{ text: string; undo: (() => void) | null; label: string }>({ text: "", undo: null, label: "Undo" });
let toastTimer: ReturnType<typeof setTimeout> | undefined;

export function announce(text: string, undo: (() => void) | null = null, label = "Undo") {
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
export async function decideSender(who: string, name: string, d: Decision): Promise<boolean> {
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
