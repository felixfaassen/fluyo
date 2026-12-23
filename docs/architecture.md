# Architecture

Fluyo is its own product on top of three engines. Everything a person or an agent touches is
Fluyo code; the engines do the work that takes years to get right.

```mermaid
flowchart TB
  subgraph clients [Clients]
    direction LR
    web[Browser<br/>web app]
    cli[fluyo CLI and TUI]
    ai[AI tools through<br/>fluyo mcp proxy]
    mua[Apple Mail, Outlook,<br/>Thunderbird]
  end
  subgraph serve [fluyo serve]
    direction LR
    mcp[MCP server] --> api[API · web app<br/>audit log]
  end
  subgraph engines [Engines]
    direction LR
    stalwart[Stalwart<br/>mail, calendar,<br/>contacts, login]
    collabora[Collabora Online<br/>documents, optional]
    livekit[LiveKit<br/>meetings, planned]
  end
  web -->|HTTPS + JSON API| api
  cli -->|HTTPS + JSON API| api
  ai -->|MCP| mcp
  mua -->|IMAP / SMTP| stalwart
  api -->|JMAP + OIDC| stalwart
  api -.->|WOPI| collabora
  api -.->|room API| livekit
  classDef planned stroke-dasharray: 5 5
  class collabora,livekit planned
```

Standard mail clients also reach Stalwart directly over CalDAV and CardDAV, and the drive over
WebDAV.

## What Fluyo reuses and what it builds

An existing project stays only when it passes all four tests:

1. It is a closed engine behind a standard protocol.
2. Its concepts are the same as Fluyo's, so nothing needs hiding or working around.
3. It runs as one service.
4. Building it would take years, or its failures would stay invisible until data is lost.

| Part | Decision | License | Why |
| --- | --- | --- | --- |
| Mail, calendar, contacts, login | **Engine: Stalwart 1.x** | AGPL-3.0 | One binary behind JMAP, IMAP, SMTP, CalDAV, CardDAV and OIDC. Delivery, spam filtering and protocol edge cases are years of work |
| Office editing | **Engine: Collabora Online** | MPL-2.0 | Faithful .docx, .xlsx and .pptx rendering is decades of work. A black box behind WOPI |
| Video | **Engine: LiveKit** | Apache-2.0 | One Go binary. WebRTC media routing is a specialism |
| Drive | **Built: part of `fluyo serve`** | AGPL-3.0 | Existing drives bring their own concepts (spaces, personal drives, sync clients). The core is small; see [Drive](#drive) |
| Web UI | **Built from scratch**, designed in Claude Design before any screen is coded | AGPL-3.0 | This is the product. Bulwark's JMAP calls serve as a reference |
| Meet screen | **Built: one page on LiveKit's SDK** | AGPL-3.0 | A room, video tiles, screen sharing |
| Admin, CLI, TUI, MCP, audit | **Built** | AGPL-3.0 | The agent-native surface |
| Chat | **Later, built small if needed** | — | A full chat platform outweighs its use for 25 people |

The engine choices rest on the [research](research/2026-12-building-blocks.md). Each stays a
claim until the first spike in its milestone confirms it against running software. Stalwart is
checked in the [Stalwart spike](research/2026-12-stalwart-spike.md). Drive, documents and meet
follow the [decisions of December 2026](research/2026-12-drive-documents-meet.md#5-decisions).

**Login is Stalwart's built-in OIDC provider.** One account signs in to the web UI, the CLI and
OAuth-capable mail apps. Its end-session endpoint revokes nothing, so Fluyo revokes the grant at
`/auth/revoke` on every sign-out, and the admin signs a person out everywhere by deleting their
OAuth grants. Keycloak or Kanidm come in when an instance needs federation with another identity
provider or SCIM.

## The Fluyo layer

**One Go binary, `fluyo`.**

- `fluyo serve` runs the API, the MCP server, the drive, the scheduler and serves the web UI.
- `fluyo <module> <verb>` is the CLI (`fluyo mail list`, `fluyo drive search`).
- `fluyo tui` is the terminal UI.

CLI, TUI and MCP tools call the same functions, so an agent can do exactly what a person can.

**The CLI discovers before it asks.** A first run needs one input, a mail address. From there:

| What | How it is found |
| --- | --- |
| The Fluyo instance and its endpoints | DNS SRV records and `.well-known` documents for JMAP, CalDAV, CardDAV and OIDC |
| Login | OIDC device flow in the browser; the token goes into the operating system's keychain |
| Cluster for `fluyo upgrade` | The current `kubectl` context, with the detected distribution (Rancher Desktop, k3s, a cloud provider) |
| AI tools on the machine | Config files of Claude Code, Claude Desktop and other MCP clients; `fluyo mcp install` registers the server in each one found |
| Local model runners | A reachable Ollama or OpenAI-compatible endpoint on its default port |

`fluyo doctor` prints everything it found and what is missing. Each discovered value can be
overridden by a flag or the config file, and discovery only reads: it changes another tool's
configuration after an explicit command.

**Triage state lives in the mail store.** New senders, the three streams, To reply, Keep and
Remind me are mailboxes in Stalwart, and one Sieve script holds the sender decisions and files new mail on
delivery. A decision covers one address or, as `@example.com`, anyone at a domain; the script
tests addresses before domains, so an address decision wins. Standard mail clients see them as
folders, and Fluyo keeps no second copy of mail state.
Clearing Updates or Receipts moves their mail to the Archive folder; undoing a block takes back
only the mail marked with the keyword `$fluyo-blocked`, which the block decision sets when it
moves a sender's waiting mail to the trash. The audit entry of a decision holds the decision, so
the web's "Decided today" reads the audit log.

**Mail is handled per conversation.** Lists show one item per JMAP thread (`collapseThreads`),
the newest of its messages in the stream, so a new message puts the conversation on top. Triage
acts on the whole conversation: To reply and Keep put every received message of it in the
mailbox (the user's own replies stay in Sent only), and a new message joins them. Agents that
need single messages list with `?by=message`.

**Search is Stalwart's full-text index, by conversation.** `search` sends the words as JMAP's
`text` filter and the filters as `from`, `hasAttachment` and `inMailbox` (a pile also by its
keyword, so archived and deleted mail that was on it counts), with Junk and Drafts left out unless
asked for. Stalwart indexes subjects, bodies, senders and the text inside attachments, not
attachment names, so Fluyo reads the names of the newest 1,024 messages with an attachment itself
and merges those hits by date; a word only in an older attachment's name is not found. Stalwart
matches whole words and their stems, so the last word of the text also goes out with a `*`,
Stalwart's prefix match: `pak` finds Pakhuis while it is typed. Behind a `*` Stalwart loses the
stems (`rooms*` misses "room"), so the text as typed and the prefixed text go in one OR, in the same
query. A space after the last word, quotes around it
or a `*` the person typed leave it as typed. The web app searches as the person types: the Search
chip in the page head, `/` or the magnifier in the phone's top bar opens the results page with its
field focused, and that page searches again 250 ms after each pause,
keeps one request in flight (a newer one aborts the older) and, after a 429, 502, 503 or no answer,
keeps the last results on screen and tries once more after `Retry-After`. Stalwart's own rate limit
reaches every client as a 429 with Stalwart's `Retry-After` (at least a second), not as a 502.

**Archive, delete, spam and move take a conversation out of every stream and pile.** Each sets
the mailboxes of every received message of the conversation to the one target (the Archive
folder, the trash, Junk or a folder made in any client), keeps the user's own replies in Sent, and
creates the Archive or Junk folder with its JMAP role when it is missing. A message that leaves To
reply or Keep gets the keyword `$fluyo-toreply` or `$fluyo-keep`, so restore puts it back on
them. Restore has no stored origin: it sends the conversation to the stream the sender's decision
in the Sieve script names (Updates or Receipts), else the Inbox. Undo is a second call: every
action returns the messages it changed with their mailboxes and read state as they were, and
`undo` sets them back; the web holds that list for its toast, the CLI keeps the last one in
`undo.json` beside its config file. The Trash view counts and shows only the messages in the
trash, and emptying it destroys the messages that are in no other folder.

**The scheduler brings Remind me messages back.** A reminder moves the conversation from its
stream into Remind me and stores the due time on each of its messages, as the keyword
`$fluyo-remind-<unix seconds>`. Once a minute the scheduler in `fluyo serve` returns what is due:
JMAP keeps `receivedAt` fixed, so it imports the newest message of the conversation again into
the Inbox with `receivedAt` now, unread and marked `$fluyo-back` (the web's "Back for you" until
it is opened), and only then destroys the original; the older messages move back in place, so the
conversation keeps its order and stays one thread. A failure between the two leaves a duplicate,
never a loss. The same run follows new messages: one in a conversation in Remind me ends the
reminder, one in a conversation on To reply or Keep joins it, each change its own audit entry. It
repairs the Sieve script too, so triage recovers from a vacation response turned on in another
client within a minute. A reminder that fails to return does not hold up the follow check. The
check first collects the conversations in Remind me, To reply or Keep, then pages through the
stream messages of the last 48 hours, newest first, and loads only the conversations in both, in
batches of 256 ids per call: JMAP servers cap the ids of one get call (`maxObjectsInGet`,
Stalwart's default 500). Lists read the messages of their conversations the same way. An account
without a scheduler key gets the follow check when it reads a list, at most once a minute, so
there the change waits for the next look at a list; and the check looks back 48 hours, so a
message older than that when first seen (a server down for days) changes nothing.

The scheduler acts while the person is signed out, so it holds a credential per account: a
Stalwart API key the person's first reminder in the web app creates. Creating a key needs
Stalwart's security scope, so the web login asks for it on top of the mail scope
(`oidc.WebScopes`): the web session token can manage the person's own credentials. That token
stays in `fluyo serve`, the browser holds only the session cookie. CLI and agent tokens keep the
mail scope only, so a reminder from them before the key exists answers 409 and points to the
web app. Stalwart limits the
key to reading and moving mail and to the Sieve script (`permissions: Replace`); it cannot send,
read identities or change settings. The keys live in `scheduler.json` (mode 0600, written
atomically) on the `fluyo-data` volume, so they survive a restart. A first visit to Updates in the
web app creates the same key, so the scheduler splits new newsletters as they arrive (see Reading
Updates); a CLI or agent token never creates one. A stolen copy of that volume therefore gives read
and move access to the mail of every account that ever set a reminder or opened Updates in the web
app, until the
person or the admin revokes the key in Stalwart; a key Stalwart refuses is dropped. Fluyo holds
no admin credential for this. Rejected alternatives: Stalwart's admin, which controls every
account and setting; the person's refresh token, which rotates, expires after 30 idle days and
which the CLI and MCP never give the server; a due check on the person's next call, which does
not run while they are away and leaves IMAP clients without the returned message.

**Audit from the first line.** Every action through API, CLI, MCP or web UI lands in one
append-only log, including the actor (person or agent) and the instruction that caused it. The
log lives in `fluyo serve`, on a volume in the cluster next to Stalwart; CLI, MCP and web UI are
clients of that API, so no path to Stalwart bypasses it. Each entry carries the hash of the one
before it, so an edited or removed line shows. An agent acts for a person within the operations
that person granted it, bound to the agent's own OIDC client, or under an account of its own.
Details: [Audit and agents](cli.md#audit-and-agents).
Clients of the API send at most a few calls per account at once: Stalwart refuses an account's
requests beyond its concurrency limit, and the API then answers 502.

**Archiving and offboarding are built in the Fluyo layer.** Stalwart's own archiving, undelete and
mailbox-access audit trail belong to its enterprise edition, which Fluyo cannot redistribute.
Fluyo exports a leaver's mailbox over JMAP into an archive folder on the drive. Stalwart's
separate tool Vandelay writes the same kind of per-account archive (one SQLite file) and serves
as the reference.

**Deployment.** `deploy/` holds the Kubernetes manifests for the whole instance, pinned to exact
engine versions. Rancher Desktop is the first target; any EU provider follows.

## Web app and web login

The web app is a Svelte 5 single-page app in `web/`, built with Vite into `internal/web/dist` and
embedded in the `fluyo` binary. `fluyo serve` serves it at `/`: a path without a file of its own
(`/stream/keep`, `/message/<id>`) gets `index.html`, while `/api/`, `/auth/`, `/mcp` and
`/healthz` never fall back to it. The app calls the same API as the CLI and MCP, so every action
lands in the audit log, with client `web`. Its look comes from the design system's `tokens.json`,
copied unchanged into `web/src/design/`; see [Web app design](design.md) and
[`web/README.md`](../web/README.md).

Opening a conversation reads its newest message in the stream (`read-message`), loads the whole
conversation (`read-thread`), the person's own sent replies included, and marks it seen when any
of it was unread (`put-seen`). The reply field at its end answers everyone in the conversation
(`reply` with `all`). The CLI's
`fluyo mail read` and the TUI leave the seen state alone; `fluyo mail seen` sets it.

**Reading Updates.** The Updates page has a List and a Reading view (`/stream/updates?view=reading`):
a magazine of the stories in the newsletters of the last seven days, from `list-stories`, thirty
stories a page. The split runs in `internal/mail/split.go`, on the server: a newsletter's HTML is
cut into stories at the heading level it uses most, or at repeated cards that each hold one
picture, a bold title and a link (a row of products, a grid of articles), with layout tables
walked through and data tables kept. A text block before the first heading becomes a story titled
by its first sentence. The masthead, logos (at most 320 × 120), tracking pixels and the footer
(unsubscribe, privacy, address lines) are left out. Each story keeps a title, a lead (its first
paragraph as text), its first picture, its first web link and its text as safe HTML: paragraphs,
headings, lists, tables, bold, italics and links (`http`, `https`, `mailto`), nothing else, so the
browser shows it in the page without a frame. Plain-text mail is one story; a newsletter that
does not split is one story marked `whole`, which the web app shows in its sender's own layout.

The split is stored, one JSON file per message under `stories/<account>/` on the data volume
(`<account>` is a hash of the JMAP account id), written atomically. The scheduler's tick splits the
Updates mail of the last day that has no stored split yet, for each account with a scheduler key.
The first visit to Updates in the web app (`list-stories`, or `list-stream` of `updates`) creates
that key when the account has none, best effort: a key Stalwart refuses is audited as
`create-scheduler-key` with its status, and the page loads anyway. After a refusal (403) the
visits stop asking until Fluyo restarts, so Updates adds about one audit entry per restart for a
refused key; a reminder still asks.
Two first visits at once make one key. Without a key, or for
a newsletter that arrived before it, the split runs when the newsletter is first read, and is stored then. `SplitVersion` names the
rules: a stored split of another version is split again on read. A story's picture is resolved at
read time: one of the message itself always has a URL (`read-picture`), one on the web only for a
sender in `list-image-senders`, so allowing or blocking a sender's pictures needs no new split.
Stored splits of deleted messages stay until the folder is pruned; nothing prunes it yet.

A newsletter counts as read once each of its stories was seen: scrolled past (its bottom edge
passes the top of the window, or it is on screen when the end of the magazine shows) during a
scroll the person makes (wheel, touch, a scroll key or j/k), or opened. A hide, its undo, a reload
or the scrollbar marks nothing. Every two seconds, and on leaving the view, the app sends the
finished newsletters as one `mark-read` call, a single `Email/set` that sets `$seen` on those
messages alone, and its status line offers Undo (`z`) for that batch only. An opened story
(`/updates/story/<id>`, from `read-stories`) has its own keys: `j` and `k` walk the magazine's
stories, `u` goes back. Hiding a sender (`hide-sender`) adds the address or `@domain` to `hidden`
in the Sieve script's `fluyo-state` line, beside the decisions: `list-stories` and `read-updates`
leave those senders out with a `NOT from` filter, and their mail stays in Updates. Agents read the
same stories with the `list_stories` and `read_stories` MCP tools, or whole messages as text with
`read_updates`.

**Updates as articles.** A newsletter that did not split and the conversation page show a message with HTML in its
sender's own layout (`MailArticle.svelte`); plain-text mail stays text, and agents keep reading
text from `read-updates`. `read-article` returns the HTML sanitised on the server: the
`golang.org/x/net/html` parser with an allowlist of elements and attributes on top
(`internal/mail/article.go`). Scripts, event handlers, forms, `base`, `meta` and `srcset` go;
links keep `http`, `https` and `mailto` only; CSS with an escape, `image-set` or `expression` is
dropped and `@import` removed. Every URL to Fluyo itself (relative, protocol-relative or to its own
host) is dropped, because the frame is same-origin and carries the session cookie. The page shows
the result in an `<iframe sandbox="allow-same-origin" srcdoc>`: no scripts, forms or popups, and a
Content-Security-Policy meta tag (`default-src 'none'; script-src 'none'`) as a second lock.
Same-origin lets the page size the frame to its content, scale a layout wider than the reading
width, and open links itself with `window.open(url, "_blank", "noopener,noreferrer")`.

The message's own pictures (`cid:`) are served by `read-picture` under a fixed path, from that
message only (PNG, GIF, JPEG or WebP, never SVG), through JMAP Download. Pictures on the web are
blocked: the sanitiser drops their URLs and the CSP allows `img-src` from the message alone. "Show
images from this sender" (`show-images`) adds the address to `images` in the `fluyo-state` line;
then they load directly from the sender with `referrerpolicy="no-referrer"`, tracking pixels (1 or
2 px) removed, and the CSP adds `https:`. That is why the web app's own CSP allows `img-src
https:`: a srcdoc frame inherits it. `z` or `block-images` blocks them again. The hero above an
article is the first picture of the first three that is at least 400 px wide, with an aspect ratio
between 1:1 and 3:1; there is none while pictures are blocked.

**Writing a new message.** Write in the sidebar, the Write tab on a phone and `c` open New message
(`/compose`). To, Cc and Bcc take chips; as the person types, `compose-info` gives the people to
suggest, the senders and recipients of their newest 500 messages without their own addresses,
newest first, and the app shows at most eight that match on name or address. An address that is not
one stays marked and blocks Send with the reason. At each pause in typing the app saves the message
with `save-draft`: an `Email` in the Drafts mailbox with `$draft`, created in one `Email/set` with the
destroy of the version before, so Drafts holds the newest only and every other mail app sees it.
Drafts under Find (`list-drafts`) opens one again at `/compose/<id>` (`read-draft`). `send-message`
with `draft` sends it and then destroys that draft; Discard asks first and calls `delete-draft`. The
draft calls touch a message only when it is a `$draft` in Drafts, so no other id can be replaced or
deleted through them. Drafts stay outside the default agent grant: an agent reads them only when the
person grants `list-drafts` or `read-draft`.

**The address a message comes from.** Fluyo sends, drafts and signs from the identity whose
address is the account's own: the name of the account in the JMAP session, which Stalwart sets to
the account's primary address. Stalwart makes one identity per address the account may send from,
in alphabetical order, the address of every group the person is in included, so the first identity
can be a group's. Without an identity for the own address, sending fails with an error and nothing
goes out. Every surface (API, CLI, MCP, web) goes through the same `mail` function.

**A person's own addresses.** Stalwart lets a member of a group send from, and organise from, every
address of the group: its primary address, its aliases and its names on the domain's other names.
The session shows only the group's primary address, as an account of its own, and `Principal/get`
gives only a principal's primary address. Fluyo therefore asks `Principal/query` by address for
each identity and calendar address, 16 queries per request (Stalwart's `maxCallsInRequest`):
Stalwart resolves aliases and other domain names, and an address is the person's own when the
answer is their own account alone (`jmap.Client.OwnAddresses`). A reply to everyone and the people
to suggest leave only those out, so a group and its aliases stay recipients; the calendar's own
addresses decide who organises and who is invited. Sending, drafts and the signature match the
account's own address directly and ask the directory nothing. An invitation that went to an
address the directory gives another principal, a group, is the group's to answer, and answering
it names the group; an address that is nobody's, such as the person's old address after a rename,
gets the plain "not invited". A key that may not query the directory, such as the booking key, falls back to
the session: an address is the person's own unless another account in the session is named by it.
A booking key only organises one event from the host's own address, which the fallback leaves
exact.

**Calendar addresses after a rename.** Stalwart stores a person's calendar addresses
(`ParticipantIdentity`) once, when they are first read, and never refreshes them. After an admin
renames an account, mail sends from the new address, while the stored default calendar address is
still the old one, the new one is missing, and Stalwart sends no invitation for an event organised
from the old address (`TestOwnAddressesContract`). Fluyo organises from the account's own address,
as it sends from it, and whenever the stored default is another address, it makes the own address
the default with the person's token (`ParticipantIdentity/set`, creating it when missing), on the
first calendar call after the rename. A refused change other than the booking key's is logged and
tried again on the next call; two first calls at the same moment can leave a duplicate address,
which organises and receives the same. The booking key may not change them: a booking made with it
before the host's next calendar call is still organised from the new address and reaches the guest.

Files go up first with `upload-attachment` (the raw file as the request body) and are sent by the
blob id it returns. The limit is the mail server's own, `maxSizeUpload` in Stalwart's JMAP session
(50 MB by default): the app states it beside the paperclip and counts the files of one message
against it, and the API refuses a larger body with 413, by its Content-Length before reading and by
counting the bytes of one without. Stalwart also caps the uploads of one account within a short
time; a 429 from it reaches the app with Retry-After, as search does. The API holds a file in
memory while it passes it on.

**The HTML signature** (#80). Next to the plain-text template, the admin sets one HTML signature
for everyone (`set-signature-html`, admins only, audited): blocks (house colour, lines with fields,
links) that Fluyo turns into table markup with inline styles, or HTML code with fields and `{logo}`
(`internal/mail/htmlsig.go`). Code goes through the same link check as the article sanitiser (plus
`tel:` with a phone number) and a stricter allowlist: scripts, forms, style sheets and outside fonts
go, and the answer's `removed` says what went, so the editor can say it. An empty field takes its
`·` or `,` with it in blocks, and a line whose fields are all empty is left out; in code a line (up
to a `<br>`) with an empty field is left out, as in the plain text. `preview-signature-html` renders
it for any person who filled in their fields, without saving it.

Pictures in the code stay when their src is https or a `data:` PNG, JPEG or GIF, with their width,
height, alt, class and style. On saving, the server fetches each https picture once
(`internal/server/pictures.go`) and decodes each `data:` one, checks its type by content and its
size (at most 1 MB), and keeps a copy under a content-hash id next to the logo; the saved code then
holds `{picture:<id>}`. A picture that is too large, of another type or does not load is left out
with a note naming its host and the reason. The fetch is https only, without a proxy, with a short
timeout, reads at most 1 MB and one byte, and refuses to connect to loopback, private, link-local and
shared (100.64/10) addresses: the dialer checks the address it connects to, so a redirect or a DNS
answer cannot reach Stalwart or anything else inside the cluster. Style sheets stay out, so a
dark-mode variant hidden with `display:none` stays hidden and mail apps show the light picture.

The logo (`set-signature-logo`, a raw body) is PNG, JPEG or GIF, at most 1 MB, its type read from
its content; SVG is refused because Outlook and Gmail do not show it. The logo and the pictures live
in the settings file next to the template and are served without signing in at
`/signature/logo?v=<hash>` and `/signature/picture/<id>`, for pasted copies and the web app. When the
organisation has an HTML signature, `send-message`, `reply` and `forward` send
`multipart/alternative`: the text part with the plain signature, and a `multipart/related` HTML part
(the text, escaped, then `-- ` and the HTML signature) with each picture inside the message as
`cid:`, uploaded as a JMAP blob once per send. Attachments wrap it in `multipart/mixed`. Each person turns
the signature off for new messages or for replies and forwards (`noSignNew`, `noSignReplies` in
their settings), and `signature` on one message wins over that; a draft keeps the choice as the
keyword `$fluyo-unsigned` or `$fluyo-signed`. Drafts stay
plain, and compose stays plain text; the web app shows the rendered signature read-only under it. A
message with pictures in its signature may carry Stalwart's `hasAttachment` flag.

**The keyboard** works from page load with the same keys as the TUI (Mail canvas row 14; `?` or "All
keys" on a list page shows them). One handler in `App.svelte` takes every key, except while
typing in a field, while a dialog is open, or with Ctrl, Cmd or Alt held. Each list marks its rows
with `data-row` and `data-label`; one row is selected at a time, the first on a page just opened.
After an action takes a row away, the one below is selected, or the one above at the end; `a` and
`d` on an open conversation go back to the list with the next one selected. Focus in a row selects
it, so Tab and the selection stay the same row. The keys call the same API as the buttons (the
manage calls with their undo list, `decide-sender`, the piles), and `z` runs the Undo of the last
action. The status line's region is the app's one `role="status"`: it says the action with "Undo
with z", and where the selection went ("Lotte Smeets, Draft report v3, 2 of 4").

**The browser holds no token.** `fluyo serve` runs the OIDC authorization code flow with PKCE
against Stalwart itself and keeps the tokens:

| Route | What it does |
| --- | --- |
| `GET /auth/login` | Registers the web client with Stalwart on first use (redirect URI `<--public-url>/auth/callback`, kept in `web-client.json` in the data directory), remembers a PKCE verifier under a random state, sets the short-lived `fluyo_login` cookie (`SameSite=Lax`, bound to that state) and redirects to Stalwart's sign-in page |
| `GET /auth/callback` | Checks the state against the cookie, trades the code and verifier for tokens, asks Stalwart who signed in, starts a session and sets the `fluyo_session` cookie (`HttpOnly`, `SameSite=Strict`, and `Secure` when `--public-url` is https); on failure it redirects to `/login?error=denied`, `expired` or `unavailable` |
| `GET /auth/me` | `{"user": "<account>", "admin": <bool>, "documents": "on"\|"off"}` for a live session, 401 otherwise. `admin` decides whether the app shows the Admin page; `documents` whether it offers editing in the browser (`fluyo serve --documents-url`) |
| `POST /auth/logout` | Ends the session, revokes the grant at Stalwart's `/auth/revoke` and clears the cookie; needs `Fluyo-Client: web` |

These are browser routes and stay out of the OpenAPI document. The API accepts the session cookie
in place of a bearer token. A request with the cookie counts as `Fluyo-Client: web`, whatever the
header says, and is audited with the signed-in person as the actor. A write (any method other than
GET or HEAD) with the cookie also needs the header `Fluyo-Client: web`: a cross-site form cannot
set it, so it is the CSRF guard. When the access token has expired, the server refreshes it with
the refresh token; when that fails, the session ends and the app shows the login screen. One
session refreshes one request at a time, so parallel requests share one refresh, also when
Stalwart rotates refresh tokens. A session unused for 30 days, the default life of Stalwart's
refresh tokens, ends and is dropped at the next login.

Sessions live in the memory of `fluyo serve`, keyed by a random id: a restart signs everyone out,
and they do not span replicas. They move to the audit volume or to Stalwart when `fluyo serve`
runs more than one replica.

## Calendar and contacts

People and agents read and change calendars and contacts through the same API, CLI and MCP tools
as mail (`internal/calendar`). Every call is JMAP with the person's own token: JMAP for Calendars
and Contacts and the principals extension, decided per operation in the calendar spike
(`docs/research/2026-12-calendar-spike.md`, PR #100). CalDAV and CardDAV stay what third-party
apps use (Apple Calendar, Thunderbird, DAVx5); they see the same events and cards with the same
privacy filter. JMAP for Calendars is still an IETF draft, so the contract tests in
`internal/calendar` pin every call Fluyo makes and run after each engine bump.

| Operation | JMAP |
| --- | --- |
| `list-calendars`, `list-events`, `read-event` | `Calendar/get`, `CalendarEvent/query` (occurrences expanded) and `/get`, for the person's own account and every account shared with them, in one request |
| `create-event`, `update-event`, `delete-event` | `CalendarEvent/set` with `sendSchedulingMessages`: Stalwart writes and sends the invitation, update or cancellation itself |
| `respond-event` | `CalendarEvent/set` on the person's own participant in their copy; the organizer's copy follows |
| `count-invitations` | `CalendarEvent/query` in the person's own account for events that end after now with them as `participant`, the first 500 by start, and a `/get` of only `status`, `organizerCalendarAddress` and `participants`, in one request; JMAP has no filter on an answer, so Fluyo counts the events organized by someone else, not cancelled, where the person is still `needs-action`. A series counts once while an occurrence is still to come. The 500 keep the `/get` within Stalwart's `maxObjectsInGet` and the request one bounded call; since the participant filter also matches the events the person organizes, an invitation past their next 500 events is not counted |
| `find-free-time` | `Principal/query` by address for each colleague, then one `Principal/getAvailability` per person, all in one request; Fluyo computes the common free periods inside the working day |
| `list-contacts`, `read-contact`, `create-contact`, `update-contact` | `ContactCard/query`, `/get`, `/set` on the default address book |

**Rules Fluyo adds on top of Stalwart.**

- **Colleagues are found by address.** The install switches on `allowDirectoryQueries` in
  `x:Sharing`, so `Principal/query` turns an address into the principal id
  `Principal/getAvailability` needs, for every colleague on the instance, including one who only
  uses Outlook or a phone app. Colleagues within the organisation may find each other; no extra
  secret or admin key sits in `fluyo serve`.
- **Private is `private`.** Fluyo's private event is JSCalendar `privacy: "private"`: colleagues
  see start and end only. Fluyo never writes `secret`, because Stalwart leaves secret events out of
  busy time, so colleagues could plan over them. A secret event from another app shows as it comes.
- **Invitees as needs-action.** Every attendee Fluyo adds gets `participationStatus:
  "needs-action"` and `expectReply: true`; otherwise Stalwart sends them nothing.
- **A new time asks again.** When start, end or time zone change, every attendee but the
  organizer goes back to needs-action with `expectReply: true` in the same `CalendarEvent/set`;
  Stalwart itself would keep the old answers.
- **Ids from the write.** After a `/set` Fluyo reads the item by the id the answer gives, never by a
  query: the search index lags a write by a moment.
- **Answer links reach the instance.** The install sets `httpRsvpUrl` in `x:CalendarScheduling` to
  `<public URL>/calendar/rsvp`, so the accept and decline links in an invitation open the public
  URL instead of the server hostname.
- **Sharing beyond 10 people.** A calendar takes at most 10 sharees; a group counts as one, so
  sharing goes to groups first.

**Ids.** An event or calendar in an account shared with the person carries its account in front:
`<account>.<id>` (a JMAP id holds no dot). One id is all a client or agent passes around.

**Sign-in scopes.** Calendars and contacts need their own OIDC scopes
(`urn:ietf:params:oauth:scope:calendars` and `…:contacts`). A token from before them reaches no
calendar method; the API then answers 401, and the next `fluyo login`, `fluyo mcp login` or web
sign-in asks for the new scopes, registering a new client where Stalwart refuses them for the old one.

**In the web app.** Calendar (`/calendar`), Plan a meeting (`/calendar/plan`) and Contacts
(`/contacts`) call the same API (#96; [Web app design](design.md), Calendar canvas rows 1 to 4). The web app
keeps no calendar state of its own: a colleague's calendar beside yours is a calendar shared with
you, and the colleagues switched off are kept on the device. The organisation's calendars sit beside
yours one by one, and each room as a chip that starts off; a room switched on shows its busy time
from `find-free-time` ([Calendars for everyone](#calendars-for-everyone)). An invitation mail shows its card from
the message's `text/calendar` part: the app reads the part, finds the event in the person's own
calendar by start and title, and answers with `respond-event`. The count beside Calendar in the
sidebar is `count-invitations`, like unread mail: it loads with the other sidebar counts and again
on every refresh, drops at once when the person answers an invitation that had no answer yet (in
the event panel or the invitation card), and shows nothing at zero.

### Calendars for everyone

The Admin page's Calendar section (Calendar canvas row 6, #122) sets what colleagues see of each other's
default calendar, makes calendars everyone reads, and lists the rooms. The routes come from the
organisation calendar spike (`docs/research/2026-12-org-calendar-spike.md`, PR #117).
`fluyo serve` holds no Stalwart admin key here either: every change is made with the token of the
person it concerns, and the admin's work in Stalwart happens at install time.

- **Two groups, made by the install.** `deploy/install.sh` (and so `fluyo upgrade`) makes the group
  `everyone-<random>` (every `User` account but `admin` and `smoke`) and the group `calendars` (the
  accounts in `--admins`), and keeps their members in step on every run, by patch, so a person's
  other groups stay ([deploy](deploy.md#groups-for-everyone)). The API learns their addresses from
  `--everyone-group` and `--calendars-group` (ConfigMap `fluyo-instance`); without them the
  operations below answer 409.
- **What colleagues see.** The admin's choice and a version live in `settings.json` (`@org`). At a
  web sign-in, and on the person's next list read in the web app (`list-stream`,
  `list-calendars`, at most once a minute like the follow check), Fluyo compares the version it last
  applied for that person. When it differs, it looks up the group with `Principal/query` by its
  address, checks with `Principal/get` that the answer is one principal of type `group`, and
  patches only `shareWith/<id>` on the person's default calendar:
  `{"mayReadFreeBusy":true,"mayReadItems":true}` for titles, times and places, `null` for only
  free and busy (busy time is open to every user anyway). No id is kept in config: a wrong id lands
  on whichever account owns it. A calendar already at Stalwart's 10 sharees answers "Maximum number
  of shares per item exceeded"; Fluyo records that person as at the limit, tries again at their
  next sign-in, and the Admin page counts both groups of people. Each change is an audit entry
  `share-calendar-org` in the person's log. A person who never opens the web app keeps their
  calendar as it was.
- **Calendars shared with everyone.** `create-shared-calendar` is `Calendar/set create` in the
  `calendars` group's account with the admin's own token, `shareWith` the everyone group with read
  rights; only members of `calendars` can change it. `set-shared-calendar` patches that one entry
  (board meetings: the admins only). Their events are added like any other, with the calendar's id.
- **Rooms.** The admin makes rooms in Stalwart (resource, kind `room`, automatic booking).
  `list-rooms` is `Principal/query` with `type: location`; an event books a room by inviting its
  address, and Stalwart accepts a free time or declines a clash. The web app shows a room's busy
  time beside yours with `find-free-time`.
- **The group accounts stay out of Fluyo's lists.** Stalwart puts both groups in every member's
  session with full rights. `list-calendars` and `list-events` leave the everyone account out whole,
  and the `calendars` account's own default calendar; its other calendars come with `org: true`.
  Mail lists read the person's own account only, and the From choices and the calendar's own
  addresses leave every group address out ([The address a message comes
  from](#the-fluyo-layer)). That hiding is Fluyo's own: IMAP, CalDAV and JMAP clients such as
  Thunderbird and DAVx5 still show both accounts to their members and offer the group's address as
  a From.

| Operation | JMAP |
| --- | --- |
| `get-admin-calendar`, `set-admin-calendar` | `settings.json`; `Principal/query` and `/get` for the group, `Calendar/get` and `/set` on the admin's own default calendar; `Calendar/get` in the `calendars` account; `Principal/query` for rooms |
| `create-shared-calendar`, `set-shared-calendar` | `Calendar/set` in the `calendars` group's account |
| `list-rooms` | `Principal/query` `type: location` and `Principal/get` |

### Booking page

Every person can turn on a booking page (Calendar canvas row 5): a stable, unguessable link,
`<public URL>/book/<26 base32 characters>`, that `fluyo serve` serves without a sign-in. A visitor
picks a length, a day and a free time, then gives a name and address; the event lands in the
host's calendar and the visitor gets an invitation. The link fills the `{booking}` field of the
signature for everyone, and its line drops out while the page is off.

- **Settings.** Hours per weekday, the lengths a visitor can pick, free time before and after,
  shortest notice, how far ahead and a daily cap (`calendar.Booking`) live in the person's entry of
  `settings.json`, with the link token, which is made once and kept when the page goes off and on.
  `get-settings-booking` and `put-settings-booking` in the API, `fluyo booking show|set`, and the
  `booking_page` and `set_booking_page` tools. A page reaches at most 8 weeks ahead, so one slot
  list (at most 62 days, never cut short) always holds its whole reach; the web page asks for one
  month at a time. `new-booking-link` (`fluyo booking new-link`, the web app) gives the page a new
  link when the old one draws abuse; the old one answers 404, also in mail already sent. It has no
  MCP tool: breaking the link in sent mail is the person's own call.
- **One rule set.** `calendar.Booking.Slots` lists the bookable times and `Booking.Free` checks one
  start against the same rules: inside a window of the day in the host's time zone (a clock change
  included), the host's busy time from `Principal/getAvailability` clear with the buffers around
  it, at least the notice away, at most the reach ahead, room under the daily cap. The grid steps
  from each window's start by the length plus the larger buffer; `Free` takes any 5-minute start,
  so offered times in a mail can reuse it. Every way in books through `Calendar.Book`, which
  checks again right before `CalendarEvent/set`. The event's title, which becomes the subject of
  the invitation from the host's own address, holds the visitor's name with web addresses taken out
  and cut to 60 characters. The visitor's address must be one address: one `@`, no whitespace,
  control characters, `,` or `;`.
- **The booking key.** Visitors come while the host is away, so `fluyo serve` books with a Stalwart
  API key per host, kept in `bookings.json` on the data volume (mode 0600, written atomically).
  The host's first save with the page on, in the web app, creates it: only the web session holds
  Stalwart's security scope, so the CLI and agents get 409 until then. The key may do only what a
  booking needs (`authenticate`, `jmapCalendarGet`, `jmapCalendarEventGet`,
  `jmapCalendarEventCreate`, `jmapPrincipalGetAvailability`, `jmapParticipantIdentityGet` and
  `calendarSchedulingSend`, which sends the invitation and is apart from `emailSend`). It is
  separate from the scheduler's key, which stays unable to send. A key Stalwart refuses before the event is made is tried
  once more, so a short outage of Stalwart's sign-in leaves the page on; refused twice, it is
  dropped and the page answers 404 until the host saves it on again. A refusal after
  `CalendarEvent/set` made the event, while reading it back, counts as booked: the invitation is
  out, so the visitor hears it went through and the host's list holds it. Making a key destroys the
  account's older booking keys in the same `x:ApiKey/set`, so no dropped key stays usable.
- **Booking as the host.** The event is the host's, with the visitor as attendee in needs-action
  and `expectReply`, sent with `sendSchedulingMessages`: Stalwart writes the invitation. Bookings
  for one host run one at a time, so two visitors cannot take the same time.
- **Public operations.** `get-booking-page` and `book-slot` (`/api/v1/book/{link}`) carry no
  security and skip the sign-in middleware. They answer only free or taken: an unknown link, a page
  that is off and a refused key are all 404, every reason a time is not bookable is the same 409.
  Outside agents book through `book-slot` by the same rules and may name themselves in `agent`;
  the host sees that name in their list.
- **Abuse limits.** In memory, per fixed window: 60 page views per address per 10 minutes and 600
  per page per hour (counted once the link is known, so random links add nothing); 10 booking
  attempts per address per hour; 3 bookings per visitor mail address and 20 per page per day,
  counting only bookings that went through, checked and counted under the host's lock, so taken
  attempts cannot close a page or block an address and parallel requests cannot pass a limit
  together; and at most 100 coming bookings per page. Over a limit the answer is 429 with
  `Retry-After`. The address is the connection's remote address, an IPv6 address by its /64; the
  install keeps it with `externalTrafficPolicy: Local`. Behind a proxy it is the proxy's, which
  then limits everyone together until Fluyo reads a trusted forwarded header (#19). Each limit
  has a limiter of its own. The two per address hold at most 100,000 keys, and at most 1,000 of one
  IPv6 /48, so one prefix cannot fill them: ended windows are swept at most once a minute, and while
  one is full a new address is refused until the next sweep. Addresses it holds, page views and
  every page's and guest address's limits go on as before.
- **Audit.** Every booking through the page writes a `book-slot` entry in the host's audit log,
  taken or not, with client `booking`, the agent's name when one gave it, and as targets the event,
  the visitor's address and the start. The host's own `create-booking` (`fluyo booking book`, the
  `book_slot` tool) is audited like every call, and so is the key's creation (`create-booking-key`).
- **Agents.** The person's own agent uses `list_booking_slots` to offer times and `book_slot` to
  book the one someone picked; a time gone meanwhile comes back as an instruction to offer another.

### Booking policy

An admin sets one policy for every booking link (#105, Calendar canvas row 6), on the Admin page of the web
app, with `fluyo admin booking show|set`, or with the `booking_policy` and `set_booking_policy`
tools. `get-admin-booking` and `set-admin-booking` (`/api/v1/admin/booking`) answer 403 to anyone not
in `fluyo serve --admins` and are audited like every call. The policy (`calendar.Policy`) lives in the
organisation's entry of `settings.json`; without one it is the default: links allowed, 8 weeks, no
notice of its own, outside agents allowed. The policy and the signature share that entry, so each
writer changes its own field under the settings lock (`Settings.Update`).

- **Allowed.** Off: every booking page and offer answers 404, as a page that is off does, the
  `{booking}` line drops out of signatures, offering times answers 403, and a mail that still carries
  an older offer goes out without its buttons. A person still saves their page, on or off: it stays
  off by policy. Turning it on makes its key as always (from the web app; a token without a key
  answers 409), so the page answers as soon as links are allowed. A page that is on without its key
  says "Save once in the web app to finish turning your page on." The host's own `create-booking` and `list-booking-slots` keep working.
- **Window and notice.** Every page and offer keeps to them through `Policy.Apply`: a person's
  `aheadDays` is cut to `maxAheadDays` and their `noticeMinutes` raised to `minNoticeMinutes`. Their own
  settings stay stored as they saved them, so a looser policy later gives them back:
  `get-settings-booking` shows the values that apply, the policy, and under `own` the window and
  notice the person saved, and the web app and `fluyo booking set` send `own` back unless the person
  picks a window or notice themselves. `offer-times` refuses a
  time sooner than the notice or past the window (400), and an option of an offer made before the
  policy changed is taken from then on.
- **Outside agents.** Off: `book-slot` and `book-offer` with `agent` answer 403, and the refusal is in
  the host's audit log like every attempt. A visitor on the page itself sends no agent.
- **Calendar settings.** What colleagues see of each other's calendars and which calendars everyone
  shares wait for #113: Fluyo acts with each person's own token and Stalwart holds no setting for the
  whole organisation, so the Admin page shows no calendar section yet.

### Booking page style

The public booking and offer pages take an organisation's or a person's own look (#104): an admin
sets one style sheet for everyone, whether people may add their own on top, and the outside domains
pictures and fonts may come from; a person adds their own sheet when that is allowed. The app itself
keeps the Fluyo design system. [Booking page style](booking-style.md) lists the class names and the
rules for people who write the sheets; this is how it works.

- **Storage and operations.** `calendar.PageStyle` lives in the organisation's entry of
  `settings.json` (`get-admin-booking-style`, `set-admin-booking-style` at
  `/api/v1/admin/booking/style`, 403 to anyone not in `--admins`), a person's sheet in their own
  entry (`get-settings-booking-style`, `put-settings-booking-style`). Both writers change their own
  field with `Settings.Update` and are audited like every call. The CLI has `fluyo admin booking
  style|set-style` and `fluyo booking style|set-style`, MCP the `org_booking_style`,
  `set_org_booking_style`, `booking_page_style` and `set_booking_page_style` tools.
- **Checked when saved.** `calendar.CheckCSS` refuses a sheet over 64 KB, any `@import`, `image-set()`
  and `src()`, the name `fluyo-pin`, and a `url()` to anything but a `data:image/` or `data:font/`
  URL, a fragment, or https on an allowed domain or its subdomain. It scans as CSS Syntax 3
  tokenises: CR, CR LF and FF normalised to LF and NUL to U+FFFD first, comments skipped, escapes
  decoded, and a quoted `url()` argument read as a string, after which the scan goes on as the
  browser's does. The answer is 400 and names what is wrong. A person's sheet is checked against the domains at the time;
  a domain the admin takes away later is blocked by the CSP.
- **Served.** `get-booking-page` and `get-offer` list the sheets to load in `styles`: the
  organisation's at `/api/v1/style/org.css`, then the person's at `/api/v1/book/{link}/style.css` or
  `/api/v1/offer/{link}/style.css`, each only when there is one (the person's only while allowed).
  They are public, `text/css`, `no-cache` and `nosniff`. The booking page adds them as `<link>`
  elements after its own styles and removes them when it goes, so they never reach the app.
- **Content-Security-Policy.** `/book/` and `/t/` get their own policy from the web handler
  (`web.PublicCSP`): scripts, styles and requests only from Fluyo, no inline styles, pictures and fonts
  from Fluyo, `data:` and the allowed domains, no framing. The app's own pages keep their policy.
- **Controls stay visible.** After the custom sheets the page loads `/book-pin.css`, which pins the
  properties that hide or disable an element (the list is in
  [Booking page style](booking-style.md#what-a-sheet-cannot-change)) on the booking controls, the
  privacy line and every element around them with `!important`, inside the cascade layer
  `fluyo-pin.pin`. The app's own CSS declares that layer first, so its important rules beat every
  important rule a custom sheet can write, layered or not, whatever its specificity. A sheet that
  names `fluyo-pin` is refused when saved. The layer order also beats a layer such as `fluyo-pin.x`
  and rules placed directly in `fluyo-pin`, but not rules in `fluyo-pin.pin` itself, which compete with
  the pin on specificity: only the save check stops those. Browser tests load sheets that hide the controls, write into `fluyo-pin`, or
  make the controls unusable, and check they stay on screen and take a click.
- **Preview.** Settings › Booking link and the Admin page load the editor as a chunk of its own. Its
  preview is the booking page itself at `/book-preview` in an iframe, with sample times and the sheets
  as typed posted to it (`postMessage`, same origin only). That path has the public pages' policy,
  except that it allows inline styles (the unsaved sheet) and the app as its frame ancestor.

### Offered times

While writing a mail a person can offer a few times (Calendar canvas row 7, #103): in the web app they draw
them on their week beside the message (Offer times, ⌘⇧O), and an agent or the CLI names them. The
mail gets a block with one link per time; the recipient opens one and books it with one click, and
the meeting lands in both calendars. An offer is a booking page of its own with fixed times, so it
reuses everything above: the booking key, `Booking.Free`, the host's lock, the limits, the audit.

- **The offer.** `offer-times` (`POST /api/v1/calendar/offers`, `fluyo booking offer`, the
  `offer_times` tool) takes a length (15, 30, 45 or 60 minutes), 1 to 12 starts on the 5-minute
  mark, in the future and within the 8 weeks of a booking page, a time zone (else the booking
  page's), and optionally the mail's subject and the guest's name and address. It answers the
  `calendar.OfferMade`: the link, one URL per time (`<public URL>/t/<link>/<n>`, `n` from 1), and
  the block as text and as HTML. The offer is kept in `bookings.json` beside the booking key, at
  most 200 per host that have not ended (booked or not; past that 429); ended ones are dropped when
  a new one is made. `read-offer`
  (`fluyo booking offer-show`, `read_offer`) reads one of the person's own offers back. The person
  needs the booking key (one save of the booking page in the web app) and the install a public
  URL; without the key the answer is 409, without the URL 501.
- **The block in the mail.** The block is plain text, so it works in every mail app and survives a
  draft: a heading, the times per day each with its link, and a closing line. When the person
  sends, `fluyo serve` looks for the exact text of each of the sender's own open offers in the mail
  and gives the HTML part the block as a table of buttons (`mail.Block`), so the plain-text part
  keeps the written-out links. A draft that holds an offer shows it as a card again in the web app.
- **One rule set.** Every time of an offer is checked with `Booking.Free` on a booking of the offer
  itself: no hours window (the host chose the times, so a time may cross midnight in the offer's
  time zone), the offer's length, no buffers or daily cap, the reach of a booking page. Whether the host's booking page is on does not matter. Nothing is held: a time the
  host's calendar filled since the mail answers taken.
- **Public operations.** `get-offer` and `book-offer` (`/api/v1/offer/{link}`) carry no security,
  like the booking page. `get-offer` lists the times with free or taken only, plus the host's
  name, the subject, the time zone and the guest's details for the form. `book-offer` books one of
  the offer's own starts (any other is 422) through `Calendar.Book`, under the host's lock, with
  the page limits of the booking page (the same limiters, per link). Booking one closes the offer:
  from then on every time answers 409 and the page says the offer is booked. An unknown link is
  404; from the day after the last time the link answers 410 Gone, and the offer is dropped at the
  next one made.
- **The pages.** `/t/<link>/<n>` is the booking page in its offer mode: the times in the visitor's
  own zone with the host's beside it, the chosen one preselected, the name and address filled in
  from the mail, and when that time is gone the rest of the mail's times to pick from. In Fluyo's
  own web mail a mail with an offer link to the same instance shows a card above the text with each
  time, whether the reader's own calendar is free then, and Book, which books with the reader's
  name and address through the same public operation.
- **Audit.** Every booking through an offer writes a `book-offer` entry in the host's audit log,
  taken or not, with client `booking` and as targets the event, the link, the visitor's address and
  the start; the host's `offer-times` is audited like every call.
- **Agents.** The person's own agent offers times with `offer_times` and puts the block in a draft;
  an outside agent reads `get-offer` and books with `book-offer`, naming itself in `agent`.

## Drive

The drive works like a company network drive: one tree that everybody recognises.

**One drive, one folder tree.**

- The admin creates the top-level folders (for example `Clients`, `Internal`, `Finance`) and
  links groups to them with read or write access.
- Access inherits downward. A user sees exactly the folders they may open.
- Inside a folder they can write to, people create subfolders freely.
- Each person has one folder of their own in the same tree, for drafts and personal work. It
  belongs to the organisation, falls under the same backup and audit, and passes to the admin
  when the person leaves.
- Groups come from Stalwart's directory, so mail groups and drive groups are the same groups.

**Sharing outside the organisation is a link.** Any file or folder, a person's own folder
included, can be shared with an external person through a link with an expiry date. The admin
sets one policy: where external links are allowed and the longest expiry. Every link appears in
the audit log and in one overview, where the admin or the owner can withdraw it.

**How it is built.**

| Concern | Approach |
| --- | --- |
| Files | Plain files in a normal directory tree on a volume. Backup, restore and a move elsewhere work on ordinary files, without Fluyo |
| Protocol | WebDAV, served by Go's `golang.org/x/net/webdav`, which includes locking. Two people opening the same Word file from the desktop get a lock, and the second sees it read-only |
| Access | One table in the index database: each top-level folder and the Stalwart groups that open it, read or write, each group kept by its address (looked up in the directory when linked, never by a stored id). On every request the drive asks Stalwart's JMAP session with the request's own credential (an OIDC token or an app password) which groups the person is in: the shared accounts with submission, which Stalwart gives only to members; someone a member shared a calendar or mailbox of the group with sees the account without it. One exception, from Stalwart's source: it counts an account with the Impersonate permission (a superuser permission, held by the admin role) as a member of every account in its session (`AccessToken::is_member`), so such an account can open the folder of a group whose calendar or mailbox a member shared with it. A user account given Impersonate in the contract run did not get submission on the group's account and stayed out; the drive follows what the session shows, and the contract test logs it. Strict membership for superusers would need a second signal, which the session does not give. The answer is cached 30 seconds, so removal from a group closes the folder within a minute on every path. Fluyo holds no admin credential, so it never changes who is in a group |
| Own folders | `People/<user name>`, the full user name lower-cased (`jan@a.example`), made on a person's first visit; only they open it. Stalwart tells accounts apart by local part and domain, and so do the own folders and the owners of locks. The admin's hand-over renames the folder to `<user name> (left <date>)` with its versions, ends the locks in it, and passes it to the admin, so an account by that name later gets a new folder |
| Locks | x/net/webdav's locking with an owner per lock. A client's lock lives in the index database, survives a restart and lasts at most an hour (clients refresh); the lock of one request in flight lives in memory. An admin lists and breaks locks. The editor in the browser's WOPI lock is a record in the same table, with the editor's lock id: while it holds a file, a WebDAV `LOCK` or write onto it answers 423 (Word opens it to read), and while a WebDAV client holds a file, the editor opens it to read |
| Conflict copy | A `PUT`, or a `MOVE` onto a file, without the lock token on a locked file is kept beside it as `name (conflict <user name> <date time> UTC).ext` and answers 201, so a client that ignores locks (rclone's mount) overwrites nothing. The stem is shortened so the name fits in 255 bytes; when no name is free, or the file system cannot say, the write is refused with 423 as any write onto a locked file. A file the editor in the browser holds gets no copy: the write is refused with 423 |
| Copy | A `COPY` reads its source and writes its destination: a reader copies a file into a folder they write |
| Deleting a folder | A `DELETE` on a folder is refused with 423 while a lock covers anything inside it, whoever holds it; the answer names the locked path. x/net/webdav takes the request's own lock on the folder alone, so the drive's lock system takes it over the whole tree for a `DELETE` (`Locks.ForDelete`): checking and locking are one step, and no `LOCK` below lands before the delete is done. The web app counts what goes along with the list API before it asks |
| Removing a folder | The admin removes only an empty top-level folder, and the versions of the files once in it go with it: a folder made later under the same name, for other groups, starts without them |
| Audit | Every write over WebDAV is an entry in the writer's audit log (client `webdav`, or `web` for the web app); the editor's saves, locks and unlocks are entries with client `documents` (`wopi-put-file`, `wopi-lock`, `wopi-unlock`); the JSON operations are audited like every API call |
| The web app | The browser lists folders with the JSON API (each entry with its lock holder, and the folder's groups and whether the person may write) and writes over WebDAV at `/dav/drive/` with its session cookie, so a write from the browser takes the same locks, conflict copies, versions and audit as one from Word. A cookie write needs the `Fluyo-Client: web` header, the same guard as the API's. Files are served with `X-Content-Type-Options: nosniff` and a `sandbox` Content-Security-Policy (a PDF excepted, which the browser's viewer opens), so an HTML file someone uploads cannot run in Fluyo's origin |
| Uploads in parts | The web app sends a file in parts of at most 8 MiB (`PUT /api/v1/drive/upload?path&size&id&offset`); `id` is the client's id for the file (the web app sends its last-modified time), so another file by the same name and size starts afresh. The parts collect in the drive's `tmp`, keyed by person, path, size and id, for a day; `GET` on the same address says how much arrived, so a dropped connection carries on from there. The last part writes the file through the WebDAV handler, so a locked file gets its conflict copy and the save its version. When that write fails, the parts stay and the client may send the last part again once every byte is in. A finished upload leaves a note for ten minutes: `GET` then answers `done` with where the file landed, so a lost answer to the last part costs no second upload, and a new upload of the same file removes the note with its first part. An empty file goes with one WebDAV `PUT` |
| Volume | `fluyo-drive`, created only when the drive is switched on (`deploy/drive/`) |
| Versions | Each save hard-links the new content into `versions/<path>/<unix nanoseconds>`, with `<unix nanoseconds>.by` beside it naming the account that saved it; nothing opens a file for writing in place, so each link keeps its save's bytes. A renamed or moved file or folder takes its history along, and a file moved onto an existing name joins that name's history, so a save by rename (a temporary file moved over the document) adds one version. An editor that renames the document to a backup, moves its new file in and deletes the backup within a minute (Word on a mounted drive) leaves the history with the document. A deleted file's history stays at its path. A restore copies the version back as a new, newest version (write access, refused on a locked file, audited as `restore-drive-version`). The admin's retention rule, in the index database, removes versions older than its days and beyond its count per file (default 365 days, 100), always keeping the newest version of a file that exists; it runs on every save, at start, on a change of the rule and once a day. The listing carries the rule, so anyone sees how long versions stay. List, download and restore in CLI, API, MCP and the web app (the Versions panel beside a folder's list; the rule under Admin › Drive) |
| Tags and metadata | Stored in the index database beside the files |
| Search | A full-text index over names, content, tags and metadata, updated on every change |
| Change feed | Every change is an event; agents, ingestion pipelines and the web UI follow the same feed |
| Browser editing | Collabora Online (CODE, pinned by digest) runs in the instance when documents are switched on (`deploy/collabora/`, one replica, no autoscaler), on its own port for the browser (31980 locally). Its WOPI host allow-list names only `fluyo serve`, as Collabora reaches it on its Service (`http://fluyo:8080`). `fluyo serve --documents-url` (env `FLUYO_DOCUMENTS_URL`) names where it reaches Collabora (`http://collabora:9980`) and reads the editor's addresses from its WOPI discovery (`/hosting/discovery`, package `internal/documents`); `/auth/me` says `documents: on` or `off`, so the web app offers the browser only when it is on. `fluyo serve` is the WOPI host for Collabora at `/wopi/files/<file id>` (see [The WOPI host](#the-wopi-host)). Open in Word opens an Office file in the desktop program over WebDAV (`ms-word:ofe\|u\|<address>`); `openInDesktop` in `web/src/lib/drive.ts` is the one place that decides it |
| File ids | The editor names a file by an id, made the first time the file is opened there and kept in the index database. It follows the file through a rename or a move, as its history does, and through Word's save by backup; it stays with its path when the file is deleted, and goes with a removed top-level folder |

**Reaching the drive.**

| Way | Works on | Extra install |
| --- | --- | --- |
| Browser | everything | none |
| `fluyo drive mount`, with rclone (Go, MIT) compiled into every binary (about 12 MB of its 30 MB; the budget is 40 MB, PRD P16); files stream on demand into a size-capped local cache. It signs in with the token of `fluyo login`, which rclone fetches with `fluyo drive token` and again on a 401 | Linux (FUSE), macOS (built-in NFS server), Windows (WinFsp, loaded at run time, so the build needs no cgo) | WinFsp on Windows |
| The operating system's own WebDAV mount, or any WebDAV client, with an app password per device (Stalwart's `x:AppPassword`, made and revoked through the API, from `fluyo app-password` or the web app's session; only a token with Stalwart's security scope may, which the CLI's stored token and agents never hold) | Linux, macOS, Windows, Android (DAVx5) | none |
| Phone | PWA first; a native app later | none |

**Speed.** Agents search the index and follow the change feed; they never walk the tree over
WebDAV. Listing reads one directory and one indexed query. The drive spike measures the targets
in PRD D11 before features are added.

**What stays out.** A sync client of our own, a storage format of our own, per-file permission
exceptions, and user-created top-level folders.

### The WOPI host

`fluyo serve` is the WOPI host for the editor in the browser (Collabora Online), on the drive's
files, at `/wopi/files/<file id>` whenever the drive is on.

- **Opening.** The web app calls `POST /api/v1/drive/open` with the file's path. Fluyo checks that
  the person may open the file, makes its id, and returns the editor's address with the file's
  `WOPISrc`, an access token and its end (`accessTokenTtl`, milliseconds since 1970 as WOPI counts
  it). The web app posts the token as a form to that address, in a frame. The editor's address
  comes from its discovery (`/hosting/discovery`), behind the `Editor` interface of
  `internal/server`; without an editor the operation answers 501. `WOPISrc` uses
  `fluyo serve --wopi-url` (env `FLUYO_WOPI_URL`), the origin the editor reaches Fluyo on, and
  `--public-url` without it.
- **The token.** One token per person and file, random, kept in memory by its SHA-256 for ten
  hours; a restart of `fluyo serve` ends it, as it ends web sessions. It carries no credential of
  its own: it points at the person's sign-in. From the web app that is the web session, whose
  access token Fluyo refreshes as it ages, so signing out ends the editor's access; from a bearer
  token it is that token, and the editor's token ends when that one does. One person holds at most
  100 live tokens; opening one more drops the oldest. An agent gets no token (403), and there is no
  MCP tool: the editor is for people.
- **Every call is checked.** Each WOPI request resolves the person's credential, asks Stalwart's
  JMAP session for their groups without the drive's 30-second cache, and checks the folder access
  again, so a person removed from a group loses the file on the editor's next call. A wrong,
  expired or foreign token, or a sign-in that ended, answers 401; a file the person may no longer
  open answers 404, WOPI's answer for an unknown file.
- **Operations.** `CheckFileInfo` (`GET /wopi/files/<id>`), `GetFile` (`GET …/contents`),
  `PutFile` (`POST …/contents`) and, with `X-WOPI-Override`, `Lock`, `UnlockAndRelock` (`Lock`
  with `X-WOPI-OldLock`), `RefreshLock`, `Unlock` and `GetLock`. Others answer 501. A lock lasts
  30 minutes unless the editor refreshes it. The people editing one document share the editor's
  lock: whoever presents its id holds it.
- **One lock table.** The editor's lock is a record in the drive's lock table, beside WebDAV's.
  While a WebDAV client (Word) holds a file, `CheckFileInfo` answers `UserCanWrite: false` and
  `ReadOnly: true`, `Lock` and `PutFile` answer 409 with an empty `X-WOPI-Lock` and the holder in
  `X-WOPI-LockFailureReason`, and `open-drive-document` says `readOnly` and `lockedBy`. While the
  editor holds a file, a WebDAV `LOCK` answers 423, so Word opens it to read, and a WebDAV write
  onto it answers 423 without a conflict copy.
- **A save is a drive write.** `PutFile` goes through the WebDAV handler as a `PUT` with the
  editor's lock token, so it keeps a version, gets an audit entry (client `documents`, operation
  `wopi-put-file`) and follows the lock rules. Only that write may name the editor's lock token: a
  WebDAV request that names it is refused, so no client writes through the editor's lock even if it
  learned the token. A save larger than `fluyo serve --wopi-max-mb` (env `FLUYO_WOPI_MAX_MB`,
  256 MiB by default) answers 413 and leaves the file as it was. Without the editor's lock only an empty file takes a
  save, as WOPI prescribes. A save based on content replaced since (Collabora's
  `X-COOL-WOPI-Timestamp` against the file's modification time) answers 409 with
  `COOLStatusCode` 1010, so the editor asks the person instead of overwriting.
- **Not checked.** WOPI proof keys (`X-WOPI-Proof`): the token is the credential, and Collabora's
  host allow-list names only Fluyo.

### Opening a document

A click on a Word, Excel or PowerPoint file in the web app opens it as its kind is set to: in the
editor in the browser, in the desktop program over WebDAV, or after asking (the dialog of Drive
row 8). The ⋯ menu of a file always offers both ways.

- **Where files open is a setting.** Per kind (`word`, `excel`, `powerpoint`) a person's own
  choice and the organisation's default are kept in the settings file (`audit.Settings`), with
  who set the default and when. `GET`/`PUT /api/v1/settings/opening` read and change one's own
  choice; an empty choice goes back to the default. `GET`/`PUT /api/v1/admin/documents` (admins,
  MCP `org_documents` and `set_org_documents`) set the default and whether people may choose for
  themselves; while they may not, a person's choice is kept but not used, and a `PUT` of one's
  own answers 409. Both answers say whether the instance has an editor in the browser.
- **The editor.** `fluyo serve --documents-url` makes Collabora the server's `Editor`: the edit
  address per file type comes from its WOPI discovery, kept for an hour (a failed read for 30
  seconds). The app's Content-Security-Policy then adds `frame-src` for the origin of those
  addresses (Collabora's `server_name`), so the editor page may frame it; without an editor it has
  no `frame-src` beyond `default-src 'self'`.
- **The editor page** (`/document/<path>`, loaded on demand) asks for a token, posts it into a
  frame on the editor's host and talks to Collabora over `postMessage`, accepting messages only
  from that origin and frame. It shows the saved state, who else is in the document, Open in
  Word, Versions and full screen (F, Esc). While Word holds the file the page opens it to read and
  looks again every 15 seconds, then opens it to edit once the lock is gone. A conflict copy beside
  the file shows as one line with Open the copy and Delete the copy.
- **A phone** offers the editor in the browser or Download; "Always edit … in the browser on this
  phone" is kept in that browser (`localStorage`), not in the settings file.
- **A mail attachment** is saved to the drive first: the dialog suggests the folder that already
  holds a file with a similar name, takes a free name, uploads it and then opens it.

## Releases and upstream independence

Fluyo decides when an upstream change reaches its users.

- **One release, one set of versions.** A Fluyo release fixes the `fluyo` binary, the web UI and
  the exact image digest of each engine in `deploy/`. Installing release X always gives the same
  software.
- **Releasing is one command.** `sofa release` (already configured in `.sofa/config.toml`) derives
  the version and changelog from Conventional Commits; CI builds the binary and images and
  publishes the manifests.
- **Three engines, three seams.** Fluyo reaches Stalwart through JMAP, CalDAV and OIDC, Collabora
  through WOPI and LiveKit through its room API. Vendor-specific calls (Stalwart's admin objects)
  live in one small adapter per engine.
- **Contract tests guard every bump.** Per engine, a test suite exercises exactly what Fluyo uses
  against a running instance. Raising an engine version is one pull request: change the pin, run
  the contract tests, read the upstream release notes for manual steps.
- **Upstream moves at its own pace, Fluyo adopts at its own.** Security fixes are adopted
  quickly; feature releases wait until they bring something Fluyo needs.
- **Libraries are pinned too.** rclone and the other Go and TypeScript dependencies are locked to
  exact versions and raised deliberately.
- **An engine stays replaceable.** The adapter and its contract tests define what a replacement
  must do.

## AI: any model, any provider

AI enters Fluyo in two directions, and both are provider-agnostic.

- **From outside in: MCP.** Any AI tool that speaks MCP (Claude, or another assistant) works with
  a Fluyo instance through the built-in MCP server at `/mcp` of `fluyo serve`. Its tools are the
  API's Mail and Triage operations, called in-process with the caller's token, so grants and the
  audit log apply to them unchanged. The tool connects through `fluyo mcp proxy`, signed in under
  a client registration of its own; the instance and each person can switch MCP off. MCP is an
  open protocol, so the choice of tool belongs to the user. See [MCP](cli.md#mcp).
- **From inside out: one model interface.** Features that call a model (smart views, the
  assistant) go through a single interface in `fluyo serve` with two wire formats: the
  OpenAI-compatible chat API, which hosted providers, European providers and local runners such
  as Ollama and vLLM all offer, and the Anthropic API. The endpoint, key and model name are
  instance configuration.
- **Prompts stay portable.** Features rely on plain tool calling and structured output, which
  every current provider supports; provider-specific extras stay out.
- **AI is optional.** With no model configured, every AI feature is hidden and the rest of Fluyo
  works unchanged.
- **Data stays where the owner puts it.** Mail and files reach a model only through the
  configured endpoint, and each call is recorded in the audit log.

## Licensing rule

- Fluyo's own code is AGPL-3.0. Fluyo is an open alternative to closed office suites, so anyone
  who runs a modified Fluyo as a service for others shares those changes with its users.
- Each engine runs unmodified as a separate service and is reached through its standard protocol.
  Each license then applies to its own service only.
- Code copied into Fluyo comes from AGPL-compatible sources (AGPL, GPLv3, Apache-2.0, MIT, BSD,
  MPL-2.0) and keeps its notices.
- A change to an engine goes upstream as a contribution.

## Known risks

| Risk | Response |
| --- | --- |
| The drive holds the organisation's files, and Fluyo writes it itself | Files stay plain files on disk; versions and a tested backup and restore exist before the first real document goes in; the drive spike includes a kill-during-write test |
| Stalwart leans on a small team and ships breaking changes often; patch releases can carry manual upgrade steps too | Pin versions by digest; talk to it through standard protocols only, so the mail engine stays replaceable; every bump lists the release notes' manual steps |
| Desktop Office saves through temporary files and renames, which trips up mounts | The drive spike edits real Word and PowerPoint files from the mount on macOS, Windows and Linux, with two people on one file |
| rclone's Go packages have no stable API | Pin the rclone version; the mount sits behind one small package with its own tests |
| No native phone app for files at first | PWA first; the WebDAV endpoint works with existing apps |
| .pptx fidelity in the browser decides whether Microsoft 365 users accept the suite | Test with real Rebrave decks in the documents spike |
| Several JMAP specs (calendars) are still IETF drafts | Keep CalDAV as the fallback path |
