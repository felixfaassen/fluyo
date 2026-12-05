import type { Reading } from "./api";
import { senderName } from "./format";

/** The address the reading view hides a sender by. */
export const addrOf = (r: Reading) => r.from?.[0]?.email?.toLowerCase() ?? "";

/** The first update after index i from another sender, or -1: n jumps there and leaves the ones between unread. */
export function nextSender(items: Reading[], i: number): number {
  const from = items[i] ? addrOf(items[i]) : "";
  return items.findIndex((r, j) => j > i && addrOf(r) !== from);
}

/** The Jump to chips: each sender once, in the order the column shows them, with whether one of theirs is unread. */
export function chips(items: Reading[]): { addr: string; name: string; index: number; unread: boolean }[] {
  const out = new Map<string, { addr: string; name: string; index: number; unread: boolean }>();
  items.forEach((r, index) => {
    const addr = addrOf(r);
    const c = out.get(addr);
    if (c) c.unread ||= r.unread;
    else out.set(addr, { addr, name: senderName(r.from), index, unread: r.unread });
  });
  return [...out.values()];
}

/** The most ids one mark-read call takes, as the API allows. */
export const maxBatch = 100;

/** The updates scrolled past and not yet sent: take gives the next batch, in the order they were passed. */
export class Batch {
  private ids: string[] = [];
  add(id: string) {
    if (!this.ids.includes(id)) this.ids.push(id);
  }
  take(): string[] {
    return this.ids.splice(0, maxBatch);
  }
  get size() {
    return this.ids.length;
  }
}

export const markedText = (n: number) => (n === 1 ? "1 update marked read." : `${n} updates marked read.`);
