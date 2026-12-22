// Lives apart from keys.ts: only the key sheet, a chunk of its own, needs it.

/** The key sheet of Mail canvas row 14: each group with its keys and what they do; fresh marks the keys new to the web app. */
export const sheet: { title: string; keys: { k: string[]; text: string; fresh?: boolean }[] }[] = [
  {
    title: "Move",
    keys: [
      { k: ["j", "k"], text: "Next or previous conversation" },
      { k: ["↵"], text: "Open it" },
      { k: ["esc"], text: "Back to the list; ends a search" },
      { k: ["1–7"], text: "Inbox, New senders, Updates, Receipts, To reply, Keep, Remind me" },
    ],
  },
  {
    title: "On a conversation",
    keys: [
      { k: ["r"], text: "Reply at the end of it" },
      { k: ["t"], text: "To reply, or take it off" },
      { k: ["p"], text: "Keep, or take it out" },
      { k: ["a"], text: "Archive", fresh: true },
      { k: ["d"], text: "Delete, to the trash", fresh: true },
      { k: ["U"], text: "Mark unread", fresh: true },
      { k: ["v"], text: "Move to a folder", fresh: true },
      { k: ["s"], text: "Select it, for actions on several", fresh: true },
      { k: ["z"], text: "Undo the last action", fresh: true },
    ],
  },
  {
    title: "In New senders",
    keys: [
      { k: ["y"], text: "Let in, to the Inbox" },
      { k: ["u"], text: "Updates" },
      { k: ["e"], text: "Receipts" },
      { k: ["x"], text: "Block" },
    ],
  },
  {
    title: "In the Updates reading view",
    keys: [
      { k: ["j", "k"], text: "Next or previous story" },
      { k: ["↵"], text: "Open the story" },
      { k: ["u"], text: "Back to the stories, from an open story", fresh: true },
      { k: ["esc"], text: "Back to the list" },
    ],
  },
  {
    title: "In the calendar",
    keys: [
      { k: ["←", "→"], text: "Previous or next week or day", fresh: true },
      { k: ["t"], text: "Today", fresh: true },
      { k: ["d", "w"], text: "Day or week", fresh: true },
      { k: ["n"], text: "New event", fresh: true },
      { k: ["j", "k"], text: "Next or previous event; ↵ opens it", fresh: true },
      { k: ["esc"], text: "Close the event", fresh: true },
    ],
  },
  {
    title: "In contacts",
    keys: [
      { k: ["j", "k"], text: "Next or previous contact; ↵ opens it", fresh: true },
      { k: ["/"], text: "Search contacts", fresh: true },
      { k: ["n"], text: "New contact", fresh: true },
      { k: ["e"], text: "Edit the open contact", fresh: true },
    ],
  },
  {
    title: "In a new message",
    keys: [
      { k: ["⌘↵"], text: "Send", fresh: true },
      { k: ["⌘⇧O"], text: "Offer times", fresh: true },
      { k: ["esc"], text: "Close Offer times, or leave", fresh: true },
    ],
  },
  {
    title: "Anywhere",
    keys: [
      { k: ["c"], text: "Write a new message" },
      { k: ["/"], text: "Search all mail" },
      { k: ["R"], text: "Refresh" },
      { k: ["?"], text: "These keys" },
    ],
  },
];
