# Unreleased changes

These changes are committed after the `v0.1.33` tag and are not in any
published artifact. Build from source containing them and restart that build to
use them; a rebuild does not replace an already running process.

## Added

- `whatsappctl` has short commands for common actions, in the shape of
  [wacli](https://github.com/openclaw/wacli): `messages react`, `revoke`, `pin`
  and `unpin`, `chats mark-read`, `groups info` and `groups create`.
- `whatsappctl --read-only` (or `WHATSAPPCTL_READONLY=1`) refuses anything that
  can change WhatsApp or local data, for agents that should only read.
- `whatsappctl events --webhook URL` POSTs each event to a web service, signed
  with an HMAC when a secret file is given.
- `whatsappctl doctor` says whether the app is running, linked and connected.

## Fixed

- The API now marks clearing a chat, setting disappearing messages, exporting
  a chat and adding to Favorites as changes, so the MCP server labels them
  `[mutating]` and read-only mode refuses them.

## Changed

- `whatsappctl messages` rejects stray arguments instead of ignoring them.

## Known issues

- Nothing yet.
