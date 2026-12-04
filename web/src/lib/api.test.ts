import { afterEach, describe, expect, it, vi } from "vitest";
import { ApiError, api } from "./api";

function stub(status: number, body: unknown, headers: Record<string, string> = {}) {
  const fn = vi.fn(async () => new Response(body === undefined ? null : JSON.stringify(body), { status, headers }));
  vi.stubGlobal("fetch", fn);
  return fn;
}

afterEach(() => vi.unstubAllGlobals());

describe("api", () => {
  it("sends the cookie and Fluyo-Client: web, and returns the items", async () => {
    const fn = stub(200, { items: [{ id: "m1" }] });
    expect(await api.list("inbox", 10)).toEqual([{ id: "m1" }]);
    const [url, init] = fn.mock.calls[0] as unknown as [string, RequestInit];
    expect(url).toBe("/api/v1/mail/streams/inbox?limit=10");
    expect(init.credentials).toBe("same-origin");
    expect(new Headers(init.headers).get("Fluyo-Client")).toBe("web");
    expect(new Headers(init.headers).get("Authorization")).toBeNull();
  });

  it("posts a reply as JSON with the escaped id", async () => {
    const fn = stub(201, { id: "new" });
    expect(await api.reply("a/b", "Thanks")).toEqual({ id: "new" });
    const [url, init] = fn.mock.calls[0] as unknown as [string, RequestInit];
    expect(url).toBe("/api/v1/mail/messages/a%2Fb/reply");
    expect(init.method).toBe("POST");
    expect(init.body).toBe('{"text":"Thanks"}');
    expect(new Headers(init.headers).get("Content-Type")).toBe("application/json");
  });

  it("returns nothing on 204", async () => {
    stub(204, undefined);
    expect(await api.seen("m1")).toBeUndefined();
  });

  it("puts a selection on a pile and takes it off, with the reminder's time", async () => {
    const res = { results: [{ id: "m1" }, { id: "m2" }], undo: [] };
    const fn = stub(200, res);
    expect(await api.piles("to-reply", ["m1", "m2"])).toEqual(res);
    await api.piles("remind", ["m1"], true, new Date("2026-12-05T07:00:00Z"));
    await api.piles("keep", ["m1"], false);
    const sent = (fn.mock.calls as unknown as [string, RequestInit][]).map(([u, i]) => [u, i.method, i.body]);
    expect(sent).toEqual([
      ["/api/v1/mail/conversations/to-reply", "PUT", '{"ids":["m1","m2"]}'],
      ["/api/v1/mail/conversations/remind", "PUT", '{"ids":["m1"],"at":"2026-12-05T07:00:00.000Z"}'],
      ["/api/v1/mail/conversations/keep", "DELETE", '{"ids":["m1"]}'],
    ]);
  });

  it("fails one conversation's pile call with its own error", async () => {
    stub(200, { results: [{ id: "m1", error: "the conversation is not in Remind me" }], undo: [] });
    await expect(api.unremind("m1")).rejects.toThrow("the conversation is not in Remind me");
  });

  it("posts a reply to everyone with all", async () => {
    const fn = stub(201, { id: "new" });
    await api.reply("m1", "Thanks", true);
    expect((fn.mock.calls[0] as unknown as [string, RequestInit])[1].body).toBe('{"text":"Thanks","all":true}');
  });

  it("reads a thread's items and marks a message seen with PUT", async () => {
    const t = { items: [{ id: "a" }, { id: "b" }], to: [{ email: "r@x.test" }], cc: [] };
    let fn = stub(200, t);
    expect(await api.thread("t 1")).toEqual(t);
    expect(fn.mock.calls[0]).toEqual(["/api/v1/mail/threads/t%201", expect.anything()]);
    fn = stub(204, undefined);
    await api.seen("m1");
    const [url, init] = fn.mock.calls[0] as unknown as [string, RequestInit];
    expect([url, init.method]).toEqual(["/api/v1/mail/messages/m1/seen", "PUT"]);
  });

  it("posts the triage calls with their bodies", async () => {
    let fn = stub(204, undefined);
    await api.decide("eva@x.test", "updates");
    await api.undecide("eva@x.test");
    await api.moveSender("eva@x.test", "receipts");
    const sent = (fn.mock.calls as unknown as [string, RequestInit][]).map(([u, i]) => [u, i.method, i.body]);
    expect(sent).toEqual([
      ["/api/v1/mail/senders/decide", "POST", '{"sender":"eva@x.test","decision":"updates"}'],
      ["/api/v1/mail/senders/undecide", "POST", '{"sender":"eva@x.test"}'],
      ["/api/v1/mail/senders/stream", "POST", '{"sender":"eva@x.test","stream":"receipts"}'],
    ]);
    fn = stub(200, { ids: ["m1", "m2"] });
    expect(await api.clear("updates")).toEqual(["m1", "m2"]);
    expect(fn.mock.calls[0]).toEqual(["/api/v1/mail/streams/updates/clear", expect.objectContaining({ method: "POST", body: undefined })]);
    fn = stub(200, { ids: [] });
    expect(await api.restore("receipts", ["m1"])).toEqual({ ids: [] });
    expect((fn.mock.calls[0] as unknown as [string, RequestInit])[1].body).toBe('{"ids":["m1"]}');
  });

  it("turns an error body into ApiError with the request id", async () => {
    stub(502, { detail: "mail server error", request_id: "9c41e07b2a5d" });
    const err = await api.read("m1").catch((e) => e);
    expect(err).toBeInstanceOf(ApiError);
    expect(err).toMatchObject({ status: 502, message: "mail server error", requestId: "9c41e07b2a5d" });
  });

  it("falls back to the request id header for a plain-text error", async () => {
    vi.stubGlobal("fetch", vi.fn(async () => new Response("not signed in", { status: 401, headers: { "Fluyo-Request-Id": "abc" } })));
    await expect(api.me()).rejects.toMatchObject({ status: 401, requestId: "abc" });
  });

  it("reports an unreachable server as status 0", async () => {
    vi.stubGlobal("fetch", vi.fn(async () => { throw new TypeError("network"); }));
    await expect(api.me()).rejects.toMatchObject({ status: 0 });
  });
});
