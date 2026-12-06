import { expect, test, type Route } from "@playwright/test";

const json = (route: Route, body: unknown, status = 200) =>
  route.fulfill({ status, contentType: "application/json", headers: { "Fluyo-Request-Id": "9c41e07b2a5d" }, body: JSON.stringify(body) });

const ruben = { name: "Ruben de Wit", email: "ruben@havenkwartier.test" };
const marloes = { name: "Marloes Visser", email: "marloes@havenkwartier.test" };
const felix = { name: "Felix", email: "felix@fluyo.test" };
const today = new Date().toISOString();
const day = (n: number) => new Date(Date.now() - n * 86_400_000).toISOString();
// One conversation of five messages lists as one row; a second conversation stands on its own.
const inbox = [
  { id: "m5", threadId: "t1", receivedAt: today, from: [ruben], subject: "Workshop on the 14th: room and timing", preview: "We have the upper room at the Pakhuis from 13:00.", unread: true, count: 5, participants: [ruben, marloes] },
  { id: "x1", threadId: "t2", receivedAt: day(2), from: [marloes], subject: "Mobility study", preview: "The draft is attached.", unread: false, hasAttachment: true, count: 1, participants: [marloes] },
];

test("the Inbox lists conversations, one opens folded with the reply at the end, and a reply goes to everyone", async ({ page }) => {
  const replies: { body: string; client: string | null }[] = [];
  const seen: string[] = [];
  const full = (id: string, from: typeof ruben, text: string, at: string) =>
    ({ id, threadId: "t1", receivedAt: at, from: [from], subject: "Workshop on the 14th: room and timing", preview: text.slice(0, 40), unread: id === "m5", to: [felix], cc: [], text, attachments: [], streams: ["inbox"] });
  const thread = [
    full("m1", ruben, "Could we do the workshop on the 14th instead of the 7th?", day(6)),
    full("m2", marloes, "The 14th works for me too.", day(5)),
    full("m3", ruben, "I will ask the Pakhuis about a room.", day(4)),
    full("m4", marloes, "Shall we invite the harbour businesses?", day(3)),
    full("m5", ruben, "Hi Felix,\n\nGood news: we have the upper room.\n\nBest,\nRuben", today),
  ];
  await page.route("**/auth/me", (r) => json(r, { user: "felix" }));
  await page.route("**/api/v1/mail/streams/*", (r) => json(r, { items: r.request().url().includes("/inbox") ? inbox : [] }));
  await page.route("**/api/v1/mail/messages/m5", (r) => json(r, thread[4]));
  await page.route("**/api/v1/mail/messages/m5/seen", (r) => {
    seen.push(r.request().method());
    return r.fulfill({ status: 204 });
  });
  await page.route("**/api/v1/mail/threads/t1", (r) => json(r, { items: thread, to: [ruben, marloes], cc: [] }));
  await page.route("**/api/v1/mail/messages/m5/reply", (r) => {
    replies.push({ body: r.request().postData() ?? "", client: r.request().headers()["fluyo-client"] });
    thread.push({ ...full("sent1", felix, "Thanks Ruben, the upper room is perfect.", today), streams: [] });
    return json(r, { id: "sent1" }, 201);
  });
  await page.route("**/api/v1/mail/conversations/keep", (r) => json(r, { results: [{ id: "m5" }], undo: [] }));

  await page.goto("/");
  await expect(page.getByRole("heading", { level: 1 })).toHaveText(/^Good (morning|afternoon|evening), Felix$/);
  await expect(page.getByRole("navigation", { name: "Mail" }).getByRole("link", { name: /Inbox/ })).toHaveAttribute("aria-current", "page");
  await expect(page.getByText("New for you")).toBeVisible();
  // One row per conversation: everyone in it and the count.
  const rows = page.getByTestId("message-row");
  await expect(rows).toHaveCount(2);
  await expect(rows.first()).toContainText("Ruben de Wit, Marloes Visser");
  await expect(rows.first()).toContainText("5 messages");
  await expect(rows.first()).toContainText("Ruben: We have the upper room");
  // A paperclip marks the conversation with a file, and only that one.
  await expect(rows.first().getByTestId("has-file")).toHaveCount(0);
  await expect(rows.nth(1).getByTestId("has-file")).toBeVisible();

  await rows.first().click();
  await expect(page).toHaveURL(/\/message\/m5$/);
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("Workshop on the 14th: room and timing");
  await expect(page.getByText("5 messages with Ruben de Wit and Marloes Visser")).toBeVisible();
  // The newest is open, the first and the one before the newest collapsed, the two in between folded.
  await expect(page.getByText("Good news: we have the upper room.")).toBeVisible();
  await expect(page.getByTestId("collapsed")).toHaveCount(2);
  await expect(page.getByTestId("fold")).toHaveText("2 earlier messages");
  await page.getByTestId("fold").click();
  await expect(page.getByTestId("collapsed")).toHaveCount(4);
  expect(seen).toEqual(["PUT"]);

  // The reply field sits at the end; r opens it, addressed to everyone in the conversation.
  await expect(page.getByTestId("reply-field")).toHaveText(/Reply to Ruben and Marloes/);
  await page.keyboard.press("r");
  const form = page.getByRole("form", { name: "Reply to Ruben and Marloes" });
  await expect(form).toContainText("Ruben de Wit");
  await expect(form).toContainText("Marloes Visser");
  await page.getByLabel("Message", { exact: true }).fill("Thanks Ruben, the upper room is perfect.");
  await page.getByRole("button", { name: "Send" }).click();
  await expect(page.getByRole("status").filter({ hasText: "Reply sent to Ruben and Marloes." })).toBeVisible();
  expect(replies).toEqual([{ body: '{"text":"Thanks Ruben, the upper room is perfect.","all":true}', client: "web" }]);
  // The sent reply shows in place, with who it went to, and the field is back under it.
  await expect(page.getByRole("article").filter({ hasText: "Thanks Ruben, the upper room is perfect." })).toBeVisible();
  await expect(page.getByTestId("sent-to")).toHaveText("Sent to Ruben and Marloes. The conversation is in Keep.");
  await expect(page.getByTestId("reply-field")).toBeVisible();
});

test("the opened message stays open when the user's own replies come after it", async ({ page }) => {
  const msg = (id: string, from: typeof ruben, text: string, at: string) =>
    ({ id, threadId: "t3", receivedAt: at, from: [from], subject: "Freight routes", preview: text, unread: false, to: [felix], cc: [], text, attachments: [], streams: from === felix ? [] : ["inbox"] });
  const thread = [
    msg("m1", ruben, "First draft of the routes.", day(6)),
    msg("m2", ruben, "Second draft.", day(5)),
    msg("m3", ruben, "Third draft.", day(4)),
    msg("m4", ruben, "The final routes are attached.", day(3)),
    msg("s1", felix, "Thanks, reading them now.", day(2)),
    msg("s2", felix, "Looks good to me.", day(1)),
  ];
  await page.route("**/auth/me", (r) => json(r, { user: "felix" }));
  await page.route("**/api/v1/mail/streams/*", (r) => json(r, { items: [] }));
  await page.route("**/api/v1/mail/messages/m4", (r) => json(r, thread[3]));
  await page.route("**/api/v1/mail/threads/t3", (r) => json(r, { items: thread, to: [ruben], cc: [] }));

  await page.goto("/message/m4");
  await expect(page.getByText("The final routes are attached.")).toBeVisible();
  await expect(page.getByTestId("fold")).toHaveText("2 earlier messages");
  // m1 and s1 collapsed, m2 and m3 folded, m4 and the newest open.
  await expect(page.getByTestId("collapsed")).toHaveCount(2);
  await expect(page.getByRole("article")).toHaveCount(2);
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
