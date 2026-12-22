import { expect, test, type Page, type Route } from "@playwright/test";
import type { Policy } from "../src/lib/api";
import { renderSignature } from "../src/lib/signature";

const json = (route: Route, body: unknown, status = 200) =>
  route.fulfill({ status, contentType: "application/json", body: JSON.stringify(body) });

// A stubbed server for the Admin page: the booking policy and the signature template, both refused
// (403) to anyone but an admin, as the API does.
async function stub(page: Page, admin: boolean) {
  const policy: Policy = { allowed: true, maxAheadDays: 56, minNoticeMinutes: 0, outsideAgents: true };
  const st = { template: "{name}\n{role}, Bakker Advies", policies: [] as Policy[] };
  const sig = () => ({
    template: st.template, name: "", role: "Adviseur mobiliteit", phone: "", accountName: "Noor Bakker", email: "noor@x.test", booking: "",
    signature: renderSignature(st.template, { name: "Noor Bakker", role: "Adviseur mobiliteit", phone: "", email: "noor@x.test" }),
    html: { mode: "" }, signatureHtml: "", admin, addToNew: true, addToReplies: true,
  });
  await page.route("**/auth/me", (r) => json(r, { user: "noor@x.test", admin }));
  await page.route("**/api/v1/mail/**", (r) => json(r, { items: [] }));
  await page.route("**/api/v1/admin/booking/style", (r) => admin ? json(r, { css: "", peopleMayAdd: false, domains: [] }) : json(r, { detail: "only a Fluyo admin" }, 403));
  await page.route("**/api/v1/admin/booking", (r) => {
    if (!admin) return json(r, { detail: "only a Fluyo admin may read or change the settings for everyone" }, 403);
    if (r.request().method() === "PUT") {
      Object.assign(policy, r.request().postDataJSON());
      st.policies.push({ ...policy });
    }
    return json(r, policy);
  });
  await page.route("**/api/v1/settings/signature**", (r) => {
    if (r.request().method() === "GET") return json(r, sig());
    if (!admin) return json(r, { detail: "only a Fluyo admin may change the signature for everyone" }, 403);
    st.template = r.request().postDataJSON().template.trim();
    return json(r, sig());
  });
  return st;
}

test("an admin opens Admin from the sidebar and changes each setting for everyone", async ({ page }) => {
  const st = await stub(page, true);
  await page.goto("/");
  await page.getByRole("navigation", { name: "Mail" }).getByRole("link", { name: "Admin" }).click();
  await expect(page).toHaveURL(/\/admin$/);
  await expect(page.getByRole("heading", { name: "Admin", exact: true })).toBeVisible();
  // The calendar settings wait for their own issue: no controls for them yet.
  await expect(page.getByRole("heading", { name: "Calendar" })).toHaveCount(0);

  await page.getByRole("switch", { name: "People may make a booking link" }).click();
  await expect.poll(() => st.policies.at(-1)?.allowed).toBe(false);
  await expect(page.getByRole("switch", { name: "People may make a booking link" })).toHaveAttribute("aria-checked", "false");
  await page.getByRole("switch", { name: "Outside agents may book through the API" }).click();
  await expect.poll(() => st.policies.at(-1)?.outsideAgents).toBe(false);
  await page.getByLabel("Longest booking window").selectOption({ label: "4 weeks" });
  await expect.poll(() => st.policies.at(-1)?.maxAheadDays).toBe(28);
  await page.getByLabel("Shortest notice").selectOption({ label: "4 hours" });
  await expect.poll(() => st.policies.at(-1)).toEqual({ allowed: false, maxAheadDays: 28, minNoticeMinutes: 240, outsideAgents: false });

  const tpl = page.getByTestId("admin-template");
  await expect(tpl).toHaveValue("{name}\n{role}, Bakker Advies");
  await expect(page.getByTestId("admin-signature-preview")).toHaveText("Noor Bakker\nAdviseur mobiliteit, Bakker Advies");
  await tpl.fill("{name}\n{role}, Bakker Advies\nbakker-advies.nl");
  await expect(page.getByTestId("admin-signature-preview")).toHaveText("Noor Bakker\nAdviseur mobiliteit, Bakker Advies\nbakker-advies.nl");
  await tpl.blur();
  await expect.poll(() => st.template).toBe("{name}\n{role}, Bakker Advies\nbakker-advies.nl");
  await expect(page.getByRole("status").filter({ hasText: "The signature for everyone is saved." })).toBeVisible();

  await page.getByRole("link", { name: "Edit the HTML signature" }).click();
  await expect(page).toHaveURL(/\/admin\/signature$/);
  await expect(page.getByRole("heading", { name: "Signature", exact: true })).toBeVisible();
});

test("the old address of the signature for everyone lands on the Admin page", async ({ page }) => {
  await stub(page, true);
  await page.goto("/settings/signature/everyone");
  await expect(page).toHaveURL(/\/admin#adm-sig$/);
  await expect(page.getByRole("heading", { name: "Signature for everyone" })).toBeVisible();
});

test("a person who is not an admin sees no Admin page", async ({ page }) => {
  await stub(page, false);
  await page.goto("/");
  await expect(page.getByRole("link", { name: "Inbox" }).first()).toBeVisible();
  await expect(page.getByRole("navigation", { name: "Mail" }).getByRole("link", { name: "Admin" })).toHaveCount(0);
  await page.goto("/admin");
  await expect(page.getByRole("heading", { name: "Only an admin can change this" })).toBeVisible();
  await expect(page.getByRole("switch")).toHaveCount(0);
});
