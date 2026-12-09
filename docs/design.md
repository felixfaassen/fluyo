# Web mail design

The web mail is designed in Claude Design. Version 1 and the second round (rows 11 to 15) are
approved; build each screen from its frame.

- **Fluyo web mail: flows**, the canvas in Claude Design: every screen as a frame, desktop at 1440
  wide and phone at 390, built from the design system's components.
- **Fluyo Design System** in Claude Design: the tokens, the principles, the voice and one card per
  component with its markup and rules.

Those two are the source and the place to edit. The images on this page are PNG exports of the
canvas rows, rendered headless; export them again when a row changes.

## Screens and issues

The canvas has eighteen numbered rows. Each row maps to the issues that build it.

| Row on the canvas | Issues |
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

## The rows

### 1. Inbox and reading

![Canvas row 1. Inbox and reading](images/design/row-01-inbox-and-reading.png)

### 2. New senders

![Canvas row 2. New senders](images/design/row-02-new-senders.png)

### 3. Shared components

![Canvas row 3. Shared components](images/design/row-03-shared-components.png)

### 4. Updates, Receipts and the reading view

![Canvas row 4. Updates, Receipts and the reading view](images/design/row-04-updates-receipts-and-the-reading-view.png)

The reading view, one moment per frame: an update scrolled past is marked read, `n` jumps to the
next sender, a sender hidden from the reading view with undo, a wide HTML update shown as its text
and an update with no text, the end of the column, nothing to read, and the phone with the next ten
loading.

![Canvas row 4. The reading view](images/design/row-04-the-reading-view.png)

Updates as articles (#71): each update with HTML shows in its sender's own layout at reading width,
with a hero picture when images load. Remote images stay blocked until "Show images from this
sender", which can be undone. A wide newsletter shrinks to fit, a newsletter that is one picture
shows its description while blocked, and "See the original layout" opens it at the width it was
sent. Plain-text mail stays text.

![Canvas row 4. Updates as articles](images/design/row-04-updates-as-articles.png)

Row 16 turns the reading view into a magazine of stories; the column of whole updates above is
where it started.

### 5. A thread and writing

![Canvas row 5. A thread and writing](images/design/row-05-a-thread-and-writing.png)

Writing a new message: New message filled in, an address suggestion, an address that is not one,
a file over the upload limit, sending failed with the message kept, Discard asking first, Drafts
under Find, and New message on a phone. Errors take the `status.error` tokens.

![Canvas row 5. Writing a new message](images/design/row-05-writing-a-new-message.png)

### 6. To reply, Keep and Remind me

![Canvas row 6. To reply, Keep and Remind me](images/design/row-06-to-reply-keep-and-remind-me.png)

### 7. The board

![Canvas row 7. The board](images/design/row-07-the-board.png)

### 8. Files and signatures

![Canvas row 8. Files and signatures](images/design/row-08-files-and-signatures.png)

The states of Files (#17): the list, Files on a phone, a type picked, a search on file names,
senders and what's inside (a file found by a word inside its message says so), no file matching, no files yet, the next page loading at the end of the list, and a file
selected from the keyboard (`j`/`k`, `↵` opens its conversation, `/` searches files). The types
carry no counts and the sender is searched in the same field. On a phone the date joins the
sender and a long name wraps.

![Canvas row 8. The states of Files](images/design/row-08-files-states.png)

Signatures as built (#18), replacing the two first-draft signature frames above: the admin edits one
plain-text template with `{name}`, `{role}`, `{phone}` and `{email}`, with a live preview; each person
fills in their own details; a line with an empty field drops out; New message and the reply field
show the signature under the text, read-only, added once when sent. Desktop and phone.

![Canvas row 8. Signatures](images/design/row-08-signatures.png)

### 9. Empty, loading, error, and the Inbox on a phone

![Canvas row 9. Empty, loading, error, and the Inbox on a phone](images/design/row-09-empty-loading-error-and-the-inbox-on-a-phone.png)

### 10. New components

![Canvas row 10. New components](images/design/row-10-new-components.png)

### 11. Conversations

![Canvas row 11. Conversations](images/design/row-11-conversations.png)

### 12. Archive, delete and move

![Canvas row 12. Archive, delete and move](images/design/row-12-archive-delete-and-move.png)

The piles in the selection bar, on one line on a desktop: the count, then To reply, Keep and
Remind me, then Archive and Delete, then More (⋯) with Mark unread, Move to… and Spam, and Clear at
the right. In a pile's own view the button that takes the selection off it stands in that pile's
place. The Archive and the trash keep Restore and Delete. On a phone each group wraps as a whole and
Clear stays at the right of the first line; `v` opens More on Move to….

![Canvas row 12. The piles in the selection bar](images/design/row-12-the-piles-in-the-selection-bar.png)

### 13. Search

![Canvas row 13. Search](images/design/row-13-search.png)

### 14. The keyboard

![Canvas row 14. The keyboard](images/design/row-14-the-keyboard.png)

### 15. New components and layout tokens

![Canvas row 15. New components and layout tokens](images/design/row-15-new-components-and-layout-tokens.png)

### 16. Updates as a magazine

The reading view of Updates as a magazine (#83): each newsletter split into its stories, the newest
story with a picture as the lead, then Today, Yesterday and Earlier this week in three columns. A
story with a picture shows it above its title; one without is a text card. An unread newsletter's
stories carry a dot. The magazine holds the last seven days; older stories stay in the list.

![Canvas row 16. Updates as a magazine](images/design/row-16-updates-as-a-magazine.png)

An opened story (`/updates/story/<id>`): its title, the sender and the newsletter it came from, its
picture and text, then Read on the sender's site, See the original mail and Hide the sender here,
and More from this newsletter. `j` and `k` go to the next and previous story, `u` back to the
magazine.

![Canvas row 16. An opened story](images/design/row-16-updates-as-a-magazine-an-opened-story.png)

On a phone the magazine is one column, each story a row with its picture small at the right.

![Canvas row 16. On a phone](images/design/row-16-updates-as-a-magazine-on-a-phone.png)

The calm header of Updates and Receipts: the title with one subtitle, then one toolbar with the
view toggle on the left and Search, All keys and Clear all on the right.

![Canvas row 16. The header](images/design/row-16-updates-as-a-magazine-the-header.png)

A sender whose pictures are blocked: their stories show as text cards, with one hint to load them.

![Canvas row 16. Pictures blocked](images/design/row-16-updates-as-a-magazine-pictures-blocked.png)

Plain-text mail is one story in its own words; a newsletter without separate stories shows as its
sender sent it.

![Canvas row 16. Plain text and not split](images/design/row-16-updates-as-a-magazine-plain-text-and-not-split.png)

![Canvas row 16. Empty and loading](images/design/row-16-updates-as-a-magazine-empty-and-loading.png)

How Fluyo finds the stories: by the newsletter's headings, by repeated cards with a picture, a title
and a link, and by repeated table sections; the header and the footer stay out.

![Canvas row 16. How stories are found](images/design/row-16-updates-as-a-magazine-how-stories-are-found.png)

### 17. HTML signatures

The admin builds one HTML signature for everyone (#80), on the HTML tab next to Plain text: a logo,
the house colour, lines with fields and links, or HTML code. The preview renders it as Fluyo sends
it, for the admin or any person under As, and as the recipient's mail app shows it. Mail goes out as
HTML and plain text: text-only mail apps get the plain signature. Compose stays plain text.

![Canvas row 17. HTML signatures](images/design/row-17-html-signatures.png)

HTML code mode: fields and `{logo}` fill in, and a quiet note says what Fluyo leaves out when it
saves, such as a script or an outside font.

![Canvas row 17. HTML code](images/design/row-17-html-signatures-html-code.png)

No HTML signature yet: mail carries the plain one, and the admin starts from its lines or from empty.

![Canvas row 17. No HTML yet](images/design/row-17-html-signatures-no-html-yet.png)

A logo over 1 MB (200 KB in the frame), or an SVG, is not added; the editor says why and keeps the current logo.

![Canvas row 17. Logo too large](images/design/row-17-html-signatures-logo-too-large.png)

![Canvas row 17. Logo of the wrong type](images/design/row-17-html-signatures-logo-wrong-type.png)

An empty field takes its dot or comma with it; a line whose fields are all empty is left out.

![Canvas row 17. An empty field](images/design/row-17-html-signatures-empty-field.png)

New message and the reply field show the rendered signature read-only, added once when sent.

![Canvas row 17. New message](images/design/row-17-html-signatures-new-message.png)

![Canvas row 17. Reply](images/design/row-17-html-signatures-reply.png)

Your signature: Copy for another mail app (the rendered signature) and Copy the HTML code, for
Outlook, Apple Mail and Thunderbird.

![Canvas row 17. Copy for another mail app](images/design/row-17-html-signatures-copy-for-another-mail-app.png)

![Canvas row 17. On a phone](images/design/row-17-html-signatures-on-a-phone.png)

The decisions the row put to the user: compose stays plain text, and an empty field takes its
separator with it.

![Canvas row 17. Open decisions](images/design/row-17-html-signatures-open-decisions.png)

### 18. Dark mode

Fluyo has a light and a dark mode. System is the default: Fluyo follows the device setting, and
changes with it live. The appearance switch, the contrast icon at the top right of every page (in
the phone header, between Search and your avatar), opens a menu with Light, Dark and System; a
check marks the one in use. The choice is kept on the device (`localStorage`, key
`fluyo-appearance`) and `web/public/theme.js` applies it before the first paint, so a page never
shows the wrong mode first. The status line inverts: dark in light mode, light in dark mode.

Mail styled by its sender, the HTML reading frame, keeps the sender's own colours on a light
surface in both modes, so newsletters stay readable. HTML signatures show the same way.

![Canvas row 18. Inbox in dark](images/design/row-18-dark-mode-inbox.png)

![Canvas row 18. A conversation in dark](images/design/row-18-dark-mode-conversation.png)

![Canvas row 18. New senders in dark](images/design/row-18-dark-mode-new-senders.png)

![Canvas row 18. Updates in dark](images/design/row-18-dark-mode-updates.png)

![Canvas row 18. The Inbox on a phone in dark](images/design/row-18-dark-mode-inbox-on-a-phone.png)

![Canvas row 18. The appearance switch](images/design/row-18-dark-mode-the-switch.png)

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
