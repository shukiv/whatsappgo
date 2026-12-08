# Unreleased changes

These changes are committed after the `v0.1.19` tag and are not in any
published artifact. Build from source containing them and restart that build to
use them; a rebuild does not replace an already running process.

## Fixed

- Nothing yet.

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
