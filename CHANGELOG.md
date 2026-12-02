# 0.3.0

## New features

- Triage your mail from the keyboard with `fluyo tui`. Each action reloads only the mail it affected, so the view stays quick and responsive, and the layout fits narrow panes.
- Every API response, error message and audit entry now carries a request ID, so you can trace a single request from start to finish.
- Add Bcc recipients when you send or reply to a message.
- Every API field now has a description, so you can see what each field does.
- Fluyo greets you with its wordmark when you open it in a terminal.

## Bug fixes

- `--help` now works for every command and exits successfully.

# 0.2.0

## New features

- Read, send and manage your mail from the command line with the new `fluyo mail` commands.
- Incoming mail is sorted automatically into streams: Inbox, New senders, Updates, Receipts, To reply and Keep.
- `fluyo serve` gives you an HTTP API for your mail and triage.
- Connect AI assistants to your mail through MCP. Each user can switch it on for their own account, and you can set it up with `fluyo mcp install`, `login`, `proxy` and `enable`, or start it with `fluyo serve --mcp`.
- Every API action is recorded in a tamper-evident audit log, and you decide which agents get access.
- Log in with your mail address, and use `fluyo doctor` to check that your setup works.
