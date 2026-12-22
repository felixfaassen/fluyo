# Fluyo documentation

One line per document. Files marked *generated* come from the code: `make docs` rewrites them and
`make test` fails while one is stale, so change the code and regenerate instead of editing them.

## For users

- [The fluyo CLI](cli.md): the commands, signing in, mail, audit and agents, MCP, discovery and doctor.
- [CLI reference](cli-reference.md) (*generated*): the `--help` text of every command and verb.
- [MCP tools](mcp.md) (*generated*): each tool an AI tool can call, with its arguments.
- [Signature](cli.md#signature): the signature for everyone, your own fields in it, and how
  Thunderbird and Outlook get it.
- [Mail streams](cli.md#mail): Inbox, New senders, Updates, Receipts, To reply and Keep, and the
  verbs that move mail between them.

## For admins

- [Deploy](deploy.md): install a local instance, smoke test, back up and restore, uninstall.
- [Upgrade](deploy.md#upgrade): move an instance to another release, or back.
- [Booking page style](booking-style.md): give the public booking and offer pages your
  organisation's look with a style sheet: the class names, the rules a sheet keeps to, and the CSP.
- [Releases](release.md): cut a release, install one, and what CI checks.

## For developers

- [Architecture](architecture.md): the engines, the Fluyo layer, the drive and the licensing rule.
- [API spec](api/openapi.json) (*generated*): the OpenAPI 3.1 document of `fluyo serve`.
- [Contract tests](release.md#what-ci-guards): the tests in `contract/` against a running
  instance, and when CI runs them.
- [Web app](../web/README.md): build, run and test the web app, and the token rule.
- [Web mail design](design.md): the three approved canvases (Mail, Calendar, Drive) and the design
  system, which screens belong to which issue, and the `tokens.json` rule.
- [Lessons](lessons.md): rules this repository learned from corrections, for every session.
- [PRD](prd.md): what Fluyo is for and what it must do.
- [Roadmap](roadmap.md): the order in which it gets built.
- [Research](research/): the building-block research and the Stalwart spike.
- [Drive, Documents and Meet](research/2026-12-drive-documents-meet.md): the engine choices for
  milestones 5 to 7 re-checked, with spike plans, open decisions and a cluster size.
- [Drive spike](research/2026-12-drive-spike.md): the WebDAV drive prototype measured against the
  mount and speed promises, with the sign-in decision; its
  [manual script](research/2026-12-drive-spike-manual.md) covers Office, Windows, Finder and Android.
- [Calendar spike](research/2026-12-calendar-spike.md): sharing, privacy, availability,
  invitations and contacts checked on Stalwart, with JMAP or CalDAV per operation.
- [Organisation calendar spike](research/2026-12-org-calendar-spike.md): sharing with everyone,
  group-owned calendars and rooms on Stalwart without an admin key, with the build proposed.
