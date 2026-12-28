# Unreleased changes

These changes are committed after the `v0.1.29` tag and are not in any
published artifact. Build from source containing them and restart that build to
use them; a rebuild does not replace an already running process.

## Fixed

- The AppImage starts on Ubuntu 22.04 again. It was built on Ubuntu 24.04
  and needed glibc 2.38, so on 22.04 (glibc 2.35) it exited at once with
  "GLIBC_2.38 not found"; that is also why the AppImage catalog turned it
  down. It is now built on Ubuntu 22.04, and every build is tested the way
  the catalog tests it: on 22.04, with no network, it has to show its window.

## Changed

- Nothing yet.

## Known issues

- Nothing yet.
