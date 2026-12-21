import type { Stream } from "./api";

/** Whether a key press belongs to the browser or a field: held Ctrl, Cmd or Alt, or typing in a field.
 * A checkbox or radio takes no typing, so a row's tick box keeps the keys working. */
export function ignored(e: Pick<KeyboardEvent, "key" | "metaKey" | "ctrlKey" | "altKey" | "target">): boolean {
  if (e.metaKey || e.ctrlKey || e.altKey) return true;
  const t = e.target as Element | null;
  return !!t?.closest?.("input:not([type=checkbox]):not([type=radio]), textarea, select, [contenteditable]:not([contenteditable=false])");
}

/** The row to select in ids: id where it still is, else the one that took its place, or the last. -1 when empty. */
export function pick(ids: string[], id: string, index: number): number {
  const i = ids.indexOf(id);
  if (i >= 0) return i;
  return ids.length ? Math.min(Math.max(index, 0), ids.length - 1) : -1;
}

/** The streams 1 to 7 open, in the terminal UI's order. */
export const numbered: Stream[] = ["inbox", "newsenders", "updates", "receipts", "toreply", "keep", "remind"];
