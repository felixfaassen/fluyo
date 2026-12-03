# Web mail design

The web mail is designed in Claude Design. Version 1 is approved; build each screen from its
frame.

- [Fluyo web mail canvas](https://claude.ai/artifact/HvwVykExZip4gMXzwmMpan): every screen as a
  frame, desktop at 1440 wide and phone at 390, built from the design system's components.
- [Fluyo design system](https://claude.ai/artifact/AeqtngX3mRBw6sQqysiNp9): the tokens, the
  principles, the voice and one card per component with its markup and rules.

## Screens and issues

The canvas has ten numbered rows. Each row maps to the issues that build it.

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

## Tokens: one source

`tokens.json` in the design system holds every design value: colour, type, spacing, radius,
shadow, easing, duration and transform. The web UI code reads it and every other place derives
from it. Code uses a token by name and carries no literal colour, size or curve of its own.

## Changing the design later

1. Change the canvas or the design system in Claude Design first, and render every frame you
   touched.
2. A new value goes into `tokens.json`; a new shared part becomes a component card in the design
   system, with its markup and rules.
3. Get the user's approval of the change, then update the code and this page in the same PR.
