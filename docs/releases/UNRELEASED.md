# Unreleased changes

These changes are committed after the `v0.1.28` tag and are not in any
published artifact. Build from source containing them and restart that build to
use them; a rebuild does not replace an already running process.

## Fixed

- A picture in a conversation opened from its notification no longer stays
  on Download, with "Loading the full photo..." that never finishes. WhatsApp
  can name a person by either of two addresses, and the notification carried
  the one the message arrived under, not the one the conversation is kept
  under. The picture was fetched, then dropped on its way to the window,
  until the conversation was opened again from the list. A new message now
  takes the conversation's own address before it is shown or announced.
  Only the background service changes.

## Changed

- Nothing yet.

## Known issues

- Nothing yet.
