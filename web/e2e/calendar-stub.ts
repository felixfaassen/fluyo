import type { Page, Route } from "@playwright/test";

// A calendar server in the browser for the calendar e2e tests: three colleagues at Bakker Advies who
// share their calendars with each other. A meeting lives once; each person sees it in their own
// calendar when they organise it or are invited (status their own), and in a colleague's shared
// calendar as account.id, without its title when it is private. The person signed in is who.
const json = (route: Route, body: unknown, status = 200) =>
  route.fulfill({ status, contentType: "application/json", body: JSON.stringify(body) });

export const people = {
  noor: { email: "noor@bakker.test", name: "Noor Bakker" },
  daan: { email: "daan@bakker.test", name: "Daan Mulder" },
  femke: { email: "femke@bakker.test", name: "Femke Hoogland" },
};
type Who = keyof typeof people;
const whoOf = (email: string) => (Object.keys(people) as Who[]).find((k) => people[k].email === email.toLowerCase());

interface Meeting {
  id: string;
  title: string;
  start: string;
  end: string;
  privacy: "public" | "private";
  location?: string;
  description?: string;
  organizer: Who;
  attendees: { who: Who; status: string }[];
}

export interface Server {
  who: Who;
  meetings: Meeting[];
  responses: { who: Who; id: string; status: string }[];
  ics: string;
  /** The organisation's calendar settings are on: a calendar shared with everyone, and a room. */
  org: boolean;
  /** Events in the organisation's calendar "Office closures". */
  closures: { id: string; title: string; start: string; end: string }[];
  /** When the room is booked. */
  roomBusy: { start: string; end: string }[];
}

export const room = { id: "r1", name: "Room Maas", email: "maas@bakker.test" };

export function server(): Server {
  return { who: "noor", meetings: [], responses: [], ics: "", org: false, closures: [], roomBusy: [] };
}

const has = (m: Meeting, w: Who) => m.organizer === w || m.attendees.some((a) => a.who === w);

/** The event as viewer sees it in owner's calendar. */
function view(m: Meeting, owner: Who, viewer: Who) {
  const shared = owner !== viewer;
  return {
    id: shared ? `${owner}.${m.id}` : m.id,
    calendarIds: [shared ? `${owner}.cal` : "cal"],
    title: shared && m.privacy === "private" ? "" : m.title,
    start: m.start,
    end: m.end,
    privacy: m.privacy,
    location: shared && m.privacy === "private" ? undefined : m.location,
    description: shared && m.privacy === "private" ? undefined : m.description,
    organizer: m.attendees.length ? people[m.organizer].email : undefined,
    attendees: shared && m.privacy === "private" ? [] : m.attendees.map((a) => ({ email: people[a.who].email, name: people[a.who].name, organizer: a.who === m.organizer || undefined, status: a.status })),
  };
}

function find(s: Server, id: string): { m: Meeting; owner: Who } | undefined {
  const [owner, mid] = id.includes(".") ? (id.split(".") as [Who, string]) : [s.who, id];
  const m = s.meetings.find((x) => x.id === mid);
  return m && has(m, owner) ? { m, owner } : undefined;
}

let next = 1;

function invitation(s: Server) {
  const m = s.meetings[0];
  const from = people[m?.organizer ?? "noor"];
  return {
    id: "invite", threadId: "invite", receivedAt: new Date().toISOString(), unread: false, streams: ["inbox"],
    from: [from], to: [people[s.who]], cc: [], subject: `Invitation: ${m?.title ?? ""}`, preview: "You are invited.", text: "You are invited.",
    attachments: [{ blobId: "ics1", name: "event.ics", type: "text/calendar", size: s.ics.length }],
  };
}

export async function stub(page: Page, s: Server) {
  await page.route("**/auth/me", (r) => json(r, { user: people[s.who].email }));
  await page.route("**/api/v1/mail/streams/*", (r) => json(r, { items: [] }));
  await page.route("**/api/v1/mail/folders", (r) => json(r, { items: [] }));
  await page.route("**/api/v1/mail/drafts?*", (r) => json(r, { items: [] }));
  await page.route("**/api/v1/mail/compose", (r) => json(r, { people: Object.values(people), maxUpload: 50_000_000 }));
  await page.route("**/api/v1/calendar/calendars", (r) =>
    json(r, {
      items: (Object.keys(people) as Who[]).map((w) =>
        w === s.who
          ? { id: "cal", name: people[w].name, owner: people[w].email, mine: true, readOnly: false, default: true }
          : { id: `${w}.cal`, name: people[w].name, owner: people[w].email, mine: false, readOnly: true },
      ).concat(s.org ? [{ id: "cals.office", name: "Office closures", owner: "calendars@bakker.test", mine: false, readOnly: true, org: true } as never] : []),
    }));
  await page.route("**/api/v1/calendar/rooms", (r) => json(r, { items: s.org ? [room] : [] }));
  // The invitations who has not answered: meetings organised by someone else, still needs-action. The
  // tests' meetings all lie ahead of the page's clock; the server leaves out those that ended.
  await page.route("**/api/v1/calendar/invitations/count", (r) =>
    json(r, {
      count: s.meetings.filter((m) => m.organizer !== s.who && m.attendees.some((a) => a.who === s.who && a.status === "needs-action")).length,
    }));
  await page.route("**/api/v1/calendar/events?*", (r) => {
    const p = new URL(r.request().url()).searchParams;
    const [after, before] = [new Date(p.get("after") ?? ""), new Date(p.get("before") ?? "")];
    const items = s.meetings
      .filter((m) => new Date(m.start) < before && new Date(m.end) > after)
      .flatMap((m) => (Object.keys(people) as Who[]).filter((w) => has(m, w)).map((w) => view(m, w, s.who)))
      .concat(s.org ? s.closures.filter((c) => new Date(c.start) < before && new Date(c.end) > after)
        .map((c) => ({ ...c, id: `cals.${c.id}`, calendarIds: ["cals.office"], privacy: "public" }) as never) : [])
      .sort((a, b) => a.start.localeCompare(b.start));
    return json(r, { items });
  });
  await page.route("**/api/v1/calendar/events", (r) => {
    const b = r.request().postDataJSON();
    const m: Meeting = {
      id: `ev${next++}`, title: b.title, start: new Date(b.start).toISOString(), end: new Date(b.end).toISOString(), privacy: b.private ? "private" : "public",
      location: b.location, description: b.description, organizer: s.who,
      attendees: b.attendees?.length ? [{ who: s.who, status: "accepted" }, ...b.attendees.map((a: { email: string }) => ({ who: whoOf(a.email) as Who, status: "needs-action" }))] : [],
    };
    s.meetings.push(m);
    return json(r, view(m, s.who, s.who), 201);
  });
  await page.route("**/api/v1/calendar/events/**", (r) => {
    const url = new URL(r.request().url());
    const respond = url.pathname.endsWith("/respond");
    const id = decodeURIComponent(url.pathname.split("/").at(respond ? -2 : -1) ?? "");
    const f = find(s, id);
    if (!f) return json(r, { detail: "not found" }, 404);
    const { m, owner } = f;
    const method = r.request().method();
    if (respond) {
      const status = r.request().postDataJSON().status;
      const a = m.attendees.find((x) => x.who === s.who);
      if (a) a.status = status;
      s.responses.push({ who: s.who, id: m.id, status });
      return json(r, view(m, owner, s.who));
    }
    if (method === "DELETE") {
      s.meetings = s.meetings.filter((x) => x !== m);
      return r.fulfill({ status: 204 });
    }
    if (method === "PATCH") {
      const c = r.request().postDataJSON();
      if (c.title) m.title = c.title;
      if (c.private !== undefined) m.privacy = c.private ? "private" : "public";
      if (c.start) {
        m.start = new Date(c.start).toISOString();
        m.end = new Date(c.end).toISOString();
        for (const a of m.attendees) if (a.who !== m.organizer) a.status = "needs-action";
      }
      return json(r, view(m, owner, s.who));
    }
    return json(r, view(m, owner, s.who));
  });
  // One invitation mail from the organiser of the first meeting, whose text/calendar part is s.ics.
  await page.route("**/api/v1/mail/messages/invite*", (r) => {
    if (r.request().url().includes("/seen")) return r.fulfill({ status: 204 });
    return json(r, invitation(s));
  });
  await page.route("**/api/v1/mail/threads/invite", (r) => json(r, { items: [invitation(s)], to: [], cc: [] }));
  await page.route("**/api/v1/mail/files/**", (r) => r.fulfill({ status: 200, contentType: "text/calendar", body: s.ics }));
  // Everyone is free all of the asked period, within 09:00 to 17:00 of each day.
  await page.route("**/api/v1/calendar/free-time", (r) => {
    const b = r.request().postDataJSON();
    const [after, before] = [new Date(b.after), new Date(b.before)];
    const slots: { start: string; end: string }[] = [];
    for (let d = new Date(after.getFullYear(), after.getMonth(), after.getDate()); d < before && slots.length < 50; d.setDate(d.getDate() + 1)) {
      const s9 = new Date(d.getFullYear(), d.getMonth(), d.getDate(), 9);
      const e17 = new Date(d.getFullYear(), d.getMonth(), d.getDate(), 17);
      const st = s9 < after ? after : s9;
      const en = e17 > before ? before : e17;
      if (en > st && [1, 2, 3, 4, 5].includes(d.getDay())) slots.push({ start: st.toISOString(), end: en.toISOString() });
    }
    const busy = (w: Who) => s.meetings.filter((m) => has(m, w)).map((m) => ({ start: m.start, end: m.end, ...(m.privacy === "private" && w !== s.who ? {} : { title: m.title }) }));
    const rooms = (b.people as string[]).filter((e) => e === room.email);
    const asked: Who[] = [s.who, ...(b.people as string[]).filter((e) => e !== room.email).map((e) => whoOf(e) as Who)];
    return json(r, { slots, people: [...asked.map((w) => ({ email: people[w].email, busy: busy(w) })), ...rooms.map((e) => ({ email: e, busy: s.roomBusy }))] });
  });
}
