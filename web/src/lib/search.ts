// Search: the typed query as the API reads it (words, and the operators from:, has:attachment and
// in:), the words to highlight, where a result is, and one search at a time while typing.

import { ApiError } from "./api";

/** Splits on spaces outside double quotes; a token keeps its quotes, as the API's parser does. */
export function tokens(q: string): string[] {
  return q.match(/(?:[^\s"]+|"[^"]*"?)+/g) ?? [];
}

/** An operator the API reads out of the text; any other token is a word. */
export function isOperator(t: string): boolean {
  const [k, ...rest] = t.split(":");
  const v = rest.join(":").replaceAll('"', "");
  if (!rest.length || !v) return false;
  const key = k.toLowerCase();
  return key === "from" || key === "in" || (key === "has" && v.toLowerCase() === "attachment");
}

/** The searched words, lower case and without quotes: what a result highlights. */
export function words(q: string): string[] {
  return tokens(q)
    .filter((t) => !isOperator(t))
    .flatMap((t) => t.replaceAll('"', " ").toLowerCase().split(/\s+/))
    .filter(Boolean);
}

/** The query with its typed operators taken out. */
export function withoutOperators(q: string): string {
  return tokens(q).filter((t) => !isOperator(t)).join(" ");
}

/** Text cut into pieces, hit true where a searched word is. */
export function marks(text: string, ws: string[]): { t: string; hit: boolean }[] {
  const re = ws.length ? new RegExp(`(${ws.map((w) => w.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")).join("|")})`, "gi") : null;
  if (!re || !text) return text ? [{ t: text, hit: false }] : [];
  return text.split(re).filter(Boolean).map((t) => ({ t, hit: ws.includes(t.toLowerCase()) }));
}

const placeNames: Record<string, string> = {
  inbox: "Inbox", newsenders: "New senders", updates: "Updates", receipts: "Receipts", remind: "Remind me",
  toreply: "To reply", keep: "Keep", archive: "Archive", trash: "Trash", spam: "Junk", sent: "Sent",
};

/** The name on a result's place pill: the stream, Archive, Trash, Junk, Sent or the folder's name. */
export function placeName(r: { in?: string; folder?: string }): string {
  return r.in === "folder" ? (r.folder ?? "Folder") : (placeNames[r.in ?? ""] ?? "");
}

/** The places the Everywhere filter offers before the folders, as in: takes them. */
export const places = ["inbox", "newsenders", "updates", "receipts", "toreply", "keep", "remind", "archive", "trash", "spam", "sent"].map(
  (key) => ({ key, name: placeNames[key] }),
);

const pause = (ms: number, signal: AbortSignal) =>
  new Promise<void>((done) => {
    const t = setTimeout(done, ms);
    signal.addEventListener("abort", () => (clearTimeout(t), done()));
  });

/**
 * One search at a time for a field: a newer run aborts the one in flight, and an answer that comes
 * after it never counts (the run resolves undefined). A busy or unreachable server (429, 502, 503,
 * no answer) gets one more try after its Retry-After, or a second; onslow says the first try failed.
 */
export function latest<T>(wait = pause) {
  let ctrl: AbortController | undefined;
  const run = async (task: (signal: AbortSignal) => Promise<T>, onslow?: () => void): Promise<T | undefined> => {
    ctrl?.abort();
    const c = (ctrl = new AbortController());
    const once = async () => {
      try {
        return { r: await task(c.signal) };
      } catch (err) {
        if (c.signal.aborted) return null;
        throw err;
      }
    };
    let got: { r: T } | null;
    try {
      got = await once();
    } catch (err) {
      if (!(err instanceof ApiError) || ![0, 429, 502, 503].includes(err.status)) throw err;
      onslow?.();
      // shortcut: a Retry-After beyond 5 s waits 5 s; honour longer waits once the server sets them on purpose.
      await wait(Math.min(err.retryAfter || 1, 5) * 1000, c.signal);
      if (c.signal.aborted) return undefined;
      got = await once();
    }
    return got && !c.signal.aborted ? got.r : undefined;
  };
  return Object.assign(run, { cancel: () => ctrl?.abort() });
}
