import { expect, test, type Page, type Route } from "@playwright/test";

const json = (route: Route, body: unknown, status = 200) =>
  route.fulfill({ status, contentType: "application/json", body: JSON.stringify(body) });

// A stubbed server for the signature: it renders as the Go server does (a line with an empty field
// drops out) and refuses the template from anyone but the admin.
async function stub(page: Page, admin: boolean) {
  const st = { template: "", name: "", role: "", phone: "" };
  const sent: { text: string }[] = [];
  const render = () =>
    st.template.split("\n").flatMap((l) => {
      let empty = false;
      const o = l.replace(/\{(\w+)\}/g, (_, k: string) => {
        const v = ({ name: st.name || "Noor Bakker", role: st.role, phone: st.phone, email: "noor@x.test" } as Record<string, string>)[k] ?? "";
        if (!v) empty = true;
        return v;
      });
      return empty ? [] : [o];
    }).join("\n");
  const body = () => ({ ...st, name: st.name || "Noor Bakker", email: "noor@x.test", signature: render(), admin });
  await page.route("**/auth/me", (r) => json(r, { user: "noor@x.test" }));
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
    if (req.url().endsWith("/template")) {
      if (!admin) return json(r, { detail: "only a Fluyo admin may change the signature for everyone" }, 403);
      st.template = b.template.trim();
    } else Object.assign(st, b);
    return json(r, body());
  });
  return { st, sent };
}

test("the admin sets the template, a person fills in their role, New message shows the line and sends without it", async ({ page }) => {
  const s = await stub(page, true);
  await page.goto("/settings/signature/everyone");
  await expect(page.getByRole("heading", { name: "Signature", exact: true })).toBeVisible();
  const tpl = page.getByTestId("signature-template");
  await tpl.fill("{name}\n{role} · Bakker Advies\n");
  await tpl.press("End");
  await page.getByRole("button", { name: "Phone" }).click();
  await expect(tpl).toHaveValue("{name}\n{role} · Bakker Advies\n{phone}");
  await expect(page.getByTestId("signature-preview")).toHaveText("Noor Bakker");
  await page.getByRole("button", { name: "Save for everyone" }).click();
  await expect.poll(() => s.st.template).toBe("{name}\n{role} · Bakker Advies\n{phone}");

  await page.getByRole("link", { name: "Settings", exact: true }).click();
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

test("a person who is not an admin cannot change the signature for everyone", async ({ page }) => {
  await stub(page, false);
  await page.goto("/settings/signature/everyone");
  await expect(page.getByRole("heading", { name: "Only an admin can change this" })).toBeVisible();
  await expect(page.getByRole("button", { name: "Save for everyone" })).toHaveCount(0);
});
