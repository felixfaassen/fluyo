# The fluyo CLI

`fluyo` is one Go binary. Build it with `go build ./cmd/fluyo` (or `make build`, the release
build; see [Releases](release.md)); run the checks with `make check`
(go vet, golangci-lint with `.golangci.yml`, go test with the race detector).
`make check` needs a C compiler (gcc or clang; the Xcode Command Line Tools on macOS), because the
race detector needs cgo; `make build` does not.

## Commands

Every command and verb answers `--help` (or `-h`) with its usage and flags, exit 0. The
[CLI reference](cli-reference.md) holds all of that help text in one page.

| Command | What it does |
| --- | --- |
| `fluyo login <address>` | Finds the instance for a mail address (see [Discovery](#discovery)), then signs in like `--server` |
| `fluyo login --server <url>` | Skips discovery and signs in with the OIDC device flow: prints the link and code, opens the browser, waits for approval, stores the tokens in the operating system keychain |
| `fluyo logout` | Revokes the grant at the server's revocation endpoint, then deletes the keychain entry |
| `fluyo mail <verb>` | Reads, searches, sends and triages mail through the Fluyo API; see [Mail](#mail) |
| `fluyo calendar <verb>`, `fluyo contacts <verb>` | Your calendar (events, invitations, free time) and contacts through the Fluyo API; see [Calendar and contacts](#calendar-and-contacts) |
| `fluyo booking <verb>` | Your booking page: its hours, lengths and limits, the free times it offers, booking for someone, what was booked, and times offered in a mail; see [Booking page](#booking-page) |
| `fluyo doctor [--json]` | What the CLI found on this machine and what is missing; see [Doctor](#doctor) |
| `fluyo version [--json]` | The Fluyo release (`dev` for a local build) and the image with digest of each engine this binary installs. `--json` prints `{version, engines: [{name, image}]}` |
| `fluyo upgrade [--context C] [--yes] [--drive] [--documents\|--no-documents]` | Installs or upgrades the instance on cluster context `C` (default `rancher-desktop`, or `FLUYO_CONTEXT`) to this release: shows current and target engine images, asks to continue unless `--yes`, runs the embedded `install.sh` and `smoke-test.sh`. `--drive` switches the drive on, with its volume. `--documents` switches browser editing on (Collabora Online), `--no-documents` off; without either it stays as it is. See [Deploy](deploy.md#upgrade) |
| `fluyo serve [--listen ADDR] [--server <url>] [--data DIR] [--mcp on\|off] [--admins A,B] [--everyone-group ADDR --calendars-group ADDR]` | Runs the HTTP API on `ADDR` (default `127.0.0.1:8080`) against the Stalwart at `--server` (default: the server of the last `fluyo login`), with the audit log, agent grants, settings, scheduler keys and booking keys in `DIR` (default: the config directory), and the MCP server at `/mcp` unless `--mcp=off`. `--admins` lists the Stalwart account names (the login name, such as `felix`) that may change the settings for everyone: the signature, the booking policy and the calendar settings. `--everyone-group` and `--calendars-group` (or `FLUYO_EVERYONE_GROUP`, `FLUYO_CALENDARS_GROUP`) name the addresses of the groups the install makes, which the calendar settings for everyone need ([Deploy](deploy.md#groups-for-everyone)). See [The HTTP API](#the-http-api) and [MCP](#mcp) |
| `fluyo audit [--since T] [--until T] [--agent A] [--operation OP] [--limit N] [--json] [--api URL]` | Your audit log, newest first: time, actor, agent, the person it acted for, client, operation, status, targets, instruction. `T` is RFC 3339. `--json` prints the API's entries. See [Audit and agents](#audit-and-agents) |
| `fluyo agent grant <name> --allow <op,...> --client <id> [--api URL]` | Lets agent `<name>` call the listed operation ids for you, with tokens issued to OIDC client `<id>`. Replaces an earlier grant of that name |
| `fluyo agent list [--json] [--api URL]` | Your agents and what each may do |
| `fluyo agent revoke <name> [--api URL]` | Removes the grant; the agent's next call is refused |
| `fluyo mcp install [--tool T] [--yes]` | Registers Fluyo in each AI tool found on this machine (or only `T`); see [MCP](#mcp) |
| `fluyo mcp uninstall [--tool T] [--yes]` | Removes that entry again |
| `fluyo mcp login --tool T` | Signs AI tool `T` in with the device flow, under a client registration of its own |
| `fluyo mcp enable \| disable \| status [--api URL]` | Lets AI tools use your mail through MCP, stops them, or shows which it is |
| `fluyo mcp proxy --tool T` | The stdio bridge an AI tool starts; not for people |
| `fluyo signature show [--html] [--api URL]` | Prints your signature as Fluyo adds it, ready to paste into another mail client; `--html` prints the HTML signature, the logo by its Fluyo URL; see [Signature](#signature) |
| `fluyo signature fields set [--name N] [--role R] [--phone P] [--api URL]` | Sets your own fields in the signature; a flag left out keeps its value, an empty one clears it |
| `fluyo admin signature show \| set [--html] [--file F] [--api URL]` | Prints or sets the signature for everyone, read from `F` or stdin; with `--html` the HTML signature as JSON, and `set` prints what Fluyo left out of the code; admins only |
| `fluyo admin booking show \| set [--allowed=true\|false] [--ahead DAYS] [--notice MINUTES] [--agents=true\|false]` | Prints or changes the booking policy for everyone; admins only; see [Booking page](#booking-page) |
| `fluyo admin booking style \| set-style [--file F \| --clear] [--people=true\|false] [--domains a.com,b.com]` | Prints or changes the look of the public booking pages for everyone; admins only; see [Booking page style](booking-style.md) |
| `fluyo admin calendar show \| set details\|busy \| new <name> \| share <id> on\|off` | Prints or changes the calendar settings for everyone: what colleagues see of each other's calendars, and the calendars everyone reads; admins only; see [Calendar and contacts](#calendar-and-contacts) |
| `fluyo tui [--api URL]` | Triages mail from the keyboard in a terminal UI; see [Terminal UI](#terminal-ui) |
| `fluyo drive list \| search \| versions \| version \| restore \| mount \| token` | The organisation's drive: list a folder, find by name, a file's versions and restoring one, and mount it; see [Drive](#drive) |
| `fluyo app-password list \| new <device> \| remove <id>` | Your app passwords, one per device, for programs that cannot use `fluyo login`; each command signs in for itself; see [App passwords](#app-passwords) |
| `fluyo admin drive folders \| folder \| remove \| locks \| unlock \| retention \| set-retention \| hand-over` | The drive's top-level folders and their groups, its locks, how long it keeps versions, and the folders of people who left; admins only; see [Drive](#drive) |

Exit codes: 0 success, 1 failure (including "not logged in"), 2 usage error.

`fluyo` without arguments, `fluyo --help` and `fluyo version` greet you with the Fluyo wordmark
when stdout is a terminal, in the accent colour on terminals with 24-bit colour (`COLORTERM`
`truecolor` or `24bit`) unless `NO_COLOR` is set. It never shows in a pipe or with `--json`.

## Drive

The drive is one folder tree for the organisation (see [Drive](architecture.md#drive)), off until
the instance runs `fluyo serve --drive-dir DIR` (env `FLUYO_DRIVE_DIR`; `fluyo upgrade --drive`
on the local instance): files, versions and the index database in `DIR`, WebDAV at `/dav/drive/`.

- **Top-level folders are the admin's.** `fluyo admin drive folder Clients --write
  sales@example.com --read board@example.com` creates `Clients`, or replaces its groups: the
  members of a `--write` group open it and change what is inside, those of a `--read` group open
  and download. Each group is named by its address and must be a group in Stalwart's directory;
  these are the same groups mail uses, and who is in them is changed in Stalwart. Access holds for
  everything inside the folder, where people make subfolders freely. Someone removed from a group
  loses the folder within a minute. One exception: a Stalwart superuser (the Impersonate
  permission) can open the folder when a member shared a calendar or mailbox of the group with it
  (see [Drive](architecture.md#drive)). `fluyo admin drive folders` lists them, `remove` removes an
  empty one.
- **Everyone has a folder of their own**, `People/<user name>`, named by the full user name
  lower-cased (`People/jan@example.com`) and made on their first visit. When a person leaves,
  `fluyo admin drive hand-over jan@example.com` renames it to `jan@example.com (left <date>)` and
  passes it to the admin who runs it; an account by that name later gets a new folder.
- **Locks.** Word, PowerPoint and the operating systems lock a file they open. A lock lasts at most
  an hour unless the program refreshes it. `fluyo admin drive locks` lists them and `unlock <path>`
  breaks the locks on a path, for a lock nobody can release. A write without the lock onto a locked
  file, such as one from `fluyo drive mount`, which ignores locks, is kept beside the file as
  `name (conflict <user name> <date time> UTC).ext`; nothing is overwritten. The editor in the
  browser takes its lock in the same table: while people edit a file there, Word opens it to read
  and a write onto it over WebDAV answers 423, without a conflict copy; `locks` shows such a lock
  with the owner `Documents in the browser`.
- **Reading.** `fluyo drive list [path]` lists a folder (the root: your top-level folders and
  People) and `search <text>` finds names.
- **Versions.** Every save keeps a version, also a save by rename (a temporary file moved over the
  document, as Office does). `fluyo drive versions <path>` lists a file's versions (id, when, size and who saved it), `version <path>
  <id> [-o file]` downloads one and `restore <path> <id>` puts one back. A restore is a new version,
  the newest, and every version stays, so a restore can be undone the same way; it needs write
  access, and a file a program holds locked is refused. A renamed or moved file or folder takes its
  history along; a deleted file's history stays at its path, so a restore brings the file back.
  One exception keeps Word's save by backup whole: a file renamed and then deleted within a minute,
  while a new file exists at its old name, gives its history to that name (rename A to B, create a
  new A, delete B: `fluyo drive versions A` lists the history); after a minute it stays at B.
  `fluyo admin drive retention` shows how long versions stay and `set-retention [--days N] [--max N]`
  changes it: versions older than the days go, and at most the max per file stay (default 365 days
  and 100). The newest version of a file that exists always stays. A new rule applies at once, and
  versions age out once a day.
- **Mounting.** `fluyo drive mount [--api URL] [--user U] <mountpoint>` mounts the drive with
  rclone, which is part of every `fluyo` binary: NFS on macOS (no kernel extension, mounted with a
  1 MB read size), FUSE on Linux (package `fuse3`), WinFsp on Windows (install it from
  <https://winfsp.dev/rel/> or with `winget install WinFsp.WinFsp`; without it the command says
  so). Files stream on demand into a local cache, 10 GB by default (`--cache-max-size`), which
  drops the oldest unused files first. A saved file uploads about 5 seconds after it is closed; one
  still waiting when Ctrl-C unmounts stays in the cache and uploads at the next mount. It signs in
  with the token of `fluyo login`: rclone runs
  `fluyo drive token`, which prints the access token and refreshes it, at the start and again on a
  401, so a mount outlives the hour an access token lasts. On a machine without `fluyo login`,
  `--user U` signs in as `U` with an app password in `FLUYO_DRIVE_PASSWORD`.
- **Other programs.** The system's own WebDAV mount, Office over WebDAV and DAVx5 open
  `<api>/dav/drive/` with your user name and an app password (see [App passwords](#app-passwords)).
  Their limits:
  - *Windows Explorer* (the WebClient service) refuses files over 50 MB until
    `FileSizeLimitInBytes` in `HKLM\SYSTEM\CurrentControlSet\Services\WebClient\Parameters` is
    raised (at most `0xFFFFFFFF`, about 4 GB), and sends Basic credentials only over https
    (`BasicAuthLevel` 1). Serve the drive over https; `fluyo drive mount` has neither limit.
  - *macOS Finder* (Go, Connect to Server) mounts read-write because the drive supports `LOCK`; it
    asks for the credentials in its own dialog and keeps them in the keychain.
  - *Linux davfs2* asks for the credentials or reads them from `/etc/davfs2/secrets`.
- **Audit.** Every write over WebDAV is an entry in the writer's audit log, client `webdav` (`web`
  for a write from the web app),
  operation `dav-` and the method (`dav-put`, `dav-move`, …) or `dav-conflict-copy`, with the paths
  as targets; the drive's API operations are audited like every other.

## Mail

`fluyo mail` is a client of the Fluyo API (`fluyo serve`, see [The HTTP API](#the-http-api)): every
verb is one API call, so it passes the same checks and audit as any other client. It never talks
to the mail server directly.

| Verb | API operation |
| --- | --- |
| `list [--stream S \| --folder ID] [--limit N] [--offset N]` | `list-stream`, one line per conversation: its newest message in the stream, everyone who wrote in it, and the subject with the number of messages, as `Planning (3)`. `S` is `inbox` (default), `newsenders`, `updates`, `receipts`, `toreply`, `keep`, `remind`, `archive` or `trash`. `--folder` lists a folder from `folders` instead (`list-folder`) |
| `read <id>` | `read-message`: headers, text body, attachment names and sizes. Reading does not mark the message seen |
| `thread <thread-id>` | `read-thread`: every message of the conversation, oldest first, your own sent replies included; the thread id is a message's `threadId` |
| `seen <id> [--off]` | `put-seen` marks the whole conversation of the message seen, `delete-seen` with `--off` the message alone unseen |
| `search <text> [--from S] [--has-attachment] [--in PLACE] [--limit N] [--offset N]` | `search`: conversations whose subject, text, attachment names or senders hold every word, in every stream, pile, the Archive, the trash, Sent and the folders; Junk only with `--in spam`. The text may carry the filters as `from:ruben`, `has:attachment` and `in:archive` (quote a value with spaces, `from:"ruben de wit"`); any other `word:` is searched as a word. The last word also matches the start of a word (`pak` finds Pakhuis); a space after it or quotes around it search it whole. Each line ends with where the conversation is and its piles, `[archive, toreply]` |
| `files [--query Q] [--type T] [--cursor N] [--limit N]` | `list-files`: every attachment of your mail, newest first, one line each with its blobId, date, type, size, sender and name; the trash, Junk and Drafts left out, and pictures of an HTML layout or a signature too. `--query` finds a file by part of its name, by its sender, or by words inside the files of a message (PDF and Office files); such a hit lists all of that message's files, marked `(words found inside this mail's files)`. `--type` is `image`, `pdf`, `sheet`, `doc` or `other`. A filtered call reads at most 200 messages with an attachment; the CLI keeps reading until it has `--limit` files or the list ends, then prints `More: fluyo mail files --cursor N` when there is more |
| `download <blobId> [-o path] [--name N] [--type T]` | `download-file`: the file's bytes, to stdout or to `-o`; a file `-o` started is removed when the download fails. Pass the name `files` printed; `files --json` also gives the type. The audit log records the blobId, never the name |
| `send --to <addr>... [--cc <addr>...] [--bcc <addr>...] --subject <s> [--attach <file>...] [--body <text> \| --body-file <path>]` | `send-message`. Repeat `--to`, `--cc` and `--bcc` or separate addresses with commas; `"Name <addr>"` works. Without `--body` or `--body-file` the body comes from stdin. Bcc recipients get the message through the mail envelope only: no copy carries a Bcc header, so no recipient sees them, and the Sent copy does not list them either. Each `--attach` uploads a file first (`upload-attachment`, its type from its extension), up to the mail server's upload limit (50 MB on a default Stalwart) |
| `draft list`, `draft show <id>`, `draft delete <id>` | `list-drafts`, `read-draft`, `delete-draft`: the drafts saved in the web app or any other mail app. `delete` discards one for good. Writing a draft is the web app's |
| `reply <id> [--bcc <addr>...] [--body <text> \| --body-file <path>]` | `reply`, to the original's Reply-To or From |
| `decide <sender\|@domain> in\|updates\|receipts\|block` | `decide-sender`. `@example.com` decides for anyone at that domain: later senders from it skip New senders. An address with its own decision keeps it, whichever came first |
| `stream <sender\|@domain> inbox\|updates\|receipts` | `move-sender` |
| `undecide <sender\|@domain>` | `undecide-sender`: the sender's next mail waits in New senders again, and so does their mail in the Inbox, Updates and Receipts. From the trash only mail the block decision moved there comes back; a message you deleted stays deleted. Undoing a domain leaves addresses with their own decision alone; undoing an address whose domain has a decision files its mail by the domain's |
| `clear updates\|receipts` | `clear-stream`: every message of the stream moves to the Archive folder (created when the account has none), where search still finds it; prints their ids |
| `restore updates\|receipts <id>...` | `restore-stream`: undoes a clear for the given ids. An id that is not in the Archive folder stays where it is and is named as skipped |
| `updates [--limit N] [--offset N]` | `read-updates`: the Updates stream message by message, newest first, each in full as text with its sender, date, read state and id. An HTML-only newsletter is turned into text, paragraphs, headings and links kept; pictures are left out and counted. Senders hidden from the reading view are left out. `--limit` is 1 to 50 (default 10). A page can hold fewer than `--limit` while older updates follow: only an empty page means the end |
| `updates stories [--limit N] [--offset N]` | `list-stories`: the stories in Updates, newest newsletter first, as the web's magazine shows them: each with its sender, date, read state, title, lead and `Read on <site>` link. `--limit` and `--offset` count stories |
| `updates stories <message-id>` | `read-stories`: every story of one newsletter, each with its text |
| `updates read <id>...` | `mark-read`: marks those messages read in one change, as the web's reading view does while scrolling; `undo` makes them unread again |
| `updates hide <sender\|@domain>`, `updates show <sender\|@domain>`, `updates hidden` | `hide-sender`, `show-sender`, `list-hidden`: hides a sender from the reading view of Updates or shows them again, and lists the hidden ones. Their mail stays in Updates, in `list` and in search. The list lives with the sender decisions in the Sieve script's `fluyo-state` line |
| `updates images [sender\|@domain]`, `updates block-images <sender\|@domain>` | `show-images`, `block-images`, `list-image-senders`: lets a sender's pictures on the web load in the web app, blocks them again, or lists those senders. Loading them tells the sender you opened the message. The list lives in the `fluyo-state` line too |
| `archive <id>...` | `archive`: every message of the conversation of each id moves to the Archive folder (created when missing), out of every stream and pile. Your own replies stay in Sent |
| `delete <id>...`, `delete --message <id>` | `delete`: the conversations move to the trash. With `--message`, `delete-message` moves that one message alone, your own reply too |
| `spam <id>...` | `spam`: the conversations move to the Junk folder (created when missing); the decision on the sender stays as it is |
| `unread <id>...`, `unread --from <id>` | `mark-unread`: every received message of the conversations becomes unread. With `--from`, `unread-from` marks that message and every later one; your own replies stay read |
| `move <id>... --folder <name\|id>` | `move`: the conversations move to the folder, out of every stream and pile; the name is looked up with `list-folders` |
| `restore <id>...` | `restore`: each id names a message in the Archive, the trash or Junk; its conversation there goes back to the sender's stream (Updates or Receipts when the sender has that decision, else the Inbox) and back onto To reply and Keep if it was on them |
| `undo` | `undo`: puts back what the last `archive`, `delete`, `spam`, `unread`, `move`, `restore`, `to-reply`, `keep`, `remind` or `updates read` of this CLI changed. Each of those keeps its undo list in `undo.json` beside the config file |
| `folders` | `list-folders`: the Inbox, the Archive, the trash, Junk and every folder made in any mail client, with their ids |
| `empty-trash --yes` | `empty-trash`: deletes every message in the trash for good; without `--yes` it stops and asks for it |
| `forward <id> --to <addr>... [--cc …] [--bcc …] [--subject <s>] [--body <text> \| --body-file <path>]` | `forward`: your text, then the original quoted under its From, Date, Subject and To, with its attachments attached; the subject defaults to `Fwd:` and the original's |
| `to-reply <id>... [--off]`, `keep <id>... [--off]` | `put-…` adds the conversations of the messages, `delete-…` with `--off` takes them out, each with its own result and the undo list `undo` uses. A new message in a conversation joins it. The API path is `/api/v1/mail/conversations/to-reply` (and `/keep`) with the ids in the body; the old per-message path `/messages/{id}/to-reply` is gone |
| `remind <id>... <when>`, `remind <id>... --off` | `put-remind` on `/api/v1/mail/conversations/remind`: the conversation of each message leaves its stream for Remind me and comes back to the top of the Inbox, unread, at `<when>` or when a new message arrives in it; its newest message gets a new id. `<when>` is `later` (17:00 today), `tomorrow` (08:00), `next-week` (Monday 08:00), a duration such as `2h`, or a local time such as `"2026-12-14 08:00"`. `delete-remind` with `--off` brings it back now; `undo` puts back the reminders as they were. The first reminder of an account is set in the web app; before that this fails with "Set your first reminder in the web app" (see the scheduler under [The HTTP API](#the-http-api)) |

- **Where the API is:** `--api <url>` on any verb, else the config key `api`, the origin of
  `fluyo serve` (for example `http://127.0.0.1:8080`). With neither set the verb stops and names
  both. `fluyo login` to the local instance sets `api` to `http://127.0.0.1:31880` when it is
  empty. For an API of your own, run `fluyo serve` and pass `--api http://127.0.0.1:8080`.
- **Output:** a table or plain text for people. `--json` prints the API's response body for that
  operation as-is, indented, so the CLI's JSON and the API's JSON are the same shape (see
  [`docs/api/openapi.json`](api/openapi.json)); verbs whose operation returns no body print `{}`.
- **Headers:** every call sends `Authorization: Bearer <access token>` from `fluyo login`,
  `Fluyo-Client: cli`, and `Fluyo-Agent` and `Fluyo-Instruction` from the environment variables
  `FLUYO_AGENT` and `FLUYO_INSTRUCTION` when set. Whitespace in them, newlines included, folds to
  single spaces.
- **Errors:** 401 asks for `fluyo login`, 403 says `agent <name> may not <operation>`, 404 says
  `no message <id>`; other errors print the API's detail. Each ends with `(request <id>)`, the
  id the server log and the audit log hold for that request.
- **Help:** `fluyo mail --help` lists the verbs; `fluyo mail <verb> --help` shows its flags and an
  example.

## Calendar and contacts

`fluyo calendar` and `fluyo contacts` are clients of the same API, like `fluyo mail`: each verb is
one API call, audited like any other. Times are typed as `"2026-12-15 10:00"`, `2026-12-15` or RFC
3339, in this machine's time zone unless `--tz` names one. A new event and the working hours of
`calendar free` take that zone too; when Go does not know this machine's zone by its IANA name, the
server's default (Europe/Amsterdam) applies.

| Verb | API operation |
| --- | --- |
| `calendar list [--from T] [--to T \| --days N] [--calendar ID]` | `list-events`: your events and those in calendars shared with you, from today for 7 days by default; a colleague's private event shows as `(busy)` |
| `calendar list --calendars` | `list-calendars`: your calendars and those shared with you, with the default and read-only ones marked |
| `calendar show <id>` | `read-event`, with attendees and their answers |
| `calendar create --title T --start T (--end T \| --minutes N) [--attendee <addr>...] [--location L] [--description D] [--private] [--calendar ID]` | `create-event`; every attendee gets an invitation by mail |
| `calendar move <id> [--start T] [--end T] [--title T] [--location L] [--description D] [--private=true\|false] [--attendee <addr>...] [--remove <addr>...]` | `update-event`; a new start without `--end` keeps the length, and the attendees are asked again |
| `calendar delete <id>` | `delete-event`; for an event you organize, the attendees get a cancellation |
| `calendar respond <id> accepted\|declined\|tentative` | `respond-event` |
| `calendar invitations` | `count-invitations`: how many invitations you have not answered yet, among your next 500 events; `calendar list` shows them, `calendar respond` answers one |
| `calendar free <addr>... [--from T] [--to T] [--minutes N] [--day-start HH:MM] [--day-end HH:MM] [--weekends]` | `find-free-time`: the periods within the working day when you and these colleagues are all free |
| `calendar rooms` | `list-rooms`: the rooms you can book; invite a room's address with `--attendee` and it accepts a free time or declines a clash by itself |
| `contacts list`, `contacts search <text>` | `list-contacts` |
| `contacts show <id>` | `read-contact` |
| `contacts add --name N [--email <addr>...] [--phone P...] [--org O]` | `create-contact` |
| `contacts edit <id> [--name N] [--email <addr>...] [--phone P...] [--org O]` | `update-contact`; `--email` and `--phone` replace the old ones |

**Calendar settings for everyone.** An admin sets what colleagues see of each other's default
calendar, and makes calendars everyone reads (office closures, team holidays), with
`fluyo admin calendar` or on the Admin page. Each person's calendar follows the setting when they
next open the web app; `show` counts who has it and whose calendar is already shared with as many
people as the mail server allows. The calendars live in the account of the group `calendars`;
`calendar list --calendars` shows the person's own, colleagues' and these. See
[Calendars for everyone](architecture.md#calendars-for-everyone).

```sh
fluyo admin calendar set details
fluyo admin calendar new "Office closures"
```

Add its events with `calendar create --calendar <id>`, the id `new` prints.

## Booking page

`fluyo booking` sets up and uses your booking page (see
[Booking page](architecture.md#booking-page)). The first time, turn the page on in the web app
(Settings › Booking link): only the web session may create the key that books for visitors while
you are away. After that every setting can change here too.

| Verb | API operation |
| --- | --- |
| `booking show` | `get-settings-booking`: the link, the hours per weekday, the lengths, the buffers, the shortest notice, how far ahead and the daily cap |
| `booking set [--on=true\|false] [--title T] [--lengths 30,60] [--hours mon=09:00-12:00,13:00-17:00 ...] [--tz Z] [--before N] [--after N] [--notice N] [--ahead N] [--max-per-day N]` | `put-settings-booking`; flags left out keep their value, `--hours fri=` offers nothing on Friday |
| `booking new-link --yes` | `new-booking-link`: a new link for the page; the old one stops working, also in mail already sent |
| `booking slots [--minutes N] [--from T] [--to T]` | `list-booking-slots`: the free times the page offers, as a visitor sees them |
| `booking book --start T --minutes N --name N --email <addr>` | `create-booking`: books a time by the page's rules; the person gets an invitation. A time taken meanwhile answers 409 |
| `booking list` | `list-bookings`: coming bookings and those of the last 30 days, with who made them |
| `booking offer --minutes N --at T [--at T ...] [--title T] [--subject S] [--name N] [--email <addr>] [--tz Z]` | `offer-times`: offers up to 12 times for one mail and prints the block to put in it, one link per time; the first time booked releases the others (see [Offered times](architecture.md#offered-times)) |
| `booking offer-show <link>` | `read-offer`: an offer you made, its block and, once booked, the time chosen |
| `booking style` | `get-settings-booking-style`: your own style sheet for your booking page and offers, and whether your organisation allows one |
| `booking set-style --file F \| --clear` | `put-settings-booking-style`: replaces it, read from `F` (`-` is stdin); 403 while your organisation does not allow one. See [Booking page style](booking-style.md) |

An admin sets the policy every booking page and offer keeps to (see
[Booking policy](architecture.md#booking-policy)), on the Admin page of the web app or here. Both
operations answer 403 to anyone not in `fluyo serve --admins`, and both land in the audit log.

| Verb | API operation |
| --- | --- |
| `admin booking show` | `get-admin-booking`: whether booking links are allowed, the longest window, the shortest notice and whether outside agents may book |
| `admin booking set [--allowed=true\|false] [--ahead DAYS] [--notice MINUTES] [--agents=true\|false]` | `set-admin-booking`; flags left out keep their value |
| `admin booking style` | `get-admin-booking-style`: the look of the public booking pages: the style sheet, whether people may add their own, the allowed domains |
| `admin booking set-style [--file F \| --clear] [--people=true\|false] [--domains a.com,b.com]` | `set-admin-booking-style`; flags left out keep their value. See [Booking page style](booking-style.md) |

## Terminal UI

`fluyo tui` shows the streams on the left, the message list in the middle and the selected
message on the right. Below 100 columns the reading pane folds away: Enter opens the message
full-screen and Esc returns. Like `fluyo mail` it calls the Fluyo API (`--api`, else config key
`api`) with `Fluyo-Client: cli`, so every action passes the same checks and lands in the audit log. The
web app has the same keys.
It needs a terminal and a `fluyo login`.

| Key | What it does |
| --- | --- |
| `j`/`k`, `↓`/`↑` | Move through the list; scroll an open message |
| `tab`/`shift+tab`, `1`–`7` | Next or previous stream, or pick one: Inbox, New senders, Updates, Receipts, To reply, Keep, Remind me |
| `↵` | Open the message (`read-message`) |
| `esc` | Back; ends a search |
| `r` | Reply in a text area; `ctrl+s` sends (`reply`), `esc` cancels and asks first when text was typed |
| `c` | New message: To, Cc, Subject and the text; `tab` moves between them, `ctrl+s` sends (`send-message`) |
| `t` | Add the message to To reply, or take it out (`put-to-reply`, `delete-to-reply`); with ticks, the ticked ones, out only when all are on it; `z` undoes |
| `p` | Add the message to Keep, or take it out (`put-keep`, `delete-keep`); with ticks as `t` |
| `a`, `d`, `U` | Archive the conversation, delete it to the trash, or mark it unread (`archive`, `delete`, `mark-unread`); on an open message, back to the list with the next one selected |
| `v` | Move the conversation to a folder: pick the Inbox, the Archive or a folder with `j`/`k`, `↵` moves, `esc` cancels (`list-folders`, `move`) |
| `s` | Tick the conversation (`✓`), or untick it; `a`, `d`, `U`, `v`, `t` and `p` then act on every ticked one. Switching stream clears the ticks |
| `z` | Undo the last `a`, `d`, `U`, `v`, `t` or `p` (`undo`) |
| `y` `u` `e` `x` | In New senders: the sender goes to Inbox, Updates or Receipts, or is blocked (`decide-sender`) |
| `/` | Search all mail, typed operators included; the results replace the list until `esc` (`search`) |
| `R` | Refresh every stream |
| `?` | All keys |
| `q`, `ctrl+c` | Quit |

- **Loading:** at the start and on `R` it loads the newest 50 messages of each stream, one stream
  at a time with Inbox first (`list-stream`, six calls); a count of `50+` means there are more.
  After an action it reloads the stream in view and the stream the message or sender went to, so
  an action writes its own audit entry and at most two `list-stream` entries; the other counts stay
  as loaded. Moving through the list shows the preview and reads nothing; `↵` reads the whole
  message.
- **Text:** the text body; a message with only an HTML body shows it as plain text.
- **Errors** show in the status bar with the API's message, HTTP status and request id.
- **Colour:** the design system's accent for the selection and the active stream, coloured labels
  for To reply and Keep, reduced to what the terminal supports. `NO_COLOR` turns colour off; the
  labels then show as `[To reply]` and
  `[Keep]`.

## Login

The local instance (see [Deploy](deploy.md)) takes one command, no flags:

```sh
fluyo login --server https://localhost:31443
```

It opens the device link in the browser; after Allow, `fluyo mail list` and `fluyo tui` work.

- **The local instance's certificate.** Its certificate comes from a CA of its own (see
  [Deploy](deploy.md#install)). When a login or refresh against `localhost` or `127.0.0.1` meets a
  certificate the system does not trust, the CLI reads that CA once from ConfigMap
  `fluyo/fluyo-ca` with `kubectl` (context: config key `kube_context`, else `FLUYO_CONTEXT`,
  else `rancher-desktop`), stores it, says so in one line and retries. The CA is trusted for that
  host and port only, beside the system's roots.
- The first login on a server registers a public client at its registration endpoint (Stalwart
  requires dynamic registration) and keeps the client id in the config file.
- Scopes: `openid offline_access urn:ietf:params:oauth:scope:mail urn:ietf:params:oauth:scope:calendars urn:ietf:params:oauth:scope:contacts`. A client registered before calendars and contacts is refused those scopes (`invalid_scope`); `fluyo login` and `fluyo mcp login` then register a new client and sign in again. The new
  client has a new client id, and an agent grant is bound to the client id, so `fluyo mcp login`
  moves the grant on the old id to the new one. It reads the grants first and stops before changing
  anything when it cannot (the Fluyo API does not answer). It then signs the tool in with the new
  client, moves the grant, and only then saves the new client id and token. When the sign-in or
  the move fails, the grant stays on the old id, no token is saved, and running it again starts over.
- An expired access token is refreshed with the refresh token on the next command. When the
  refresh fails, the command asks for `fluyo login` again.
- `fluyo logout` revokes the grant: Stalwart's end-session endpoint revokes nothing, while
  revocation deletes the whole grant, access token included. When revocation fails, the token
  stays in the keychain so a retry can still revoke it.

## App passwords

Programs that cannot sign in with Fluyo's login use an app password: the system's own WebDAV mount
(Finder, Windows Explorer, davfs2), Office over WebDAV, DAVx5 on Android and mail apps. Each device
gets its own, so one can be revoked without touching the others or the account password. Stalwart
makes and checks them and keeps only a hash; Fluyo stores none.

```sh
fluyo app-password new "Office on the laptop"
fluyo app-password list
fluyo app-password remove <id>
```

- `new` prints the user name and the password once; the program on that device signs in with them.
  A device name you already have one for (case ignored) is refused: revoke that one first. The
  check runs before the create, so two `new` commands for one device at the same moment can both
  succeed.
- `list` shows each one's id, device and dates, never the password. `remove` revokes one; the drive
  may let the device in for up to 30 seconds more.
- **Each command signs in for itself.** Managing credentials needs Stalwart's security scope. The
  token of `fluyo login`, which agents and the MCP server also use, never holds it, so an agent can
  neither make nor see an app password. `fluyo app-password` runs a device flow of its own, as a
  client registered for that scope as "fluyo app passwords" (the name the consent page shows; its
  id in config key `security_clients`). It uses the token for that one command and revokes it,
  also when Ctrl-C stops the command. The code prompt goes to stderr, so `--json` prints one JSON
  document on stdout; the keychain keeps only the token of `fluyo login`. The API also
  takes the web app's session, which holds the scope.
- The MCP server has no app password tools, for the same reason: a password made through a tool
  would pass through the model.

## The HTTP API

`fluyo serve` exposes the mail functions that the CLI, TUI, MCP server and web UI share
(`internal/mail`) under `/api/v1/mail/`, JSON in and out.

- **Reference:** `GET /api/v1/openapi.json` (OpenAPI 3.1), generated from the handlers and
  committed as [`docs/api/openapi.json`](api/openapi.json). `make api` regenerates it; `make test`
  fails while the committed copy is stale.
- **Auth:** every route except the spec needs `Authorization: Bearer <access token>`, a Stalwart
  OIDC access token as `fluyo login` obtains. A missing or rejected token gives 401 with a JSON
  error. The server keeps no sessions and no mail state.
- **Errors:** `application/problem+json` with a short `detail`: 400 bad input, 401, 404 unknown
  message, 422 invalid parameters, 502 the mail server failed. Mail server messages are never
  passed through.
- **Request id:** every response carries a `Fluyo-Request-Id` header, and an error body repeats it
  as `request_id`. The server log and the audit entry (`request_id`) name the same id, so the id a
  user reports finds the request. `fluyo mail`, `fluyo tui` and the other API commands end an
  error message with `(request <id>)`; an MCP tool call keeps the id it names in its error.
- **Triage** lives in Stalwart: the folders New senders, Updates, Receipts, To reply, Keep and
  Remind me beside the Inbox, and a Sieve script `fluyo` holding the sender decisions, which files
  new mail on delivery. A reminder's time is the keyword `$fluyo-remind-<unix seconds>` on the
  message. Every IMAP or JMAP client sees the result as folders.
- **Conversations.** `list-stream` lists one item per conversation (JMAP `collapseThreads`): the
  newest of its messages in the stream, with `count`, `participants` and the unread state of the
  whole conversation, so a new message puts the conversation on top. `?by=message` lists every
  message on its own; `search` lists by conversation too, with `?by=message` for single messages. To reply, Keep, Remind me and `put-seen`
  act on every message of the conversation; the user's own replies stay in Sent only. A reply with
  `all` goes to everyone in the conversation, and `read-thread` says who that is (`to`, `cc`).
- **Remind me and the scheduler.** `fluyo serve` checks every minute for reminders that are due
  and brings them back to the top of the Inbox, also while the person is signed out and after a
  restart. It acts for the person with a Stalwart API key of their account, which their first
  reminder in the web app creates with the web session's token. Until then `put-remind` from the
  CLI or an agent answers 409: "Set your first reminder in the web app; after that Remind me works
  here too." A web session from before Remind me lacks the permission and answers 403; the web
  app asks the person to sign in again. The key may only read and move mail and keep the Sieve script current; Stalwart refuses
  sending, identities and settings with it. The scheduler acts within the remind operation only:
  it returns due reminders, follows new messages (below) and repairs the Sieve script, nothing
  else. Creating the key is the audit entry `create-scheduler-key`, and each message it returns is
  an entry `return-remind` with client `scheduler`, the person as actor, and the old and the new
  message id as targets. A due conversation comes back whole: its newest message with a new id,
  the older ones in place (the same id twice).
- **A new message in a conversation** ends its reminder (entry `end-remind`) and joins To reply
  or Keep when the conversation is there (`follow-to-reply`, `follow-keep`), each with client
  `scheduler`, the person as actor, and the changed message ids as targets. The scheduler does this
  every minute for accounts with a key; for an account without one it happens when a list is read
  (`list-stream`), at most once a minute, so it waits for the next look at a list. Messages received more than 48 hours
  before the check are left alone. The
  person or the admin revokes the key in Stalwart ("Fluyo scheduler"); the next reminder creates
  a new one.

Against the local instance (see [Deploy](deploy.md)), which already runs the API on
`http://127.0.0.1:31880`, or by hand:

```sh
fluyo serve --server https://localhost:31443
```

`fluyo serve` asks Stalwart who each token belongs to (its token introspection, answered with the
token itself as credential) and keeps the answer until the token expires.

## Signature

An admin sets one plain-text signature for the organisation, with fields in braces: `{name}`,
`{role}`, `{phone}` and `{email}`. Each person fills in their own name, role and phone; name and
email start from the account. A line with an empty field is left out whole.

Fluyo adds the signature once, when the message is sent, under the usual `-- ` line: new messages,
replies and forwards, from the web app, the CLI and MCP agents alike. Drafts are saved without it,
and a text that already ends with the signature does not get it twice. With no signature set,
nothing is added.

```sh
fluyo signature fields set --role "Adviseur mobiliteit" --phone "+31 30 123 45 67"
fluyo signature show
printf '{name}\n{role} · Bakker Advies\n{phone}\n' | fluyo admin signature set
```

The web app has the same: your details at Settings (the account in the sidebar), and for admins
the signature for everyone on the Admin page (`/admin`; the old `/settings/signature/everyone`
leads there). Setting the template is admin-only (403 for anyone else) and
lands in the audit log as `set-signature-template`. The admins are the accounts in `fluyo serve
--admins`; see [Deploy](deploy.md#install).

**Thunderbird, Outlook and other mail clients** submit over SMTP straight to Stalwart, so Fluyo
does not see that mail and adds nothing. Print your signature with `fluyo signature show` and
paste it into the client's own signature setting (Thunderbird: Account Settings, Signature text;
Outlook: Settings, Mail, Signatures). Run it again after the admin or you change it.

**When it is added.** Each person chooses on Your signature whether the signature goes under new
messages and under replies and forwards; both are on until they turn one off (`addToNew` and
`addToReplies` in `put-signature-fields`). One message can go the other way: Remove signature (or
Add signature) under New message and the reply field, or `"signature": false` (or `true`) in
`send-message`, `reply` and `forward`, through the API and the MCP tools alike. A saved draft keeps
that choice.

**The HTML signature.** An admin can add an HTML signature for everyone next to the plain one: a
logo, the house colour, lines and links, or HTML code. Mail sent through Fluyo then goes out as HTML
and plain text, the logo inside the message; text-only mail apps get the plain signature. The admin
sets it in the web app under "Change the signature for everyone", HTML tab, or as JSON:

```sh
echo '{"mode":"blocks","colour":"#1f5f5b","lines":[{"text":"{name}","bold":true},{"text":"{phone} · {email}"}],"links":[{"text":"bakker-advies.nl","url":"https://bakker-advies.nl"}]}' | fluyo admin signature set --html
fluyo signature show --html
```

In blocks an empty field takes its `·` or `,` with it and a line whose fields are all empty is left
out. `{"mode":"code","code":"..."}` sets HTML code instead; `{"mode":""}` removes the HTML
signature. The logo is uploaded in the web app (PNG, JPG or GIF, up to 1 MB). In HTML code, pictures on https or in a
`data:` URI stay: on saving Fluyo fetches each once, keeps a copy (PNG, JPG or GIF, up to 1 MB) and
sends it inside every mail; the saved code then shows `{picture:<id>}` in its place. Style sheets
are left out, so a dark-mode variant hidden with `display:none` stays hidden and mail apps show the
light picture, as Gmail and Outlook on Windows do anyway. For another mail
client, Your signature has "Copy for another mail app" (Outlook, Apple Mail) and "Copy the HTML
code" (Thunderbird, with "Use HTML" ticked); in such a copy the logo loads from Fluyo.

## Audit and agents

Every operation through the API writes one entry to an append-only log, after the handler, with
its outcome: time, actor (the account of the token), agent and the person it acted for, client,
OIDC client id, operation id, targets (message ids, sender addresses), the instruction, the
HTTP status and the request id (entries from before it was recorded have none). Refusals are entries too. Message bodies, subjects, tokens and attachments never are.
A request without a valid token has no actor and writes nothing.

- **The file:** `audit.jsonl` in the data directory, one JSON object per line. Each entry holds the
  SHA-256 of the one before it (`prev`) and of itself (`hash`), so an edited, removed or reordered
  line breaks the chain. `fluyo serve` verifies the chain on start and refuses to run on a broken
  one. Each entry is synced to disk before the next request is served.
- **When an entry cannot be written** after the action happened (disk full, volume gone), the
  server prints the whole entry to its error log, refuses every later operation with 503 and
  fails `/healthz`, so Kubernetes restarts it. The action is never missing silently.
- **Reading:** `GET /api/v1/audit` and `fluyo audit` show the entries where you are the actor or
  the person an agent acted for.

**Request headers.** Clients send these; they land in the entry:

| Header | Value |
| --- | --- |
| `Fluyo-Client` | `cli`, `mcp`, `web` or `api` (the default); anything else gives 400 |
| `Fluyo-Agent` | The agent acting; must match the agent bound to the token's OIDC client, else 403 |
| `Fluyo-Instruction` | The instruction behind the action, at most 1000 characters, else 400 |

The CLI sends `Fluyo-Client: cli`, and `Fluyo-Agent` and `Fluyo-Instruction` from the
environment variables `FLUYO_AGENT` and `FLUYO_INSTRUCTION`.

**Agents acting for a person.** An agent signs in as the person through an OIDC client of its
own. Stalwart derives a client id from the registration, so the agent registers under its own
client name, for example `fluyo agent triager`. The person then binds that client id to the
agent and lists the operation ids it may call (the `operationId`s of
[`docs/api/openapi.json`](api/openapi.json)):

```sh
fluyo agent grant triager --allow list-stream,read-message --client <the agent's client id>
```

Every token issued to that client counts as the agent's, with or without the `Fluyo-Agent`
header, and an operation outside the grant gives 403, logged like any other. A grant belongs to
the person who made it, and the grants live in `grants.json` next to the log. A grant cannot bind
the client you sign in with yourself: every call you make would then count as the agent's.

**Agents with an account of their own** (for example `sales-agent@fluyo.test`) sign in like a
person and send from their own address. Their entries name them as the actor, without an agent
or a person acted for.

**Where the API is:** config key `api` or flag `--api <url>`; the local instance serves it on
`http://127.0.0.1:31880`.

## MCP

`fluyo serve` serves the Mail and Triage operations of the API as MCP tools at `/mcp`
(Streamable HTTP, stateless, built with the official Go SDK). Each tool is named after its
operation: `list_stream`, `search`, `read_message`, `send_message`, `reply`, `decide_sender`,
`move_sender`, `undecide_sender`, `clear_stream`, `restore_stream`, `read_updates`, `list_stories`, `read_stories`, `mark_read`,
`list_hidden`, `hide_sender`, and `to_reply`, `keep` and `remind` on a list of `ids` with an `on` flag (default true; false takes the
conversations off the pile, or cancels the reminders), each returning the undo list. Their input schemas come from the OpenAPI document, so they take the API's names,
enums and limits. [MCP tools](mcp.md) lists each tool with its arguments.

- **One path for every client.** A tool call is an in-process request to the API with the
  caller's token and `Fluyo-Client: mcp`, so it is authenticated, checked against agent grants and
  written to the audit log exactly like a CLI call: one entry per call, under the operation id.
- **Errors are instructions.** A failed call returns a tool result with `isError: true` and one or
  two sentences telling the model what to do next, for example "No message with id X. Call
  list_stream or search first and use an id from its result." The model never sees a Go error,
  Stalwart's text or an HTTP body. A failure the user has to know about names a request id; the
  server log holds the detail under that id.
- **On and off.** An administrator switches MCP off for the whole instance with
  `fluyo serve --mcp=off` (in the cluster, the `--mcp` argument in `deploy/fluyo/fluyo.yaml`);
  `/mcp` then answers 404. Each person switches it on for themselves with `fluyo mcp enable`
  (`PUT /api/v1/settings/mcp {"enabled": true}`); it is off by default. While it is off, `/mcp`
  answers 403 for that person and lists no tools.

**Connecting an AI tool.** The tool starts `fluyo mcp proxy --tool <tool>`, which forwards each
MCP message from its stdin to `/mcp` of the API in config key `api`. The proxy signs in under a
client registration of its own, named `Fluyo MCP (<tool>)`, so its client id identifies the tool
and `fluyo agent grant` limits what it may do:

```sh
fluyo mcp install            # shows the change per file, asks, keeps a .bak of each file
fluyo mcp login --tool claude-code
fluyo mcp enable
fluyo agent grant claude-code --client <id printed by mcp login> \
  --allow list-stream,search,list-files,read-message,read-thread,put-seen,delete-seen,put-to-reply,delete-to-reply,put-keep,delete-keep,put-remind,delete-remind,decide-sender,move-sender,undecide-sender,clear-stream,restore-stream,list-folders,list-folder,archive,mark-unread,unread-from,restore,read-updates,list-stories,read-stories,list-hidden,mark-read,list-calendars,list-events,read-event,count-invitations,find-free-time,list-contacts,read-contact
```

`fluyo mcp install` writes a `fluyo` entry for the proxy into each tool's own config file (the
files `fluyo doctor` lists) and leaves every other byte of the file as it was; `fluyo mcp
uninstall` removes only that entry. Without a grant, the tool acts as you with every operation.

A remote MCP server with OAuth, which an AI tool signs in to on its own, needs `/mcp` under
Stalwart's own origin: Stalwart accepts only its own URL as the token's `resource`. One ingress
with path routing (issue #19) makes that possible.

## Discovery

`fluyo login bob@example.com` takes the domain of the address and tries, in this order:

1. DNS SRV `_jmap._tcp.example.com` (RFC 8620): the target host and port.
2. `https://example.com/.well-known/jmap`, then `https://mail.example.com/.well-known/jmap`. A
   redirect, 200 or 401 is a hit; the server is the origin of the session URL the redirect names,
   so a server on another port is found too.
3. The OIDC issuer at `<server>/.well-known/openid-configuration`.

The first hit wins. Login prints every source it tried and what each gave. When nothing answers,
it names the domain and the sources and asks for `--server`. The address is not passed as a login
hint: the device flow (RFC 8628) defines none.

## Doctor

`fluyo doctor` reads, it never changes another tool's configuration. Four sections, each line
`ok`, `missing` or `problem`, one line of detail, and the fixing command when there is one:

| Section | Checks |
| --- | --- |
| Instance | config file, API reachable (`<api>/healthz`), server reachable (`/.well-known/jmap`), OIDC discovery, logged in (token present and its expiry; never the token) |
| Cluster | `kubectl` on the `PATH`, the current context, the distribution guessed from the context and the first node (Rancher Desktop, kind, k3s, a cloud provider, unknown), namespace `fluyo`. kubectl runs read-only calls with its cache in a temporary directory |
| AI tools | Claude Code (`~/.claude.json`), Claude Desktop, Cursor (`~/.cursor/mcp.json`), Codex CLI (`~/.codex/config.toml`), VS Code (`Code/User/mcp.json`), under `~/Library/Application Support` on macOS and `~/.config` on Linux; whether a `fluyo` MCP server is registered |
| Model runners | Ollama (`/api/tags`), LM Studio (`/v1/models`) with a 500 ms timeout each; whether `ANTHROPIC_API_KEY` and `OPENAI_API_KEY` are set (presence only) |

`--json` prints an array of `{section, name, status, detail, fix}`. Exit code 0 when every
Instance line is `ok`, 1 otherwise; the other sections only inform.

### Overrides

Each discovered value can be set by a flag on `doctor` or a key in the config file; the flag wins.

| Flag | Config key | Default |
| --- | --- | --- |
| `--server <url>` | `server` | the server of the last login |
| `--api <url>` | `api` | none; the local instance serves `http://127.0.0.1:31880` |
| `--context <name>` | `kube_context` | kubectl's current context |
| `--ollama-url <url>` | `ollama_url` | `http://127.0.0.1:11434` |
| `--lmstudio-url <url>` | `lmstudio_url` | `http://127.0.0.1:1234` |

`fluyo login --server <url>` skips instance discovery.

## Where things are stored

| What | Where |
| --- | --- |
| Access and refresh token | OS keychain, service `fluyo`, account = server URL; an AI tool's proxy uses account `<server URL> mcp <tool>` |
| Server URL, client ids (the CLI's, `fluyo app-password`'s and each AI tool's) and the API URL (`api`) | `<user config dir>/fluyo/config.json` (macOS: `~/Library/Application Support/fluyo/config.json`); `FLUYO_CONFIG` overrides the path |
| CA of a local instance, trusted for one server | `ca/<host>_<port>.pem` beside `config.json` |
| Audit log, agent grants, settings and scheduler keys of `fluyo serve` | `audit.jsonl`, `grants.json`, `settings.json` and `scheduler.json` (mode 0600) in `--data` (default: the config file's directory); in the cluster, volume `fluyo-data` |

## Development only

The local instance needs none of this. Two hidden global flags, which also apply to discovery,
reach another test server whose host name does not resolve or whose certificate nothing trusts,
such as the Stalwart spike instance. They go before the command:

```sh
fluyo --connect-to mail.fluyo.test:443:127.0.0.1:30443 --insecure login --server https://mail.fluyo.test
```

- `--connect-to HOST:PORT:ADDR:PORT` sends connections for `HOST:PORT` to `ADDR:PORT`, like
  curl's option. Repeat it for more than one route, for example to let `login bob@fluyo.test`
  probe `mail.fluyo.test:443` and then reach the advertised `mail.fluyo.test:31443`. URLs, TLS names and the server's advertised endpoints stay unchanged.
- `--insecure` skips TLS certificate verification and prints a warning on every run.
