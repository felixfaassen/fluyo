import type { Action, Address, Folder, Managed, Message } from "./api";

const conversations = (n: number) => (n === 1 ? "1 conversation" : `${n} conversations`);

/** The status line after an action: "3 conversations archived. Search still finds them." */
export function doneText(action: Action, n: number, folder = ""): string {
  const what = conversations(n);
  switch (action) {
    case "archive":
      return `${what} archived. Search still finds ${n === 1 ? "it" : "them"}.`;
    case "delete":
      return `${what} moved to the trash.`;
    case "spam":
      return `${what} marked as spam.`;
    case "unread":
      return `${what} marked unread.`;
    case "move":
      return `${what} moved to ${folder}.`;
    case "restore":
      return n === 1 ? "The conversation is back in its stream." : `${what} are back in their streams.`;
  }
}

/** The status line after a pile action: "3 conversations on To reply.", "2 conversations taken off Keep." or "2 conversations come back tomorrow at 08:00." */
export function pileText(pile: string, on: boolean, n: number, at = ""): string {
  const what = conversations(n);
  if (pile === "Remind me") return on ? `${what} ${n === 1 ? "comes" : "come"} back ${at}.` : `${what} ${n === 1 ? "is back in its stream" : "are back in their streams"}.`;
  return on ? `${what} on ${pile}.` : `${what} taken off ${pile}.`;
}

/** The ids an action changed, and a sentence for the ones it could not change ("" when none failed). */
export function outcome(m: Managed): { done: string[]; failed: string } {
  const done = m.results.filter((r) => !r.error).map((r) => r.id);
  const n = m.results.length - done.length;
  return { done, failed: n ? ` ${n === 1 ? "One" : n} could not be changed.` : "" };
}

/** Where Move to sends conversations: the Inbox and the Archive first, then the folders people made. */
export function moveTargets(folders: Folder[]): { places: Folder[]; folders: Folder[] } {
  const by = (r: Folder["role"]) => folders.filter((f) => f.role === r);
  return { places: [...by("inbox"), ...by("archive")], folders: folders.filter((f) => !f.role) };
}

/** Addresses typed in a To field: "noor@example.nl, Ruben de Wit <ruben@example.nl>". */
export function parseAddresses(s: string): Address[] {
  return s
    .split(/[,;\n]/)
    .map((p) => p.trim())
    .filter(Boolean)
    .map((p) => {
      const m = p.match(/^(.*?)\s*<([^>]+)>$/);
      return m ? { name: m[1].replace(/^"|"$/g, "").trim() || undefined, email: m[2].trim() } : { email: p };
    })
    .filter((a) => /^[^\s@]+@[^\s@]+$/.test(a.email))
    .map((a) => (a.name ? a : { email: a.email }));
}

const mine = (a: Address, self: string) => a.email.toLowerCase() === self.toLowerCase();

/** Who a reply to message m goes to: its Reply-To or sender and its To, its Cc in copy, the user left out. */
export function replyTargets(m: Message, self: string): { to: Address[]; cc: Address[] } {
  const seen = new Set<string>();
  const keep = (list: Address[]) =>
    list.filter((a) => {
      const k = a.email.toLowerCase();
      if (mine(a, self) || seen.has(k)) return false;
      seen.add(k);
      return true;
    });
  const to = keep([...(m.replyTo?.length ? m.replyTo : (m.from ?? [])), ...(m.to ?? [])]);
  return { to, cc: keep(m.cc ?? []) };
}

/** The ids of message id and every later message of the conversation the user did not write. */
export function unreadFrom(conversation: Message[], id: string, self: string): string[] {
  const i = conversation.findIndex((m) => m.id === id);
  if (i < 0) return [];
  return conversation
    .slice(i)
    .filter((m) => m.id === id || !(m.from ?? []).some((a) => mine(a, self)))
    .map((m) => m.id);
}
