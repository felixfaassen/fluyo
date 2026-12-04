import { afterEach, describe, expect, it, vi } from "vitest";
import { api, type Message } from "./api";
import { doneText, moveTargets, outcome, parseAddresses, pileText, replyTargets, unreadFrom } from "./manage";

const msg = (id: string, from: string, extra: Partial<Message> = {}): Message =>
  ({ id, threadId: "t", receivedAt: "", from: [{ email: from }], subject: "", preview: "", unread: false, to: null, cc: null, replyTo: null, text: "", attachments: null, streams: null, ...extra }) as Message;

afterEach(() => vi.unstubAllGlobals());

describe("manage", () => {
  it("says what an action did", () => {
    expect(doneText("archive", 3)).toBe("3 conversations archived. Search still finds them.");
    expect(doneText("archive", 1)).toBe("1 conversation archived. Search still finds it.");
    expect(doneText("move", 2, "Havenkwartier")).toBe("2 conversations moved to Havenkwartier.");
    expect(doneText("restore", 1)).toBe("The conversation is back in its stream.");
  });

  it("splits the results into done and failed", () => {
    expect(outcome({ results: [{ id: "a" }, { id: "b", error: "not found" }], undo: [] })).toEqual({ done: ["a"], failed: " One could not be changed." });
    expect(outcome({ results: [{ id: "a" }], undo: [] }).failed).toBe("");
  });

  it("puts the Inbox and the Archive before the folders people made, without trash and Junk", () => {
    const t = moveTargets([
      { id: "1", name: "Archive", role: "archive" },
      { id: "2", name: "Havenkwartier" },
      { id: "3", name: "Inbox", role: "inbox" },
      { id: "4", name: "Junk", role: "junk" },
      { id: "5", name: "Trash", role: "trash" },
    ]);
    expect(t.places.map((f) => f.name)).toEqual(["Inbox", "Archive"]);
    expect(t.folders.map((f) => f.name)).toEqual(["Havenkwartier"]);
  });

  it("reads addresses from a To field and drops what is no address", () => {
    expect(parseAddresses('ruben@example.nl; "Marloes Visser" <marloes@example.nl>, nonsense')).toEqual([
      { email: "ruben@example.nl" },
      { name: "Marloes Visser", email: "marloes@example.nl" },
    ]);
  });

  it("replies to a message's sender and recipients, without the user", () => {
    const m = msg("m1", "ruben@example.nl", { to: [{ email: "noor@example.nl" }, { email: "marloes@example.nl" }], cc: [{ email: "ines@example.nl" }] });
    expect(replyTargets(m, "Noor@example.nl")).toEqual({ to: [{ email: "ruben@example.nl" }, { email: "marloes@example.nl" }], cc: [{ email: "ines@example.nl" }] });
  });

  it("marks unread from a message on, leaving the user's own replies", () => {
    const c = [msg("a", "ruben@example.nl"), msg("b", "ruben@example.nl"), msg("c", "noor@example.nl"), msg("d", "marloes@example.nl")];
    expect(unreadFrom(c, "b", "noor@example.nl")).toEqual(["b", "d"]);
    expect(unreadFrom(c, "x", "noor@example.nl")).toEqual([]);
  });

  it("posts an action with its ids and a move with its folder", async () => {
    const fn = vi.fn(async () => new Response(JSON.stringify({ results: [], undo: [] }), { status: 200 }));
    vi.stubGlobal("fetch", fn);
    await api.manage("move", ["m1"], "box-1");
    const [url, init] = fn.mock.calls[0] as unknown as [string, RequestInit];
    expect(url).toBe("/api/v1/mail/conversations/move");
    expect(init.body).toBe('{"ids":["m1"],"folder":"box-1"}');
  });
});

describe("pileText", () => {
  it("says where a selection went on or off a pile", () => {
    expect(pileText("To reply", true, 3)).toBe("3 conversations on To reply.");
    expect(pileText("Keep", false, 1)).toBe("1 conversation taken off Keep.");
    expect(pileText("Remind me", true, 2, "tomorrow at 08:00")).toBe("2 conversations come back tomorrow at 08:00.");
    expect(pileText("Remind me", false, 2)).toBe("2 conversations are back in their streams.");
  });
});
