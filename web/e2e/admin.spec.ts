import { expect, test, type Page, type Route } from "@playwright/test";
import type { OrgCalendar, Policy } from "../src/lib/api";
import { renderSignature } from "../src/lib/signature";

const json = (route: Route, body: unknown, status = 200) =>
  route.fulfill({ status, contentType: "application/json", body: JSON.stringify(body) });

// A stubbed server for the Admin page: the calendar settings, the booking policy and the signature
// template, all refused (403) to anyone but an admin, as the API does. groups: false is an instance
// whose install made no groups yet (409).
async function stub(page: Page, admin: boolean, groups = true) {
  const policy: Policy = { allowed: true, maxAheadDays: 56, minNoticeMinutes: 0, outsideAgents: true };
  const st = { template: "{name}\n{role}, Bakker Advies", policies: [] as Policy[], colleagues: [] as string[], made: [] as string[], shared: [] as { id: string; shared: boolean }[] };
  const org: OrgCalendar = {
    colleagues: "details", applied: 6, atLimit: 1,
    calendars: [{ id: "cal1.a", name: "Office closures", shared: true }, { id: "cal1.b", name: "Board meetings", shared: false }],
    rooms: [{ id: "r1", name: "Room Maas", email: "maas@x.test" }],
  };
  await page.route("**/api/v1/admin/calendar**", (r) => {
    if (!admin) return json(r, { detail: "only a Fluyo admin" }, 403);
    if (!groups) return json(r, { detail: "this instance has no groups for everyone yet" }, 409);
    const req = r.request();
    if (req.method() === "PUT") {
      org.colleagues = req.postDataJSON().colleagues;
      st.colleagues.push(org.colleagues);
      org.applied = 1;
    } else if (req.method() === "POST") {
      const c = { id: `cal1.n${st.made.length}`, name: req.postDataJSON().name, shared: true };
      st.made.push(c.name);
      org.calendars = [...(org.calendars ?? []), c];
      return json(r, c, 201);
    } else if (req.method() === "PATCH") {
      const id = decodeURIComponent(new URL(req.url()).pathname.split("/").at(-1) ?? "");
      const c = org.calendars?.find((x) => x.id === id);
      if (!c) return json(r, { detail: "not found" }, 404);
      c.shared = req.postDataJSON().shared;
      st.shared.push({ id, shared: c.shared });
      return json(r, c);
    }
    return json(r, org);
  });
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

test("an admin sets what colleagues see, and makes and switches the calendars shared with everyone", async ({ page }) => {
  const st = await stub(page, true);
  await page.goto("/admin");
  await page.getByRole("navigation", { name: "On this page" }).getByRole("link", { name: "Calendar" }).click();
  await expect(page).toHaveURL(/\/admin#adm-cal$/);
  const cal = page.getByTestId("org-calendar");
  await expect(cal.getByRole("heading", { name: "Calendar" })).toBeVisible();
  await expect(cal.getByRole("radio", { name: /Titles, times and places/ })).toBeChecked();
  await expect(page.getByTestId("org-calendar-counts")).toContainText("6 people have this setting now.");
  await expect(page.getByTestId("org-calendar-counts")).toContainText("1 person already shares their calendar with as many people as the mail server allows");

  await cal.getByRole("radio", { name: /Only free and busy/ }).check();
  await expect.poll(() => st.colleagues).toEqual(["busy"]);
  await expect(page.getByTestId("org-calendar-counts")).toContainText("1 person has this setting now.");

  await expect(cal.getByRole("switch", { name: "Office closures" })).toHaveAttribute("aria-checked", "true");
  await cal.getByRole("switch", { name: "Board meetings" }).click();
  await expect.poll(() => st.shared).toEqual([{ id: "cal1.b", shared: true }]);
  await expect(cal.getByRole("switch", { name: "Board meetings" })).toHaveAttribute("aria-checked", "true");
  // Rooms are made in the mail server: listed, with no switch.
  await expect(cal.getByTestId("room")).toContainText("Room Maas");
  await expect(cal.getByRole("switch", { name: "Room Maas" })).toHaveCount(0);

  await cal.getByRole("button", { name: "New shared calendar" }).click();
  await cal.getByLabel("Name").fill("Team holidays");
  await cal.getByRole("button", { name: "Share with everyone" }).click();
  await expect.poll(() => st.made).toEqual(["Team holidays"]);
  await expect(cal.getByRole("switch", { name: "Team holidays" })).toHaveAttribute("aria-checked", "true");
  await expect(page.getByRole("status").filter({ hasText: "Team holidays is shared with everyone." })).toBeVisible();
});

test("on an instance without the groups the calendar section says how to add them", async ({ page }) => {
  await stub(page, true, false);
  await page.goto("/admin");
  await expect(page.getByTestId("org-calendar-off")).toContainText("fluyo upgrade");
  await expect(page.getByRole("radio")).toHaveCount(0);
  await expect(page.getByRole("switch", { name: "People may make a booking link" })).toBeVisible();
});

const ago = (min: number) => new Date(Date.now() - min * 60_000).toISOString();

test("Admin, Drive: top-level folders with their groups and links, a leaver's folder, and Break the lock", async ({ page }) => {
  const folders = [
    { name: "Projects", groups: [{ group: "projects@x.test", access: "write" }], links: true },
    { name: "Sales", groups: [{ group: "sales@x.test", access: "write" }], links: false },
  ];
  let locks = [{ path: "/Projects/Havenkwartier/offer-havenkwartier.docx", depth: "0", user: "daan@x.test", owner: "", expires: ago(-20), since: ago(40) }];
  const puts: unknown[] = [];
  await stub(page, true);
  await page.route("**/api/v1/admin/drive/folders", (r) => json(r, { items: folders }));
  await page.route("**/api/v1/admin/drive/folders/*", (r) => {
    const body = r.request().postDataJSON();
    puts.push(body);
    const name = decodeURIComponent(new URL(r.request().url()).pathname.split("/").at(-1)!);
    folders.push({ name, ...body });
    return json(r, { name, ...body });
  });
  await page.route("**/api/v1/admin/drive/locks?*", (r) => {
    locks = [];
    return json(r, { broken: 1 });
  });
  await page.route("**/api/v1/admin/drive/locks", (r) => json(r, { items: locks }));
  await page.route("**/api/v1/admin/drive/people", (r) => json(r, { items: [{ folder: "sanne@x.test", owner: "noor@x.test", items: 12 }] }));
  await page.goto("/admin#adm-drive");

  const sec = page.getByTestId("admin-drive");
  await expect(sec.getByTestId("top-folder")).toHaveCount(2);
  await expect(sec.getByTestId("top-folder").first()).toContainText("projects@x.test, may change");
  await expect(sec.getByTestId("top-folder").first()).toContainText("Allowed");
  await expect(sec.getByTestId("leaver")).toContainText("sanne@x.test, 12 items");

  await sec.getByTestId("new-top-folder").click();
  const dlg = page.getByTestId("top-folder-dialog");
  await dlg.getByTestId("top-folder-name").fill("Finance");
  await dlg.getByTestId("top-folder-group").fill("finance@x.test");
  await dlg.getByRole("button", { name: "Make the folder" }).click();
  await expect(sec.getByTestId("top-folder")).toHaveCount(3);
  expect(puts).toEqual([{ groups: [{ group: "finance@x.test", access: "write" }], links: false }]);

  const lk = page.getByTestId("admin-locks");
  await expect(lk.getByTestId("lock-row")).toContainText("offer-havenkwartier.docx");
  await lk.getByRole("button", { name: "Break the lock" }).click();
  await page.getByRole("alertdialog").getByRole("button", { name: "Break the lock" }).click();
  await expect(lk.getByText("No file is locked now.")).toBeVisible();
});

test("Admin, Drive: how long versions stay; a shorter rule asks first, since it removes versions at once", async ({ page }) => {
  let rule = { days: 365, max: 100 };
  const puts: unknown[] = [];
  let refuse = false;
  await stub(page, true);
  await page.route("**/api/v1/admin/drive/folders", (r) => json(r, { items: [] }));
  await page.route("**/api/v1/admin/drive/locks", (r) => json(r, { items: [] }));
  await page.route("**/api/v1/admin/drive/people", (r) => json(r, { items: [] }));
  await page.route("**/api/v1/admin/drive/retention", (r) => {
    if (r.request().method() === "PUT") {
      if (refuse) return json(r, { detail: "the drive is not reachable" }, 503);
      rule = r.request().postDataJSON();
      puts.push(rule);
    }
    return json(r, rule);
  });
  await page.goto("/admin#adm-drive");
  const sec = page.getByTestId("admin-versions");
  await expect(sec.getByRole("heading", { name: "Versions" })).toBeVisible();
  const days = sec.getByTestId("keep-days"), max = sec.getByTestId("keep-max");
  await expect(days).toHaveValue("365");
  await expect(days.locator("option")).toHaveText(["90 days", "1 year", "3 years", "10 years"]);
  await expect(max).toHaveValue("100");

  // Longer keeps everything: saved at once.
  await days.selectOption("1095");
  await expect(page.getByRole("status").filter({ hasText: "Versions now stay" })).toHaveText(/^Versions now stay for 3 years, at most 100 for each file\.\s*$/);
  expect(puts).toEqual([{ days: 1095, max: 100 }]);

  // Fewer per file removes versions: it asks, and Keep the rule leaves it as it was.
  await max.selectOption("50");
  const dlg = page.getByRole("alertdialog");
  await expect(dlg.getByRole("heading")).toHaveText("Keep at most 50 for each file?");
  await expect(dlg).toContainText("Versions beyond the newest 50 of a file go now, for good, in every file of the drive. The newest version of each file stays.");
  await dlg.getByRole("button", { name: "Keep the rule" }).click();
  await expect(max).toHaveValue("100");
  expect(puts).toHaveLength(1);
  await max.selectOption("50");
  await page.getByRole("alertdialog").getByRole("button", { name: "Change the rule" }).click();
  await expect(max).toHaveValue("50");
  expect(puts).toEqual([{ days: 1095, max: 100 }, { days: 1095, max: 50 }]);

  // A refused save says so, and the field goes back to the rule in force.
  refuse = true;
  await days.selectOption("3650");
  await expect(sec.getByRole("alert")).toContainText("Not saved.");
  await expect(days).toHaveValue("1095");
  expect(puts).toHaveLength(2);
});
