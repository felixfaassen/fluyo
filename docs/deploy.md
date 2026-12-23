# Deploy a local Fluyo instance

One Fluyo instance runs in namespace `fluyo` on a local Kubernetes cluster: Stalwart (mail,
calendars, contacts, OIDC) in [`deploy/stalwart/`](../deploy/stalwart/) and the Fluyo API
(`fluyo serve`, with the audit log) in [`deploy/fluyo/`](../deploy/fluyo/). Later services get
their own directory and a line in [`deploy/kustomization.yaml`](../deploy/kustomization.yaml).

Run every command from the repository root in zsh.

## Prerequisites

- Rancher Desktop with Kubernetes enabled (context `rancher-desktop`). Rancher Desktop forwards
  NodePorts to `127.0.0.1` on the host.
- `kubectl`, `curl`, `jq` and `openssl` on the `PATH`; `docker` for a dev build's API image
  (below) and for `stalwart-cli`.
- About 1 GiB of memory free for Stalwart: it requests 384Mi, its idle use, and may grow to a 1Gi
  limit, because it keeps about 11Mi per 1,000 messages and needs headroom for its nightly purge.
  The API requests 32Mi and may grow to 256Mi.
- With documents on (`--documents`), another 1.5 GiB for Collabora Online: it requests 512Mi (its
  idle use, 470Mi measured in CI) and may grow to a 1536Mi limit as documents open. The instance's
  limits then add up to about 2.8 GiB (requests about 930Mi); give the Rancher Desktop VM at least that much beside its own
  system pods, or Collabora's pod stays Pending or is killed when it outgrows the node.
- These NodePorts free on the cluster:

  | Port on 127.0.0.1 | Service |
  | --- | --- |
  | 31080 | HTTP: admin API, JMAP (`http://127.0.0.1:31080`) |
  | 31443 | HTTPS: public URL, OIDC (`https://localhost:31443`) |
  | 31025 | SMTP (inbound mail) |
  | 31465 | SMTP submission over TLS |
  | 31993 | IMAP over TLS |
  | 31880 | Fluyo API and web app (`http://127.0.0.1:31880/`) |
  | 31980 | Collabora Online, when documents are on (`http://127.0.0.1:31980`) |

## Install

Run the `fluyo` binary of the release you want (a release's assets, or `go build ./cmd/fluyo` for
this checkout):

```sh
./fluyo upgrade
```

It prints the engine images running now and the ones this release installs, asks to continue
(`--yes` skips the question), then runs this release's `deploy/install.sh` and
`deploy/smoke-test.sh`, which the binary carries. `--context NAME` picks the cluster (default
`rancher-desktop`, or `FLUYO_CONTEXT`). From a checkout, the scripts also run directly:

```sh
sh deploy/install.sh
```

**The API image.** A release binary installs `ghcr.io/felixfaassen/fluyo:<its version>`, which the
release workflow pushes. A dev build (`go build`, or `make build` without `VERSION`) installs
`ghcr.io/felixfaassen/fluyo:dev`, which you build on this machine first:

```sh
make image
```

`install.sh` then uses that local image: on Rancher Desktop it runs from the docker (or nerdctl
`k8s.io`) image store directly; on a kind context the script runs `kind load docker-image`. On
k3s, import it into the cluster's runtime as root (`docker save ghcr.io/felixfaassen/fluyo:dev |
sudo k3s ctr images import -`); the script then finds it in the node's image list. Each
install restarts the API with a dev image, so a rebuilt image takes effect. It restarts the API
once, at the end, also when its ConfigMaps `fluyo-instance` or `fluyo-ca` changed.

The script applies the manifests with `kubectl apply -k deploy/`, waits for the rollout and
configures Stalwart through its JMAP admin API. It prints one line per resource or setting with
`created`, `changed` or `unchanged`, and ends with
`ready: https://localhost:31443, API http://127.0.0.1:31880 …`.
Running it again changes nothing and exits 0.

Flags, each with an environment variable as an alternative:

| Flag | Environment | Default |
| --- | --- | --- |
| `--context` | `FLUYO_CONTEXT` | `rancher-desktop` |
| `--domain` | `FLUYO_DOMAIN` | `fluyo.test` |
| `--hostname` | `FLUYO_HOSTNAME` | `mail.<domain>` |
| `--public-host` | `FLUYO_PUBLIC_HOST` | `localhost` |

`--drive` and `--documents` (or `--no-documents`) switch the drive and browser editing on (or
off); see the list below.

The public host is the name the browser and the CLI reach the instance on; the host name is the
mail server's own name (SMTP greeting, message ids).

**Admins.** The accounts that may change the settings for everyone (the signature, the booking
policy and the calendar settings, on the Admin page) are the `--admins` argument of
the API in `deploy/fluyo/fluyo.yaml`, comma-separated. Each is a Stalwart account name, the name
you sign in with (`felix`), compared without regard to case; an email address such as
`felix@fluyo.test` does not match. The file ships with the placeholder `felix`; put your own
accounts there before you install; the install makes them the members of the group `calendars`
([Groups for everyone](#groups-for-everyone)). See [Signature](cli.md#signature).

What the install sets up:

- **Secrets, generated once and never overwritten:** `stalwart-admin` (keys `username` and
  `password`, the regular administrator) and `stalwart-recovery` (key `STALWART_RECOVERY_ADMIN`).
- **ConfigMap `stalwart-instance`:** `STALWART_PUBLIC_URL=https://<public host>:31443`, so the URLs
  Stalwart advertises (JMAP session, OIDC issuer) carry the host name and port it is reached on.
- **Administrator:** a fresh Stalwart has no account. On the first run the script sets
  `STALWART_RECOVERY_ADMIN` from the recovery Secret, creates the account `admin` with the Admin
  role, and removes the variable again. The running Deployment has no recovery administrator.
- **ConfigMap `fluyo-instance`:** `FLUYO_CONNECT=<public host>:31443:stalwart:443`. The JMAP
  session names Stalwart by its public URL, which inside the cluster is not Stalwart, so the API
  sends that host and port to the Stalwart Service (`fluyo --connect-to`).
- **TLS certificate:** one certificate for HTTPS (31443), IMAP (31993) and SMTP submission
  (31465), valid for `<public host>`, `<hostname>` and `127.0.0.1`. It comes from a CA the install
  makes on this machine. That CA may sign only these names and the domain (X.509 name
  constraints), and its private key is deleted right after signing, so trusting it trusts this
  instance and nothing else. Secret `fluyo-tls` holds the certificate, its key and the CA
  certificate; ConfigMap `fluyo-ca` holds the CA certificate for the CLI and the API. The
  certificate lasts 825 days (the most macOS accepts); an install that finds it with under 30
  days left, or missing a name, replaces CA and certificate together. Stalwart serves it as its
  default certificate.
- **The Fluyo API:** Deployment `fluyo` (one replica, `Recreate`, as one process writes the
  audit log), volume `fluyo-data` for the audit log, the agent grants, each person's settings and
  the booking pages' keys and bookings, NodePort 31880 with `externalTrafficPolicy: Local`, probes
  on `/healthz`. `Local` keeps each visitor's address up to `fluyo serve`, where the booking page's
  limits per address count it; the port then answers only on the node that runs the pod. A proxy or
  load balancer in front of the API hands every visitor its own address, so all visitors share one
  limit until `fluyo serve` reads a forwarded header from a trusted proxy. That header is still to
  come, with the EU cluster (#19). It serves MCP for AI tools at
  `http://127.0.0.1:31880/mcp`; `--mcp=off` in [`deploy/fluyo/fluyo.yaml`](../deploy/fluyo/fluyo.yaml)
  switches that off for everyone. See [Audit and agents](cli.md#audit-and-agents) and
  [MCP](cli.md#mcp).
- **The drive**, off until switched on: `fluyo upgrade --drive` (or `sh deploy/install.sh
  --drive`) applies [`deploy/drive/`](../deploy/drive/) instead of `deploy/`, which adds volume
  `fluyo-drive` (PVC, 10Gi) for the drive's files, versions and index, mounts it in the API and
  sets `FLUYO_DRIVE_DIR`. An instance that never switches it on has no such volume. Once the volume
  exists, every later install keeps the drive on, without the flag; an install that cannot read
  the volume stops, with the drive as it was. To switch it off:
  1. `kubectl -n fluyo delete pvc fluyo-drive --wait=false`. The volume stays `Terminating` while
     the API mounts it. With the default reclaim policy (`Delete`) the drive's files, versions and
     index go with it; back them up first.
  2. `fluyo upgrade` (without `--drive`). It counts a volume being deleted as gone and applies
     `deploy/`, which takes the mount out of the API; Kubernetes then removes the volume.
  This order follows from Kubernetes' volume protection and has not yet been run on an instance.
  The API's memory limit is 256Mi, since its working set reached 126Mi with the drive on. See
  [Drive](cli.md#drive).
- **Documents (browser editing)**, off until switched on: `fluyo upgrade --documents` (or `sh
  deploy/install.sh --documents`) applies [`deploy/collabora/`](../deploy/collabora/): Collabora
  Online (CODE, image `collabora/code` pinned by digest), one replica without an autoscaler, on
  NodePort 31980 for the browser and Service `collabora:9980` for the API. Every later install keeps
  it while Deployment `collabora` exists; `fluyo upgrade --no-documents` deletes it again and prints
  `changed: documents off`. It holds no files of its own (every save goes back to the drive over
  WOPI), so switching it off loses nothing. The install sets `FLUYO_DOCUMENTS_URL` in ConfigMap
  `fluyo-instance` to `http://collabora:9980`, or empty with documents off, and `fluyo serve
  --documents-url` reads it: the API's start line ends in `documents on http://collabora:9980` or
  `documents off`, and the web app offers editing in the browser only when it is on. Beside it,
  `FLUYO_WOPI_URL` (`fluyo serve --wopi-url`) is `http://fluyo:8080`, the API as Collabora reaches
  it, so every file's `WOPISrc` names the one host `aliasgroup1` accepts. The web app's
  Content-Security-Policy frames the editor's origin from the WOPI discovery
  (`http://127.0.0.1:31980`). Settings, in
  [`deploy/collabora/collabora.yaml`](../deploy/collabora/collabora.yaml):
  - `aliasgroup1=http://fluyo:8080`: the only WOPI host Collabora accepts is the API, as it reaches it
    on its Service; a file from any other host is refused.
  - `server_name=127.0.0.1:31980`: the editor's addresses in the WOPI discovery carry the NodePort,
    so a browser reaches them. `--o:net.frame_ancestors=127.0.0.1:31880` lets the web app frame the
    editor. Change both together with `--public-url` in `deploy/fluyo/fluyo.yaml`.
  - Plain HTTP, as for the API on 31880; one spare document process
    (`--o:num_prespawn_children=1`) and no admin console.
  - Jails by copying: `--o:mount_jail_tree=false` makes Collabora link or copy its template into
    each document's jail, so the pod runs without extra capabilities (no `SYS_ADMIN` or
    `MKNOD`). Whether a document opens and saves this way is verified in #153.
  - Log level `warning`, also during startup (`logging.level_startup`, default `trace`) and as the
    most a client may ask for (`logging.most_verbose_level_settable_from_client`, default
    `notice`). Collabora puts the `access_token` in its WOPI URLs and logs every save's URL at
    `information` level, so `kubectl logs deploy/collabora` shows no token while saves succeed. A
    failed save still logs its URL, token included, at `error` level; `deploy/collabora_test.go`
    pins the three settings.
  - Memory: requests 512Mi and limit 1536Mi. Idle it uses about 470Mi, measured in CI's
    `contract` workflow against `COLLABORA_MEMORY_BUDGET_MIB`; the limit allows about 150Mi for the
    first open document and 50Mi for each further one (an estimate from forum figures). Check the node's
    free memory before switching it on: `kubectl -n fluyo top pod`.
  The first start pulls a large image and copies Collabora's document template; the install waits
  up to ten minutes for it.
- **The web app** at `http://127.0.0.1:31880/`, served by the same API. Its sign-in goes through
  Stalwart on `https://localhost:31443`. The browser shows a certificate warning there once,
  unless you trust the instance's CA (below).
  `--public-url=http://127.0.0.1:31880` in [`deploy/fluyo/fluyo.yaml`](../deploy/fluyo/fluyo.yaml)
  is the origin the browser opens; the web login registers `<public URL>/auth/callback` with
  Stalwart, so change it when the app is reached on another address. The default, without the
  flag, is `http://` plus the `--listen` address. Sessions live in memory: restarting the API signs
  everyone out of the web app.
- **Domain** `<domain>` with automatic DKIM management, **hostname** `<hostname>` as the server's
  default host name, and a **console log tracer** in place of the default log file, so
  `kubectl --context rancher-desktop -n fluyo logs deploy/stalwart` shows the server log.
- **Calendars**: directory queries on (`allowDirectoryQueries` in `x:Sharing`), so Fluyo finds a
  colleague's calendar by address, and `httpRsvpUrl` in `x:CalendarScheduling` set to
  `<public URL>/calendar/rsvp`, so the answer links in invitations open the instance.
- **Groups for everyone:** the Stalwart groups `everyone-<random>` and `calendars`, Secret
  `fluyo-groups` with the first one's name, and their addresses in ConfigMap `fluyo-instance`
  (`FLUYO_EVERYONE_GROUP`, `FLUYO_CALENDARS_GROUP`). See [Groups for everyone](#groups-for-everyone).

Read the admin password when you need it, for example for the web admin:

```sh
kubectl --context rancher-desktop -n fluyo get secret stalwart-admin -o 'jsonpath={.data.password}' | base64 -d
```

Save the instance's CA certificate to check the server with it:

```sh
kubectl --context rancher-desktop -n fluyo get configmap fluyo-ca -o 'jsonpath={.data.ca\.crt}' > fluyo-ca.crt
curl -s --cacert fluyo-ca.crt https://localhost:31443/.well-known/openid-configuration | jq -r .issuer
```

This prints `https://localhost:31443`.

**Trust the CA in the browser** (optional, macOS), so the sign-in page opens without a warning.
It adds the CA to your login keychain and asks for your password:

```sh
security add-trusted-cert -r trustRoot -k ~/Library/Keychains/login.keychain-db fluyo-ca.crt
```

The `fluyo` CLI needs none of this: `fluyo login` reads the CA itself (see
[Login](cli.md#login)). Mail apps such as Apple Mail ask once to trust the certificate, or trust it
through the keychain like the browser.

### Groups for everyone

The calendar settings for everyone on the Admin page (what colleagues see of each other's
calendars, calendars shared with everyone) work through two Stalwart groups the install makes and
keeps; `fluyo serve` holds no admin key to change them ([architecture](architecture.md#calendars-for-everyone)).

- **`everyone-<random>`** holds every `User` account except the administrator `admin` and the
  smoke test's `smoke`. Each person's default calendar is shared with it when the Admin page says
  colleagues see titles, times and places. The random part (16 hex characters) is made on the
  first run and kept in Secret `fluyo-groups`, so nobody outside the organisation can guess the
  group's address.
- **`calendars`** holds the accounts in `--admins` ([`deploy/fluyo/fluyo.yaml`](../deploy/fluyo/fluyo.yaml)),
  no one else. Its account holds the calendars shared with everyone; only its members change them.

Every run adds each `User` account to `everyone-<random>` and makes the members of `calendars`
match `--admins`. It changes membership only by patch (`memberGroupIds/<group>: true` to add,
`null` to take out), so the other groups a person is in, such as mail or drive groups you made in
Stalwart, stay. A second run changes nothing and never makes a second group.

**A person added between runs** joins the group of everyone at the next `fluyo upgrade`, or at
once when you tick the group `everyone-<random>` while you make the account in Stalwart's web admin.
Until then their calendar follows the setting for everyone like anyone else's, but they do not see
the shared calendars or the colleagues who share with the group. A new admin added to `--admins`
edits the shared calendars after the next `fluyo upgrade`.

**The groups take no mail.** Stalwart gives every group an address (`<name>@<domain>`). The
install disables `emailReceive` and `emailSend` on both groups: mail to them is refused when it is
sent (550, the sender gets a bounce), so a Sieve script a member sets on a group has nothing to act
on.

**The risk that remains, accepted on 22 December 2026.** Every member of a group can still send mail
as the group's address from any mail app, because Stalwart gives each member an identity for it.
Such a message carries the domain's DKIM signatures, and the recipient cannot tell which member sent
it. The random address keeps the group of everyone out of view: outsiders do not know it, and a
reply to it bounces. `calendars@<domain>` is guessable, but only the admins are in it. Fluyo itself
always sends from the person's own address and leaves the groups' addresses out of its From
choices; Thunderbird, Apple Mail and DAVx5 show both group accounts to their members and offer
the group's address as a From. The owner's decision is in the
[organisation calendar spike](research/2026-12-org-calendar-spike.md#decision).

Read the group's name (unverified until it is run on an installed instance):

```sh
kubectl --context rancher-desktop -n fluyo get secret fluyo-groups -o 'jsonpath={.data.everyone}' | base64 -d
```

**Rooms** are made in Stalwart's web admin: an account of type Resource, kind `room`, with
automatic booking. Everyone sees them in the calendar and books one by inviting its address.

### Upgrading an install from before localhost

An instance installed by an earlier release calls itself `https://mail.fluyo.test:31443`. After
`fluyo upgrade`:

- Accounts and mail stay. Stalwart restarts once.
- Everyone is signed out: the CLI, the terminal UI, AI tools and the web app. Tokens name the old
  address. Sign in again with `fluyo login --server https://localhost:31443`; a command that
  still uses the old address says so in one line.
- The `127.0.0.1 mail.fluyo.test` line in `/etc/hosts` is no longer needed.
- Apple Mail and other mail apps keep their settings and ask once to trust the new certificate.

## Smoke test

```sh
sh deploy/smoke-test.sh
```

It takes the same flags as the install. Its TLS checks trust only the instance's own CA, so they
also prove the certificate. It creates the account `smoke@<domain>` on the first run
(password in Secret `stalwart-smoke`) and reuses it afterwards, then runs these checks, one line
each:

```
OK    account smoke@fluyo.test logs in over JMAP
OK    SMTP submission on port 31465
OK    IMAP on port 31993 reads the message
OK    JMAP finds the message
OK    OIDC discovery at https://localhost:31443
OK    Fluyo API on port 31880
OK    Collabora on port 31980
all checks passed
```

The Collabora line shows only with documents on: it checks that the WOPI discovery offers `docx`.

A failing check prints `FAIL` with the last lines of its output, and the script exits 1.

## Demo data

```sh
make seed                              # SEED_CONTEXT=rancher-desktop by default
```

`make seed` fills the account `demo@fluyo.test` with mail for every screen, to test a change by
hand. Sign in as `demo` with the password `fluyo-demo-dev-only`; the command prints it at the end.
That password is for a local dev instance only. Each run removes the account and creates it again,
so two runs give the same state. It runs against a local context only (rancher-desktop,
docker-desktop, orbstack, minikube, colima, `kind-*`, `k3d-*`); `FLUYO_SEED_FORCE=1` allows any
other, and demo then gets a random password, printed at the end.

| Where | What |
| --- | --- |
| Inbox | a conversation of seven messages with your three replies in Sent, one with three people, one unread message, a reminder that came back |
| New senders | three senders waiting |
| Updates | seven newsletters: pictures in the message (cid), a 900 px wide table, a tracking pixel, plain text, pictures from the web, a background set on `<body bgcolor>` |
| Receipts | two receipts, each with a PDF |
| To reply, Keep | one conversation each |
| Remind me | one conversation, due next week |
| Trash, Drafts | one message each |
| Files | PDF, docx, xlsx, png and zip; the xlsx is only in one of your replies |

The mail and the files are in `testdata/seed/`. The seed imports the messages over JMAP into New
senders with their own `Message-ID`, `References` and received time, as delivery would. Then it
sorts them as `demo` through the API with the web app's session. Import takes the place of SMTP
delivery: Stalwart lets one sender domain send one recipient 25 messages an hour, fewer than one
run needs. A run takes two to three minutes: it waits for the reminder that comes back.

## Administer with stalwart-cli

`stalwart-cli` talks to the same JMAP API as the scripts, authenticated as `admin`:

```sh
env STALWART_URL=http://127.0.0.1:31080 STALWART_USER=admin STALWART_PASSWORD="$(kubectl --context rancher-desktop -n fluyo get secret stalwart-admin -o 'jsonpath={.data.password}' | base64 -d)" docker run --rm --network host -e STALWART_URL -e STALWART_USER -e STALWART_PASSWORD stalwartlabs/cli@sha256:4380a49b2bcd46094b8e2aa022d9ed94dc36b9dee004d74e9fb94d0668d7360b query Domain --fields id,name
```

It prints a table with the domain `fluyo.test`. Replace `query Domain --fields id,name` with
any other CLI command.

## Upgrade

A Fluyo release fixes the `fluyo` binary and the image digest of every engine; the binary carries
its own `deploy/`. Upgrading is running the `fluyo` of the target release:

1. Back up the data volume (next section). An engine may migrate its data store on upgrade, and
   that migration may not reverse.
2. Download the target release's binary for your platform and check it against `SHA256SUMS`
   (see [Releases](release.md)).
3. Run it:

   ```sh
   ./fluyo upgrade
   ```

   It shows the current and target image of each engine and asks to continue; Collabora shows
   `(not installed)` while documents are off, and stays off unless you pass `--documents`. The install
   applies the manifests, runs the manual steps the engine's release notes demand (each once per
   instance, recorded in ConfigMap `fluyo-steps`, printed as `done: step …`), and ends with the
   smoke test. The `Recreate` strategy stops the old Stalwart pod before the new one starts,
   because RocksDB takes an exclusive lock; mail is unreachable for those seconds. The API image
   carries the release's own version, so the API moves with it.
4. Check the versions:

   ```sh
   ./fluyo version
   kubectl --context rancher-desktop -n fluyo exec deploy/stalwart -- /usr/local/bin/stalwart --version
   ```

## Back up and restore the data volume

From a checkout of this repository (the script reads the image from the running Deployment, so
any checkout serves any release):

```sh
sh deploy/volume.sh backup stalwart-backup.tar
sh deploy/volume.sh restore stalwart-backup.tar
```

The script scales Stalwart to zero, so RocksDB is consistent on disk, copies the whole volume
`stalwart-data` as a tar file through a helper pod `stalwart-volume`, then starts Stalwart again
and waits until it is ready. `backup` refuses to overwrite an existing file. `restore` deletes the
volume's contents first and puts the file's in their place: every message received after the
backup is gone. It takes `--context` like the install. Restore into the Stalwart version that made
the backup, or one that reads its data.

The tar file holds every mailbox in the clear; keep it as safe as the instance.

Tried on Rancher Desktop: a backup on Stalwart v1.2.2, four upgrades back and forth (below), then a
restore. The inbox of `smoke` held the messages of the backup again, and the smoke test passed.

## Go back to the previous release

Run the previous release's `fluyo` the same way:

```sh
./fluyo upgrade
```

It reapplies that release's manifests and digests and runs its smoke test. Steps already
recorded in `fluyo-steps` stay recorded and do not run again on the next upgrade forward.

The limit: going back runs the older engine on data the newer one wrote. That works when the
newer release did not migrate the store, as between Stalwart v1.2.1 and v1.2.2 (tried on
Rancher Desktop: back, forward, back and forward again, smoke test OK after each). When the
release notes name a store migration, going back means restoring the backup taken before the
upgrade:

```sh
./fluyo upgrade
sh deploy/volume.sh restore stalwart-backup.tar
```

Run the first command with the previous release's binary.

## Raise an engine version

For Fluyo developers; the result reaches users in the next release.

1. Read the release notes for every version between the pinned one and the target
   (`gh api repos/stalwartlabs/stalwart/releases`) and list their manual steps, patch releases
   included (see the [Stalwart spike](research/2026-12-stalwart-spike.md#upgrade-v121-to-v122)).
2. Change the `image:` line in [`deploy/stalwart/stalwart.yaml`](../deploy/stalwart/stalwart.yaml)
   (or [`deploy/collabora/collabora.yaml`](../deploy/collabora/collabora.yaml) for Collabora,
   whose notes are on collaboraonline.com) to the new tag and digest of the multi-architecture
   index.
3. Add each manual step to `deploy/install.sh` under step 11 as `once <key> <command>`, so
   `fluyo upgrade` runs it once per instance.
4. Open the pull request. CI's `contract` workflow installs the change on a clean kind cluster
   and runs the contract tests (`contract/`) and the memory budget. Locally, after
   `./fluyo upgrade`:

   ```sh
   go test -tags contract ./contract/...
   ```

## Uninstall

This deletes the instance and all its data, Secrets included:

```sh
kubectl --context rancher-desktop delete namespace fluyo
```

If you trusted its CA in the keychain, remove it in Keychain Access (certificate "Fluyo local
CA").
