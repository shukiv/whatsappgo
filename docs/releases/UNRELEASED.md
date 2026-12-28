# Unreleased changes

These changes are committed after the `v0.1.32` tag and are not in any
published artifact. Build from source containing them and restart that build to
use them; a rebuild does not replace an already running process.

## Fixed

- Nothing yet.

## Changed

- The source builds an Android app (`packaging/android/build.sh`), with the
  background service running inside it. No release carries it yet; see
  "Android" in docs/CROSS_PLATFORM.md for what is missing.
- An AppImage for arm64 Linux, `WhatsAppGo-aarch64.AppImage`, for Linux
  phones and other arm64 machines (GitHub issue #75). It needs glibc 2.38 or
  newer: Debian 13 (Mobian), Ubuntu 24.04, Fedora 39, Arch and Manjaro run it,
  Debian 12 does not. The in-app updater finds it on arm64.

## Known issues

- The arm64 AppImage was started on GitHub's arm64 Ubuntu 24.04 machines with
  no network, where its window came up; not yet on a phone.
