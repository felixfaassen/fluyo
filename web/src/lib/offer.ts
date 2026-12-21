// Offered times in a mail's text: the offer links it holds, and the block between the text around it.
// The drawing and the time zones are in offertime.ts, which loads only with the screens that use it.

/** One option link in a mail: the offer's link and the option's number, counted from 1. */
export interface OfferLink {
  link: string;
  n: number;
}

const escape = (s: string) => s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");

/** The offer links in text that point at origin, each offer once, by its first link. */
export function offerLinks(text: string, origin: string): OfferLink[] {
  const out: OfferLink[] = [];
  for (const m of text.matchAll(new RegExp(`${escape(origin)}/t/([a-z2-7]{26})/([0-9]+)`, "g"))) {
    if (!out.some((o) => o.link === m[1])) out.push({ link: m[1], n: Number(m[2]) });
  }
  return out;
}

/** The parts of a mail's text around a block it holds; null when the block is not in it as written. */
export function around(text: string, block: string): { before: string; after: string } | null {
  const i = text.indexOf(block);
  if (i < 0) return null;
  return { before: text.slice(0, i).replace(/\n+$/, ""), after: text.slice(i + block.length).replace(/^\n+/, "") };
}

/** The text of a mail with the block put between before and after, a blank line on each side. */
export function joined(before: string, block: string, after: string): string {
  return [before.replace(/\n+$/, ""), block, after.replace(/^\n+/, "")].filter(Boolean).join("\n\n");
}
