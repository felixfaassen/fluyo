# 0.2.0

## New features

- Read, send and manage your mail from the command line with the new `fluyo mail` commands.
- Incoming mail is sorted automatically into streams: Inbox, New senders, Updates, Receipts, To reply and Keep.
- `fluyo serve` gives you an HTTP API for your mail and triage.
- Connect AI assistants to your mail through MCP. Each user can switch it on for their own account, and you can set it up with `fluyo mcp install`, `login`, `proxy` and `enable`, or start it with `fluyo serve --mcp`.
- Every API action is recorded in a tamper-evident audit log, and you decide which agents get access.
- Log in with your mail address, and use `fluyo doctor` to check that your setup works.
