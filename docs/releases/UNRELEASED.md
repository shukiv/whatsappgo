# Unreleased changes

These changes are committed after the `v0.1.26` tag and are not in any
published artifact. Build from source containing them and restart that build to
use them; a rebuild does not replace an already running process.

## Fixed

- A scheduled message someone sends you no longer disappears. WhatsApp
  delivers it locked when it is scheduled, and WhatsAppGo cannot unlock it
  yet, so the chat now shows "Scheduled message" with an unread mark and a
  notification instead of nothing. Read the words on your phone at the time
  it was set for. If the sender cancels it, the marker turns into a deleted
  message. The background service and both clients change.

## Changed

- In the terminal client the "↩ Reply" button now follows the mouse: it
  shows on the message you point at, and a click starts a reply to that
  message, also while you are writing. With the mouse away from the
  messages it stays on the message the keys are on, as before. Only the
  terminal client changes.

## Known issues

- The words of a scheduled message cannot be read in WhatsAppGo, and the
  marker appears when the message was scheduled, before your phone shows it.
