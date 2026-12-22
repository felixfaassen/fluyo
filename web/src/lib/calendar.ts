// The date and layout logic of the calendar (rows 1 to 3 of the Calendar canvas): which days a view shows,
// where an event sits in the time grid, how its time reads, and what an invitation in mail holds.
import type { Attendee, CalEvent, Period } from "./api";

export const DAY = 86_400_000;
const pad = (n: number) => String(n).padStart(2, "0");

/** The hours the grid shows: 08:00 to 18:00, wider when an event starts earlier or ends later. */
export const DAY_FROM = 8;
export const DAY_TO = 18;

export type View = "week" | "day";

/** Midnight of d's day, local time. */
export function startOfDay(d: Date): Date {
  return new Date(d.getFullYear(), d.getMonth(), d.getDate());
}

/** d moved by n days, at the same clock time (a DST change keeps the clock). */
export function addDays(d: Date, n: number): Date {
  return new Date(d.getFullYear(), d.getMonth(), d.getDate() + n, d.getHours(), d.getMinutes());
}

/** Monday of d's week. */
export function startOfWeek(d: Date): Date {
  const s = startOfDay(d);
  return addDays(s, -((s.getDay() + 6) % 7));
}

export const sameDay = (a: Date, b: Date) => startOfDay(a).getTime() === startOfDay(b).getTime();

/** The days a view shows: Monday to Friday of the week (and the weekend when it holds events), or the one day. */
export function daysOf(view: View, d: Date, weekend = false): Date[] {
  if (view === "day") return [startOfDay(d)];
  const mon = startOfWeek(d);
  return Array.from({ length: weekend ? 7 : 5 }, (_, i) => addDays(mon, i));
}

/** The period to load for a view: its first day to the day after its last. */
export function rangeOf(view: View, d: Date): { after: Date; before: Date } {
  const days = daysOf(view, d, true);
  return { after: days[0], before: addDays(days[days.length - 1], 1) };
}

/** The day a step back or forward lands on: a week or a day away. */
export function step(view: View, d: Date, dir: 1 | -1): Date {
  return addDays(startOfDay(d), (view === "week" ? 7 : 1) * dir);
}

/** ISO 8601 week number: week 1 holds the year's first Thursday. */
export function weekNumber(d: Date): number {
  const t = new Date(Date.UTC(d.getFullYear(), d.getMonth(), d.getDate()));
  t.setUTCDate(t.getUTCDate() + 3 - ((t.getUTCDay() + 6) % 7));
  const jan4 = new Date(Date.UTC(t.getUTCFullYear(), 0, 4));
  return 1 + Math.round((t.getTime() - jan4.getTime()) / DAY / 7 - 3 / 7 + ((jan4.getUTCDay() + 6) % 7) / 7);
}

const month = (d: Date, style: "long" | "short" = "long") => d.toLocaleDateString("en-GB", { month: style });
const weekday = (d: Date, style: "long" | "short" = "long") => d.toLocaleDateString("en-GB", { weekday: style });

/** "Wednesday 9 December". */
export const dayTitle = (d: Date) => `${weekday(d)} ${d.getDate()} ${month(d)}`;

/** "7 to 11 December 2026", "30 November to 4 December 2026", "29 December 2026 to 2 January 2027". */
export function weekSpan(days: Date[]): string {
  const [a, b] = [days[0], days[days.length - 1]];
  if (a.getFullYear() !== b.getFullYear()) return `${a.getDate()} ${month(a)} ${a.getFullYear()} to ${b.getDate()} ${month(b)} ${b.getFullYear()}`;
  if (a.getMonth() !== b.getMonth()) return `${a.getDate()} ${month(a)} to ${b.getDate()} ${month(b)} ${b.getFullYear()}`;
  return `${a.getDate()} to ${b.getDate()} ${month(b)} ${b.getFullYear()}`;
}

/** "10:00". */
export const clock = (d: Date) => `${pad(d.getHours())}:${pad(d.getMinutes())}`;

/** "10:00–11:00"; an event past midnight names its last day: "22:00–Thu 01:00". */
export function timeSpan(start: Date, end: Date): string {
  return `${clock(start)}–${sameDay(start, new Date(end.getTime() - 1)) ? "" : `${weekday(end, "short")} `}${clock(end)}`;
}

/** "Wednesday 9 December, 10:00–11:00", or "Thursday 10 December, all day". */
export function whenText(e: Pick<CalEvent, "start" | "end" | "allDay">): string {
  const s = new Date(e.start);
  return `${dayTitle(s)}, ${e.allDay ? "all day" : timeSpan(s, new Date(e.end))}`;
}

/** "Thu 10 Dec, 13:00–14:00", for a slot in a list. */
export function slotText(p: Period): string {
  const s = new Date(p.start);
  return `${weekday(s, "short")} ${s.getDate()} ${month(s, "short")}, ${timeSpan(s, new Date(p.end))}`;
}

/** The value of an <input type=date> for d, and back. */
export const dateValue = (d: Date) => `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
export function fromDateValue(v: string): Date | null {
  const m = v.match(/^(\d{4})-(\d{2})-(\d{2})$/);
  return m ? new Date(Number(m[1]), Number(m[2]) - 1, Number(m[3])) : null;
}

/** The day and clock of two fields as one moment; null when either does not parse. */
export function at(day: string, time: string): Date | null {
  const d = fromDateValue(day);
  const t = time.match(/^(\d{1,2}):(\d{2})$/);
  if (!d || !t) return null;
  return new Date(d.getFullYear(), d.getMonth(), d.getDate(), Number(t[1]), Number(t[2]));
}

/** The hours from from to to as fractions of the day, for one day's column: the part of the event inside it. */
export function within(start: Date, end: Date, day: Date): { s: number; e: number } | null {
  const d0 = startOfDay(day).getTime();
  const s = Math.max(start.getTime(), d0);
  const e = Math.min(end.getTime(), addDays(new Date(d0), 1).getTime());
  if (e <= s) return null;
  return { s: hours(new Date(s), d0), e: e === addDays(new Date(d0), 1).getTime() ? 24 : hours(new Date(e), d0) };
}
const hours = (d: Date, d0: number) => (d.getTime() === d0 ? 0 : d.getHours() + d.getMinutes() / 60);

/** The hours the grid shows for these events: 08:00 to 18:00, widened to the whole hour around any outside it. */
export function gridHours(spans: { s: number; e: number }[]): { from: number; to: number } {
  let [from, to] = [DAY_FROM, DAY_TO];
  for (const x of spans) [from, to] = [Math.min(from, Math.floor(x.s)), Math.max(to, Math.ceil(x.e))];
  return { from, to };
}

/** An event placed in a column: its place across (lane of lanes) where events overlap. */
export interface Placed<T> {
  item: T;
  s: number;
  e: number;
  lane: number;
  lanes: number;
}

/** Places events that overlap side by side: each takes the first free lane of its cluster, and every
 * event of a cluster gets the cluster's number of lanes. */
export function layout<T>(items: { item: T; s: number; e: number }[]): Placed<T>[] {
  const sorted = [...items].sort((a, b) => a.s - b.s || b.e - a.e);
  const out: Placed<T>[] = [];
  let cluster: Placed<T>[] = [];
  let ends: number[] = [];
  let clusterEnd = -Infinity;
  const close = () => {
    for (const p of cluster) p.lanes = ends.length;
    [cluster, ends] = [[], []];
  };
  for (const x of sorted) {
    if (x.s >= clusterEnd) close();
    clusterEnd = cluster.length ? Math.max(clusterEnd, x.e) : x.e;
    let lane = ends.findIndex((end) => end <= x.s);
    if (lane < 0) lane = ends.push(0) - 1;
    ends[lane] = x.e;
    const p = { ...x, lane, lanes: 1 };
    cluster.push(p);
    out.push(p);
  }
  close();
  return out;
}

/** The person's own place among the attendees, by address. */
export const me = (e: Pick<CalEvent, "attendees">, user: string) =>
  e.attendees?.find((a) => a.email.toLowerCase() === user.toLowerCase());

/** Whether the person organises the event: they are its organizer, or it has no attendees. */
export function organises(e: Pick<CalEvent, "attendees" | "organizer">, user: string): boolean {
  if (!e.attendees?.length) return true;
  return (e.organizer ?? e.attendees.find((a) => a.organizer)?.email ?? "").toLowerCase() === user.toLowerCase();
}

/** How an answer reads in the design: Going, Maybe, No, Not answered. */
export function answerText(status: string): string {
  return ({ accepted: "Going", tentative: "Maybe", declined: "No", delegated: "Passed on" } as Record<string, string>)[status] ?? "Not answered";
}

/** "2 going, 1 maybe, 1 no, 1 waiting": the answers of an event's attendees, in that order, leaving out none. */
export function answersLine(as: Attendee[]): string {
  const n = (s: string[]) => as.filter((a) => s.includes(a.status)).length;
  const parts: [number, string][] = [
    [n(["accepted"]), "going"],
    [n(["tentative"]), "maybe"],
    [n(["declined"]), "no"],
    [as.length - n(["accepted", "tentative", "declined"]), "waiting"],
  ];
  return parts.filter(([c]) => c).map(([c, w]) => `${c} ${w}`).join(", ");
}

/** The events of mine that overlap start to end, leaving out ignore (the invitation's own event). */
export function clashes(events: CalEvent[], start: Date, end: Date, ignore: string, user: string): CalEvent[] {
  return events.filter((e) => {
    if (e.id === ignore || e.allDay) return false;
    const mine = me(e, user);
    if (mine?.status === "declined") return false;
    return new Date(e.start) < end && new Date(e.end) > start;
  });
}

/** What an invitation in mail (an iCalendar file) says: enough to find its event and show the card. */
export interface Invite {
  method: string;
  uid: string;
  title: string;
  start: Date | null;
  end: Date | null;
  location: string;
  organizer: string;
}

/** Reads the first VEVENT of an iCalendar text. A DTSTART with TZID is read in that zone when the browser knows it. */
export function parseInvite(ics: string): Invite {
  const lines = ics.replace(/\r?\n[ \t]/g, "").split(/\r?\n/);
  const out: Invite = { method: "", uid: "", title: "", start: null, end: null, location: "", organizer: "" };
  let inEvent = false;
  let duration = 0;
  for (const line of lines) {
    if (line === "BEGIN:VEVENT") inEvent = true;
    else if (line === "END:VEVENT") break;
    const m = line.match(/^([A-Z-]+)((?:;[^:]*)?):(.*)$/);
    if (!m) continue;
    const [, name, params, value] = m;
    if (name === "METHOD") out.method = value.toUpperCase();
    if (!inEvent) continue;
    if (name === "UID") out.uid = value;
    else if (name === "SUMMARY") out.title = unescape(value);
    else if (name === "LOCATION") out.location = unescape(value);
    else if (name === "ORGANIZER") out.organizer = value.replace(/^mailto:/i, "");
    else if (name === "DTSTART") out.start = icsDate(value, params);
    else if (name === "DTEND") out.end = icsDate(value, params);
    else if (name === "DURATION") duration = icsDuration(value);
  }
  // Stalwart writes an event made over JMAP as DTSTART plus DURATION, without DTEND.
  if (!out.end && out.start && duration) out.end = new Date(out.start.getTime() + duration);
  return out;
}

/** An iCalendar DURATION in milliseconds: P1W, P1DT2H, PT1H30M, PT45S; 0 when it does not parse. */
export function icsDuration(value: string): number {
  const m = value.match(/^\+?P(?:(\d+)W)?(?:(\d+)D)?(?:T(?:(\d+)H)?(?:(\d+)M)?(?:(\d+)S)?)?$/);
  if (!m || value.endsWith("P") || value.endsWith("T")) return 0;
  const [w, d, h, mi, s] = m.slice(1).map((x) => Number(x ?? 0));
  return ((((w * 7 + d) * 24 + h) * 60 + mi) * 60 + s) * 1000;
}

const unescape = (v: string) => v.replace(/\\n/gi, "\n").replace(/\\([,;\\])/g, "$1");

/** 20261210T140000Z (UTC), 20261210T140000 with TZID (that zone), or 20261210 (a day). */
export function icsDate(value: string, params = ""): Date | null {
  const m = value.match(/^(\d{4})(\d{2})(\d{2})(?:T(\d{2})(\d{2})(\d{2})(Z)?)?$/);
  if (!m) return null;
  const [y, mo, d, h = "0", mi = "0", s = "0"] = m.slice(1, 7);
  const parts = [Number(y), Number(mo) - 1, Number(d), Number(h), Number(mi), Number(s)] as const;
  if (m[7]) return new Date(Date.UTC(...parts));
  const zone = params.match(/TZID=([^;:]+)/)?.[1]?.replace(/^"|"$/g, "");
  if (!zone) return new Date(...parts);
  // The zone's offset at that moment: read the UTC guess back in the zone and correct by the difference.
  const guess = Date.UTC(...parts);
  try {
    const f = new Intl.DateTimeFormat("en-GB", { timeZone: zone, hourCycle: "h23", year: "numeric", month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit", second: "2-digit" });
    const p = Object.fromEntries(f.formatToParts(new Date(guess)).map((x) => [x.type, x.value]));
    const seen = Date.UTC(Number(p.year), Number(p.month) - 1, Number(p.day), Number(p.hour), Number(p.minute), Number(p.second));
    return new Date(guess - (seen - guess));
  } catch {
    return new Date(...parts);
  }
}

/** The browser's IANA time zone, which new events are planned in. */
export const zone = () => Intl.DateTimeFormat().resolvedOptions().timeZone || "Europe/Amsterdam";
