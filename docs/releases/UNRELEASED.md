# Unreleased changes

These changes are committed after the `v0.1.27` tag and are not in any
published artifact. Build from source containing them and restart that build to
use them; a rebuild does not replace an already running process.

## Fixed

- The terminal client now takes the mouse on the Linux console, outside a
  desktop, while `gpm` is running (GitHub issue #45). The fix in v0.1.25 did
  not work: it asked the console for mouse reports, but `gpm` never has the
  console send them. The terminal client now connects to `gpm` itself, as
  programs built with `gpm`'s library do. Clicks and the wheel work there, and
  the "↩ Reply" button follows the pointer. A click with Shift held still
  selects text, as `gpm` does. Only the terminal client changes.

## Changed

- Nothing yet.

## Known issues

- On the Linux console, Hebrew shows as squares until the console has a font
  with Hebrew letters, such as
  `setfont /usr/share/consolefonts/Hebrew-Fixed16.psf.gz` on Debian and
  Ubuntu. Emoji show as squares there whatever the font.
