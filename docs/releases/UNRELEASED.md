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

- WhatsAppGo stopped connecting on 2026-12-07 and the window said only
  "not connected to WhatsApp yet". WhatsApp began refusing the client version
  built into the WhatsApp library this app uses, 2.3000.1045649367, and the
  background service neither said so nor tried again. It now asks WhatsApp Web
  for the version it serves before connecting, and when WhatsApp refuses a
  version it tries once more with a newer one if there is one; otherwise the
  connection state says the version was refused. This is a background-service
  change: a `whatsappd` installed separately - the one the MCP server runs -
  has to be this build too.

## Changed

- Nothing yet.

## Known issues

- Nothing yet.
