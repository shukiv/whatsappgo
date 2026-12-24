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
- The terminal client now takes the mouse on the Linux console, outside a
  desktop, while `gpm` is running (GitHub issue #45). The fix in v0.1.25 did
  not work: it asked the console for mouse reports, but `gpm` never has the
  console send them. The terminal client now connects to `gpm` itself, as
  programs built with `gpm`'s library do. Clicks and the wheel work there, and
  the "↩ Reply" button follows the pointer. A click with Shift held still
  selects text, as `gpm` does. Only the terminal client changes.
- An animated sticker WhatsApp draws with Lottie no longer shows as "Sticker
  unavailable" with a Retry button that could never help. The desktop app
  shows the still picture WhatsApp sends with it, and "Animated sticker" when
  there is none. Only the desktop app changes.

## Changed

- Nothing yet.

## Known issues

- On the Linux console, Hebrew shows as squares until the console has a font
  with Hebrew letters, such as
  `setfont /usr/share/consolefonts/Hebrew-Fixed16.psf.gz` on Debian and
  Ubuntu. Emoji show as squares there whatever the font.

- Animated stickers drawn with Lottie do not play in WhatsAppGo yet, and the
  sticker's emoji is not shown beside "Animated sticker".
