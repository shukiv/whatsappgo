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
- The terminal client is meant to draw correctly in TWin and on the Linux
  console (GitHub issue #40). There it leaves out the invisible direction marks
  that TWin showed as boxes, with the rows out of place, draws each
  conversation's round picture as a coloured square with its initials, since
  neither has the braille dots of the round one, and puts words in place of
  the pictures on the message bar, in voice note previews and in the file
  browser. Other terminals are unchanged. It has not been tried in TWin itself.
- The Linux AppImage tells AppImage managers such as Gear Lever its version,
  and where to find updates: the latest GitHub release, which now also carries
  a `.zsync` file beside the AppImage (GitHub issue #38).

## Changed

- Nothing yet.

## Known issues

- Nothing yet.
