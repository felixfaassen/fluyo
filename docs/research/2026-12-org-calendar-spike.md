# Spike: organisation-wide calendar settings on Stalwart (December 2026)

Spike from 22 December 2026 for issue #113. Calendar canvas row 6 asks for two settings for everyone:
what colleagues see of each other's calendar by default, and calendars shared with everyone
(office closures, team holidays, bookable rooms, board meetings) with a New shared calendar
button. This spike checks which Stalwart route can carry them while `fluyo serve` acts with each
person's own token and holds no admin credential (`docs/architecture.md`, "Fluyo holds no admin
credential").

The checks ran in the `contract` workflow on a clean kind cluster installed by `fluyo upgrade`
(image `stalwartlabs/stalwart:v1.2.2@sha256:7e81ee99…e4ffa2`), in two runs of a probe test that
logged every answer: runs [50926822999](https://github.com/felixfaassen/fluyo/actions/runs/50926822999)
and [50928531312](https://github.com/felixfaassen/fluyo/actions/runs/50928531312) (probe file
`internal/calendar/org_probe_contract_test.go` at commit `631c045`). Checks 1 to 6 gave the
same answers in both runs; check 7 tested a different API key in each run, and the first run's
groups were left behind (see [Clean-up](#clean-up)). Where a run alone cannot say why, the row
cites Stalwart's source at tag `v1.2.2` (commit `9944df8`). Check 8, on the mail of a group
account, ran later with the probe `TestOrgMailProbe`: run
[50935797032](https://github.com/felixfaassen/fluyo/actions/runs/50935797032) with its first
version (commit `84c61b1`), which had no send-as from the member's own account, an invalid Sieve
script, and looked for the bounce under the subject "Undeliverable", so it logged "nothing" where
the bounce came as "Failed to deliver message"; and run
[50937863843](https://github.com/felixfaassen/fluyo/actions/runs/50937863843) with the corrected
version (commit `bed62fc`), whose answers check 8 quotes. Check 9 ran in run
[50942687072](https://github.com/felixfaassen/fluyo/actions/runs/50942687072) (probe
`TestOrgGroupAddressProbe` at commit `12096cb`). The routes that work stay as `TestOrgCalendarContract` in
`internal/calendar/org_contract_test.go`, so an engine bump that changes one fails CI.

## Result

- **Q1, a built-in principal for all users: no.** `shareWith` takes account ids only: users,
  groups and resources. Stalwart has no "everyone", domain or tenant principal there, and a user
  joins a group only through the admin.
- **Q2, an org default applied with each person's own token: yes, through a group.** A person
  shares their default calendar with a group using their own token; a member reads titles and
  places; a colleague added to the group later reads it at once, with nothing for the owner to do.
  "Only free and busy" needs no share at all: busy time is open to every user on the instance.
- **Q3, a group or resource account for shared calendars and rooms: yes.** A member of a group
  creates a calendar in the group's account and shares it read-only with a second group; readers
  cannot write. A resource account of kind `room` with automatic booking accepts a free time and
  declines a clash by itself, and every user finds it with `Principal/query`.
- **Q4, a narrow admin key: none exists.** A key that may change one user's group membership must
  hold every permission that user holds, password changes included. Such a key can reset any
  password and sign in as anyone. The routes above make it unnecessary; the cost is under
  [The admin-key route](#the-admin-key-route), and the owner's call under [Decision](#decision).
- **The group's mail (check 8).** Every member of a group can send as the group's address and set
  a Sieve script on it. Disabling `emailReceive` and `emailSend` on the group refuses mail to it;
  sending as the group stays possible. The build gives the group a random address and turns its
  mail off.
- **Groups always have an address (check 9).** Stalwart refuses a group without `domainId`. A
  person who joins a group before their first `Identity/get` gets the group's identity first,
  and Fluyo's own send then goes out from the group's address. The build makes Fluyo send from
  the person's own address.

## Setup used for the checks

- The test creates, through the admin in Secret `stalwart-admin`, two groups (`<tag>-everyone`
  and `<tag>-shared`), one resource `<tag>-room` and users `a` (shares a calendar), `b` (a
  colleague), `adm` (a Fluyo admin) and `c` (joins later). It signs the users in with the OIDC
  device flow and removes everything at the end. `a`, `b` and `adm` are members of `everyone`;
  `adm` is also a member of `shared`.
- The probe runs set membership with the whole map,
  `["x:Account/set",{"update":{"<user>":{"memberGroupIds":{"<group>":true}}}},"0"]`, which
  replaces every group the user had. The kept test patches one group at a time,
  `{"memberGroupIds/<group>":true}`, and checks that the user's other groups stay; the install
  uses the patch form (see [Recommendation](#recommendation-for-the-build)).
- Every user call runs on a fresh JMAP session, so accounts shared or joined since sign-in show.
- `J <user> '<call>'` stands for one JMAP request as that user with their own access token.

## Checks

| # | Question | How | Observed | Verdict |
| --- | --- | --- | --- | --- |
| 1 | A built-in principal for all users, usable in `shareWith` | `J b '[["Principal/query",{"accountId":"<b>"},"q"],["Principal/get",{"#ids":…,"properties":["name","type","email"]},"g"]]'`; the same with `"filter":{"type":"group"}`; source: `crates/jmap/src/api/acl.rs` (`acl_set`, `acl_patch`), `crates/jmap/src/principal/mod.rs` (`PrincipalRef::account_id`), `crates/registry/src/schema/enums.rs` (`AccountType`) | The directory lists the individuals `admin`, `smoke`, the test users and the two groups the test made; nothing else. `shareWith` keys go through `PrincipalRef::account_id`, which accepts account ids and returns nothing for a mailing list. `AccountType` is `User`, `Group` or `Resource`. A user's groups come only from the user's own `memberGroupIds` (`crates/common/src/auth/access_token.rs`), which only the admin sets: `J b '[["x:Account/set",{"update":{"<b>":{"memberGroupIds/<shared>":true}}},"0"]]'` answers `forbidden`. No setting puts new users in a group (`defaultGroupRoleIds` sets roles) | **No** |
| 2 | A person shares their default calendar with a group using their own token | `J a '[["Principal/query",{"accountId":"<a>","filter":{"email":"<tag>-everyone@fluyo.test"}},"0"]]'`; `J a '[["Calendar/set",{"accountId":"<a>","update":{"<default>":{"shareWith/<everyone>":{"mayReadFreeBusy":true,"mayReadItems":true}}}},"0"]]'`; then `b` reads events of the day with `Calendar.Events` | The query returns the group's id. The set answers `updated`; `Calendar/get` shows the group in `shareWith` with `mayReadFreeBusy` and `mayReadItems` true, the rest false. `b` reads `title="Org probe …" location="Room Amstel" privacy=public` from `a`'s account, and `Principal/getAvailability` with `showDetails` returns the event with title and location | **Confirmed** |
| 3 | "Only free and busy" as a share | The same set with `"mayReadItems":false`, then with `null` (share removed); after each, `b` reads events and `Principal/getAvailability` of `a` | With free/busy only and without a share `b` reads no events, and availability returns the same busy period `09:00–10:00Z` with `"event":null` in both cases. A free/busy share and no share look the same to colleagues, because Stalwart opens busy time to every user (calendar spike, "Free/busy is open to everyone") | **Confirmed**: "only free and busy" is the state without a share |
| 4 | A colleague who joins the group later reads the share | `a` shares again; user `c` reads `a`'s day before joining, the admin adds `c` to `everyone`, `c` reads again on a new session | Before: no events. Right after the membership update: the event with title and location, on the first try | **Confirmed** |
| 5 | A group owns a calendar that everyone reads | `J adm '[["Calendar/set",{"accountId":"<shared>","create":{"oc":{"name":"Office closures …","shareWith":{"<everyone>":{"mayReadFreeBusy":true,"mayReadItems":true}}}}},"0"]]'`; `adm` adds an all-day event with `CalendarEvent/set` in `<shared>`; `b` reads the day; `b` tries the same `CalendarEvent/set` | `adm` gets `created` with every right in `myRights`; the event is created. `b` reads `title="Office closed …"` from account `<shared>`, where `Calendar/get` shows `b` only `mayReadFreeBusy` and `mayReadItems`. `b`'s create answers `notCreated` `forbidden`, "You are not allowed to add calendar events to calendar c." | **Confirmed** |
| 6 | A room books itself | The admin creates `{"@type":"Resource","name":"<tag>-room","kind":"room","capacity":8,"location":"First floor","booking":{"@type":"Automatic","allowConflicts":false,"allowRecurring":true,"allowExternal":false}}`; `J a '[["Principal/query",{"accountId":"<a>","filter":{"type":"location"}},"q"],["Principal/get",…]]'`; `a` invites the room address with `Calendar.Create` (14:00 to 15:00); `b` invites it for the same hour, then for 16:00 | The query returns the room with `type: "location"` and `mayGetAvailability: true`. The room answers `accepted` for `a`, `declined` for `b`'s clash and `accepted` for 16:00. `b` reads the room's busy time with `Principal/getAvailability` (two periods, `event: null`); the room's calendar itself is `accountNotFound` for a user who is no delegate. Source: `crates/groupware/src/calendar/booking.rs` (`book_resource`, `BookingRequest::evaluate`) | **Confirmed** |
| 7 | A narrowly scoped admin key | The admin creates its own `x:ApiKey` with `permissions` `Replace` `{authenticate, sysAccountGet, sysAccountQuery, sysAccountUpdate}`, then one with `Disable` `{sysAccountPasswordUpdate, sysAccountPasswordGet, sysAccountDestroy}`; with each it adds `c` to `shared` and sets `c`'s password; source: `crates/common/src/auth/permissions.rs` (`can_set_permissions`) | First key: both updates `forbidden`, "You are not authorized to grant permissions: jmapQuotaGet, jmapPrincipalGetAvailability, … and 262 more". Second key: both `forbidden`, "You are not authorized to grant permissions: sysAccountPasswordUpdate, sysAccountPasswordGet"; `c` cannot sign in with the new password (401). The second key reads `x:Sharing` and creates a group. Stalwart requires the caller to hold every permission of the account it updates, and a regular user holds `sysAccountPasswordUpdate` and `sysAccountPasswordGet` for their own password | **No narrow key**: see [The admin-key route](#the-admin-key-route) |
| 8 | What a member can do with the mail of a group account, and whether the admin can stop it | `b` (member of the group) reads `Identity/get` in the group account and in their own; writes a message in the group's Drafts and submits it with the group's identity, then the same from their own account; uploads `redirect "<b>";` into the group account and creates it with `SieveScript/set` and `onSuccessActivateScript`; `a` sends to the group. Then the admin sets the group's `permissions` to `{"@type":"Merge","disabledPermissions":{"emailReceive":true,"emailSend":true}}` and both are tried again. Source: `crates/email/src/message/delivery.rs` (`emailReceive` checked on the recipient's token), `crates/email/src/sieve/ingest.rs` (Sieve-generated mail dropped without `emailSend`) | Both accounts hold an identity for the group's address; `b`'s own account gets it from Stalwart itself (`identity_get_or_create` in `crates/jmap/src/identity/get.rs` makes one for every address of the account, group addresses included; check 9 shows it on an account that made no identity). Both submissions answer `created`, and `a` receives two messages from `<group>@fluyo.test`. The script is created with `isActive: true`; `a`'s mail to the group lands in `b`'s own Inbox and the group's Inbox keeps no copy. With the two permissions disabled, `a`'s mail is refused at `RCPT TO` with `550 (5.5.0) This account is not authorized to receive email.`, `a` gets "Failed to deliver message" from `MAILER-DAEMON`, and nothing reaches the group or `b`. Sending as the group still works: `a` receives "Send-as after …" from the group's address, because submission checks the sender's own `emailSend`. The script stays in place and readable to members | **Every member can send as the group; the admin can stop mail to it** |
| 9 | A group without an address, and the identity Fluyo sends from | The admin creates a group without `domainId`, with `"domainId":null` and with `"domainId":""`. User `zoe`, whose name sorts after the group's, joins the group before any mail call; then `Identity/get`, `ParticipantIdentity/get` and `Calendar.Me` as `zoe`, and `mail.Send` from Fluyo's own `internal/mail` to `a`; then `zoe` submits a message with the group's identity; `a` reads `from` and the `DKIM-Signature` headers of both | The three creates answer `validationFailed` (`Required`, `domainId`), `invalidPatch` "Invalid path for Id, expected a string value" and `invalidPatch` "Failed to parse Id from string": a group always has `<name>@<domain>`. `zoe`'s first `Identity/get` lists `<group>@fluyo.test` as id `b` and `zoe@fluyo.test` as id `c`. `ParticipantIdentity/get` lists `mailto:zoe@…` with `isDefault: true` and `mailto:<group>@…` with `isDefault: false`; `Calendar.Me` returns both addresses. Fluyo's `mail.Send` succeeds and `a` receives it with `from` `<group>@fluyo.test`. Both messages carry two `DKIM-Signature` headers, `a=ed25519-sha256` and `a=rsa-sha256`, both `d=fluyo.test`, signing `Date:Message-ID:Subject:From:To`. Source: `crates/jmap/src/identity/get.rs` (`identity_get_or_create` makes one identity per address in one pass, over a `BTreeSet`, so in alphabetical order; an address added later gets a later id) and `crates/common/src/cache/principals.rs` (the addresses include those of every group in `id_member_of`) | **No address-less group; Fluyo sends as the group for such a person** |

## Found on the way

- **A group's members own its account.** `is_member` gives a member every right on the group's
  account (`crates/common/src/auth/access_token.rs`). Each member of `everyone` sees that account
  in their session (`personal=false`, `readOnly=false`) with full rights on its default calendar
  and its mailboxes (Inbox, Drafts, Sent Items, …, all `mayReadItems`, `mayRemoveItems`,
  `maySubmit` true). Mail sent to the group is therefore readable and deletable by every
  member, and any member can write in the group's own calendar. The shared calendars therefore
  live in a second group whose members are the editors.
- **Every member can send as the group and redirect its mail** (check 8). Stalwart gives each
  member an identity for the group's address in their own account, and a message sent with it
  carries the group's address and the domain's two DKIM signatures (check 9); the recipient
  cannot tell which member sent it. A member can also set an active Sieve script on the group, for example one that
  redirects every message to the group to an outside mailbox. Disabling `emailReceive` on the
  group refuses mail to it at `RCPT TO` (550), which leaves a script nothing to act on; disabling
  `emailSend` drops what a script would send. Neither stops sending as the group. Fluyo can hide
  the group accounts in its own lists; IMAP, CalDAV and JMAP clients such as Thunderbird and
  DAVx5 still show them to every member.
- **Fluyo's own mail can go out from a group's address** (check 9). Fluyo sends, drafts and signs
  with `ids[0]`, the first identity `Identity/get` returns (`internal/mail/send.go`,
  `internal/mail/draft.go`, `internal/mail/signature.go`). Stalwart makes a person's identities
  in one pass, one per address of the account and of each group the person belongs to, in
  alphabetical order (`crates/jmap/src/identity/get.rs`, `crates/common/src/cache/principals.rs`).
  A person added to a group whose name sorts before theirs, before their first mail call, gets the
  group's identity first: `zoe`'s Fluyo send arrived from the group's address. People who used
  mail before joining keep their own identity first. The same group addresses appear in
  `ParticipantIdentity/get`, where the person's own address carries `isDefault: true`, and so
  `Calendar.Me` lists them among the person's own addresses.
- **Domain ids and account ids look alike.** `shareWith` keyed by the domain's id `b` was accepted
  and resolved to account `b`, which is `admin@fluyo.test`: the call shared the calendar with the
  admin. A share always needs an id from `Principal/query`.
- **A group with members cannot be destroyed** (`objectIsLinked`, listing the members); members
  go first.
- **A room's delegates** (`delegateIds`, at most `maxShares`) get read and write rights on the
  room's default calendar (`RESOURCE_DELEGATE_RIGHTS` in
  `crates/jmap/src/registry/mapping/principal.rs`); everyone else sees its busy time only.
- **`maxShares` stays 10** (`x:Sharing`); a group counts as one entry, so the org default uses one
  slot of each person's calendar.

## Decision

The owner decided on 22 December 2026, on PR #117: `fluyo serve` holds no Stalwart admin key. The
install (`deploy/install.sh`, run by `fluyo upgrade`) creates the groups and keeps their
memberships in step; rooms are created by the admin in Stalwart. The Admin page therefore creates
no rooms and adds no one to a group.

The owner also accepted, on 22 December 2026, the send-as risk that remains. Stalwart gives every
group an address (check 9), so the `everyone` and `calendars` groups keep one, and any member can
send mail as it, signed with the domain's DKIM keys, without the recipient seeing which member
sent it. The reasons: the address has a random suffix, so outsiders do not know it; mail to it
bounces, so a reply or a Sieve script reaches no one; and the deploy docs name the risk.

What follows from both is in [Recommendation for the build](#recommendation-for-the-build).

## The admin-key route

What a key in `fluyo serve` would need to create rooms and groups and keep memberships in step:

- **Permissions:** `authenticate`, `sysAccountGet`, `sysAccountQuery`, `sysAccountUpdate`,
  `sysAccountCreate` (rooms and groups), plus every permission held by each account it updates:
  for a regular user that is the default user role, 267 permissions, including
  `sysAccountPasswordGet` and `sysAccountPasswordUpdate` (check 7).
- **Owner:** a Stalwart account with the Admin role or a custom role holding all of the above,
  created by `deploy/install.sh`; the key comes from `x:ApiKey/set` on that account and lives on
  the `fluyo-data` volume like the scheduler and booking keys.
- **What it can do beyond the settings:** set any user's password and sign in as them, put any
  user in any group (and so give them every group mailbox), create accounts, and read settings
  such as `x:Sharing`.
- **Cost against the rule:** `docs/architecture.md` keeps Stalwart's admin out of `fluyo serve`,
  because it "controls every account and setting", and limits each stored key to one account. This
  key controls every account. A stolen copy of the `fluyo-data` volume would then give every
  mailbox on the instance, where today it gives read and move access to the accounts that set a
  reminder or a booking page.

The routes in checks 2 to 6 need the admin only at install and when people join, so this spike
recommended against the key, and the owner decided against it (see [Decision](#decision)).

## Recommendation for the build

1. **Two groups, made by the install; rooms, made in Stalwart.** `deploy/install.sh` creates,
   once and idempotently, the group `everyone-<random>` (every person; the suffix is made once and
   kept in a Secret, so outsiders cannot guess the address) and the group `calendars` (the Fluyo
   admins from `--admins`, who edit the shared calendars). On each run it adds every `User`
   account except the Stalwart administrator `admin` and the `smoke` account to the `everyone`
   group, and makes the members of `calendars` match `--admins`. It changes membership only by
   patch (`memberGroupIds/<group>: true` to add, `null` to remove), so the other groups a person is
   in, mail and drive groups included, stay. A person added between runs joins at the next
   `fluyo upgrade`, or at once when the admin ticks the group while creating the account in
   Stalwart. Rooms are resource accounts of kind `room` with automatic booking, created by the
   admin in Stalwart.
2. **The groups take no mail.** Stalwart gives every group an address (check 9). The install sets
   `permissions`
   `{"@type":"Merge","disabledPermissions":{"emailReceive":true,"emailSend":true}}` on both groups,
   so mail to them is refused (check 8) and a Sieve script on them has nothing to act on. Every
   member can still send mail as the group's address; the deploy docs name that risk with the
   random address that keeps the group out of view, and the owner accepted it (see
   [Decision](#decision)).
3. **Fluyo sends from the person's own address.** Sending, drafts and the signature use the
   identity whose address is the account's own: the session account's name, which is the primary
   address, and never a group's address or `ids[0]`. A contract step creates a user whose name
   sorts after the group's, adds them to the group by patch before any mail call, sends with
   Fluyo's `mail.Send` and checks the message's From is the user's own address. This part is
   fixed on its own in #119 (PR #120); the build refers to that fix and its contract step.
4. **What colleagues see, with each person's own token.** The Admin page stores the choice and a
   version in `settings.json`. When a person signs in on the web, and on their next list read like
   the follow check, Fluyo compares the version it last applied for them. When it differs, Fluyo
   looks up the group with `Principal/query` by its address, checks the answer is one principal of
   `type: "group"`, and patches only `shareWith/<that id>` on the person's default calendar:
   titles, times and places is `{"mayReadFreeBusy":true,"mayReadItems":true}`, only free and busy
   is `null`. No id is kept in config, because a wrong id lands on whichever account owns it. Their
   other shares stay (pinned in `TestOrgCalendarContract`). A calendar with `maxShares` (10)
   sharees already answers `notUpdated`, "Maximum number of shares per item exceeded"; Fluyo
   records that person as not applied. A person who never opens Fluyo keeps their calendar as it
   is; the Admin page says how many people have the current setting and how many are at the share
   limit.
5. **Calendars shared with everyone.** New shared calendar on the Admin page is
   `Calendar/set create` in the `calendars` group's account with the admin's own token and
   `shareWith` `{"<everyone>":{"mayReadFreeBusy":true,"mayReadItems":true}}`. Everyone reads it in
   their calendar list; only members of `calendars` can change it.
6. **Bookable rooms.** The calendar lists rooms with `Principal/query` `type: "location"` and
   books one by inviting its address in `CalendarEvent/set`; Stalwart accepts or declines, and
   availability shows the room's busy time.
7. **The group accounts and addresses in each session.** Fluyo leaves the `everyone` and
   `calendars` accounts out of its own calendar and mail lists, and leaves their addresses out of
   what it reads from `Identity/get` (the From choices) and `ParticipantIdentity/get` (so
   `Calendar.Me` holds the person's own addresses only). That hiding happens in Fluyo only: other
   clients still show both accounts and offer the group's address as a From.

## Clean-up

Every run removed its users, room and API key, and every run after the first removed its groups;
the clean-up lines in the run logs answer `destroyed`. In the first run the groups answered
`objectIsLinked`, because the test destroyed them before their members; they went with the kind
cluster. The kept test creates groups first, so they are destroyed last.
