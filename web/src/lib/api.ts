// The web app's client of the Fluyo API. It sends the session cookie (never a token: the browser
// holds none) and Fluyo-Client: web on every call, which the API requires on writes as the CSRF guard.

export type Stream = "inbox" | "newsenders" | "updates" | "receipts" | "toreply" | "keep" | "remind" | "archive" | "trash";

/** What an action does to the conversations it is given. */
export type Action = "archive" | "delete" | "spam" | "unread" | "move" | "restore";

/** A message as an action found it: send a list of these to undo to put the messages back. */
export interface Before {
  id: string;
  mailboxIds: string[];
  seen: boolean;
  marks?: string[];
  remind?: string;
}

/** The piles a selection goes on: To reply, Keep and Remind me, by their API names. */
export type Pile = "to-reply" | "keep" | "remind";

/** A folder: the Inbox, the Archive, the trash, Junk (by role) or one made in any mail client. */
export interface Folder {
  id: string;
  name: string;
  role?: "inbox" | "archive" | "trash" | "junk";
}

/** What an action did: one result per id (error set when that one failed) and its undo list. */
export interface Managed {
  results: { id: string; error?: string }[];
  undo: Before[];
}

export interface Address {
  name?: string;
  email: string;
}

export interface Summary {
  id: string;
  threadId: string;
  receivedAt: string;
  from: Address[] | null;
  subject: string;
  preview: string;
  unread: boolean;
  /** The message has a file; in a list by conversation, any message of it has one. */
  hasAttachment?: boolean;
  /** When a message in Remind me comes back. */
  remindAt?: string;
  /** Remind me brought it back; true until it is opened. */
  back?: boolean;
  /** In a list by conversation: the messages in the conversation. */
  count?: number;
  /** In a list by conversation: everyone who wrote in it, oldest first, without the user. */
  participants?: Address[];
  /** Search: where it is, a stream, archive, trash, spam, sent or folder (then folder names it). */
  in?: string;
  folder?: string;
  /** Search: the piles it is on. */
  piles?: ("toreply" | "keep")[];
  /** Search: its attachments whose names hold a searched word. */
  matches?: string[];
}

/** A story of a newsletter in Updates, as list-stories and read-stories give it. */
export interface Story {
  /** The message id, a dot and the story's place in it. */
  id: string;
  messageId: string;
  sender: Address;
  receivedAt: string;
  unread: boolean;
  subject: string;
  title: string;
  /** The first paragraph, as text. */
  lead: string;
  /** A URL that may load now, or null. */
  picture: string | null;
  link: string;
  site: string;
  images: "none" | "blocked" | "allowed";
  /** The newsletter did not split: show it in its own layout. */
  whole: boolean;
  plain: boolean;
  /** Safe HTML, from read-stories only. */
  text?: string;
}

/** A search: the typed text, which may carry from:, has:attachment and in:, and the picked filters. */
export interface Search {
  q: string;
  from?: string;
  hasAttachment?: boolean;
  in?: string;
}

/** A conversation: its messages oldest first, and who a reply to everyone goes to. */
export interface Thread {
  items: Message[];
  to: Address[];
  cc: Address[];
}

export interface Message extends Summary {
  to: Address[] | null;
  cc: Address[] | null;
  replyTo: Address[] | null;
  text: string;
  attachments: Attachment[] | null;
  streams: Stream[] | null;
}

/** A message's HTML made safe for a sandboxed frame; html is empty for a message without HTML. */
export interface Article {
  id: string;
  html: string;
  images: "none" | "blocked" | "allowed";
  hero: string;
}

/** A file on a message or a draft: blobId names its bytes in the mail server. */
export interface Attachment {
  blobId: string;
  name: string;
  type: string;
  size: number;
}

export type FileKind = "image" | "pdf" | "sheet" | "doc" | "other";

/** An attachment in Files, with the message and conversation it came with; inside: a searched word is inside this message's files. */
export interface MailFile {
  blobId: string;
  name: string;
  type: string;
  kind: FileKind;
  size: number;
  messageId: string;
  threadId: string;
  from: Address[] | null;
  subject: string;
  receivedAt: string;
  inside?: boolean;
}

export interface FilesPage {
  files: MailFile[] | null;
  next?: string;
}

/** What New message sends or saves; draft names the saved version it replaces. */
export interface Draft {
  to?: Address[];
  cc?: Address[];
  bcc?: Address[];
  subject?: string;
  text?: string;
  attachments?: Attachment[];
  draft?: string;
  /** false: this message goes without the signature, true: with it; absent: as the person set it. */
  signature?: boolean;
}

/** A draft in the Drafts mailbox, whole. */
export interface SavedDraft {
  id: string;
  savedAt: string;
  to: Address[] | null;
  cc: Address[] | null;
  bcc: Address[] | null;
  subject: string;
  text: string;
  attachments: Attachment[] | null;
  signature?: boolean;
}

/** A draft in the Drafts list. */
export interface DraftSummary {
  id: string;
  savedAt: string;
  to: Address[] | null;
  subject: string;
  preview: string;
}

/** ApiError carries the status and the request id the server log and audit entry name. */
export class ApiError extends Error {
  status: number;
  requestId: string;
  /** Seconds the server asks to wait before trying again, from Retry-After on a 429. */
  retryAfter: number;
  constructor(status: number, message: string, requestId: string, retryAfter = 0) {
    super(message);
    this.status = status;
    this.requestId = requestId;
    this.retryAfter = retryAfter;
  }
}

/** One API call with the session cookie and Fluyo-Client: web; a page chunk with its own calls (the drive) uses it too. */
export async function call<T>(path: string, init: RequestInit = {}): Promise<T> {
  const headers = new Headers(init.headers);
  headers.set("Fluyo-Client", "web");
  headers.set("Accept", "application/json");
  if (init.body !== undefined && !headers.has("Content-Type")) headers.set("Content-Type", "application/json");
  let res: Response;
  try {
    res = await fetch(path, { ...init, headers, credentials: "same-origin" });
  } catch (err) {
    if (init.signal?.aborted) throw err; // the caller cancelled it: no error to show
    throw new ApiError(0, "Fluyo could not be reached.", "");
  }
  const requestId = res.headers.get("Fluyo-Request-Id") ?? "";
  if (!res.ok) {
    let detail = res.statusText;
    let id = requestId;
    try {
      const body = await res.json();
      detail = body.detail ?? detail;
      id = body.request_id ?? id;
    } catch {
      // Not JSON: /auth answers in plain text.
    }
    throw new ApiError(res.status, detail, id, Number(res.headers.get("Retry-After")) || 0);
  }
  if (res.status === 204) return undefined as T;
  return (await res.json()) as T;
}

export type Decision = "in" | "updates" | "receipts" | "block";

/** The person's signature: the template for everyone, their own fields, and what Fluyo adds under "-- " when they send. */
export interface Signature {
  template: string;
  name: string;
  role: string;
  phone: string;
  /** Whether the signature goes under new messages, and under replies and forwards. */
  addToNew: boolean;
  addToReplies: boolean;
  /** The identity's name; the signature uses it while name is empty. */
  accountName: string;
  email: string;
  signature: string;
  admin: boolean;
  /** The HTML signature for everyone (#80); mode empty: none. */
  html: HTMLSignature;
  /** The person's HTML signature as it is sent, sanitised by the server, the logo by its Fluyo URL. */
  signatureHtml: string;
  logo?: { url: string; type: string; size: number };
  /** set-signature-html only: what the server took out of the HTML code. */
  removed?: string[];
  /** Admins only: the accounts to preview the signature as. */
  people?: string[];
  /** The person's booking page link, the {booking} field; empty while the page is off. */
  booking: string;
}

/** A stretch of a weekday a booking page offers, as HH:MM clock times in its time zone. */
export interface Window {
  start: string;
  end: string;
}

export type Weekday = "mon" | "tue" | "wed" | "thu" | "fri" | "sat" | "sun";

/** How a person's booking page offers their time (calendar.Booking). */
export interface Booking {
  on: boolean;
  title: string;
  lengths: number[];
  hours: Record<Weekday, Window[]>;
  timeZone: string;
  bufferBefore: number;
  bufferAfter: number;
  noticeMinutes: number;
  aheadDays: number;
  maxPerDay: number;
}

/** The booking page as its settings show it: the rules, the link and whether serve can book. */
export interface BookingPage extends Booking {
  link: string;
  ready: boolean;
  name: string;
  /** The organisation's booking policy; aheadDays and noticeMinutes above are already cut to it. */
  policy: Policy;
  // The window and notice the person saved; aheadDays and noticeMinutes above are the ones that apply.
  own: { aheadDays: number; noticeMinutes: number };
}

/** The organisation's booking policy, set on the Admin page (calendar.Policy). */
export interface Policy {
  /** People may make a booking link and offer times in a mail. */
  allowed: boolean;
  /** Longest booking window in days, at most 56. */
  maxAheadDays: number;
  /** Shortest notice in minutes. */
  minNoticeMinutes: number;
  /** Outside agents may book through the API. */
  outsideAgents: boolean;
}

export interface Period {
  start: string;
  end: string;
}

/** What a booking page offers for one length. */
export interface Offers {
  name: string;
  title: string;
  timeZone: string;
  lengths: number[];
  minutes: number;
  until: string;
  slots: Period[];
  /** The style sheets the page loads, in order: the organisation's, then the person's. */
  styles?: string[];
}

/** The look of the public booking pages for everyone, set on the Admin page (calendar.PageStyle). */
export interface PageStyle {
  css: string;
  /** People may add their own style sheet on top. */
  peopleMayAdd: boolean;
  /** Outside domains pictures and fonts may come from. */
  domains: string[];
}

/** A person's own style sheet for their booking page (calendar.OwnStyle). */
export interface OwnStyle {
  css: string;
  /** The organisation lets people add their own; while off, a saved one is not served. */
  allowed: boolean;
  /** The organisation's sheet, which theirs goes on top of. */
  org: string;
  domains: string[];
}

export interface Booked {
  start: string;
  end: string;
  email: string;
  title: string;
  event?: string;
}

/** One booking made through the page, the API or an agent. */
export interface Made {
  event: string;
  start: string;
  end: string;
  name: string;
  email: string;
  via?: string;
  by: string;
  at: string;
}

/** The HTML signature: built from blocks, or HTML code with fields and {logo}. */
export interface HTMLSignature {
  mode: "blocks" | "code" | "";
  colour?: string;
  lines?: { text: string; bold?: boolean }[];
  links?: { text: string; url: string }[];
  code?: string;
}

/** One entry of the person's audit log; targets hold the sender and, for decide-sender, the decision. */
export interface AuditEntry {
  time: string;
  operation: string;
  agent?: string;
  targets?: string[] | null;
  status: number;
}

/** A calendar: the person's own or one shared with them; owner names whose it is. */
export interface Calendar {
  id: string;
  name: string;
  owner: string;
  mine: boolean;
  readOnly: boolean;
  default?: boolean;
  color?: string;
  /** A calendar of the organisation, shared with everyone by the admins. */
  org?: boolean;
}

/** A room, booked by inviting its address. */
export interface Room {
  id: string;
  name: string;
  email: string;
  description?: string;
}

/** A calendar of the organisation; shared: everyone reads it, else only the admins. */
export interface SharedCal {
  id: string;
  name: string;
  shared: boolean;
}

/** The calendar settings for everyone (Admin › Calendar). */
export interface OrgCalendar {
  /** What colleagues see of each other's default calendar. */
  colleagues: "details" | "busy";
  /** People whose calendar has the current setting. */
  applied: number;
  /** People whose calendar is shared with as many people as the server allows. */
  atLimit: number;
  calendars: SharedCal[] | null;
  rooms: Room[] | null;
}

/** An answer to an invitation, as the API spells it. */
export type Answer = "accepted" | "declined" | "tentative";

export interface Attendee {
  email: string;
  name?: string;
  organizer?: boolean;
  /** needs-action (no answer yet), accepted, declined, tentative or delegated. */
  status: string;
}

/** An event; a colleague's private one comes without a title, with start and end only. */
export interface CalEvent {
  id: string;
  calendarIds: string[] | null;
  title: string;
  start: string;
  end: string;
  privacy: "public" | "private" | "secret" | string;
  allDay?: boolean;
  timeZone?: string;
  location?: string;
  description?: string;
  organizer?: string;
  attendees?: Attendee[] | null;
  recurring?: boolean;
}

export interface NewEvent {
  title: string;
  start: string;
  end: string;
  timeZone?: string;
  location?: string;
  description?: string;
  private?: boolean;
  attendees?: Address[];
  calendar?: string;
}

export interface EventChange {
  title?: string;
  start?: string;
  end?: string;
  timeZone?: string;
  location?: string;
  description?: string;
  private?: boolean;
  addAttendees?: Address[];
  removeAttendees?: string[];
}

/** A period of busy or free time; title only where a shared calendar shows it. */
export interface Period {
  start: string;
  end: string;
  title?: string;
}

/** find-free-time: the common free periods, and each person's busy time, you first. */
export interface Free {
  slots: Period[] | null;
  people: { email: string; busy: Period[] | null }[] | null;
}

/** An offer of times as its sender gets it (calendar.OfferMade): the block to put in the mail. */
export interface OfferMade {
  link: string;
  urls: string[];
  options: string[];
  minutes: number;
  title: string;
  expires: string;
  booked?: string;
  text: string;
  html: string;
}

/** One time of an offer as the public page shows it: free or taken, nothing more. */
export interface OfferOption {
  start: string;
  end: string;
  free: boolean;
}

/** An offer of times as the public booking page shows it (calendar.OfferPage). */
export interface OfferPage {
  name: string;
  title: string;
  subject?: string;
  sent: string;
  timeZone: string;
  minutes: number;
  expires: string;
  booked: boolean;
  guest?: { name?: string; email?: string };
  options: OfferOption[];
  styles?: string[];
}

export interface Contact {
  id: string;
  name: string;
  emails: string[] | null;
  phones: string[] | null;
  organization?: string;
}

export interface ContactFields {
  name: string;
  emails: string[];
  phones: string[];
  organization: string;
}

const mail = "/api/v1/mail";
const cal = "/api/v1/calendar";
const post = (body?: unknown) =>
  ({ method: "POST", body: body === undefined ? undefined : JSON.stringify(body) }) as RequestInit;

/** Puts the conversations of ids on a pile (on; Remind me until at) or takes them off, per id with an undo list. */
const piles = (pile: Pile, ids: string[], on = true, at?: Date) =>
  call<Managed>(`${mail}/conversations/${pile}`, {
    method: on ? "PUT" : "DELETE",
    body: JSON.stringify(on && at ? { ids, at: at.toISOString() } : { ids }),
  });

/** One conversation on or off a pile: its own failure is the call's. */
async function pileOne(pile: Pile, id: string, on = true, at?: Date): Promise<Managed> {
  const res = await piles(pile, [id], on, at);
  const error = res.results[0]?.error;
  if (error) throw new ApiError(409, error, "");
  return res;
}

export const api = {
  /** Who is signed in; admin decides whether the Admin page shows (every admin operation checks again). */
  // documents: browser editing (Collabora Online) is on for this instance.
  me: () => call<{ user: string; admin?: boolean; documents?: "on" | "off" }>("/auth/me"),
  logout: () => call<void>("/auth/logout", { method: "POST" }),
  list: async (stream: Stream, limit = 50) =>
    (await call<{ items: Summary[] }>(`${mail}/streams/${stream}?limit=${limit}`)).items,
  /** Conversations matching s, newest first. */
  search: async (s: Search, limit = 50, signal?: AbortSignal) => {
    const p = new URLSearchParams({ q: s.q, limit: String(limit) });
    if (s.from) p.set("from", s.from);
    if (s.hasAttachment) p.set("hasAttachment", "true");
    if (s.in) p.set("in", s.in);
    return (await call<{ items: Summary[] }>(`${mail}/search?${p}`, { signal })).items;
  },
  read: (id: string) => call<Message>(`${mail}/messages/${encodeURIComponent(id)}`),
  /** A conversation; with trash, its messages in the trash instead. */
  thread: (threadId: string, trash = false) => call<Thread>(`${mail}/threads/${encodeURIComponent(threadId)}${trash ? "?trash=true" : ""}`),
  seen: (id: string) => call<void>(`${mail}/messages/${encodeURIComponent(id)}/seen`, { method: "PUT" }),
  /** Replies to message id; with all, to everyone in the conversation. */
  reply: (id: string, text: string, all = false, signature?: boolean) =>
    call<{ id: string }>(`${mail}/messages/${encodeURIComponent(id)}/reply`, {
      method: "POST",
      body: JSON.stringify({ text, all: all || undefined, signature }),
    }),
  piles,
  /** Puts the conversation of a message on To reply or Keep (on), or takes it off. */
  pile: (pile: "to-reply" | "keep", id: string, on = true) => pileOne(pile, id, on),
  keep: (id: string) => pileOne("keep", id),
  remind: (id: string, at: Date) => pileOne("remind", id, true, at),
  unremind: (id: string) => pileOne("remind", id, false),
  decide: (sender: string, decision: Decision) => call<void>(`${mail}/senders/decide`, post({ sender, decision })),
  undecide: (sender: string) => call<void>(`${mail}/senders/undecide`, post({ sender })),
  moveSender: (sender: string, stream: "inbox" | "updates" | "receipts") =>
    call<void>(`${mail}/senders/stream`, post({ sender, stream })),
  /** Moves every message of the stream to the Archive folder; the ids undo it with restore. */
  clear: async (stream: "updates" | "receipts") => (await call<{ ids: string[] }>(`${mail}/streams/${stream}/clear`, post())).ids,
  restore: (stream: "updates" | "receipts", ids: string[]) => call<{ ids: string[] }>(`${mail}/streams/${stream}/restore`, post({ ids })),
  /** Archives, deletes, marks spam or unread, moves (to folder) or restores the conversations of ids. */
  manage: (action: Action, ids: string[], folder?: string) =>
    call<Managed>(`${mail}/conversations/${action}`, post(folder ? { ids, folder } : { ids })),
  undo: (undo: Before[]) => call<void>(`${mail}/undo`, post({ undo })),
  deleteMessage: async (id: string) => (await call<{ undo: Before[] }>(`${mail}/messages/${encodeURIComponent(id)}`, { method: "DELETE" })).undo,
  unreadFrom: async (id: string) => (await call<{ undo: Before[] }>(`${mail}/messages/${encodeURIComponent(id)}/unread-from`, post())).undo,
  forward: (id: string, d: { to: Address[]; subject?: string; text: string; signature?: boolean }) =>
    call<{ id: string }>(`${mail}/messages/${encodeURIComponent(id)}/forward`, post(d)),
  /** Who to suggest in an address field, newest first, and the largest file the mail server takes. */
  composeInfo: () => call<{ people: Address[] | null; maxUpload: number }>(`${mail}/compose`),
  drafts: async () => (await call<{ items: DraftSummary[] }>(`${mail}/drafts?limit=100`)).items,
  draft: (id: string) => call<SavedDraft>(`${mail}/drafts/${encodeURIComponent(id)}`),
  /** Saves d in Drafts, in place of d.draft, and returns the new id. */
  saveDraft: async (d: Draft) => (await call<{ id: string }>(`${mail}/drafts`, post(d))).id,
  deleteDraft: (id: string) => call<void>(`${mail}/drafts/${encodeURIComponent(id)}`, { method: "DELETE" }),
  /** Sends a new message; with d.draft, that draft leaves Drafts once it is sent. */
  send: async (d: Draft) => (await call<{ id: string }>(`${mail}/messages`, post(d))).id,
  /** Stores a file to attach; a file over the mail server's limit answers 413. */
  upload: (f: File, signal?: AbortSignal) =>
    call<Attachment>(`${mail}/attachments?name=${encodeURIComponent(f.name)}`, {
      method: "POST", body: f, signal, headers: { "Content-Type": f.type || "application/octet-stream" },
    }),
  /** A page of Files from cursor; next is set while there is more, even after a page without files. */
  files: (q: string, kind: FileKind | "", cursor: string, limit: number, signal?: AbortSignal) => {
    const p = new URLSearchParams({ limit: String(limit) });
    if (q) p.set("q", q);
    if (kind) p.set("kind", kind);
    if (cursor) p.set("cursor", cursor);
    return call<FilesPage>(`${mail}/files?${p}`, { signal });
  },
  /** Where a file downloads: the session cookie signs a plain link in. */
  fileHref: (f: Pick<MailFile, "blobId" | "name" | "type">) => `${mail}/files/${encodeURIComponent(f.blobId)}?${new URLSearchParams({ name: f.name, type: f.type })}`,
  /** A file of a message as text, such as the invitation (text/calendar) in an invitation mail. */
  fileText: async (f: Pick<MailFile, "blobId" | "name" | "type">) => {
    let res: Response;
    try {
      res = await fetch(api.fileHref(f), { credentials: "same-origin", headers: { "Fluyo-Client": "web" } });
    } catch {
      throw new ApiError(0, "Fluyo could not be reached.", "");
    }
    if (!res.ok) throw new ApiError(res.status, res.statusText, res.headers.get("Fluyo-Request-Id") ?? "");
    return res.text();
  },
  /** The stories in Updates, newest newsletter first; offset and limit count stories. */
  stories: async (offset: number, limit = 30) => (await call<{ items: Story[] }>(`${mail}/updates/stories?offset=${offset}&limit=${limit}`)).items,
  /** Every story of one newsletter, with its text. */
  messageStories: async (id: string) => (await call<{ items: Story[] }>(`${mail}/messages/${encodeURIComponent(id)}/stories`)).items,
  /** Marks the updates read in one change; the undo list holds the ones that were unread. */
  markRead: async (ids: string[]) => (await call<{ undo: Before[] }>(`${mail}/updates/read`, post({ ids }))).undo,
  hidden: async () => (await call<{ senders: string[] | null }>(`${mail}/updates/hidden`)).senders ?? [],
  /** Hides a sender from the reading view (hide), or shows them again. */
  hide: (sender: string, hide = true) =>
    call<void>(`${mail}/updates/hidden`, { method: hide ? "PUT" : "DELETE", body: JSON.stringify({ sender }) }),
  article: (id: string) => call<Article>(`${mail}/messages/${encodeURIComponent(id)}/article`),
  /** Lets a sender's pictures on the web load (show), or blocks them again. */
  showImages: (sender: string, show = true) =>
    call<void>(`${mail}/senders/images`, { method: show ? "PUT" : "DELETE", body: JSON.stringify({ sender }) }),
  folders: async () => (await call<{ items: Folder[] }>(`${mail}/folders`)).items,
  folder: async (id: string, limit = 50) => (await call<{ items: Summary[] }>(`${mail}/folders/${encodeURIComponent(id)}?limit=${limit}`)).items,
  emptyTrash: async () => (await call<{ deleted: number }>(`${mail}/trash/empty`, post())).deleted,
  signature: () => call<Signature>("/api/v1/settings/signature"),
  signatureFields: (f: { name: string; role: string; phone: string; addToNew?: boolean; addToReplies?: boolean }) =>
    call<Signature>("/api/v1/settings/signature", { method: "PUT", body: JSON.stringify(f) }),
  /** Sets the signature for everyone; anyone but an admin gets 403. */
  signatureTemplate: (template: string) =>
    call<Signature>("/api/v1/settings/signature/template", { method: "PUT", body: JSON.stringify({ template }) }),
  /** Sets the HTML signature for everyone (admins only); removed says what the server took out. */
  signatureHtml: (html: HTMLSignature) => call<Signature>("/api/v1/settings/signature/html", { method: "PUT", body: JSON.stringify(html) }),
  /** Renders html for person (empty: you) without saving it. */
  previewSignatureHtml: (html: HTMLSignature, person = "", signal?: AbortSignal) =>
    call<{ signatureHtml: string; removed: string[] }>("/api/v1/settings/signature/html/preview", ({ ...post({ html, person }), signal })),
  /** Uploads the logo; over 1 MB answers 413, SVG or another type 415. */
  signatureLogo: (f: Blob) =>
    call<Signature>("/api/v1/settings/signature/logo", { method: "PUT", body: f, headers: { "Content-Type": "application/octet-stream" } }),
  deleteSignatureLogo: () => call<Signature>("/api/v1/settings/signature/logo", { method: "DELETE" }),
  booking: () => call<BookingPage>("/api/v1/settings/booking"),
  /** The booking policy for everyone; anyone but an admin gets 403. */
  policy: () => call<Policy>("/api/v1/admin/booking"),
  /** Replaces the booking policy for everyone; anyone but an admin gets 403. */
  setPolicy: (p: Policy) => call<Policy>("/api/v1/admin/booking", { method: "PUT", body: JSON.stringify(p) }),
  /** The calendar settings for everyone; anyone but an admin gets 403, an instance without the groups 409. */
  orgCalendar: () => call<OrgCalendar>("/api/v1/admin/calendar"),
  /** Sets what colleagues see of each other's calendars. */
  setOrgCalendar: (colleagues: OrgCalendar["colleagues"]) =>
    call<OrgCalendar>("/api/v1/admin/calendar", { method: "PUT", body: JSON.stringify({ colleagues }) }),
  /** Makes a calendar everyone reads and the admins change. */
  createSharedCalendar: (name: string) => call<SharedCal>("/api/v1/admin/calendar/shared", post({ name })),
  /** Shares an organisation calendar with everyone, or keeps it for the admins. */
  setSharedCalendar: (id: string, shared: boolean) =>
    call<SharedCal>(`/api/v1/admin/calendar/shared/${encodeURIComponent(id)}`, { method: "PATCH", body: JSON.stringify({ shared }) }),
  /** The look of the public booking pages for everyone; anyone but an admin gets 403. */
  pageStyle: () => call<PageStyle>("/api/v1/admin/booking/style"),
  /** Replaces the look for everyone; a sheet that loads from outside or is too large gets 400. */
  setPageStyle: (p: PageStyle) => call<PageStyle>("/api/v1/admin/booking/style", { method: "PUT", body: JSON.stringify(p) }),
  /** The person's own style sheet for their booking page. */
  ownStyle: () => call<OwnStyle>("/api/v1/settings/booking/style"),
  /** Replaces it; 403 while the organisation does not allow one, 400 for a sheet that breaks a rule. */
  setOwnStyle: (css: string) => call<OwnStyle>("/api/v1/settings/booking/style", { method: "PUT", body: JSON.stringify({ css }) }),
  /** Replaces the booking page's settings; turning it on the first time makes the key that books for visitors. */
  setBooking: (b: Booking) => call<BookingPage>("/api/v1/settings/booking", { method: "PUT", body: JSON.stringify(b) }),
  /** Gives the booking page a new link; the old one answers 404 from then on. */
  newBookingLink: () => call<BookingPage>("/api/v1/settings/booking/link", { method: "POST" }),
  bookings: async () => (await call<{ items: Made[] | null }>("/api/v1/calendar/bookings")).items ?? [],
  /** A booking page's free times, without signing in; minutes 0 is the page's first length. */
  bookingPage: (link: string, minutes = 0, after?: Date, before?: Date) => {
    const p = new URLSearchParams();
    if (minutes) p.set("minutes", String(minutes));
    if (after) p.set("after", after.toISOString());
    if (before) p.set("before", before.toISOString());
    return call<Offers>(`/api/v1/book/${encodeURIComponent(link)}?${p}`);
  },
  /** Books a time on a booking page, without signing in; 409 means the time was taken meanwhile. */
  book: (link: string, r: { start: string; minutes: number; name: string; email: string }) =>
    call<Booked>(`/api/v1/book/${encodeURIComponent(link)}`, { method: "POST", body: JSON.stringify(r) }),
  /** Offers a few times for one mail; the answer holds the block to put in it. */
  offerTimes: (r: { minutes: number; starts: string[]; timeZone?: string; subject?: string; guest?: { name?: string; email?: string } }) =>
    call<OfferMade>(`${cal}/offers`, post(r)),
  /** An offer of times you made; 404 for another's or one that ended. */
  offer: (link: string) => call<OfferMade>(`${cal}/offers/${encodeURIComponent(link)}`),
  /** The times offered in a mail, without signing in; 410 once its last day has passed. */
  offerPage: (link: string) => call<OfferPage>(`/api/v1/offer/${encodeURIComponent(link)}`),
  /** Books one of the times offered in a mail, without signing in; 409 means it is no longer free. */
  bookOffer: (link: string, r: { start: string; name: string; email: string }) =>
    call<Booked>(`/api/v1/offer/${encodeURIComponent(link)}`, post(r)),
  /** Your calendars, then those shared with you. */
  calendars: async () => (await call<{ items: Calendar[] | null }>(`${cal}/calendars`)).items ?? [],
  /** The rooms you can book, by name. */
  rooms: async () => (await call<{ items: Room[] | null }>(`${cal}/rooms`)).items ?? [],
  /** The events from after to before in every calendar you see, by start. */
  events: async (after: Date, before: Date, signal?: AbortSignal) => {
    const p = new URLSearchParams({ after: after.toISOString(), before: before.toISOString() });
    return (await call<{ items: CalEvent[] | null }>(`${cal}/events?${p}`, { signal })).items ?? [];
  },
  event: (id: string) => call<CalEvent>(`${cal}/events/${encodeURIComponent(id)}`),
  /** Creates an event; every attendee gets an invitation by mail. */
  createEvent: (e: NewEvent) => call<CalEvent>(`${cal}/events`, post(e)),
  /** Changes or moves an event; a new time asks every attendee again. */
  updateEvent: (id: string, c: EventChange) => call<CalEvent>(`${cal}/events/${encodeURIComponent(id)}`, { method: "PATCH", body: JSON.stringify(c) }),
  /** Deletes an event; for one you organise, the attendees get a cancellation. */
  deleteEvent: (id: string) => call<void>(`${cal}/events/${encodeURIComponent(id)}`, { method: "DELETE" }),
  /** How many invitations you have not answered yet: coming events organised by someone else, without Going, Maybe or No. */
  invitations: async () => (await call<{ count: number }>(`${cal}/invitations/count`)).count,
  respond: (id: string, status: Answer) => call<CalEvent>(`${cal}/events/${encodeURIComponent(id)}/respond`, post({ status })),
  /** When you and people are all free for minutes, within the working day, from after to before. */
  freeTime: (q: { people: string[]; after: Date; before: Date; minutes: number; timeZone?: string }, signal?: AbortSignal) =>
    call<Free>(`${cal}/free-time`, { ...post({ ...q, after: q.after.toISOString(), before: q.before.toISOString() }), signal }),
  /** Your contacts by name; with q, those whose name, company or address holds it. */
  contacts: async (q = "", signal?: AbortSignal) =>
    (await call<{ items: Contact[] | null }>(`/api/v1/contacts${q ? `?${new URLSearchParams({ q })}` : ""}`, { signal })).items ?? [],
  contact: (id: string) => call<Contact>(`/api/v1/contacts/${encodeURIComponent(id)}`),
  createContact: (c: ContactFields) => call<Contact>("/api/v1/contacts", post(c)),
  /** Changes a contact; emails and phones replace the old ones. */
  updateContact: (id: string, c: ContactFields) => call<Contact>(`/api/v1/contacts/${encodeURIComponent(id)}`, { method: "PATCH", body: JSON.stringify(c) }),
  audit: async (operation: string, since: Date) =>
    (await call<{ items: AuditEntry[] }>(`/api/v1/audit?operation=${operation}&since=${encodeURIComponent(since.toISOString())}&limit=1000`)).items,
};
