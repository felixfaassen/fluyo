import { expect, test, type Page, type Route } from "@playwright/test";
import type { HTMLSignature } from "../src/lib/api";
import { renderSignature } from "../src/lib/signature";

const json = (route: Route, body: unknown, status = 200) =>
  route.fulfill({ status, contentType: "application/json", body: JSON.stringify(body) });

// A stubbed server for the signature: it renders with the app's own rule (a line with an empty field
// drops out), keeps the name as typed and refuses the template from anyone but the admin.
async function stub(page: Page, admin: boolean) {
  const st = { template: "", name: "", role: "", phone: "", html: { mode: "" } as HTMLSignature, addToNew: true, addToReplies: true };
  const sent: { text: string }[] = [];
  const render = () => renderSignature(st.template, { name: st.name || "Noor Bakker", role: st.role, phone: st.phone, email: "noor@x.test" });
  // The HTML signature, drawn roughly as the server does: the bold line in <b>, then the links.
  const fill = (t: string) => t.replace(/\{(\w+)\}/g, (_, f) => ({ name: st.name || "Noor Bakker", role: st.role, phone: st.phone, email: "noor@x.test" })[f as "name"] ?? "");
  const renderHTML = (h: HTMLSignature) => h.mode === "code" ? fill((h.code ?? "").replaceAll("{logo}", "/signature/logo?v=1")) : h.mode !== "blocks" ? "" :
    [...(h.lines ?? []).map((l) => (l.bold ? `<b>${fill(l.text)}</b>` : fill(l.text))), ...(h.links ?? []).map((k) => `<a href="${k.url}">${k.text}</a>`)].join("<br>");
  const body = () => ({ ...st, accountName: "Noor Bakker", email: "noor@x.test", signature: render(), signatureHtml: renderHTML(st.html), admin, people: ["daan@x.test"] });
  await page.route("**/auth/me", (r) => json(r, { user: "noor@x.test", admin }));
  await page.route("**/api/v1/admin/booking/style", (r) => admin
    ? json(r, { css: "", peopleMayAdd: false, domains: [] })
    : json(r, { detail: "only a Fluyo admin may read or change the settings for everyone" }, 403));
  await page.route("**/api/v1/admin/booking", (r) => admin
    ? json(r, { allowed: true, maxAheadDays: 56, minNoticeMinutes: 0, outsideAgents: true })
    : json(r, { detail: "only a Fluyo admin may read or change the settings for everyone" }, 403));
  await page.route("**/api/v1/mail/streams/*", (r) => json(r, { items: [] }));
  await page.route("**/api/v1/mail/folders", (r) => json(r, { items: [] }));
  await page.route("**/api/v1/mail/drafts**", (r) => (r.request().method() === "GET" ? json(r, { items: [] }) : json(r, { id: "d1" }, 201)));
  await page.route("**/api/v1/mail/compose", (r) => json(r, { people: [], maxUpload: 1000 }));
  await page.route("**/api/v1/mail/messages", (r) => {
    sent.push(r.request().postDataJSON());
    return json(r, { id: "sent-1" }, 201);
  });
  await page.route("**/api/v1/settings/signature**", (r) => {
    const req = r.request();
    if (req.method() === "GET") return json(r, body());
    const b = req.postDataJSON();
    if (req.url().endsWith("/html/preview")) return json(r, { signatureHtml: renderHTML(b.html), removed: [] });
    if (req.url().endsWith("/html")) st.html = b;
    else if (req.url().endsWith("/template")) {
      if (!admin) return json(r, { detail: "only a Fluyo admin may change the signature for everyone" }, 403);
      st.template = b.template.trim();
    } else Object.assign(st, b);
    return json(r, body());
  });
  return { st, sent };
}

test("the admin sets the template, a person fills in their role, New message shows the line and sends without it", async ({ page }) => {
  const s = await stub(page, true);
  await page.goto("/admin/signature");
  await expect(page.getByRole("heading", { name: "Signature", exact: true })).toBeVisible();
  await page.getByRole("tab", { name: "Plain text" }).click();
  const tpl = page.getByTestId("signature-template");
  await tpl.fill("{name}\n{role} · Bakker Advies\n");
  await tpl.press("End");
  await page.getByRole("button", { name: "Phone" }).click();
  await expect(tpl).toHaveValue("{name}\n{role} · Bakker Advies\n{phone}");
  await expect(page.getByTestId("signature-preview")).toHaveText("Noor Bakker");
  await page.getByRole("button", { name: "Save for everyone" }).click();
  await expect.poll(() => s.st.template).toBe("{name}\n{role} · Bakker Advies\n{phone}");

  await page.getByRole("link", { name: "Admin", exact: true }).first().click();
  await expect(page.getByRole("heading", { name: "Admin", exact: true })).toBeVisible();
  await page.goto("/settings/signature");
  await expect(page.getByRole("heading", { name: "Your signature" })).toBeVisible();
  await page.getByLabel("Role").fill("Adviseur mobiliteit");
  await expect(page.getByTestId("signature-preview")).toHaveText("Noor Bakker\nAdviseur mobiliteit · Bakker Advies");
  await expect(page.getByText("Your phone is empty, so its line is left out.")).toBeVisible();
  await page.getByRole("button", { name: "Save your details" }).click();
  await expect.poll(() => s.st.role).toBe("Adviseur mobiliteit");

  await page.goto("/compose");
  await expect(page.getByTestId("signature-line")).toContainText("Adviseur mobiliteit · Bakker Advies");
  await page.getByRole("combobox", { name: "To" }).fill("femke@hoogland.nl");
  await page.getByTestId("subject").fill("Travel costs");
  await page.getByTestId("body").fill("Hi Femke");
  await page.getByRole("button", { name: "Send" }).click();
  // The server adds the signature once; the page sends the text alone.
  await expect.poll(() => s.sent.length).toBe(1);
  expect(s.sent[0].text).toBe("Hi Femke");
});

test("the admin builds the HTML signature from blocks, New message shows it read-only, a person copies it", async ({ page, context }) => {
  const s = await stub(page, true);
  s.st.template = "{name}\n{role} · Bakker Advies";
  await page.goto("/admin/signature");
  await expect(page.getByRole("heading", { name: "No HTML signature yet" })).toBeVisible();
  await page.getByRole("button", { name: "Start from the plain-text signature" }).click();
  await expect(page.getByRole("textbox", { name: "Line 1" })).toHaveValue("{name}");
  const preview = page.getByTestId("signature-html-preview");
  await expect(preview.locator("b")).toHaveText("Noor Bakker");
  await page.getByRole("textbox", { name: "Line 2" }).fill("Bakker Advies, Utrecht");
  await expect(preview).toContainText("Bakker Advies, Utrecht");
  await page.getByRole("button", { name: "Add a link" }).click();
  await page.getByRole("textbox", { name: "Link text" }).fill("bakker-advies.nl");
  await page.getByRole("textbox", { name: "Address for bakker-advies.nl" }).fill("https://bakker-advies.nl");
  await expect(preview.getByRole("link", { name: "bakker-advies.nl" })).toBeVisible();
  await page.getByRole("button", { name: "Save for everyone" }).click();
  await expect.poll(() => s.st.html.links?.[0]?.url).toBe("https://bakker-advies.nl");

  await page.goto("/compose");
  const line = page.getByTestId("signature-line");
  await expect(line.getByRole("link", { name: "bakker-advies.nl" })).toBeVisible();
  await expect(line).toContainText("with a plain-text copy for text-only mail apps");

  await context.grantPermissions(["clipboard-read", "clipboard-write"]);
  await page.goto("/settings/signature");
  await page.getByRole("button", { name: "Copy the HTML code" }).click();
  await expect.poll(() => page.evaluate(() => navigator.clipboard.readText())).toContain("<b>Noor Bakker</b>");
  await page.getByRole("button", { name: "Copy for another mail app" }).click();
  await expect(page.getByRole("status").filter({ hasText: "Copied, with your details filled in" })).toBeVisible();
});

test("Remove signature sends one message without it, and its draft keeps that; Your signature turns it off for replies", async ({ page }) => {
  const s = await stub(page, false);
  s.st.template = "{name}";
  const drafts: { signature?: boolean }[] = [];
  await page.route("**/api/v1/mail/drafts", (r) => {
    if (r.request().method() !== "POST") return r.fallback();
    drafts.push(r.request().postDataJSON());
    return json(r, { id: "d1" }, 201);
  });
  await page.goto("/compose");
  const line = page.getByTestId("signature-line");
  await expect(line).toContainText("Noor Bakker");
  await line.getByRole("button", { name: "Remove signature" }).click();
  await expect(line).toContainText("No signature on this message");
  await expect(line).not.toContainText("Noor Bakker");
  await page.getByRole("combobox", { name: "To" }).fill("femke@hoogland.nl");
  await page.getByTestId("body").fill("Hi Femke");
  await expect.poll(() => drafts.at(-1)?.signature).toBe(false);
  await page.getByRole("button", { name: "Send" }).click();
  await expect.poll(() => s.sent.length).toBe(1);
  expect((s.sent[0] as { signature?: boolean }).signature).toBe(false);

  await page.goto("/settings/signature");
  const replies = page.getByRole("checkbox", { name: "Add to replies and forwards" });
  await expect(page.getByRole("checkbox", { name: "Add to new messages" })).toBeChecked();
  await replies.uncheck();
  await page.getByRole("button", { name: "Save your details" }).click();
  await expect.poll(() => s.st.addToReplies).toBe(false);
  expect(s.st.addToNew).toBe(true);
});

test("New message draws the logo of the HTML signature, as a picture that loads", async ({ page }) => {
  const s = await stub(page, false);
  s.st.html = { mode: "code", code: `<img src="{logo}" width="56" height="56" alt="Logo">` } as HTMLSignature;
  await page.route("**/signature/logo?v=1", (r) => r.fulfill({ path: "e2e/fixtures/picture.png", contentType: "image/png" }));
  await page.goto("/compose");
  const logo = page.getByTestId("signature-line").getByRole("img", { name: "Logo" });
  await expect(logo).toBeVisible();
  await expect.poll(() => logo.evaluate((i: HTMLImageElement) => i.complete && i.naturalWidth)).toBeGreaterThan(0);
});

test("a logo that is too large is not added, with the reason", async ({ page }) => {
  const s = await stub(page, true);
  s.st.html = { mode: "blocks", lines: [{ text: "{name}", bold: true }] };
  await page.route("**/api/v1/settings/signature/logo", (r) =>
    json(r, { detail: "It is 1400 KB, and a logo can be 200 KB at most." }, 413));
  await page.goto("/admin/signature");
  await page.getByTestId("logo-file").setInputFiles("e2e/fixtures/picture.png");
  await expect(page.getByRole("alert")).toContainText("picture.png is not added. It is 1400 KB");
});

test("a person who is not an admin cannot change the signature for everyone", async ({ page }) => {
  await stub(page, false);
  for (const path of ["/settings/signature/everyone", "/admin/signature"]) {
    await page.goto(path);
    await expect(page.getByRole("heading", { name: "Only an admin can change this" })).toBeVisible();
    await expect(page.getByRole("button", { name: "Save for everyone" })).toHaveCount(0);
    await expect(page.getByTestId("admin-template")).toHaveCount(0);
  }
});

test("on phone, Sign out shows on Your signature while it fails to load", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await stub(page, false);
  await page.route("**/api/v1/settings/signature", (r) => json(r, { detail: "down" }, 503));
  await page.goto("/settings/signature");
  await expect(page.getByRole("heading", { name: "Your signature did not load" })).toBeVisible();
  await expect(page.getByRole("button", { name: "Sign out" })).toBeVisible();
});

test("in dark, Your signature shows the HTML signature on a light card, with the sender's dark ink readable", async ({ page }) => {
  const s = await stub(page, false);
  s.st.html = { mode: "code", code: '<b style="color:#1c2120">Noor Bakker</b>' } as HTMLSignature;
  await page.emulateMedia({ colorScheme: "dark" });
  await page.goto("/settings/signature");
  const card = page.getByTestId("signature-html");
  await expect(card).toContainText("Noor Bakker");
  expect(await page.evaluate(() => getComputedStyle(document.body).backgroundColor)).toBe("rgb(20, 24, 23)");
  expect(await card.evaluate((e) => getComputedStyle(e).backgroundColor)).toBe("rgb(255, 255, 255)");
  expect(await card.evaluate((e) => getComputedStyle(e).color)).toBe("rgb(28, 33, 32)");
});
