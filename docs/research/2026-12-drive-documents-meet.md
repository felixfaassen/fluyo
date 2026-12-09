# Research: Drive, Documents and Meet (December 2026)

Desk research of 9 December 2026, read-only. It re-checks the engine choices in
[architecture](../architecture.md) (Fluyo's own drive, Collabora, LiveKit) against current sources.
Release dates and licences come from the GitHub API (`gh api repos/<repo>`) on 9 December 2026.

## Summary

- **Drive: build it in `fluyo serve`, as the architecture says.** The existing drives each bring a
  model of spaces or personal drives that Fluyo would have to hide. OpenCloud has no official
  Kubernetes chart and no on-demand files on macOS; Nextcloud has the best clients and is the
  heaviest to run. Fluyo's own WebDAV drive is the only option with D1 (one tree, group folders) as
  its native model. The drive spike decides it.
- **Documents: Collabora, with ONLYOFFICE as the measured fallback.** Collabora is MPL-2.0, has a
  Helm chart in its own repository and speaks WOPI. ONLYOFFICE dropped its 20-connection limit in
  9.4 and now runs as one process, which makes it a real alternative if Collabora fails the
  Rebrave deck test.
- **Meet: LiveKit server plus Fluyo's own meeting page.** La Suite Meet is a good product with an
  external API and an audit log, and it adds PostgreSQL, Redis, S3 and Celery to the cluster.
- **Cluster: one node of 8 vCPU, 16 GB RAM and about 1.5 TB of disk** carries mail and the three
  modules for 25 people, with a public IP for LiveKit.

## 1. Options compared

### Drive

| | Fluyo drive (built) | OpenCloud | Nextcloud | Stalwart file storage |
| --- | --- | --- | --- | --- |
| Licence | AGPL-3.0 (Fluyo) | Server Apache-2.0, desktop GPL-2.0, iOS GPL-3.0, Android GPL-2.0 [1] | Server AGPL-3.0, clients GPL [2] | AGPL-3.0 (part of Stalwart) |
| On Kubernetes | Part of `fluyo serve`, one PVC | Official charts archived since November 2025 (`opencloud-eu/helm`, archived) [1]; docs list Docker, Compose and bare metal only [3]; community charts on Codeberg and GitHub [4] | Community chart `nextcloud/helm`, active (9.4.6 on 25 Nov 2026) [2]; needs PostgreSQL, Redis, cron | Inside the Stalwart pod |
| Resources at 25 users (estimate) | Shares `fluyo serve`: 0.5 vCPU, 1 GB | About 5 pods, 400 MB (earlier research) | PHP-FPM, web, DB, Redis: 2 vCPU, 4 GB | Negligible on top of Stalwart |
| Auth via Stalwart OIDC | Same session as the web app | External IdP supported (`OC_OIDC_ISSUER`, `PROXY_USER_OIDC_CLAIM`) [5] | `user_oidc` app | Native |
| API for Fluyo | Its own, by design | Graph API, WebDAV, MCP server (Apache-2.0, v0.2.0, "Lab") [1] | WebDAV, OCS | JMAP FileNode (IETF draft) and WebDAV at `/dav/file/<account>` [6] |
| Audit | Fluyo's audit log | Own audit service | Admin audit app | Stalwart logs |
| Desktop sync | rclone mount in `fluyo drive mount`; OS WebDAV | Desktop 5.0.0 (2 Dec 2026): on-demand files on Windows only; no macOS File Provider in the notes [7] | macOS File Provider with on-demand files, Windows VFS [8] | None |
| Mobile | PWA; Android via DAVx5 | iOS and Android apps [1] | iOS and Android apps, active (iOS 35.3.0, Android 35.1.0) [2] | None |
| Desktop Word/PowerPoint | WebDAV with locking; `ms-powerpoint:ofe\|u\|<url>` link from the web view [9] | Through the sync client | Through the sync client, File Provider | WebDAV |
| Maintenance risk | Fluyo owns it | Active (v9.3.0 on 8 Dec 2026, four maintained lines), 6.5k stars; Kubernetes left to the community | Very active, 37.8k stars | Per-account folders only; no group tree |

### Documents

| | Collabora Online | ONLYOFFICE Docs | Euro-Office |
| --- | --- | --- | --- |
| Licence | Mostly MPL-2.0 [10] | AGPL-3.0 with added attribution terms [11] | AGPL-3.0, ONLYOFFICE fork [12] |
| Limits | CODE: rolling release, no SLA, "not recommended" for production by Collabora; paid edition per user per year, no user limit [10] | Community Edition lost the 20-connection limit in 9.4 (May 2026) and became one process without RabbitMQ or a database [13] | Releases every few weeks (v9.3.8 on 13 Nov 2026) [12] |
| On Kubernetes | Official chart in `CollaboraOnline/online` (`kubernetes/helm`), releases every two weeks (1.3.9 on 21 Nov 2026); image `collabora/code`; HPA on by default, min 2 replicas [14] | `ONLYOFFICE/Kubernetes-Docs`, active repo [11] | Docker images |
| Resources at 25 users | Forum figures: about 150 MB for the first open document, 50 MB per further one [15]. Estimate 2 vCPU, 3 GB | Similar order; estimate 2 vCPU, 4 GB | As ONLYOFFICE |
| Auth | WOPI access token issued by the host; no OIDC needed | WOPI since 6.4, off by default; from 10.0 an IP allow-list for WOPI hosts [16] | Inherited |
| Audit hooks | Every save is a WOPI `PutFile` to Fluyo | Same over WOPI | Same |
| .pptx fidelity | Weaker; 25.04 and 26.04 point releases list many PPTX fixes [17] | Strongest OOXML fidelity (earlier research) | As ONLYOFFICE |
| Maintenance risk | Steady; product renamed "Collabora Office for Web", 26.04.6.3 shipping December 2026 [18] | v10.0.0 on 12 Oct 2026; vendor in a licence dispute with Nextcloud and IONOS over Euro-Office [19] | Young; dispute unresolved in the sources found (April 2026) [19] |

Desktop Word and PowerPoint cannot use Fluyo's WOPI host: Microsoft opens WOPI only to members of
its Cloud Storage Partner Program, and that program excludes Microsoft 365 customers [20]. Desktop
Office reaches Fluyo files through WebDAV, from a mount or through an `ms-word:ofe|u|https://…`
link that opens the file in the installed app [9].

### Meet

| | LiveKit + Fluyo page | La Suite Meet (on LiveKit) | Jitsi Meet |
| --- | --- | --- | --- |
| Licence | Apache-2.0 (server, `client-sdk-js`, egress) [21] | MIT [22] | Apache-2.0; chart MIT [23] |
| On Kubernetes | Official chart `livekit/livekit-server`; host networking, one pod per node; Redis only for multi-node [24] | Helm chart in repo; needs PostgreSQL, Redis, S3, SMTP and an OIDC provider; minimum 2 nodes × 2 cores × 4 GB [25] | Community chart, active (v3.15.0, 4 Dec 2026) [23] |
| Resources at 25 users | Benchmark: 150 publishers and 150 subscribers at 720p use 85% of a 16-core machine [26]. Three meetings of eight people need well under 2 vCPU | LiveKit plus about 1 vCPU, 2 GB for Django, Celery, frontend, DB, Redis | Several JVM components |
| Auth | Fluyo mints room tokens with the API key; users sign in to Fluyo | Own OIDC client (confidential, `prompt=none`) [27] | JWT or anonymous |
| API | Room service API, server SDKs | External API to create rooms [27] | IFrame API |
| Audit | Signed webhooks: `room_started`, `participant_joined`, `egress_ended` and more [28] | ECS JSON audit log on stdout (room.create, sign-in, recording) [29] | Logs only |
| Clients | Browser; mobile SDKs | Browser | Browser and apps |
| Maintenance risk | 22.6k stars; server v1.13.11 (25 Oct 2026), SDK weekly | Run by DINUM, releases every two weeks (v1.39.0, 8 Dec 2026) [22] | Mature, 30k stars |

## 2. Recommendations and what Fluyo adds

**Drive: Fluyo's own drive.** The reason is the model: D1, D2 and D14 describe one organisation
tree with group folders, and only a built drive has that as its native shape. OpenCloud's spaces
and personal drives, and Nextcloud's per-user home folders, would need hiding. The cost is clients:
OpenCloud and Nextcloud have native mobile and macOS apps, Fluyo starts with the rclone mount and a
PWA. Fluyo adds the folder–group table, versions, tags, search, the change feed, external links,
the web file view, `fluyo drive …` commands, MCP tools (`list_files`, `search_files`, `tag_file`,
`share_file`, `list_versions`) and an audit entry per write.

**Documents: Collabora, pinned by digest.** It is the only candidate with a plain open licence, an
official Kubernetes chart and no vendor dispute around it. The weak spot is .pptx, which the spike
measures on real Rebrave decks. If it fails, ONLYOFFICE replaces it behind the same WOPI seam.
Fluyo adds the WOPI host (file info, get, put, lock), "Open in browser" and "Open in Word" in the
file view, the audit entry per save, and an MCP tool that returns an edit link.

**Meet: LiveKit and one Fluyo page.** One Go service, with Fluyo minting tokens and receiving
webhooks, keeps sign-in, rooms and audit inside Fluyo. La Suite Meet stays the fallback when
recording or transcription become requirements. Fluyo adds the meeting page (Svelte on
`client-sdk-js`), `fluyo meet start`, an MCP tool `start_meeting`, a link on every calendar event,
a lobby for guests, and audit entries from the webhooks.

## 3. How the three fit together

- **One sign-in.** People sign in to `fluyo serve` through Stalwart's OIDC provider. Collabora gets
  a short-lived WOPI token per user and file from Fluyo; LiveKit gets a room token from Fluyo.
  Neither engine sees Stalwart. Fluyo checks the session and the person's groups on every WOPI
  call, so an open document stops saving as soon as access ends. A LiveKit room token is checked
  only at join, so room tokens live for minutes, and at sign-out or removal from a group Fluyo calls
  LiveKit's `RemoveParticipant` to take the person out of any call they are in.
- **Mail and drive.** The Files view (M5) gets "Save to drive", which copies the JMAP blob into a
  chosen folder and audits it. Compose gets "Attach from drive", which uploads the file as a JMAP
  blob up to 20 MB and inserts an expiring external link above that. Base64 makes an attachment
  about a third larger, and Microsoft 365 accepts 36 MB per message by default, so 20 MB keeps
  drive attachments deliverable. Files uploaded from disk keep the 50 MB upload limit.
- **Meeting link in every invite.** Creating an event with C4 creates a room and writes its URL to
  the iCalendar `LOCATION` and the `CONFERENCE` property from RFC 7986 [30], so Outlook, Google and
  Apple show a clickable link.
- **Editing in the browser.** The file view opens Collabora in a frame on its own host name; every
  save is a WOPI `PutFile` that writes a new version. "Open in PowerPoint" sends an `ms-powerpoint:`
  link to the WebDAV URL.
- **One lock table.** The WOPI lock and the WebDAV lock are the same record, so a deck open in the
  browser opens read-only in desktop PowerPoint, and the other way round. The table is a
  `webdav.LockSystem` stored in the drive's index database, used by WOPI `Lock` and `Unlock` too, so
  locks survive a restart of `fluyo serve`. The in-memory store of `x/net/webdav` (`NewMemLS`) loses
  them on every upgrade.
- **Sharing rules.** Folder access comes from groups (D1–D3). External people get an expiring link
  under one admin policy (D13). Meeting guests enter through the lobby; members join directly.

## 4. Spike plans

### Drive (Rancher Desktop, then the EU test cluster)

Deploy: a prototype WebDAV drive in `fluyo serve` on a PVC, groups read from Stalwart, rclone mount
on a Mac and a Windows laptop for Office, and on Linux for file copy and rename only (desktop Office
does not run there).

Results: [drive spike](2026-12-drive-spike.md) (automated) and its
[manual script](2026-12-drive-spike-manual.md) (Office, Windows, Finder, Android).

| Claim | Observable check | Result |
| --- | --- | --- |
| D11: a 10,000-item folder lists within a second | API, WebDAV `PROPFIND Depth: 1` and `fluyo drive mount` (`ls`; Finder in the manual run), cold and warm | Confirmed: API 39 / 62 ms, WebDAV 228 / 264 ms, mount 684 / 740 ms on macOS (after a 1 MB NFS read size) and 418 / 442 ms on Linux, p50 / p95 cold |
| D11: a search answers within 200 ms | Name and tag search over 100,000 files through the API, p95 of 100 queries | Confirmed for names (p95 2–3 ms); tags are not in the prototype |
| D11: a file opened from the mount starts within a second | 1 MB, 50 MB and 500 MB, cold cache, time to first byte and to open | Confirmed: first byte within 17 ms for all three |
| D6: files stream on demand into a capped cache | First bytes of a 2 GB file; fill the cache past its cap | Confirmed: 17 MB of the 2 GB cached; eviction to the cap within one 10 s poll |
| D5: the OS's own WebDAV mount | Finder, Explorer, davfs2: list, open, save, rename; record Windows' 50 MB and https-for-Basic limits | Manual run |
| A change by one person reaches another's mount | A writes over WebDAV; time until B's mount lists it | Confirmed: 7–17 s with a 10 s directory cache |
| Sign-in on a mount | OIDC token from `fluyo login`, or app passwords | Decided: the token for `fluyo drive mount`, app passwords for the OS mounts, Office and DAVx5 |
| WebDAV locking holds | A `LOCK` by A makes B's `PUT` fail with 423, over WebDAV and through the mount; two people on one deck in Office | Corrected: 423 over WebDAV; through the mount the write waits and overwrites the file once the lock is released. Proposal: a conflict copy on the server. Office: manual run |
| Locks survive a restart | Restart `fluyo serve` while A holds a lock; B is still refused | Confirmed |
| Save-by-rename survives the mount | 20 Office-style saves on macOS and Linux (Windows in the manual run) | Confirmed: checksum matches, 20 versions, when saves are more than 5 s apart |
| Copy and rename on the Linux mount | Copy, rename and delete a folder of 100 files; the API shows the same tree | Confirmed |
| The `ms-powerpoint:ofe\|u\|` link opens and saves back through WebDAV [9] | Deck edited from the link saves | Manual run |
| Group removal closes the folder within a minute | Remove the user from the group; next request through each path refused within 60 s | Confirmed: within 30 s |
| A killed write leaves the previous version | `kill -9` of the client or the server mid-upload | Confirmed |
| Android reaches the drive through DAVx5 | File opened from the Android file picker | Manual run |

### Documents

Deploy: Collabora chart with one replica and HPA off, pinned image; a minimal WOPI host in
`fluyo serve`. Run ONLYOFFICE 10 beside it for the comparison only.

| Claim | Observable check |
| --- | --- |
| Rebrave decks survive a round trip | 10 real decks opened and saved in each editor, exported to PDF by PowerPoint before and after; count, per editor, the decks with at least one slide a person would correct before sending |
| Two people co-edit one deck in the browser | Two browsers see each other's edits within a second |
| Browser and desktop locks exclude each other | Open in Collabora → PowerPoint via WebDAV opens read-only; and the reverse |
| Every save is audited and versioned | `PutFile` count equals new versions equals audit entries |
| One replica serves 25 users | `kubectl top` with 10 open documents stays under 2 vCPU and 3 GB |

### Meet

Deploy: `livekit-server` chart on one node with host networking and its built-in TURN on TLS. The
ingress already holds port 443 on the node's public IP for the web app, Collabora and Stalwart, so
TURN gets its own host name and the ingress passes that name through to LiveKit by SNI (TLS
passthrough). A second public IP for LiveKit is the fallback if passthrough fails. The reachability
checks run on the EU cluster.

| Claim | Observable check |
| --- | --- |
| Fluyo's token and page form a call | Two browsers see and hear each other; screen sharing works in Chrome, Safari and Firefox |
| A client joins from an invitation without installing anything | Phone on 4G opens the link from an Outlook invite and joins after the lobby |
| TURN over TLS works when UDP is blocked | Laptop with UDP dropped by its firewall joins, through the SNI passthrough on 443 |
| Removal ends a call | A user removed from the group mid-call is out of the room within 60 s |
| Webhooks reach the audit log, signed | `room_started` and `participant_joined` appear as audit entries; a forged request is refused |
| Invite links render in Outlook and Apple Calendar | Event made with `fluyo calendar` shows a clickable link in both |
| Resource fit | `lk load-test`, three rooms of eight at 720p: below 2 vCPU in `kubectl top` |

## 5. Decisions

Taken by the owner on 9 December 2026.

1. **Drive: built in `fluyo serve`, confirmed by its spike.** When locking or save-by-rename fails
   on macOS or Windows, the mount gets fixed first. OpenCloud is the fallback only when Windows
   keeps failing.
2. **Documents: Collabora CODE, pinned by digest, with no paid subscription.** Renovate opens a PR
   for every new `collabora/code` digest, so security fixes reach the pin; the documents spike sets
   it up.
3. **The .pptx pass mark: at most two decks in ten need fixing after a round trip.** A deck needs
   fixing when at least one slide has a difference a person would correct before sending. Above that,
   ONLYOFFICE replaces Collabora through the same WOPI seam.
4. **Meet: Fluyo's own meeting page on LiveKit.** La Suite Meet is reconsidered when recording or
   transcription becomes a requirement.
5. **Guests wait in a lobby until a member lets them in; recording stays out** until someone asks
   for it.
6. **Cluster: one node with daily off-site backups for the pilot**, and a second node at the Rebrave
   rollout.

## 6. Resource estimate at 25 users

| Component | CPU request | RAM | Storage | Basis |
| --- | --- | --- | --- | --- |
| Stalwart | 0.5 | 1 GB | 250 GB (10 GB mail each) | Measured idle 1m CPU, 229 MiB (Stalwart spike) |
| `fluyo serve` with drive and index | 0.5 | 1 GB | 800 GB (25 GB each plus 30% versions) | Estimate |
| Collabora | 2 | 3 GB | none | Forum figures [15], estimate |
| LiveKit | 2 | 1 GB | none | Benchmark [26] |
| Ingress, cert-manager, backup, metrics | 0.5 | 1 GB | 20 GB | Estimate |
| **Total** | **5.5 vCPU** | **7 GB** | **about 1.1 TB** | |

With headroom for bursts (Collabora on load, LiveKit during calls, indexing), the EU deployment
needs **one node of 8 vCPU, 16 GB RAM and 1.5 TB disk, with one public IPv4 shared by the ingress
and LiveKit (UDP media, TURN by SNI passthrough on 443)**, plus the same capacity off-site for backups. La Suite Meet would add about 1 vCPU and 2 GB.

## Unconfirmed

- Whether Collabora honours WOPI `Lock` in the way the shared lock table needs.
- Office's behaviour against a WebDAV URL with OIDC-backed sign-in (it may need app passwords).
- iOS access to the drive beyond the PWA.
- Collabora and drive resource use under real load: estimates only.
- The Euro-Office dispute after April 2026.

## Sources

1. <https://github.com/opencloud-eu/opencloud>, <https://github.com/opencloud-eu/helm>, <https://github.com/opencloud-eu/ios>, <https://github.com/opencloud-eu/android>, <https://github.com/opencloud-eu/opencloud-mcp>
2. <https://github.com/nextcloud/server>, <https://github.com/nextcloud/helm>, <https://github.com/nextcloud/ios>, <https://github.com/nextcloud/android>
3. <https://docs.opencloud.eu/docs/admin/getting-started/>
4. <https://codeberg.org/ccbash-oss/opencloud-helm>, <https://github.com/RadeJR/helm>
5. <https://docs.opencloud.eu/docs/admin/configuration/authentication-and-user-management/external-idp>
6. <https://stalw.art/docs/collaboration/file-storage/>, <https://datatracker.ietf.org/doc/html/draft-ietf-jmap-filenode>
7. <https://github.com/opencloud-eu/desktop/releases/tag/v5.0.0>
8. <https://docs.nextcloud.com/server/stable/user_manual/en/desktop/macosvfs.html>
9. <https://learn.microsoft.com/en-us/office/client-developer/office-uri-schemes>
10. <https://www.collaboraonline.com/faqs/>
11. <https://github.com/ONLYOFFICE/DocumentServer>, <https://github.com/ONLYOFFICE/Kubernetes-Docs>
12. <https://github.com/Euro-Office/DocumentServer>
13. <https://onlyoffice.com/blog/2026/05/onlyoffice-docs-9-4>, <https://linuxiac.com/onlyoffice-docs-9-4-removes-community-connection-limit/>
14. <https://github.com/CollaboraOnline/online/tree/master/kubernetes/helm/collabora-online>
15. <https://help.nextcloud.com/t/system-requirements-for-collabora-online/30694>
16. <https://api.onlyoffice.com/docs/docs-api/using-wopi/overview/>
17. <https://www.collaboraonline.com/collabora-online-25-04-release-notes/>, <https://www.collaboraonline.com/collabora-office-26-04-release-notes/>
18. <https://itsfoss.com/news/collabora-office-web-26-04-6-release/>
19. <https://onlyoffice.com/blog/2026/03/onlyoffice-flags-license-violations-in-euro-office-project-by-nextcloud-and-ionos>, <https://heise.de/-11241334>
20. <https://learn.microsoft.com/en-us/microsoft-365/cloud-storage-partner-program/online/>
21. <https://github.com/livekit/livekit>, <https://github.com/livekit/client-sdk-js>, <https://github.com/livekit/egress>
22. <https://github.com/suitenumerique/meet>
23. <https://github.com/jitsi/jitsi-meet>, <https://github.com/jitsi-contrib/jitsi-helm>
24. <https://docs.livekit.io/home/self-hosting/kubernetes/>, <https://github.com/livekit/livekit-helm>
25. <https://github.com/suitenumerique/meet/blob/main/docs/self-hosting/kubernetes/prerequisites.md>
26. <https://docs.livekit.io/transport/self-hosting/benchmark/>
27. <https://github.com/suitenumerique/meet/blob/main/docs/self-hosting/configuration/sso.md>
28. <https://docs.livekit.io/home/server/webhooks/>
29. <https://github.com/suitenumerique/meet/blob/main/docs/self-hosting/configuration/audit-logging.md>
30. <https://www.rfc-editor.org/rfc/rfc7986>
