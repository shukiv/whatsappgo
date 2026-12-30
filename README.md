<p align="center">
  <img src="assets/whatsappgo-logo.svg" alt="WhatsAppGo logo" width="360">
</p>

<h1 align="center">WhatsAppGo</h1>

<p align="center">
  <strong>An unofficial, native WhatsApp client for Linux, Windows and macOS,
  with a terminal client and a local API for scripts and AI assistants.</strong><br>
  Qt 6 and QML on the outside, Go and
  <a href="https://github.com/tulir/whatsmeow">whatsmeow</a> underneath.
  No browser inside.
</p>

<p align="center">
  <a href="https://github.com/shukiv/whatsappgo/releases/latest"><img src="https://img.shields.io/github/v/release/shukiv/whatsappgo" alt="Latest release"></a>
  <a href="https://github.com/shukiv/whatsappgo/actions/workflows/ci.yml"><img src="https://github.com/shukiv/whatsappgo/actions/workflows/ci.yml/badge.svg" alt="CI status"></a>
  <a href="https://github.com/shukiv/whatsappgo/releases"><img src="https://img.shields.io/github/downloads/shukiv/whatsappgo/total" alt="Downloads"></a>
  <img src="https://img.shields.io/badge/platforms-Linux%20%7C%20Windows%20%7C%20macOS-informational" alt="Platforms: Linux, Windows, macOS">
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-GPL--3.0--or--later-blue" alt="License: GPL-3.0-or-later"></a>
</p>

<p align="center">
  <a href="#install">Install</a> ·
  <a href="#quick-start">Quick start</a> ·
  <a href="#features">Features</a> ·
  <a href="#automation-and-the-local-api">API</a> ·
  <a href="docs/USER_GUIDE.md">User guide</a> ·
  <a href="#contributing">Contributing</a>
</p>

<p align="center">
  <img src="docs/images/desktop-light.png" width="100%"
       alt="The WhatsAppGo window in the light theme: the conversation list beside an open group chat with sender names, a quoted reply and reactions">
</p>
<p align="center">
  <img src="docs/images/desktop-dark.png" width="100%"
       alt="The WhatsAppGo window in the dark theme with a one-to-one conversation open">
</p>
<p align="center">
  <img src="docs/images/terminal-light.png" width="100%"
       alt="The terminal client in a light terminal: a search box and tabs above the conversation list, the account at its foot, and an open group chat with each writer in their own colour and a Reply tag on the selected message">
</p>
<p align="center">
  <img src="docs/images/terminal.png" width="100%"
       alt="The terminal client in a dark terminal: a search box and tabs above the conversation list, the account at its foot, and an open group chat with each writer in their own colour">
</p>
<p align="center"><sub>The window and the terminal client (<code>--tui</code>), each
in a light and a dark theme. Every name, number and message shown is made up.</sub></p>

> **Important:** WhatsAppGo is not affiliated with, authorized by, or endorsed
> by WhatsApp or Meta. Voice and video calls cannot be placed because the
> underlying protocol library does not implement them, and protocol changes can
> interrupt the rest at any time.
>
> **Your account is at risk.** WhatsApp's Terms of Service permit only its own
> applications. Connecting with a client built on a reverse-engineered protocol
> breaches those terms, whatever you use it for, and WhatsApp may ban the
> number rather than the software: the account is what it can reach. Automated
> or high-volume sending, unsolicited messages, scraping, bulk or repeated
> contact with people who have not asked to hear from you, and operating many
> accounts from one place are what actually get numbers banned, and the bot API
> here makes all of them easy to do by accident. A ban can take the phone
> number with it, including the account you use with WhatsApp's own app.
>
> Use it with a number you can afford to lose, for conversations you are a part
> of. There is no appeal process this project can offer you and no way to undo a
> ban from here.

## Contents

- [Why WhatsAppGo](#why-whatsappgo)
- [Install](#install)
- [Quick start](#quick-start)
- [Features](#features)
- [Automation and the local API](#automation-and-the-local-api)
- [Configuration](#configuration)
- [Local data](#local-data)
- [Uninstall](#uninstall)
- [Documentation](#documentation)
- [Contributing](#contributing)
- [Project layout](#project-layout)
- [Acknowledgements](#acknowledgements)
- [License](#license)

## Why WhatsAppGo

- **Native, not a web page.** The interface is Qt 6 and QML. There is no
  Chromium, WebKit, Electron, or WhatsApp Web page in the application.
- **One application, nothing to set up.** The window starts and owns its Go
  backend. There is no service or systemd unit to start by hand.
- **A window or a terminal.** The Linux AppImage also holds a terminal client
  (`--tui`) that needs no display, so it works over ssh too.
- **More than one account.** Each account is an isolated profile with its own
  tab, databases and socket.
- **Scriptable.** `whatsappctl` prints JSON, the backend answers on a local
  socket, and `whatsappmcp` offers the same methods to an AI assistant through
  the Model Context Protocol.
- **History on your computer.** Messages are kept in SQLite databases on this
  computer, and search runs over them there.

## Install

Every tagged version publishes a build for each system: an AppImage for Linux,
an installer and a portable ZIP for Windows, a disk image for Apple silicon
Macs, and, as a beta, an APK for Android phones. All of them are on the
[latest release](https://github.com/shukiv/whatsappgo/releases/latest) beside
`SHA256SUMS`.

The desktop binaries are **unsigned**: the checksum confirms that the download
arrived intact, not who built it. Building from source avoids the question. The
Android APK is signed; see below.

### Linux (AppImage)

The AppImage is one file and needs no build tools. Put it somewhere you can
write to, because an update installs itself by replacing that file.

```bash
mkdir -p ~/Applications && cd ~/Applications
curl -LO https://github.com/shukiv/whatsappgo/releases/latest/download/WhatsAppGo-x86_64.AppImage
curl -LO https://github.com/shukiv/whatsappgo/releases/latest/download/SHA256SUMS
sha256sum --ignore-missing -c SHA256SUMS
chmod +x WhatsAppGo-x86_64.AppImage
./WhatsAppGo-x86_64.AppImage
```

The checksum line has to print `WhatsAppGo-x86_64.AppImage: OK` before the file
is worth running. On a system without FUSE, start it with
`./WhatsAppGo-x86_64.AppImage --appimage-extract-and-run`.

On arm64 Linux, such as a phone running Mobian, Fedora or Manjaro ARM, a
Raspberry Pi 4 or 5, or an arm64 laptop, use `WhatsAppGo-aarch64.AppImage` in
the commands above instead. It needs glibc 2.38 or newer (Debian 13, Ubuntu
24.04, Fedora 39), so it does not start on Debian 12, nor on a Raspberry Pi
OS built on Debian 12. Systems built on musl, such as postmarketOS, cannot run
AppImages at all, and neither can Android, GrapheneOS included.

### Windows

`WhatsAppGo-Setup.exe` installs the application; `WhatsAppGo-windows-x64.zip` is
the same thing as a folder to unpack and run. Check either against `SHA256SUMS`
before running it.

They are unsigned, so SmartScreen warns about them and has to be told to
continue. Notifications behave differently here than on Linux: they are handed
to the desktop client rather than to a system service, so they appear only while
WhatsAppGo is running. The daemon and the client talk over a named pipe.

### macOS

`WhatsAppGo-arm64.dmg` is for **Apple silicon**; no Intel build is published,
because the Intel runner that produced one no longer exists. It is unsigned and
not notarised, so Gatekeeper refuses it until it is allowed through explicitly.
Notifications appear only while the application is running, as on Windows.

### Android (beta)

`WhatsAppGo-android-arm64.apk` is for 64-bit ARM phones with Android 9 or newer.
It needs no Google services, so it suits de-Googled systems such as GrapheneOS
too, though it has not been tried there yet. Install it as any downloaded APK.

Every release is signed with the same key, so later versions install over the
first; an APK signed with any other key cannot, and installing it would mean
removing WhatsAppGo, which unlinks the account. The certificate's SHA-256 is:

```
d0cf6a5747e2c99a5e3a6572db7f52fda74390aa54804a71bc7cf7efd79ec43e
```

`apksigner verify --print-certs WhatsAppGo-android-arm64.apk` prints it as the
"certificate SHA-256 digest", and AppVerifier checks it on the phone.

WhatsAppGo is a linked device there as on a computer: link it from WhatsApp on
your main phone, with the [pairing code](docs/USER_GUIDE.md#phone-pairing-code)
when the QR code is on the same screen. It stays connected in the background
with a notification of its own, and asks once to be left out of battery
optimisation so the system does not stop it. It is a beta: what is still
missing is listed under [Android](docs/CROSS_PLATFORM.md#android).

### Build from source

On Debian 13:

```bash
sudo apt-get update
sudo apt-get install -y build-essential cmake ninja-build pkg-config \
  qt6-base-dev qt6-declarative-dev qt6-multimedia-dev \
  qml6-module-org-kde-desktop qt6-gtk-platformtheme \
  qml6-module-qtquick-controls qml6-module-qtmultimedia

git clone https://github.com/shukiv/whatsappgo.git
cd whatsappgo
make desktop
./desktop/build/whatsappgo
```

`make desktop` builds the Go backend, builds the Qt application, and places the
backend beside the desktop executable. Starting the desktop executable starts
the backend automatically.

You need Go 1.26 or newer (an older Go with `GOTOOLCHAIN=auto` can fetch it),
CMake 3.22 or newer with a C++20 compiler, and Qt 6.5 or newer: Core, Gui,
Widgets, Quick, Quick Controls 2, Network, and Multimedia.
`make check-desktop-deps` checks them without changing the system.

For Fedora, Arch, per-user installation, system-wide installation, upgrades,
and uninstalling, see [Installing WhatsAppGo](INSTALL.md). Building from source
on Windows or macOS is covered there too: the steps above are for Linux.

## Quick start

### 1. Link your phone

Start WhatsAppGo. On the phone, open WhatsApp and choose
**Settings → Linked devices → Link a device**, then scan the QR code.
Phone-code pairing is there too: it accepts an international number without
`+`, spaces, or a leading zero.

### 2. Keep it running

On desktops with a system tray, closing the window keeps WhatsAppGo connected
in the tray. Choose **Quit WhatsAppGo** from its tray menu to stop the
application and every backend process that it owns.

### 3. Or use the terminal client

The Linux AppImage holds a terminal client as well:

```bash
./WhatsAppGo-x86_64.AppImage --tui
./WhatsAppGo-x86_64.AppImage --tui --profile work
```

It opens in place of the window and needs no display, so it also works over ssh
and on a machine with no desktop at all. If the window is running on the same
machine, the terminal client shares its background service; otherwise it starts
one itself and stops it again when it quits. A profile with no phone linked yet
opens on a linking screen: scan the QR code, which needs a terminal of about 70
by 43, or press `p` to get a code to type on the phone instead.

<details>
<summary>How it looks, its keys, and the Linux console</summary>

It has a look of its own, in a dark terminal or a light one: a search box
(`/`) and All, Unread and Groups tabs (`1` to `3`) above the list, the account
at its foot, and under the open conversation's name who is in the group or
when the person was last there. The keys that work at any moment are listed
along the bottom. Anything else on the line goes to the terminal client, such as
`--profile <name>` for another account. A terminal narrower than 80 columns
shows the list or the conversation, not both: opening a chat gives it the whole
width, and Esc or the `‹` at its top goes back to the list.

On the Linux console, outside a desktop, the terminal client takes the mouse
from `gpm` while it is running: clicks, the wheel, and the "↩ Reply" button
following the pointer. A click with Shift held still selects text, as `gpm`
does. The console draws only the letters its font has: for Hebrew, load a font
that has them, such as `setfont /usr/share/consolefonts/Hebrew-Fixed16.psf.gz`
on Debian and Ubuntu, or choose Hebrew in `sudo dpkg-reconfigure console-setup`
to keep it. Emoji show as squares there whatever the font.

</details>

## Features

**Messaging**

- text and media messages, voice notes, documents, replies, reactions, edits,
  delete-for-everyone, receipts, and typing indicators
- write a message now and send it later: pick a moment, see what a conversation
  still owes, and take any of it back before it goes (the app has to be running
  at that moment; a message whose time passed goes out at the next start)
- day separators through a conversation, and Up on an empty composer edits the
  last message you sent
- shared contacts and places as cards, with a phone number to message and a map
- link previews with title, description, and picture; a one-time YouTube
  metadata backfill repairs historical cards that arrived without thumbnails

**Media**

- inline photo, video, and sticker previews before the full file is fetched
- voice notes with the sender's waveform that play in place and run on to the next
- built-in audio and video playback; no browser or external player
- an in-app aspect-fit image viewer with zoom, copy, and save actions; media
  playback marks supported audio and video as played
- attachments fetched automatically for the conversation on screen, and stored
  in a database, so clearing the media cache loses nothing
- image copy/paste, native media preview, downloads, and cached avatars

**Conversations, groups and accounts**

- QR and phone-code account linking
- multiple isolated account profiles with top-level account tabs
- SQLite-backed history with 50-message pagination and message search
- phone-number/LID identity consolidation so one contact has one history
- chat filters, pinned and favorite conversations, groups, statuses, channels,
  communities, synchronized call records, and profile/settings screens
- followed channels open onto their posts in the conversation view, and
  communities you belong to through one of their groups are listed too
- group member management and permission-aware group name/description editing,
  with explicit Save, copyable details, and draft retention on errors
- a WhatsApp-style contact information drawer with phone/avatar details,
  synchronized mute/archive controls, shared-content counts, and separate
  Media, Documents, and Links views backed by SQLite history

**Desktop**

- a compact desktop shell measured against the installed WhatsApp Web PWA,
  including 64 px navigation/header geometry, responsive filter overflow, and
  menus that reposition inside the window instead of being clipped
- phones and portrait screens: down to 360 px wide the window shows one pane at
  a time with a way back, and a held finger opens a chat's or a message's menu
- native system notifications with sender avatars and message sounds,
  independent of the tray
- close-to-tray with late GNOME AppIndicator discovery
- light/dark/system appearance, RTL text, selectable message text, clickable
  links, and accessible controls
- one-click updates: a packaged build finds a new release, verifies it against
  the checksums the release publishes, and installs it over itself
- **Report a problem** opens the WhatsAppGo GitHub issues page directly in
  your browser, with no in-app form or intake key;
  see [bug reporting](docs/BUG_REPORTING.md)

**Automation**

- `whatsappctl` command-line automation with JSON output, live event streams,
  media sending, contact resolution, and a discoverable local API for bots
- `whatsappmcp` serves the same local API over the Model Context Protocol, so
  an assistant can read and act on the account through the tools the daemon
  already publishes; reading and messaging are on by default, and the rest are
  opt-in flags in the assistant's configuration

**Packaging**

- Flatpak, Debian, RPM, and AppImage packaging definitions for Linux, an Inno
  Setup installer and a portable ZIP for Windows, and a disk image for macOS

**Not supported**

- Starting voice or video calls. Call records may be displayed when WhatsApp
  supplies them.
- Playing animated stickers drawn with Lottie.
- Intel Macs: no Intel build is published.

## Automation and the local API

> **Automated sending is the fastest way to get a number banned.** Read the
> warning at the top of [the API guide](docs/API.md) before scripting anything
> that sends, and rate-limit whatever does.

Three ways in, all to the backend that is already running:

| Way in | What it is |
| --- | --- |
| `whatsappctl` | A command-line client that prints one JSON value per command |
| the socket | Newline-delimited JSON on a Unix socket, for programs that cannot start a subprocess |
| `whatsappmcp` | A Model Context Protocol server that offers the backend's methods as tools, reading and messaging by default |

A source build makes the programs in `bin/`:

```bash
make tools        # bin/whatsappd, bin/whatsappctl, bin/whatsappmcp
```

The AppImage carries `whatsappctl` inside;
[Installing WhatsAppGo](INSTALL.md#install-the-appimage-on-linux) shows how to
take a copy out to script with. The Windows and macOS builds put `whatsappctl`
beside the application's own executable (on macOS, inside the app bundle's
`Contents/MacOS`), not on `PATH`. The Debian and RPM packaging definitions
install it with the application, and inside the Flatpak it runs as
`flatpak run --command=whatsappctl org.whatsappgo.Desktop`.

### whatsappctl

With WhatsAppGo running and a phone linked:

```bash
whatsappctl status
whatsappctl --pretty chats --limit 20
whatsappctl search --limit 20 invoice
whatsappctl send --to +15551234567 'Hello from my bot'
whatsappctl send --to +15551234567 --file ./report.pdf --caption 'Report'
whatsappctl --profile work events --event message.upsert --event message.receipt
whatsappctl --pretty discover          # every method and event this build has
```

Global flags come before the command: `--profile NAME`, `--socket PATH`,
`--timeout DURATION` and `--pretty`. Successful commands exit 0. Failures exit
non-zero, with a machine-readable error on standard error.

### The socket

Each profile has its own socket, and only its owner can open it: the directory
is mode `0700` and the socket `0600`. There is no TCP listener, HTTP server or
token. Do not expose or proxy it to a network.

```bash
printf '%s\n' '{"version":1,"id":"1","method":"status.get","params":{}}' |
  socat -t2 - UNIX-CONNECT:"$XDG_RUNTIME_DIR/whatsappgo/whatsappd.sock"
```

```json
{"version":1,"id":"1","result":{"state":"disconnected","logged_in":false,"connected":false,"last_change":1798226082006}}
```

That answer comes from a profile with no phone linked yet. Events can arrive
between answers, so match each answer to its request by `id`.

### A backend with no desktop

The backend needs no display, tray or session bus. It does need
`XDG_RUNTIME_DIR`.

```bash
bin/whatsappd --profile work --notifications=false
```

Link a phone to that profile first, with the window or the terminal client.
[The API guide](docs/API.md#as-a-systemd-user-service) has a systemd user unit
that keeps it running.

### AI assistants (Model Context Protocol)

```bash
make mcp
bin/whatsappmcp --profile default
```

`whatsappmcp` speaks JSON-RPC on standard input and output, so an assistant
starts it as a subprocess. It asks the backend which methods it has and offers
each one the owner has allowed as a tool: `message.send` becomes `message_send`, and every tool that
changes the account is marked `[mutating]`. If no backend is listening for the
profile, it starts one headless and stops it when the assistant closes the
server.

By default an assistant may read the account and send and receive messages.
The rest are opt-in options in the assistant's MCP configuration, each a flag
on the `whatsappmcp` command: `--files-dir FOLDER` lets tools send files from
one folder, `--allow-changes` adds the tools that change chats, groups, contacts
and settings, and `--allow-account-tools` adds exporting, unlinking and linking
the account. See
[choosing what an assistant may do](docs/API.md#choosing-what-an-assistant-may-do).

The [API guide](docs/API.md) has every method, the event names, linking a
headless profile, moving an account to another machine, and more examples.

## Configuration

The application's **Settings** hold the choices that belong to the app, such
as notifications and privacy. The rest is on the command line.

**`whatsappgo` options**

| Option | What it does |
| --- | --- |
| `--profile <name>` | Opens an isolated account profile |
| `--chat <jid>` | Opens a conversation |
| `--tui` | Linux AppImage: opens the terminal client in place of the window; the other arguments go to it |
| `--uninstall` | Removes WhatsAppGo's data from this computer (see [Uninstall](#uninstall)) |

**Environment variables**

| Variable | What it does |
| --- | --- |
| `QT_QUICK_BACKEND=rhi` | Draws with the GPU. The default software renderer is reliable and light on hybrid-GPU Linux systems. |
| `WHATSAPPGO_BACKEND_LOGS=1` | Shows the backend's log in the terminal that started the window |
| `WHATSAPPGO_BACKEND=<path>` | Uses another `whatsappd` build |
| `WHATSAPPGO_OPENER=<program>` | Terminal client only: the program that opens a file, in place of `xdg-open`. One program path, no arguments. |
| `WHATSAPPGO_PLAYER=<program>` | Terminal client only: the program that plays a voice note, in place of the first of `mpv`, `ffplay`, `cvlc`, `pw-play` or `paplay` found. One program path, no arguments. |
| `XDG_DATA_HOME`, `XDG_CACHE_HOME`, `XDG_RUNTIME_DIR` | Where the data, the cache and the sockets go (see [Local data](#local-data)) |

**`whatsappd` options**

| Option | What it does |
| --- | --- |
| `--profile <name>` | The account profile to serve. Default `default`. |
| `--socket <path>` | Listens on this socket in place of the profile's own |
| `--notifications=false` | Posts no notifications of its own; a window that attaches still gets them |
| `--exit-with-parent` | Stops when the process that started it goes away |

## Local data

Each account has isolated state:

| Data | Default account | Additional account |
| --- | --- | --- |
| Device keys/session | `$XDG_DATA_HOME/whatsappgo/device.db` | `$XDG_DATA_HOME/whatsappgo/profiles/<name>/device.db` |
| Chats/messages | `$XDG_DATA_HOME/whatsappgo/messages.db` | `$XDG_DATA_HOME/whatsappgo/profiles/<name>/messages.db` |
| Attachments | `$XDG_DATA_HOME/whatsappgo/media.db` | `$XDG_DATA_HOME/whatsappgo/profiles/<name>/media.db` |
| Media cache | `$XDG_CACHE_HOME/whatsappgo/media/` | `$XDG_CACHE_HOME/whatsappgo/profiles/<name>/media/` |
| Runtime socket | `$XDG_RUNTIME_DIR/whatsappgo/whatsappd.sock` | `$XDG_RUNTIME_DIR/whatsappgo/whatsappd-<name>.sock` |

If `XDG_DATA_HOME` or `XDG_CACHE_HOME` is unset, the usual
`~/.local/share` and `~/.cache` locations are used. `messages.db` stores every
message delivered to this linked device. The UI reads the newest 50 messages
and requests older pages while scrolling upward.

The databases contain decrypted message text and metadata. They have per-user
Unix permissions but no additional application-level encryption.

## Uninstall

The app removes itself, because it is the thing that knows where all of that
went:

```bash
./WhatsAppGo-x86_64.AppImage --uninstall
```

It lists every directory and file it is about to remove with its size, and
waits for you to type `yes`. Close the app first: its background service holds
the databases, and quitting writes the settings back afterwards.

| Flag | What it does |
| --- | --- |
| `--uninstall` | Lists what will go, asks, then removes it |
| `--uninstall --yes` | Skips the question, for scripts |
| `--uninstall --keep-accounts` | Removes settings, cache and the launcher entry; leaves the accounts and their message history |

What goes: the accounts and their message history, the media cache, the
settings, the runtime sockets, and the launcher entry an integrated AppImage
leaves in `~/.local/share/applications`. The AppImage itself is left where it
is - delete that file yourself. On Windows, use the normal Add or remove
programs entry for the app, and this flag for the data.

**Your messages live only on this computer, so removing them cannot be undone.
Deleting them also tells WhatsApp nothing: your phone goes on listing this
computer under Settings, Linked devices until you remove it there.**

## Documentation

- [Installation guide](INSTALL.md): dependencies, source build, per-user and
  system-wide installation, updates, and uninstalling
- [User guide](docs/USER_GUIDE.md): pairing, accounts, messaging, history,
  appearance, data, and limitations
- [Troubleshooting](docs/TROUBLESHOOTING.md): build, startup, graphics, history,
  pairing, and media problems
- [Command-line and bot API](docs/API.md): `whatsappctl`, the `whatsappmcp`
  Model Context Protocol server, events, raw methods, security, and automation
  examples
- [Security and privacy](docs/SECURITY.md): local plaintext data, credentials,
  exported profiles, reporting, and account risk
- [Architecture](docs/ARCHITECTURE.md): process lifecycle, storage, event flow,
  identity aliases, memory behavior, and RPC
- [Development guide](docs/DEVELOPMENT.md): repository setup, testing, debugging,
  packaging, and contribution workflow
- [Release notes](docs/releases/): what each tagged version changed, beside the
  [published releases](https://github.com/shukiv/whatsappgo/releases)
- [WhatsApp Web PWA control inventory](docs/WHATSAPP_WEB_PWA_CONTROL_INVENTORY.md):
  traversed controls, menus, state branches, and measured reference geometry
- [WhatsApp Web PWA gap audit](docs/WHATSAPP_WEB_PWA_GAP_AUDIT.md): implemented
  parity work, remaining functionality gaps, priorities, and acceptance criteria

## Contributing

- **Found a bug?** Open an [issue](https://github.com/shukiv/whatsappgo/issues).
  Never attach device databases, QR payloads, pairing codes, message contents,
  or logs containing JIDs.
- **Found a security problem?** Read [Security and privacy](docs/SECURITY.md)
  first.
- **Want to change something?** The [development guide](docs/DEVELOPMENT.md)
  covers setup, tests, debugging and packaging. Before a pull request, run:

```bash
make desktop
make test
go vet ./...
ctest --test-dir desktop/build --output-on-failure
```

## Project layout

```text
cmd/whatsappd/       internal Go backend executable
cmd/whatsappctl/     JSON command-line and bot client
cmd/whatsappmcp/     Model Context Protocol server for AI assistants
cmd/whatsapptui/     terminal client
internal/whatsapp/   whatsmeow adapter and event handling
internal/store/      SQLite message index and migrations
internal/mediastore/ SQLite attachment storage
internal/rpc/        local JSON-lines RPC transport
internal/service/    application operations exposed to the desktop
desktop/             Qt application and UI tests
packaging/           Flatpak, Debian, RPM, AppImage, Windows, macOS, desktop metadata
docs/                user, developer, architecture, security, troubleshooting
```

## Acknowledgements

WhatsAppGo is built on [whatsmeow](https://github.com/tulir/whatsmeow) for the
WhatsApp multi-device protocol, [Qt](https://www.qt.io/) for the window,
[Bubble Tea](https://github.com/charmbracelet/bubbletea) and
[Lip Gloss](https://github.com/charmbracelet/lipgloss) for the terminal client,
and [modernc.org/sqlite](https://gitlab.com/cznic/sqlite) for storage.

## License

GNU General Public License v3.0 or later. See [LICENSE](LICENSE). Product names
and trademarks belong to their respective owners.
