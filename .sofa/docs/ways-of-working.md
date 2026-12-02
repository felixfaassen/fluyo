# Ways of working

The standing rules every session follows. Each rule is short here; the linked doc holds the
detail and the reasons. Load this file into every session (from the repo's `CLAUDE.md`).

- **Plan first.** Anything non-trivial (three or more steps, or an architectural decision) gets a
  plan on the Plan Desk board, with its verification steps, and a check-in before implementation.
  Detailed specs up front beat ambiguity. When something goes sideways, stop and re-plan.
- **One issue, one plan, one PR.** A GitHub issue holds what and why, the Plan Desk goal holds the
  plan, and one PR closes the issue. See [Issues, PRs and reviews](issues-prs-and-reviews.md).
- **The coordinator plans and verifies; executors write the code.** Every stream of work with code
  in it gets an executor in its own pane, worktree and branch from its first edit. See
  [Coordinator and executors](coordinator-and-executors.md).
- **Names, not numbers.** A coordinator's pane carries one word for its workstream (session
  `coordinator-<word>`). Every PR gets a codename (`prompt-cache`) for its executor pane
  (`exec-<codename>`), its PR body (`Codename:`) and every mention. See
  [Coordinator and executors](coordinator-and-executors.md#names-not-numbers).
- **Always work in a worktree.** Create one from `origin/main` under `.claude/worktrees/` before the
  first edit, even for a one-line fix. The main checkout stays on a clean `main` for the user. See
  [Git and shell](git-and-shell.md).
- **One command per Bash call.** No `&&` or `;` chains, no `cd … &&` prefix, no loop over several
  commands. Pass the directory instead (`git -C`, `uv --directory`). See
  [Git and shell](git-and-shell.md#one-command-per-bash-call).
- **Push a named branch, merge main in.** Every push is `git push origin <branch>`; a branch is
  updated with `git merge origin/main`, never rebased or force-pushed. See
  [Git and shell](git-and-shell.md#branches-and-pushes).
- **Long-running processes run in a pane** (`sofa pane new --title … -- <command>`), visible to the
  user. The one exception is a blocking wait whose output the session reads itself. See
  [Git and shell](git-and-shell.md#long-running-processes-run-in-a-pane).
- **Ask in the right channel.** One to three short questions go to `AskUserQuestion`; documents,
  designs and lists go to PinRail; code review happens on the PR. See
  [Asking the user](asking-the-user.md).
- **"⏳ Waiting on you" is coordinator only.** The coordinator ends every status update with the
  user actions pending right now. See
  [Coordinator and executors](coordinator-and-executors.md#waiting-on-you).
- **Verify before calling it done.** Run the gate, read the exit code, read the diff. A report is a
  claim; the exit code is the evidence. See [Engineering principles](engineering-principles.md).
- **Keep changes minimal.** Touch only what the task needs, and reach for the mechanism the repo
  already has before writing a new one. See [Engineering principles](engineering-principles.md).
- **Capture lessons.** Read [`lessons.md`](lessons.md) (and the repo's own lessons file) at
  session start. After a correction from the user, add the rule that prevents a repeat, in the PR
  in flight.
- **Write the review into the PR body.** Track progress as you go and lead the PR body with the
  effect. See [Issues, PRs and reviews](issues-prs-and-reviews.md#the-pr-body).
