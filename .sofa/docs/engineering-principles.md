# Engineering principles

How changes are designed, proven and described. The [lessons](lessons.md) hold the concrete traps
behind many of these rules.

## Design

- **Keep changes minimal and simple.** Touch only what the task needs. On a non-trivial change,
  ask whether there is a more elegant way and challenge your own work before presenting it; skip
  that for a simple, obvious fix.
- **Fix bugs autonomously.** Given a bug report, failing CI or an error in a log, find the root cause
  and fix it without asking the user how and without a temporary patch; a non-trivial fix still gets
  its plan first, and the code still goes through an executor when a coordinator runs the work.
- **Make the existing mechanism do it.** Before hand-rolling a script or helper, check whether the
  repo already has a mechanism meant for the job, and whether something opted out of it. A
  workaround in a dev-only path is a sign the real path lacks the feature: port the capability
  there. Check that the stated reason for an exception still holds; justifying comments age.
- **Look for the tool already chosen.** Before recommending a tool or platform, grep `docs/` and the
  deployed configuration for the capability. An earlier decision is the baseline a new
  recommendation has to beat.
- **Check the constraints before calling it a gap.** Before reporting a gap or proposing a fix that
  crosses repos or needs a product decision, read the whole function and its docstring, look for an
  existing test of exactly that case, and check the schema constraints (unique index, CHECK,
  nullability) that may already close it. Then scope the fix to the narrowest layer that carries
  it.
- **Look up every external API call** in its reference before writing it: required fields, the
  permission the call needs, deprecation, and semantics. SDK models mark everything optional and
  say nothing about permissions. When docs and the live server disagree, trust the server and note
  it.
- **Automate a change by its nature.** A change that is determined (it follows from a spec or a
  migration guide and repeats identically) suits automation at any size; a change that is decided
  (several defensible options that alter behaviour) needs a person at any size.

## Proof

- **Verify before calling it done.** Run the tests, read the logs, show it works, and diff the
  behaviour against `main` where it matters. Would a staff engineer approve this?
- **The red gate.** Run the verifier before implementing, and see it fail. A test that passes
  before the change is testing something else, and its eventual green means nothing. Fix the gate
  first.
- **One gate, run it.** A check outside the gate you actually run gets skipped: put it in the gate
  instead of documenting a second command.
- **Fix the error; keep the scanner strict.** When a log scan, health check or linter flags a real
  error, fix it or file it. Widening an ignore list hides a real problem and makes the next real
  signal easier to miss. Filter only matches that are provably no error at all.
- **A false statement to the user is a bug.** When an agent in the product tells a user something
  wrong, even with correct data underneath, it is a defect: fix it in the open PR and find the cause
  in what the tools give the model.
- **Believe the data over your hypothesis.** A code trace shows what can happen; logs, the database
  and the real object show what did. When challenged, go and look.

## Risk lanes

Every task on the board carries a lane, set when the card is created.

| Lane      | Applies to                                                 | Behaviour                |
| --------- | ---------------------------------------------------------- | ------------------------ |
| `auto`    | docs, copy, comments                                       | run it, report after     |
| `approve` | routine feature work                                       | plan, then get a yes     |
| `full`    | schema, infra, auth, migrations, secrets, public contracts | explicit review per step |

A blank lane reads as `approve` and is still a defect: on the board it looks like nobody thought
about it. Raise the lane the moment the work turns out bigger than the card, for example when a
docs task grows into editing a scanner's ignore list or a workflow.

## Writing

- **Docs, docstrings and comments describe the current design.** State what the system does and
  why, as it is now. Leave out "until #N", "used to", "previously", and notes about an approach that
  was replaced; history lives in git and the PR. Phrase a reason without the before-state ("so two
  runs can be compared"). When a design changes mid-flight, remove every trace of the old one.
- **Durable things are named by function.** Phase and sequence labels belong on the board (see
  [Issues, PRs and reviews](issues-prs-and-reviews.md#one-issue-one-goal-one-pr)).
- **A rule for one role names the role.** Files every session loads (`CLAUDE.md`, memory, these
  docs) are read by the coordinator and every executor alike. Say who a rule is for and what
  everyone else does instead.
- **Documentation, code, comments and identifiers are in English.**

## The board is a developer-machine tool

Plan Desk holds plans and build contracts. Nothing in CI depends on it: no workflow reads it, no
gate blocks on it, no committed file is generated from it. If the board is lost, the issue, the PR
and `docs/` survive, and the plan can be re-derived from the issue.
