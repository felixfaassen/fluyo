# Spike: calendar and contacts on Stalwart (December 2026)

Spike from 9 December 2026 for issue #93. It ran against the local Stalwart in namespace `fluyo`
(context `rancher-desktop`, image `stalwartlabs/stalwart:v1.2.2@sha256:7e81ee99…e4ffa2`) with demo
accounts made for it and removed afterwards. Each row cites the command that was run and what it
returned. The PRD items are shared calendars with details and private events as busy only (C2),
invitations (C3), planning side by side (C5) and a booking link (C6, C7).

## Result

- **Confirmed (4):** 1 sharing with details, 2 private as busy only, 3 availability for three
  people in one request, 8 contacts over JMAP and CardDAV.
- **Corrected (4):** 4 invitations go out only with `sendSchedulingMessages: true` and leave
  through the queue at once; 5 a reply from a colleague on the instance updates the event, over
  JMAP and as an iMIP mail sent with authentication; 6 a move sends `SEQUENCE:1` and keeps the
  attendees' answers; 7 a booking invites the guest only when the guest's status is `needs-action`,
  and Stalwart accepts a second booking in the same slot.
- **Open (1):** replies from outside the instance, see #19. Seen so far: one unauthenticated reply
  from `calspike.invalid` landed in Junk and changed nothing. Which factor stopped it, and whether
  Stalwart applies external replies at all, is untested. What Stalwart leaves to Fluyo is listed
  under [What Fluyo builds itself](#what-fluyo-builds-itself).
- **Found on the way (9):** events with privacy `secret` drop out of free/busy, also for their
  owner; free/busy of every user is readable by every user without sharing; directory queries are
  off, so a user cannot look up a colleague's principal id; RSVP links in invitations point at the
  server hostname; a calendar takes at most 10 sharees and an event 20 participants; the search
  index lags a write for contacts (availability shows a booking at once, check 7); a group account
  shows up in each member's session with its own calendar; invitations carry non-standard
  JSCalendar extensions (`JSID`, `JSPROP`); internal invitations land in the calendar although
  `autoAddInvitations` is `false`.

## Setup used for the checks

- Group `cal-team` (account id `bel`) and users `cal-bob` (`bem`), `cal-carol` (`ben`) and
  `cal-dave` (`beo`), members of `cal-team`, created by the admin with `x:Account/set`
  (`{"@type":"Group","name":"cal-team","domainId":"b"}`, then
  `{"@type":"User","name":"cal-bob","domainId":"b","roles":{"@type":"User"},"memberGroupIds":{"bel":true},"credentials":{…}}`).
  The passwords were generated in a script and went straight into netrc files with mode 600.
- The week checked is Monday 14 to Friday 18 December 2026, times in `Europe/Amsterdam`.
- `<admin.netrc>`, `<bob.netrc>`, `<carol.netrc>` and `<dave.netrc>` stand for those netrc files.
- `J <user> '<methodCalls>'` stands for a JMAP request as that user:

  ```sh
  curl -sS --netrc-file <user.netrc> -H 'Content-Type: application/json' \
    --data-binary '{"using":["urn:ietf:params:jmap:core","urn:ietf:params:jmap:calendars","urn:ietf:params:jmap:contacts","urn:ietf:params:jmap:principals","urn:ietf:params:jmap:principals:availability","urn:ietf:params:jmap:mail","urn:ietf:params:jmap:submission"],"methodCalls":<methodCalls>}' \
    http://127.0.0.1:31080/jmap/
  ```

- `DAV <user> <method> <path> [body]` stands for
  `curl -sS --netrc-file <user.netrc> -X <method> -H 'Depth: 1' -H 'Content-Type: application/xml' --data-binary @<body> http://127.0.0.1:31080<path>`.
- Bob's calendar: three events, created with one `CalendarEvent/set` (no scheduling messages):

  | Event | When | Privacy | Details |
  | --- | --- | --- | --- |
  | Roadmap review | Mon 14, 10:00 to 11:00 | `public` | location Room Amstel |
  | Doctor visit | Tue 15, 14:00 to 15:30 | `private` | location Clinic Zuid, description, one attendee |
  | Secret interview | Wed 16, 09:00 to 10:00 | `secret` | |

  Carol has "Carol standup" on Tue 15, 10:00 to 10:30; Dave has "Dave workshop" on Wed 16,
  13:00 to 15:00. Neither shares a calendar.

## Checks

| # | Claim | Verdict | Command | Observed |
| --- | --- | --- | --- | --- |
| 1 | A person shares a calendar with a group, with details | **Confirmed** | `J cal-bob '[["Calendar/set",{"accountId":"bem","update":{"b":{"shareWith":{"bel":{"mayReadFreeBusy":true,"mayReadItems":true}}}}},"s"]]'`; as Carol: `J cal-carol '[["Calendar/get",{"accountId":"bem"},"0"],["CalendarEvent/query",{"accountId":"bem","filter":{"after":"2026-12-14T00:00:00Z","before":"2026-12-19T00:00:00Z"}},"1"],["CalendarEvent/get",{"accountId":"bem","#ids":{…"path":"/ids"}},"2"]]'`; then `DAV cal-carol REPORT /dav/cal/cal-bob%40fluyo.test/default/ query.xml` with a `calendar-query` and `time-range` 20261214T000000Z to 20261219T000000Z | Carol's session lists Bob's account `bem` with `isReadOnly: true`. `myRights`: `mayReadFreeBusy` and `mayReadItems` true, the rest false. JMAP returns `"title":"Roadmap review"`, `"locations":{"l1":{"name":"Room Amstel"}}`. CalDAV returns `SUMMARY:Roadmap review`, `LOCATION;JSID=l1:Room Amstel`, `CLASS:PUBLIC`. The share goes to the group principal `bel`; Carol reads it through her membership |
| 2 | A private event shows as busy only to colleagues | **Confirmed** | The same three requests as in 1 | JMAP returns event `c` with only `start`, `duration`, `timeZone`, `privacy: "private"`, `uid`, `created`, `updated`, `calendarIds`: no title, location, description or participants. CalDAV returns `DTSTART`, `DURATION`, `UID`, `CLASS:PRIVATE`, without `SUMMARY`, `LOCATION` or `ATTENDEE`. The `secret` event is absent from both answers. Bob himself sees all three in full |
| 3 | Availability for several colleagues in one call | **Confirmed** | JMAP, one request with three calls: `J cal-carol '[["Principal/getAvailability",{"accountId":"ben","id":"bem","utcStart":"2026-12-14T00:00:00Z","utcEnd":"2026-12-19T00:00:00Z","showDetails":true},"b"],["Principal/getAvailability",{"accountId":"ben","id":"ben",…},"c"],["Principal/getAvailability",{"accountId":"ben","id":"beo",…},"d"]]'`. CalDAV: `curl -sS --netrc-file <carol.netrc> -X POST -H 'Content-Type: text/calendar' --data-binary @fb-outbox.ics http://127.0.0.1:31080/dav/itip/cal-carol%40fluyo.test/outbox/` with a `METHOD:REQUEST` `VFREEBUSY` for 14 to 19 December and three `ATTENDEE` lines; and `DAV cal-carol REPORT /dav/cal/cal-bob%40fluyo.test/default/ fb.xml` with a `free-busy-query` | JMAP: Bob `09:00–10:00Z` Mon (with `event` details, because his calendar is shared with Carol) and `13:00–14:30Z` Tue (the private event, `event: null`); Carol `09:00–09:30Z` Tue; Dave `12:00–14:00Z` Wed, all `busyStatus: "confirmed"`. The outbox POST answers one `schedule-response` with a `VFREEBUSY` per attendee and `request-status 2.0;Success`, the same periods. The `free-busy-query` on Bob's calendar gives `FREEBUSY;FBTYPE=BUSY:20261214T090000Z/20261214T100000Z,20261215T130000Z/20261215T143000Z`. `Principal/getAvailability` takes one principal id per call; the outbox takes addresses. Bob's `secret` event (Wed 08:00Z) is missing everywhere, see [Found on the way](#found-on-the-way) |
| 4 | Creating an event with attendees sends invitations | **Corrected** | `J cal-bob '[["CalendarEvent/set",{"accountId":"bem","sendSchedulingMessages":true,"create":{"inv":{"uid":"cal-spike-invite@fluyo.test","title":"Kickoff with guest","start":"2026-12-17T11:00:00","timeZone":"Europe/Amsterdam","duration":"PT1H","organizerCalendarAddress":"mailto:cal-bob@fluyo.test","participants":{"bob":{…,"roles":{"owner":true,"attendee":true},"participationStatus":"accepted"},"dave":{"calendarAddress":"mailto:cal-dave@fluyo.test",…,"participationStatus":"needs-action","expectReply":true},"guest":{"calendarAddress":"mailto:guest@calspike.invalid",…,"participationStatus":"needs-action","expectReply":true}},…}}},"0"]]'`; the admin reads `x:QueuedMessage/query`; Dave reads his mail and downloads the `text/calendar` part from `/jmap/download/beo/<blobId>/invite.ics`; Bob reads the bounce and its returned headers | Dave receives "Invitation: Kickoff with guest @ Thursday, December 17, 2026 at 11:00 AM (Europe/Amsterdam)" with a `text/calendar` part (`METHOD:REQUEST`, `SEQUENCE:0`, `ORGANIZER`, three `ATTENDEE` lines, `RSVP=TRUE`), an `event.ics` attachment and RSVP links. The event also appears in Dave's calendar, with a `CalendarEventNotification` of type `created`. The external mail leaves at once: the queue is empty right after, and Bob gets a bounce, `failed to lookup 'calspike.invalid': no MX record found`, whose returned headers show `To: <guest@calspike.invalid>`, the same subject, `Auto-Submitted: auto-generated` and two DKIM signatures for `fluyo.test`. Nothing is kept in Bob's Sent Items. The earlier event with an external attendee, created without `sendSchedulingMessages`, sent nothing |
| 5 | A reply updates the event | **Corrected** | External: `curl -sS --mail-from guest@calspike.invalid --mail-rcpt cal-bob@fluyo.test -T reply.eml smtp://127.0.0.1:31025` with `Content-Type: text/calendar; method=REPLY` and `ATTENDEE;PARTSTAT=ACCEPTED:mailto:guest@calspike.invalid`. Internal over JMAP: `J cal-dave '[["CalendarEvent/set",{"accountId":"beo","sendSchedulingMessages":true,"update":{"c":{"participants/dave/participationStatus":"accepted"}}},"0"]]'`. Internal as iMIP mail: `curl -sS --cacert <ca.crt> --netrc-file <dave.netrc> --mail-from cal-dave@fluyo.test --mail-rcpt cal-bob@fluyo.test -T reply-dave.eml smtps://127.0.0.1:31465` with `PARTSTAT=TENTATIVE`. After each: `J cal-bob '[["CalendarEvent/get",{"accountId":"bem","ids":["e"],"properties":["participants"]},"0"]]'` | External: SMTP `250`; the mail lands in Bob's Junk (`$junk`), and the guest stays `needs-action`. Dave over JMAP: Bob's copy turns `accepted` at once, and Bob's scheduling inbox `/dav/itip/cal-bob%40fluyo.test/inbox/1.ics` holds the `METHOD:REPLY` with `REQUEST-STATUS:2.0;Success`. Dave's iMIP mail over authenticated submission: SMTP `250`, the mail lands in Bob's Inbox and Bob's copy turns `tentative`. Replies from colleagues on the instance update the event. External replies stay open, see #19: this one test changed several things at once (unknown domain, no SPF, no DKIM, Junk), so it shows only that an unauthenticated reply lands in Junk and changes nothing |
| 6 | Moving an event sends an update | **Corrected** | `J cal-bob '[["CalendarEvent/set",{"accountId":"bem","sendSchedulingMessages":true,"update":{"e":{"start":"2026-12-17T14:00:00"}}},"0"]]'`; Dave downloads the `text/calendar` part of the new mail | The set answers `"sequence":1`. Dave receives "Updated invitation: Kickoff with guest @ … at 2:00 PM" with `METHOD:REQUEST`, `SEQUENCE:1`, `DTSTART;TZID=Europe/Amsterdam:20261217T140000`; his calendar copy moves to 14:00 with `sequence: 1`. A second bounce shows the guest was sent the update as well. Correction: the update keeps `PARTSTAT=TENTATIVE` for Dave and `ACCEPTED` for Bob, so an attendee's earlier answer still stands for the new time |
| 7 | A booking writes both calendars | **Corrected** | Fluyo-side sketch, as the host Carol, in one request: `J cal-carol '[["Principal/getAvailability",{"accountId":"ben","id":"ben","utcStart":"2026-12-15T08:00:00Z","utcEnd":"2026-12-15T11:00:00Z"},"a"],["CalendarEvent/set",{"accountId":"ben","sendSchedulingMessages":true,"create":{"bk":{"title":"Booking: intro call","start":"2026-12-15T10:30:00","timeZone":"Europe/Amsterdam","duration":"PT30M","organizerCalendarAddress":"mailto:cal-carol@fluyo.test","participants":{"carol":{…,"participationStatus":"accepted"},"g":{"calendarAddress":"mailto:cal-dave@fluyo.test","name":"Dave (guest)","roles":{"attendee":true},"participationStatus":"accepted","expectReply":false}},…}}},"b"]]'`; then the same with the guest as `"participationStatus":"needs-action","expectReply":true`; then a second, plain `CalendarEvent/set` for the same slot. Lag, on fresh demo accounts (Carol `beu`, Bob `bet`): one request with `Principal/getAvailability` for Carol 09:00–11:00Z, the booking `CalendarEvent/set` for 10:30 local, `Principal/getAvailability` again and `CalendarEvent/query` for the same range; then, a second later, `J cal-bob '[["Principal/getAvailability",{"accountId":"bet","id":"beu",…},"0"]]'` and the same as Carol | Availability: busy `09:00–09:30Z`, so 10:30 local is free. Lag: the first call answers `[]`, the call after the set already lists `09:30–10:00Z` busy, and the query returns the new event; a second later Bob and Carol both see `09:30–10:00Z` busy. Availability shows a booking without delay. With the guest marked `accepted` the event lands in Carol's calendar only: Dave gets no mail and no event. With the guest as `needs-action` Dave receives "Invitation: Booking: intro call @ Tuesday, December 15, 2026 at 10:30 AM" and the event appears in his calendar. The second event in the same slot is created without complaint (`"created":["dup"]`) |
| 8 | Contacts are readable and writable | **Confirmed** | `J cal-bob '[["ContactCard/set",{"accountId":"bem","create":{"k":{"addressBookIds":{"b":true},"uid":"cal-spike-contact@fluyo.test","name":{"components":[{"kind":"given","value":"Erin"},{"kind":"surname","value":"Example"}]},"emails":{"e1":{"address":"erin@calspike.invalid"}},"organizations":{"o1":{"name":"Calspike BV"}}}}},"1"],["ContactCard/query",{"accountId":"bem","filter":{"text":"Erin"}},"2"]]'`; `ContactCard/query` by `text`, `email` and `uid` again; `DAV cal-bob REPORT /dav/card/cal-bob%40fluyo.test/default/ card-query.xml` (`addressbook-query`); `curl … -X PUT -H 'Content-Type: text/vcard' -H 'If-None-Match: *' --data-binary @frank.vcf …/dav/card/cal-bob%40fluyo.test/default/frank.vcf`; `ContactCard/get` of that card; `ContactCard/set` update `"organizations/o1/name":"Calspike Holding BV"`; `GET` of the card over CardDAV | The card is created (`id b`). The `text` query in the same request returns `[]`; a second later the `text`, `email` and `uid` queries all return `["b"]`. CardDAV returns vCard 4.0 with `FN;DERIVED=TRUE:Erin Example`, `EMAIL;PROP-ID=e1:erin@calspike.invalid`, `ORG;PROP-ID=o1:Calspike BV`. The CardDAV `PUT` answers `201`; JMAP reads it as `name.full: "Frank Fixture"`, the email and `phones.k1` with `contexts: {work: true}`. The JMAP update shows over CardDAV as `ORG;PROP-ID=o1:Calspike Holding BV` |
| 9 | JMAP or CalDAV for Fluyo's own calls | **Decided** | Checks 1 to 8 | See [Choice per operation](#choice-per-operation) |

## Found on the way

- **`secret` events are free time.** Bob's `secret` event is missing from `Principal/getAvailability`,
  the `free-busy-query` and the outbox `VFREEBUSY`, for Carol and for Bob himself
  (`J cal-bob '[["Principal/getAvailability",{"accountId":"bem","id":"bem","utcStart":"2026-12-16T00:00:00Z","utcEnd":"2026-12-17T00:00:00Z"},"0"]]'`
  → `"list": []`). Colleagues could book over it.
- **Free/busy is open to everyone on the instance.** Dave shares nothing, yet Carol reads his busy
  periods. With `showDetails: true` she still gets `event: null` for him, and his account is
  `accountNotFound` to her. Each calendar has `includeInAvailability: "all"` by default.
- **Directory queries are off.** `Principal/query` as Carol answers `forbidden`, "The
  administrator has disabled directory queries." (`x:Sharing` `allowDirectoryQueries: false`).
  `Principal/getAvailability` needs principal ids, so a user cannot turn a colleague's address into
  one. The outbox `VFREEBUSY` takes addresses.
- **RSVP links point at the hostname.** The HTML invitation links to
  `https://mail.fluyo.test/calendar/rsvp?i=<token>&m=ACCEPTED` (also `DECLINED`, `TENTATIVE`),
  while the instance's public URL is `https://localhost:31443`. `x:CalendarScheduling` has
  `httpRsvpEnable: true` and `httpRsvpUrl: null`.
- **Limits.** `x:Sharing` `maxShares: 10` per calendar; the account capability
  `maxParticipantsPerEvent: 20`, `maxExpandedQueryDuration` and `maxAvailabilityDuration` `P52W1D`,
  `x:CalendarScheduling` `maxRecipients: 100`.
- **The contact search index lags a write.** `ContactCard/query` in the same request as the `/set`
  returns nothing; the result shows up a moment later. `Principal/getAvailability` and
  `CalendarEvent/query` show a new event in the same request (check 7).
- **A group comes with a calendar.** `cal-team` appears in each member's session as account `bel`
  (`isPersonal: false`, `isReadOnly: false`) with a calendar and an address book, and Bob's
  `ParticipantIdentity/get` lists `mailto:cal-team@fluyo.test` as a second identity.
- **Invitations carry JSCalendar extensions.** The `METHOD:REQUEST` part holds `JSID` parameters and
  `JSPROP;JSPTR="participants/dave/roles":…` lines next to the standard properties. Whether
  Outlook, Google and Apple read the invitation correctly is for the test on the EU deployment.
- **Internal invitations land in the calendar directly**, although `x:CalendarScheduling` has
  `autoAddInvitations: false`.

## Choice per operation

Fluyo's server already speaks JMAP to Stalwart (`internal/jmap`), with the user's token and
session. JMAP for Calendars and Contacts are IETF drafts, so their method and property names can
still change between Stalwart releases; the contract tests pin the calls Fluyo makes and run after
every engine bump. CalDAV and CardDAV stay what third-party apps (Apple Calendar, Thunderbird,
DAVx5) use, and checks 1, 2 and 8 show they see the same data with the same privacy filtering.

| Operation | Choice | Reason |
| --- | --- | --- |
| List calendars, read events in a range | JMAP `Calendar/get`, `CalendarEvent/query` + `/get` | JSON with the privacy filter applied by the server (check 2); one request reads own and shared calendars |
| Create, change, delete events | JMAP `CalendarEvent/set` | Patches by property path; `sequence` handled by the server (check 6) |
| Share a calendar | JMAP `Calendar/set` `shareWith` | Rights per sharee as booleans (check 1); CalDAV sharing has no single standard |
| Availability of colleagues (C5) | JMAP `Principal/getAvailability`, one call per person in one request | `showDetails` returns the event where the calendar is shared with the caller, so the side-by-side view gets titles and busy blocks from one request (check 3). The CalDAV outbox `VFREEBUSY` is the fallback if principal ids cannot be resolved; it gives busy periods only |
| Send invitations, updates and cancellations (C3) | JMAP `CalendarEvent/set` with `sendSchedulingMessages: true` | Stalwart writes and sends the iMIP mail itself, with RSVP links (checks 4, 6) |
| Answer an invitation | JMAP `CalendarEvent/set` on `participants/<id>/participationStatus` with `sendSchedulingMessages: true` | Updates the organizer at once inside the instance (check 5) |
| Booking (C6, C7) | JMAP `Principal/getAvailability` then `CalendarEvent/set` as the host | The same two calls as above; check 7 |
| Contacts | JMAP `ContactCard/query`, `/get`, `/set` | JSContact JSON; CardDAV sees the same cards (check 8) |
| Third-party apps | CalDAV and CardDAV, served by Stalwart | Fluyo calls neither; it shows the URLs (`/.well-known/caldav`, `/dav/card/<address>/`) |

## What Fluyo builds itself

1. **Principal ids from addresses.** Fluyo looks up a colleague's principal id from their address
   on the server side, or the install turns on `allowDirectoryQueries` in `x:Sharing`. Without one
   of the two, `Principal/getAvailability` cannot be called for a colleague.
2. **Private means `private`.** Fluyo's "private" event maps to JSCalendar `privacy: "private"`,
   and Fluyo never writes `secret`, because a `secret` event counts as free time. Events with
   `secret` written by other apps are shown as they come.
3. **Answers reset on a move.** When the start, end or recurrence of an event with attendees
   changes, Fluyo sets every attendee other than the organizer to `needs-action` with
   `expectReply: true` in the same `CalendarEvent/set`, so attendees answer for the new time.
4. **Invitees as `needs-action`.** Every attendee Fluyo adds, the booking guest included, gets
   `participationStatus: "needs-action"` and `expectReply: true`; otherwise Stalwart sends them
   nothing.
5. **The booking flow.** Stalwart gives busy periods only. Fluyo stores the host's booking
   settings (working hours, slot length, buffers, notice period), computes the free slots, serves
   the public page, re-checks availability for the chosen slot right before the `CalendarEvent/set`
   and serializes bookings per host, because Stalwart accepts overlapping events. Availability
   shows a booking at once (check 7), so the re-check sees the previous booking.
   - *Credential:* the anonymous guest has no token, so the server acts for the host with a
     Stalwart API key of the host's own account, which the host's first booking setup creates, the
     same pattern as Remind me ([CLI](../cli.md), "Remind me and the scheduler"). The key may only
     read availability and create events with scheduling messages. Web sessions are not used, so
     bookings keep working while the host is signed out. It is a second key, separate from the
     Remind me scheduler key, so the scheduler key stays unable to send. Whether Stalwart v1.2.2
     can grant creating events with scheduling messages apart from sending mail is untested; the
     exact permissions are pinned when the booking page (#97) is built.
   - *Abuse:* every booking sends a DKIM-signed invitation to an address the guest types (check 4).
     Fluyo limits bookings per guest address and per IP, and caps the open bookings per host.
6. **The RSVP URL.** The install sets `httpRsvpUrl` in `x:CalendarScheduling` to the public URL,
   so the links in invitations reach the instance.
7. **Sharing beyond 10 people.** A calendar takes 10 sharees. A group is one entry in
   `shareWith` (check 1), so Fluyo offers groups first in the share dialog and shows the limit.
8. **Reads after writes.** Fluyo uses the ids from a `/set` answer and does not query for an item
   it has just written, because the contact search index lags.
9. **Free/busy visibility (open).** Every user on the instance sees every colleague's busy
   periods: Stalwart ignores `mayReadFreeBusy` for free/busy (Dave shares nothing, yet Carol sees
   his busy periods). Narrowing who sees them is open and needs a Stalwart setting or an upstream
   issue.
10. **External replies (open, see #19).** Seen so far: an unauthenticated reply lands in Junk and
    changes nothing (check 5). Whether Stalwart applies replies from Outlook, Google and Apple
    mailboxes, and how those apps render its invitations, is tested on the EU deployment (#19).

## Clean-up

The admin destroyed `cal-bob`, `cal-carol`, `cal-dave` and `cal-team` with one `x:Account/set`
`destroy` call; `x:Account/query` afterwards lists none of them, and `x:QueuedMessage/query` is
empty. The lag re-run of check 7 used fresh demo accounts with the same names, removed the same
way. The accounts `felix`, `smoke` and `demo` were not touched.
