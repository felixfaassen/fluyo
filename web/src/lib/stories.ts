import type { Story } from "./api";

const day = (d: Date) => new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime();
const daysAgo = (iso: string, now: Date) => Math.round((day(now) - day(new Date(iso))) / 86_400_000);

/** The magazine shows the stories of the last seven days; older ones stay in the list. */
export const week = 7;

/** What the magazine loaded and which stories were seen: j and k on an opened story walk the same list. */
export const magazine: { items: Story[]; seen: Set<string> } = { items: [], seen: new Set() };

/** Where an opened story lives. */
export const storyHref = (id: string) => `/updates/story/${encodeURIComponent(id)}`;

/** "Today", "Yesterday", or the weekday, under a story. */
export function dayName(iso: string, now: Date): string {
  const n = daysAgo(iso, now);
  if (n <= 0) return "Today";
  if (n === 1) return "Yesterday";
  return new Date(iso).toLocaleDateString("en-GB", { weekday: "long" });
}

/** The magazine's sections in order: Today, Yesterday, Earlier this week. Older stories are left out. */
export function sections(items: Story[], now: Date): { label: string; items: Story[] }[] {
  const out = [
    { label: "Today", items: [] as Story[] },
    { label: "Yesterday", items: [] as Story[] },
    { label: "Earlier this week", items: [] as Story[] },
  ];
  for (const s of items) {
    const n = daysAgo(s.receivedAt, now);
    if (n < week) out[Math.min(Math.max(n, 0), 2)].items.push(s);
  }
  return out.filter((x) => x.items.length);
}

/** The lead story: the newest with a picture among the first page, or none. */
export const leadOf = (items: Story[]): Story | undefined => items.slice(0, 10).find((s) => s.picture);

/**
 * The unread newsletters all of whose stories were seen: those to mark read. Until the list ends,
 * the last newsletter loaded may have more stories on the next page, so it waits.
 */
export function finished(items: Story[], seen: ReadonlySet<string>, end: boolean): string[] {
  const open = end ? undefined : items.at(-1)?.messageId;
  const ids = [...new Set(items.filter((s) => s.unread).map((s) => s.messageId))];
  return ids.filter((id) => id !== open && items.every((s) => s.messageId !== id || seen.has(s.id)));
}
