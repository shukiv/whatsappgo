# Unreleased changes

These changes are committed after the `v0.1.33` tag and are not in any
published artifact. Build from source containing them and restart that build to
use them; a rebuild does not replace an already running process.

## Fixed

- Nothing yet.

## Changed

- The source builds an Android app (`packaging/android/build.sh`), with the
  background service running inside it. No release carries it yet; see
  "Android" in docs/CROSS_PLATFORM.md for what is missing.
- The Android app notifies new messages, and stays connected in the
  background for them. A tap on one opens its chat.

## Known issues

- On Android, swiping the app away from the recent apps stops its connection,
  and its notifications, until it is opened again.
