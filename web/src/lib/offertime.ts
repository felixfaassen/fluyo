// What drawing times and showing them computes: a drawn block cut into options, and how two time
// zones compare. Only the lazy screens of Offer times use it, so it stays out of the first page load.

/** The lengths an option may have, in minutes. */
export const offerLengths = [15, 30, 45, 60];

/**
 * The options of a block drawn from s to e: one every `minutes` from its start while the whole
 * option fits; a block shorter than one option is one option from its start.
 */
export function slotsOf(s: Date, e: Date, minutes: number): Date[] {
  const step = minutes * 60_000;
  const out: Date[] = [];
  for (let t = s.getTime(); t + step <= e.getTime(); t += step) out.push(new Date(t));
  return out.length ? out : [new Date(s)];
}

/** Each start once, earliest first; at most max of them. */
export function merged(starts: Date[], max = 12): Date[] {
  const seen = new Set<number>();
  return starts
    .filter((d) => !seen.has(d.getTime()) && !!seen.add(d.getTime()))
    .sort((a, b) => a.getTime() - b.getTime())
    .slice(0, max);
}

/** Minutes tz is ahead of UTC at d. */
export function offset(tz: string, d: Date): number {
  const f = new Intl.DateTimeFormat("en-GB", { timeZone: tz, year: "numeric", month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit", hourCycle: "h23" });
  const o = Object.fromEntries(f.formatToParts(d).map((p) => [p.type, p.value]));
  const wall = Date.UTC(Number(o.year), Number(o.month) - 1, Number(o.day), Number(o.hour), Number(o.minute));
  return Math.round((wall - Math.floor(d.getTime() / 60_000) * 60_000) / 60_000);
}

/** How other's clock compares with mine at d: an hour later, 2 hours earlier, the same time. */
export function compared(mine: string, other: string, d: Date): string {
  const diff = offset(other, d) - offset(mine, d);
  if (!diff) return "the same time";
  const h = Math.abs(diff) / 60;
  const n = h === 1 ? "an hour" : Number.isInteger(h) ? `${h} hours` : `${Math.floor(h) ? `${Math.floor(h)} h ` : ""}${Math.abs(diff) % 60} min`;
  return `${n} ${diff > 0 ? "later" : "earlier"}`;
}
