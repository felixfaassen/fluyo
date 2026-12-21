import { expect, test, type Route } from "@playwright/test";
import { server, stub } from "./calendar-stub";

// Contacts (#96): the list by letter with the switcher, the search, one contact with recent mail,
// and adding one.
const json = (route: Route, body: unknown, status = 200) =>
  route.fulfill({ status, contentType: "application/json", body: JSON.stringify(body) });

const names = [
  ["Anouk de Vries", "anouk@devries.nl", "De Vries Bouw"],
  ["Bram Visser", "bram@visser.nl", ""],
  ["Daan Mulder", "daan@bakker.test", "Bakker Advies"],
  ["Emma Jansen", "emma@jansen.nl", "Jansen & Co"],
  ["Femke Hoogland", "femke@bakker.test", "Bakker Advies"],
  ["Lotte Smit", "lotte@smit.nl", ""],
  ["Ruben de Wit", "ruben@dewit.nl", "De Wit Logistiek"],
  ["Sanne Bos", "sanne@bos.nl", ""],
  ["Thijs Kok", "thijs@kok.nl", "Kok Installatie"],
  ["Willem Peters", "willem@peters.nl", ""],
];

test.beforeEach(async ({ page }) => {
  await page.clock.setFixedTime(new Date("2026-12-09T10:45:00"));
  await stub(page, server());
  const items = names.map(([name, email, organization], i) => ({ id: `c${i}`, name, emails: [email], phones: i === 0 ? ["06 1234 5678"] : [], ...(organization ? { organization } : {}) }));
  await page.route("**/api/v1/contacts*", (r) => {
    const url = new URL(r.request().url());
    if (r.request().method() === "POST") {
      const c = { id: `c${items.length}`, ...r.request().postDataJSON() };
      items.push(c);
      return json(r, c, 201);
    }
    const q = (url.searchParams.get("q") ?? "").toLowerCase();
    return json(r, { items: items.filter((c) => !q || [c.name, c.organization ?? "", ...c.emails].some((x) => x.toLowerCase().includes(q))) });
  });
  await page.route("**/api/v1/mail/search?*", (r) =>
    json(r, { items: [{ id: "m1", threadId: "t1", subject: "Offerte verbouwing", preview: "Hierbij de offerte", from: [{ name: "Ruben de Wit", email: "ruben@dewit.nl" }], receivedAt: "2026-12-08T09:00:00Z", unread: false }] }));
});

test("the list, the letter switch and the search", async ({ page }) => {
  await page.goto("/contacts");
  await expect(page.getByRole("heading", { level: 1, name: "Contacts" })).toBeVisible();
  await expect(page.getByTestId("contact-row")).toHaveCount(10);
  await expect(page.getByText("10 people, 2 of them colleagues")).toBeVisible();
  await expect(page.getByTestId("contact").getByRole("heading", { name: "Anouk de Vries" })).toBeVisible();

  // Q–T jumps to Ruben, the first name in it.
  const letters = page.getByRole("navigation", { name: "Jump to a letter" });
  await letters.getByRole("button", { name: "Q–T" }).click();
  await expect(page.getByTestId("contact").getByRole("heading", { name: "Ruben de Wit" })).toBeVisible();
  await expect(letters.getByRole("button", { name: "Q–T" })).toHaveAttribute("aria-current", "true");
  await expect(page.getByTestId("recent-mail")).toContainText("Offerte verbouwing");

  // Searching hides the switcher and narrows the list; Escape clears it.
  const search = page.getByRole("searchbox", { name: "Search contacts" });
  await search.fill("bakker");
  await expect(page.getByTestId("contact-row")).toHaveCount(2);
  await expect(letters).toBeHidden();
  await expect(page.getByText("2 people for “bakker”")).toBeVisible();
  await expect(page.getByTestId("contact-row").first()).toContainText("Colleague");
  await search.press("Escape");
  await expect(page.getByTestId("contact-row")).toHaveCount(10);
  await expect(letters).toBeVisible();
});

test("add a contact", async ({ page }) => {
  await page.goto("/contacts");
  await expect(page.getByTestId("contact-row")).toHaveCount(10);
  await page.getByRole("button", { name: "New contact" }).click();
  const dialog = page.getByTestId("contact-dialog");
  await dialog.getByLabel("Name").fill("Kees Brouwer");
  await dialog.getByLabel("Company").fill("Brouwer Bouw");
  await dialog.getByLabel("Mail addresses, one per line").fill("kees@brouwer.nl");
  await dialog.getByRole("button", { name: "Add contact" }).click();
  await expect(dialog).toBeHidden();
  await expect(page.getByTestId("contact").getByRole("heading", { name: "Kees Brouwer" })).toBeVisible();
  await expect(page.getByTestId("contact-row")).toHaveCount(11);
});
