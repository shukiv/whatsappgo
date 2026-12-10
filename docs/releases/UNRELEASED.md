# Unreleased changes

These changes are committed after the `v0.1.19` tag and are not in any
published artifact. Build from source containing them and restart that build to
use them; a rebuild does not replace an already running process.

## Fixed

- The chat list no longer goes blank when its scroll bar is dragged down. A
  chat moving to the top while the reader is further down grows the list
  upward, and the drag left that out, so after a few messages it parked the
  list past its last row. The same miscount stopped the list from loading its
  next page.
- Scrolling the chat list with a mouse wheel moves it a fixed step per notch,
  as the conversation already did. Qt's own wheel handling sped up and slowed
  down with how fast the wheel turned, moved uneven distances, and kept
  drifting after the wheel stopped.
- A chat list scrolled past its first 500 conversations keeps them. A refresh,
  which runs whenever a message arrives, asked for at most 500 and cut the rest
  off, leaving an empty list under the reader. It now asks in pieces of 500
  for everything loaded.
- A video sent from WhatsAppGo shows its picture on the computer that sent it.
  The still sent with the video was not kept for the sender's own copy, so
  that computer drew the video as an empty dark box.
- A stored video is drawn from a frame of its own file, as the phone draws it,
  instead of from the still in the message, which is at most 160 pixels and
  looked blurred. This also gives videos sent before this fix their picture.
  The frames are kept in WhatsAppGo's cache, readable only by this user.
- A video shows a camera and its length in the corner, as in WhatsApp.

## Changed

- GIFs move, as they do in WhatsApp. A GIF in a conversation plays by itself,
  looping silently, while it is on screen and stored on this computer; a click
  pauses it. Before, every GIF waited for a click, and only one played at a
  time. The GIF picker's results move in the grid too, instead of showing one
  still frame each: every tile downloads the provider's small GIF version, at
  most 4 MiB, and keeps the still if that cannot be read. Animated stickers
  still play on a click.

## Known issues

- Nothing yet.
