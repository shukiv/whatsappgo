# Unreleased changes

These changes are committed after the `v0.1.17` tag and are not in any
published artifact. Build from source containing them and restart that build to
use them; a rebuild does not replace an already running process.

## Fixed

- Photos and stickers that WhatsApp's servers no longer have can come back
  from the phone. When the phone sent one again, the download refused it if
  it was not byte for byte the file first sent - and of 13 photos and stickers
  asked for on 2026-12-07, 7 came back like that. Such a copy is now accepted
  when the message's key opens it, which is what proves it came from the
  phone. The background download also asks the phone for photos and stickers
  it cannot get otherwise: each one once ever, at most 100 in a run, a second
  and a half apart. Voice notes and videos are not asked for; the phone had
  none of the 24 asked for. This is a background-service change.

## Changed

- Nothing yet.

## Known issues

- Nothing yet.
