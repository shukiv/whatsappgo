# Unreleased changes

These changes are committed after the `v0.1.35` tag and are not in any
published artifact. Build from source containing them and restart that build to
use them; a rebuild does not replace an already running process.

## Fixed

- Voice recordings no longer collect in the shared temporary folder. A
  recording is made in the app's own cache folder, which only its user can
  read, and deleted once it is sent, canceled or too short; anything left by
  a crash goes at the next start. A recording stops, and sends nothing, after
  15 minutes, when the window is closed to the tray and when the app quits.
  Before, a recorder left running went on for hours, and one filled the disk.
  Files that older versions left in /tmp as whatsappgo-voice-*.ogg are not
  removed by this version: they can be deleted by hand.

## Changed

- Nothing yet.

## Known issues

- On Android, swiping the app away from the recent apps stops its connection,
  and its notifications, until it is opened again.
