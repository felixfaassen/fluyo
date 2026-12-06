// Files: the type chips, a file's size in words, and loading pages until there is enough to show.

import type { FileKind, FilesPage, MailFile } from "./api";

/** The type chips, after All. */
export const kinds: { key: FileKind; label: string; tile: string }[] = [
  { key: "pdf", label: "PDFs", tile: "PDF" },
  { key: "image", label: "Images", tile: "IMG" },
  { key: "sheet", label: "Spreadsheets", tile: "XLS" },
  { key: "doc", label: "Documents", tile: "DOC" },
  { key: "other", label: "Other", tile: "FILE" },
];

/** 2.4 MB, 96 KB, 512 bytes. */
export function fileSize(n: number): string {
  if (n < 1000) return n === 1 ? "1 byte" : `${n} bytes`;
  if (n < 1e6) return `${Math.round(n / 1000)} KB`;
  return `${(n / 1e6).toFixed(n < 1e7 ? 1 : 0)} MB`;
}

/** A file's row: the same file can come with several messages, and one message can hold the same blob twice. */
export const rowId = (f: MailFile, i = 0) => `${f.messageId}/${f.blobId}/${i}`;

/** list with the files of more after it, without the ones it holds already (new mail shifts the pages). */
export function merge(list: MailFile[], more: MailFile[]): MailFile[] {
  const seen = new Set(list.map((f) => `${f.messageId}/${f.blobId}/${f.name}`));
  return [...list, ...more.filter((f) => !seen.has(`${f.messageId}/${f.blobId}/${f.name}`))];
}

/**
 * Loads pages from cursor until want files came or the list ends: a filtered page may hold none
 * while the server looks further. Each page goes through run, one load at a time per field, so a
 * newer load ends this one: then it returns null and onpage never sees an older answer.
 */
export async function fill(
  run: (task: (signal: AbortSignal) => Promise<FilesPage>, onslow?: () => void) => Promise<FilesPage | undefined>,
  page: (cursor: string, signal: AbortSignal) => Promise<FilesPage>,
  cursor: string,
  want: number,
  onpage: (files: MailFile[], next: string) => void,
): Promise<string | null> {
  let got = 0;
  do {
    const p = await run((signal) => page(cursor, signal));
    if (!p) return null;
    cursor = p.next ?? "";
    got += p.files?.length ?? 0;
    onpage(p.files ?? [], cursor);
  } while (cursor && got < want);
  return cursor;
}
