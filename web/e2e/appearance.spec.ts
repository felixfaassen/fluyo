import { expect, test, type Page } from "@playwright/test";

const ground = (page: Page) => page.evaluate(() => getComputedStyle(document.documentElement).getPropertyValue("--ground").trim());

test.beforeEach(async ({ page }) => {
  await page.route("**/auth/me", (r) => r.fulfill({ contentType: "application/json", body: JSON.stringify({ user: "felix" }) }));
  await page.route("**/api/v1/**", (r) => r.fulfill({ contentType: "application/json", body: JSON.stringify({ items: [] }) }));
});

test("the appearance chosen survives a reload, and System follows the device", async ({ page }) => {
  await page.emulateMedia({ colorScheme: "light" });
  await page.goto("/");
  const button = page.locator("summary[aria-label='Appearance: System']:visible");
  await expect(button).toBeVisible();
  expect(await ground(page)).toBe("#f6f6f3");

  // System follows an emulated change of the device setting, live.
  await page.emulateMedia({ colorScheme: "dark" });
  expect(await ground(page)).toBe("#141817");
  await page.emulateMedia({ colorScheme: "light" });

  // Dark, chosen from the menu, is kept on this device and applied before the app runs.
  await button.click();
  await page.getByRole("menuitemradio", { name: "Dark" }).click();
  await expect(page.locator("html")).toHaveAttribute("data-theme", "dark");
  expect(await ground(page)).toBe("#141817");
  await page.reload();
  await expect(page.locator("html")).toHaveAttribute("data-theme", "dark");
  expect(await ground(page)).toBe("#141817");
  await expect(page.locator("summary[aria-label='Appearance: Dark']:visible")).toBeVisible();

  // Light wins over a dark device; System hands the choice back.
  await page.emulateMedia({ colorScheme: "dark" });
  await page.locator("summary[aria-label='Appearance: Dark']:visible").click();
  await page.getByRole("menuitemradio", { name: "Light" }).click();
  expect(await ground(page)).toBe("#f6f6f3");
  await page.locator("summary[aria-label='Appearance: Light']:visible").click();
  await page.getByRole("menuitemradio", { name: "System" }).click();
  await expect(page.locator("html")).not.toHaveAttribute("data-theme", /.*/);
  expect(await ground(page)).toBe("#141817");
});
