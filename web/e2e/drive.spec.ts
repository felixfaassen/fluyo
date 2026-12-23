import { expect, test, type Page } from "@playwright/test";
import { ago, Drive } from "./drive-stub";

type Tree = { name: string; children?: Tree[]; body?: string };

/** Drops a folder on the list as the browser's directory entries give it, and a loose file beside it when named. */
async function dropFolder(page: Page, tree: Tree, loose?: string) {
  await page.getByTestId("drive-list").evaluate((el, [tree, loose]) => {
    const entry = (n: Tree, at: string): unknown => {
      const fullPath = `${at}/${n.name}`;
      if (!n.children) return { isFile: true, isDirectory: false, name: n.name, fullPath, file: (ok: (f: File) => void) => ok(new File([n.body ?? ""], n.name)) };
      let read = false;
      return {
        isFile: false, isDirectory: true, name: n.name, fullPath,
        createReader: () => ({ readEntries: (ok: (es: unknown[]) => void) => { ok(read ? [] : n.children!.map((c) => entry(c, fullPath))); read = true; } }),
      };
    };
    const items: unknown[] = [{ webkitGetAsEntry: () => entry(tree, "") }];
    const files = [new File([], tree.name)];
    if (loose) {
      items.push({ webkitGetAsEntry: () => ({ isFile: true, isDirectory: false, name: loose, fullPath: `/${loose}` }) });
      files.push(new File(["z"], loose));
    }
    const dataTransfer = { types: ["Files"], items, files, dropEffect: "none" };
    for (const type of ["dragenter", "drop"]) {
      const ev = new Event(type, { bubbles: true, cancelable: true });
      Object.defineProperty(ev, "dataTransfer", { value: dataTransfer });
      el.dispatchEvent(ev);
    }
  }, [tree, loose] as const);
}

async function open(page: Page, path = "/drive") {
  const d = new Drive();
  await d.install(page);
  await page.goto(path);
  return d;
}

test("Drive: All folders lists the top-level folders; the sidebar holds All folders and Your folder", async ({ page }) => {
  await open(page);
  await expect(page.getByRole("heading", { level: 1, name: "All folders" })).toBeVisible();
  const list = page.getByTestId("drive-list");
  await expect(list.getByRole("link")).toHaveText(["Archive", "Projects", "Sales"]);
  await expect(page.getByTestId("upload")).toHaveCount(0);
  const side = page.getByRole("navigation", { name: "Mail" });
  await expect(side.getByRole("link", { name: "All folders" })).toHaveAttribute("aria-current", "page");
  await expect(side.getByRole("link", { name: "Attachments" })).toBeVisible();
  await side.getByRole("link", { name: "Your folder" }).click();
  await expect(page).toHaveURL(/\/drive\/People\/noor%40x\.test$/);
  await expect(page.getByRole("heading", { level: 1, name: "Your folder" })).toBeVisible();
  await expect(page.getByText("Only you", { exact: true })).toBeVisible();
});

test("Drive: a folder shows its groups, a lock and a conflict copy; a click opens the preview", async ({ page }) => {
  await open(page, "/drive/Projects/Havenkwartier");
  await expect(page.getByRole("heading", { level: 1, name: "Havenkwartier" })).toBeVisible();
  await expect(page.getByText("Open to projects")).toBeVisible();
  await expect(page.getByRole("navigation", { name: "Where you are" }).getByRole("link")).toHaveText(["Drive", "Projects"]);
  const names = page.getByTestId("drive-list").locator("a.name");
  await expect(names).toHaveText(["Drawings", "facade.png", "notes.txt", "offer-havenkwartier (conflict ben@x.test 2026-12-22 10.31 UTC).docx", "offer-havenkwartier.docx", "site-plan.pdf"]);
  await expect(page.getByText("daan has it open")).toBeVisible();
  await expect(page.getByTestId("conflict-banner")).toContainText("A conflict copy of offer-havenkwartier.docx");

  await names.filter({ hasText: /^notes\.txt$/ }).click();
  await expect(page.getByTestId("text-preview")).toContainText("The quay wall goes first.");
  await page.keyboard.press("Escape");
  // An Office file opens as its kind is set to (documents.spec.ts); Preview in its ⋯ menu shows it here.
  const offerRow = page.getByTestId("drive-row").filter({ has: page.locator("a.name", { hasText: /^offer-havenkwartier\.docx$/ }) });
  await offerRow.locator("summary").click();
  await offerRow.getByRole("menuitem", { name: "Preview" }).click();
  const pv = page.getByTestId("drive-preview");
  await expect(pv.getByTestId("open-in-office")).toHaveText("Open in Word");
  await expect(pv.getByTestId("open-in-office")).toHaveAttribute("href", /^ms-word:ofe\|u\|http:\/\/[^/]+\/dav\/drive\/Projects\/Havenkwartier\/offer-havenkwartier\.docx$/);
  await expect(pv).toContainText("Daan has it open");
  await page.getByRole("dialog").getByRole("button", { name: "Close the preview" }).click();
  await expect(pv).toHaveCount(0);

  await names.filter({ hasText: "Drawings" }).click();
  await expect(page).toHaveURL(/\/drive\/Projects\/Havenkwartier\/Drawings$/);
  await expect(page.getByText("Nothing in Drawings yet")).toBeVisible();
  await expect(page.getByRole("button", { name: "Upload files" })).toBeVisible();
});

test("Drive: a new folder and a rename happen in place; ↵ saves and Esc stops", async ({ page }) => {
  const d = await open(page, "/drive/Projects/Havenkwartier");
  await page.getByTestId("new-folder").click();
  await page.getByTestId("drive-edit").fill("Permits");
  await page.getByTestId("drive-edit").press("Enter");
  await expect(page.getByTestId("drive-list").locator("a.name").first()).toHaveText("Drawings");
  await expect(page.getByTestId("drive-list").locator("a.name", { hasText: "Permits" })).toBeVisible();
  expect(d.requests).toContain("MKCOL /Projects/Havenkwartier/Permits");

  await page.getByTestId("new-folder").click();
  await page.getByTestId("drive-edit").fill("Drawings");
  await page.getByTestId("drive-edit").press("Enter");
  await expect(page.getByRole("alert")).toHaveText("Something by that name is already there. Pick another name.");
  await page.getByTestId("drive-edit").press("Escape");
  await expect(page.getByTestId("drive-edit")).toHaveCount(0);

  await page.getByLabel("More for site-plan.pdf").click();
  await page.getByRole("menuitem", { name: "Rename" }).click();
  await expect(page.getByTestId("drive-edit")).toBeFocused();
  await page.getByTestId("drive-edit").fill("site-plan-v2.pdf");
  await page.getByTestId("drive-edit").press("Enter");
  await expect(page.getByTestId("drive-list").locator("a.name", { hasText: "site-plan-v2.pdf" })).toBeVisible();
  expect(d.requests).toContain("MOVE /Projects/Havenkwartier/site-plan.pdf");
});

test("Drive: Move says who gains and loses access, and Undo brings the file back", async ({ page }) => {
  const d = await open(page, "/drive/Projects/Havenkwartier");
  await page.getByRole("checkbox", { name: "Select site-plan.pdf" }).check();
  await expect(page.getByTestId("drive-selection")).toContainText("1 selected");
  await page.getByTestId("drive-selection").getByRole("button", { name: "Move" }).click();
  const dlg = page.getByTestId("move-dialog");
  await expect(dlg.getByRole("heading", { name: "Move site-plan.pdf" })).toBeVisible();
  await dlg.getByRole("button", { name: "Sales", exact: true }).click();
  await expect(dlg.getByRole("status")).toHaveText("In Sales they are open to the sales group instead of projects.");
  await dlg.getByRole("button", { name: "Archive", exact: true }).click();
  await expect(dlg.getByRole("status")).toContainText("You can only read in Archive.");
  await expect(dlg.getByTestId("move-confirm")).toBeDisabled();
  await dlg.getByRole("button", { name: "Sales", exact: true }).click();
  await dlg.getByTestId("move-confirm").click();
  await expect(page.getByTestId("drive-list").locator("a.name", { hasText: "site-plan.pdf" })).toHaveCount(0);
  expect(d.nodes.has("/Sales/site-plan.pdf")).toBe(true);
  await page.getByRole("button", { name: "Undo" }).click();
  await expect(page.getByTestId("drive-list").locator("a.name", { hasText: "site-plan.pdf" })).toBeVisible();
});

test("Drive: Delete asks first and names who loses the file; the conflict copy goes from its banner", async ({ page }) => {
  const d = await open(page, "/drive/Projects/Havenkwartier");
  await page.getByLabel("More for Drawings").click();
  await page.getByRole("menuitem", { name: "Delete" }).click();
  const dlg = page.getByRole("alertdialog");
  await expect(dlg).toContainText("disappear for everyone in projects");
  await dlg.getByRole("button", { name: "Keep it" }).click();
  expect(d.nodes.has("/Projects/Havenkwartier/Drawings")).toBe(true);

  await page.getByTestId("conflict-banner").getByRole("button", { name: "Delete the copy" }).click();
  await page.getByRole("alertdialog").getByRole("button", { name: "Delete" }).click();
  await expect(page.getByTestId("conflict-banner")).toHaveCount(0);
  expect([...d.nodes.keys()].some((k) => k.includes("(conflict"))).toBe(false);
});

test("Drive: Upload sends a large file in parts and shows it in the tray and the list", async ({ page }) => {
  const d = await open(page, "/drive/Projects/Havenkwartier");
  const big = 9 * 1024 * 1024;
  // The files are made in the page: a 9 MiB file goes in two parts, an empty one with one WebDAV PUT.
  await page.getByTestId("upload-input").evaluate((input: HTMLInputElement, n) => {
    const t = new DataTransfer();
    t.items.add(new File([new Uint8Array(n)], "survey.zip"));
    t.items.add(new File([], "empty.txt"));
    input.files = t.files;
    input.dispatchEvent(new Event("change", { bubbles: true }));
  }, big);
  const tray = page.getByTestId("upload-tray");
  await expect(tray.getByRole("status")).toHaveText("Uploaded 2 files to Havenkwartier");
  await expect(page.getByTestId("drive-list").locator(".chip.new")).toHaveCount(2);
  expect(d.requests.filter((r) => r.startsWith("part /Projects/Havenkwartier/survey.zip"))).toEqual(["part /Projects/Havenkwartier/survey.zip 0", `part /Projects/Havenkwartier/survey.zip ${8 * 1024 * 1024}`]);
  expect(d.requests).toContain("PUT /Projects/Havenkwartier/empty.txt");
  expect(d.nodes.get("/Projects/Havenkwartier/survey.zip")?.size).toBe(big);
});

test("Drive: each upload lands in the folder it was dropped in, while an earlier one still runs", async ({ page }) => {
  const d = await open(page, "/drive/Projects/Havenkwartier");
  let release = () => {};
  d.hold = new Promise((done) => (release = done));
  const pick = (names: string[]) =>
    page.getByTestId("upload-input").evaluate((input: HTMLInputElement, ns) => {
      const t = new DataTransfer();
      for (const n of ns) t.items.add(new File(["x"], n));
      input.files = t.files;
      input.dispatchEvent(new Event("change", { bubbles: true }));
    }, names);
  await pick(["a.txt", "b.txt"]);
  await expect(page.getByTestId("upload-tray").getByRole("status")).toHaveText("Uploading 2 files to Havenkwartier");
  await page.getByRole("navigation", { name: "Where you are" }).getByRole("link", { name: "Drive" }).click();
  await page.getByTestId("drive-list").locator("a.name", { hasText: "Sales" }).click();
  await expect(page.getByRole("heading", { level: 1, name: "Sales" })).toBeVisible();
  await pick(["c.txt"]);
  await expect(page.getByTestId("upload-tray").getByRole("status")).toHaveText("Uploading 3 files to 2 folders");
  release();
  d.hold = null;
  await expect(page.getByTestId("upload-tray").getByRole("status")).toHaveText("Uploaded 3 files to 2 folders");
  expect([...d.nodes.keys()].filter((k) => /\/[abc]\.txt$/.test(k)).sort()).toEqual(["/Projects/Havenkwartier/a.txt", "/Projects/Havenkwartier/b.txt", "/Sales/c.txt"]);
  await expect(page.getByTestId("drive-list").locator("a.name", { hasText: "c.txt" })).toBeVisible();
  await expect(page.getByTestId("drive-list").locator("a.name", { hasText: "a.txt" })).toHaveCount(0);
});

test("Drive: Undo with z from another folder puts the items back where they came from", async ({ page }) => {
  const d = await open(page, "/drive/Projects/Havenkwartier");
  await page.getByRole("checkbox", { name: "Select site-plan.pdf" }).check();
  await page.getByTestId("drive-selection").getByRole("button", { name: "Move" }).click();
  await page.getByTestId("move-dialog").getByRole("button", { name: "Sales", exact: true }).click();
  await page.getByTestId("move-confirm").click();
  await expect(page.getByTestId("drive-list").locator("a.name", { hasText: "site-plan.pdf" })).toHaveCount(0);
  await page.getByRole("navigation", { name: "Where you are" }).getByRole("link", { name: "Drive" }).click();
  await page.getByTestId("drive-list").locator("a.name", { hasText: "Archive" }).click();
  await expect(page.getByRole("heading", { level: 1, name: "Archive" })).toBeVisible();
  await page.locator("body").press("z");
  await expect(page.getByRole("status").filter({ hasText: "back in" })).toHaveText(/site-plan\.pdf back in Projects › Havenkwartier/);
  expect(d.nodes.has("/Projects/Havenkwartier/site-plan.pdf")).toBe(true);
  expect(d.nodes.has("/Sales/site-plan.pdf")).toBe(false);
  expect(d.nodes.has("/Archive/site-plan.pdf")).toBe(false);
});

test("Drive: dragging files over the list shows where they go", async ({ page }) => {
  await open(page, "/drive/Projects/Havenkwartier");
  const dt = await page.evaluateHandle(() => {
    const t = new DataTransfer();
    t.items.add(new File(["a"], "a.txt"));
    return t;
  });
  await page.getByTestId("drive-list").dispatchEvent("dragenter", { dataTransfer: dt });
  await expect(page.getByTestId("drop-overlay")).toContainText("Drop to upload 1 files to Havenkwartier");
});

test("Drive: a folder of 10,000 files draws only the rows near the screen and scrolls through all of them", async ({ page }) => {
  const d = new Drive();
  d.dir("/Projects/Scans", 10);
  for (let i = 1; i <= 10_000; i++) d.file(`/Projects/Scans/scan-${String(i).padStart(5, "0")}.pdf`, 120_000, i);
  await d.install(page);
  await page.goto("/drive/Projects/Scans");
  await expect(page.getByText("10,000 items").first()).toBeVisible();
  const rows = page.getByTestId("drive-row");
  await expect(rows.first()).toContainText("scan-00001.pdf");
  expect(await rows.count()).toBeLessThan(200);
  const t0 = Date.now();
  await expect(async () => {
    await page.evaluate(() => window.scrollTo(0, document.body.scrollHeight));
    await expect(page.getByTestId("drive-list").locator("a.name", { hasText: "scan-10000.pdf" })).toBeInViewport({ timeout: 200 });
  }).toPass({ timeout: 2000 });
  expect(Date.now() - t0).toBeLessThan(2000);
  expect(await rows.count()).toBeLessThan(200);
  await expect(page.getByTestId("drive-range")).toContainText(/to scan-\d+\.pdf of 10,000\./);
});

test("Drive: the states — a folder closed to you, a missing folder, an error with Try again", async ({ page }) => {
  await open(page, "/drive/Closed");
  await expect(page.getByRole("heading", { name: "Closed is closed to you" })).toBeVisible();
  await expect(page.getByRole("link", { name: "Go to your own folder" })).toHaveAttribute("href", "/drive/People/noor%40x.test");
  await page.goto("/drive/Gone");
  await expect(page.getByRole("heading", { name: "Gone is not there" })).toBeVisible();
  await page.goto("/drive/Broken");
  await expect(page.getByRole("heading", { name: "Broken did not load" })).toBeVisible();
  await expect(page.getByRole("button", { name: "Try again" })).toBeVisible();
});

test("Drive: the preview opens as a lightbox, steps with the arrows, goes full screen with F and closes with Esc or outside", async ({ page }) => {
  await open(page, "/drive/Projects/Havenkwartier");
  const names = page.getByTestId("drive-list").locator("a.name");
  await names.filter({ hasText: /^notes\.txt$/ }).click();
  const lb = page.getByRole("dialog");
  await expect(lb.getByRole("heading", { name: "notes.txt" })).toBeVisible();
  await expect(lb).toContainText("2 of 5 in Projects › Havenkwartier");
  await expect(page.getByTestId("text-preview")).toContainText("The quay wall goes first.");

  await page.keyboard.press("ArrowRight");
  await expect(lb.getByRole("heading")).toHaveText("offer-havenkwartier (conflict ben@x.test 2026-12-22 10.31 UTC).docx");
  await page.keyboard.press("ArrowLeft");
  await page.keyboard.press("ArrowLeft");
  await expect(lb.getByRole("heading")).toHaveText("facade.png");
  await lb.getByRole("button", { name: "Next file" }).click();
  await expect(lb.getByRole("heading")).toHaveText("notes.txt");

  await page.keyboard.press("f");
  await expect(lb).toHaveAttribute("data-full", "");
  await expect(lb.getByTestId("lightbox-full")).toHaveAttribute("aria-pressed", "true");
  const box = await lb.boundingBox();
  expect(box?.width).toBe(page.viewportSize()?.width);
  await lb.getByTestId("lightbox-full").click();
  await expect(lb).not.toHaveAttribute("data-full", "");

  // Tab stays inside: the page behind is inert while the lightbox is open.
  const inside = () => page.evaluate(() => !!document.activeElement?.closest("[role=dialog]"));
  for (let i = 0; i < 8; i++) {
    await page.keyboard.press("Tab");
    expect(await inside()).toBe(true);
  }
  await page.keyboard.press("Shift+Tab");
  expect(await inside()).toBe(true);
  expect(await page.getByTestId("drive-list").evaluate((el) => !!el.closest("[inert]"))).toBe(true);

  await page.keyboard.press("Escape");
  await expect(lb).toHaveCount(0);
  await expect(names.filter({ hasText: /^notes\.txt$/ })).toBeFocused();
  expect(await page.getByTestId("drive-list").evaluate((el) => !!el.closest("[inert]"))).toBe(false);

  // Opened from the More menu and stepped on, it gives focus to the row of the file shown last.
  await page.getByLabel("More for notes.txt").click();
  await page.getByRole("menuitem", { name: "Preview" }).click();
  await page.keyboard.press("ArrowRight");
  await expect(lb.getByRole("heading")).toHaveText(/^offer-havenkwartier \(conflict/);
  await page.keyboard.press("Escape");
  await expect(names.filter({ hasText: /^offer-havenkwartier \(conflict/ })).toBeFocused();

  await names.filter({ hasText: /^facade\.png$/ }).click();
  await page.getByTestId("drive-lightbox").click({ position: { x: 5, y: 5 } });
  await expect(page.getByRole("dialog")).toHaveCount(0);
});

test("Drive: a dropped folder makes its tree in the folder and uploads its files, with one row in the tray", async ({ page }) => {
  const d = await open(page, "/drive/Projects/Havenkwartier");
  await expect(page.getByTestId("drive-list")).toBeVisible();
  // A drop of the folder Permits with a subfolder, an empty folder and a file beside it, as the browser's directory entries give it.
  await dropFolder(page, { name: "Permits", children: [{ name: "2027", children: [{ name: "plan.txt", body: "plan" }] }, { name: "empty", children: [] }, { name: "a.txt", body: "aa" }] }, "loose.txt");
  const tray = page.getByTestId("upload-tray");
  await expect(tray.getByRole("status")).toHaveText("Uploaded 1 file and 1 folder to Havenkwartier");
  await expect(tray).toContainText("Permits");
  for (const p of ["/Permits", "/Permits/2027", "/Permits/empty"]) expect(d.nodes.get("/Projects/Havenkwartier" + p)?.dir).toBe(true);
  expect(d.nodes.get("/Projects/Havenkwartier/Permits/2027/plan.txt")?.size).toBe(4);
  expect(d.nodes.get("/Projects/Havenkwartier/Permits/a.txt")?.size).toBe(2);
  expect(d.nodes.has("/Projects/Havenkwartier/loose.txt")).toBe(true);
  await expect(page.getByTestId("drive-list").locator(".row", { hasText: "Permits" }).locator(".chip.new")).toBeVisible();
});

test("Drive: Upload folder takes a picked folder into the current folder, onto a folder by that name as onto a file", async ({ page }) => {
  const d = await open(page, "/drive/Projects/Havenkwartier");
  // The folder Drawings with Facades/north.txt (5 bytes) and index.txt (3 bytes).
  await page.getByTestId("upload-folder-input").setInputFiles("e2e/fixtures/Drawings");
  await expect(page.getByTestId("upload-tray").getByRole("status")).toHaveText("Uploaded 1 folder to Havenkwartier");
  // Drawings was there: its tree is used as it is, and the files go in.
  expect(d.requests).toContain("MKCOL /Projects/Havenkwartier/Drawings");
  expect(d.nodes.get("/Projects/Havenkwartier/Drawings/Facades/north.txt")?.size).toBe(5);
  expect(d.nodes.get("/Projects/Havenkwartier/Drawings/index.txt")?.size).toBe(3);
});

test("Drive: a folder goes after a confirmation that counts what is in it, and stays while a file in it is open", async ({ page }) => {
  const d = new Drive();
  d.dir("/Projects/Havenkwartier/Drawings/Old");
  d.file("/Projects/Havenkwartier/Drawings/Old/v1.pdf", 10);
  d.file("/Projects/Havenkwartier/Drawings/plan.pdf", 10);
  d.dir("/Projects/Havenkwartier/Permits");
  d.file("/Projects/Havenkwartier/Permits/permit.docx", 10, 5, { lockedBy: "daan@x.test", lockedSince: ago(5) });
  await d.install(page);
  await page.goto("/drive/Projects/Havenkwartier");

  await page.getByLabel("More for Drawings").click();
  await page.getByRole("menuitem", { name: "Delete" }).click();
  const dlg = page.getByRole("alertdialog");
  await expect(dlg).toContainText("Drawings, with the 3 items in it, disappear for everyone in projects");
  // The shared modal helper: Tab wraps between Delete and Keep it.
  for (let i = 0; i < 3; i++) {
    await page.keyboard.press("Tab");
    expect(await page.evaluate(() => !!document.activeElement?.closest("[role=alertdialog]"))).toBe(true);
  }
  await dlg.getByRole("button", { name: "Delete" }).click();
  await expect(page.getByRole("status").filter({ hasText: "Deleted Drawings." })).toBeVisible();
  expect([...d.nodes.keys()].some((k) => k.startsWith("/Projects/Havenkwartier/Drawings"))).toBe(false);

  await page.getByLabel("More for Permits").click();
  await page.getByRole("menuitem", { name: "Delete" }).click();
  await expect(page.getByRole("alertdialog")).toContainText("Permits, with the 1 item in it,");
  await page.getByRole("alertdialog").getByRole("button", { name: "Delete" }).click();
  await expect(page.getByRole("status").filter({ hasText: "Permits stays" })).toContainText("Permits stays: Daan has permit.docx open in it. Delete the folder once that file is closed.");
  expect(d.nodes.has("/Projects/Havenkwartier/Permits/permit.docx")).toBe(true);
  await expect(page.getByTestId("drive-list").locator("a.name", { hasText: "Permits" })).toBeVisible();
});

test("Drive: a folder upload carries on past a file the drive refuses, and stops when a file is in the way of a folder", async ({ page }) => {
  const d = await open(page, "/drive/Projects/Havenkwartier");
  await expect(page.getByTestId("drive-list")).toBeVisible();
  await dropFolder(page, { name: "Survey", children: [{ name: "What now?.pdf", body: "q" }, { name: "Notes 10:00.txt", body: "n" }, { name: "north.txt", body: "north" }] });
  const tray = page.getByTestId("upload-tray");
  await expect(tray).toContainText("1 of 3 files in");
  await expect(tray).toContainText("2 of 3 files did not go in: What now?.pdf, Notes 10:00.txt");
  expect(d.nodes.get("/Projects/Havenkwartier/Survey/north.txt")?.size).toBe(5);

  d.file("/Projects/Havenkwartier/Permits", 10);
  await dropFolder(page, { name: "Permits", children: [{ name: "a.txt", body: "a" }] });
  await expect(tray).toContainText("A file named Permits is already in Havenkwartier, so the folder can't be made there.");
  expect(d.requests.some((r) => r.startsWith("part /Projects/Havenkwartier/Permits/"))).toBe(false);
});

test.describe("on a phone", () => {
  test.use({ viewport: { width: 390, height: 844 }, hasTouch: true });

  test("Drive: a swipe across the lightbox steps through the files; a vertical move and a text file do not", async ({ page }) => {
    await open(page, "/drive/Projects/Havenkwartier");
    await page.getByTestId("drive-list").locator("a.name", { hasText: /^facade\.png$/ }).click();
    const lb = page.getByRole("dialog");
    await expect(lb.getByRole("heading")).toHaveText("facade.png");
    const swipe = (dx: number, dy: number) =>
      page.getByTestId("lightbox-stage").evaluate((el, [dx, dy]) => {
        const at = (type: string, x: number, y: number) => el.dispatchEvent(new PointerEvent(type, { pointerType: "touch", clientX: x, clientY: y, bubbles: true }));
        at("pointerdown", 200, 300);
        at("pointerup", 200 + dx, 300 + dy);
      }, [dx, dy] as const);
    await swipe(-120, 10);
    await expect(lb.getByRole("heading")).toHaveText("notes.txt");
    // On the text the swipe is the text's own.
    await page.getByTestId("text-preview").evaluate((el) => {
      el.dispatchEvent(new PointerEvent("pointerdown", { pointerType: "touch", clientX: 300, clientY: 300, bubbles: true }));
      el.dispatchEvent(new PointerEvent("pointerup", { pointerType: "touch", clientX: 100, clientY: 300, bubbles: true }));
    });
    await expect(lb.getByRole("heading")).toHaveText("notes.txt");
    await swipe(120, -5);
    await expect(lb.getByRole("heading")).toHaveText("facade.png");
    await swipe(-60, 140);
    await expect(lb.getByRole("heading")).toHaveText("facade.png");
  });
});
