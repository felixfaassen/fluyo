# Lessons

Rules distilled from corrections, each with enough context to recognise the situation. They apply
to any repository. A repo keeps its own lessons file beside this one for what is specific to it;
add a new lesson in the PR in flight where it was learned.

## Tests and the local gate

- **Scoped tests miss the tests that check the whole app.** A test that classifies every route, or
  pins a user-facing string, lives far from the files you touched. Run the whole unit suite before
  calling it done; for a changed string, grep the tests for the old wording.
- **Grep the tests for a sibling field before scoping a run.** A test that compares a whole response
  dict fails on any new key. When adding a field beside an existing one, run every test file that
  names the sibling.
- **A shared rule has more than one reader.** Before changing a module-level predicate or constant,
  grep for every use and run the tests of every reader. When a decision reverses a "never X" rule,
  grep the tests for "never" and rewrite each pin. A setting that decides a state is honoured in
  every place that writes that state, reset paths included.
- **When a new test fails, ask whether the fixture is wrong** before changing the code. Write
  fixtures from real files wherever one exists.
- **Fix or suppress a lint finding at the line.** Leave no finding standing.
- **Exclude scratch and worktree directories from linters.** Noise from `.claude/worktrees/` turns a
  handful of findings into thousands, and noisy output stops being read.
- **One source of truth per tool version.** A pre-commit hook for a tool the project already pins
  runs the project's own copy. Pin blocking linters exactly (`==`).
- **A green run on this laptop is evidence about this machine.** A container test that reads a
  bind-mounted file can pass on a desktop container runtime that maps uids and fail on a CI runner.
  Read the file inside the container.
- **Test an input boundary with the sender's spelling.** Content types are case-insensitive, so a
  content-type check is tested with another case too and normalised before any comparison.
- **An environment variable that changes program output is neutralised in the test environment**,
  once, in the test setup.

## Secrets

- **Never print a process's full environment to check one variable.** `ps eww` and `env` dump every
  key in the session transcript. Check the one variable, or read the config the process loads.
- **A real secret stays out of a process that can fail validation.** A validation error may echo
  its input, secret included. Prove a contract with the key piped into a header, or run against a
  stand-in key; when the real key must be used, give the process every setting it needs first.

## Working with agents and branches

- **An agent's self-report is reliable about its own diff only.** Where it branched from, what else
  landed and what the merged tree looks like need checking against the merge base and the merged
  tree.
- **After merging an executor branch, lint and test the merged tree.** A merge can leave what
  neither side had. Grep for conflict markers and merge-driver trailers, then read the diff against
  `origin/main` for each file the merge touched.
- **Two agents writing against the same payload shape will drift apart; pin the shape with a
  test.** Check a stub by hand against the real producer, then pin it, so the next drift fails a
  test.
- **A PR that depends on a sibling PR's content either stacks on it or carries a check that fails
  without it.** A value that cites something unmerged has nothing behind it if the PRs merge in the
  wrong order. Pin a cited value to the cited text.
- **A stack on a squash-merged PR merges from that PR's final head.** The squash commit shares no
  history with its branch, so a plain `git merge origin/main` finds an old merge base. Merge the
  base PR's last head first (`gh pr view <n> --json headRefOid`, check `git diff <head> <squash>`
  is empty), then main with that head as base.
- **A PR that imports another repository's history is merged as a merge commit.** A squash flattens
  the imported commits.
- **An agent's durable output is what it committed.** Write progress where the work lives: commits
  on the branch, plus a note the next reader finds on its own. A later run and a person then resume
  from the same place.
- **A `replace_all` whose search string ends in a space has one in the replacement too.** After a
  bulk rename, grep for the glued form.
- **On macOS, `grep -E` for alternation.** BSD grep reads `a\|b` in a basic regex literally, so a
  sweep silently matches almost nothing.
- **Use the plain tool for the job.** Edit and Write for file changes, Read for reading, one purpose
  per Bash call. A script-wrapped command cannot be matched by the permission layer.
- **Before refreshing a vendored file, diff the committed copy against what the tool writes.** Keep
  every local section and take only the upstream additions that apply. One commit in its log is no
  proof that it was never edited.

## Diagnosis

- **Verify before defending.** When an architecture choice is challenged, look it up.
- **Diagnose before believing the convenient story.** A second observation that merely happened
  after the first is no controlled comparison.
- **Take the failing set from the failure report.** Get the list of what failed first, then measure
  what those items have in common.
- **Before changing a knob, trace it to the code that reads it.** A setting may size something you
  never use, and the cap you want may not exist.
- **Prove a claim about process death with a process death, and run the control.** The control is
  what shows the change matters.
- **When an incident needed several layers to fail, fix every layer.** The conjunction is the
  finding.
- **Don't over-trust a quick "looks good".** Drive the specific at-risk flow deliberately.
- **"The check passed" and "the output is right" are separate claims.** Say which one a number
  measures.
- **A missing resource limit means no eviction signal.** When raising an input-size ceiling, ask
  which process holds the bytes and whether its limits say so.

## External APIs and SDKs

Verify every external API or RPC call from the docs, proto or source before writing it:

1. **Fields:** names, nesting and enums from the SDK models. The SDK marks every field optional, so
   required-ness comes from the API reference.
2. **Authorization:** which permission the call needs, and that the credential has it.
3. **Deprecation:** check for a notice and use the successor.
4. **Semantics:** what the call does and how it verifies, including constraints the model does not
   show.
5. Prefer the typed SDK for proprietary APIs; keep raw HTTP for standard endpoints such as
   OAuth/OIDC. When docs and the live server disagree, trust the server and note it.
6. **Resolve with the docs before flagging a risk.** A guess presented as a risk costs the user
   time that minutes of reading would have saved.
7. **When the live resource is reachable, read its JSON** for the field names, and read `--help`
   for CLI flags, before writing a mutation.
8. **When a third-party source becomes untrustworthy, look for the vendor's own API.** A recurring
   manual step in an automated job is a regression.
9. **An HTTP 200 from a cloud API means the request was accepted.** Wait for the provider's own
   "settled" signal before recording a value as the truth.
10. **A download can succeed and still be empty.** Check the content you depend on, beyond the
    status code.

## Runbooks and shell

A runbook command has been executed in zsh, from a fresh shell, before it is committed (see
[Git and shell](git-and-shell.md#runbooks-and-documented-shell-commands)).

- **A runbook describes how to reach the target state** in one pass you run top to bottom, whether
  the resource exists or not. Steps that differ say so in place.
- **A branching note goes before the commands it changes.**
- **zsh globs unquoted arguments.** `[0]`, `[*]` and `?` abort the command before the binary starts.
  Single-quote every `jsonpath=` and `custom-columns=` argument. Sweep with `zsh -n` per block, and
  grep separately for unquoted placeholders.
- **No bare `!` inside double quotes in interactive zsh.** History expansion rewrites it. Put such
  text in a quoted heredoc.
- **Never assume an export survives** between steps. Make setup idempotent
  (`: "${VAR:=$(…)}"`) and guard on empty (`: "${VAR:?why}"`).
- **Keep `$(cmd | python3 …)` from swallowing the real error.** Guard the captured variable and
  drop stderr from the parser.
- **Match the tool's syntax.** Go templates and `jsonpath` differ.
- **Describe output that varies** by its shape; pinned columns go stale.
- **State exact identifiers** and the rule that produces them, never `admin@…`.
- **A port in a runbook is a fact to check.** When code and a runbook both name a port, pin them to
  each other with a test.

## Failures that report success

- **A protocol-level success is no tool-level success.** A protocol with an in-band error flag
  (MCP's `result.isError`) returns a failure as a 200. Check the flag.
- **Never hand an LLM an error as a tool result.** A model summarises a traceback into a fluent
  answer. Return an instruction ("this failed, tell the user, do not guess") and keep the detail in
  the log and the structured error field.
- **A helper that returns a string on its error paths is a type hazard at every call site.** Raise,
  or gate every caller.
- **Check the error handler's own happy path.** A handler that indexes the key whose absence caused
  the failure raises from inside itself.
- **A benchmark fed only well-formed fixtures cannot see this class.** Inject failures, and assert
  both that the model does not quote the error and that it does not invent an answer instead.
- **Empty log output is no proof of zero errors.** Read the collection status before reading the
  result.
- **`set -e` misses a failure inside `< <(...)`.** Capture into a variable (`x=$(...)`), which
  propagates, and keep a failing call out of `if [ "$(...)" ]`.
- **A wait loop that never matches looks exactly like a slow product.** Make the end condition one
  you have seen match, keep the timeout near the expected time, and read the service log for when
  the request actually ran.
- **Watch for a process's failure as well as its readiness.** A service that fails at start never
  opens its port, so a readiness-only wait hangs. Check its log for an error in the same loop.

## Long, expensive runs

- **At enough requests, a transient 5xx is a certainty.** A loop that drives an endpoint hundreds of
  times retries transient statuses (429, 5xx) and fails fast on the ones that will answer the same
  way (4xx).
- **Write the partial result before raising**, with a distinct exit code, so an incomplete table is
  never mistaken for a complete one.
- **A crashed run still leaves evidence elsewhere.** A gateway's access log often holds per-request
  counts, cost and the failing request.
