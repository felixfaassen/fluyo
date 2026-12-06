import { expect, test, type Page, type Route } from "@playwright/test";

const json = (route: Route, body: unknown, status = 200) =>
  route.fulfill({ status, contentType: "application/json", body: JSON.stringify(body) });

const png = "e2e/fixtures/picture.png";
const daysAgo = (n: number) => new Date(Date.now() - n * 86_400_000).toISOString();
const stadslab = { name: "Stadslab Utrecht", email: "news@stadslab.test" };
const pakhuis = { name: "Pakhuis Agenda", email: "agenda@pakhuis.test" };
const vakblad = { name: "Vakblad Binnenvaart", email: "redactie@binnenvaart.test" };
const long = (about: string) => Array.from({ length: 6 }, (_, i) => `<p>Paragraph ${i + 1} about ${about}.</p>`).join("");

type Story = ReturnType<typeof story>;
function story(messageId: string, i: number, sender: typeof stadslab, ago: number, subject: string, title: string, more: Record<string, unknown> = {}) {
  return {
    id: `${messageId}.${i}`, messageId, sender, receivedAt: daysAgo(ago), unread: true, subject, title,
    lead: `The first paragraph of ${title}, long enough to read as a lead.`, picture: null as string | null, link: "", site: "",
    images: "none", whole: false, plain: false, text: `<p>The first paragraph of ${title}.</p>${long(title)}`, ...more,
  };
}

// The stubbed mail store behind the magazine: its stories, the hidden senders, and every call made.
async function stub(page: Page, origin: string) {
  const pic = (m: string) => `${origin}/api/v1/mail/messages/${m}/pictures/p`;
  const s = {
    stories: [
      story("m1", 0, stadslab, 0, "Five street experiments for 2027", "A car-free school street in Lombok", { picture: pic("m1"), link: "https://stadslab.test/street", site: "stadslab.test" }),
      story("m1", 1, stadslab, 0, "Five street experiments for 2027", "Six parking spots became a garden", { picture: pic("m1") }),
      story("m1", 2, stadslab, 0, "Five street experiments for 2027", "One hub for every parcel in the old town"),
      story("m2", 0, pakhuis, 0, "December at the Pakhuis", "Repair café on 12 December", { images: "blocked" }),
      story("m2", 1, pakhuis, 0, "December at the Pakhuis", "A winter market with twenty makers", { images: "blocked" }),
      story("m3", 0, vakblad, 1, "Vakblad Binnenvaart, week 49", "Ports report for week 49", { unread: false }),
      story("m3", 1, vakblad, 1, "Vakblad Binnenvaart, week 49", "The new locks at Terneuzen", { unread: false }),
      story("m4", 0, vakblad, 3, "Vakblad Binnenvaart, week 48", "Low water holds barges at half load"),
    ] as Story[],
    hidden: [] as string[],
    calls: [] as string[],
  };
  const shown = () => s.stories.filter((x) => !s.hidden.includes(x.sender.email));
  const summary = (m: string) => {
    const x = s.stories.find((y) => y.messageId === m)!;
    return { id: m, threadId: m, receivedAt: x.receivedAt, from: [x.sender], subject: x.subject, preview: x.lead, unread: x.unread };
  };
  await page.route("**/auth/me", (r) => json(r, { user: "felix" }));
  await page.route("**/api/v1/mail/streams/*", (r) => {
    const name = new URL(r.request().url()).pathname.split("/").pop();
    return json(r, { items: name === "updates" ? [...new Set(s.stories.map((x) => x.messageId))].map(summary) : [] });
  });
  await page.route("**/api/v1/mail/updates/stories?*", (r) => {
    const q = new URL(r.request().url()).searchParams;
    const offset = Number(q.get("offset"));
    return json(r, { items: shown().slice(offset, offset + Number(q.get("limit"))).map((x) => ({ ...x, text: undefined })) });
  });
  await page.route("**/api/v1/mail/messages/*/stories", (r) => {
    const m = new URL(r.request().url()).pathname.split("/").at(-2);
    return json(r, { items: s.stories.filter((x) => x.messageId === m) });
  });
  await page.route("**/api/v1/mail/messages/*/pictures/*", (r) => r.fulfill({ status: 200, contentType: "image/png", path: png }));
  await page.route("**/api/v1/mail/updates/read", (r) => {
    const ids: string[] = r.request().postDataJSON().ids;
    s.calls.push(`read ${ids.join(",")}`);
    const undo = [...new Set(s.stories.filter((x) => ids.includes(x.messageId) && x.unread).map((x) => x.messageId))].map((id) => ({ id, mailboxIds: ["updates"], seen: false }));
    for (const x of s.stories) if (ids.includes(x.messageId)) x.unread = false;
    return json(r, { undo });
  });
  await page.route("**/api/v1/mail/undo", (r) => {
    const undo: { id: string }[] = r.request().postDataJSON().undo;
    s.calls.push(`undo ${undo.map((b) => b.id).join(",")}`);
    for (const x of s.stories) if (undo.some((b) => b.id === x.messageId)) x.unread = true;
    return r.fulfill({ status: 204 });
  });
  await page.route("**/api/v1/mail/updates/hidden", (r) => {
    const m = r.request().method();
    if (m === "GET") return json(r, { senders: s.hidden });
    const sender = r.request().postDataJSON().sender;
    s.calls.push(`${m === "PUT" ? "hide" : "show"} ${sender}`);
    s.hidden = m === "PUT" ? [...s.hidden, sender] : s.hidden.filter((h) => h !== sender);
    return r.fulfill({ status: 204 });
  });
  await page.route("**/api/v1/mail/senders/images", (r) => {
    const m = r.request().method();
    const sender = r.request().postDataJSON().sender;
    s.calls.push(`${m === "PUT" ? "pictures" : "block"} ${sender}`);
    for (const x of s.stories) if (x.sender.email === sender) [x.images, x.picture] = m === "PUT" ? ["allowed", pic(x.messageId)] : ["blocked", null];
    return r.fulfill({ status: 204 });
  });
  const message = (m: string) => ({ ...summary(m), to: [], cc: [], replyTo: [], attachments: [], streams: ["updates"], text: "The whole mail." });
  await page.route("**/api/v1/mail/messages/m1", (r) => json(r, message("m1")));
  await page.route("**/api/v1/mail/messages/m1/article", (r) => json(r, { id: "m1", html: "", images: "none", hero: "" }));
  await page.route("**/api/v1/mail/threads/*", (r) => json(r, { items: [message("m1")], to: [], cc: [] }));
  return s;
}

test("the magazine leads with a picture, groups the days, hints at blocked pictures, and marks a newsletter read once every story of it was scrolled past", async ({ page, baseURL }) => {
  const s = await stub(page, new URL(baseURL ?? "").origin);
  await page.setViewportSize({ width: 1280, height: 600 });
  await page.goto("/stream/updates?view=reading");
  const stories = page.getByTestId("story");
  await expect(stories).toHaveCount(8);
  await expect(page.getByText("What your newsletters wrote, story by story. 3 unread.")).toBeVisible();
  // The lead is the newest story with a picture; the rest sit under their day.
  await expect(stories.first()).toContainText("A car-free school street in Lombok");
  await expect(page.getByRole("heading", { level: 2 })).toHaveText(["Today", "Yesterday", "Earlier this week"]);
  await expect(page.getByRole("region", { name: "Today" }).getByTestId("pictures-blocked")).toContainText("Pictures from Pakhuis Agenda are not loaded");
  // A story is a link that shows it: the pointer, and a title that turns accent on hover.
  await expect(stories.first()).toHaveCSS("cursor", "pointer");
  const title = stories.first().locator(".title");
  const still = await title.evaluate((e) => getComputedStyle(e).color);
  await stories.first().hover();
  await expect(title).not.toHaveCSS("color", still);

  // A scroll the person did not make marks nothing.
  await page.evaluate(() => scrollTo(0, document.body.scrollHeight));
  await page.waitForTimeout(2500);
  expect(s.calls).toEqual([]);
  await page.evaluate(() => scrollTo(0, 0));

  // Scrolling to the end sees every story; the read newsletter m3 needs no mark.
  const end = page.getByText("That is everything from the last seven days.");
  await page.mouse.move(640, 300);
  for (let i = 0; i < 40 && (await end.boundingBox())!.y > 560; i++) await page.mouse.wheel(0, 300);
  await page.mouse.wheel(0, 300);
  await expect.poll(() => s.calls.flatMap((c) => c.replace("read ", "").split(",")).sort()).toEqual(["m1", "m2", "m4"]);
  await expect(page.getByTestId("status-line")).toContainText("marked read.");
  await expect(page.locator("[data-row] .dot")).toHaveCount(0);

  // Show pictures from Pakhuis Agenda: its stories come back with them, the hint goes.
  await page.getByRole("button", { name: "Show pictures from Pakhuis Agenda" }).click();
  await expect.poll(() => s.calls.at(-1)).toBe("pictures agenda@pakhuis.test");
  await expect(page.getByTestId("pictures-blocked")).toHaveCount(0);
  await expect(page.getByRole("link", { name: /Repair café on 12 December/ }).locator("img")).toBeVisible();
});

test("an opened story: j and k walk the stories, u goes back, reading every story of a newsletter marks it read, and Hide works", async ({ page, baseURL }) => {
  const s = await stub(page, new URL(baseURL ?? "").origin);
  await page.goto("/stream/updates?view=reading");
  await page.getByRole("link", { name: /Six parking spots became a garden/ }).click();
  await expect(page).toHaveURL(/\/updates\/story\/m1\.1$/);
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("Six parking spots became a garden");
  await expect(page.getByText("from “Five street experiments for 2027”")).toBeVisible();
  await expect(page.getByTestId("story-text")).toContainText("Paragraph 6 about Six parking spots became a garden.");
  await expect(page.getByRole("region", { name: "More from this newsletter" }).getByRole("link")).toHaveCount(2);

  await page.keyboard.press("k");
  await expect(page).toHaveURL(/\/updates\/story\/m1\.0$/);
  const site = page.getByRole("link", { name: "Read on stadslab.test" });
  await expect(site).toHaveAttribute("href", "https://stadslab.test/street");
  await expect(site).toHaveAttribute("target", "_blank");
  await page.keyboard.press("j");
  await page.keyboard.press("j");
  await expect(page).toHaveURL(/\/updates\/story\/m1\.2$/);
  // Every story of Stadslab's newsletter was open once: it is read.
  await expect.poll(() => s.calls).toEqual(["read m1"]);

  // j walks on into the next newsletter of the magazine.
  await page.keyboard.press("j");
  await expect(page).toHaveURL(/\/updates\/story\/m2\.0$/);
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("Repair café on 12 December");

  await page.keyboard.press("u");
  await expect(page).toHaveURL(/\/stream\/updates\?view=reading$/);
  await expect(page.getByTestId("story")).toHaveCount(8);

  // See the original mail opens the conversation; esc comes back to the magazine.
  await page.getByRole("link", { name: /A car-free school street in Lombok/ }).click();
  await page.getByRole("link", { name: "See the original mail" }).click();
  await expect(page).toHaveURL(/\/message\/m1\?from=reading$/);
  await page.keyboard.press("Escape");
  await expect(page).toHaveURL(/\/stream\/updates\?view=reading$/);

  // Hide a sender from an opened story: back to the magazine without their stories, and Undo brings them back.
  await page.getByRole("link", { name: /Repair café on 12 December/ }).click();
  await page.getByRole("button", { name: "Hide Pakhuis Agenda here" }).click();
  await expect(page).toHaveURL(/\/stream\/updates\?view=reading$/);
  await expect(page.getByTestId("status-line")).toContainText("Pakhuis Agenda is hidden from the reading view.");
  await expect(page.getByTestId("story")).toHaveCount(6);
  await page.getByTestId("status-line").getByRole("button", { name: "Undo" }).click();
  await expect(page.getByTestId("story")).toHaveCount(8);
  expect(s.calls.slice(-2)).toEqual(["hide agenda@pakhuis.test", "show agenda@pakhuis.test"]);
});

test("the magazine says when there is nothing to read", async ({ page, baseURL }) => {
  const s = await stub(page, new URL(baseURL ?? "").origin);
  s.stories = [];
  await page.goto("/stream/updates");
  await page.getByRole("link", { name: "Reading view" }).click();
  await expect(page.getByText("Nothing new to read")).toBeVisible();
  // esc goes back to the list.
  await page.keyboard.press("Escape");
  await expect(page).toHaveURL(/\/stream\/updates$/);
});
