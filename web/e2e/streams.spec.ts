import { expect, test, type Route } from "@playwright/test";

const json = (route: Route, body: unknown, status = 200) =>
  route.fulfill({ status, contentType: "application/json", body: JSON.stringify(body) });

const now = new Date().toISOString();
const msg = (id: string, name: string, email: string, subject: string, unread = true) =>
  ({ id, threadId: id, receivedAt: now, from: [{ name, email }], subject, preview: `About ${subject}`, unread });

test("a new sender is decided into Updates, then Updates is cleared and the clear undone", async ({ page }) => {
  // The stubbed mail store: what each stream holds, changed by the triage calls like the API does.
  const store: Record<string, ReturnType<typeof msg>[]> = {
    inbox: [], toreply: [], keep: [], receipts: [],
    newsenders: [msg("n1", "Groenrijk Weekly", "hello@groenrijk.test", "Three cities that took cars off the canal")],
    updates: [msg("u1", "Stadslab Utrecht", "news@stadslab.test", "Five street experiments for 2027")],
  };
  const calls: string[] = [];
  await page.route("**/auth/me", (r) => json(r, { user: "felix" }));
  await page.route("**/api/v1/audit*", (r) => json(r, { items: [] }));
  await page.route("**/api/v1/mail/streams/*", (r) => json(r, { items: store[new URL(r.request().url()).pathname.split("/").pop()!] }));
  await page.route("**/api/v1/mail/senders/decide", (r) => {
    const b = r.request().postDataJSON();
    calls.push(`decide ${b.sender} ${b.decision} ${r.request().headers()["fluyo-client"]}`);
    store.updates = [...store.newsenders.filter((m) => m.from[0].email === b.sender), ...store.updates];
    store.newsenders = store.newsenders.filter((m) => m.from[0].email !== b.sender);
    return r.fulfill({ status: 204 });
  });
  await page.route("**/api/v1/mail/streams/updates/clear", (r) => {
    calls.push("clear updates");
    const ids = store.updates.map((m) => m.id);
    archived = store.updates;
    store.updates = [];
    return json(r, { ids });
  });
  let archived: ReturnType<typeof msg>[] = [];
  await page.route("**/api/v1/mail/streams/updates/restore", (r) => {
    calls.push(`restore updates ${r.request().postDataJSON().ids.join(",")}`);
    store.updates = archived;
    return json(r, { ids: [] });
  });

  await page.goto("/stream/newsenders");
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("New senders");
  const sender = page.getByTestId("sender");
  await expect(sender).toContainText("Groenrijk Weekly");
  await expect(page.getByRole("navigation", { name: "Mail" }).getByRole("link", { name: /New senders/ })).toContainText("1");

  // The TUI's key u sends the focused sender to Updates.
  await sender.focus();
  await page.keyboard.press("u");
  await expect(page.getByRole("status")).toContainText("Mail from Groenrijk Weekly goes to Updates from now on.");
  await expect(page.getByRole("button", { name: "Undo" })).toBeVisible();
  await expect(sender).toHaveCount(0);
  await expect(page.getByText("That is everyone")).toBeVisible();
  expect(calls).toEqual(["decide hello@groenrijk.test updates web"]);

  await page.getByRole("navigation", { name: "Mail" }).getByRole("link", { name: /Updates/ }).click();
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("Updates");
  await expect(page.getByText("Newest first. 2 unread of 2.")).toBeVisible();
  await expect(page.getByRole("link", { name: /Three cities that took cars off the canal/ })).toBeVisible();

  await page.getByRole("button", { name: "Clear all" }).click();
  await expect(page.getByText("Updates are clear")).toBeVisible();
  await expect(page.getByRole("status")).toContainText("2 updates cleared. You can still find them in search.");
  await page.getByRole("button", { name: "Undo" }).click();
  await expect(page.getByRole("link", { name: /Five street experiments for 2027/ })).toBeVisible();
  await expect(page.getByRole("status")).toContainText("Back in Updates.");
  expect(calls).toEqual(["decide hello@groenrijk.test updates web", "clear updates", "restore updates n1,u1"]);
});

test("a decision on the decide page covers everyone at the domain, and Undo brings them back", async ({ page }) => {
  const store: Record<string, ReturnType<typeof msg>[]> = {
    inbox: [], toreply: [], keep: [], receipts: [], updates: [],
    newsenders: [
      msg("n1", "Eva Lindgren", "eva.lindgren@mobilitydays.test", "Speaking at Mobility Days 2027?"),
      msg("n2", "Mobility Days", "tickets@mobilitydays.test", "Your early-bird ticket"),
      msg("n3", "Groenrijk Weekly", "hello@groenrijk.test", "Three cities that took cars off the canal"),
    ],
  };
  const calls: string[] = [];
  let parked: ReturnType<typeof msg>[] = [];
  await page.route("**/auth/me", (r) => json(r, { user: "felix" }));
  await page.route("**/api/v1/audit*", (r) => json(r, { items: [] }));
  await page.route("**/api/v1/mail/streams/*", (r) => json(r, { items: store[new URL(r.request().url()).pathname.split("/").pop()!] }));
  await page.route("**/api/v1/mail/messages/n1", (r) => json(r, { ...store.newsenders[0], text: "Dear Noor,\n\nWould you consider a 20-minute talk?" }));
  await page.route("**/api/v1/mail/senders/decide", (r) => {
    const b = r.request().postDataJSON();
    calls.push(`decide ${b.sender} ${b.decision}`);
    parked = store.newsenders.filter((m) => m.from[0].email.endsWith(b.sender));
    store.updates = [...parked, ...store.updates];
    store.newsenders = store.newsenders.filter((m) => !parked.includes(m));
    return r.fulfill({ status: 204 });
  });
  await page.route("**/api/v1/mail/senders/undecide", (r) => {
    calls.push(`undecide ${r.request().postDataJSON().sender}`);
    store.newsenders = [...parked, ...store.newsenders];
    store.updates = store.updates.filter((m) => !parked.includes(m));
    return r.fulfill({ status: 204 });
  });

  await page.goto("/stream/newsenders");
  await page.getByRole("link", { name: "Eva Lindgren" }).click();
  await expect(page).toHaveURL(/\/sender\/eva.lindgren%40mobilitydays.test$/);
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("Speaking at Mobility Days 2027?");
  await expect(page.getByText("Would you consider a 20-minute talk?")).toBeVisible();
  await expect(page.getByRole("radio", { name: "Only eva.lindgren@mobilitydays.test" })).toBeChecked();

  await page.getByRole("radio", { name: "Anyone at mobilitydays.test" }).check();
  await expect(page.getByRole("heading", { name: "Where does mail from mobilitydays.test go?" })).toBeVisible();
  await page.getByRole("button", { name: /^Updates/ }).click();

  await expect(page).toHaveURL(/\/stream\/newsenders$/);
  await expect(page.getByTestId("status-line")).toContainText("Mail from anyone at mobilitydays.test goes to Updates from now on.");
  const senders = page.getByTestId("sender");
  await expect(senders).toHaveCount(1);
  await expect(senders).toContainText("Groenrijk Weekly");
  expect(calls).toEqual(["decide @mobilitydays.test updates"]);

  // Back to the decide page: the list is loaded, so it says nobody waits instead of loading forever.
  await page.goBack();
  await expect(page.getByText("Nobody waiting from this address")).toBeVisible();

  await page.getByRole("button", { name: "Undo" }).click();
  await expect(page.getByTestId("status-line")).toContainText("Mail from anyone at mobilitydays.test waits in New senders again.");
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("Speaking at Mobility Days 2027?");
  await page.getByRole("link", { name: /New senders · 3 waiting/ }).click();
  await expect(senders).toHaveCount(3);
  expect(calls).toEqual(["decide @mobilitydays.test updates", "undecide @mobilitydays.test"]);
});
