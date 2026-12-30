# Unreleased changes

These changes are committed after the `v0.1.33` tag and are not in any
published artifact. Build from source containing them and restart that build to
use them; a rebuild does not replace an already running process.

## Fixed

- Contacts' status updates are received. WhatsApp sends most of them in a form
  the older whatsmeow acknowledged and then discarded, so only a few of the
  statuses WhatsApp Web shows ever appeared here. The updated whatsmeow
  decrypts them like any other message.

## Changed

- whatsmeow, the library that speaks WhatsApp's protocol, is updated from its
  2026-08-28 commit to its 2026-12-22 one, with the libraries it needs. The
  first start migrates the session database by one step, which adds a column
  the older version ignores, so an older build still opens it. Blocked
  contacts are now listed by both their LID and their phone number, so Block
  and Unblock show correctly in either kind of chat.
- An AI assistant using `whatsappmcp` is offered reading and messaging by
  default. The other tools are opt-in options in the assistant's MCP
  configuration: `--files-dir FOLDER` for sending files from one folder,
  `--allow-changes` for changing chats, groups, contacts and settings,
  `--allow-account-tools` for exporting, unlinking and linking the account,
  and `--allow-all` for everything. A tool that is not switched on says which
  flag allows it. An assistant set up before this change keeps reading and
  messaging; add the flags it needs to its configuration.

## Known issues

- Nothing yet.
