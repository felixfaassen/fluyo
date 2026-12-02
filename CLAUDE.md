<!-- sofa:process — written by sofa; `sofa update` rewrites this block, so edit outside it -->
@.sofa/docs/ways-of-working.md
<!-- /sofa:process -->

<!-- sofa:maint — written by sofa; `sofa update` rewrites this block, so edit outside it -->
If `.sofa/HANDOFF.md` exists, an interrupted maintenance-bot run left it on this branch. Read it
before anything else and continue from its checklist; do not redo committed work or reopen the
decisions it records. Delete it (`git rm .sofa/HANDOFF.md`) in the commit that finishes the work: CI
fails while it exists.
<!-- /sofa:maint -->

<!-- plandesk:start -->
@.plandesk/skill.md
<!-- plandesk:end -->

## Documentation

A PR that changes behaviour, the API, the CLI, MCP, deployment or the architecture updates the
docs in `docs/` in the same PR. Generated docs (`docs/api/openapi.json`, `docs/mcp.md`,
`docs/cli-reference.md`) are refreshed with `make docs`; `make test` fails while one is stale. A
new doc gets a line in [`docs/README.md`](docs/README.md). The PR template's checklist asks for it.
