# Fluyo: product requirements

Fluyo is a highly opinionated take on how an AI-native, lean office application should work:
mail, calendar, drive, documents and meetings in one self-hosted product, with one API, CLI,
terminal UI and MCP server underneath, so people and AI agents work through the same surface.

## Problem

Office suites grew by accumulation. Every organisation needs the same simple core (mail, a
calendar, shared files, documents, a call), and the suites that provide it carry decades of
features, settings and overlapping concepts on top. Three things follow:

- **Friction.** Simple tasks pass through complex products. People spend attention on the tool
  that belongs to their work.
- **Closed to agents.** The suites were built for people clicking in windows. An AI agent gets a
  patchwork of APIs, each with its own model of identity and permissions.
- **Dependence.** The data of an organisation lives with a provider it cannot replace, in
  formats and protocols it does not control.

Fluyo answers with opinions in place of options: one way to triage mail, one folder tree, one
surface for people and agents, open protocols throughout, and nothing that fails to earn its
place.

### An illustration

A 25-person consultancy on Microsoft 365 shows the pattern:

- Users cannot tell personal OneDrive files from shares on the tenant.
- Each function has its own heavy mobile app.
- Automating anything means working through Entra ID and several unrelated APIs.
- Agents have no clean way in: mail, files and calendar lack a shared CLI or MCP surface.

The alternatives each cover a part. mailbox.org has the philosophy (clean, efficient, European,
open-source based) and its API stops at account provisioning. HEY shows what a modern,
getting-things-done mail experience feels like and is closed and hosted. Nextcloud and openDesk
are complete and heavy. See [research](research/2026-12-building-blocks.md).

## Users

| User | Needs |
| --- | --- |
| **Consultant or entrepreneur** working for several clients | Reach the right mail, file or deck in seconds, from a browser or phone |
| **AI agent** (Claude or another model) | A first-class user. It works on behalf of a person, within limits that person sets, or under its own account with its own address, groups and rights (a sales agent, for example). It has the same capabilities as a person through CLI and MCP |
| **Admin** of a 5–250 person organisation | Provision people, agents, folders and signatures centrally; offboard cleanly; show evidence for ISO 27001 |
| **Software engineer** | Host Fluyo themselves, script against the API and CLI, build integrations, and read code that is small enough to understand |

The first user is Felix, alone, on a test domain beside Microsoft 365. Rebrave follows once the
product holds up in daily use.

## Principles

1. **Light and elegant.** Fluyo is beautiful, clean and fast, and it stays that way. Every choice
   is weighed on security first, then performance, then simplicity.
   - *Cover the 90%.* Daily work goes with low friction and high speed. A feature that serves the
     remaining 10% stays out.
   - *Convention over configuration.* Fluyo works well the moment it is installed. A setting
     exists only when an organisation cannot do without it.
   - *Every gram counts.* Each feature, dependency, screen and setting has to justify its weight,
     the way a race-car builder shaves 300 grams off a part. Page load, binary size and memory
     have budgets, and a change that exceeds one is reworked.
   - *Secure by default.* The safe behaviour is the one that needs no action.
2. **Agent-native.** Every capability exists in the API first; the web UI, CLI, TUI and MCP server
   are four views on that API.
3. **Your client, your choice.** People choose their own software: any mail client, any calendar
   app, any file manager. Fluyo works with all of them through open standards (IMAP, JMAP, SMTP,
   CalDAV, CardDAV, WebDAV, OIDC, WOPI), so Outlook, Thunderbird, Apple Mail and the native iOS
   and Android apps are full citizens. Fluyo's own clients have to win on merit, and an
   organisation can leave with all its data in standard formats.
4. **Browser first.** A user with a browser has the full product; installing anything is optional.
5. **Central control.** Folders, signatures and access are managed in one place; removing access
   takes effect everywhere.
6. **Three engines, the rest is ours.** Mail, the office editor and video run on proven
   open-source engines behind standard protocols. Everything a person or agent touches, the
   drive included, is Fluyo code.
7. **European and self-hostable.** One Kubernetes deployment on any provider.
8. **Releases on our own schedule.** A Fluyo release is one version number that fixes the exact
   version of each engine. An upstream change reaches users when Fluyo chooses to
   adopt it.
9. **Any model, any provider.** Every AI feature works with the model the instance owner
   configures: a hosted provider, a European one, or a model running on their own hardware.

## Requirements

Priority: **M** = MVP (first daily use by one person), **S** = needed for the Rebrave pilot,
**L** = later.

### Platform

| ID | Requirement | Prio |
| --- | --- | --- |
| P1 | Deploys on Kubernetes with one command; runs locally on Rancher Desktop | M |
| P2 | One documented API covering every module | M |
| P3 | `fluyo` CLI with the same capabilities as the API, JSON output for scripting | M |
| P4 | Terminal UI for mail triage; other modules follow | M |
| P5 | Built-in MCP server, switched on per instance and per user, usable from Claude and other AI tools | M |
| P6 | Single sign-on over OIDC for every component, with 2FA | M |
| P7 | Append-only audit log of every action taken through API, CLI, MCP and web UI | M |
| P8 | One mobile app (PWA first) for mail, calendar, files and chat | S |
| P9 | Cutting a release is one command: version, changelog, binary, images and deployment manifests | M |
| P10 | Upgrading an instance to a new Fluyo release is one command, with a documented way back | M |
| P11 | Each engine sits behind a standard protocol and a contract test suite, so its version can be raised or the engine replaced without touching the rest | M |
| P12 | AI features are provider-agnostic: the model endpoint is configuration, hosted and self-hosted models both work, and switching provider needs no code change | M |
| P13 | Fluyo runs fully with AI switched off | M |
| P14 | The CLI discovers what is already there and configures itself: the instance from a mail address, the Kubernetes context, installed AI tools and local model runners. Flags and config override every discovered value | M |
| P15 | Agents are users: an agent acts on behalf of a person within limits that person sets, or has its own account with its own rights. The audit log names the agent and the person it acted for | M |
| P16 | Budgets for page load, binary size and memory are measured in CI. The `fluyo` binary is at most 40 MB on Linux, macOS and Windows: it carries the drive mount (rclone, about 12 MB), so `fluyo drive mount` works from the one download, with no second build to find and keep in step | M |
| P17 | Every module works with third-party clients over its open protocol, and this is tested per release against a fixed set (Outlook, Thunderbird, Apple Mail and Calendar, the iOS and Android defaults) | M |
| P18 | Export of all data of a person or the whole organisation in standard formats (mbox or EML, iCalendar, vCard, plain files) | S |

### Mail

| ID | Requirement | Prio |
| --- | --- | --- |
| M1 | Send and receive on a custom domain with SPF, DKIM, DMARC, spam filtering | M |
| M2 | New senders: first-time senders wait for a decision | M |
| M3 | Three streams: important mail (Inbox), newsletters (Updates), receipts and transactional mail (Receipts) | M |
| M4 | To reply, Keep, and Remind me on a chosen date | M |
| M5 | Files view: every attachment ever received, filter by type (images, PDFs, documents), searchable | M |
| M6 | Fast full-text search across mail and attachments | M |
| M7 | Signatures managed centrally by the admin | M |
| M8 | The triage state is visible in standard mail clients as folders | M |
| M9 | Smart views: invoices and receipts, decisions, requests for action, without hand-written filters | S |
| M10 | Shared mailboxes and group addresses (sales@, info@) | S |
| M11 | Folders remain available for those who want them | S |

### Calendar and contacts

| ID | Requirement | Prio |
| --- | --- | --- |
| C1 | Personal and shared calendars, synced over CalDAV; contacts over CardDAV | S |
| C2 | Colleagues see each other's events with their details; an event marked private shows as busy only | S |
| C5 | Plan a meeting with colleagues in one step, with their calendars side by side | S |
| C6 | Booking link: every person has a "book a meeting with me" page, added under their mail signature. They choose which time slots it offers; a visitor picks one and both calendars are updated | S |
| C7 | Agents use the same booking: a person's agent offers and accepts slots on their behalf, and an outside agent books through the link or the API | S |
| C8 | Offer times in a mail: while writing, a person draws a few times on their week; the mail carries them as links, the recipient books one with one click, and the meeting lands in both calendars | S |
| C3 | Invitations work with Outlook, Google and Apple recipients | S |
| C4 | Every event can carry a meeting link created in one click | S |

### Drive

| ID | Requirement | Prio |
| --- | --- | --- |
| D1 | One drive with one folder tree for the whole organisation. The admin creates the top-level folders and links groups to them; access inherits downward | S |
| D2 | Group membership decides access; removing someone from a group removes their access everywhere, and folders outlive the people who used them | S |
| D3 | The user sees exactly the folders they may open, and creates subfolders freely inside them | S |
| D14 | Each person has one folder of their own in the same tree. It belongs to the organisation and passes to the admin when the person leaves | S |
| D4 | Full use in the browser | S |
| D5 | Mount as a normal drive on Linux, macOS and Windows over WebDAV, with `fluyo drive mount` or the operating system's own client | S |
| D6 | Files stream on demand with a local cache, so desktop programs open them directly and a laptop holds only what is in use | S |
| D7 | Optional native app per platform (macOS, Windows, Linux, iOS, Android) for file-manager integration; the mount in D5 always remains available | S |
| D8 | Every change keeps a version; list and restore versions in web, CLI and API | S |
| D9 | Tags, metadata and classification on files and folders through the API (for example ISO 27001 classification), with rules that act on tags | S |
| D10 | Fast search over names, content, tags and metadata, plus a change feed, so an agent finds and follows files without crawling the tree | S |
| D11 | Speed targets, to confirm in the drive spike: a 10,000-item folder lists within a second, a search answers within 200 ms, a file opened from the mount starts within a second | S |
| D12 | Ingestion hooks: a pipeline subscribes to a folder and receives changes for embedding and RAG | S |
| D13 | Share any file or folder with an external person through a link with an expiry date. The admin sets one policy for where links are allowed and how long they live; every link is in the audit log and can be withdrawn from one overview | S |

### Documents

| ID | Requirement | Prio |
| --- | --- | --- |
| O1 | View and edit .docx, .xlsx and .pptx in the browser, with several people at once | S |
| O2 | Open and save the same files from desktop Word, Excel and PowerPoint | S |

### Meet and chat

| ID | Requirement | Prio |
| --- | --- | --- |
| V1 | Start a call from a link, in the browser, with video and screen sharing | S |
| V2 | Call a colleague directly | L |
| V3 | Chat between colleagues, one to one and in groups | L |

### Admin and compliance

| ID | Requirement | Prio |
| --- | --- | --- |
| A1 | Management console for people, groups, domains, top-level folders, signatures | S |
| A2 | Every admin action also available in CLI and API for automation | S |
| A3 | Offboarding: archive a leaver's mailbox and drive, then revoke all access in one action | S |
| A4 | Retention rules per mailbox and share | L |
| A5 | Audit log export, and a mapping of Fluyo controls to ISO 27001 Annex A | S |
| A6 | Backup and restore of the whole instance | S |

### Assistant

| ID | Requirement | Prio |
| --- | --- | --- |
| I1 | A personal assistant that keeps mail and calendar in order, connected to a model the user chooses | L |
| I2 | Plain-language instructions for how the assistant should work | L |
| I3 | Per kind of action, the user chooses: do it, or ask first | L |
| I4 | Everything the assistant does appears in the audit log | L |

## Out of scope

- A new mail server, office editor or video engine: Stalwart, Collabora and LiveKit provide
  these.
- A sync client and a storage format of our own: the drive keeps plain files and speaks WebDAV.
- Top-level folders created by users, and permission exceptions per file.
- Project management, ticketing and wikis: other tools cover them.
- Feature parity with Microsoft 365.
- Multi-tenant hosting for third parties in the first release.
- Importing years of old mail before the Rebrave rollout.

## Success criteria

| Stage | Evidence |
| --- | --- |
| MVP | Felix handles all mail on the test domain through Fluyo for two weeks; an agent triages the inbox through MCP |
| Pilot-ready | A new colleague is provisioned with one CLI command and works a full day from a browser |
| Rollout | Rebrave cancels its Microsoft 365 subscription |
| Open source | A stranger deploys Fluyo on their own cluster from the README in under an hour |

## License

Fluyo's own code is AGPL-3.0. Each engine keeps its own license and runs unmodified as a
separate service. See [architecture](architecture.md#licensing-rule).
