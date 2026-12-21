# Drive spike (December 2026)

Run on 9 December 2026 against the local instance on Rancher Desktop (one node, k3s, macOS host on
Apple silicon), issue #99. It checks whether Fluyo's own WebDAV drive meets the mount and speed
promises of PRD D5, D6 and D11 before drive features are built, and decides the sign-in method for
mounts. Office, Windows, Finder and Android are left to the owner's manual run:
[the manual script](2026-12-drive-spike-manual.md).

## Summary

- **Speed (D11) holds on every path measured.** A 10,000-item folder lists in 17–62 ms over the
  API, 180–264 ms over WebDAV, and through `fluyo drive mount` in 0.67–0.74 s cold on macOS and
  0.41–0.44 s cold on Linux, 19–28 ms warm. Name search over 110,000 files answers with a p95
  of 2–3 ms. A file opened from the mount gives its first byte within 17 ms, from 1 MB to 500 MB.
- **The macOS mount needed one fix to pass.** With macOS's default NFS read size a cold listing of
  the 10,000-item folder took 2.1–2.4 s. `fluyo drive mount` now mounts with `rsize` and `dsize` of
  1 MB, which brings it to 0.67–0.74 s.
- **Main finding: a lock on the server does not stop a write through the mount, and the last writer
  wins.** The server refuses the upload with 423, but rclone accepts the write locally, retries,
  and overwrites the locked file the moment the lock is released. The proposal below makes the
  server keep such a write as a conflict copy.
- **Locks, versions and group checks hold.** Locks survive a restart, 20 saves the way Office saves
  give 20 versions on macOS and Linux, a broken upload or a killed server leaves the previous
  content (a killed server also left the upload's lock behind; the drive now drops it when it
  opens), and removal from a group closes the folder within 30 s on every path.
- **Sign-in decision: `fluyo drive mount` signs in with the OIDC token of `fluyo login`; the
  operating system's own mounts, Office and DAVx5 sign in with a Stalwart app password.** Both were
  measured against the same group check.
- **Cost: rclone adds about 12 MB to the binary** (14.2 MB to 26.0 MB on Linux), past CI's 25 MB
  budget. In the spike the mount is a separate build (`-tags drivemount`); the drive feature decides
  between that and a larger budget.

## Setup

| Item | Value |
| --- | --- |
| Instance | `fluyo serve` from branch `spike/drive`, image `ghcr.io/felixfaassen/fluyo:dev`, rolled out with `make image` and `fluyo upgrade --context rancher-desktop --yes` |
| Drive on | ConfigMap `fluyo-drive`: `FLUYO_DRIVE_DIR=/var/lib/fluyo-drive`, `FLUYO_DRIVE_FOLDERS=Team=drv-team`; PVC `fluyo-drive` (local-path) |
| Accounts | `drv-anna` and `drv-ben` in Stalwart group `drv-team`, made for the spike and removed after it |
| Test data | Written onto the PVC by a one-off busybox pod: `Team/big` with 10,000 files, `Team/tree` with 100 folders of 1,000 files (110,004 files in all), `Team/media` with random files of 1 MB, 50 MB, 500 MB and 2 GB |
| Mount on macOS | `fluyo drive mount --user drv-ben --cache-max-size 1G <dir>` (NFS, the password from `FLUYO_DRIVE_PASSWORD`), macOS 27.2 |
| Mount on Linux | The same in `docker run --privileged --device /dev/fuse alpine:3.22` (FUSE through go-fuse), against the Service's ClusterIP |
| Cold | Before each cold run the node's page cache is dropped (`rdctl shell sudo sh -c 'echo 3 > /proc/sys/vm/drop_caches'`); through a mount the run also waits until the mount's directory cache (10 s) and macOS's NFS attribute cache (up to 60 s) have expired. Warm runs repeat right after |
| Measuring | A small Go program (`bench`) times HTTP requests and local `ReadDir`, `Stat` and reads; times are wall clock on the Mac or in the container |

## How the prototype works

- **Files** are plain files under `<drive-dir>/files/`. A write goes to a temporary file and
  replaces the target by rename only when the upload is complete; nothing opens an existing file
  for writing.
- **Versions** are hard links in `<drive-dir>/versions/<path>/<time>`: every content that lands on
  a path, by PUT or by MOVE, is linked there. Because the live file is always replaced and never
  written in place, a link keeps its bytes.
- **Locks** are a `webdav.LockSystem` in the index database (bbolt, `<drive-dir>/index.db`), with
  the owner stored per lock: only the user who took a lock can use, refresh or release its token.
- **Access**: each top-level folder is linked to one Stalwart group. On every request the drive
  sends the request's `Authorization` header to Stalwart's `/jmap/session`; the groups are the
  shared accounts in that session (`drv-team@fluyo.test`, `isPersonal: false`). The answer is
  cached for 30 s.
- **Name index**: every path and its lower-case name in the index database, rebuilt at start and
  kept up to date on every write, rename and delete.
- **API** (prototype only, outside the OpenAPI document): `GET /api/v1/drive/list`, `/search`,
  `/versions` and `/version`.
- **Mount**: `fluyo drive mount` runs rclone in-process: the WebDAV backend, a VFS cache in mode
  `full` capped by `--cache-max-size`, and the platform's mount (NFS server on macOS, FUSE on Linux,
  WinFsp on Windows). The mount is only in a build with `-tags drivemount` (`-tags drivemount,cmount`
  on Windows); without the tag `fluyo drive mount` says how to get it.

## Checks

Verdicts: **Confirmed** (the claim holds as written), **Corrected** (it holds after a change, or
holds differently from how it was written), **Missing** (not measured here).

### Speed (D11)

| Claim | OS and path | Command | Cold p50 / p95 | Warm p50 / p95 | Verdict |
| --- | --- | --- | --- | --- | --- |
| A 10,000-item folder lists within a second | API, from macOS | `bench list /Team/big` (10 cold, 50 warm) | 38.6 / 62.4 ms | 17.1 / 20.3 ms | Confirmed |
| | WebDAV `PROPFIND Depth: 1` (6.0 MB answer), from macOS | `bench propfind /Team/big/` (10 cold, 50 warm) | 228 / 264 ms | 182 / 242 ms | Confirmed |
| | `fluyo drive mount`, macOS (NFS), `ReadDir` plus `Stat` of each entry | `bench ls <mnt>/Team/big` (5 cold, 20 warm) | 684 / 740 ms | 18.8 / 22.4 ms | Corrected: 2.1–2.4 s before the 1 MB read size |
| | `fluyo drive mount`, Linux (FUSE) | the same in the container (4 cold, 20 warm) | 418 / 442 ms | 22.5 / 26.0 ms | Confirmed |
| | Finder listing, macOS's own WebDAV mount | manual script | — | — | Missing: manual run |
| A search answers within 200 ms | Name search over 110,004 files, API; half the queries match one exact name, so the whole index is read | `bench search 100` (3 batches cold, 1 warm) | 1.3–1.9 / 2.2–2.7 ms | 1.8 / 3.2 ms | Confirmed for names |
| | Tag search | — | — | — | Missing: tags are not in the prototype |
| A file opened from the mount starts within a second | `fluyo drive mount`, macOS, empty cache: first byte / whole file | `bench open <file>` | 1 MB 16 / 16 ms; 50 MB 13 / 139 ms; 500 MB 11 / 1,406 ms | 500 MB again: 0 / 58 ms | Confirmed |
| | `fluyo drive mount`, Linux, empty cache: first byte / whole file | the same in the container | 1 MB 3 / 5 ms; 50 MB 2 / 138 ms; 500 MB 1 / 4,164 ms | — | Confirmed |

The search scans the name index in the index database: a query that matches one name reads all
110,004 keys in about 2 ms. Full-text search over content (D10) needs its own index and is not
covered by this measurement.

**Why the macOS listing was slow.** `rclone lsf` lists the folder in 0.44 s including process
start, so the extra time was in the NFS layer. Mount options, five cold listings each unless noted:

| `mount_nfs` options | Cold listing of 10,000 names |
| --- | --- |
| default (`rsize` 32 KB) | 2.1–2.4 s |
| `nordirplus` | 9.0 s (one run) |
| `rsize=1048576,dsize=1048576` | 0.79–0.90 s with the installed rclone 1.71; 0.67–0.74 s with `fluyo drive mount` |
| `rsize=2097152,dsize=2097152` | 2.4 s (one run) |

`fluyo drive mount` passes the 1 MB options on macOS (`internal/drive/mount_darwin.go`).

### Mounts and caching (D5, D6)

| Claim | Setup | Observed | Verdict |
| --- | --- | --- | --- |
| Files stream on demand: opening the first bytes of a 2 GB file downloads only that range | macOS mount, `head -c 1048576 two-gb.bin` | The cache file is 2 GB sparse with 17 MB on disk (the 1 MB read plus rclone's read-ahead) | Confirmed |
| Filling the cache past its cap evicts the oldest files and the mount keeps working | macOS mount with `--cache-max-size 1G`; read 1 MB, 50 MB, 500 MB, then all of 2 GB (2.6 GB cached) | 25 s later (one cache poll is 10 s) the cache holds 0 bytes; the 1 MB file reads again in 29 ms and the 10,000-item folder lists | Confirmed. A closed file larger than the cap is evicted whole |
| The VFS cache is on | First macOS run | rclone logged `didn't find backend called "local"`, ran without a cache and served the NFS mount **read-only** | Corrected: `internal/drive/mount.go` links rclone's local backend; `TestMountHasCacheBackend` guards it |
| A change by one person reaches another's mount | anna PUTs a new file over WebDAV; ben's macOS mount polls `ls` every 0.25 s; `--dir-cache-time 10s` (the default of `fluyo drive mount`), NFS attribute cache 5–60 s | Visible after 7.0, 7.0, 11.8, 11.8, 16.9 s | Confirmed: within 17 s with these settings. rclone's WebDAV backend has no change notification, so a shorter time needs a shorter `--dir-cache-time` |
| Save-by-rename survives the mount | `office-save.sh`: write `~$deckN.tmp`, move `deck.pptx` to `~oldN.tmp`, move the temp file in, delete the old one; 20 times, 7 s apart | macOS: last checksum matches on the server, 20 versions listed, only `deck.pptx` left. Linux: the same | Confirmed |
| | The same 20 saves with no pause | The server gets the last save only: 1 version. rclone writes a file back 5 s after its last change, so saves within 5 s merge | Corrected: one version per save holds when saves are more than 5 s apart, as Office's are |
| Copy and rename on the Linux mount | `cp -r` a folder of 100 files in, `mv` it, `cp -r` it again, `rm -r` the renamed one | All on the mount in 0.09 s; 6 s later the API lists 100 entries in the copy, 404 for the removed folder, and the checksums of all 100 files match | Confirmed |
| The OS's own WebDAV mount: macOS Finder, Windows Explorer, Linux davfs2 | — | `mount_webdav` takes credentials only through its dialog, so it was not automated; the limits are documented below and in the manual script | Missing: manual run |

### Locking, restarts, groups and broken writes

| Claim | Command | Observed | Verdict |
| --- | --- | --- | --- |
| A `LOCK` by A makes B's `PUT` fail with 423, over WebDAV | `checks.sh lock`: anna `LOCK`s `Team/lock.docx` | ben `PUT` 423, ben `DELETE` 423, ben `PUT` with anna's token 412, anna `PUT` with her token 201, ben `UNLOCK` with her token 403 (unit test) | Confirmed |
| … and through the mount | `lock-mount.sh`: anna locks `office-mac/locked.docx`; ben writes it through his macOS mount | The write succeeds locally; the server refuses every upload (`423 Locked`, retried after 10 s, 20 s, …); ben's mount shows his content; anna's stays on the server. After anna's `UNLOCK` the queued upload lands within 20 s and **overwrites the file** | **Corrected: the lock holds on the server, the mount does not respect it, and the last writer wins.** See the proposal below |
| Locks survive a restart | `checks.sh restart`: `kubectl rollout restart deploy/fluyo` while anna holds the lock | First answer 3.7 s after the restart; ben `PUT` 423; anna's `PUT` with her token 201; `UNLOCK` 204; ben then 201 | Confirmed |
| Group removal closes the folder within a minute | `checks.sh group`: remove ben from `drv-team` while his session is cached, poll every second | API and WebDAV return 403 after 28.0 s | Confirmed (bound: the 30 s session cache) |
| … through the mount | `group-mount.sh`: remove ben, read an uncached folder through his macOS mount every second | Refused after 1.2 s (his session was no longer cached); the folder disappears from the mount (`No such file or directory`, since the root listing hides it) instead of an access error. After rejoining it is back within 21 s | Confirmed |
| A killed write leaves the previous version | `checks.sh kill-client`: `kill -9` of `curl` 3 s into a 500 MB upload over a 1 MB file | The file still has the 1 MB content's checksum; one version | Confirmed |
| | `checks.sh kill-server`: force-delete the fluyo pod 3 s into the same upload | After the restart the file and its last version read with the 1 MB content's checksum; the temporary file is removed at start. The upload's temporary lock stayed in the index, so every later write to the file would have answered 423: the drive now drops such locks when it opens, and `TestCrashLeftoverLockDroppedOnReopen` covers a write after a reopen | Content confirmed; write after restart covered by the test, the cluster re-run is open |

## Sign-in on a mount

| Client | Method measured | Result |
| --- | --- | --- |
| WebDAV with an OIDC access token (device flow as `drv-ben`) | `Authorization: Bearer` | `PROPFIND` 207; a wrong token 401 |
| rclone with `bearer_token_command` (what `fluyo drive mount` uses, running `fluyo drive token`) | the same token from a command | lists `Team` |
| WebDAV with a Stalwart app password (`x:AppPassword/set` as `drv-ben`) | Basic | `PROPFIND` 207, `PUT` 201 |
| WebDAV with the account password | Basic | works (all checks above); not to be documented for people |

**Decision.**

- **`fluyo drive mount` signs in with the OIDC token of `fluyo login`.** rclone runs
  `fluyo drive token` at the start and again on a 401, and that command refreshes the token, so a
  mount outlives the one-hour access token. `--user` with an app password stays for machines without
  `fluyo login`.
- **The operating system's own mounts, Office over WebDAV and DAVx5 use a Stalwart app password**,
  one per device. These clients speak Basic (or Digest) and cannot run an OIDC flow. An app password
  can be revoked per device without touching the account password, and Stalwart checks it, so
  Fluyo stores no secret.
- **Both paths run the same group check**, because the drive asks Stalwart's JMAP session with
  whichever credential arrives.
- Open for the owner's run: whether Office on Windows keeps working with Basic over https when
  opening by `ms-powerpoint:ofe|u|` link.

## Proposal: a write through the mount must not overwrite a locked file

The mount accepts a write locally, and rclone keeps retrying the upload until the lock is gone. The
person who held the lock then loses their work without a warning. Three ways out:

| Option | What it takes | Assessment |
| --- | --- | --- |
| 1. rclone respects the lock: take a WebDAV `LOCK` when a file opens for writing, refuse the open when it is locked | rclone's WebDAV backend has no locking; a change in rclone itself, upstream or carried as a patch | Right behaviour, highest cost; rclone's VFS has no hook for a refused open |
| 2. Open locked files read-only: the mount shows a locked file without write permission | The server already reports locks (`lockdiscovery`); the mount would need a VFS wrapper that reads them, and the time until a mount sees a new lock equals the listing time (up to 17 s) | Matches how Office treats a read-only file; leaves a window |
| 3. **Conflict copy on the server**: a write without the lock token to a locked file is saved beside it as `deck (conflict drv-ben 2026-12-09 21.04).pptx` and answers 201 | A change in `internal/drive` only; covers every client that ignores locks, the mount included | **Recommended as the first step**: nothing is overwritten and nothing is lost, and it needs no change to rclone. Option 2 can follow for the experience |

The same holds for a save-by-rename through the mount on a locked file: the `MOVE` of the original
gets 423 and rclone retries it. Option 3 covers `MOVE` onto a locked path the same way.

## Operating systems' own mounts: limits to document

These come from the vendors' documentation and are checked by the manual run:

- **Windows WebClient** refuses files over 50 MB by default (`FileSizeLimitInBytes` in
  `HKLM\SYSTEM\CurrentControlSet\Services\WebClient\Parameters`, maximum `0xFFFFFFFF`, about 4 GB)
  and sends Basic credentials only over https (`BasicAuthLevel` 1). Fluyo documents raising the
  limit and serves the drive over https. The local instance serves the API over http on port 31880,
  so a Windows test against it needs `BasicAuthLevel` 2 on a test machine only.
- **macOS Finder** (`mount_webdav`) needs `LOCK` support to mount read-write, which the drive has,
  and asks for credentials in its own dialog; it keeps them in the keychain.
- **Linux davfs2** asks for credentials or reads them from `/etc/davfs2/secrets`.

## Cost

| Build (`-trimpath -ldflags "-s -w"`, `CGO_ENABLED=0`) | `main` | `spike/drive -tags drivemount` | Increase |
| --- | --- | --- | --- |
| linux/arm64 | 14.2 MB | 26.0 MB | +11.7 MB |
| darwin/arm64 | 14.3 MB | 26.6 MB | +12.3 MB |
| windows/amd64 (`-tags drivemount,cmount`) | 15.5 MB | 27.5 MB | +12.0 MB |

New dependencies: `github.com/rclone/rclone` v1.76.1 (MIT; the WebDAV and local backends, the VFS,
`nfsmount`, `mount2` and `cmount`, with go-fuse, go-nfs and cgofuse), and `go.etcd.io/bbolt` v1.5.1
(MIT) for the index database. Memory: the fluyo container's working set reached 126 MiB under the
spike's load with the drive on, against a limit of 128 MiB; the limit is now 256 MiB.

**Open for the drive feature: the binary budget.** CI holds the release binary to 25 MB
(`BINARY_BUDGET_BYTES`); with rclone linux/amd64 is 28.0 MB. The spike keeps the budget and puts the
mount behind the build tag `drivemount`: without it the binary is 16.5 MB (linux/amd64, with the
WebDAV server and bbolt) and `fluyo drive mount` answers with how to get the mount. The choice
between raising the budget by about 12 MB and shipping the mount as a separate build (or a separate
`fluyo-drive` binary) belongs to the drive feature. The server side of the drive costs about
2 MB and needs no tag.

## Found on the way

- `fluyo drive mount` on macOS needs no root and no kernel extension: rclone's NFS server listens on
  localhost and `mount` attaches it as the user.
- Without rclone's `local` backend linked in, the VFS cache switches itself off with only a log line,
  and NFS mounts become read-only.
- A mount does not show an access error when a folder closes: the folder disappears from the root.
- Another session's rollout of `main` on the shared local instance switched the drive off in the
  middle of the Linux run; the run was repeated after rolling the spike back out.

## Open for the drive feature

- **Lock duration and broken locks.** A member may take a lock with `Timeout: Infinite`, also with
  depth infinity on a whole top-level folder, and only that member can release it: one member who
  leaves the group can freeze the team folder. Cap the lock duration (Windows and Office refresh
  their locks anyway) and give admins a way to break a lock.
- **Temporary locks in memory.** The prototype stores x/net/webdav's per-request locks in the index
  and drops them when the drive opens; the feature keeps them in memory beside the persistent table.
- **Volume `fluyo-drive`.** The spike's `deploy/` creates PVC `fluyo-drive` (10Gi) on every install,
  also on instances that never switch the drive on. The feature decides whether the volume comes
  with every install or only with the drive.
- **The binary budget** (see Cost) and **the conflict copy** for writes through the mount (see the
  proposal).
- Prototype limits in the code: the JSON routes move into the OpenAPI document, versions follow a
  folder rename, and every drive write gets an audit entry.

## Unconfirmed

- The `kill-server` check with a write after the restart, on the cluster. The unit test covers it;
  the shared local cluster was in use by another session.
- Word and PowerPoint against the mount and against the OS's own WebDAV mount, two people on one
  deck, and the `ms-powerpoint:ofe|u|` link: the manual run.
- Windows (WinFsp mount and Explorer) and Android (DAVx5): the manual run. The Windows build
  compiles with `-tags drivemount,cmount`; it has not run.
- The numbers come from one node with the drive on local disk; the EU cluster's network and disk
  will add latency.

## Appendix: the commands

Each check ran from a script; the commands that matter are below. `$B` is
`http://127.0.0.1:31880`, `$A` and `$N` are `--netrc-file` options with anna's and ben's
credentials, and `<mnt>` is the mountpoint.

**Speed.** `bench` is a 150-line Go program: `list` and `propfind` time
`GET /api/v1/drive/list?path=…` and `PROPFIND Depth: 1` with Basic auth; `search` sends 100
queries, alternating a common word (`offerte`, `factuur`, …) and one exact name
(`factuur-042-0815`); `ls` times `os.ReadDir` plus `Info()` on every entry; `open` times `Open`, the
first `Read` of one byte and `io.Copy` of the rest. Cold runs drop the page cache first:

```sh
rdctl shell sudo sh -c 'sync; echo 3 > /proc/sys/vm/drop_caches'
```

**Locking.**

```sh
echo v1 | curl -sS $A -T - $B/dav/drive/Team/lock.docx
curl -sS $A -X LOCK -H 'Timeout: Second-3600' -H 'Content-Type: application/xml' -D - \
  --data '<?xml version="1.0"?><D:lockinfo xmlns:D="DAV:"><D:lockscope><D:exclusive/></D:lockscope><D:locktype><D:write/></D:locktype><D:owner>drv-anna</D:owner></D:lockinfo>' \
  $B/dav/drive/Team/lock.docx            # Lock-Token: <urn:uuid:…>
echo ben | curl -sS $N -T - -w '%{http_code}' $B/dav/drive/Team/lock.docx           # 423
kubectl --context rancher-desktop -n fluyo rollout restart deploy/fluyo
echo ben | curl -sS $N -T - -w '%{http_code}' $B/dav/drive/Team/lock.docx           # 423
curl -sS $A -X UNLOCK -H 'Lock-Token: <urn:uuid:…>' $B/dav/drive/Team/lock.docx     # 204
```

**Save by rename**, 20 times, 7 s apart, then compare the checksum with the server's and count
`GET /api/v1/drive/versions?path=/Team/<folder>/deck.pptx`:

```sh
head -c 204800 /dev/urandom >"<mnt>/Team/<folder>/~\$deck$i.tmp"
mv "<mnt>/Team/<folder>/deck.pptx" "<mnt>/Team/<folder>/~old$i.tmp"
mv "<mnt>/Team/<folder>/~\$deck$i.tmp" "<mnt>/Team/<folder>/deck.pptx"
rm "<mnt>/Team/<folder>/~old$i.tmp"
```

**Group removal**: remove ben from `drv-team` with `x:Account/set`
`{"update":{"<ben>":{"memberGroupIds/<drv-team>":null}}}` as the admin, then request
`GET /api/v1/drive/list?path=/Team` and `PROPFIND /dav/drive/Team/` as ben once a second until 403.

**Killed write**: upload 500 MB with `curl --limit-rate 20M -T` over a 1 MB file, then after 3 s
either `kill -9` the `curl` or
`kubectl -n fluyo delete pod -l app=fluyo --grace-period=0 --force`, and compare
`curl $B/dav/drive/Team/kill.bin | shasum -a 256` with the 1 MB file's checksum. After the
restart, `curl -T` the file again: it must answer 201.

**Linux mount**:

```sh
docker run --rm --privileged --network host --device /dev/fuse -v <dir>:/work alpine:3.22 sh -c \
  'apk add fuse3 && FLUYO_DRIVE_PASSWORD=… /work/fluyo-linux-arm64 drive mount --api http://<fluyo ClusterIP>:8080 --user drv-anna /mnt/drive'
```

**Sign-in**: register a public client at `/auth/register`, `POST /auth/device`, approve with
`POST /api/auth` `{"type":"authDevice","accountName":"drv-ben","accountSecret":…,"code":…,"consent":true}`,
fetch the token at `/auth/token`, then `PROPFIND` with `Authorization: Bearer`. The app password
comes from `x:AppPassword/set` `{"create":{"a":{"description":"drive spike"}}}` as `drv-ben`.
