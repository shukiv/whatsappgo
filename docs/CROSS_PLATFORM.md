# Running on Linux, Windows and macOS

Audited and ported on 2026-09-05; build status updated on 2026-09-07 after the
v0.1.6 cross-platform CI and release builds. This document records what was
wrong, what changed, and what is still unverified.

## Where it stands

| | Linux | Windows | macOS |
| --- | --- | --- | --- |
| Daemon compiles | yes | yes | yes |
| Daemon and client can talk | Unix socket | named pipe | Unix socket |
| Directories resolve | XDG | `%AppData%` / `%LocalAppData%` | `~/Library` |
| Notifications | freedesktop service | desktop client | desktop client |
| Qt client compiles | yes | yes, CI | yes, CI |
| Packaging | deb, rpm, flatpak, AppImage | ZIP + Inno Setup | .app + DMG |

Built and tested here on Linux. Windows and macOS desktop builds, tests and
packaging passed CI for v0.1.6; they are not run on this development machine.
That verifies compilation and automated behavior, not interactive use on a
physical Windows or macOS desktop. Treat first-run behavior there as unverified.

## What was actually blocking it

### One compile error on Windows

`internal/notify` used `syscall.Stat_t` to check that a notification-daemon
binary is owned by root or the current user before executing it. That was the
only thing in the whole module that did not compile for `GOOS=windows`.

The D-Bus backend is Linux-only in every other respect too, so the file is now
`//go:build linux` and `desktop_other.go` provides a `NewDesktop` that declines.
Nothing was weakened: the ownership check still runs where it means something.

### The runtime directory

`config.ResolveProfile` refused to start without `XDG_RUNTIME_DIR`, which
neither Windows nor macOS sets. It is now per-platform, in `paths_linux.go`,
`paths_darwin.go` and `paths_windows.go`:

- Linux keeps the hard requirement. `XDG_RUNTIME_DIR` is the only directory a
  session guarantees to be per-user, mode 0700 and cleared at logout, and the
  socket's access control rests on all three.
- macOS uses `~/Library/Application Support`, beside the databases. `$TMPDIR`
  (`/var/folders/…`) is the closer analogue — macOS creates it per user with
  mode 0700 — but the system's periodic cleaner deletes files there by age, and
  a bound socket it removed would strand the daemon on a path no client can
  reach. The path also has to match what `desktop/src/rpcclient.cpp` computes,
  and naming the directory outright on both sides is what stops them drifting;
  `QStandardPaths::RuntimeLocation` is deliberately not consulted on macOS.
  macOS caps `sun_path` at 104 bytes, and a test asserts the result fits.
- Windows uses `%LocalAppData%`, and the RPC transport does not use it at all.

Data and cache directories follow the platform as well — `~/Library/Application
Support` and `~/Library/Caches` on macOS, `%AppData%` and `%LocalAppData%` on
Windows. `XDG_DATA_HOME` and `XDG_CACHE_HOME` still win everywhere, because that
is how the tests and sandboxed runs redirect a whole profile.

`desktop/src/rpcclient.cpp` mirrors all of this. The two implementations must
stay in step: a mismatch is a client showing an empty account whose data the
daemon is writing somewhere else.

### The transport, on Windows only

The daemon listened with `net.Listen("unix", …)`; the client uses
`QLocalSocket`. On Unix both are AF_UNIX, so macOS needed nothing. On Windows
`QLocalSocket` is a named pipe ([Qt docs](https://doc.qt.io/qt-6/qlocalsocket.html))
and the two do not interoperate.

`internal/rpc/transport_windows.go` now listens with `go-winio`'s `ListenPipe`.
Two details matter:

- **Access control.** A pipe created with a default security descriptor is
  reachable by every account on the machine, and reaching it means driving the
  WhatsApp session. The listener attaches `D:P(A;;GA;;;<user SID>)`: a protected
  DACL whose only entry is the account running the daemon. That is the Windows
  equivalent of the 0600 socket on Unix.
- **Naming.** The pipe namespace is machine-wide, so the name carries the
  current user (`config.PipeUserSegment`). Two people signed in at once must not
  collide. `desktop/src/rpcclient.cpp` repeats the same transformation, and the
  two have to keep matching.

`ListenPipe` asks for the first pipe instance, so a second daemon fails to start
rather than silently splitting clients between two processes — the same
behaviour `removeStaleSocket` gives on Unix.

### Notifications

`internal/notify` is D-Bus plus `/usr/bin/paplay`, and there is no equivalent
off Linux. Rather than write three Go backends, notification *display* moved to
the client for the platforms that need it:

- `notify.Notifier` gained `Presents() bool`.
- The `notification.received` event carries `handled: "1"` when the daemon
  already showed the message itself.
- `RpcClient` raises `notificationRequested` only for unhandled ones, and
  `main.cpp` shows them through `QSystemTrayIcon::showMessage`. Clicking one
  opens the chat.

Linux is unchanged: the freedesktop service still draws every notification, and
the client stays quiet. The visible difference elsewhere is that notifications
arrive only while WhatsAppGo is running — neither Windows nor macOS lets a
background helper post a notification on behalf of an app that is not there.

If D-Bus is missing on a Linux machine, the client now presents notifications
instead of the user getting none. That is an improvement, not a regression.

### The Qt client

All seven Qt modules ship on all three platforms. The dead Kirigami dependency
was removed first, so nothing KDE-specific remains in the build.

Two changes:

- `daemonExecutable()` looks for `whatsappd.exe` on Windows.
- The Qt Quick Controls style is `org.kde.desktop` on Linux and **Fusion**
  everywhere else. Almost every control here is drawn by the application's own
  QML against `Theme.qml`; a native style would restyle only the few primitives
  underneath and make those the one part of the window that does not match
  WhatsApp. Fusion leaves them neutral, so all three platforms render the same
  design. `QT_QUICK_CONTROLS_STYLE` still overrides it.

`CMakeLists.txt` now builds a `.app` bundle on macOS with the daemon beside the
client in `Contents/MacOS`, a `WIN32_EXECUTABLE` on Windows so no console window
appears behind it, and installs freedesktop metadata only on Linux.

## The daemon leak, found on the way

Thirteen `whatsappd --profile default` processes were alive on the development
machine at once. The cause was in `RpcClient::startBackendForProfile`:

```cpp
// A crashed process can leave its filesystem socket behind. This method is
// called only after connecting failed, so no live listener owns the path.
QLocalServer::removeServer(socketPathForProfile(profile));
```

The comment's premise is wrong. A refused connection does not prove the daemon
is gone — a full listen backlog refuses too. Unlinking a bound Unix socket does
not disturb the process holding it: it keeps accepting on an inode with no name,
holds its SQLite handles open, and is unreachable. Every retry left one more
behind, and several daemons with `SetMaxOpenConns(1)` each on one database is a
contention bug waiting to happen.

Fixed on both sides, because either one alone leaves a hole:

- The client probes first (`RpcClient::backendIsListening`) and only clears a
  path that answers nobody.
- The daemon watches the socket it bound (`watchListener` in
  `internal/rpc/transport_unix.go`) and stops when it is unlinked or replaced,
  so an orphan created any other way heals itself within five seconds.

## Tests

Added. Every one below was verified by removing its fix and watching it fail,
except the macOS-only path test, which cannot run on this machine:

- `internal/rpc`: a daemon whose socket is unlinked stops; one that still owns
  its socket keeps serving; a second daemon cannot take a served socket.
- `internal/config`: XDG variables win on every platform; defaults follow the
  platform; Linux still refuses to run without a runtime directory; on macOS the
  socket lands in Application Support and fits inside `sun_path`.
- `internal/notify`: `Presents()` is false for the no-op notifier and for the
  off-Linux stub, true for the freedesktop backend.
- `desktop-notification-routing`: a handled notification stays out of the
  client, an unhandled one reaches it with its chat, title and body.
- `desktop-backend-probe`: a served socket reads as live, a missing or
  unserved path does not.

`make cross` compiles and vets the module for Linux, Windows and both macOS
architectures. CI runs the same matrix, plus full Qt builds and ctest on
`windows-latest` and `macos-latest`. `go test -race ./...` is clean; the poll
interval the socket watcher uses is a field on the server rather than a package
variable precisely so the tests cannot race it.

## Still open

- The Qt build on Windows and macOS has only ever run in CI, never on a real
  desktop of either. Expect first-run problems that no cross-compile can show.
- Signing is wired but unexercised: no Developer ID certificate and no Windows
  code-signing certificate were available here, so both scripts fall back to
  producing unsigned output with a warning.
- Notification click-to-open is implemented through the tray icon, which needs
  the client running. There is no equivalent of the Linux path that wakes the
  application from a notification when it is closed.

## Android

The Android app is the same window, built with Qt for Android, and the same
daemon. Releases carry it as a beta, `WhatsAppGo-android-arm64.apk`, for arm64
phones with Android 9 or newer, signed with the project's release key (see
"Android (beta)" in the README for its certificate).

- **The daemon runs inside the app.** An app may not start a program it wrote,
  and Android kills the processes an app starts. So `cmd/whatsappd` is built
  as a shared library (`-buildmode=c-shared`), and `cmd/whatsappd/android.go`
  exports `WhatsAppGoStartDaemon` and `WhatsAppGoStopDaemon`. The window calls
  them where the desktop starts and stops a process. The daemon still listens
  on the account's socket, so nothing else in the window changes. Its log
  names chats and contacts, so like the desktop's it is thrown away unless
  asked for: `adb shell setprop debug.whatsappgo.logs 1` before the app starts
  sends it to logcat under the tag `whatsappd`, with the WhatsApp library's
  own log at INFO (its stdout goes nowhere on Android otherwise).
- **What stays on the phone.** An account's files hold its linked-device keys,
  and a copy restored on another phone is the same device twice, which
  WhatsApp unlinks. `packaging/android/package/AndroidManifest.xml` turns off
  backup and the transfer to a new phone.
- **Notifications, and the connection in the background.** Go counts Android
  as Linux, but there is no session bus to post a notification on, and the
  window cannot post them: Qt stops its event loop while the app is in the
  background. So `android.go` sets the daemon's notifier to one that calls a
  function the app registers (`WhatsAppGoSetNotificationHandler`), which
  posts through `Notifications.java` straight from the daemon's thread. The
  notification crosses as one JSON object (`cmd/whatsappd/android_payload.go`)
  that also names the posting daemon's socket. It posts nothing while the app
  is on screen, keeps one conversation notification per chat with its latest
  unread messages, opens the chat when tapped, and clears them all when the
  app is opened. Reply, Mark as read and Mute go from `NotificationActions.java`
  to that daemon's socket directly, since Qt is not running then.
  `ConnectionService.java` is a foreground service that does nothing but keep
  the process, and the connection in it, from being frozen; it shows a
  "Connection" notification that its channel can hide. The first launch asks
  for the notification permission, the next one asks to be let off battery
  optimisation, which keeps the connection open while the phone sleeps.
- **No arguments.** Qt turns the `applicationArguments` extra of the intent that
  starts the app into its arguments, and any app can start it with one. So on
  Android `main.cpp` reads none: the desktop's options remove accounts and run
  tests.
- **The directories.** Android has no XDG directories. `main.cpp` sets
  `XDG_DATA_HOME`, `XDG_CONFIG_HOME`, `XDG_CACHE_HOME` and `XDG_RUNTIME_DIR` to
  the app's own storage. The window then reads them as on Linux, and hands the
  same ones to the daemon. Go in a library does not see the environment the
  app sets, which is why they are passed in and not inherited.
- **Building.** `packaging/android/build.sh` builds the library with the NDK and
  the app with Qt for Android. It needs `QT_ANDROID` (Qt for Android,
  arm64), `QT_HOST` (the desktop Qt of the same version), `ANDROID_SDK_ROOT`
  and `ANDROID_NDK_ROOT`. Without `QT_ANDROID_KEYSTORE_PATH` and its three
  companions, the APK is unsigned.
- **The hardware renderer.** On the desktop `main.cpp` makes Qt Quick draw in
  software. On Android it does not: a software window there still reaches the
  screen through a GLES context made for a raster surface, which phone and
  emulator drivers refuse (`EGL_BAD_MATCH`, "Failed to create QRhi for
  QBackingStoreRhiSupport"), and the window stays blank.
- **arm64 only.** An x86_64 build does not run: modernc's libc, under the
  store, calls `lstat` on x86_64, and Android's seccomp filter kills an app
  that does (`SIGSYS`, `SYS_SECCOMP`, syscall 6). arm64 has no `lstat` and
  takes `newfstatat`.
- **CI.** `.github/workflows/android.yml` builds the arm64 APK, signs a copy
  with a key made for the run, and starts it on an x86_64 emulator, through
  Android's ARM translation, with `packaging/android/smoke.sh`. That checks the
  daemon inside the app says it is listening, the app stays up and something
  is drawn in the middle of its window. It then sends the app to the
  background and has the daemon post a test notification
  (`debug.whatsappgo.notify_test`), checks that it shows, and that opening the
  app clears it while the connection service keeps running. It keeps the log
  and the screenshots. For a release, a separate `sign` job signs the APK with
  the release key, checks its certificate against the published one and
  uploads it to the release.

What a linked device cannot do, on a phone or a computer:

- Settings > Account: changing the number, deleting the account, asking for
  the account's information, two-step verification, passkeys and the email
  address belong to the phone WhatsApp was registered on.
- Linked devices: WhatsAppGo is one itself, and cannot link or list others.
- Subscriptions, Parental controls, Accounts Center and live location, which
  WhatsApp Web does not offer either.
- The default message timer chosen on another device: WhatsAppGo can set the
  account's default, but nothing tells it the current one.

Not done yet:

- Broadcast lists, events and "Invite a friend".
- Calls. WhatsAppGo places and answers no calls on any system. The Calls
  tab lists the call records WhatsApp synchronises, and an incoming call can
  raise an alert; answer it on the phone that has WhatsApp.
- A notification that stays. WhatsApp's own app wakes on a push from Google
  or WhatsApp's servers; WhatsAppGo has no such push, so it holds its
  connection open in a foreground service, and Android shows a notification
  for every foreground service. Its "Connection" channel can be hidden in
  Android's settings for the app.
- Staying connected after the app is swiped away from the recent apps. Qt
  6.9's activity ends the process when it is destroyed (`System.exit` in
  `QtActivityBase.onDestroy`), daemon and service with it, so notifications
  stop until the app is opened again.
- Voice messages on Android 9. Qt's FFmpeg for Android has no Opus encoder,
  so from Android 10 on, Android's own recorder (`VoiceRecording.java`)
  writes the Ogg Opus WhatsApp's apps require. Android 9's recorder cannot,
  and the daemon refuses a voice message that is not Ogg Opus, because
  WhatsApp's apps drop it without a word.
- libwebp for Android, so animated stickers show a still frame.
- Trimming the permissions Qt Multimedia adds that the app does not use:
  camera, Bluetooth and storage. The microphone is asked for before the first
  voice message.
