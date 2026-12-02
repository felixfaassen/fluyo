# Architecture

Fluyo composes proven open-source servers and adds one layer on top. The servers run unmodified;
the layer is the product.

```text
            browser            terminal           AI tool
          (web UI, TS)      (fluyo CLI / TUI)   (MCP client)
                 \                |                /
                  +---------------+---------------+
                  |        fluyo serve (Go)       |
                  |  API · MCP server · audit log |
                  |  scheduler · admin functions  |
                  +---+---------+---------+-------+
                      |         |         |
               JMAP / CalDAV  WebDAV    WOPI / room API
                      |       Graph        |
                 +----+---+ +-----+---+ +--+-----------+
                 |Stalwart| |OpenCloud| |Collabora     |
                 |mail,   | |drive,   | |LiveKit + Meet|
                 |calendar| |shares   | |              |
                 |contacts| |         | |              |
                 |OIDC    | |         | |              |
                 +--------+ +---------+ +--------------+

   Outlook, Thunderbird, iOS and Android clients talk to the servers
   directly over IMAP, SMTP, CalDAV, CardDAV and WebDAV.
```

## Building blocks

| Layer | Choice | License | Why | To confirm in a spike |
| --- | --- | --- | --- | --- |
| Mail, calendar, contacts | Stalwart 1.x | AGPL-3.0 | One server for JMAP, IMAP, SMTP, CalDAV, CardDAV; administered through JMAP objects | Frequent releases with manual upgrade steps: pin the version |
| Identity | Stalwart's built-in directory and OIDC provider | AGPL-3.0 | No extra service for 1–25 people | Logout leaves tokens valid; fall back to Keycloak or Kanidm if this blocks |
| Web UI | Own TypeScript app, starting from Bulwark (Next.js with its own JMAP client) | AGPL-3.0 | Mail, calendar, contacts and files already exist there | Fork, or take over selected parts |
| Drive | OpenCloud, mounted through rclone built into `fluyo` | Apache-2.0, MIT | Go, spaces with centrally managed membership, WebDAV, WOPI, versions, tags, search, official MCP server; see [Drive](#drive) | Spaces-only setup, Office files on the mount, no official Helm chart. Fallback: Seafile Pro with SeaDrive |
| Documents | Collabora Online through WOPI | MPL-2.0 | Clean license, Helm chart | .pptx fidelity; ONLYOFFICE as alternative |
| Meet | LiveKit with La Suite Meet | Apache-2.0, MIT | One Go binary; a link opens a room | — |
| Chat | Zulip | Apache-2.0 | Clean API | Whether 25 people need it |

These choices rest on the [research](research/2026-12-building-blocks.md). Each one stays a claim
until the first spike in its milestone confirms it against running software.

## The Fluyo layer

**One Go binary, `fluyo`.**

- `fluyo serve` runs the API, the MCP server, the scheduler and serves the web UI.
- `fluyo <module> <verb>` is the CLI (`fluyo mail list`, `fluyo drive share add`).
- `fluyo tui` is the terminal UI.

CLI, TUI and MCP tools call the same functions, so an agent can do exactly what a person can.

**The CLI discovers before it asks.** A first run needs one input, a mail address. From there:

| What | How it is found |
| --- | --- |
| The Fluyo instance and its endpoints | DNS SRV records and `.well-known` documents for JMAP, CalDAV, CardDAV and OIDC |
| Login | OIDC device flow in the browser; the token goes into the operating system's keychain |
| Cluster for `fluyo deploy` | The current `kubectl` context, with the detected distribution (Rancher Desktop, k3s, a cloud provider) |
| AI tools on the machine | Config files of Claude Code, Claude Desktop and other MCP clients; `fluyo mcp install` registers the server in each one found |
| Local model runners | A reachable Ollama or OpenAI-compatible endpoint on its default port |

`fluyo doctor` prints everything it found and what is missing. Each discovered value can be
overridden by a flag or the config file, and discovery only reads: it changes another tool's
configuration after an explicit command.

**Triage state lives in the mail store.** Screening, the three streams, reply-later and set-aside
are JMAP keywords and mailboxes. Standard mail clients see them as folders, and Fluyo keeps no
second copy of mail state. Bringing a message back on a date is the one feature that needs the
scheduler.

**Audit from the first line.** Every action through API, CLI, MCP or web UI lands in one
append-only log, including the actor (person or agent) and the instruction that caused it.

**Archiving and offboarding are built in the Fluyo layer.** Stalwart's own archiving, undelete and
mailbox-access audit trail belong to its enterprise edition, which Fluyo cannot redistribute.
Fluyo exports a leaver's mailbox over JMAP into an archive share.

**Deployment.** `deploy/` holds the Kubernetes manifests for the whole instance, pinned to exact
upstream versions. Rancher Desktop is the first target; any EU provider follows.

## Drive

**One kind of storage: the space.** OpenCloud gives users without a personal space when their
OIDC role maps to its "User Light" role. Fluyo assigns that role to everyone, and `fluyo serve`
creates and manages every space with its own service account. A private working area is a space
with one member. User Light cannot share with colleagues directly; in Fluyo, adding a member to a
space is the way to share, and it goes through the Fluyo API.

**Mounting is `fluyo drive mount`.** rclone (Go, MIT) is compiled into the `fluyo` binary. One
command discovers the instance, combines all spaces the user belongs to into one drive and mounts
it:

| OS | Mechanism | Extra install |
| --- | --- | --- |
| Linux | FUSE | none on most distributions |
| macOS | rclone's built-in NFS server, mounted by the operating system | none |
| Windows | WinFsp | WinFsp |

Files stream on demand: only the byte ranges a program reads are fetched, into a size-capped
local cache. Changes upload a few seconds after a file is closed. The transport is WebDAV, so
any other WebDAV client reaches the same spaces.

**Native apps are optional.** OpenCloud's own desktop client offers on-demand files on Windows
only, and it has iOS and Android apps. They work beside the mount; Fluyo depends on none of them.

**Editing together happens in the browser.** A mount has no server-side locking: when two people
save the same .docx from desktop Word, the last save wins. Browser editing through WOPI handles
concurrent editing. The drive spike decides how Fluyo guards the desktop path, for example by
taking a WebDAV lock when a program opens an Office file and showing the file read-only to
others.

**API for people and agents.** OpenCloud provides versions (WebDAV), tags (Graph API) and search
(KQL over name, content, tag, media type, path; full text through Tika). The Fluyo API wraps
these in the same verbs as the rest of the product (`fluyo drive search`, `tag`, `versions`,
`restore`), adds the change feed, and exposes them as MCP tools. OpenCloud's official MCP server
(Apache-2.0, 57 tools) is the reference for that tool set.

**Files stay plain files.** OpenCloud's PosixFS driver, the default for new installs, stores each
space as a normal directory tree with metadata in extended attributes. Backups, ingestion
pipelines and a later move to another server work on ordinary files.

**Speed.** Agents search the index and follow the change feed; they never walk the tree over
WebDAV. OpenCloud's search service runs as one instance, which fits 25 to 250 people; the spike
measures the targets in PRD D11.

**Fallback.** Seafile Pro with SeaDrive has a native on-demand drive on Windows, macOS and Linux
and a reputation for speed. It costs about €1,100 a year for 25 users, keeps files in its own
block store, and always creates a personal library in the community edition.

## Releases and upstream independence

Fluyo decides when an upstream change reaches its users.

- **One release, one set of versions.** A Fluyo release fixes the `fluyo` binary, the web UI and
  the exact image digest of every composed server in `deploy/`. Installing release X always gives
  the same software.
- **Releasing is one command.** `sofa release` (already configured in `.sofa/config.toml`) derives
  the version and changelog from Conventional Commits; CI builds the binary and images and
  publishes the manifests.
- **Standard protocols are the only seam.** Fluyo reaches each server through JMAP, CalDAV,
  WebDAV, WOPI or OIDC. Vendor-specific calls (Stalwart's admin objects, OpenCloud's Graph API)
  live in one small adapter per server.
- **Contract tests guard every bump.** Per server, a test suite exercises exactly what Fluyo uses
  against a running instance. Raising an upstream version is one pull request: change the pin,
  run the contract tests, read the upstream release notes for manual steps.
- **Upstream moves at its own pace, Fluyo adopts at its own.** Security fixes are adopted
  quickly; feature releases wait until they bring something Fluyo needs.
- **Forked code is owned code.** The web UI starts from Bulwark and then follows its own course;
  later Bulwark changes are taken over selectively, by hand.
- **A server stays replaceable.** The adapter and its contract tests define what a replacement
  must do.

## AI: any model, any provider

AI enters Fluyo in two directions, and both are provider-agnostic.

- **From outside in: MCP.** Any AI tool that speaks MCP (Claude, or another assistant) works with
  a Fluyo instance through the built-in MCP server. MCP is an open protocol, so the choice of
  tool belongs to the user.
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

- Fluyo's own code is AGPL-3.0.
- Every composed server runs unmodified as a separate service and is reached through its standard
  protocol. Each license then applies to its own service only.
- Code copied into Fluyo comes from AGPL-compatible sources (AGPL, GPLv3, Apache-2.0, MIT, BSD,
  MPL-2.0) and keeps its notices.
- A change to an upstream server goes upstream as a contribution.

## Known risks

| Risk | Response |
| --- | --- |
| Stalwart leans on a small team and ships breaking changes often | Pin versions; talk to it through standard protocols only, so the mail backend stays replaceable |
| Desktop Office on a mount: last save wins, and forum reports mention files opening read-only or vanishing after Office's save-by-rename | The drive spike edits real Word and PowerPoint files from the mount on macOS, Windows and Linux before any drive code is written, and tests locking |
| rclone's Go packages have no stable API | Pin the rclone version; the mount sits behind one small package with its own tests |
| OpenCloud has no official Helm chart | Fluyo keeps its own manifests in `deploy/`, as for every server |
| .pptx fidelity in the browser decides whether Microsoft 365 users accept the suite | Test with real Rebrave decks in the documents spike |
| Several JMAP specs (calendars, files) are still IETF drafts | Keep CalDAV and WebDAV as the fallback path |
