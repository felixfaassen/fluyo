# Web app design

The web app is designed in Claude Design. Version 1 and the second round (Mail rows 11 to 15) are
approved; build each screen from its frame.

- **Three canvases** in Claude Design, one per module: every screen as a frame, desktop at 1440
  wide and phone at 390, built from the design system's components.
  - **Fluyo flows: Mail**: rows 1 to 18, the mail screens. It was "Fluyo web mail: flows"; its row
    numbers stay the same.
  - **Fluyo flows: Calendar**: rows 1 to 7, the calendar, contacts, booking and Admin screens. They
    were rows 19 to 25 of the mail canvas.
  - **Fluyo flows: Drive**: rows 1 to 8, the drive. Rows 1 to 7 were rows 26 to 32 of the mail
    canvas; row 8 takes number 33 in its file names.

  A row that moved keeps its old number in its title, as "(was row N)".
- **Fluyo Design System** in Claude Design: the tokens, the principles, the voice and one card per
  component with its markup and rules.

Those are the source and the place to edit. The images on this page are PNG exports of the canvas
rows, rendered headless; export them again when a row changes. Their file names carry the numbers
of the single canvas they came from: `row-19-…` is Calendar row 1.

## Screens and issues

Each row maps to the issues that build it.

### Mail

| Row on the Mail canvas | Issues |
| --- | --- |
| 1. Inbox and reading | #14 |
| 2. New senders | #15; the decide page and the domain choice are #47 |
| 3. Shared components | #14 |
| 4. Updates, Receipts and the reading view | #15; the reading view is #40 |
| 5. A thread and writing | #14, #16 |
| 6. To reply, Keep and Remind me | #16 |
| 7. The board | #41 |
| 8. Files and signatures | #17, #18 |
| 9. Empty, loading, error, and the Inbox on a phone | #14 |
| 10. New components | the issue of the screen that uses each one; the action card with an Alma proposal, marked "Later", is #42 |
| 11. Conversations | #57: one row per conversation, the conversation page with the reply field at the end |
| 12. Archive, delete and move | #55: multi-select, undo, Archive and Trash with Restore, emptying the trash, folders, and the menu of one message: reply to it, forward it, delete it, mark unread from it |
| 13. Search | #56; the results while typing are #66 |
| 14. The keyboard | #51: the selected row, the key sheet behind `?`, where the selection goes after an action |
| 15. New components and layout tokens | #50 for the token frame; each component goes with the issue of the screen that uses it |
| 16. Updates as a magazine | #83: every story of a newsletter is an article, the calm header of Updates and Receipts |
| 17. HTML signatures | #80: the HTML signature for everyone with a logo and links, next to the plain-text one |
| 18. Dark mode | #61: every screen in dark, and the appearance switch |

### Calendar

| Row on the Calendar canvas | Issues |
| --- | --- |
| 1. Calendar (was row 19) | #96: week and day, colleagues beside yours, an event open; the booking link is #97 |
| 2. Plan a meeting (was row 20) | #96: colleagues side by side and a free time for everyone; offering times by mail is #103 |
| 3. Invitations (was row 21) | #96: the invitation card in the mail with Going, Maybe and No |
| 4. Contacts (was row 22) | #96: the list with the letter groups, search, one contact with recent mail; the Admin page is #105 |
| 5. Booking link (was row 23) | #97: the booking link settings and the public booking page |
| 6. Admin page (was row 24) | #105: the booking policy and the signature for everyone; #122: the calendar section |
| 7. Offer times (was row 25) | #103: times drawn in your week, sent in a mail and booked from it |

### Drive

| Row on the Drive canvas | Issues |
| --- | --- |
| 1. The drive in the browser (was row 26) | #127: All folders, a folder, upload, rename, move, delete, preview, Open in Word over WebDAV; #146: upload and delete a folder, the preview as a lightbox with full screen; a choice between an editor in the browser and the desktop program is #142 |
| 2. Versions (was row 27) | #128: every save a version, restore one |
| 3. Tags, fields and search (was row 28) | #129: classification, tags and fields, and search over names, contents, tags and fields |
| 4. Links outside Bakker Advies (was row 29) | #130: a link to a file or folder with an end date and an optional password, Shared links |
| 5. Admin: the drive (was row 30) | #124: top-level folders and their groups, own folders, locks; #127: the section on the Admin page; #128: how long versions stay; #130: the link policy |
| 6. Drive on your computer (was row 31) | #126: the mount, app passwords per device |
| 7. Drive states (was row 32) | #124: locks, conflict copies, a folder that closed; #127: the states in the web app |
| 8. Opening a document | #153: the choice between the browser and Word, the editor page, Settings › Opening documents, Admin › Documents, and the states (locked in Word, no editor, a type the browser can't edit, a mail attachment, the phone); #155: Collabora in the deployment |

Rows 1, 2, 5, 7 and 8 are built (#127, #128, #153); see [The Drive canvas](#the-drive-canvas) for them as built.
Build the other rows from their frames on the canvas.

### The sidebar

The drive review changed the sidebar on the canvases, and the web app follows it (#127):

- **Actions and Find are gone.** Board sits under Plan, beside Calendar and Contacts, as an entry
  for a later release.
- **Files is now Attachments**, under Piles, followed by Archive, Trash and Drafts. Its address is
  `/attachments`; `/files` leads there.
- **Drive** is a group of its own with All folders, your own folder (Your folder) and Shared links,
  the last an entry for a later release (#130).

## The Mail canvas

### 1. Inbox and reading

![Mail row 1. Inbox and reading](images/design/row-01-inbox-and-reading.png)

### 2. New senders

![Mail row 2. New senders](images/design/row-02-new-senders.png)

### 3. Shared components

![Mail row 3. Shared components](images/design/row-03-shared-components.png)

### 4. Updates, Receipts and the reading view

![Mail row 4. Updates, Receipts and the reading view](images/design/row-04-updates-receipts-and-the-reading-view.png)

The reading view, one moment per frame: an update scrolled past is marked read, `n` jumps to the
next sender, a sender hidden from the reading view with undo, a wide HTML update shown as its text
and an update with no text, the end of the column, nothing to read, and the phone with the next ten
loading.

![Mail row 4. The reading view](images/design/row-04-the-reading-view.png)

Updates as articles (#71): each update with HTML shows in its sender's own layout at reading width,
with a hero picture when images load. Remote images stay blocked until "Show images from this
sender", which can be undone. A wide newsletter shrinks to fit, a newsletter that is one picture
shows its description while blocked, and "See the original layout" opens it at the width it was
sent. Plain-text mail stays text.

![Mail row 4. Updates as articles](images/design/row-04-updates-as-articles.png)

Row 16 turns the reading view into a magazine of stories; the column of whole updates above is
where it started.

### 5. A thread and writing

![Mail row 5. A thread and writing](images/design/row-05-a-thread-and-writing.png)

Writing a new message: New message filled in, an address suggestion, an address that is not one,
a file over the upload limit, sending failed with the message kept, Discard asking first, Drafts
under Find, and New message on a phone. Errors take the `status.error` tokens. The approved sidebar
now puts Drafts under Piles (see [The sidebar](#the-sidebar)).

![Mail row 5. Writing a new message](images/design/row-05-writing-a-new-message.png)

### 6. To reply, Keep and Remind me

![Mail row 6. To reply, Keep and Remind me](images/design/row-06-to-reply-keep-and-remind-me.png)

### 7. The board

![Mail row 7. The board](images/design/row-07-the-board.png)

### 8. Files and signatures

![Mail row 8. Files and signatures](images/design/row-08-files-and-signatures.png)

The states of Files (#17): the list, Files on a phone, a type picked, a search on file names,
senders and what's inside (a file found by a word inside its message says so), no file matching, no files yet, the next page loading at the end of the list, and a file
selected from the keyboard (`j`/`k`, `↵` opens its conversation, `/` searches files). The types
carry no counts and the sender is searched in the same field. On a phone the date joins the
sender and a long name wraps.

![Mail row 8. The states of Files](images/design/row-08-files-states.png)

Signatures as built (#18), replacing the two first-draft signature frames above: the admin edits one
plain-text template with `{name}`, `{role}`, `{phone}` and `{email}`, with a live preview; each person
fills in their own details; a line with an empty field drops out; New message and the reply field
show the signature under the text, read-only, added once when sent. Desktop and phone.

![Mail row 8. Signatures](images/design/row-08-signatures.png)

### 9. Empty, loading, error, and the Inbox on a phone

![Mail row 9. Empty, loading, error, and the Inbox on a phone](images/design/row-09-empty-loading-error-and-the-inbox-on-a-phone.png)

### 10. New components

![Mail row 10. New components](images/design/row-10-new-components.png)

### 11. Conversations

![Mail row 11. Conversations](images/design/row-11-conversations.png)

### 12. Archive, delete and move

![Mail row 12. Archive, delete and move](images/design/row-12-archive-delete-and-move.png)

The piles in the selection bar, on one line on a desktop: the count, then To reply, Keep and
Remind me, then Archive and Delete, then More (⋯) with Mark unread, Move to… and Spam, and Clear at
the right. In a pile's own view the button that takes the selection off it stands in that pile's
place. The Archive and the trash keep Restore and Delete. On a phone each group wraps as a whole and
Clear stays at the right of the first line; `v` opens More on Move to….

![Mail row 12. The piles in the selection bar](images/design/row-12-the-piles-in-the-selection-bar.png)

### 13. Search

![Mail row 13. Search](images/design/row-13-search.png)

### 14. The keyboard

![Mail row 14. The keyboard](images/design/row-14-the-keyboard.png)

### 15. New components and layout tokens

![Mail row 15. New components and layout tokens](images/design/row-15-new-components-and-layout-tokens.png)

### 16. Updates as a magazine

The reading view of Updates as a magazine (#83): each newsletter split into its stories, the newest
story with a picture as the lead, then Today, Yesterday and Earlier this week in three columns. A
story with a picture shows it above its title; one without is a text card. An unread newsletter's
stories carry a dot. The magazine holds the last seven days; older stories stay in the list.

![Mail row 16. Updates as a magazine](images/design/row-16-updates-as-a-magazine.png)

An opened story (`/updates/story/<id>`): its title, the sender and the newsletter it came from, its
picture and text, then Read on the sender's site, See the original mail and Hide the sender here,
and More from this newsletter. `j` and `k` go to the next and previous story, `u` back to the
magazine.

![Mail row 16. An opened story](images/design/row-16-updates-as-a-magazine-an-opened-story.png)

On a phone the magazine is one column, each story a row with its picture small at the right.

![Mail row 16. On a phone](images/design/row-16-updates-as-a-magazine-on-a-phone.png)

The calm header of Updates and Receipts: the title with one subtitle, then one toolbar with the
view toggle on the left and Search, All keys and Clear all on the right.

![Mail row 16. The header](images/design/row-16-updates-as-a-magazine-the-header.png)

A sender whose pictures are blocked: their stories show as text cards, with one hint to load them.

![Mail row 16. Pictures blocked](images/design/row-16-updates-as-a-magazine-pictures-blocked.png)

Plain-text mail is one story in its own words; a newsletter without separate stories shows as its
sender sent it.

![Mail row 16. Plain text and not split](images/design/row-16-updates-as-a-magazine-plain-text-and-not-split.png)

![Mail row 16. Empty and loading](images/design/row-16-updates-as-a-magazine-empty-and-loading.png)

How Fluyo finds the stories: by the newsletter's headings, by repeated cards with a picture, a title
and a link, and by repeated table sections; the header and the footer stay out.

![Mail row 16. How stories are found](images/design/row-16-updates-as-a-magazine-how-stories-are-found.png)

### 17. HTML signatures

The admin builds one HTML signature for everyone (#80), on the HTML tab next to Plain text: a logo,
the house colour, lines with fields and links, or HTML code. The preview renders it as Fluyo sends
it, for the admin or any person under As, and as the recipient's mail app shows it. Mail goes out as
HTML and plain text: text-only mail apps get the plain signature. Compose stays plain text.

![Mail row 17. HTML signatures](images/design/row-17-html-signatures.png)

HTML code mode: fields and `{logo}` fill in, and a quiet note says what Fluyo leaves out when it
saves, such as a script or an outside font.

![Mail row 17. HTML code](images/design/row-17-html-signatures-html-code.png)

No HTML signature yet: mail carries the plain one, and the admin starts from its lines or from empty.

![Mail row 17. No HTML yet](images/design/row-17-html-signatures-no-html-yet.png)

A logo over 1 MB (200 KB in the frame), or an SVG, is not added; the editor says why and keeps the current logo.

![Mail row 17. Logo too large](images/design/row-17-html-signatures-logo-too-large.png)

![Mail row 17. Logo of the wrong type](images/design/row-17-html-signatures-logo-wrong-type.png)

An empty field takes its dot or comma with it; a line whose fields are all empty is left out.

![Mail row 17. An empty field](images/design/row-17-html-signatures-empty-field.png)

New message and the reply field show the rendered signature read-only, added once when sent.

![Mail row 17. New message](images/design/row-17-html-signatures-new-message.png)

![Mail row 17. Reply](images/design/row-17-html-signatures-reply.png)

Your signature: Copy for another mail app (the rendered signature) and Copy the HTML code, for
Outlook, Apple Mail and Thunderbird.

![Mail row 17. Copy for another mail app](images/design/row-17-html-signatures-copy-for-another-mail-app.png)

![Mail row 17. On a phone](images/design/row-17-html-signatures-on-a-phone.png)

The decisions the row put to the user: compose stays plain text, and an empty field takes its
separator with it.

![Mail row 17. Open decisions](images/design/row-17-html-signatures-open-decisions.png)

### 18. Dark mode

Fluyo has a light and a dark mode. System is the default: Fluyo follows the device setting, and
changes with it live. The appearance switch, the contrast icon at the top right of every page (in
the phone header, between Search and your avatar), opens a menu with Light, Dark and System; a
check marks the one in use. The choice is kept on the device (`localStorage`, key
`fluyo-appearance`) and `web/public/theme.js` applies it before the first paint, so a page never
shows the wrong mode first. The status line inverts: dark in light mode, light in dark mode.

Mail styled by its sender, the HTML reading frame, keeps the sender's own colours on a light
surface in both modes, so newsletters stay readable. HTML signatures show the same way.

![Mail row 18. Inbox in dark](images/design/row-18-dark-mode-inbox.png)

![Mail row 18. A conversation in dark](images/design/row-18-dark-mode-conversation.png)

![Mail row 18. New senders in dark](images/design/row-18-dark-mode-new-senders.png)

![Mail row 18. Updates in dark](images/design/row-18-dark-mode-updates.png)

![Mail row 18. The Inbox on a phone in dark](images/design/row-18-dark-mode-inbox-on-a-phone.png)

![Mail row 18. The appearance switch](images/design/row-18-dark-mode-the-switch.png)

## The Calendar canvas

### 1. Calendar (was row 19)

Calendar in the sidebar (#96) opens your week: Monday to Friday, with Saturday and Sunday when an
event falls on them, in a time grid from 08:00 to 18:00 that widens to any event outside it. Day
shows one day with a column per person. The address holds the view, the day and the open event
(`/calendar?view=day&date=2026-12-09&event=…`), and a phone starts on Day.

Beside yours: the colleagues whose calendars are shared with you, each with a colour of their own.
Switched on, they show as narrow bars next to your events in Week (their title on hover) and as
columns of their own in Day. The choice is kept on the device. A private event shows as Busy with a
lock to a colleague; its title, place and people stay hidden.

The organisation's calendars (#122), such as Office closures, sit in the same row one by one, with
"Shared with everyone" under the name. Each room is a chip that starts off. Switched on, the room
shows when it is booked, as Busy, from the free-time call. As built:

![Calendar row 1. The organisation's calendar and a room beside yours, as built](images/design/row-19-calendar-organisation-and-room.png)

An event opens in a panel on the right: whose calendar, the time, place and description, the
Private switch, your answer (Going, Maybe or No) when you are invited, and everyone invited with
their answer. The organiser can edit, move and delete it; moving it asks everyone again.

Keys: ← and → a week or day, `t` today, `d` and `w` the view, `n` a new event, `j` and `k` the
events, ↵ opens one, Esc closes it. Repeating events, rooms and attachments on events are later.

![Calendar row 1. Week](images/design/row-19-calendar-week.png)

![Calendar row 1. Day](images/design/row-19-calendar-day.png)

![Calendar row 1. An event open](images/design/row-19-calendar-an-event-open.png)

![Calendar row 1. Week in dark](images/design/row-19-calendar-week-in-dark.png)

![Calendar row 1. An event open in dark](images/design/row-19-calendar-an-event-open-in-dark.png)

![Calendar row 1. On a phone](images/design/row-19-calendar-on-a-phone.png)

![Calendar row 1. On a phone in dark](images/design/row-19-calendar-on-a-phone-in-dark.png)

![Calendar row 1. An event on a phone](images/design/row-19-calendar-an-event-on-a-phone.png)

The time grid and the event details as components:

![Calendar row 1. The time grid](images/design/row-19-calendar-time-grid.png)

![Calendar row 1. Event details](images/design/row-19-calendar-event-details.png)

### 2. Plan a meeting (was row 20)

New event takes a title, the day and time, people, a place, a description and Private. With people
in it, the dialog checks their free time for that hour and says "Free for all three" or "Not
everyone is free then", with a link to see their days side by side.

Plan a meeting (`/calendar/plan`) puts you and your colleagues side by side for a day and suggests
the first three times in the next two weeks that suit everyone (`find-free-time`) for the length
you pick. A click on the grid picks a time yourself. Send invitations creates the event; the
invitations go out by mail. More options opens the full dialog.

![Calendar row 2. New event](images/design/row-20-plan-a-meeting-new-event.png)

![Calendar row 2. Plan a meeting](images/design/row-20-plan-a-meeting.png)

![Calendar row 2. Plan a meeting in dark](images/design/row-20-plan-a-meeting-in-dark.png)

### 3. Invitations (was row 21)

An invitation mail (one with a `text/calendar` part) shows a card above the text: the day as a
tile, who invites you, the title, time and place, who else is invited and their answers, and a
clash with your own calendar on a small timeline. Going, Maybe and No answer it. The answer goes
to the organiser: by mail to someone outside, and straight into the event of a colleague on the same
instance. The same answer is in the event's panel in the calendar. Proposing
another time and a note with the answer are later.

![Calendar row 3. Invitations](images/design/row-21-invitations.png)

![Calendar row 3. Invitations in dark](images/design/row-21-invitations-in-dark.png)

![Calendar row 3. On a phone](images/design/row-21-invitations-on-a-phone.png)

![Calendar row 3. The card](images/design/row-21-invitations-the-card.png)

### 4. Contacts (was row 22)

Contacts in the sidebar lists everyone by name, under their letter, with the company and address,
and a Colleague tag for addresses at your own domain. The letter groups A–D to U–Z jump through
the list; they hide while you search. Search looks at names, companies and addresses.

A contact shows Write, Plan a meeting (for a colleague), Edit, the addresses and numbers, the next
event together, and their recent mail: a mail search on the address, with All mail to see the
rest. New contact and Edit take a name, a company, addresses and numbers. Keys: `j` and `k` the
people, `/` search, `n` a new contact, `e` edit. Notes on contacts and contacts gathered from mail
are later; the Admin page is #105.

![Calendar row 4. Contacts](images/design/row-22-contacts.png)

![Calendar row 4. Search](images/design/row-22-contacts-search.png)

![Calendar row 4. Contacts in dark](images/design/row-22-contacts-in-dark.png)

![Calendar row 4. On a phone](images/design/row-22-contacts-on-a-phone.png)

![Calendar row 4. A contact on a phone](images/design/row-22-contacts-a-contact-on-a-phone.png)

### 6. Admin page (was row 24)

Admin sits in the sidebar above the account, for admins alone (`/auth/me` says `admin`); anyone else
who opens `/admin` reads that only an admin can change this. The page loads as a chunk of its own.
Booking links holds two switches (people may make a booking link, outside agents may book through
the API) and two choices (the longest window and the shortest notice); every change saves at once.
Signature for everyone holds the plain template, saved when the field loses focus, with a preview
under the admin's own details and links to the full editor (`/admin/signature`, Mail rows 8 and 17).
Settings › Signature › Everyone moved here; its old address leads to this section.

Calendar (#122) comes first and loads as a chunk of its own. Two choices set what colleagues see of
each other's default calendar: titles, times and places, or only free and busy. Under them the page
counts the people whose calendar has the setting now and those whose calendar is already shared with
as many people as the mail server allows. Calendars shared with everyone each have a switch: off
keeps a calendar for the admins. New shared calendar asks for a name and makes one that everyone
reads. The rooms are listed as "Bookable by everyone" with their address. On an instance without the
groups the section says to run `fluyo upgrade`. Two things differ from the Calendar canvas:

- **Rooms have no switch.** Rooms are made and shared in Stalwart, and Fluyo has no rights to take
  one away from everyone, so a switch would promise what it cannot do.
- **"A colleague" in the examples.** The canvas says "Daan sees …"; the page says "A colleague
  sees …", so no made-up name sits in product text.

As built:

![Calendar row 6. Admin](images/design/row-24-admin.png)

![Calendar row 6. Admin in dark](images/design/row-24-admin-in-dark.png)

![Calendar row 6. Admin on a phone](images/design/row-24-admin-on-a-phone.png)

### 7. Offer times (was row 25)

Offer times (the button under a new message, or ⌘⇧O) opens your week beside the message, with your
own busy time and that of colleagues among the recipients. Drag in a free stretch to draw a time; a
stretch longer than the length you picked (15, 30, 45 minutes or an hour) splits into options of
that length, and a click on an option takes it out. Insert puts the times in the message as a card
with a link per time, between the text before and after it; Change times opens the week again. On
a phone the week is a strip of days above one day, and a touch held on a free stretch starts
drawing.

The recipient gets the times as buttons (HTML) or written-out links (plain text). A link opens the
booking page in its offer mode: the times in the visitor's own time zone with the sender's beside
it, the chosen one preselected, the name and address filled in from the mail, Book, and the
confirmation that it is in both calendars. A time that filled up since the mail says so and leaves
the rest to pick. In Fluyo's own web mail the mail shows a card with each time, whether your own
calendar is free then, and Book. Moving a booked time goes by replying; suggestions from the
assistant and holds on the times are later.

## The Drive canvas

### 1. The drive in the browser (was row 26)

Drive in the sidebar opens All folders: the top-level folders open to you. Your folder opens
`People/<you>`. A folder lists its folders first, then its files by name, each with when it changed
and its size (or what a folder holds); the head says who opens it (Open to projects, Only you).
Where you may write, New folder, Upload and Upload folder sit in the head, and the rows have
checkboxes: the selection bar offers Download, Move, Rename and Delete, and each row's More menu the
same. New folder and Rename work in place (↵ makes it, Esc stops). Upload takes files from the
button or dropped on the list and sends each in parts, so a dropped connection carries on where it
stopped; the tray shows each file's progress. A folder, dropped or picked with Upload folder, makes
its tree in the current folder and sends its files the same way, with one row in the tray over all
its files; a folder already there by that name takes the files in, and a file by the same name gets
a new version, as with a single upload. A file the drive refuses (a name with `?` or `:`) is left out
and the rest go on, and the row names what did not go in; a file in the way of one of its folders
stops it. Move picks a folder from the tree and says who gains and who
loses access before the items go; Undo brings them back. Delete asks first and names who loses the
items; for a folder it counts what goes with it, all the way down, and a folder with a file open in
a program below it stays, with a message naming the file and who has it open. A click on a file
opens the preview as a lightbox over the dimmed list: a picture, the start of a text file, a PDF,
or for an Office file Open in Word (Excel, PowerPoint), which opens it from the drive in the desktop
program and saves back there. ← and → step through the files of the folder, F or the button
toggles full screen, and Esc or a click outside closes it; on a phone it fills the screen and a
swipe steps. Like every dialog, it keeps focus to itself while open, and on close focus goes to the
row of the file shown last. A folder
of 10,000 files draws only the rows near the screen. j and k walk the rows.

Left out until their issues: Share link and Shared links (#130), Details with tags and fields (#129), and the search field in the head (#129). Download takes files; a folder
downloads from a mounted drive.

![Drive row 1. All folders](images/design/row-26-the-drive-all-folders.png)

![Drive row 1. A folder](images/design/row-26-the-drive-a-folder.png)

![Drive row 1. A folder in dark](images/design/row-26-the-drive-a-folder-in-dark.png)

![Drive row 1. A Word file](images/design/row-26-the-drive-a-word-file.png)

![Drive row 1. A Word file in dark](images/design/row-26-the-drive-a-word-file-in-dark.png)

![Drive row 1. New folder](images/design/row-26-the-drive-new-folder.png)

![Drive row 1. Upload](images/design/row-26-the-drive-upload.png)

![Drive row 1. Dropping files](images/design/row-26-the-drive-drop.png)

![Drive row 1. Move](images/design/row-26-the-drive-move.png)

![Drive row 1. Move in dark](images/design/row-26-the-drive-move-in-dark.png)

![Drive row 1. Delete](images/design/row-26-the-drive-delete.png)

![Drive row 1. The preview as a lightbox](images/design/row-26-the-drive-lightbox.png)

![Drive row 1. The lightbox in dark](images/design/row-26-the-drive-lightbox-in-dark.png)

![Drive row 1. The lightbox full screen in dark](images/design/row-26-the-drive-lightbox-full-screen-in-dark.png)

![Drive row 1. The lightbox on a phone](images/design/row-26-the-drive-lightbox-on-a-phone.png)

![Drive row 1. The lightbox on a phone in dark](images/design/row-26-the-drive-lightbox-on-a-phone-in-dark.png)

![Drive row 1. Uploading a folder](images/design/row-26-the-drive-folder-upload.png)

![Drive row 1. Delete a folder in dark](images/design/row-26-the-drive-delete-a-folder-in-dark.png)

![Drive row 1. A folder with a file open stays](images/design/row-26-the-drive-folder-stays.png)

![Drive row 1. Your folder](images/design/row-26-the-drive-your-folder.png)

![Drive row 1. On a phone](images/design/row-26-the-drive-on-a-phone.png)

### 2. Versions (was row 27)

Versions, in the lightbox's top bar or a file's More menu, turns the lightbox to the file's
versions, newest first: who saved each (from the drive's note of the account) and when, its size,
the current one tagged Current, and Download and Restore on the others. The first six show; Show N
older versions shows the rest. The lightbox says how long versions stay, from the admin's rule.
Restore asks first, with the version it puts back; the version then becomes the newest, tagged with
the one it came from, and every other stays. A file someone has open keeps Download and says Restore
waits until it is closed; in a folder you may only read it says so and offers Download alone.
A file deleted while its versions are open comes back with the restore, and the message says so.
Versions again turns back to the preview; ← and → keep the versions while they step. Esc over the
Restore question closes the question alone. On a phone the versions fill the screen.

![Drive row 2. Versions](images/design/row-27-versions.png)

![Drive row 2. Versions in dark](images/design/row-27-versions-in-dark.png)

![Drive row 2. Restore](images/design/row-27-restore.png)

![Drive row 2. Restore in dark](images/design/row-27-restore-in-dark.png)

![Drive row 2. Restored](images/design/row-27-restored.png)

![Drive row 2. Restored in dark](images/design/row-27-restored-in-dark.png)

![Drive row 2. A locked file](images/design/row-27-versions-locked.png)

![Drive row 2. A folder you may only read](images/design/row-27-versions-read-only.png)

![Drive row 2. On a phone](images/design/row-27-versions-on-a-phone.png)

### 5. Admin: the drive (was row 30)

The Admin page has a Drive section, loaded as a chunk of its own: the top-level folders with the
groups that open each and whether links outside are allowed from it, New top-level folder and Edit
for each; the folders of people who left, with Take it over; and the files locked now, with Break
the lock. Links outside is kept per folder and takes effect with links (#130). Versions sets how long
versions stay (90 days to 10 years, default a year) and how many each file keeps (50, 100 or 500,
default 100); a rule set from the CLI shows as its own choice. A longer rule saves at once; a
shorter one asks first, since it removes what it no longer keeps at once and for good.

![Drive row 5. Admin](images/design/row-30-admin-the-drive.png)

![Drive row 5. Admin in dark](images/design/row-30-admin-the-drive-in-dark.png)

![Drive row 5. Versions](images/design/row-30-admin-the-drive-versions.png)

![Drive row 5. Versions in dark](images/design/row-30-admin-the-drive-versions-in-dark.png)

![Drive row 5. Locks](images/design/row-30-admin-the-drive-locks.png)

### 7. Drive states (was row 32)

A file someone has open carries their name in the list and in the preview; a conflict copy sits
beside its original with a banner that offers Download both and Delete the copy. A folder closed to
you says so and leads to your own folder; an empty folder asks for files to be dropped; a folder
that did not load offers Try again with the request id.

![Drive row 7. A locked file and a conflict copy](images/design/row-32-drive-states-locked-and-conflict.png)

![Drive row 7. Empty](images/design/row-32-drive-states-empty.png)

![Drive row 7. A folder closed to you](images/design/row-32-drive-states-closed.png)

![Drive row 7. A folder closed to you in dark](images/design/row-32-drive-states-closed-in-dark.png)

![Drive row 7. Not loaded](images/design/row-32-drive-states-error.png)

### 8. Opening a document

A click on a Word, Excel or PowerPoint file asks where to work on it: Edit in the browser, with
whoever is in it now, or Open in Word on this computer, which says what Word asks the first time
(the user name and an app password). "Always open … this way" keeps the answer, which Settings ›
Opening documents changes per kind; Admin › Documents sets the default for everyone and whether
people may choose. The ⋯ menu of a file keeps both ways. The editor page is one slim bar above
Collabora: back, the file and its folder, the saved state, who is in it, Open in Word, Versions and
full screen (F, Esc). A file open in Word opens to read and switches to editing once Word lets go;
a conflict copy beside it is one line. Without the editor in the browser a file opens in Word or
downloads; a Project, Visio, Publisher or Access file opens in its own program. A Word attachment
in a mail is saved to the drive first, in the folder Alma suggests. A phone offers the browser or
Download and remembers the browser per phone.

Left out, marked "Later" on the canvas: a notice when a locked file is free, comparing a conflict
copy side by side, editing an attachment without saving it, and desktop apps on a phone. Share link
in the bar waits for #130. The editor in these pictures is a stand-in for Collabora.

![Drive row 8. The choice](images/design/row-33-opening-a-document-the-choice.png)

![Drive row 8. The choice in dark](images/design/row-33-opening-a-document-the-choice-in-dark.png)

![Drive row 8. Open in Word, the first time](images/design/row-33-opening-a-document-open-in-word.png)

![Drive row 8. The editor page](images/design/row-33-opening-a-document-the-editor.png)

![Drive row 8. The editor page in dark](images/design/row-33-opening-a-document-the-editor-in-dark.png)

![Drive row 8. Full screen](images/design/row-33-opening-a-document-full-screen.png)

![Drive row 8. Open in Word by someone else](images/design/row-33-opening-a-document-locked-in-word.png)

![Drive row 8. Read only while Word has it](images/design/row-33-opening-a-document-read-only.png)

![Drive row 8. A conflict copy](images/design/row-33-opening-a-document-conflict-copy.png)

![Drive row 8. Settings › Opening documents](images/design/row-33-opening-a-document-settings.png)

![Drive row 8. Admin › Documents](images/design/row-33-opening-a-document-admin.png)

![Drive row 8. No editing in the browser](images/design/row-33-opening-a-document-no-editor.png)

![Drive row 8. A type the browser can't edit](images/design/row-33-opening-a-document-cant-edit.png)

![Drive row 8. A mail attachment](images/design/row-33-opening-a-document-mail-attachment.png)

![Drive row 8. On a phone](images/design/row-33-opening-a-document-on-a-phone.png)

![Drive row 8. On a phone in dark](images/design/row-33-opening-a-document-on-a-phone-in-dark.png)

![Drive row 8. The editor on a phone](images/design/row-33-opening-a-document-the-editor-on-a-phone.png)

![Drive row 8. The editor on a phone in dark](images/design/row-33-opening-a-document-the-editor-on-a-phone-in-dark.png)

## Tokens: one source

`tokens.json` in the design system holds every design value: colour, type, spacing, radius,
shadow, easing, duration, transform, size and layout. The web UI code reads it and every other
place derives from it. Code uses a token by name and carries no literal colour, size or curve of
its own.

- `size`: control heights (`control-xs` to `control-l`), avatars (`avatar-xs` to `avatar-xl`),
  icons (`icon-s`, `icon-m`, `icon-l`), `dot`, `badge`, `bar`, the phone tab pill and `hairline`.
- `layout`: column widths and measures, from `sidebar-width` and `content-max` to `measure-body`,
  plus `breakpoint-phone`, which media queries repeat literally.

Each component card names the tokens it uses. `web/src/design/tokens.json` is the design system's
file, copied unchanged, and holds all of these, `scrim` (the veil behind a dialog) included; the
build turns every token into a CSS variable (`--control-m`, `--sidebar-width`, `--scrim`).
Every colour and shadow holds a value per mode, `{"light": "…", "dark": "…"}`; a reference such
as `{ink}` follows its target in both. The build writes the light values on `:root` and the dark
ones under `data-theme="dark"` on the root element and under `prefers-color-scheme: dark` (unless
the person chose light). The class `mode-light` pins the light values, for mail styled by its
sender. `make check` fails when a colour lacks its dark value.
`web/src/design/layout.css` holds only the phone layout: its media query repeats
`breakpoint-phone` as a literal, and the token check fails when the two differ.

## Changing the design later

1. Change the canvas or the design system in Claude Design first, and render every frame you
   touched.
2. A new value goes into `tokens.json`; a new shared part becomes a component card in the design
   system, with its markup and rules.
3. Get the user's approval of the change, then update the code and this page in the same PR.
