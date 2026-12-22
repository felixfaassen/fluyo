// Remind me: the moments the picker offers and how a waiting reminder reads. The CLI's
// `fluyo mail remind later|tomorrow|next-week` names the same moments.

const pad = (n: number) => String(n).padStart(2, "0");
const at = (d: Date, h: number, days = 0) => new Date(d.getFullYear(), d.getMonth(), d.getDate() + days, h);
const dayNo = (d: Date) => Math.round(at(d, 12).getTime() / 86_400_000);
const short = (d: Date) => `${d.toLocaleDateString("en-GB", { weekday: "short" })} ${d.getDate()} ${d.toLocaleDateString("en-GB", { month: "short" })}`;
const clock = (d: Date) => `${pad(d.getHours())}:${pad(d.getMinutes())}`;

export interface Choice {
  id: "later" | "tomorrow" | "week";
  label: string;
  when: string;
  at: Date;
}

/** Later today (17:00, while that is ahead), tomorrow at 08:00 and next Monday at 08:00. */
export function choices(now: Date): Choice[] {
  const later = at(now, 17);
  const tomorrow = at(now, 8, 1);
  const monday = at(now, 8, 7 - ((now.getDay() + 6) % 7));
  const out: Choice[] = [];
  if (later > now) out.push({ id: "later", label: "Later today", when: clock(later), at: later });
  out.push({ id: "tomorrow", label: "Tomorrow", when: `${short(tomorrow)}, 08:00`, at: tomorrow });
  out.push({ id: "week", label: "Next week", when: `${short(monday)}, 08:00`, at: monday });
  return out;
}

/** "today at 17:00", "tomorrow at 08:00" or "Mon 14 Dec at 08:00". */
export function moment(d: Date, now: Date): string {
  const days = dayNo(d) - dayNo(now);
  const day = days === 0 ? "today" : days === 1 ? "tomorrow" : short(d);
  return `${day} at ${clock(d)}`;
}

/** The label of the confirm button: "Remind me at 17:00", "Remind me tomorrow", "Remind me Mon 14 Dec". */
export function confirmLabel(d: Date, now: Date): string {
  const days = dayNo(d) - dayNo(now);
  if (days === 0) return `Remind me at ${clock(d)}`;
  if (days === 1 && d.getHours() === 8 && d.getMinutes() === 0) return "Remind me tomorrow";
  return `Remind me ${short(d)}${d.getHours() === 8 && d.getMinutes() === 0 ? "" : ` at ${clock(d)}`}`;
}

/** A date input's value and a time input's value as one local time; null when either is empty. */
export function picked(date: string, time: string): Date | null {
  const m = date.match(/^(\d{4})-(\d{2})-(\d{2})$/);
  const t = time.match(/^(\d{2}):(\d{2})$/);
  if (!m || !t) return null;
  return new Date(+m[1], +m[2] - 1, +m[3], +t[1], +t[2]);
}

/** The month grid of the picker, weeks starting Monday: null for the blanks before day 1. */
export function monthGrid(year: number, month: number): (Date | null)[] {
  const first = new Date(year, month, 1);
  const days = new Date(year, month + 1, 0).getDate();
  const lead = (first.getDay() + 6) % 7;
  return [...Array(lead).fill(null), ...Array.from({ length: days }, (_, i) => new Date(year, month, i + 1))];
}

/** "2026-12-14" for a local date. */
export function isoDay(d: Date): string {
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
}

const plural = (n: number, one: string, many: string) => (n === 1 ? `1 ${one}` : `${n} ${many}`);

/** "today", "yesterday", "Monday" this week, "28 Nov" before. */
function since(d: Date, now: Date): string {
  const days = dayNo(now) - dayNo(d);
  if (days <= 0) return "today";
  if (days === 1) return "yesterday";
  if (days < 7) return d.toLocaleDateString("en-GB", { weekday: "long" });
  return `${d.getDate()} ${d.toLocaleDateString("en-GB", { month: "short" })}`;
}

/** The line under a pile's title, as the Mail canvas writes it. */
export function pileSummary(pile: "toreply" | "keep" | "remind", items: { receivedAt: string; remindAt?: string }[], now: Date): string {
  const n = items.length;
  if (pile === "keep") return `${plural(n, "message", "messages")} you want to hold on to.`;
  if (pile === "toreply") {
    const oldest = new Date(Math.min(...items.map((m) => new Date(m.receivedAt).getTime())));
    return `${plural(n, "message waits", "messages wait")} for your answer. The oldest is from ${since(oldest, now)}.`;
  }
  const next = byDue(items)[0]?.remindAt;
  const back = next ? ` The next one is back ${moment(new Date(next), now)}.` : "";
  return `${plural(n, "message is", "messages are")} out of your Inbox until their moment.${back}`;
}

/** Reminders in the order they come back. */
export function byDue<T extends { remindAt?: string }>(items: T[]): T[] {
  return [...items].sort((a, b) => (a.remindAt ?? "").localeCompare(b.remindAt ?? ""));
}

/** Focused reply: the message to open after done left the pile. before is the pile as it was,
 * left the pile now; the next one down, else the first left, else none. */
export function nextInPile(before: string[], done: string, left: string[]): string | undefined {
  return before.slice(before.indexOf(done) + 1).find((x) => left.includes(x)) ?? left[0];
}
