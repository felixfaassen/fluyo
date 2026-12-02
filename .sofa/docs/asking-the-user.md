# Asking the user

Which channel a question or review goes through, and how to put a decision to the user so it can
be made in one read. In a coordinated run, executors send their questions to the coordinator, which
asks the user (see [Coordinator and executors](coordinator-and-executors.md#the-user-talks-to-the-coordinator)).

## Pick the channel by what the user has to do

[PinRail](https://github.com/forgeplane/pinrail) is a desktop app where an agent submits something
for the user to review, and the command waits for the decision.

| What the user has to do                             | Where                                     |
| --------------------------------------------------- | ----------------------------------------- |
| Answer one to three short, self-contained questions | `AskUserQuestion`, in the session         |
| Read a document or design and comment on it         | PinRail `markdown` (`image` for a mockup) |
| Read a design **and** answer questions about it     | PinRail `design-review`                   |
| Accept or reject a list of findings or proposals    | PinRail `list`                            |
| Review code                                         | The PR                                    |

- **Short questions stay in the session.** A question that fits `AskUserQuestion` (up to four
  options, a line of context each, a recommendation) goes there, pick-one included. PinRail is for
  what the user must read first. This rule wins over the PinRail skill's "ask through PinRail".
- **A plan or design doc goes to PinRail**, never crammed into a chat question.
- **A design with questions is one `design-review` review.** The payload is the `markdown`
  plugin's plus a `questions` list (`single_choice`, `multiple_choice`, `boolean` or `text`, each
  with an optional recommendation); an empty ```` ```question <id> ```` block places each one in
  the document, next to the part it is about. `pinrail plugins describe design-review` gives the
  payload.
- **A document holds no "open questions" section.** Every decision the user has to make is a
  question in the list. Before submitting any document, yours or an executor's, cut such a section
  out and turn its items into questions. Executor briefs say so too.

## Submitting a review

```bash
pinrail submit markdown --title "<what is under review>" --data <scratchpad>/review.json --wait
```

- Write the payload to the session's scratchpad. The PinRail skill describes each plugin's payload.
- Run the command in the background: `--wait` blocks until the user decides, which can outlast the
  Bash timeout. The harness wakes the session when it exits, and the command prints the decision as
  Markdown.
- If the user asks for changes, submit the next round under the same title.
- An executor that submits a review tells the coordinator by `SendMessage`, and the coordinator puts
  it on "Waiting on you" as `PinRail — <title>`.

## After the comments come back

- **Discuss first, revise second.** When a design review returns comments, answer each one in chat:
  your position, what is unclear, what you propose to change. Revise and resubmit once the
  discussion has settled. A discussion carried on through a document goes badly.
- **Only what the user said is agreed.** A part of a proposal the user did not comment on is still
  open. Never relay it as "you agreed to X", to the user or to an executor; ask about it explicitly.
  Removing or retiring a capability always needs its own explicit yes.
- **Approving a multi-step plan approves its shape.** When the user approves a roadmap on condition
  that each step gets its own details round, every step's goal opens with that review, before it is
  decomposed and built.

## Putting a decision to the user

- **Lead with what the end user will notice.** Think the choice through from the end user's chair:
  what do they see, click, wait for or do twice? State that plainly, as its own first line, in user
  terms ("the user picks the same passkey twice on every login"), with the mechanism after it. Say
  how it compares with what users know from other products and whether it is permanent. When it is
  worse than the common pattern, ask about it explicitly. Executor briefs ask proposals to name
  their user-facing consequences.
- **Long lists are grouped by pattern.** When the user has to judge many machine results (links,
  matches, classifications), give one line per pattern with two or three examples and a count, then
  the doubtful or boundary items one by one, then a counts table. A pattern accepted once needs no
  re-approval for each of its instances.
- **A routine step is done, then mentioned.** Relays and coordination steps need no question; see
  [Coordinator and executors](coordinator-and-executors.md#what-the-coordinator-does-without-asking).
