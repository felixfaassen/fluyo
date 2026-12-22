# Lessons

Rules this repository learned from corrections, each with enough context to recognise the
situation. They add to the general lessons in `.sofa/docs/lessons.md`; add a new one in the PR in
flight where it was learned.

## Checks and reviews

- **A check that only CI runs belongs in the gate.** A check that only CI runs goes into `make check`, never
  into a second command to remember: the page-load budget ran only in CI, and two PRs found out
  there. It is now part of `make web-check`, and `make check` also runs the browser test
  (`make web-e2e`) and the binary budget (`make binary-budget`). The Go tests run with `-race` there
  too: a data race in test wiring went unnoticed in #123 because no gate ran the race detector.
- **Executors never use cmux-cua or any other computer-use tool.** A visual check renders the page
  headless with Playwright and reads the screenshot; driving the desktop takes the user's screen
  and proves nothing a headless render does not.
- **At most two bot review rounds per PR.** After round 2 the PR stays ready for review while the
  executor pushes fixes, and the coordinator verifies those fixes itself instead of asking for a
  third round.

## Rollout

- **Roll every PR with a runnable change out to the local instance before reporting it for
  merge**, and say what to try there (the web app is http://127.0.0.1:31880). A green CI run proves
  the tests; the rollout proves the change works on a real Stalwart.
- **Guard every load test on the local instance with Stalwart's memory.** It shares one Stalwart
  with the demo accounts, under a 1Gi limit (#76), and that Stalwart lives in namespace `fluyo`:
  check it with `kubectl -n fluyo top pod -l app=stalwart` before you seed, and stop the test
  well below the limit. Ingesting mail raises its memory for good, so the seeding needs the guard
  too, not only the requests.

## Panes

- **The coordinator pane stays top-left.** Its workspace and its tab carry the same name, so
  `sofa pane new` finds it and places new panes beside it, never in its spot.

## Issues, PRs and milestones

- **Every PR closes an issue.** Work without an issue gets one first, with
  `gh issue create --milestone "<title>"`, before the first commit. The PR body carries
  `Closes #N` for each issue it finishes, so GitHub closes them on the merge.
- **Every issue and every PR carries a milestone**: the roadmap milestone its work belongs to.
  Work beside the roadmap goes under the milestone of the module it touches (web mail work under
  Web mail). Set it on the PR with `gh pr edit <n> --milestone "<title>"` when it is opened.
- **After a merge, check the issue closed** (`gh issue view <n> --json state`). When it did not,
  close it by hand with `gh issue close <n> --comment "Done in #<pr>."`.
- **A milestone closes when its "Done when" in the [roadmap](roadmap.md) holds**, never just
  because its last issue closed. When the last issue closes, say in the status update what the
  milestone still needs before it can close.

## Commits

- **No Claude attribution in commits.** No `Co-Authored-By: Claude …` trailer and no other
  Claude line in a commit message, from any session or agent. Briefs for agents say so. The user
  settings carry `"attribution": {"commit": ""}` to enforce it.
