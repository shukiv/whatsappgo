# Unreleased changes

These changes are committed after the `v0.1.27` tag and are not in any
published artifact. Build from source containing them and restart that build to
use them; a rebuild does not replace an already running process.

## Fixed

- An AppImage that Gear Lever or AppImageLauncher has added to the menu no
  longer shows up there twice (GitHub issue #58). WhatsAppGo still adds a
  downloaded AppImage to the menu by itself, but not when it is started with
  `DESKTOPINTEGRATION` set, as Gear Lever does, or when another menu entry
  already starts the same file. Then it removes the entry it wrote before.
  Only the desktop app changes.

## Changed

- Nothing yet.

## Known issues

- Nothing yet.
