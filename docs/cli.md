# The fluyo CLI

`fluyo` is one Go binary. Build it with `go build ./cmd/fluyo` (or `make build`, the release
build; see [Releases](release.md)); run the checks with `make check`
(go vet, golangci-lint with `.golangci.yml`, go test).

## Commands

| Command | What it does |
| --- | --- |
| `fluyo login --server <url>` | Signs in with the OIDC device flow: prints the link and code, opens the browser, waits for approval, stores the tokens in the operating system keychain |
| `fluyo logout` | Revokes the grant at the server's revocation endpoint, then deletes the keychain entry |
| `fluyo mail list [--limit N] [--json]` | Newest messages in the inbox: unread mark (`*`), date, sender, subject. `--json` prints an array of `{id, receivedAt, from: {name, email}, subject, unread}` |
| `fluyo version [--json]` | The Fluyo release (`dev` for a local build) and the image with digest of each engine this binary installs. `--json` prints `{version, engines: [{name, image}]}` |
| `fluyo upgrade [--context C] [--yes]` | Installs or upgrades the instance on cluster context `C` (default `rancher-desktop`, or `FLUYO_CONTEXT`) to this release: shows current and target engine images, asks to continue unless `--yes`, runs the embedded `install.sh` and `smoke-test.sh`. See [Deploy](deploy.md#upgrade) |
| `fluyo serve [--listen ADDR] [--server <url>]` | Runs the HTTP API on `ADDR` (default `127.0.0.1:8080`) against the Stalwart at `--server` (default: the server of the last `fluyo login`). See [The HTTP API](#the-http-api) |
| `fluyo tui` | Not implemented yet; exit 2 |

Exit codes: 0 success, 1 failure (including "not logged in"), 2 usage error or not implemented.

## Login

- The first login on a server registers a public client at its registration endpoint (Stalwart
  requires dynamic registration) and keeps the client id in the config file.
- Scopes: `openid offline_access urn:ietf:params:oauth:scope:mail`.
- An expired access token is refreshed with the refresh token on the next command. When the
  refresh fails, the command asks for `fluyo login` again.
- `fluyo logout` revokes the grant: Stalwart's end-session endpoint revokes nothing, while
  revocation deletes the whole grant, access token included. When revocation fails, the token
  stays in the keychain so a retry can still revoke it.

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
- **Triage** lives in Stalwart: the folders Screener, Feed, Paper Trail, Reply Later and Set Aside,
  and a Sieve script `fluyo` holding the screening decisions, which files new mail on delivery.
  Every IMAP or JMAP client sees the result as folders.

Against the local instance (see [Deploy](deploy.md)):

```sh
fluyo --connect-to mail.fluyo.test:31443:127.0.0.1:31443 --insecure serve --server https://mail.fluyo.test:31443
```

## Where things are stored

| What | Where |
| --- | --- |
| Access and refresh token | OS keychain, service `fluyo`, account = server URL |
| Server URL and client ids | `<user config dir>/fluyo/config.json` (macOS: `~/Library/Application Support/fluyo/config.json`); `FLUYO_CONFIG` overrides the path |

## Development only

Two hidden global flags reach a test server whose host name does not resolve, such as the
Stalwart spike instance. They go before the command:

```sh
fluyo --connect-to mail.fluyo.test:443:127.0.0.1:30443 --insecure login --server https://mail.fluyo.test
```

- `--connect-to HOST:PORT:ADDR:PORT` sends connections for `HOST:PORT` to `ADDR:PORT`, like
  curl's option. URLs, TLS names and the server's advertised endpoints stay unchanged.
- `--insecure` skips TLS certificate verification and prints a warning on every run.
