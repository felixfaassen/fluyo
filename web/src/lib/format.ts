import type { Address } from "./api";

const pad = (n: number) => String(n).padStart(2, "0");
const day = (d: Date) => new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime();
const DAY = 86_400_000;

/** "Good morning" until 12:00, "Good afternoon" until 18:00, then "Good evening". */
export function greeting(now: Date): string {
  const h = now.getHours();
  return h < 12 ? "Good morning" : h < 18 ? "Good afternoon" : "Good evening";
}

/** "Wednesday 2 December". */
export function longDate(d: Date): string {
  return `${d.toLocaleDateString("en-GB", { weekday: "long" })} ${d.getDate()} ${d.toLocaleDateString("en-GB", { month: "long" })}`;
}

/** A time in a list: "09:41" today, "Yesterday", "Mon" this week, "28 Nov" before. */
export function listTime(iso: string, now: Date): string {
  const d = new Date(iso);
  const days = Math.round((day(now) - day(d)) / DAY);
  if (days <= 0) return `${pad(d.getHours())}:${pad(d.getMinutes())}`;
  if (days === 1) return "Yesterday";
  if (days < 7) return d.toLocaleDateString("en-GB", { weekday: "short" });
  return `${d.getDate()} ${d.toLocaleDateString("en-GB", { month: "short" })}`;
}

/** The time on an open message: "Today, 09:41", or the list time with the clock. */
export function fullTime(iso: string, now: Date): string {
  const d = new Date(iso);
  const t = `${pad(d.getHours())}:${pad(d.getMinutes())}`;
  return day(now) === day(d) ? `Today, ${t}` : `${listTime(iso, now)}, ${t}`;
}

/** The name to greet an account by: "felix@fluyo.test" is Felix. */
export function firstName(account: string): string {
  const n = account.split("@")[0].split(/[._-]/)[0];
  return n ? n[0].toUpperCase() + n.slice(1) : account;
}

export function senderName(from: Address[] | null | undefined): string {
  const a = from?.[0];
  return a?.name || a?.email || "Unknown sender";
}

export function initials(name: string): string {
  const words = name.trim().split(/\s+/).filter(Boolean);
  if (!words.length) return "?";
  return (words[0][0] + (words.length > 1 ? words[words.length - 1][0] : "")).toUpperCase();
}

/** One of the five avatar tints, picked from the name so a person keeps a colour everywhere. */
export function tint(name: string): number {
  let sum = 0;
  for (const ch of name) sum += ch.codePointAt(0) ?? 0;
  return sum % 5;
}
