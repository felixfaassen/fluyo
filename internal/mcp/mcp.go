// Package mcp serves the Fluyo API's mail, triage, calendar, contact and drive operations as MCP tools at /mcp. A tool
// call is an in-process request to the API with the caller's own token, so it is authenticated,
// grant-checked and audited exactly like any other client's call, as client mcp.
package mcp

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/felixfaassen/fluyo/internal/jmap"
	"github.com/felixfaassen/fluyo/internal/server"
)

// tool is one MCP tool over one API operation, or two for a pile: ops[0] when on is true
// (the default), ops[1] when false.
type tool struct {
	name, desc string
	ops        []string
	readOnly   bool
	conflict   string // the instruction for a 409; empty: the generic failure
}

const streams = "Streams: inbox (Inbox), newsenders (New senders: first mail from senders the user has not decided on), " +
	"updates (Updates), receipts (Receipts), toreply (To reply), keep (Keep), remind (Remind me: out of the Inbox until remindAt), " +
	"archive (the Archive folder) and trash (the trash)."

var tools = []tool{
	{name: "list_stream", ops: []string{"list-stream"}, readOnly: true, desc: "List the newest conversations in one of the user's streams: " +
		"one item per conversation, its newest message there, with count and participants. " +
		streams + " Use it to see what came in; each item's id is what read_message, reply, to_reply and keep take, " +
		"its threadId what read_thread takes. by message lists every message on its own. Page with offset and limit. " +
		"Listing by conversation may apply the user's follow rules (at most once a minute): a new message ends a reminder and joins To reply or Keep."},
	{name: "search", ops: []string{"search"}, readOnly: true, desc: "Search all of the user's mail by words in the subject, text, " +
		"attachment names and senders, newest first: every stream, pile, the Archive, the trash, Sent and the folders; Junk only with in spam. " +
		"Narrow it with from (a sender), hasAttachment and in (a stream, a pile, archive, trash, spam, sent or a folder name), " +
		"or type them in q as from:ruben, has:attachment, in:archive. The last word of q also matches the start of a word " +
		"(pak finds Pakhuis); a space after it or quotes around it search it whole. One item per conversation, its newest matching message, " +
		"with in (where it is), piles and matches (attachment names holding a searched word); by message lists every message. " +
		"Each item's id is what read_message takes, its threadId what read_thread takes."},
	{name: "read_message", ops: []string{"read-message"}, readOnly: true, desc: "Read one message: headers, text body, " +
		"attachment names and the streams it is in. Take the id from list_stream or search."},
	{name: "read_thread", ops: []string{"read-thread"}, readOnly: true, desc: "Read a whole conversation, oldest first: " +
		"every message with headers and text body, the user's own sent replies included. Take the id from the threadId " +
		"field of a message in list_stream, search or read_message."},
	{name: "read_updates", ops: []string{"read-updates"}, readOnly: true, desc: "Read the user's Updates (newsletters and notifications) " +
		"message by message, newest first, each with its whole body as text, to summarise what came in. Senders the user hid from the " +
		"reading view are left out. Page with offset and limit (10 by default). Reading does not mark anything read; mark_read does."},
	{name: "list_stories", ops: []string{"list-stories"}, readOnly: true, desc: "List the stories in the user's Updates, newest " +
		"newsletter first: each newsletter split into its stories by its headings, with a title, a lead (the first paragraph), " +
		"the sender, a link and its site. Use it to see what the newsletters are about; read_stories gives a newsletter's stories " +
		"whole, by its messageId. Senders the user hid from the reading view are left out. Page with offset and limit, counted in stories."},
	{name: "read_stories", ops: []string{"read-stories"}, readOnly: true, desc: "Read every story of one newsletter with its text " +
		"as HTML. Take the id from the messageId of a story in list_stories. Reading does not mark anything read; mark_read does."},
	{name: "mark_read", ops: []string{"mark-read"}, desc: "Mark the given updates read, each message alone. Only when the user asked for it. " +
		"Returns an undo list. Take the ids from read_updates."},
	{name: "list_hidden", ops: []string{"list-hidden"}, readOnly: true, desc: "List the senders the user hid from the reading view of Updates."},
	{name: "hide_sender", ops: []string{"hide-sender", "show-sender"}, desc: "Hide a sender, or @ and a domain, from the reading view of " +
		"Updates (on true, the default) or show them again (on false). Their mail stays in Updates either way. Only when the user asked for it."},
	{name: "seen", ops: []string{"put-seen", "delete-seen"}, desc: "Mark the whole conversation of a message as seen (on true, the default) or " +
		"the message alone as unseen (on false). Take the id from list_stream or search."},
	{name: "list_files", ops: []string{"list-files"}, readOnly: true, desc: "List the files people sent the user, newest first: every attachment " +
		"with its name, kind, size, sender, date, messageId and threadId, from every place but the trash, Junk and Drafts. q finds a part of a " +
		"file's name, a sender, or words inside the files of a message (PDF and Office files; such a hit lists every file of that message, " +
		"marked inside). kind keeps one kind: image, pdf, sheet, doc or other. A page with q or kind reads a bounded part of the mail, so it " +
		"may hold few files or none and still have next: call again with cursor set to next until next is absent. " +
		"Read the message a file came with by its messageId with read_message, its conversation by threadId with read_thread."},
	{name: "send_message", ops: []string{"send-message"}, desc: "Send a new mail from the user's own address. " +
		"Only send what the user asked for; to answer a message use reply instead. Bcc goes in the envelope only. " +
		"attachments resends files of a message by the blobIds read_message lists; with draft set, that draft leaves Drafts once sent."},
	{name: "list_drafts", ops: []string{"list-drafts"}, readOnly: true, desc: "List the user's drafts, newest first: messages started " +
		"in Fluyo or any other mail app and not sent yet."},
	{name: "read_draft", ops: []string{"read-draft"}, readOnly: true, desc: "Open one draft whole: recipients, Bcc, subject, text and " +
		"attachments. Take the id from list_drafts."},
	{name: "delete_draft", ops: []string{"delete-draft"}, desc: "Discard a draft for good, in every mail app. Only when the user asked " +
		"for it. Take the id from list_drafts."},
	{name: "reply", ops: []string{"reply"}, desc: "Reply to a message, in its thread. To defaults to the original's Reply-To " +
		"or From, the subject to Re: and the original subject; with all true it goes to everyone in the conversation. " +
		"Take the id from list_stream or search."},
	{name: "decide_sender", ops: []string{"decide-sender"}, desc: "Decide on a sender waiting in New senders: in (Inbox), " +
		"updates (Updates), receipts (Receipts) or block (their mail goes to the trash). Applies to the mail waiting and to " +
		"what they send later. Take the address from the from field of a message in newsenders. A sender of @ and a domain (@example.com) " +
		"decides for anyone at that domain; an address with its own decision keeps it."},
	{name: "move_sender", ops: []string{"move-sender"}, desc: "Change the stream a sender's mail goes to: inbox, updates or " +
		"receipts. Applies to new mail and to their mail already in a stream. Takes an address or @ and a domain."},
	{name: "undecide_sender", ops: []string{"undecide-sender"}, desc: "Undo the decision on a sender: their next mail waits in " +
		"New senders again, and so does their mail in the Inbox, Updates and Receipts. Takes an address or @ and a domain. " +
		"Use it when the user changes their mind " +
		"right after decide_sender."},
	{name: "clear_stream", ops: []string{"clear-stream"}, desc: "Clear Updates or Receipts: every message moves to the Archive " +
		"folder, where search still finds it. Returns the ids; keep them, restore_stream with those ids undoes it. " +
		"Only clear when the user asked for it."},
	{name: "restore_stream", ops: []string{"restore-stream"}, desc: "Undo clear_stream: move the given message ids from the " +
		"Archive folder back into Updates or Receipts. Ids not in the Archive folder are skipped and returned."},
	{name: "to_reply", ops: []string{"put-to-reply", "delete-to-reply"}, desc: "Put the conversations of the given message ids on the user's To reply pile " +
		"(on true, the default) or take them off (on false). They stay in their stream; a new message in one joins To reply. Take the ids from list_stream or search. " +
		"Returns results per id and an undo list."},
	{name: "keep", ops: []string{"put-keep", "delete-keep"}, desc: "Put the conversations of the given message ids on the user's Keep pile, for things to " +
		"keep at hand (on true, the default), or take them off (on false). They stay in their stream; a new message in one joins Keep. " +
		"Take the ids from list_stream or search. Returns results per id and an undo list."},
	{name: "remind", ops: []string{"put-remind", "delete-remind"}, desc: "Remind the user of conversations later: with on true " +
		"(the default) and at (an RFC 3339 time in the future), the conversations of the given message ids leave the Inbox for Remind me and each comes back to the " +
		"top of the Inbox, unread, at that time or when a new message arrives in it; its newest message gets a new id. " +
		"With on false the reminders are cancelled and the conversations are back in the Inbox now. Only set a reminder the user asked for. Take the ids from list_stream or search. " +
		"Returns results per id and an undo list. " +
		"The user's first reminder is set in the web app; before that this tool answers that it must be."},
	{name: "forward", ops: []string{"forward"}, desc: "Forward a message to someone: the user's text, then the original quoted under its " +
		"headers, with its attachments. Only forward what the user asked to; take the id from list_stream, search or read_thread."},
	{name: "archive", ops: []string{"archive"}, desc: manageDesc("Archive the conversations of the given message ids: out of every stream and pile, into the Archive folder, where search still finds them.")},
	{name: "delete", ops: []string{"delete"}, desc: manageDesc("Delete the conversations of the given message ids: they move to the trash, until the user empties it.")},
	{name: "mark_spam", ops: []string{"spam"}, desc: manageDesc("Mark the conversations of the given message ids as spam: they move to the Junk folder.")},
	{name: "mark_unread", ops: []string{"mark-unread"}, desc: manageDesc("Mark the conversations of the given message ids unread.")},
	{name: "move", ops: []string{"move"}, desc: manageDesc("Move the conversations of the given message ids to a folder; take the folder id from list_folders.")},
	{name: "restore", ops: []string{"restore"}, desc: manageDesc("Bring conversations back from the Archive, the trash or Junk to the sender's stream; take the ids from list_stream with archive or trash.")},
	{name: "undo", ops: []string{"undo"}, desc: "Undo archive, delete, mark_spam, mark_unread, move, restore, to_reply, keep, remind, delete_message or unread_from: pass the undo list it returned."},
	{name: "delete_message", ops: []string{"delete-message"}, desc: "Delete one message, not its whole conversation: it moves to the trash. Returns an undo list. " +
		"Take the id from read_thread."},
	{name: "unread_from", ops: []string{"unread-from"}, desc: "Mark a message and every later message of its conversation unread. Returns an undo list. Take the id from read_thread."},
	{name: "list_folders", ops: []string{"list-folders"}, readOnly: true, desc: "List the user's folders: the Inbox, the Archive, the trash, Junk and the folders they made in any mail app. " +
		"Each id is what list_folder and move take."},
	{name: "list_folder", ops: []string{"list-folder"}, readOnly: true, desc: "List a folder from list_folders by conversation, newest first, like list_stream."},
	{name: "empty_trash", ops: []string{"empty-trash"}, desc: "Delete every message in the trash for good. There is no undo: only call it when the user " +
		"asked to empty the trash in so many words, and say how many messages went."},
	{name: "list_calendars", ops: []string{"list-calendars"}, readOnly: true, desc: "List the user's calendars and those colleagues shared " +
		"with them, with owner and whether they may change it. Each id is what list_events and create_event take as calendar."},
	{name: "list_events", ops: []string{"list-events"}, readOnly: true, desc: "List the events between after and before (RFC 3339) in every " +
		"calendar the user can read, or one calendar, by start, with attendees and their answers. A colleague's private event comes back as " +
		"busy time only, without title. Each id is what read_event, update_event, delete_event and respond_event take."},
	{name: "read_event", ops: []string{"read-event"}, readOnly: true, desc: "Read one event by the id list_events gave."},
	{name: "count_invitations", ops: []string{"count-invitations"}, readOnly: true, desc: "Count the invitations the user has not " +
		"answered yet: events in their own calendar that have not ended, organized by someone else, without Going, Maybe or No. A " +
		"recurring event counts once. It looks at the user's next 500 events by start; invitations past those are not counted. Use it when triaging; list_events shows which events they are (the user's status needs-action), " +
		"respond_event answers one."},
	{name: "find_free_time", ops: []string{"find-free-time"}, readOnly: true, desc: "Find when the user and colleagues on this instance are " +
		"all free, in one call: give their addresses (search_contacts finds an address by name), the period, and the meeting length in minutes. " +
		"Returns the free periods within the working day (09:00 to 17:00, Monday to Friday, Europe/Amsterdam unless given) and each person's " +
		"busy time. Use it before create_event to pick a time."},
	{name: "create_event", ops: []string{"create-event"}, desc: "Create an event in the user's calendar. Every attendee gets an invitation " +
		"by mail, so only invite whom the user asked for, at a time they agreed to or find_free_time showed free. private true makes it busy " +
		"time only for colleagues. Times are RFC 3339; timeZone defaults to Europe/Amsterdam."},
	{name: "update_event", ops: []string{"update-event"}, desc: "Change or move an event the user organizes: a new start without an end " +
		"keeps its length. The attendees get the update by mail; when the time changes they are asked to answer again. addAttendees invites " +
		"more people, removeAttendees cancels for them. Only change what the user asked for."},
	{name: "delete_event", ops: []string{"delete-event"}, desc: "Delete an event; for one the user organizes every attendee gets a cancellation. " +
		"Only when the user asked for it."},
	{name: "respond_event", ops: []string{"respond-event"}, desc: "Answer an invitation in the user's calendar: accepted, declined or tentative. " +
		"The organizer gets the answer. Only answer as the user said."},
	{name: "booking_page", ops: []string{"get-settings-booking"}, readOnly: true, desc: "Read the user's booking page: its link (also " +
		"under their signature), the hours and meeting lengths it offers, the buffers, the shortest notice and how far ahead. Share the link " +
		"when someone should pick a time themselves."},
	{name: "set_booking_page", ops: []string{"put-settings-booking"}, desc: "Change the user's booking page; it replaces every setting, so " +
		"read booking_page first and send it back with only what the user asked to change. Turning the page on the first time is done in the web app."},
	{name: "list_booking_slots", ops: []string{"list-booking-slots"}, readOnly: true, desc: "List the free times the user's booking page " +
		"offers, for one of its meeting lengths in minutes, as a visitor would see them. Use it to offer times to someone in a mail."},
	{name: "book_slot", ops: []string{"create-booking"}, desc: "Book a time on the user's booking page for someone who picked it, by the " +
		"page's rules: it lands in the user's calendar and the person gets an invitation by mail. Only book a time the person chose, with " +
		"their name and address. Take the start from list_booking_slots.",
		conflict: "That time is no longer free on the user's booking page. Call list_booking_slots and offer the person another time; do not book one they did not pick."},
	{name: "offer_times", ops: []string{"offer-times"}, desc: "Offer a few fixed times (up to 12, each 15, 30, 45 or 60 minutes) in a " +
		"mail you write for the user: returns text with one link per time. Put that text in the mail's text as it is, then send the mail " +
		"with send_message or reply; the recipient books one time with one click, it lands in both calendars and the other times are " +
		"released. Pick times when the user is free (find_free_time) and only times the user agreed to. The times hold nothing in the " +
		"calendar until someone books. Pass the mail's subject and the recipient as guest."},
	{name: "read_offer", ops: []string{"read-offer"}, readOnly: true, desc: "Read an offer of times the user made, by the link " +
		"offer_times gave: its text, and the time booked once the recipient booked one."},
	{name: "list_bookings", ops: []string{"list-bookings"}, readOnly: true, desc: "List what was booked through the user's booking page, " +
		"by the page, the API or an agent: coming bookings and those of the last 30 days."},
	{name: "booking_policy", ops: []string{"get-admin-booking"}, readOnly: true, desc: "Read the booking policy for everyone in the " +
		"user's organisation: whether booking links are allowed, the longest window in days, the shortest notice in minutes and whether " +
		"outside agents may book through the API. Only an admin may; for anyone else it fails."},
	{name: "set_booking_policy", ops: []string{"set-admin-booking"}, desc: "Change the booking policy for everyone in the user's " +
		"organisation; it applies at once to every booking page and offer of times. It replaces the whole policy, so read booking_policy " +
		"first and send it back with only what the user asked to change. Only an admin may, and only when the user asked for it."},
	{name: "list_rooms", ops: []string{"list-rooms"}, readOnly: true, desc: "List the rooms the user can book, by name, with their " +
		"addresses. Book a room by inviting its address with create_event or update_event: the room accepts a free time and declines a " +
		"clash by itself, and its answer shows on the event. find_free_time with its address shows when it is free."},
	{name: "org_calendar", ops: []string{"get-admin-calendar"}, readOnly: true, desc: "Read the calendar settings for everyone in the " +
		"user's organisation: what colleagues see of each other's default calendar (details or busy), how many people have that " +
		"setting and how many are at the share limit, the organisation's calendars and the rooms. Only an admin may; for anyone else it fails."},
	{name: "set_org_calendar", ops: []string{"set-admin-calendar"}, desc: "Set what colleagues in the user's organisation see of each " +
		"other's default calendar: details (titles, times and places) or busy (only free and busy). Each person's calendar follows when " +
		"they next open the web app. Only an admin may, and only when the user asked for it."},
	{name: "create_shared_calendar", ops: []string{"create-shared-calendar"}, desc: "Make a calendar of the organisation that everyone " +
		"reads and only the admins change, such as office closures or team holidays. Add events to it with create_event and its id as " +
		"calendar. Only an admin may, and only when the user asked for it."},
	{name: "share_org_calendar", ops: []string{"set-shared-calendar"}, desc: "Share one of the organisation's calendars with everyone " +
		"(shared true), or keep it for the admins only (shared false). Take the id from org_calendar. Only an admin may, and only when " +
		"the user asked for it."},
	{name: "booking_page_style", ops: []string{"get-settings-booking-style"}, readOnly: true, desc: "Read the user's own style sheet for " +
		"their booking page and offers of times, whether their organisation lets them add one, the organisation's sheet it goes on top of, " +
		"and the outside domains pictures and fonts may come from."},
	{name: "set_booking_page_style", ops: []string{"put-settings-booking-style"}, desc: "Replace the user's own style sheet for their " +
		"booking page and offers of times (CSS, at most 64 KB; empty removes it). It loads after the organisation's. No @import or name fluyo-pin; url() only " +
		"to a data: URL or https on an allowed domain. The page's stable class names are in docs/booking-style.md. Only when the user asked for it."},
	{name: "org_booking_style", ops: []string{"get-admin-booking-style"}, readOnly: true, desc: "Read the look of the public booking " +
		"pages for everyone in the user's organisation: its style sheet, whether people may add their own, and the outside domains " +
		"pictures and fonts may come from. Only an admin may; for anyone else it fails."},
	{name: "set_org_booking_style", ops: []string{"set-admin-booking-style"}, desc: "Change the look of the public booking pages for " +
		"everyone in the user's organisation; it replaces the whole style, so read org_booking_style first and send it back with only " +
		"what the user asked to change. Same CSS rules as set_booking_page_style. Only an admin may, and only when the user asked for it."},
	{name: "list_drive", ops: []string{"list-drive"}, readOnly: true, desc: "List one folder of the organisation's drive: its files and " +
		"folders with size and last change. path / lists the top-level folders the user may open and People, which holds the user's own " +
		"folder as People/<their account name>. Take a folder's path from an earlier listing or from search_drive."},
	{name: "search_drive", ops: []string{"search-drive"}, readOnly: true, desc: "Find files and folders in the drive whose name holds q, " +
		"case ignored, in the folders the user may open. Returns paths; list_drive lists a folder, drive_versions a file's history."},
	{name: "drive_versions", ops: []string{"list-drive-versions"}, readOnly: true, desc: "List the saved versions of one file in the drive, " +
		"oldest first, with size, time and who saved each (by; absent for a version kept before the drive noted it), and in keep the " +
		"admin's rule for how long versions stay (days, and max per file). Take the path from list_drive or search_drive. A deleted " +
		"file's versions stay listed under its path."},
	{name: "restore_drive_version", ops: []string{"restore-drive-version"}, desc: "Put one version of a file in the drive back as its " +
		"content, by the id drive_versions gave. The restore is a new version and every version stays, so it can be undone the same way; " +
		"a deleted file comes back. A file someone has open and locked is refused: say so, and do not retry. Only when the user asked " +
		"for that file and that version."},
	{name: "drive_retention", ops: []string{"get-drive-retention"}, readOnly: true, desc: "Read how long the drive keeps versions: " +
		"the days and the most per file. Only an admin may; for anyone else it fails, and drive_versions gives the same rule in keep."},
	{name: "org_documents", ops: []string{"get-admin-documents"}, readOnly: true, desc: "Read where Word, Excel and PowerPoint " +
		"files open for everyone in the user's organisation: per kind ask, browser (the editor in the browser) or desktop, whether " +
		"people may choose for themselves and how many did, and whether the instance has the editor in the browser. Only an admin " +
		"may; for anyone else it fails."},
	{name: "set_org_documents", ops: []string{"set-admin-documents"}, desc: "Set where Word, Excel and PowerPoint files open for " +
		"everyone in the user's organisation, and whether people may choose for themselves. It replaces all of it, so read " +
		"org_documents first and send it back with only what the user asked to change. Only an admin may, and only when the user " +
		"asked for it."},
	{name: "set_drive_retention", ops: []string{"set-drive-retention"}, desc: "Set how long the drive keeps versions, for everyone in " +
		"the user's organisation: days (1 to 3650) and max per file (1 to 10000). Versions the new rule no longer keeps are removed for " +
		"good at once, so read drive_retention first and tell the user what goes. Only an admin may, and only when the user asked for it."},
	{name: "drive_folders", ops: []string{"list-drive-folders"}, readOnly: true, desc: "List the drive's top-level folders and the groups " +
		"that open each, with read or write access. Only an admin may; for anyone else it fails."},
	{name: "set_drive_folder", ops: []string{"put-drive-folder"}, desc: "Create a top-level folder of the drive, or replace the groups that " +
		"open it: each group by its mail address in the directory, with read or write access. It replaces every group the folder had, so read " +
		"drive_folders first and send the whole list. Fluyo does not change who is in a group; that is done in the mail server. Only an admin " +
		"may, and only when the user asked for it."},
	{name: "delete_drive_folder", ops: []string{"delete-drive-folder"}, desc: "Remove an empty top-level folder of the drive. A folder with " +
		"anything in it is refused. Only an admin may, and only when the user asked for it."},
	{name: "drive_locks", ops: []string{"list-drive-locks"}, readOnly: true, desc: "List the locks programs hold on files and folders " +
		"in the drive, with who holds each and until when. Only an admin may; for anyone else it fails."},
	{name: "break_drive_lock", ops: []string{"break-drive-lock"}, desc: "Break every lock on exactly one path of the drive, whoever holds it, " +
		"for a lock its holder cannot release. Take the path from drive_locks. Only an admin may, and only when the user asked for it."},
	{name: "hand_over_drive_folder", ops: []string{"hand-over-drive-folder"}, desc: "Pass the own folder of a person who left, People/<name>, " +
		"to the user: from then on only the user opens it, and the person no longer does. Only an admin may, and only when the user asked for it " +
		"for that person."},
	{name: "drive_leavers", ops: []string{"list-drive-handed-over"}, readOnly: true, desc: "List the own folders of people who left that " +
		"were handed over, People/<name> (left <date>), with who owns each now and how much each holds. Only an admin may."},
	{name: "search_contacts", ops: []string{"list-contacts"}, readOnly: true, desc: "Find the user's contacts by words in their name, address, " +
		"phone or organization, by name; without q, list them all. Use it to turn a name into an address."},
	{name: "read_contact", ops: []string{"read-contact"}, readOnly: true, desc: "Read one contact by the id search_contacts gave."},
	{name: "add_contact", ops: []string{"create-contact"}, desc: "Add a contact to the user's address book. Only when the user asked for it."},
	{name: "edit_contact", ops: []string{"update-contact"}, desc: "Change a contact; fields left out stay, a list given replaces the old one. " +
		"Only when the user asked for it."},
}

// lister names the tool whose result holds the ids tool takes.
func lister(tool string) string {
	switch {
	case strings.Contains(tool, "event"):
		return "list_events"
	case strings.Contains(tool, "contact"):
		return "search_contacts"
	case strings.Contains(tool, "drive"):
		return "list_drive or search_drive"
	}
	return "list_stream or search"
}

// manageDesc completes the description of a tool that acts on whole conversations.
func manageDesc(what string) string {
	return what + " The user's own replies stay in Sent. Only do this when the user asked for it. Returns results per id and an undo list: keep it, undo with it puts everything back."
}

// Config is what /mcp runs on.
type Config struct {
	API     huma.API     // the API, for its OpenAPI document
	Handler http.Handler // the API's handler, which every tool call goes through
	Who     server.Who
	Enabled func(person string) bool // whether the person switched MCP on
	Version string
}

// Handler returns the /mcp endpoint: Streamable HTTP, stateless, with a Stalwart access token
// as the bearer.
func Handler(c Config) (http.Handler, error) {
	defs, err := build(c.API)
	if err != nil {
		return nil, err
	}
	s := sdk.NewServer(&sdk.Implementation{Name: "fluyo", Version: c.Version}, nil)
	for _, d := range defs {
		s.AddTool(d.tool, c.call(d))
	}
	h := sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return s },
		&sdk.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tok, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok || strings.TrimSpace(tok) == "" {
			w.Header().Set("WWW-Authenticate", "Bearer")
			http.Error(w, "missing bearer token: sign in with `fluyo mcp login`", http.StatusUnauthorized)
			return
		}
		id, err := c.Who(r.Context(), tok)
		switch {
		case errors.Is(err, jmap.ErrUnauthorized):
			w.Header().Set("WWW-Authenticate", "Bearer")
			http.Error(w, "access token rejected: sign in again with `fluyo mcp login`", http.StatusUnauthorized)
			return
		case err != nil:
			slog.Error("mcp: resolving a token", "err", err)
			http.Error(w, "mail server error", http.StatusBadGateway)
			return
		case !c.Enabled(id.User):
			http.Error(w, "MCP is off for "+id.User+"; switch it on with `fluyo mcp enable`", http.StatusForbidden)
			return
		}
		h.ServeHTTP(w, r)
	}), nil
}

// def is a tool with the API operations it calls.
type def struct {
	tool *sdk.Tool
	spec tool
	ops  []op
}

// op is the part of an API operation a tool call needs to build the request.
type op struct {
	id, method, path string
	query, body      map[string]bool
}

// build derives each tool's input schema from the API's OpenAPI document, so the tools take
// the API's own names, enums and limits.
func build(api huma.API) ([]def, error) {
	b, err := json.Marshal(api.OpenAPI())
	if err != nil {
		return nil, err
	}
	var doc struct {
		Paths      map[string]map[string]operation
		Components struct{ Schemas map[string]any }
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		return nil, err
	}
	byID := map[string]op{}
	schemas := map[string]map[string]any{}
	for path, methods := range doc.Paths {
		for method, o := range methods {
			x := op{id: o.OperationID, method: strings.ToUpper(method), path: path, query: map[string]bool{}, body: map[string]bool{}}
			props, required := map[string]any{}, []string{}
			for _, p := range o.Parameters {
				if p.In != "path" && p.In != "query" {
					continue
				}
				s := inline(p.Schema, doc.Components.Schemas)
				if p.Description != "" {
					s["description"] = p.Description
				}
				props[p.Name] = s
				if p.In == "query" {
					x.query[p.Name] = true
				}
				if p.Required {
					required = append(required, p.Name)
				}
			}
			if o.RequestBody != nil {
				body := inline(o.RequestBody.Content["application/json"].Schema, doc.Components.Schemas)
				bp, _ := body["properties"].(map[string]any)
				for k, v := range bp {
					props[k] = v
					x.body[k] = true
				}
				required = append(required, asList(body["required"])...)
			}
			byID[x.id] = x
			schemas[x.id] = map[string]any{"type": "object", "properties": props, "required": required, "additionalProperties": false}
		}
	}
	out := make([]def, 0, len(tools))
	for _, t := range tools {
		d := def{spec: t}
		for _, id := range t.ops {
			x, ok := byID[id]
			if !ok {
				return nil, fmt.Errorf("mcp: tool %s names unknown operation %s", t.name, id)
			}
			d.ops = append(d.ops, x)
		}
		schema := schemas[t.ops[0]]
		if len(t.ops) == 2 {
			// A field only the first operation takes (remind's at) is required only when on is true.
			var both []string
			for _, r := range schema["required"].([]string) {
				if slices.Contains(schemas[t.ops[1]]["required"].([]string), r) {
					both = append(both, r)
				}
			}
			schema["required"] = both
			schema["properties"].(map[string]any)["on"] = map[string]any{"type": "boolean", "default": true,
				"description": "true (the default) does what the tool's description names first, false undoes it; the description says which is which"}
		}
		d.tool = &sdk.Tool{Name: t.name, Description: t.desc, InputSchema: schema,
			Annotations: &sdk.ToolAnnotations{ReadOnlyHint: t.readOnly}}
		out = append(out, d)
	}
	return out, nil
}

type operation struct {
	OperationID string   `json:"operationId"`
	Tags        []string `json:"tags"`
	Parameters  []struct {
		Name, In, Description string
		Required              bool
		Schema                any
	}
	RequestBody *struct {
		Content map[string]struct{ Schema any }
	} `json:"requestBody"`
}

// inline returns a copy of schema with every $ref to #/components/schemas replaced by the schema it names.
func inline(schema any, components map[string]any) map[string]any {
	var walk func(v any) any
	walk = func(v any) any {
		switch x := v.(type) {
		case map[string]any:
			if ref, ok := x["$ref"].(string); ok {
				return walk(components[strings.TrimPrefix(ref, "#/components/schemas/")])
			}
			out := map[string]any{}
			for k, c := range x {
				out[k] = walk(c)
			}
			return out
		case []any:
			out := make([]any, len(x))
			for i, c := range x {
				out[i] = walk(c)
			}
			return out
		}
		return v
	}
	m, _ := walk(schema).(map[string]any)
	if m == nil {
		m = map[string]any{}
	}
	return m
}

func asList(v any) []string {
	var out []string
	l, _ := v.([]any)
	for _, s := range l {
		if s, ok := s.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// call is the handler of one tool: it sends the arguments to the API as the caller and turns
// the answer into a tool result. A failure becomes an instruction for the model; the detail
// goes to the server log under a request id the instruction names.
func (c Config) call(d def) sdk.ToolHandler {
	return func(ctx context.Context, req *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
		rid := requestID()
		args := map[string]any{}
		if len(req.Params.Arguments) > 0 && json.Unmarshal(req.Params.Arguments, &args) != nil {
			return instruction("The arguments are not a JSON object. Call %s again with the arguments its schema lists.", d.spec.name), nil
		}
		x := d.ops[0]
		if on, ok := args["on"].(bool); ok && len(d.ops) == 2 {
			if !on {
				x = d.ops[1]
				for k := range args {
					if d.ops[0].body[k] && !x.body[k] {
						delete(args, k) // remind's at, which cancelling does not need
					}
				}
			}
			delete(args, "on")
		}
		path := x.path
		q := url.Values{}
		body := map[string]any{}
		for k, v := range args {
			switch {
			case strings.Contains(path, "{"+k+"}"):
				path = strings.ReplaceAll(path, "{"+k+"}", url.PathEscape(fmt.Sprint(v)))
			case x.query[k]:
				q.Set(k, fmt.Sprint(v))
			case x.body[k]:
				body[k] = v
			default:
				return instruction("%s takes no argument %q. Call it again with only the arguments its schema lists.", d.spec.name, k), nil
			}
		}
		if strings.Contains(path, "{") {
			return instruction("%s needs an id. Call %s first and use an id from its result.", d.spec.name, lister(d.spec.name)), nil
		}
		if len(q) > 0 {
			path += "?" + q.Encode()
		}
		var r *http.Request
		if len(x.body) > 0 {
			b, _ := json.Marshal(body)
			r = httptest.NewRequestWithContext(server.WithRequestID(ctx, rid), x.method, path, strings.NewReader(string(b)))
			r.Header.Set("Content-Type", "application/json")
		} else {
			r = httptest.NewRequestWithContext(server.WithRequestID(ctx, rid), x.method, path, nil)
		}
		var hdr http.Header
		if req.Extra != nil {
			hdr = req.Extra.Header
		}
		for _, k := range []string{"Authorization", server.HeaderAgent, server.HeaderInstruction} {
			if v := hdr.Get(k); v != "" {
				r.Header.Set(k, v)
			}
		}
		r.Header.Set(server.HeaderClient, "mcp")
		rec := httptest.NewRecorder()
		c.Handler.ServeHTTP(rec, r)
		if rec.Code < 300 {
			text := rec.Body.String()
			if text == "" {
				text = "Done."
			}
			return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: text}}}, nil
		}
		level := slog.LevelWarn
		if rec.Code >= 500 {
			level = slog.LevelError
		}
		slog.Log(ctx, level, "mcp tool failed", "request_id", rid, "tool", d.spec.name, "operation", x.id,
			"status", rec.Code, "body", rec.Body.String())
		return failure(d.spec, rid, rec, args), nil
	}
}

// failure is the instruction for a failed API call; it never carries the API's own text.
func failure(t tool, rid string, rec *httptest.ResponseRecorder, args map[string]any) *sdk.CallToolResult {
	name := t.name
	switch rec.Code {
	case http.StatusConflict:
		if t.conflict != "" {
			return instruction("%s", t.conflict)
		}
	case http.StatusUnauthorized:
		return instruction("Fluyo did not accept the sign-in (request id %s). Tell the user to sign in again with `fluyo mcp login`; do not retry.", rid)
	case http.StatusForbidden:
		return instruction("This AI tool is not allowed to call %s for the user (request id %s). Tell the user; they decide what it "+
			"may do with `fluyo agent grant`. Do not try another way.", name, rid)
	case http.StatusNotFound:
		if id, ok := args["id"]; ok {
			what := "message"
			if l := lister(name); l != "list_stream or search" {
				what = strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(l, "list_"), "search_"), "s")
			}
			return instruction("No %s with id %v. Call %s first and use an id from its result.", what, id, lister(name))
		}
	case http.StatusBadRequest, http.StatusUnprocessableEntity:
		var p struct {
			Errors []struct{ Message, Location string }
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &p)
		var why []string
		for _, e := range p.Errors {
			_, field, _ := strings.Cut(e.Location, ".") // body.to, query.limit, path.stream
			why = append(why, field+": "+e.Message)
		}
		if len(why) == 0 {
			why = append(why, "check the values against the schema")
		}
		return instruction("%s did not accept the arguments (%s). Fix them and call it again.", name, strings.Join(why, "; "))
	}
	return instruction("Fluyo could not complete %s (request id %s). Tell the user it failed and give them the request id; "+
		"do not guess the result or retry more than once.", name, rid)
}

func instruction(format string, a ...any) *sdk.CallToolResult {
	return &sdk.CallToolResult{IsError: true, Content: []sdk.Content{&sdk.TextContent{Text: fmt.Sprintf(format, a...)}}}
}

func requestID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
