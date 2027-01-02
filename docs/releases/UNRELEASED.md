# Unreleased changes

These changes are committed after the `v0.1.35` tag and are not in any
published artifact. Build from source containing them and restart that build to
use them; a rebuild does not replace an already running process.

## Fixed

- Test builds from CI call themselves after the release they follow, such as
  v0.1.35-3-g1234567, and are offered the next release. They called
  themselves by a bare commit id, which is never offered an update.

## Changed

- The Android app downloads and installs updates itself. When a new release
  is out, the app offers it, downloads the APK, checks it against the
  release's SHA256SUMS and hands it to Android's installer, which asks before
  it installs. This needs a new Android permission, **Install unknown apps**
  (`REQUEST_INSTALL_PACKAGES`): Android asks for it the first time, and
  nothing is installed without it. Until now the app could only open the
  release page. The update keeps the link and the chats, because every
  release is signed with the same key.

## Known issues

- On Android, swiping the app away from the recent apps stops its connection,
  and its notifications, until it is opened again.
