import type { AuditEntry, Decision, Summary } from "./api";

/** A sender waiting in New senders, with their first message and how many are waiting. */
export interface Waiting {
  addr: string;
  first: Summary;
  count: number;
}

const addrOf = (m: Summary) => m.from?.[0]?.email?.toLowerCase() ?? "";

/** The domain of an address: "mobilitydays.eu" for eva@mobilitydays.eu. */
export const domainOf = (addr: string) => addr.slice(addr.lastIndexOf("@") + 1);

/** Whether a message is from who: an address, or "@" and a domain for anyone at it. */
export const isFrom = (m: Summary, who: string) => (who.startsWith("@") ? addrOf(m).endsWith(who) : addrOf(m) === who);

/** How a decision's sender reads: the address, or "Anyone at mobilitydays.eu". */
export const whoText = (who: string) => (who.startsWith("@") ? `Anyone at ${who.slice(1)}` : who);

/** Groups New senders (newest first) by sender, newest sender first, each with their oldest message. */
export function waiting(items: Summary[]): Waiting[] {
  const by = new Map<string, Waiting>();
  for (const m of items) {
    const addr = addrOf(m);
    if (!addr) continue;
    const w = by.get(addr);
    if (w) {
      w.first = m;
      w.count++;
    } else by.set(addr, { addr, first: m, count: 1 });
  }
  return [...by.values()];
}

export const decisionText: Record<Decision, string> = {
  in: "goes to your Inbox",
  updates: "goes to Updates",
  receipts: "goes to Receipts",
  block: "is blocked",
};

export const decisionLabel: Record<Decision, string> = { in: "Inbox", updates: "Updates", receipts: "Receipts", block: "Blocked" };

/** One decision of today: the sender, where their mail goes and whether an agent made it. */
export interface Decided {
  addr: string;
  decision: Decision;
  agent?: string;
}

/** Today's standing decisions from the audit log: the latest per sender, without the undone ones. */
export function decidedToday(decides: AuditEntry[], undecides: AuditEntry[]): Decided[] {
  const all = [...decides, ...undecides]
    .filter((e) => e.status < 300 && e.targets?.[0])
    .sort((a, b) => b.time.localeCompare(a.time));
  const seen = new Set<string>();
  const out: Decided[] = [];
  for (const e of all) {
    const addr = e.targets![0].toLowerCase();
    if (seen.has(addr)) continue;
    seen.add(addr);
    const d = e.targets![1] as Decision | undefined;
    if (e.operation === "decide-sender" && d && d in decisionLabel) out.push({ addr, decision: d, agent: e.agent });
  }
  return out;
}

/** Groups a newest-first list by month: "December", or "November 2025" outside this year. */
export function byMonth(items: Summary[], now: Date): { label: string; items: Summary[] }[] {
  const out: { label: string; items: Summary[] }[] = [];
  for (const m of items) {
    const d = new Date(m.receivedAt);
    const month = d.toLocaleDateString("en-GB", { month: "long" });
    const label = d.getFullYear() === now.getFullYear() ? month : `${month} ${d.getFullYear()}`;
    if (out.at(-1)?.label === label) out.at(-1)!.items.push(m);
    else out.push({ label, items: [m] });
  }
  return out;
}

/** "3 unread, 6 in all." or "6 in all." */
export function counts(items: Summary[]): string {
  const unread = items.filter((m) => m.unread).length;
  return `${unread ? `${unread} unread, ` : ""}${items.length} in all.`;
}

/** "6 updates cleared", "1 receipt cleared". */
export function clearedText(n: number, stream: "updates" | "receipts"): string {
  const noun = stream === "updates" ? "update" : "receipt";
  return `${n} ${n === 1 ? noun : noun + "s"} cleared. You can still find them in search.`;
}
