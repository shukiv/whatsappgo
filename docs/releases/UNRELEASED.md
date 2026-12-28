# Unreleased changes

These changes are committed after the `v0.1.31` tag and are not in any
published artifact. Build from source containing them and restart that build to
use them; a rebuild does not replace an already running process.

## Fixed

- On a touch screen, tapping a chat in the list opened its menu as well as the
  chat, because a finger has no buttons and passed the right-click check.

## Changed

- The window works on a phone or a portrait screen. It can be 360 pixels wide,
  its first size fits the screen, and below 760 pixels it shows one pane
  at a time: the chat list, or the open chat with a back arrow (Escape works
  too). The other sections show their list alone, and the list's settings and
  report buttons move into its menu.
- Holding a chat or a message opens its menu, and a message's reactions with
  it. With a mouse, holding the button on a chat does the same.
- The terminal client shows the list or the conversation, not both, in a
  terminal narrower than 80 columns; Esc or the `‹` at the top goes back.

## Known issues

- Nothing yet.
