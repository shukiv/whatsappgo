# Unreleased changes

These changes are committed after the `v0.1.33` tag and are not in any
published artifact. Build from source containing them and restart that build to
use them; a rebuild does not replace an already running process.

## Fixed

- Nothing yet.

## Changed

- whatsmeow, the library that speaks WhatsApp's protocol, is updated from its
  2026-08-28 commit to its 2026-12-22 one, with the libraries it needs. The
  first start migrates the session database by one step, which adds a column
  the older version ignores, so an older build still opens it. Blocked
  contacts are now listed by both their LID and their phone number, so Block
  and Unblock show correctly in either kind of chat.

## Known issues

- Nothing yet.
