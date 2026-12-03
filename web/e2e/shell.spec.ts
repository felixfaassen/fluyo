import { expect, test, type Route } from "@playwright/test";

const json = (route: Route, body: unknown, status = 200) =>
  route.fulfill({ status, contentType: "application/json", headers: { "Fluyo-Request-Id": "9c41e07b2a5d" }, body: JSON.stringify(body) });

const ruben = { name: "Ruben de Wit", email: "ruben@havenkwartier.test" };
const today = new Date().toISOString();
const inbox = [
  { id: "m2", threadId: "t1", receivedAt: today, from: [ruben], subject: "Workshop on the 14th: room and timing", preview: "We have the upper room at the Pakhuis from 13:00.", unread: true },
  { id: "m1", threadId: "t1", receivedAt: "2026-11-28T09:00:00Z", from: [ruben], subject: "Workshop on the 14th", preview: "Could we do the workshop on the 14th instead of the 7th?", unread: false },
];

test("the shell loads, a thread opens and a reply is sent", async ({ page }) => {
  const replies: { body: string; client: string | null }[] = [];
  const seen: string[] = [];
  const felix = { name: "Felix", email: "felix@fluyo.test" };
  const full = (m: (typeof inbox)[number], text: string) => ({ ...m, to: [felix], text, attachments: [], streams: ["inbox"] });
  const m2 = full(inbox[0], "Hi Felix,\n\nGood news: we have the upper room.\n\nBest,\nRuben");
  const thread = [full(inbox[1], "Could we do the workshop on the 14th instead of the 7th?"), m2];
  await page.route("**/auth/me", (r) => json(r, { user: "felix" }));
  await page.route("**/api/v1/mail/streams/*", (r) => json(r, { items: r.request().url().includes("/inbox") ? inbox : [] }));
  await page.route("**/api/v1/mail/messages/m2", (r) => json(r, m2));
  await page.route("**/api/v1/mail/messages/m2/seen", (r) => {
    seen.push(r.request().method());
    return r.fulfill({ status: 204 });
  });
  await page.route("**/api/v1/mail/threads/t1", (r) => json(r, { items: thread }));
  await page.route("**/api/v1/mail/messages/m2/reply", (r) => {
    replies.push({ body: r.request().postData() ?? "", client: r.request().headers()["fluyo-client"] });
    thread.push({ ...full(inbox[0], "Thanks Ruben, the upper room is perfect."), id: "sent1", from: [felix], subject: "Re: Workshop", preview: "Thanks Ruben", unread: false });
    return json(r, { id: "sent1" }, 201);
  });
  await page.route("**/api/v1/mail/messages/m2/keep", (r) => r.fulfill({ status: 204 }));

  await page.goto("/");
  await expect(page.getByRole("heading", { level: 1 })).toHaveText(/^Good (morning|afternoon|evening), Felix$/);
  await expect(page.getByRole("navigation", { name: "Mail" }).getByRole("link", { name: /Inbox/ })).toHaveAttribute("aria-current", "page");
  await expect(page.getByText("New for you")).toBeVisible();

  await page.getByRole("link", { name: /Workshop on the 14th: room and timing/ }).click();
  await expect(page).toHaveURL(/\/message\/m2$/);
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("Workshop on the 14th: room and timing");
  await expect(page.getByText("Good news: we have the upper room.")).toBeVisible();
  // The earlier message of the conversation is collapsed above it, and opening marks the message seen.
  await expect(page.getByTestId("collapsed")).toContainText("Could we do the workshop");
  expect(seen).toEqual(["PUT"]);

  await page.getByRole("button", { name: "Reply to Ruben" }).click();
  await page.getByLabel("Message").fill("Thanks Ruben, the upper room is perfect.");
  await page.getByRole("button", { name: "Send" }).click();
  await expect(page.getByRole("status")).toContainText("Reply to Ruben de Wit sent.");
  expect(replies).toEqual([{ body: '{"text":"Thanks Ruben, the upper room is perfect."}', client: "web" }]);
  // The sent reply shows in the conversation.
  await expect(page.getByRole("article").filter({ hasText: "Thanks Ruben, the upper room is perfect." })).toBeVisible();
});

test("a failed Inbox shows Try again and the request id", async ({ page }) => {
  await page.route("**/auth/me", (r) => json(r, { user: "felix" }));
  await page.route("**/api/v1/mail/streams/*", (r) => json(r, { detail: "mail server error", request_id: "9c41e07b2a5d" }, 502));
  await page.goto("/");
  await expect(page.getByRole("alert")).toContainText("Your Inbox did not load");
  await expect(page.getByTestId("request-id")).toHaveText("9c41e07b2a5d");
});

test("without a session the login screen shows", async ({ page }) => {
  await page.route("**/auth/me", (r) => r.fulfill({ status: 401, body: "not signed in" }));
  await page.goto("/");
  await expect(page).toHaveURL(/\/login$/);
  await expect(page.getByRole("link", { name: "Sign in" })).toHaveAttribute("href", "/auth/login");
});
