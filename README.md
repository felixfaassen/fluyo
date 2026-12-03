# Fluyo

**mail, calendar and files for people and agents**

A lean, self-hosted office: mail, calendar, drive, documents and meetings in one product. People
and AI agents work through the same surface: one API, with a web app, a CLI, a terminal UI and an
MCP server on top, and every action in one audit log.

![The Fluyo web app: the Inbox with To reply and Keep piles and new mail from people you know](docs/images/web-inbox.png)

## How it fits together

```mermaid
flowchart LR
  subgraph clients [Clients]
    web[Browser<br/>web app]
    cli[fluyo CLI and TUI]
    ai[AI tools<br/>through fluyo mcp proxy]
    mua[Apple Mail, Outlook,<br/>Thunderbird]
  end
  subgraph serve [fluyo serve]
    api[API · web app]
    mcp[MCP server]
    audit[(audit log)]
  end
  subgraph engines [Engines]
    stalwart[Stalwart<br/>mail, calendar,<br/>contacts, login]
    collabora[Collabora Online<br/>documents, planned]
    livekit[LiveKit<br/>meetings, planned]
  end
  web -->|HTTPS + JSON API| api
  cli -->|HTTPS + JSON API| api
  ai -->|MCP| mcp
  api --- audit
  mcp --- audit
  serve -->|JMAP| stalwart
  cli -.->|OIDC| stalwart
  serve -.->|OIDC| stalwart
  mua -->|IMAP / SMTP| stalwart
  serve -.->|WOPI| collabora
  serve -.->|room API| livekit
  classDef planned stroke-dasharray: 5 5
  class collabora,livekit planned
```

Fluyo runs three engines unchanged and builds the rest itself: the web app, the API, the drive,
admin and the `fluyo` binary. Details in [Architecture](docs/architecture.md).

## Principles

- **Light and elegant.** Opinions in place of options; nothing that fails to earn its place.
- **Agent-native.** Everything a person can do, an agent can do through the CLI, API or MCP.
- **Your client, your choice.** Open protocols (IMAP, JMAP, CalDAV, CardDAV, WebDAV, OIDC), so
  any standard client works and your data stays exportable.
- **Self-hostable and European.** Runs on Kubernetes, on your own infrastructure.
- **Any model, any provider.** AI features work with OpenAI-compatible and Anthropic APIs, and
  Fluyo works with AI switched off.

## Status

> **Early.** Mail works end to end on a local instance; calendar, drive, documents and meetings
> follow on the [roadmap](docs/roadmap.md).

What works today:

- **Mail** in the web app, the CLI, the terminal UI and through MCP: the Inbox, New senders,
  Updates, Receipts, To reply and Keep. Read and reply everywhere; search, send and sort senders
  from the CLI, the terminal UI and MCP.
- **Audit log:** every action, by a person or an agent, in one append-only log.
- **Local instance:** Stalwart and `fluyo serve` on Rancher Desktop, installed and upgraded by
  `fluyo upgrade`, with a smoke test.

| Terminal UI | CLI |
| --- | --- |
| ![fluyo tui: streams, the Inbox and the selected message](docs/images/tui.png) | ![fluyo version with the wordmark, then fluyo mail list](docs/images/cli.png) |

## Try it

Requires Rancher Desktop with Kubernetes, `kubectl`, `jq` and `openssl`; building from source
also needs Go, Node and `docker`.

1. **Get `fluyo`:** download a release binary (see [Releases](docs/release.md)), or build this
   checkout with `make build`, then `make image` for its API image.
2. **Install a local instance:** `./fluyo upgrade` installs Stalwart and the Fluyo API and runs
   the smoke test. See [Deploy](docs/deploy.md).
3. **Reach it by name:** add `127.0.0.1 mail.fluyo.test` to `/etc/hosts`, and create an account for
   yourself in Stalwart's web admin (the admin password is in [Deploy](docs/deploy.md#install)).
4. **Sign in and read mail.** The local instance has a self-signed certificate, so login takes the
   development flag `--insecure`:

   ```sh
   ./fluyo --insecure login --server https://mail.fluyo.test:31443
   ./fluyo mail list --api http://127.0.0.1:31880
   ./fluyo tui --api http://127.0.0.1:31880
   ```

5. **Open the web app** at `http://127.0.0.1:31880` and accept Stalwart's certificate once when it
   asks you to sign in.

Every command and flag is in [The fluyo CLI](docs/cli.md).

## Documentation

The [documentation index](docs/README.md) lists every document: for users, for admins and for
developers.

## License

[AGPL-3.0](LICENSE)
