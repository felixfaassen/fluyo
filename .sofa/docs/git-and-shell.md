# Git and shell

How sessions run commands, manage branches and keep long-running processes visible. Most of these
rules exist so that a command is either auto-approved or easy for the user to judge at a glance.

## One command per Bash call

Run exactly one command per Bash call: no `&&` or `;` chains, no `cd … &&` prefix, no `for` loop
running several commands. A pipe that only filters one command's output (`… | grep`) is still one
command.

- **Why:** the auto-mode classifier judges a compound command as a whole, so it falls out of
  auto-approval and the user has to read a chain of snippets by eye. A single command is either
  auto-approved or small enough to judge, and its effect is reviewed as the PR diff.
- **Pass the directory** instead of `cd`-ing: `git -C <tree>`, `uv --directory <tree>`. Put
  independent commands in parallel calls.
- **No prefixes.** Run commands bare, without `source ~/.zshrc` or a `cd` into the project: the
  tools are on `PATH`, and a prefix turns every call into a compound command that no per-command
  permission rule can match.
- A single `sed -i` or `python3 -c` edit is one command. Chaining it to a test run or a `git add`
  makes it several.
- Every executor brief carries this rule.

## Worktrees

- **Every session works in a worktree.** The main checkout stays on a clean `main`, so the user
  always has one to read, run and branch from. A session creates its worktree from `origin/main`
  before its first edit, a one-line fix and a docs change included:

  ```bash
  git worktree add --no-track -b <branch> .claude/worktrees/<name> origin/main
  ```

  `--no-track` keeps the branch from tracking `main`, which makes a bare `git pull` or `git push`
  aim at the wrong branch.
- **Survey `origin/main`, never a local checkout.** Local main checkouts lag behind. Before a code
  survey becomes an issue or a premise, `git fetch` and read current code (`git show
  origin/main:<path>`, `git grep … origin/main`, or a fresh detached worktree). Executors verify
  the premise on `origin/main` before changing anything.
- **Use the worktree's own tools.** A repo script that locates the repository from its own path
  (such as a repo CLI under `scripts/`) acts on the checkout it lives in. In a worktree, call that
  worktree's copy.
- **Remove your worktree once its PR has merged**, after `git status --short` shows nothing
  uncommitted, and delete its local branch.

## Branches and pushes

- **Push a named branch, every time:** `git push origin <branch>`, with `-u` the first time. A bare
  `git push`, `git push origin` or `git push … HEAD` is on the ask list on purpose, because what it
  pushes depends on state nobody sees in the command. Briefs and fix messages spell out the push
  command with the branch.
- **Update a branch with `git fetch origin` and `git merge origin/main`.** No rebase, no
  force-push, `--force-with-lease` included. PRs are squash-merged, so merge commits are discarded
  anyway, and a force-push can discard someone else's commit. If a rebase looks genuinely necessary,
  ask first and say why.
- **No bare `git pull` on a PR branch.** The user's pull configuration may rebase. Use
  `git fetch origin <branch>` and `git merge --ff-only origin/<branch>`.
- **Run the gate on the branch merged with `origin/main`.** CI tests the PR merged with main, so a
  rename on main can break a branch without a textual conflict. `git fetch origin`,
  `git merge origin/main`, then lint and test that tree before reporting exit codes.
- **Before opening a PR, check the branch carries only your work:** `git log --oneline
  origin/main..HEAD` and `git diff --stat origin/main..HEAD`. When the diff seems to revert work,
  suspect an ancestor that was squash-merged under a new SHA.

## Commits

- **Stage by name.** Never `git add -A` or `git add .`; with several sessions in one tree a blanket
  add sweeps another session's work into your commit. Commit with an explicit pathspec:
  `git commit -- <paths>`.
- **Check the commit landed.** A pre-commit hook that reformats staged files can abort the commit
  with no obvious error. Run `git log --oneline -1` after every commit; when it did not land, add
  the reformatted files and commit again.
- **One task, one commit,** with a Conventional Commits subject naming that task. The history then
  reads back as the plan that happened, and a revert is one work item wide.
- **The stash is shared by every worktree.** Use `git stash push -u -m <tag>`, apply and drop it by
  SHA, and never run a bare `git stash pop`. Prefer a WIP commit.

## After a merge of main

A merge driver can produce broken files in hunks it reports as auto-resolved, with no conflict
marker: a duplicated module header, a moved import, an unclosed call. After any merge of main into
a branch:

- run `git diff origin/main --stat` and compare each file's size with what the PR itself changes;
  read the diff of any file that grew unexpectedly;
- grep the tree for conflict markers (`^<<<<<<<`, `^>>>>>>>`) and any trailer the driver appends;
- when a file is mangled, take main's version (`git checkout origin/main -- <file>`) and reapply
  the PR's own hunks;
- then run lint and the unit suite before pushing.

A reliable check is a script over the files changed on both sides that confirms each parent's added
lines are present in the result and lists duplicate top-level definitions.

## `gh` flakiness

`gh` mutations (issue close, comment, create) sometimes fail with `401 Unauthorized` while
`gh auth status` is fine. Retry a few seconds later instead of re-authenticating, and check the
output for the ✓ or URL: a failed `gh issue close --comment` may need the comment and the close run
again separately.

## Long-running processes run in a pane

A process that outlives the command that started it (a dev server, a tunnel, a port-forward, a
watch loop, a measurement run) runs in a cmux pane, just as an executor does. A background Bash
shell shows only as "N shells" in the status line: the user can neither read its output nor stop
it. A pane can be watched, interrupted and closed.

```bash
sofa pane new --cwd <worktree> --title "<what it is>" -- <command>
```

- **A long or quote-laden command goes in a script** in the session's scratchpad, launched as
  `-- sh <script>`. The pane command contains a path and no quotes or backticks.
- **The output shows in the pane.** The script writes to the terminal; a log-only script leaves the
  pane blank. When a file is genuinely needed, use `<command> 2>&1 | tee <log>`.
- **Check it started.** Read the pane with `cmux read-screen --surface <ref>` (the ref is what
  `sofa pane new` prints) before reporting the launch.
- **Close it when done** with `cmux close-surface --surface <ref>`, and close only panes you opened.
- A one-shot command that finishes within the Bash timeout stays an ordinary Bash call.
- **Exception: a blocking wait whose output the session consumes** runs in the background, because
  the harness wakes the session when it exits. That covers `pinrail submit … --wait` and the
  coordinator's Feed `Monitor`.

## Runbooks and documented shell commands

- **Every runbook command has been run**, in zsh, from a fresh shell, against a local or read-only
  target, before it is committed. What cannot be tested yet carries an explicit "unverified until
  …" note.
- **Comments go on their own line**, above the command. zsh without `INTERACTIVE_COMMENTS` parses a
  pasted trailing comment as arguments; a comment with `|` in it pipes into a command that does not
  exist.
- **Refer to a runbook by its repo path** (`docs/runbooks/01-cluster.md §8`), in alerts, messages,
  PR bodies and chat. "Runbook 01" is unfindable for whoever reads it.

The shell traps behind these rules are in [Lessons](lessons.md#runbooks-and-shell).
