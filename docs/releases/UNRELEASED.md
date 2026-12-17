# Unreleased changes

These changes are committed after the `v0.1.23` tag and are not in any
published artifact. Build from source containing them and restart that build to
use them; a rebuild does not replace an already running process.

## Fixed

- A profile that WhatsApp logged out can be linked again at once, with a QR
  code or a phone code. Before, linking failed with "invalid use of deleted
  device" until WhatsAppGo, or the background service, was restarted.

## Added

- A desktop notification says when WhatsApp logs a profile out, with the
  reason WhatsApp gave. Before, nothing showed it until the profile was
  opened.
- Each profile records when it was linked and logged out, and the reason code
  WhatsApp gave for a logout, in `account.log` in its data folder. The reason
  is also in `status.get` as `last_error` while the profile is logged out.

## Changed

- Nothing yet.

## Known issues

- Nothing yet.
