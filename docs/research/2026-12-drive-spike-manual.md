# Drive spike: manual run for the owner

The checks from [the drive spike](2026-12-drive-spike.md) that need Word, PowerPoint, Windows,
Finder or a phone. About an hour. Write each result in the table at the end and add it to the
report afterwards.

## Before you start

1. **The instance runs the spike with the drive on.** On the Mac:

   ```sh
   kubectl --context rancher-desktop -n fluyo get configmap fluyo-drive
   curl -sS -o /dev/null -w '%{http_code}\n' http://127.0.0.1:31880/dav/drive/
   ```

   The first shows the ConfigMap, the second prints `401`. If the ConfigMap is missing, create it
   and roll out the spike branch:

   ```sh
   kubectl --context rancher-desktop -n fluyo create configmap fluyo-drive \
     --from-literal=FLUYO_DRIVE_DIR=/var/lib/fluyo-drive --from-literal=FLUYO_DRIVE_FOLDERS=Team=drv-team
   make image
   go run ./cmd/fluyo upgrade --context rancher-desktop --yes
   ```

2. **Two accounts in group `drv-team`**, for example your own and a second one. In the admin
   console, add both to `drv-team` (or create the group), or link the folder to a group you already
   have by changing `FLUYO_DRIVE_FOLDERS` and restarting: `kubectl -n fluyo rollout restart deploy/fluyo`.
3. **An app password per device** for each account: Stalwart's account page, *App passwords*, one
   per machine (for example "MacBook Finder", "Windows laptop", "Android"). Sign in with the account
   name (`felix`, not `felix@fluyo.test`) and the app password.
4. **A deck to test with**: a real Rebrave deck of 10–50 MB, copied into `Team/` through any of the
   mounts below.

The drive's address is `http://127.0.0.1:31880/dav/drive/` on the Mac. From Windows or a phone, use
the Mac's address on the local network (`http://<mac-ip>:31880/dav/drive/`; Rancher Desktop forwards
the port on all interfaces only if *Port forwarding* allows it).

## 1. Mac: `fluyo drive mount` with Word and PowerPoint

The mount is a separate build: rclone is linked in only with the build tag `drivemount`. The
commands below use `go run -tags drivemount`; for a binary, run
`go build -tags drivemount -o fluyo-drive ./cmd/fluyo`. A plain `fluyo` answers
`fluyo drive mount` with how to get it.

```sh
mkdir -p ~/FluyoDrive
fluyo login --server https://localhost:31443          # once, as the first account
go run -tags drivemount ./cmd/fluyo drive mount --api http://127.0.0.1:31880 ~/FluyoDrive
```

Leave it running; Ctrl-C unmounts. Then:

| # | Step | What to write down |
| --- | --- | --- |
| 1.1 | In Finder, open `~/FluyoDrive/Team`. Time the first listing of `big` (10,000 items) with a stopwatch | Seconds until the list is complete |
| 1.2 | Double-click the deck in PowerPoint | Seconds until it shows; does it open editable |
| 1.3 | Change a slide and save (Cmd-S), 20 times with at least 10 s between saves | Any error; afterwards run `curl -sS -u <account> 'http://127.0.0.1:31880/api/v1/drive/versions?path=/Team/<deck>.pptx'` and count the versions |
| 1.4 | Same with a Word document: open, edit, save 5 times | Any error, versions |

## 2. Mac: two people on one deck (locking)

The spike found that a WebDAV lock does not stop a write through `fluyo drive mount`: the write is
kept locally and lands after the lock is released (the last writer wins). This run shows what Office
does with it.

1. Mount as the second account in another folder with an app password:

   ```sh
   mkdir -p ~/FluyoDrive2
   FLUYO_DRIVE_PASSWORD='<app password of account 2>' \
     go run -tags drivemount ./cmd/fluyo drive mount --api http://127.0.0.1:31880 --user <account2> ~/FluyoDrive2
   ```

2. Mount the drive a third way with **Finder's own WebDAV client**: Finder, *Go*, *Connect to
   Server…*, `http://127.0.0.1:31880/dav/drive/`, *Connect*, sign in as account 2 with its app
   password.

| # | Step | What to write down |
| --- | --- | --- |
| 2.1 | Account 1 opens the deck in PowerPoint from `~/FluyoDrive` and keeps it open | — |
| 2.2 | Account 2 opens the same deck from `~/FluyoDrive2` | Does PowerPoint say it is in use or open it read-only, or open it editable |
| 2.3 | Account 2 opens the same deck from the Finder WebDAV volume | Same question. Finder's client sends `LOCK`, so this is the path where the server's lock is visible |
| 2.4 | Both change a different slide and save | Which change is on the server afterwards (open the deck from a third place); is anything lost |
| 2.5 | Close everything; reopen the deck | The content you expect |

## 3. Mac: Finder's own WebDAV mount

With the Finder volume from step 2:

| # | Step | What to write down |
| --- | --- | --- |
| 3.1 | Open `Team/big` | Seconds until the list is complete |
| 3.2 | Copy a 100 MB file in, rename it, delete it | Any error |
| 3.3 | Open and save the deck in PowerPoint 5 times | Any error, versions |

## 4. Windows: `fluyo drive mount` and Explorer

`fluyo drive mount` on Windows needs WinFsp (<https://winfsp.dev>, install it first) and a build
with the WinFsp mount:

```sh
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -tags drivemount,cmount -o fluyo.exe ./cmd/fluyo
```

Copy `fluyo.exe` to the laptop and run in PowerShell:

```powershell
$env:FLUYO_DRIVE_PASSWORD = '<app password>'
.\fluyo.exe drive mount --api http://<mac-ip>:31880 --user <account> X:
```

**Explorer (map network drive)** sends Basic credentials only over https and refuses files over
50 MB. The local instance is http, so for this test machine only, in an administrator PowerShell:

```powershell
Set-ItemProperty HKLM:\SYSTEM\CurrentControlSet\Services\WebClient\Parameters BasicAuthLevel 2
Set-ItemProperty HKLM:\SYSTEM\CurrentControlSet\Services\WebClient\Parameters FileSizeLimitInBytes 0xFFFFFFFF
Restart-Service WebClient
```

Then *This PC*, *Map network drive*, `http://<mac-ip>:31880/dav/drive/`, *Connect using different
credentials*. Set `BasicAuthLevel` back to 1 afterwards.

| # | Step | What to write down |
| --- | --- | --- |
| 4.1 | `X:` (WinFsp): open `Team\big` in Explorer | Seconds until the list is complete |
| 4.2 | `X:`: open the deck in PowerPoint, save 20 times, 10 s apart | Errors, versions (API as in 1.3) |
| 4.3 | `X:` and the Mac's `~/FluyoDrive` as the other account: both open the deck | What each PowerPoint shows |
| 4.4 | Mapped drive: open the deck, save 5 times | Errors, versions |
| 4.5 | Mapped drive: copy in a file over 50 MB, with and without the registry change | The error without it, success with it |
| 4.6 | Mapped drive while the Mac holds the deck open (step 2.1) | Does PowerPoint open it read-only |

## 5. The `ms-powerpoint:ofe|u|` link

On the Mac and on Windows, paste into a browser's address bar (the deck's path, URL-encoded):

```
ms-powerpoint:ofe|u|http://127.0.0.1:31880/dav/drive/Team/<deck>.pptx
```

| # | Step | What to write down |
| --- | --- | --- |
| 5.1 | The link opens PowerPoint | Does it ask for credentials; which ones work (the app password) |
| 5.2 | Edit, save | Is the save on the server (versions as in 1.3) |
| 5.3 | Open the link while the other account has the deck open from the Finder volume | Read-only or editable |

## 6. Android through DAVx5

1. Install DAVx5 and add an account *with URL and user name*: `http://<mac-ip>:31880/dav/drive/`,
   the account name and an app password.
2. Enable *WebDAV mounts* (DAVx5 settings) for that address.

| # | Step | What to write down |
| --- | --- | --- |
| 6.1 | Android's Files app, DAVx5 entry, open `Team` | Does it list |
| 6.2 | Open the deck or a PDF from the file picker of another app | Opens, seconds |
| 6.3 | Save a photo into `Team` | Does it appear in the API listing |

## Results

| # | Result | Notes |
| --- | --- | --- |
| 1.1 | | |
| 1.2 | | |
| 1.3 | | |
| 1.4 | | |
| 2.2 | | |
| 2.3 | | |
| 2.4 | | |
| 2.5 | | |
| 3.1 | | |
| 3.2 | | |
| 3.3 | | |
| 4.1 | | |
| 4.2 | | |
| 4.3 | | |
| 4.4 | | |
| 4.5 | | |
| 4.6 | | |
| 5.1 | | |
| 5.2 | | |
| 5.3 | | |
| 6.1 | | |
| 6.2 | | |
| 6.3 | | |
