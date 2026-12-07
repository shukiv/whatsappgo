# Unreleased changes

These changes are committed after the `v0.1.17` tag and are not in any
published artifact. Build from source containing them and restart that build to
use them; a rebuild does not replace an already running process.

## Fixed

- The photos in a chat's shared content and in the media from all chats
  looked blurred, as if they had never been downloaded, even when they were
  stored on this computer. Each tile drew the small preview that comes inside
  the message - about 33 by 60 pixels - stretched to the tile. Tiles now draw
  the stored photo, and fall back to the preview only while nothing is stored
  or when the stored file cannot be read. Videos and GIFs still show their
  preview, which is larger (about 90 by 160).

## Changed

- Nothing yet.

## Known issues

- Nothing yet.
