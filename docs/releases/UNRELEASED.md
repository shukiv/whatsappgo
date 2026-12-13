# Unreleased changes

These changes are committed after the `v0.1.20` tag and are not in any
published artifact. Build from source containing them and restart that build to
use them; a rebuild does not replace an already running process.

## Fixed

- A minimized window could not be brought back on GNOME. With a tray, the
  window was hidden in the tray when minimized, and GNOME then minimized it
  again each time it was shown, so the tray icon, its **Open WhatsAppGo** and
  a second launch all did nothing. A minimized window now stays in the dock
  and the window switcher, as in any other app, and the tray brings it back.
  Closing the window still keeps WhatsAppGo running in the tray.

## Changed

- Nothing yet.

## Known issues

- Nothing yet.
