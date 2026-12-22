<p align="center">
  <img src="assets/whatsappgo-logo.svg" alt="WhatsAppGo logo" width="360">
</p>

# WhatsAppGo

WhatsAppGo is an unofficial, native WhatsApp client for Linux, Windows, and
macOS. Its interface is built with Qt 6 and QML. A bundled Go backend uses
[whatsmeow](https://github.com/tulir/whatsmeow) to connect through WhatsApp's
multi-device protocol. There is no Chromium, WebKit, Electron, or WhatsApp Web
page in the application.

The desktop application starts and owns its backend automatically. Build it,
launch `whatsappgo`, and use it as one application—there is no service or
systemd unit to start manually.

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

## Quick start

Every tagged version publishes a build for each system: an AppImage for Linux,
an installer and a portable ZIP for Windows, and a disk image for Apple silicon
Macs. None of them is signed, and each system says so in its own way; the
sections below describe what to expect.

### Download for Linux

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

The same file holds a terminal client. `./WhatsAppGo-x86_64.AppImage --tui`
opens it in place of the window. It needs no display, so it also works over
ssh and on a machine with no desktop at all. If the window is running on the
same machine, the terminal client shares its background service; otherwise it
starts one itself and stops it again when it quits. A profile with no phone
linked yet opens on a linking screen: scan the QR code, which needs a terminal
of about 70 by 43, or press `p` to get a code to type on the phone instead.
It has a look of its own, in a dark terminal or a light one: a search box
(`/`) and All, Unread and Groups tabs (`1` to `3`) above the list, the account
at its foot, and under the open conversation's name who is in the group or
when the person was last there. The keys that work at any moment are listed
along the bottom. Anything else on the line goes to the terminal client, such as
`--profile <name>` for another account. On the Linux console, outside a
desktop, the terminal client takes the mouse from `gpm` while it is running:
clicks, the wheel, and the "↩ Reply" button following the pointer. A click
with Shift held still selects text, as `gpm` does. The console draws only the
letters its font has: for Hebrew, load a font that has them, such as
`setfont /usr/share/consolefonts/Hebrew-Fixed16.psf.gz` on Debian and Ubuntu,
or choose Hebrew in `sudo dpkg-reconfigure console-setup` to keep it. Emoji
show as squares there whatever the font.

The published binaries are **unsigned**: the checksum confirms that the download
arrived intact, not who built it. Building from source avoids the question.

### Download for Windows

`WhatsAppGo-Setup.exe` installs the application; `WhatsAppGo-windows-x64.zip` is
the same thing as a folder to unpack and run. Both are on the
[latest release](https://github.com/shukiv/whatsappgo/releases/latest) beside
`SHA256SUMS`, which is worth checking before running either.

They are unsigned, so SmartScreen warns about them and has to be told to
continue. Notifications behave differently here than on Linux: they are handed
to the desktop client rather than to a system service, so they appear only while
WhatsAppGo is running. The daemon and the client talk over a named pipe.

### Download for macOS

`WhatsAppGo-arm64.dmg` is for **Apple silicon**; no Intel build is published,
because the Intel runner that produced one no longer exists. It is unsigned and
not notarised, so Gatekeeper refuses it until it is allowed through explicitly.
Notifications appear only while the application is running, as on Windows.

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
the backend automatically. On desktops with a system tray, closing the window
keeps WhatsAppGo connected in the tray; choose **Quit WhatsAppGo** from its tray
menu to stop the application and every backend process that it owns.

To link an account, open WhatsApp on the phone and choose **Settings → Linked
devices → Link a device**, then scan the QR code. Phone-code pairing accepts an
international number without `+`, spaces, or a leading zero.

For Fedora, Arch, per-user installation, system-wide installation, upgrades,
and uninstalling, see [Installing WhatsAppGo](INSTALL.md). Building from source
on Windows or macOS is covered there too: the steps below are for Linux.

## Features

- QR and phone-code account linking
- multiple isolated account profiles with top-level account tabs
- text and media messages, voice notes, documents, replies, reactions, edits,
  delete-for-everyone, receipts, and typing indicators
- write a message now and send it later: pick a moment, see what a conversation
  still owes, and take any of it back before it goes (the app has to be running
  at that moment; a message whose time passed goes out at the next start)
- SQLite-backed history with 50-message pagination and message search
- day separators through a conversation, and Up on an empty composer edits the
  last message you sent
- one-click updates: a packaged build finds a new release, verifies it against
  the checksums the release publishes, and installs it over itself
- phone-number/LID identity consolidation so one contact has one history
- inline photo, video, and sticker previews before the full file is fetched
- voice notes with the sender's waveform that play in place and run on to the next
- built-in audio and video playback; no browser or external player
- link previews with title, description, and picture; a one-time YouTube
  metadata backfill repairs historical cards that arrived without thumbnails
- shared contacts and places as cards, with a phone number to message and a map
- attachments fetched automatically for the conversation on screen
- attachments stored in a database, so clearing the media cache loses nothing
- image copy/paste, native media preview, downloads, and cached avatars
- an in-app aspect-fit image viewer with zoom, copy, and save actions; media
  playback marks supported audio and video as played
- a WhatsApp-style contact information drawer with phone/avatar details,
  synchronized mute/archive controls, shared-content counts, and separate
  Media, Documents, and Links views backed by SQLite history
- chat filters, pinned and favorite conversations, groups, statuses, channels,
  communities, synchronized call records, and profile/settings screens
- followed channels open onto their posts in the conversation view, and
  communities you belong to through one of their groups are listed too
- group member management and permission-aware group name/description editing,
  with explicit Save, copyable details, and draft retention on errors
- a compact desktop shell measured against the installed WhatsApp Web PWA,
  including 64 px navigation/header geometry, responsive filter overflow, and
  menus that reposition inside the window instead of being clipped
- native system notifications with sender avatars and message sounds, independent of the tray; close-to-tray with
  late GNOME AppIndicator discovery, light/dark/system
  appearance, RTL text, selectable message text, clickable links, and
  accessible controls
- `whatsappctl` command-line automation with JSON output, live event streams,
  media sending, contact resolution, and a discoverable local API for bots
- An **AI assistant interface**: `whatsappmcp` serves the same local API over
  the Model Context Protocol, so an assistant can read and act on the account
  through the tools the daemon already publishes
- Flatpak, Debian, RPM, and AppImage packaging definitions for Linux, an Inno
  Setup installer and a portable ZIP for Windows, and a disk image for macOS
- **Report a problem** opens the WhatsAppGo GitHub issues page directly in
  your browser, with no in-app form or intake key;
  see [bug reporting](docs/BUG_REPORTING.md)

Call records may be displayed when WhatsApp supplies them, but starting voice
or video calls is not supported.

## Documentation

- [v0.1.9 release notes](docs/releases/v0.1.9.md): the reliability fixes in this
  tag and their validation, distinct from published release artifacts
- [Installation guide](INSTALL.md): dependencies, source build, per-user and
  system-wide installation, updates, and uninstalling
- [User guide](docs/USER_GUIDE.md): pairing, accounts, messaging, history,
  appearance, data, and limitations
- [Troubleshooting](docs/TROUBLESHOOTING.md): build, startup, graphics, history,
  pairing, and media problems
- [Development guide](docs/DEVELOPMENT.md): repository setup, testing, debugging,
  packaging, and contribution workflow
- [Architecture](docs/ARCHITECTURE.md): process lifecycle, storage, event flow,
  identity aliases, memory behavior, and RPC
- [Command-line and bot API](docs/API.md): `whatsappctl`, the `whatsappmcp`
  Model Context Protocol server, events, raw methods, security, and automation
  examples
- [Security and privacy](docs/SECURITY.md): local plaintext data, credentials,
  exported profiles, reporting, and account risk
- [WhatsApp Web PWA control inventory](docs/WHATSAPP_WEB_PWA_CONTROL_INVENTORY.md):
  traversed controls, menus, state branches, and measured reference geometry
- [WhatsApp Web PWA gap audit](docs/WHATSAPP_WEB_PWA_GAP_AUDIT.md): implemented
  parity work, remaining functionality gaps, priorities, and acceptance criteria

## Requirements

- Go 1.26 or newer; an older Go installation with `GOTOOLCHAIN=auto` can fetch
  the required toolchain
- CMake 3.22 or newer and a C++20 compiler
- Qt 6.5 or newer: Core, Gui, Widgets, Quick, Quick Controls 2, Network, and
  Multimedia

Check native dependencies without changing the system:

```bash
make check-desktop-deps
```

## Build, test, and install

```bash
make desktop
make test
go vet ./...
ctest --test-dir desktop/build --output-on-failure
```

Install under the configured CMake prefix:

```bash
cmake -S desktop -B desktop/build -G Ninja \
  -DCMAKE_BUILD_TYPE=Release -DCMAKE_INSTALL_PREFIX=/usr
make desktop
sudo cmake --install desktop/build
```

`whatsappgo`, its internal `whatsappd` helper, and the optional `whatsappctl`
automation client are installed together. Launch `whatsappgo` first; the CLI
controls the backend that the desktop owns.

The package definitions under `packaging/` build the release artifacts: an
AppImage for Linux, an installer and a ZIP for Windows, and a macOS disk image.
They are unsigned, and the AppImage is the one described in the quick start
above; [INSTALL.md](INSTALL.md) covers the rest.

Qt Quick's software renderer is the default because it is reliable and light
on hybrid-GPU Linux systems. A working GPU stack can opt in with:

```bash
QT_QUICK_BACKEND=rhi ./desktop/build/whatsappgo
```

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

## Project layout

```text
cmd/whatsappd/       internal Go backend executable
cmd/whatsappctl/     JSON command-line and bot client
cmd/whatsappmcp/     Model Context Protocol server for AI assistants
internal/whatsapp/  whatsmeow adapter and event handling
internal/store/     SQLite message index and migrations
internal/mediastore/ SQLite attachment storage
internal/rpc/       local JSON-lines RPC transport
internal/service/   application operations exposed to the desktop
desktop/            Qt application and UI tests
packaging/          Flatpak, Debian, RPM, AppImage, desktop metadata
docs/               user, developer, architecture, security, troubleshooting
```

## License

GNU General Public License v3.0 or later. See [LICENSE](LICENSE). Product names
and trademarks belong to their respective owners.
