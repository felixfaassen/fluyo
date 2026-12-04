// What New message works out without the server: which address is a mail address, who to suggest
// as the person types, and how sizes and the save time read.
import type { Address } from "./api";

/** At most this many people show under an address field. */
export const maxSuggestions = 8;

/** Whether s is one mail address: a name, @, and a domain with a dot. "daan@mulder" is not one. */
export const isAddress = (s: string) => /^[^\s@<>(),;:"]+@[^\s@<>(),;:"]+\.[^\s@<>(),;:".]+$/.test(s);

/** What the person typed in an address field as one address: "Ruben de Wit <ruben@example.nl>" or a bare address. */
export function toAddress(typed: string): Address {
  const s = typed.trim().replace(/[,;]+$/, "").trim();
  const m = s.match(/^"?(.*?)"?\s*<([^>]+)>$/);
  return m && m[1].trim() ? { name: m[1].trim(), email: m[2].trim() } : { email: (m ? m[2] : s).trim() };
}

/** The people matching what was typed, best first: a name or address starting with it, then one holding it.
 * The ones already in a field (taken) are left out. */
export function suggest(typed: string, people: Address[], taken: Address[] = []): Address[] {
  const q = typed.trim().toLowerCase();
  if (!q) return [];
  const used = new Set(taken.map((a) => a.email.toLowerCase()));
  const score = (a: Address) => {
    const words = [...(a.name ?? "").toLowerCase().split(/\s+/), a.email.toLowerCase()];
    if (words.some((w) => w.startsWith(q)) || (a.name ?? "").toLowerCase().startsWith(q)) return 0;
    return `${a.name ?? ""} ${a.email}`.toLowerCase().includes(q) ? 1 : -1;
  };
  return people
    .filter((a) => !used.has(a.email.toLowerCase()))
    .map((a, i) => ({ a, i, s: score(a) }))
    .filter((x) => x.s >= 0)
    .sort((x, y) => x.s - y.s || x.i - y.i) // people keep their newest-first order within a rank
    .slice(0, maxSuggestions)
    .map((x) => x.a);
}

/** A file size as people read it: 820 bytes, 182 KB, 2.4 MB, 212 MB. */
export function sizeText(bytes: number): string {
  if (bytes < 1000) return `${bytes} bytes`;
  if (bytes < 1_000_000) return `${Math.round(bytes / 1000)} KB`;
  const mb = bytes / 1_000_000;
  return `${mb < 10 ? Math.round(mb * 10) / 10 : Math.round(mb)} MB`;
}

/** "Draft saved 10:14", in the person's own clock. */
export const savedText = (at: Date) =>
  `Draft saved ${at.toLocaleTimeString(undefined, { hour: "2-digit", minute: "2-digit", hourCycle: "h23" })}`;
