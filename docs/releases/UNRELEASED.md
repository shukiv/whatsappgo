# Unreleased changes

These changes are committed after the `v0.1.22` tag and are not in any
published artifact. Build from source containing them and restart that build to
use them; a rebuild does not replace an already running process.

## Fixed

- A group where only admins send messages no longer offers its message box to
  everybody else, whose messages WhatsApp refused with "server returned error
  420" (GitHub issue #39). The window and the terminal client say "Only admins
  can send messages." in its place, and a reply, a dropped file or a pasted
  image cannot start one there. The box comes back if the group's admins let
  everybody send again.

## Changed

- Nothing yet.

## Known issues

- Nothing yet.
