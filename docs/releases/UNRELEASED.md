# Unreleased changes

These changes are committed after the `v0.1.33` tag and are not in any
published artifact. Build from source containing them and restart that build to
use them; a rebuild does not replace an already running process.

## Fixed

- Nothing yet.

## Changed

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
