// What the booking page and its settings compute from the API's answers: days and times in the
// host's time zone, the month grid, and how a length or a setting reads.

import type { Period, Weekday } from "./api";

export const weekdays: { key: Weekday; name: string; short: string }[] = [
  { key: "mon", name: "Monday", short: "Mon" },
  { key: "tue", name: "Tuesday", short: "Tue" },
  { key: "wed", name: "Wednesday", short: "Wed" },
  { key: "thu", name: "Thursday", short: "Thu" },
  { key: "fri", name: "Friday", short: "Fri" },
  { key: "sat", name: "Saturday", short: "Sat" },
  { key: "sun", name: "Sunday", short: "Sun" },
];

/** A length as people say it: 30 min, 1 hour, 1 hour 30 min. */
export function lengthLabel(min: number): string {
  if (min < 60) return `${min} min`;
  const h = Math.floor(min / 60), m = min % 60;
  return `${h} hour${h > 1 ? "s" : ""}${m ? ` ${m} min` : ""}`;
}

/** The city of a time zone, as "Times in Amsterdam time" shows it. */
export function city(tz: string): string {
  return (tz.split("/").pop() ?? tz).replace(/_/g, " ");
}

/** The parts of a moment on the wall clock of tz. */
function parts(d: Date, tz: string) {
  const f = new Intl.DateTimeFormat("en-GB", {
    timeZone: tz, year: "numeric", month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit", hourCycle: "h23",
  });
  const o = Object.fromEntries(f.formatToParts(d).map((p) => [p.type, p.value]));
  return { day: `${o.year}-${o.month}-${o.day}`, time: `${o.hour}:${o.minute}`, hour: Number(o.hour) };
}

/** A free time as the page shows it: its day (YYYY-MM-DD) and clock time in tz. */
export interface Slot {
  start: string;
  day: string;
  time: string;
  afternoon: boolean;
}

/** The slots by day in tz, each day's in order; afternoon starts at 12:00. */
export function byDay(slots: Period[], tz: string): Map<string, Slot[]> {
  const out = new Map<string, Slot[]>();
  for (const s of slots) {
    const p = parts(new Date(s.start), tz);
    const list = out.get(p.day) ?? [];
    list.push({ start: s.start, day: p.day, time: p.time, afternoon: p.hour >= 12 });
    out.set(p.day, list);
  }
  return out;
}

/**
 * The stretch to ask the slots of a month for: from a day before its first to a day after its last
 * in UTC, which holds the whole month in any time zone; the page keeps the days of the month.
 */
export function monthSpan(year: number, month: number): [Date, Date] {
  const day = 86_400_000;
  return [new Date(Date.UTC(year, month, 1) - day), new Date(Date.UTC(year, month + 1, 1) + day)];
}

/** A month as rows of seven days from Monday; null pads the first and last week. */
export function monthGrid(year: number, month: number): (string | null)[] {
  const first = new Date(Date.UTC(year, month, 1));
  const pad = (first.getUTCDay() + 6) % 7;
  const days = new Date(Date.UTC(year, month + 1, 0)).getUTCDate();
  const cells: (string | null)[] = Array(pad).fill(null);
  for (let d = 1; d <= days; d++) cells.push(`${year}-${String(month + 1).padStart(2, "0")}-${String(d).padStart(2, "0")}`);
  while (cells.length % 7) cells.push(null);
  return cells;
}

const dayName = (day: string, opts: Intl.DateTimeFormatOptions) =>
  new Intl.DateTimeFormat("en-GB", { ...opts, timeZone: "UTC" }).format(new Date(`${day}T12:00:00Z`));

/** Monday 14 */
export const dayHeading = (day: string) => dayName(day, { weekday: "long", day: "numeric" });
/** Tuesday 15 December */
export const dayLong = (day: string) => dayName(day, { weekday: "long", day: "numeric", month: "long" });
/** December 2026 */
export const monthName = (year: number, month: number) => dayName(`${year}-${String(month + 1).padStart(2, "0")}-01`, { month: "long", year: "numeric" });

/** The clock time of an RFC 3339 moment in tz. */
export const clock = (at: string, tz: string) => parts(new Date(at), tz).time;
/** The day (YYYY-MM-DD) of an RFC 3339 moment in tz. */
export const dayOf = (at: string, tz: string) => parts(new Date(at), tz).day;

/** Minutes of notice as the settings list them. */
export function noticeLabel(min: number): string {
  if (min % 1440 === 0 && min > 0) return min === 1440 ? "1 day" : `${min / 1440} days`;
  if (min % 60 === 0 && min > 0) return min === 60 ? "1 hour" : `${min / 60} hours`;
  return `${min} min`;
}

/** Days ahead as the settings list them. */
export function aheadLabel(days: number): string {
  if (days % 7 === 0) return days === 7 ? "1 week" : `${days / 7} weeks`;
  return days === 1 ? "1 day" : `${days} days`;
}

/** The choices of a setting, with the saved value added when it is none of them. */
export function choices(list: number[], value: number): number[] {
  return list.includes(value) ? list : [...list, value].sort((a, b) => a - b);
}
