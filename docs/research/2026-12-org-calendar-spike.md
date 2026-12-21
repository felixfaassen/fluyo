# Spike: organisation-wide calendar settings on Stalwart (December 2026)

Spike from 22 December 2026 for issue #113. Canvas row 24 asks for two settings for everyone:
what colleagues see of each other's calendar by default, and calendars shared with everyone
(office closures, team holidays, bookable rooms, board meetings) with a New shared calendar
button. This spike checks which Stalwart route can carry them while `fluyo serve` acts with each
person's own token and holds no admin credential (`docs/architecture.md`, "Fluyo holds no admin
credential").

The checks ran in the `contract` workflow on a clean kind cluster installed by `fluyo upgrade`
(image `stalwartlabs/stalwart:v1.2.2@sha256:7e81ee99…e4ffa2`), in two runs of a probe test that
logged every answer: runs [50926822999](https://github.com/felixfaassen/fluyo/actions/runs/50926822999)
and [50928531312](https://github.com/felixfaassen/fluyo/actions/runs/50928531312) (probe file
`internal/calendar/org_probe_contract_test.go` at commit `631c045`). Both runs gave the same
answers. Where a run alone cannot say why, the row cites Stalwart's source at tag `v1.2.2`
(commit `9944df8`). The routes that work stay as `TestOrgCalendarContract` in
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
  [The admin-key route](#the-admin-key-route).

## Setup used for the checks

- The test creates, through the admin in Secret `stalwart-admin`, two groups (`<tag>-everyone`
  and `<tag>-shared`), one resource `<tag>-room` and users `a` (shares a calendar), `b` (a
  colleague), `adm` (a Fluyo admin) and `c` (joins later). It signs the users in with the OIDC
  device flow and removes everything at the end. `a`, `b` and `adm` are members of `everyone`;
  `adm` is also a member of `shared`.
- The admin sets membership with
  `["x:Account/set",{"update":{"<user>":{"memberGroupIds":{"<group>":true}}}},"0"]`.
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

## Found on the way

- **A group's members own its account.** `is_member` gives a member every right on the group's
  account (`crates/common/src/auth/access_token.rs`). Each member of `everyone` sees that account
  in their session (`personal=false`, `readOnly=false`) with full rights on its default calendar
  and its mailboxes (Inbox, Drafts, Sent Items, …, all `mayReadItems`, `mayRemoveItems`,
  `maySubmit` true). Mail sent to `everyone@<domain>` is therefore readable and deletable by every
  member, and any member can write in the group's own calendar. The shared calendars therefore
  live in a second group whose members are the editors.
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
recommends against the key. Whether the Admin page itself should create rooms and add people to
groups, which only this key allows, is the owner's decision.

## Recommendation for the build

1. **Two groups and the rooms, made by the install.** `deploy/install.sh` creates, once and
   idempotently, the group `everyone` (every person) and the group `calendars` (the Fluyo admins
   from `--admins`, who edit the shared calendars). On each run it adds every `User` account to
   `everyone` and makes the members of `calendars` match `--admins`. A person added between runs
   joins `everyone` at the next `fluyo upgrade`, or at once when the admin ticks the group while
   creating the account in Stalwart. Rooms are resource accounts of kind `room` with automatic
   booking, created by the admin in Stalwart (or from a room list the install reads, if the owner
   wants that).
2. **What colleagues see, with each person's own token.** The Admin page stores the choice and a
   version in `settings.json`. When a person signs in on the web, and on their next list read like
   the follow check, Fluyo compares the version it last applied for them and, when it differs,
   patches only `shareWith/<everyone>` on their default calendar: titles, times and places is
   `{"mayReadFreeBusy":true,"mayReadItems":true}`, only free and busy is `null`. Their other
   shares stay. A person who never opens Fluyo keeps their calendar as it is; the Admin page says
   how many people have the current setting.
3. **Calendars shared with everyone.** New shared calendar on the Admin page is
   `Calendar/set create` in the `calendars` group's account with the admin's own token and
   `shareWith` `{"<everyone>":{"mayReadFreeBusy":true,"mayReadItems":true}}`. Everyone reads it in
   their calendar list; only members of `calendars` can change it.
4. **Bookable rooms.** The calendar lists rooms with `Principal/query` `type: "location"` and
   books one by inviting its address in `CalendarEvent/set`; Stalwart accepts or declines, and
   availability shows the room's busy time.
5. **The `everyone` account in each session.** Fluyo leaves the `everyone` and `calendars`
   accounts out of its calendar and mail lists, and the docs say that mail to `everyone@<domain>`
   is readable by every member. Whether Stalwart can refuse mail to that address is open.

## Clean-up

Each run removed its users, groups, room and API key; the clean-up lines in the run logs answer
`destroyed` for every one of them (the first run's groups were removed with the cluster, because
the test destroyed them before their members; the kept test creates groups first).
