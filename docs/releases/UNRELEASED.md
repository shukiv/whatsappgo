# Unreleased changes

These changes are committed after the `v0.1.24` tag and are not in any
published artifact. Build from source containing them and restart that build to
use them; a rebuild does not replace an already running process.

## Fixed

- The terminal client answers the mouse on the Linux console, outside a
  desktop, when `gpm` is running (GitHub issue #45). The console ignored the
  mouse modes the client asked for and reports clicks only in an older one,
  which the client now asks for as well. The console reports no wheel, so the
  keys still scroll there.

## Changed

- Nothing yet.

## Known issues

- Nothing yet.
