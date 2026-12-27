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
- The last seen at the top of a conversation changes again instead of
  keeping a time from hours before. After a reconnect while an earlier
  sync was still running, WhatsAppGo stopped telling WhatsApp it was
  online, and WhatsApp seems to send nobody's last seen to a device that
  is not. Now every connection says so and asks again for the people whose
  conversations were opened last, and coming back to the window asks again
  for the open conversation, at most once a minute. The background service
  and the desktop app change.

## Changed

- The AppImage carries a PNG icon at its top (`.DirIcon`), the one file
  managers and the AppImage catalog show for it. Until now it had only the
  SVG, which neither accepts. Only the AppImage changes.

## Known issues

- The last-seen fix was checked with tests that record what WhatsAppGo
  sends, not yet against WhatsApp with a live account.
