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
- These NodePorts free on the cluster:

  | Port on 127.0.0.1 | Service |
  | --- | --- |
  | 31080 | HTTP: admin API, JMAP (`http://127.0.0.1:31080`) |
  | 31443 | HTTPS: public URL, OIDC (`https://mail.fluyo.test:31443`) |
  | 31025 | SMTP (inbound mail) |
  | 31465 | SMTP submission over TLS |
  | 31993 | IMAP over TLS |
  | 31880 | Fluyo API and web app (`http://127.0.0.1:31880/`) |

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
`k8s.io`) image store directly; on a kind context the script runs `kind load docker-image`. Each
install restarts the API with a dev image, so a rebuilt image takes effect.

The script applies the manifests with `kubectl apply -k deploy/`, waits for the rollout and
configures Stalwart through its JMAP admin API. It prints one line per resource or setting with
`created`, `changed` or `unchanged`, and ends with
`ready: https://mail.fluyo.test:31443, API http://127.0.0.1:31880 …`.
Running it again changes nothing and exits 0.

Flags, each with an environment variable as an alternative:

| Flag | Environment | Default |
| --- | --- | --- |
| `--context` | `FLUYO_CONTEXT` | `rancher-desktop` |
| `--domain` | `FLUYO_DOMAIN` | `fluyo.test` |
| `--hostname` | `FLUYO_HOSTNAME` | `mail.<domain>` |

What the install sets up:

- **Secrets, generated once and never overwritten:** `stalwart-admin` (keys `username` and
  `password`, the regular administrator) and `stalwart-recovery` (key `STALWART_RECOVERY_ADMIN`).
- **ConfigMap `stalwart-instance`:** `STALWART_PUBLIC_URL=https://<hostname>:31443`, so the URLs
  Stalwart advertises (JMAP session, OIDC issuer) carry the host name and port it is reached on.
- **Administrator:** a fresh Stalwart has no account. On the first run the script sets
  `STALWART_RECOVERY_ADMIN` from the recovery Secret, creates the account `admin` with the Admin
  role, and removes the variable again. The running Deployment has no recovery administrator.
- **ConfigMap `fluyo-instance`:** `FLUYO_CONNECT=<hostname>:31443:stalwart:443`. The JMAP
  session names Stalwart by its public URL, which does not resolve inside the cluster, so the API
  sends that host and port to the Stalwart Service (`fluyo --connect-to`).
- **The Fluyo API:** Deployment `fluyo` (one replica, `Recreate`, as one process writes the
  audit log), volume `fluyo-data` for the audit log, the agent grants and each person's settings,
  NodePort 31880, probes on `/healthz`. It serves MCP for AI tools at
  `http://127.0.0.1:31880/mcp`; `--mcp=off` in [`deploy/fluyo/fluyo.yaml`](../deploy/fluyo/fluyo.yaml)
  switches that off for everyone. See [Audit and agents](cli.md#audit-and-agents) and
  [MCP](cli.md#mcp).
- **The web app** at `http://127.0.0.1:31880/`, served by the same API. Its sign-in goes through
  Stalwart, so the browser must reach the public URL: add `127.0.0.1 mail.fluyo.test` to
  `/etc/hosts` (or the host name you chose) and accept Stalwart's self-signed certificate once.
  `--public-url=http://127.0.0.1:31880` in [`deploy/fluyo/fluyo.yaml`](../deploy/fluyo/fluyo.yaml)
  is the origin the browser opens; the web login registers `<public URL>/auth/callback` with
  Stalwart, so change it when the app is reached on another address. The default, without the
  flag, is `http://` plus the `--listen` address. Sessions live in memory: restarting the API signs
  everyone out of the web app.
- **Domain** `<domain>` with automatic DKIM management, **hostname** `<hostname>` as the server's
  default host name, and a **console log tracer** in place of the default log file, so
  `kubectl --context rancher-desktop -n fluyo logs deploy/stalwart` shows the server log.

Read the admin password when you need it, for example for the web admin:

```sh
kubectl --context rancher-desktop -n fluyo get secret stalwart-admin -o 'jsonpath={.data.password}' | base64 -d
```

The host name does not resolve through DNS. `curl` reaches it with
`--connect-to mail.fluyo.test:31443:127.0.0.1:31443`, which keeps the host name intact:

```sh
curl -sk --connect-to mail.fluyo.test:31443:127.0.0.1:31443 https://mail.fluyo.test:31443/.well-known/openid-configuration | jq -r .issuer
```

This prints `https://mail.fluyo.test:31443`.

## Smoke test

```sh
sh deploy/smoke-test.sh
```

It takes the same flags as the install. It creates the account `smoke@<domain>` on the first run
(password in Secret `stalwart-smoke`) and reuses it afterwards, then runs these checks, one line
each:

```
OK    account smoke@fluyo.test logs in over JMAP
OK    SMTP submission on port 31465
OK    IMAP on port 31993 reads the message
OK    JMAP finds the message
OK    OIDC discovery at https://mail.fluyo.test:31443
OK    Fluyo API on port 31880
all checks passed
```

A failing check prints `FAIL` with the last lines of its output, and the script exits 1.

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

   It shows the current and target image of each engine and asks to continue. The install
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
   to the new tag and digest of the multi-architecture index.
3. Add each manual step to `deploy/install.sh` under step 10 as `once <key> <command>`, so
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
