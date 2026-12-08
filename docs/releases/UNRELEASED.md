# Unreleased changes

These changes are committed after the `v0.1.17` tag and are not in any
published artifact. Build from source containing them and restart that build to
use them; a rebuild does not replace an already running process.

## Fixed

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
