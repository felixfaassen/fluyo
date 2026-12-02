# Releases

A Fluyo release is one version, `vX.Y.Z`, and one set of software: the `fluyo` binary embeds the
`deploy/` manifests and scripts of its commit, so it fixes the image digest of every engine.
Installing release X always gives the same software (see
[Releases and upstream independence](architecture.md#releases-and-upstream-independence)).

## Cut a release

The first tag, `v0.1.0`, is cut by hand, because `sofa release` needs a semver tag to start from.
After that, from a clean `main`:

```sh
sofa release --bump fix
```

`--bump` takes `major`, `minor` or `fix`. `sofa release` derives the notes from the Conventional
Commits since the last tag, writes them to `CHANGELOG.md`, and creates the GitHub release and its
tag on `main`.

The tag starts [`.github/workflows/release.yml`](../.github/workflows/release.yml). It builds
`fluyo` with `make build` for four platforms, with the version stamped in, and attaches them to
the release with their checksums:

| Asset | Platform |
| --- | --- |
| `fluyo-linux-amd64` | Linux, x86-64 |
| `fluyo-linux-arm64` | Linux, ARM64 |
| `fluyo-darwin-amd64` | macOS, Intel |
| `fluyo-darwin-arm64` | macOS, Apple silicon |
| `SHA256SUMS` | checksums of the four |

It also pushes the API image `ghcr.io/felixfaassen/fluyo:<tag>` for linux/amd64 and
linux/arm64, built from the two Linux binaries by the [`Dockerfile`](../Dockerfile) (the binary
alone, on `scratch`). The release's `deploy/fluyo/fluyo.yaml` runs that tag, so `fluyo upgrade`
moves the API and the engines together.

A tag pushed without a release gets an empty release from the workflow.

## Install a release

```sh
gh release download v0.1.0 --repo felixfaassen/fluyo --pattern 'fluyo-darwin-arm64' --pattern SHA256SUMS
shasum -a 256 --ignore-missing -c SHA256SUMS
chmod +x fluyo-darwin-arm64
./fluyo-darwin-arm64 version
```

The checksum line ends in `OK`. `version` prints the release and the image of each engine. Then
upgrade or install the instance with `./fluyo-darwin-arm64 upgrade` (see [Deploy](deploy.md#upgrade)).

## What CI guards

| Workflow | When | What fails it |
| --- | --- | --- |
| `ci` | every pull request and push to `main` | `make check`; the linux/amd64 binary above `BINARY_BUDGET_BYTES` (25 MB) |
| `contract` | pull requests touching `deploy/`, `contract/`, `internal/oidc/`, `internal/jmap/`, `internal/mail/`, `internal/server/`, `internal/audit/`, the `Dockerfile` or the `Makefile`; by hand | `fluyo upgrade` on a clean kind cluster with a locally built API image; the Stalwart and API contract tests; Stalwart's memory working set above `STALWART_MEMORY_BUDGET_MIB` (400 MiB) |
| `release` | a pushed `v*` tag | a build, upload or image push failure |

Each budget is one value in its workflow's `env:`. A failure names the budget and the measured
value.
