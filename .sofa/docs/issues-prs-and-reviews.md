# Issues, PRs and reviews

Where each piece of work lives, how it ships in a PR, and how review rounds run until the user
merges. The `review-rounds` skill in the `process` plugin holds the step-by-step procedure.

## Where each thing lives

Every artefact has one home. Nothing permanent lives only on a laptop, and nothing is written down
twice.

| Layer               | Granularity                   | Holds                                          | Lifetime                         |
| ------------------- | ----------------------------- | ---------------------------------------------- | -------------------------------- |
| GitHub issue        | one per feature or bug        | the big picture: what and why                  | permanent                        |
| GitHub milestone    | groups adjacent features      | a theme                                        | permanent                        |
| Plan Desk goal      | one per issue                 | the plan                                       | completed when the feature ships |
| Plan Desk tasks     | the granular decomposition    | build contracts, sequencing, status            | disposable, stays on the board   |
| The PR              | one per issue                 | the review section and the `Closes #N` link    | permanent                        |
| `docs/`, lessons    | per decision, per correction  | design rationale and lessons                   | permanent and committed          |

## One issue, one goal, one PR

- **One issue per feature or bug.** A plan with several deliverables and dependencies is still one
  issue: the dependencies are edges in the goal's task graph. A milestone only groups issues; it
  has no plan, no branch and no PR of its own.
- **One PR closes the issue**, whatever directories it touches. Tasks may split the work; the PR
  boundary is the issue. When part of the work is already in flight and the rest becomes possible,
  the rest joins the same branch and PR. A split across PRs also creates a merge-order hazard: one
  half that depends on the other can merge first.
- **Use the `gh` CLI** for issues, milestones and PRs (`gh issue create --milestone "<title>"`).
- **Work that falls out of the plan gets its own issue**, referencing the original. Work beside the
  change gets an issue; a bug that breaks the change in flight is fixed in that PR, even when it
  predates it.
- **A small follow-up to an open PR goes into that PR** (same feature, same files): the executor
  that owns the PR builds it, the PR goes back to draft, and the PR body gains a `Closes #N` for an
  issue filed for the record. Separate PRs are for unrelated work.
- **Lessons ride along.** A new entry in the lessons file goes into the PR in flight where the
  lesson was learned, or the next one the session opens. A lesson never gets a PR of its own.
- **Phase and sequence labels stay on the board and in issues.** "Phase 2", "Tier 1", "attempt 2"
  never appear in code, config, scripts, docs, resource names, PR titles or commit messages. Name
  durable things by what they do. Milestone names and issue numbers are identifiers and are fine.
- **No stacked PRs.** A PR whose base is another PR's branch gets no automerge and still merges one
  by one. When change B depends on change A, either base B on `main` after A merges, or fold B into
  A's PR when they belong together.
- **A big PR keeps getting new findings?** When a large PR gets one or two new bot findings every
  round, stop fixing round by round and propose one audit sweep: a finder per area listing every
  finding, a skeptic per area verifying them, then one executor pass and one bot round. The bot
  ranks only its top findings, so on a big PR it never runs dry. Propose it around round three or
  four, or before the first round; running it needs the user's go. The user judges when a PR is
  done.

## The PR body

- **Lead with the effect, in one or two plain lines:** what changes, and whether it is better. Put
  the checks that did not move under "No regression". Avoid column headers whose higher-or-lower
  meaning is ambiguous. Less detail, clearer message.
- **The lines under `Closes #N`:**

  ```markdown
  Closes #N
  Coordinator: <coordinator session name>
  Codename: <codename>
  ```

  `sofa review watch` messages the session named on the `Coordinator:` line when a review is in.
  A PR without it gets its review and tells nobody. Add the lines to an open PR that lacks them.
- **Name the tests CI runs for the change** when they are slow suites the executor did not run
  locally, so CI's result can be read against them.
- **End with a short review section:** what was verified, with which command and exit code.
- **Never write the literal `@claude`** in a PR body, comment or review reply: the review bot
  listens for it and starts a new run. Write "the bot review". Grep the body file before posting.

## Draft and ready

- **Executors open PRs as drafts** (`gh pr create --draft`) and never run `gh pr ready`.
- **Draft means more changes are coming.** The coordinator marks the PR ready in the same turn its
  executor's report arrives and the coordinator's own check passes: every review point fixed or
  answered, the gate green on the branch merged with `origin/main`. It does not wait for CI. A
  CI failure just sends the PR back to draft.
- **A merge gate CI cannot run keeps the PR in draft.** When a PR waits on a local run, a manual
  check or a cloud step, it stays draft until that gate has passed, so the PR's state says what the
  prose says.
- **Marking ready starts a bot review round**, and so does every move from draft back to ready.
- **After review fixes, the PR goes back to ready every time.** A review is cheap; the user decides
  whether to act on it. Move a PR to draft only when fixes are coming, and never move a PR the user
  marked ready back to draft just to force a review.
- **Converting to draft cancels automerge**, and only the user can turn it back on. Before a
  draft-and-back toggle, check `gh pr view <n> --json autoMergeRequest`. When automerge is on, the
  user has accepted the PR: skip the toggle, let the pushed fix ride along, and tell the user.
- **A PR under review is never on automerge.** Treat it as not merging; report the findings and
  route the fixes.

## Review rounds

`sofa review watch` posts a bot review some minutes after a PR goes ready. Each review opens with
"Bot review, round N" and ends with a verdict line.

- **Read the verdict.** When the verdict is anything other than "Ship", start the next round
  after the fixes are pushed: check automerge is off, then `gh pr ready <n> --undo` and
  `gh pr ready <n>`. A "Ship" verdict whose optional points are now fixed may go to merge without a
  new round.
- **Read all three sources** of findings before sending a fix list: inline comments
  (`gh api repos/<o>/<r>/pulls/<n>/comments --paginate`), review bodies
  (`gh pr view <n> --json reviews`, where the bot lists "Additional findings" on code outside the
  diff), and conversation comments (`gh pr view <n> --json comments`). Check failing CI at the same
  time (`gh pr checks <n>`).
- **Read the review before pushing again.** Pushing more commits to a PR without reading the round
  that is in leaves its must-fix points unanswered.
- **Re-check right before listing a merge.** A review can land a minute after a PR goes ready.
  Fetch the three sources again before putting "Merge PR <codename>" on "Waiting on you".
- **Every review point is handled in that PR**, nits included: fixed, or answered with a reason in
  the reply. A review point never becomes a follow-up issue. A genuinely new finding outside the
  PR's scope does.
- **The coordinator watches for the round.** A coordinator that marks a PR ready keeps a watch on
  that PR's reviews and comments until it merges, and reads each new review when it lands. A watch
  that is re-armed diffs against what was already handled, never against the PR at re-arm time.
- **Executors may resolve a review thread** once its point is fixed (pushed, SHA cited in the
  reply) or answered. Merging stays the user's. When reporting a PR as ready, check that the threads
  are resolved (GraphQL `reviewThreads.isResolved`), not only that replies exist.
- **Cite a SHA only after the push.** Commit, read the SHA from its output, push, and only then
  reply on the thread or message the coordinator. A reply sent in the same parallel batch as the
  commit names a SHA that is not known yet.
- **Fetch before pushing a fix.** Automation may have merged main into the PR branch, so the remote
  is often ahead: `git fetch origin <branch>`, `git merge origin/<branch>`, rerun the gate, push.

## After the PR is opened

- **Opening the PR ends an executor's deliverable.** Report the PR link and what was verified,
  then stop. Watching CI, polling for green and chasing a failing check happen when the user or the
  coordinator asks. Reacting to a failure someone brings is normal work.
- **Executors push promptly.** Push as soon as the fast local gate passes (lint, unit, and the
  repo's other quick checks). Slow suites, such as integration tests, run on CI. When an executor
  does run a scoped slow test, it just runs it: the permission prompt is the question.
- **A conflict resolution pushes after lint and a diff check.** When resolving a merge-of-main
  conflict on an open PR, check the resolved diff against `origin/main`, let the commit hooks run,
  and push; CI runs the full suite. Accepting an executor's new work still means re-running its
  gate.
- **Clean up after the merge.** Once a PR from your own worktree has merged, check
  `git status --short` is empty, then `git worktree remove` it and delete its local branch. Only
  your own worktrees. Close the executor's pane in the same turn.

## The `gh` API limit is shared

Every `gh` call on the machine (sessions, executors, `sofa review watch`) draws on the same hourly
REST budget of the user's login. Before a scan of more than about 200 calls, sample (a few runs per
period) or ask first. Run calls one at a time, never in a thread pool, and read
`gh api rate_limit` before and after.

## Upstream issues

Checking a third-party issue's status means reading its state, every comment and its timeline:
`gh api repos/<o>/<r>/issues/<n>/timeline` for `cross-referenced` and `referenced` events, then the
PRs and newer issues they point to. Summarise with links.
