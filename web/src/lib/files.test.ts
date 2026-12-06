import { describe, expect, it } from "vitest";
import type { FilesPage, MailFile } from "./api";
import { fileSize, fill, merge } from "./files";
import { latest } from "./search";

const file = (name: string, messageId = "m1"): MailFile => ({
  blobId: `b-${name}`, name, type: "application/pdf", kind: "pdf", size: 1, messageId, threadId: "t1", from: null, subject: "", receivedAt: "",
});

describe("fileSize", () => {
  it("says bytes, KB and MB", () => {
    expect([1, 512, 96_000, 2_400_000, 12_000_000].map(fileSize)).toEqual(["1 byte", "512 bytes", "96 KB", "2.4 MB", "12 MB"]);
  });
});

describe("merge", () => {
  it("adds only the files the list does not hold yet", () => {
    const a = file("a.pdf");
    expect(merge([a, file("b.pdf")], [file("b.pdf"), file("b.pdf", "m2"), file("c.pdf")]).map((f) => `${f.messageId}/${f.name}`)).toEqual([
      "m1/a.pdf", "m1/b.pdf", "m2/b.pdf", "m1/c.pdf",
    ]);
  });
});

describe("fill", () => {
  it("looks further through pages without files until enough came or the list ends", async () => {
    const pages: Record<string, FilesPage> = {
      "": { files: [], next: "500" },
      "500": { files: [file("a.pdf")], next: "1000" },
      "1000": { files: [file("b.pdf"), file("c.pdf")], next: "1500" },
      "1500": { files: [file("d.pdf")] },
    };
    const seen: string[] = [];
    const run = latest<FilesPage>();
    const next = await fill(run, async (c) => pages[c], "", 3, (fs, n) => seen.push(`${fs.map((f) => f.name).join(",")}>${n}`));
    expect(seen).toEqual([">500", "a.pdf>1000", "b.pdf,c.pdf>1500"]);
    expect(next).toBe("1500");
    expect(await fill(run, async (c) => pages[c], "1500", 3, () => {})).toBe("");
  });

  it("never lets a slow older search add its pages after a newer one started", async () => {
    const run = latest<FilesPage>();
    let answerOld!: (p: FilesPage) => void;
    const shown: string[] = [];
    const old = fill(run, (_, signal) => new Promise<FilesPage>((r, fail) => {
      answerOld = r;
      signal.addEventListener("abort", () => fail(new DOMException("aborted", "AbortError")));
    }), "", 50, (fs) => shown.push(...fs.map((f) => f.name)));
    const fresh = fill(run, async () => ({ files: [file("floorplan.pdf")] }), "", 50, (fs) => shown.push(...fs.map((f) => f.name)));
    answerOld({ files: [file("floor-old.pdf")], next: "500" });
    expect(await old).toBeNull();
    expect(await fresh).toBe("");
    expect(shown).toEqual(["floorplan.pdf"]);
  });
});
