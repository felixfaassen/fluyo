# Spike: Stalwart on Kubernetes (December 2026)

Spike from 2 December 2026 for issue #3. Stalwart ran on the local Rancher Desktop cluster
(k3s v1.35, context `rancher-desktop`) from the manifests in [`deploy/stalwart/`](../../deploy/stalwart/).
Every claim about Stalwart that the [architecture](../architecture.md) and the
[building-blocks research](2026-12-building-blocks.md) depend on was checked against the running
server. Each row cites the command that was run and what it returned.

## Result

- **Confirmed (11):** 2 to 12.
- **Corrected (2):** 1 (`/api/schema` is Stalwart's own schema format with 162 admin types),
  13 (per-account export exists, in the separate tool Vandelay).
- **Not checked:** none.
- **Found on the way (5):** the default listeners leave out ports 587 and 143; patch releases add
  features and can need manual steps, although the upgrade guide says patches hold fixes only;
  five of the eight releases after 1.0.0 carried a manual step; by default the server sends
  no event log to standard output; a DKIM key created through the API must come with its private key,
  unless the domain uses automatic DKIM management.

**Identity recommendation: Stalwart's built-in OIDC provider.** For users this means one
sign-in for the web UI, the `fluyo` CLI and OAuth-capable mail apps, and a sign-out in Fluyo that
ends access everywhere Fluyo issued a token, because Fluyo revokes the grant on sign-out. See
[Identity](#identity-stalwart-oidc-or-keycloak-or-kanidm).

## Versions and digests

| Component | Version | Image |
| --- | --- | --- |
| Stalwart (deployed first) | v1.2.1 | `docker.io/stalwartlabs/stalwart:v1.2.1@sha256:ed3153af935f0125ed0424b2a6d7d5891915a9249189dda76860a27f906b64ea` |
| Stalwart (upgrade target, latest 1.x) | v1.2.2 | `docker.io/stalwartlabs/stalwart:v1.2.2@sha256:7e81ee9912eb3b45eee2e5b75c3c85b316162fdb88257c22a891506d19e4ffa2` |
| stalwart-cli | 2.0.1 | `docker.io/stalwartlabs/cli:2.0.1@sha256:4380a49b2bcd46094b8e2aa022d9ed94dc36b9dee004d74e9fb94d0668d7360b` |
| Vandelay | 2.0.0 | `docker.io/stalwartlabs/vandelay:2.0.0@sha256:08a6109d958173a76c5a234f1a41941c86917fc42ac16e187c4f3a5356e4ec5a` |

The digests are those of the multi-architecture image indexes.

## Setup used for the checks

- Domain `fluyo.test`, hostname `mail.fluyo.test`, accounts `alice` and `bob`.
- The Service is a NodePort; Rancher Desktop forwards NodePorts to `127.0.0.1` on the host.
  HTTPS requests use `--connect-to mail.fluyo.test:443:127.0.0.1:30443` so that the host name
  and the URLs Stalwart advertises stay intact.
- Credentials sit in two Kubernetes Secrets (`stalwart-admin`, `stalwart-users`) and reach `curl`
  through netrc files with mode 600. `<admin.netrc>`, `<alice.netrc>`, `<bob.netrc>` and
  `<bob-app.netrc>` below stand for those files; `<…>` marks every other secret.
- `CLI` below stands for:

  ```sh
  env STALWART_URL=http://127.0.0.1:30080 STALWART_USER=admin STALWART_PASSWORD='<admin password>' \
    docker run --rm --network host -e STALWART_URL -e STALWART_USER -e STALWART_PASSWORD \
    stalwartlabs/cli@sha256:4380a49b2bcd46094b8e2aa022d9ed94dc36b9dee004d74e9fb94d0668d7360b
  ```

## Administration: how the domain and accounts were created

Both ways go through the same JMAP endpoint, `/jmap`, with the `urn:stalwart:jmap` capability.
Admin object types carry the `x:` prefix.

- **JMAP:** the domain, the server hostname and `alice` were created with `x:Domain/set`,
  `x:SystemSettings/set` and `x:Account/set` in plain JMAP requests (shown under claim 1).
- **stalwart-cli:** `bob` was created with `CLI create Account/User` (claim 2). Settings changes
  take effect after `CLI create Action/ReloadSettings --json '{}'`; the CLI refuses the command
  without a payload (`error: no input provided`).
- The first administrator is the recovery administrator from `STALWART_RECOVERY_ADMIN`. While that
  variable is set it is a permanent full-access credential that bypasses two-factor
  authentication; issue #4 should create a regular administrator and drop the variable.

## Claims

| # | Claim | Status | Command | Observed |
| --- | --- | --- | --- | --- |
| 1 | Administration runs as JMAP objects; `/api/schema` publishes a JSON Schema of the object types | **Corrected** | `curl --netrc-file <admin.netrc> -L http://127.0.0.1:30080/api/schema \| gunzip \| jq 'keys'`; then `curl --netrc-file <admin.netrc> -H 'Content-Type: application/json' --data '{"using":["urn:ietf:params:jmap:core","urn:stalwart:jmap"],"methodCalls":[["x:Domain/set",{"create":{"d1":{"name":"fluyo.test",…}}},"0"],["x:SystemSettings/set",{"update":{"singleton":{"defaultHostname":"mail.fluyo.test","defaultDomainId":"#d1"}}},"1"]]}' http://127.0.0.1:30080/jmap/` and `x:Account/set` with `{"@type":"User","name":"alice","domainId":"b",…}` | Administration is JMAP: `{"x:Domain/set",{"created":{"d1":{"id":"b"}}}}`, `{"x:Account/set",{"created":{"a1":{"id":"b"}}}}`. `/api/schema` redirects (302) to a content-addressed URL and returns gzip JSON with keys `dashboards, enums, fields, forms, layouts, lists, objects, schemas`: Stalwart's own format, without `$schema`, with UI forms and layouts beside the field types. It lists **168 object types, 162 of them `x:` admin types** (plus 463 schemas and 204 enums), against "about 130" in the research |
| 2 | `stalwart-cli` uses the same API | Confirmed | `CLI create Account/User --field name=bob --field domainId=b --field 'credentials={"0":{"@type":"Password","secret":"<bob password>"}}'`; `CLI --debug get Account c` | `Created Account c`. Debug output: `GET /api/schema` → 302 → 200, `GET /jmap/session`, `POST /jmap` (twice). No other endpoint |
| 3 | Mail submitted over SMTP is readable over IMAP and over JMAP | Confirmed | `curl -k --netrc-file <alice.netrc> --mail-from alice@fluyo.test --mail-rcpt bob@fluyo.test -T msg1.eml smtps://127.0.0.1:30465`; `curl -k --netrc-file <bob.netrc> "imaps://127.0.0.1:30993/INBOX;UID=1;SECTION=HEADER.FIELDS%20(SUBJECT%20FROM)"`; `Email/query` + `Email/get` for account `c` over `/jmap/` | SMTP `250`. IMAP: `From: Alice Test <alice@fluyo.test>` / `Subject: spike message 1`. JMAP: `{"subject":"spike message 1","from":[{"name":"Alice Test","email":"alice@fluyo.test"}],"mailboxIds":{"a":true},…}` |
| 4 | JMAP keywords and mailboxes set over JMAP show up as IMAP flags and folders | Confirmed | `Mailbox/set` create `Projects`; `Email/set` update `{"mailboxIds/#m1":true,"keywords/$flagged":true,"keywords/fluyo-todo":true}`; `curl -k --netrc-file <bob.netrc> imaps://127.0.0.1:30993/ -X 'LIST "" "*"'`; `curl … imaps://127.0.0.1:30993/Projects -X 'UID FETCH 1:* (FLAGS)'` | `* LIST () "/" "Projects"`; `* 1 FETCH (UID 1 FLAGS ($hasnoattachment \Flagged \Seen fluyo-todo))`. Custom keywords pass through as IMAP keywords |
| 5 | CalDAV and CardDAV work with a standard client | Confirmed | Event and contact created over JMAP (`CalendarEvent/set`, `ContactCard/set`), read back with `curl -X REPORT -H 'Depth: 1'` and a `calendar-query` on `/dav/cal/bob%40fluyo.test/default/` and an `addressbook-query` on `/dav/card/bob%40fluyo.test/default/` | The event comes back as iCalendar with `UID:spike-event-1@fluyo.test`, `SUMMARY:Spike review`, `DTSTART;TZID=Europe/Amsterdam:20261203T100000` and a generated `VTIMEZONE`; the contact as vCard 4.0 with `FN:Carol Contact`, `EMAIL;PROP-ID=e:carol@fluyo.test`. `/.well-known/caldav` redirects to `/dav/cal`. Collections are addressed by full address (`bob%40fluyo.test`) |
| 6 | JMAP for Calendars and Contacts is available | Confirmed | `curl --netrc-file <admin.netrc> http://127.0.0.1:30080/jmap/session` | Capabilities include `urn:ietf:params:jmap:calendars`, `…:calendars:parse`, `…:contacts`, `…:contacts:parse`, plus `…:filenode`, `…:principals`, `…:principals:availability` |
| 7 | Built-in OIDC provider supports the device flow and publishes `/.well-known/openid-configuration` and JWKS | Confirmed | `curl -k --connect-to … https://mail.fluyo.test/.well-known/openid-configuration`; `…/auth/jwks.json`; register a public client at `/auth/register`; `POST /auth/device`; approve as `bob` with the same `POST /api/auth` `{"type":"authDevice",…,"consent":true}` that the `/device` page sends; `POST /auth/token` with `grant_type=urn:ietf:params:oauth:grant-type:device_code` | Discovery lists `device_authorization_endpoint`, `end_session_endpoint`, `revocation_endpoint`, `jwks_uri`, ES256. JWKS holds one EC P-256 key. Device response: `user_code`, `verification_uri: https://mail.fluyo.test/device`, `expires_in: 1800`, `interval: 5`. Token response: `bearer`, `expires_in: 3600`, access, refresh and ID token. ID token claims: `iss, sub, aud, nbf, iat, exp, preferred_username, email, email_verified, name`, **no `auth_time`**. Two details: dynamic registration requires `authorization_code` in `grant_types`, and a client must list its scopes at registration or `/auth/device` answers `invalid_scope` |
| 8 | OIDC logout leaves issued tokens valid | Confirmed | `GET /jmap/session` with the access token; `POST /auth/logout` with `id_token_hint`; the same request again; `grant_type=refresh_token`; then `POST /auth/revoke` with the refresh token and both access tokens again | Before logout `200`, logout `200`, after logout `200`; the refresh after logout succeeds and returns **no ID token**. After `/auth/revoke`: both access tokens `401`, because revocation deletes the whole grant. Admins can delete grants as `x:OAuthGrant` objects ("Deleting it signs the application out") |
| 9 | App passwords work for IMAP/SMTP | Confirmed | `x:AppPassword/set` as `bob` with `{"description":"Thunderbird spike"}`; `curl -k --netrc-file <bob-app.netrc> imaps://127.0.0.1:30993/ -X 'EXAMINE INBOX'`; `curl -k --netrc-file <bob-app.netrc> --mail-from bob@fluyo.test --mail-rcpt alice@fluyo.test -T msg2.eml smtps://127.0.0.1:30465` | The server generates a 40-character secret and returns it once in the `created` response. IMAP `* 1 EXISTS`; SMTP `250`. The user name is the account name, the password the app password |
| 10 | DKIM keys, aliases and groups can be provisioned through the admin API | Confirmed | One request with `x:DkimSignature/set` (`Dkim1Ed25519Sha256`, selector `spike-ed`), `x:Account/set` (`@type: Group`, `team`), `x:Account/set` update (alias `info`, `memberGroupIds`), `x:MailingList/set` (`announce`); then the same `x:DkimSignature/set` with `privateKey: {"@type":"Text","secret":"<PEM from openssl genpkey -algorithm ed25519>"}`; read back with `/get`; mail to `info@fluyo.test` | Group, alias and mailing list: created in one call (`team@fluyo.test`, alias `info` on alice, both users in group `d`, list `announce@fluyo.test`). DKIM without a key fails: `Failed to validate DKIM signature: … Property 'secret' is required`; with a key it is created with `stage: active`. Mail to `info@` lands in alice's inbox. With `x:Domain/set` `dkimManagement: {"@type":"Automatic"}` Stalwart generates the key itself: an RSA signature with selector `v1-rsa-20261202` appeared within seconds (`createdAt` 15:59:24Z), and rotation runs as the `DkimManagement` task. Fluyo uses automatic management and reads the public key from `x:DkimSignature/get` for the DNS record |
| 11 | A patch upgrade needs manual steps | Confirmed | See [Upgrade](#upgrade-v121-to-v122) | v1.2.1 → v1.2.2 needed one manual step on this instance (a `SpamFilterMaintenance` task with `updateRules`) and names a second for instances with authenticated relay routes. The data store opened without migration; mail, flags, folders, events, DKIM keys, the mailing list and the app password all survived |
| 12 | Resource use of one idle instance | Confirmed | `kubectl --context rancher-desktop -n stalwart top pod --containers`, after 10 minutes without traffic (16:00:42 to 16:11 UTC, v1.2.1, no resource limits set); `kubectl … exec deploy/stalwart -- du -sh /var/lib/stalwart` | `stalwart   1m   229Mi`: 1 millicore CPU and 229 MiB memory. The RocksDB directory holds 76 MiB with two accounts and a handful of messages. Issue #4 can set a request of 50m CPU and 256Mi memory with a 512Mi limit as a starting point |
| 13 | Per-account export exists in 1.x, or not | **Corrected** | Schema search for export, backup and import; `CLI --help`; `stalwart --help` in the pod; Vandelay as a one-off pod: `vandelay import jmap --url https://mail.fluyo.test --allow-invalid-certs --auth-basic bob --account-name bob@fluyo.test /work/bob.sqlite` (password from the `stalwart-users` Secret) | Server, CLI and admin API offer only a whole-store dump (`stalwart --export <PATH>`, offline, for moving between backends). Per-account export exists in the separate tool **Vandelay** (`stalwartlabs/vandelay`, 2.0.0): `vandelay import jmap` writes one account into a SQLite archive over JMAP, `vandelay export` restores it. Run against bob: 6 mailboxes, 1 address book, 1 calendar, 2 identities, 2 participant identities, 1 email, 1 contact, 1 event; 15 created, 0 failed |

## Found on the way

- **Default listeners:** `CLI query NetworkListener --json` lists `http` 8080, `https` 443,
  `smtp` 25, `submissions` 465, `imaps` 993, `pop3s` 995 and `sieve` 4190. Submission on 587 and
  IMAP on 143 (both STARTTLS) are absent; `curl smtp://127.0.0.1:30587` got no banner. Clients use
  465 and 993. The manifests expose only the ports that listen.
- **Patch releases:** the upgrade guide says a patch "contains only fixes and needs no further
  review". v1.2.2 adds online backups, a mirrored blob store, QR-code decoding in the spam filter
  and OAuth relay authentication, and lists two manual steps. Every release, patch included,
  needs its notes read.
- **Release cadence:** nine releases from 1.0.0 (26 October) to 1.2.2 (30 November). Manual steps
  appear in 1.0.2 (re-enable encryption at rest), 1.0.3 (new OAuth scopes for third-party apps),
  1.1.0 and 1.2.0 (new permissions in default roles, `STALWART_UPDATE_ROLE_PERMISSIONS=true`) and
  1.2.2. 1.0.1, 1.1.1 and 1.2.1 had none (`gh api repos/stalwartlabs/stalwart/releases`).
- **Logging:** `kubectl logs deploy/stalwart` shows only the startup warning about
  `STALWART_RECOVERY_ADMIN` (v1.2.2) or nothing (v1.2.1), and the log viewer `x:Log/query`
  answers `serverUnavailable` on this setup. Issue #4 should configure a log destination on
  standard output.
- **Advertised URLs:** after `defaultHostname` is set and settings are reloaded, the session
  advertises `https://mail.fluyo.test/jmap/`. Before that it used the pod name. A deployment
  reachable on another port must set `STALWART_PUBLIC_URL`.

## Upgrade: v1.2.1 to v1.2.2

v1.2.2 is the latest 1.x release; v1.2.1 is the patch release before it. Its notes list two
manual steps: run a `SpamFilterMaintenance` task with `updateRules`, and re-enter the credentials
of SMTP relay routes that used `authUsername` and `authSecret`. This instance has no relay
routes, so it needed the first step only.

1. Change the image in `deploy/stalwart/stalwart.yaml` to
   `stalwartlabs/stalwart:v1.2.2@sha256:7e81ee99…e4ffa2` and apply it:
   `kubectl --context rancher-desktop apply -f deploy/stalwart/stalwart.yaml`, then
   `kubectl --context rancher-desktop -n stalwart rollout status deploy/stalwart --timeout=300s`.
   The `Recreate` strategy stops the old pod before the new one starts, because RocksDB takes an
   exclusive lock; mail is unreachable for the seconds in between.
2. Check the version: `kubectl … exec deploy/stalwart -- /usr/local/bin/stalwart --version` →
   `1.2.2`.
3. Run the manual step: `CLI create Task/SpamFilterMaintenance --field maintenanceType=updateRules`
   → `Created Task egx0717pgbmcb`. The task fetches `spam-filter-rules.json.gz` from GitHub
   (the `spamFilterRulesUrl` setting), so the server needs outbound HTTPS. The task disappears from
   `x:Task` when it is done; the installed rules version could not be read back, because the log
   viewer is unavailable on this setup.
4. Verify the data: `UID FETCH 1:* (FLAGS)` on `Projects` with the app password still returns
   `\Flagged … fluyo-todo`; `x:Account/query` returns `d, c, b`; the CalDAV `calendar-query`
   returns `SUMMARY:Spike review`.

The startup log of v1.2.2 adds a warning that `STALWART_RECOVERY_ADMIN` is set outside recovery
mode.

For Fluyo this means the contract tests run after every engine bump, and the bump pull request
lists the release notes' manual steps as tasks for the instance admin, patch releases included.

## Identity: Stalwart OIDC, or Keycloak or Kanidm

**Recommendation: Stalwart's built-in OIDC provider.**

What users get: one account and one sign-in for the web UI, the `fluyo` CLI (device flow),
OAuth-capable mail apps and DAV clients, with two-factor authentication, passkeys and app
passwords for older clients. Signing out of Fluyo ends that session's access at once, because
Fluyo revokes the grant at `/auth/revoke`; the admin can sign a person out of every app by
deleting their `x:OAuthGrant` objects or changing their password.

What it costs:

- Logout at `/auth/logout` revokes nothing (claim 8). Fluyo must call `/auth/revoke` on every
  sign-out; the contract tests cover this.
- No `auth_time` claim and no new ID token on refresh (claim 7). Fluyo cannot ask the provider
  for a recent sign-in before a sensitive action; it re-checks with a fresh device or code flow
  instead.
- No single sign-out across applications: each grant ends separately.

Keycloak or Kanidm would add a service to run, back up and upgrade, and Stalwart would then use
them through its OIDC directory, with password logins for that domain refused (v1.2.1 notes).
They become worth it when Fluyo needs federation with a customer's identity provider, SCIM
(Stalwart's SCIM is enterprise-only) or central session management. Kanidm is the leaner choice
for a small instance; Keycloak for federation.

## Runbook

This is the spike's runbook, kept as a record. To deploy Fluyo, follow [Deploy](../deploy.md):
the manifests have since moved to namespace `fluyo` with NodePorts 31xxx and no recovery
administrator.

Run from the repository root in zsh, against the `rancher-desktop` context. The NodePorts
30080, 30443, 30025, 30465 and 30993 must be free.

Deploy (the namespace comes from the manifest, so the Secret follows it; the pod waits for the
Secret):

```sh
kubectl --context rancher-desktop apply -f deploy/stalwart/stalwart.yaml
kubectl --context rancher-desktop -n stalwart create secret generic stalwart-admin --from-literal=recovery-admin="admin:$(openssl rand -hex 16)"
kubectl --context rancher-desktop -n stalwart rollout status deploy/stalwart --timeout=300s
curl -sS -o /dev/null -w '%{http_code}\n' http://127.0.0.1:30080/healthz/live
```

The last command prints `200`. The `create secret` command runs once per cluster; a second run
stops with `secrets "stalwart-admin" already exists` and keeps the existing password. Configure the server with the CLI, authenticated as the recovery
administrator whose password stays in the Secret:

```sh
env STALWART_URL=http://127.0.0.1:30080 STALWART_USER=admin STALWART_PASSWORD="$(kubectl --context rancher-desktop -n stalwart get secret stalwart-admin -o jsonpath='{.data.recovery-admin}' | base64 -d | cut -d: -f2)" docker run --rm --network host -e STALWART_URL -e STALWART_USER -e STALWART_PASSWORD stalwartlabs/cli@sha256:4380a49b2bcd46094b8e2aa022d9ed94dc36b9dee004d74e9fb94d0668d7360b query Domain --fields id,name
```

The domain, hostname and accounts of this spike were created as described under
[Administration](#administration-how-the-domain-and-accounts-were-created).

Upgrade: change the image digest in `deploy/stalwart/stalwart.yaml`, run the `apply` and
`rollout status` commands above, then the manual steps from the release notes, as in
[Upgrade](#upgrade-v121-to-v122).

Measure idle use:

```sh
kubectl --context rancher-desktop -n stalwart top pod --containers
```
