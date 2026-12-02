# Fluyo

A lean, AI-native office: mail, calendar, drive, documents and meetings in one self-hosted
product. One API, CLI, terminal UI and MCP server sit underneath, so people and AI agents work
through the same surface.

> **Status: early.** Fluyo is under active development and not ready for use. Today you can install
> a local instance (mail server only) and sign in and list your inbox from the CLI.

## Principles

- **Light and elegant.** Opinions in place of options; nothing that fails to earn its place.
- **Agent-native.** Everything a person can do, an agent can do through the CLI, API or MCP.
- **Your client, your choice.** Open protocols (IMAP, JMAP, CalDAV, CardDAV, WebDAV, OIDC), so
  any standard client works and your data stays exportable.
- **Self-hostable and European.** Runs on Kubernetes, on your own infrastructure.
- **Any model, any provider.** AI features work with OpenAI-compatible and Anthropic APIs, and
  Fluyo works with AI switched off.

Fluyo runs three engines unchanged — [Stalwart](https://stalw.art) (mail, calendar, contacts,
login), [Collabora Online](https://www.collaboraonline.com) (documents) and
[LiveKit](https://livekit.io) (meetings) — and builds the rest itself: the drive, the web UI,
admin, and the `fluyo` binary.

## Try it

Requires a local Kubernetes cluster (Rancher Desktop), `kubectl` and Go.

```sh
sh deploy/install.sh        # install a local instance
sh deploy/smoke-test.sh     # check mail, IMAP, JMAP and login work
go build ./cmd/fluyo        # build the CLI
```

See [docs/deploy.md](docs/deploy.md) and [docs/cli.md](docs/cli.md).

## Documentation

- [Product requirements](docs/prd.md)
- [Architecture](docs/architecture.md)
- [Roadmap](docs/roadmap.md)

## License

[AGPL-3.0](LICENSE)
