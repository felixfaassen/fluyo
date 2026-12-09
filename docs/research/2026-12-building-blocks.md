# Research: building blocks (December 2026)

Desk research from 2 December 2026, done by three parallel web surveys. Every statement here is a
claim from documentation or search results; nothing was deployed. The last section lists what
stayed unconfirmed. The first spike of each milestone checks the claims it depends on against
running software.

This file records what was found. The decisions taken afterwards are in the
[architecture](../architecture.md): three engines (Stalwart, Collabora, LiveKit), with the drive,
the web UI and the meeting page built by Fluyo. OpenCloud, La Suite Meet and Zulip were
considered and set aside.

## Reference products

### mailbox.org

- Runs on **OX App Suite** (mail, calendar, contacts, tasks, drive, Guard), with OpenTalk for
  video and XMPP for chat. Source: the OX user guide hosted at
  <https://office.mailbox.org/appsuite/help/l10n/en_EN/bk01-toc.html>.
- OX App Suite is AGPL-3.0 for middleware and UI
  (<https://github.com/open-xchange/appsuite-middleware>,
  <https://github.com/open-xchange/appsuite-frontend>). The Java middleware has about 96,000
  commits and dates from 2005. Taking it over as a fork base means owning a very large legacy
  codebase; it serves as a feature list and as a reference for the sharing model.
- The API (<https://api.mailbox.org/v1/doc/methods/index.html>) has 65 methods for accounts,
  domains, mailboxes, groups and mailing lists. Calendar, drive, sharing, contacts, signatures
  and audit have no API.
- Business baseline: mail with custom domains and aliases, calendar and contacts with groups and
  resources, drive with external links, browser office, video, chat, a paid GoBD mail archive, an
  admin console. Plans at €1, €4 and €12 per user per month.

### HEY

Concepts that shape the Fluyo mail experience (<https://www.hey.com/features/>):

| Concept | What the user gets |
| --- | --- |
| Screener | A first-time sender waits for a yes or no |
| Imbox, Feed, Paper Trail | Important mail, newsletters and receipts each in their own stream |
| Reply Later | A pile to answer in one focused session |
| Set Aside | A pile of mail to keep at hand |
| Bubble Up | A message returns on a chosen date |
| All Files | Every attachment in one searchable library |
| Collections, Workflows | Threads grouped on a page; threads moved through stages |
| Shared threads, group addresses | Teammates see one live thread with private comments (HEY for Domains) |

## Mail, calendar and contacts: Stalwart

Sources: <https://github.com/stalwartlabs/stalwart>, <https://stalw.art/docs/>,
<https://stalw.art/compare/>, <https://stalw.art/pricing/>.

- Version 1.0 on 26 October 2026; releases roughly weekly since, each with a manual upgrade step.
- Protocols: SMTP, IMAP, POP3, ManageSieve, JMAP (Mail, Calendars, Contacts, File Storage,
  Sharing), CalDAV with scheduling, CardDAV, WebDAV. Exchange protocols since 1.2.
- License: AGPL-3.0 plus an enterprise license (SELv2). Enterprise-only: multi-tenancy, account
  archiving and undelete, AI spam features, SCIM, live telemetry and dashboards. Journaling,
  legal hold and the mailbox-access audit trail are a paid add-on on top. Enterprise costs €2 per
  mailbox per year from 25 mailboxes; keys are bound to the buyer's domains and cannot be
  redistributed.
- In the AGPL edition: OIDC as client and provider, 2FA, passkeys, app passwords, encryption at
  rest, clustering, full-text search, masked addresses.
- Administration runs as JMAP objects; the former REST management API is gone. `/api/schema`
  publishes a JSON Schema of about 130 object types.
- Built-in OIDC provider limits: no `auth_time` claim, no new ID token on refresh, logout leaves
  tokens valid.
- Storage: RocksDB, FoundationDB, PostgreSQL, MySQL, SQLite; S3-compatible blobs. The Helm chart
  is published as a documentation page.
- No official webmail. **Bulwark** (<https://github.com/bulwarkmail/webmail>, AGPL-3.0, Next.js,
  own JMAP client) covers mail, calendar, contacts and files and is the strongest base.
- Funding: two NLnet grants. Two security audits by Radically Open Security.
- Risks: a small team, frequent breaking changes, and a per-account export tool that was removed
  in 0.16.

## Drive

| Project | License | Notes |
| --- | --- | --- |
| **OpenCloud** (<https://github.com/opencloud-eu/opencloud>) | Apache-2.0 | Go fork of oCIS by the Heinlein Group, owner of mailbox.org. Spaces, WebDAV, Graph API, tags, audit, WOPI. Lean deployment (about 5 pods, 400 MB). Official Helm charts (`opencloud-eu/helm`) archived in November 2025; community charts carry on (see [Drive, Documents and Meet](2026-12-drive-documents-meet.md)). On-demand files on Windows only |
| ownCloud Infinite Scale | Apache-2.0 | Same architecture, owned by Kiteworks. Official MCP server |
| Nextcloud | AGPL-3.0 | Most complete clients, including macOS File Provider. PHP monolith, heaviest to run |
| Seafile, Pydio Cells | AGPL-3.0 | Open-core or low momentum |
| Stalwart file storage | AGPL-3.0 | WebDAV and JMAP files in the mail server; no sync client or spaces UI |

### Drive follow-up: spaces only, open mount, API

A second survey checked the drive against five requirements: spaces only, on-demand streaming,
an open-protocol mount on every desktop OS, an API with versions, tags and search, and speed.

**OpenCloud**

- The "User Light" role has no personal space and can be a member of spaces; it cannot share
  with users or groups directly (<https://docs.opencloud.eu/docs/user/roles/user-roles>).
- Desktop client 5.0.0 (2 December 2026): on-demand files on Windows only. The macOS File
  Provider issue sits in the backlog; Linux has none
  (<https://github.com/opencloud-eu/desktop/releases>).
- Search: KQL over `name`, `title`, `content`, `tag`, `mediatype`, `path`; Bleve by default,
  Tika for full text; the search service runs as a single instance
  (<https://docs.opencloud.eu/docs/dev/server/services/search/information>).
- PosixFS, the default since 2.0.0, keeps a plain directory tree with metadata in xattrs
  (<https://docs.opencloud.eu/docs/admin/configuration/storage/storage-posix>).
- Official MCP server, Apache-2.0, labelled "Lab", 57 tools
  (<https://github.com/opencloud-eu/opencloud-mcp>).
- Licenses: server Apache-2.0, web AGPL-3.0, desktop GPL-2.0, iOS GPL-3.0.
- Each space is its own WebDAV root; one drive for all spaces needs rclone's `combine` backend.

**rclone** (MIT, <https://rclone.org/commands/rclone_mount/>)

- Linux: FUSE. macOS: `nfsmount`, a local NFS server mounted by the OS, no kernel extension;
  still marked experimental. Windows: WinFsp.
- `--vfs-cache-mode full` keeps sparse cache files and fetches only the byte ranges read;
  uploads start after close plus a write-back delay (5 s by default).
- No multi-user locking: the last save wins. Forum threads report Office files opening read-only
  when rclone runs as a Windows service, and files vanishing after Office's save-by-rename on
  some backends.
- WebDAV vendor `infinitescale` (chunked TUS upload) is the closest match for OpenCloud.
- Embeddable as Go packages; the internal API is unversioned.

**Operating-system WebDAV mounts.** Windows' WebClient service is deprecated and off by default;
macOS Finder and Linux davfs2 work with a slow reputation.

**Alternatives**

| Project | Finding |
| --- | --- |
| Seafile + SeaDrive | Native virtual drive on Windows, macOS and Linux. Pro costs about €44 per user per year; full-text search and blocking personal libraries need Pro. Own block store |
| SeaweedFS | Apache-2.0 storage layer with S3 (versioning, tagging), WebDAV and FUSE; no spaces or sharing UI |
| JuiceFS | Apache-2.0 POSIX filesystem; no version or tag API |
| S3 servers | MinIO community edition archived in February 2026; Garage has no object versioning; RustFS 1.0 (Apache-2.0) needs four disks for versioning |

**Mobile.** OpenCloud has iOS and Android apps. On Android, DAVx5 exposes any WebDAV server to
the system file picker. The iOS Files app has no built-in WebDAV.

## Documents

| Project | License | Notes |
| --- | --- | --- |
| **Collabora Online** | MPL-2.0 | LibreOffice-based, WOPI-native, Helm chart. Weaker .pptx layout fidelity |
| ONLYOFFICE Docs | AGPL-3.0 with added terms | Best OOXML fidelity. Attribution and branding terms limit white-labelling |
| Euro-Office | AGPL-3.0 | ONLYOFFICE fork by Nextcloud and IONOS, in a license dispute with ONLYOFFICE |
| La Suite Docs | MIT | Block editor in Notion style; no Word round trip |

Desktop Word and PowerPoint reach the same files through the sync client with file locking.

## Meet and chat

| Project | License | Notes |
| --- | --- | --- |
| **LiveKit** | Apache-2.0 | One Go binary as media server, official Helm chart |
| **La Suite Meet** (<https://github.com/suitenumerique/meet>) | MIT | Django and React on LiveKit; recording, screen sharing |
| Jitsi Meet | Apache-2.0 | Mature, several JVM components |
| OpenTalk | EUPL-1.2 | Rust, development behind a private GitLab |
| **Zulip** | Apache-2.0 | Threaded chat with a clean REST API |
| Matrix, Mattermost, Rocket.Chat | AGPL or open-core | Heavier operations or a drift toward paid tiers |

## Existing suites

| Suite | Why it leaves the gap open |
| --- | --- |
| La Suite numérique (MIT, Django and React) | Its mail app offers no IMAP or JMAP client access by design; drive has no sync client; no CLI or MCP |
| openDesk | More than 35 Helm charts, at least 12 cores and 32 GB RAM |
| Twake Workplace | Java backend on Apache James, AGPL throughout |
| grommunio, SOGo, Mailcow | Groupware only |
| Proton, Infomaniak kSuite, Zoho | Closed or hosted only |

No suite found combines a HEY-like mail experience, one API with CLI and MCP across mail, files
and calendar, document metadata with ingestion hooks, and one audit trail.

## Identity

Keycloak (Apache-2.0, the de-facto standard, JVM), Kanidm (MPL-2.0, Rust, leanest), Authentik
(open-core), Zitadel (AGPL-3.0), Pocket ID (passkey-only). Fluyo starts with Stalwart's built-in
provider and keeps Keycloak and Kanidm as the fallback.

## Agent and CLI prior art

- JMAP MCP servers: `wyattjoh/jmap-mcp`, `kOlapsis/jmap-mcp`, `codechap/mcp-server-stalwart`.
- CalDAV MCP: `bitfireAT/davmcp`.
- CLI references: himalaya (mail, JSON output), aerc, khal, vdirsyncer, rclone.
- JMAP client libraries cover Core and Mail; calendars, contacts and files need own code.

## Unconfirmed

- Stalwart: team size, compliance add-on price, exact JMAP method names for admin objects,
  whether per-account export exists in 1.x, the image name and a chart repository URL.
- OpenCloud: whether the production Helm charts are public, macOS on-demand plans, WOPI
  configuration details, the exact version and tag endpoints, version retention, whether rclone's
  `infinitescale` mode works against it, whether the iOS app integrates with the Files app.
- Office editing on an rclone mount: forum reports only, no own test.
- Redistribution terms of WinFsp.
- mailbox.org: which office editor and XMPP server it runs, the API wire protocol.
- Fidelity of .docx and .pptx in Collabora and ONLYOFFICE: from general knowledge, no benchmark.
- Resource footprints, apart from openDesk: estimates.
- ONLYOFFICE 9.4 added-terms text and the Euro-Office license file.
- Licenses of the listed MCP servers, Mailtemi and Parula.
