import { expect, test, type Page } from "@playwright/test";
import { Drive, me } from "./drive-stub";

// Drive canvas row 2: the versions of a file beside the list, restore as the newest version, and the
// states: a locked file, a folder you may only read, a deleted file brought back.

async function open(page: Page, path = "/drive/Projects/Havenkwartier") {
  const d = new Drive();
  await d.install(page);
  await page.goto(path);
  return d;
}
const name = (page: Page, n: string) => page.getByTestId("drive-list").locator("a.name", { hasText: new RegExp(`^${n.replace(/[.()]/g, "\\$&")}$`) });

test("Versions: newest first with who saved it, when and its size; Download each; older ones on request", async ({ page }) => {
  await open(page);
  await name(page, "site-plan.pdf").click();
  await page.getByTestId("drive-preview").getByTestId("open-versions").click();
  const vr = page.getByTestId("drive-versions");
  await expect(vr.getByRole("heading", { name: "site-plan.pdf" })).toBeVisible();
  await expect(vr).toContainText("Every save keeps a version, also from Word and mounted drives. They stay for a year, at most 100 for each file.");
  const rows = vr.getByTestId("version");
  await expect(rows).toHaveCount(6);
  await expect(rows.first()).toContainText(/^FH Today, \d\d:\d\dCurrent Femke Hoogland · 2\.4 MB\s*$/);
  await expect(rows.first().getByRole("button", { name: /^Restore/ })).toHaveCount(0);
  await expect(rows.nth(2)).toContainText("Daan Mulder · 2.3 MB");
  await expect(rows.nth(1).getByRole("link", { name: /^Download the version of/ })).toHaveAttribute("href", "/api/v1/drive/versions/1006?path=%2FProjects%2FHavenkwartier%2Fsite-plan.pdf");
  await vr.getByRole("button", { name: "Show 2 older versions" }).click();
  await expect(rows).toHaveCount(8);
  await expect(rows.last()).toContainText("Noor · 2.0 MB");
  // A click on the file's row turns the panel back to the preview.
  await name(page, "site-plan.pdf").click();
  await expect(page.getByTestId("drive-preview")).toBeVisible();
  await expect(vr).toHaveCount(0);
});

test("Versions: Restore asks first, then puts the version on top as the newest and keeps every other", async ({ page }) => {
  const d = await open(page);
  await name(page, "site-plan.pdf").click();
  await page.getByTestId("open-versions").click();
  const vr = page.getByTestId("drive-versions");
  const rows = vr.getByTestId("version");
  await rows.nth(3).getByRole("button", { name: /^Restore/ }).click();
  const dlg = page.getByRole("alertdialog");
  await expect(dlg.getByRole("heading")).toHaveText("Restore this version?");
  await expect(dlg).toContainText(/The version of \w+day \d+ \w+, \d\d:\d\d becomes the newest version of site-plan\.pdf\. Today’s version stays in the list, so nothing is lost\./);
  await expect(dlg.getByTestId("restore-version")).toContainText("Femke Hoogland · 2.2 MB");
  await dlg.getByRole("button", { name: "Cancel" }).click();
  await expect(dlg).toHaveCount(0);
  expect(d.requests.filter((r) => r.startsWith("restore"))).toEqual([]);

  await rows.nth(3).getByRole("button", { name: /^Restore/ }).click();
  await page.getByRole("alertdialog").getByRole("button", { name: "Restore" }).click();
  await expect(page.getByRole("status").filter({ hasText: "Restored" })).toHaveText(/^Restored the version of \d+ \w+, \d\d:\d\d\.\s*$/);
  expect(d.requests).toContain("restore /Projects/Havenkwartier/site-plan.pdf 1004");
  await expect(rows.first()).toContainText(/Current · restored from \d+ \w+, \d\d:\d\d/);
  await expect(rows.first()).toContainText("Noor · 2.2 MB");
  expect(d.versions.get("/Projects/Havenkwartier/site-plan.pdf")).toHaveLength(9);
  await expect(vr.getByRole("button", { name: "Show 3 older versions" })).toBeVisible();
});

test("Versions: a locked file and a folder you may only read keep Download and explain why Restore is gone", async ({ page }) => {
  await open(page);
  const row = page.getByTestId("drive-row").filter({ has: page.locator("a.name", { hasText: /^offer-havenkwartier\.docx$/ }) });
  await row.locator("summary").click();
  await row.getByRole("menuitem", { name: "Versions" }).click();
  const vr = page.getByTestId("drive-versions");
  await expect(vr.getByTestId("versions-locked")).toContainText("Daan has it open You can download a version now. Restore one once Daan has closed the file");
  await expect(vr.getByTestId("version")).toHaveCount(2);
  await expect(vr.getByRole("button", { name: /^Restore/ })).toHaveCount(0);
  await expect(vr.getByRole("link", { name: /^Download the version of/ })).toHaveCount(1);

  // Your own lock (the file open in Word on your computer) speaks to you.
  const d = new Drive();
  d.nodes.get("/Projects/Havenkwartier/offer-havenkwartier.docx")!.lockedBy = me;
  await d.install(page);
  await page.goto("/drive/Projects/Havenkwartier");
  await row.locator("summary").click();
  await row.getByRole("menuitem", { name: "Versions" }).click();
  await expect(vr.getByTestId("versions-locked")).toHaveText("You have it open in a program You can download a version now. Close the file, then restore one.");
  await expect(vr.getByRole("button", { name: /^Restore/ })).toHaveCount(0);

  await page.goto("/drive/Archive");
  await name(page, "handbook-2026.pdf").click();
  await page.getByTestId("open-versions").click();
  await expect(vr.getByTestId("versions-read-only")).toHaveText("You may read Archive but not change it, so you can download a version but not restore one.");
  await expect(vr.getByRole("button", { name: /^Restore/ })).toHaveCount(0);
  await expect(vr.getByRole("link", { name: /^Download the version of/ })).toHaveCount(1);
  // A version kept before the drive noted who saved it shows its time and size alone.
  await expect(vr.getByTestId("version").first()).toContainText(/Current 640 KB\s*$/);
});

test("Versions: a file deleted while its versions are open comes back with the version restored", async ({ page }) => {
  const d = await open(page);
  await name(page, "notes.txt").click();
  await page.getByTestId("open-versions").click();
  const vr = page.getByTestId("drive-versions");
  await expect(vr.getByTestId("version")).toHaveCount(2);
  d.nodes.delete("/Projects/Havenkwartier/notes.txt");
  await vr.getByTestId("version").nth(1).getByRole("button", { name: /^Restore/ }).click();
  await page.getByRole("alertdialog").getByRole("button", { name: "Restore" }).click();
  await expect(page.getByRole("status").filter({ hasText: "Brought back" })).toHaveText(/^Brought back notes\.txt with the version of \d+ \w+, \d\d:\d\d\.\s*$/);
  expect(d.nodes.has("/Projects/Havenkwartier/notes.txt")).toBe(true);
  await expect(name(page, "notes.txt")).toBeVisible();
  await expect(vr.getByTestId("version")).toHaveCount(3);
});

test("Versions on a phone: the panel opens below the list and comes into view", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  const d = new Drive();
  for (let i = 1; i <= 20; i++) d.file(`/Projects/Havenkwartier/a-note-${String(i).padStart(2, "0")}.txt`, 2_000, i);
  await d.install(page);
  await page.goto("/drive/Projects/Havenkwartier");
  const row = page.getByTestId("drive-row").filter({ has: page.locator("a.name", { hasText: /^a-note-01\.txt$/ }) });
  await row.locator("summary").click();
  await row.getByRole("menuitem", { name: "Versions" }).click();
  await expect(page.getByTestId("drive-versions").getByRole("heading", { name: "a-note-01.txt" })).toBeInViewport();
});
