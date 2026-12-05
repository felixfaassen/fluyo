# Lessons

Rules this repository learned from corrections, each with enough context to recognise the
situation. They add to the general lessons in `.sofa/docs/lessons.md`; add a new one in the PR in
flight where it was learned.

## Checks and reviews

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
  with the demo accounts, under a 512Mi limit (#74), and that Stalwart lives in namespace `fluyo`:
  check it with `kubectl -n fluyo top pod -l app=stalwart` before you seed, and stop the test
  well below the limit. Ingesting mail raises its memory for good, so the seeding needs the guard
  too, not only the requests.

## Panes

- **The coordinator pane stays top-left.** Its workspace and its tab carry the same name, so
  `sofa pane new` finds it and places new panes beside it, never in its spot.
