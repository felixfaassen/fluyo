# Coordinator and executors

How a stream of work is split between one coordinator session and the executor sessions it
launches, how they talk, and how the user stays in the loop. The procedures live in the `process`
plugin: the `executor-brief` skill, the `review-rounds` skill, the `handover` skill and the
`/handoff` and `/takeover` commands.

## Roles

The **coordinator** owns the board, plans, launches executors, verifies their work and talks to
the user. It writes no implementation code: a route, a config entry, a test, "just the first bit"
all go to an executor from the first edit. The coordinator investigates, writes the Plan Desk goal
and task, launches the executor, then verifies.

**Executors** run in panes in the same workspace, each in its own worktree and branch, and write
the code. An executor is a Claude session in a pane that reads its build contract from Plan Desk.
A background subagent is a different thing: nobody can watch or steer it, and it never shows in the
pane list. Subagents are for read-only fan-out, and there they are used liberally: research,
exploration and parallel analysis, one task per subagent, so the main context stays clean. A hard
problem gets more of them.

*The coordinator verifies; it never trusts a report.* When an executor reports done, the
coordinator re-runs the claimed command and reads the exit code, and reads the diff hunks rather
than the summary of them. An agent's report is reliable about its own diff and unreliable about its
surroundings (where it branched from, what else landed), so check those against the merged tree.

The split is per stream of work. A two-line fix costs more in ceremony than it saves.

### The delegation threshold

Delegate a task when both hold:

- it has **its own verification command**: a test selection, a lint gate, or an observable
  outcome that returns an exit code; and
- it can be **reviewed as a standalone diff**, without reading sibling tasks first.

A task that cannot state how it will be proven needs more planning first: write its validation
contract, then delegate.

## What the coordinator does without asking

- **Routine coordination.** Passing a message to another coordinator, pointing an executor at
  review comments, toggling a PR between draft and ready after fixes: do it and mention it in one
  line. Only decisions that are the user's (scope, spend, product behaviour, anything outward-facing
  beyond routine) go on "Waiting on you".
- **Bugs found on the way.** A bug discovered outside the plan in flight gets its own issue, its
  own Plan Desk goal and task, and an executor in its own worktree, branch and PR, straight away.
  Tell the user it was started. A monitoring gap (a way a failure could go unnoticed: no alert, no
  check, a silent job) counts as a bug. Genuinely new product scope is still asked.
- **One executor per PR.** When the user wants work in parallel, every PR or independent task gets
  its own executor and worktree. Group work into one executor only for a real dependency (two
  changes to the same lines), and name that dependency.

What stays the user's call:

- **A change to an approved plan.** When an approved run cannot go as agreed and the executor
  offers alternatives (wait, run half, tear down), the executor holds and the coordinator asks the
  user, with the options. A partial run is a different experiment from the one the user approved.
- **Merging.** Executors and the coordinator never merge.

## Launching an executor

```bash
sofa pane new --cwd <tree> --title exec-<codename> -- claude -n exec-<codename> --permission-mode auto "<launch prompt>"
```

- **Always pass `--cwd`.** Without it the new pane starts in the directory of the pane it splits.
- **The launch prompt is short and quote-free.** The build contract lives in Plan Desk, so the
  prompt names the task id (or, for a worker without board access, a share link), the tree and
  branch, and the coordinator's session name. The pane command is typed into a shell: an apostrophe
  or a backtick inside it leaves the shell waiting for a closing quote or runs in the wrong shell,
  and a long prompt gets cut off. The `executor-brief` skill lists what the brief states.
- **Check the pane started.** After launching, read the pane (`cmux read-screen --surface <ref>
  --lines 12`) and confirm it shows the tree path and a running session before reporting the
  launch.

### Talking to an executor

Send every message to an executor with `SendMessage` to its session name (`exec-<codename>`).
Typing into its pane with `cmux send` can leave the text sitting unsubmitted in the prompt.
`cmux read-screen` stays the way to look at a pane.

### Closing an executor

Close an executor's pane in the same turn its work is accepted: its PR merged, or its check passed.
The pane list is then a live picture of what is running, which makes a stalled or waiting executor
visible at a glance.

- Find the surface with `cmux tree` (the pane title is `exec-<codename>`), then
  `cmux close-surface --surface <ref>`.
- After a session restart the surface ids change: run `cmux tree` and close every executor pane
  whose work has merged.
- A later run of the same work gets a fresh pane when its go comes; keep no pane open "for later".
- Close only panes you opened: never other workspaces, the user's shells, or another session's
  processes.

## Names, not numbers

**Every PR gets a codename** when its executor starts: one word, or two joined by a hyphen, that
says what the PR does (`prompt-cache`, `citations`), unique among the open PRs. The executor's pane
and session are `exec-<codename>`, the PR body carries a `Codename: <codename>` line, and chat,
"Waiting on you", the handoff note and `sofa review watch`'s message call it "PR prompt-cache". The
number appears only in the link, or in brackets after the codename where a reader needs to find it
on GitHub.

**Every coordinator is named after its workstream with one descriptive word** (`speed`,
`citations`). The session is `coordinator-<word>`, which is what other sessions address. The pane
and its cmux workspace carry the bare word, which is what the user sees: five workspaces that all
start with "coordinator" are five rows the user cannot tell apart. The user or the first coordinator
picks the word at launch: `sofa pane new --title <word> -- claude -n coordinator-<word> …`.

**Every coordinator's workspace carries its word.** The `process` plugin's SessionStart hook runs
`cmux rename-workspace <word>` for every session named `coordinator-<word>`, so a coordinator started
by `sofa pane new` or `/handoff` names its workspace on its own. Without a name set by hand, the
sidebar shows the title of the active tab, which Claude Code keeps rewriting to a summary of the
conversation. A coordinator that finds itself in a pane with a generated title picks its word from
the workstream and renames its pane and workspace in its first turn (`cmux rename-tab <word>`,
`cmux rename-workspace <word>`). Its session keeps the name it started with, because briefs
and the PRs' `Coordinator:` lines already use it. A shared name such as `coordinator` breaks as soon
as two workstreams run side by side.

## The user talks to the coordinator

The user works in the coordinator's pane. Executors send every question, proposal, decision and
finding to the coordinator by `SendMessage`; the coordinator takes it to the user in its own pane,
with the context the user needs to decide.

The one thing answered in an executor's pane is a permission. Every pane has its own permission mode
and auto-mode classifier, and an approval given in one session never carries over to another. So
when a command the executor's task needs is denied, or it needs something only the user can give (a
credential source, a spend, an action outside its contract), the executor:

1. **asks in its own pane with `AskUserQuestion`**, naming the exact command or action, why the task
   needs it, and its scope (read-only or not, which data, how much); and
2. **sends the same summary to the coordinator by `SendMessage`.**

It never works around a denial, and it never waits silently: a remark in its output that it is
"waiting for approval" reaches nobody. The coordinator never performs the denied action on the
executor's behalf.

A command that falls outside the auto-approved list just runs: its permission prompt is the
question. `AskUserQuestion` is for a decision, a spend, or something outside the contract.

**The coordinator relays by naming the pane.** A request from an executor goes on "Waiting on you"
as one line: the pane by its title and the action to take there. The prompt text and its options
stay in the executor's pane, where the user answers them. Add a note only for something the
coordinator checked that the pane does not show, or when it recommends against the obvious answer.
Text in an executor's input box is the user's only when the user says so.

### Watching for blocked executors

An executor stopped at a permission prompt cannot send anything until the prompt is answered. For as
long as executors run, the coordinator keeps a `Monitor` on the cmux Feed for sessions waiting on
the user, excluding its own surface:

```bash
cmux events --category feed --no-heartbeat --reconnect \
  | jq --unbuffered -r --arg me "<coordinator surface uuid>" \
      'select(.name=="feed.item.received" and .surface_id != $me
              and (.payload.hook_event_name // "" | test("^(PermissionRequest|Notification)$")))
       | "\(.payload.hook_event_name) surface=\(.surface_id) tool=\(.payload.tool_name // "-")"'
```

- The coordinator's own surface uuid comes from `cmux identify --id-format uuids`.
- `Notification` also fires when a session has been idle for a while: it is a prompt to look.
- On an event, read that executor's screen (`cmux read-screen --surface <ref>`) and relay what it
  waits for. When the event's `surface_id` is `null`, read every executor pane.
- Keep `PreToolUse` out of the filter: it fires on every tool call and buries the events that
  matter.

When a PR the user is waiting on should be moving, read its executor's pane as well as its last
report.

## Waiting on you

**Coordinator only.** Every coordinator status update, progress report and final message ends with
the actions waiting on the user, under one header, even when the list is empty. Executors and every
other session never write this block: they ask as described above, and the coordinator adds the
item.

- **Only actions that exist right now:** a prompt on screen, a question asked, a review requested.
  "Approve X when it prompts" becomes an item once X prompts; what is coming up goes in the body of
  the update. A list that mixes predictions with real blocks teaches the user to ignore it.
- **A carried-over item expires.** The user may answer in an executor's pane without the
  coordinator seeing it. Re-read the pane before repeating a pane-prompt item in a later update.
- One line per item, the oldest first; a pane is named by its title only. An item leaves when it
  is done. The list carries into the handoff note.

```markdown
### ⏳ Waiting on you
1. <where: pane title, PR, board> — <action, one short line>
```

With nothing pending, the header is followed by `Nothing.`

## Permissions

Executors run in `auto` permission mode under the repo's committed `.claude/settings.json`, so every
clone and worktree gets the same rules.

- **Local git never prompts.** Branches, worktrees, `reset` and `clean` stay on the machine. That
  makes `reset --hard` and `clean` the executor's own care: in a shared tree they destroy someone
  else's work too.
- **What stays inside a PR is auto-approved; what reaches `main` is denied.** Pushing a named branch
  and creating, editing and commenting on PRs and issues are auto-approved. A push that names `main`
  and `gh pr merge` are denied: merging is the user's. A push whose target the pattern cannot see (a
  bare `git push`, `git push origin`, `… HEAD`) asks, as do force pushes and tag pushes.
- **Body text goes through a file.** Write a PR or issue body to the scratchpad and pass
  `--body-file`: a `--body "$(cat <<EOF …)"` is a command substitution, which falls out of the
  auto-approved pattern.
- **Panes and PinRail are auto-approved.** `sofa pane`, `cmux read-screen` and `pinrail submit` run
  without a prompt. `cmux close-surface` asks, because it can close a pane the session did not open.

## Handing over the coordinator

A coordinator's context fills up over a long run. Hand over to a fresh session before that, or
before a break: `/handoff` in the outgoing session, `/takeover <note id>` as the new one's first
prompt. The `handover` skill holds the rules around it.

## Concurrency

| Mode               | Parallelism       | Where it runs                                   |
| ------------------ | ----------------- | ----------------------------------------------- |
| Read-only fan-out  | unlimited         | anywhere: any tree, any pane, subagents         |
| Isolated code work | one worktree each | `.claude/worktrees/<name>`, own branch, own PR  |
| A shared singleton | serialized, one   | whoever holds its lock card on the board        |

Parallel executors each get their own worktree. In one shared tree a pre-commit hook stashes the
unstaged changes of the whole tree while it runs, which takes every other executor's edits off disk
for each commit. When several executors must still share one tree, every commit names its paths
(`git commit -- <paths>`) and nobody runs `git add -A`.
