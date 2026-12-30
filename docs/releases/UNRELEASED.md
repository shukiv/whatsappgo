# Unreleased changes

These changes are committed after the `v0.1.34` tag and are not in any
published artifact. Build from source containing them and restart that build to
use them; a rebuild does not replace an already running process.

## Fixed

- On Android, the first voice message asks for the microphone. Before, the
  app never asked, so nothing could be recorded until the microphone was
  allowed by hand in Android's settings; refused, it now says where to allow
  it.
- Contact info no longer shows an empty About heading with a copy button
  when the person's About is only spaces or invisible marks.

## Changed

- New chat's search box sits right under the header with WhatsApp Web's
  spacing, and the "(You)" row's default picture takes Web's colour from this
  account's LID, which `status.get` now gives as `user_lid`.

## Known issues

- On Android, swiping the app away from the recent apps stops its connection,
  and its notifications, until it is opened again.
