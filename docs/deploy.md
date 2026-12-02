# Deploy a local Fluyo instance

One Fluyo instance runs in namespace `fluyo` on a local Kubernetes cluster. Today the instance is
Stalwart (mail, calendars, contacts, OIDC); later services get their own directory next to
[`deploy/stalwart/`](../deploy/stalwart/) and a line in
[`deploy/kustomization.yaml`](../deploy/kustomization.yaml).

Run every command from the repository root in zsh.

## Prerequisites

- Rancher Desktop with Kubernetes enabled (context `rancher-desktop`). Rancher Desktop forwards
  NodePorts to `127.0.0.1` on the host.
- `kubectl`, `curl`, `jq` and `openssl` on the `PATH`; `docker` only for `stalwart-cli`.
- These NodePorts free on the cluster:

  | Port on 127.0.0.1 | Service |
  | --- | --- |
  | 31080 | HTTP: admin API, JMAP (`http://127.0.0.1:31080`) |
  | 31443 | HTTPS: public URL, OIDC (`https://mail.fluyo.test:31443`) |
  | 31025 | SMTP (inbound mail) |
  | 31465 | SMTP submission over TLS |
  | 31993 | IMAP over TLS |

## Install

```sh
sh deploy/install.sh
```

The script applies the manifests with `kubectl apply -k deploy/`, waits for the rollout and
configures Stalwart through its JMAP admin API. It prints one line per resource or setting with
`created`, `changed` or `unchanged`, and ends with `ready: https://mail.fluyo.test:31443 …`.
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

Every Stalwart release can carry manual steps, patch releases included (see the
[Stalwart spike](research/2026-12-stalwart-spike.md#upgrade-v121-to-v122)).

1. Read the release notes for every version between the running one and the target
   (`gh api repos/stalwartlabs/stalwart/releases`) and list their manual steps.
2. Change the `image:` line in [`deploy/stalwart/stalwart.yaml`](../deploy/stalwart/stalwart.yaml)
   to the new tag and digest of the multi-architecture index.
3. Apply it and wait for the rollout:

   ```sh
   sh deploy/install.sh
   ```

   The `Recreate` strategy stops the old pod before the new one starts, because RocksDB takes an
   exclusive lock; mail is unreachable for those seconds.
4. Check the version:

   ```sh
   kubectl --context rancher-desktop -n fluyo exec deploy/stalwart -- /usr/local/bin/stalwart --version
   ```

5. Run each manual step with `stalwart-cli` as above. For v1.2.2 that step was
   `create Task/SpamFilterMaintenance --field maintenanceType=updateRules`.
6. Run the smoke test.

## Uninstall

This deletes the instance and all its data, Secrets included:

```sh
kubectl --context rancher-desktop delete namespace fluyo
```
