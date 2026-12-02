# Roadmap

Ten milestones. Each one ends with something in real use. The MVP is the first three: one person
handling all their mail through Fluyo, with an agent working alongside. Requirement IDs refer to
the [PRD](prd.md).

| Milestone | Delivers | Done when |
| --- | --- | --- |
| **Foundation** | Stalwart on Rancher Desktop from `deploy/`; the `fluyo` binary with login and a JMAP client; the research claims about Stalwart confirmed or corrected; one-command release and upgrade with pinned upstream versions and the first contract tests (P1, P6, P9–P11) | A mail from outside arrives, `fluyo mail list` shows it, a CalDAV client syncs an event, and a tagged release installs on a clean cluster |
| **Mail for agents** | `fluyo mail` (list, read, search, send, triage); the same functions as MCP tools; TUI for mail; audit log; discovery of instance, cluster and AI tools with `fluyo doctor` (P2–P5, P7, P14, M6) | On a fresh laptop, a mail address is enough to log in; Claude triages a test inbox through MCP and every action is in the audit log |
| **Web mail** | Web UI with screening, three streams, reply later, set aside, bring back, files view, central signature; deployment on an EU cluster with a test domain (M1–M5, M7, M8) | Felix uses it for all mail on the test domain for two weeks |
| **Calendar and contacts** | Web, CLI and MCP for calendar and contacts; colleagues' calendars with details; booking link under the signature, usable by agents (C1–C3, C5–C7) | A meeting with an Outlook user is planned, accepted and moved, and an outsider books a slot through the booking link |
| **Drive** | Fluyo's own drive: one folder tree with group access on top-level folders; a spike on Office files, locking and speed first; web file view; mount with on-demand streaming on Linux, macOS and Windows; versions; tags, metadata and search; external links; ingestion hooks; tested backup and restore (D1–D14) | A top-level folder is created and mounted on a Mac and a Linux machine, a deck is edited in PowerPoint straight from the mount, an agent finds and tags it through the CLI, and the folder closes for someone removed from its group within a minute |
| **Documents** | Browser editing through WOPI; the same files from desktop Office (O1, O2) | Two people edit one Rebrave deck in the browser, then one finishes it in PowerPoint |
| **Meet** | Fluyo's own meeting page on LiveKit; meeting link on every event; screen sharing; a decision on whether chat is built (C4, V1–V3) | A client joins a call from an invitation link without installing anything |
| **Admin and compliance** | Management console; provisioning by CLI and API; offboarding archive; retention; audit export; ISO 27001 mapping; backup and restore (A1–A6, M10) | A test user is onboarded and offboarded by script, with archive and audit evidence |
| **Assistant** | Personal assistant with a model of choice; instructions; do-or-ask rules; smart views; the provider-agnostic model interface (I1–I4, M9, P12, P13) | The assistant runs Felix's inbox for a week within its rules, once on a hosted model and once on a self-hosted one |
| **Rollout** | Mobile app (PWA); migration from Microsoft 365; Rebrave pilot; open-source release (P8) | Rebrave works on Fluyo and the repository is public |

## Order and dependencies

- Foundation, Mail for agents and Web mail run in sequence: each builds on the previous one.
- Calendar and contacts reuses the Stalwart connection and the web shell from Web mail.
- Drive starts with a spike on Fluyo's own drive; Documents and Meet each start with a spike that
  confirms or replaces their engine named in the [architecture](architecture.md).
- Admin and compliance collects admin functions that earlier milestones already expose in the CLI.
- Issues for a milestone are written when it starts, so they carry the lessons of the ones before.
