// Search: the typed query as the API reads it (words, and the operators from:, has:attachment and
// in:), the words to highlight, and where a result is.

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
