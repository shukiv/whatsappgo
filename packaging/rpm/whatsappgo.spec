Name:           whatsappgo
Version:        0.1.35
Release:        1%{?dist}
Summary:        Low-memory native WhatsApp client for Linux
License:        GPL-3.0-or-later
URL:            https://github.com/shukiv/whatsappgo
Source0:        %{name}-%{version}.tar.gz

BuildRequires:  golang >= 1.26
BuildRequires:  cmake
BuildRequires:  ninja-build
BuildRequires:  qt6-qtbase-devel
BuildRequires:  qt6-qtdeclarative-devel
BuildRequires:  qt6-qtmultimedia-devel
BuildRequires:  qt6-qtsvg-devel
# Animated stickers are decoded here rather than by a Qt image plugin.
BuildRequires:  libwebp-devel
Recommends:     notification-daemon
Suggests:       gnome-shell-extension-appindicator

%description
WhatsAppGo combines a native Qt interface with a lightweight Go
backend and the WhatsApp linked-device protocol. The desktop application
starts and owns the bundled backend automatically. It does not embed a browser.

%prep
%autosetup

%build
CGO_ENABLED=0 go build -trimpath -ldflags '-s -w -X main.version=%{version}' -o bin/whatsappd ./cmd/whatsappd
CGO_ENABLED=0 go build -trimpath -ldflags '-s -w -X main.version=%{version}' -o bin/whatsappctl ./cmd/whatsappctl
%cmake -S desktop -G Ninja
%cmake_build

%install
%cmake_install
install -Dm644 packaging/metainfo/org.whatsappgo.Desktop.metainfo.xml %{buildroot}%{_metainfodir}/org.whatsappgo.Desktop.metainfo.xml

%files
%license LICENSE
%{_bindir}/whatsappgo
%{_bindir}/whatsappd
%{_bindir}/whatsappctl
%{_datadir}/applications/org.whatsappgo.Desktop.desktop
%{_datadir}/icons/hicolor/scalable/apps/org.whatsappgo.Desktop.svg
%{_metainfodir}/org.whatsappgo.Desktop.metainfo.xml

%changelog
* Fri Jan 01 2027 WhatsAppGo Contributors <maintainers@whatsappgo.org> - 0.1.35-1
- Android beta fixes and a start-up animation, WhatsApp text formatting, Plasma Mobile

* Wed Dec 30 2026 WhatsAppGo Contributors <maintainers@whatsappgo.org> - 0.1.34-1
- An Android app as a beta, contacts' status updates received, and the address book in New chat

* Mon Dec 28 2026 WhatsAppGo Contributors <maintainers@whatsappgo.org> - 0.1.33-1
- An AppImage for arm64 Linux

* Mon Dec 28 2026 WhatsAppGo Contributors <maintainers@whatsappgo.org> - 0.1.32-1
- Phone and portrait layouts for the window and the terminal client, and menus on a held touch

* Mon Dec 28 2026 WhatsAppGo Contributors <maintainers@whatsappgo.org> - 0.1.31-1
- Print why the hidden window came up, and which notification action the desktop reported

* Mon Dec 28 2026 WhatsAppGo Contributors <maintainers@whatsappgo.org> - 0.1.30-1
- Build the AppImage on Ubuntu 22.04 so it starts there again

* Sun Dec 27 2026 WhatsAppGo Contributors <maintainers@whatsappgo.org> - 0.1.29-1
- Show who in a group read, received or played a message in Message info
- Keep the last seen at the top of a conversation up to date
- Load a picture in a chat opened from its notification
- Keep a hidden window hidden when the tray goes away on a locked screen
- Give the AppImage a PNG .DirIcon

* Fri Dec 25 2026 WhatsAppGo Contributors <maintainers@whatsappgo.org> - 0.1.28-1
- Leave the menu entry to AppImage managers such as Gear Lever
- Take the mouse from gpm on the Linux console in the terminal client
- Show an animated Lottie sticker's still picture instead of "unavailable"

* Sun Dec 20 2026 WhatsAppGo Contributors <maintainers@whatsappgo.org> - 0.1.27-1
- Show a marker for a scheduled message instead of dropping it
- Put the terminal client's reply button on the message under the mouse

* Sat Dec 19 2026 WhatsAppGo Contributors <maintainers@whatsappgo.org> - 0.1.26-1
- Give the terminal client a new look and each group writer their own colour

* Fri Dec 18 2026 WhatsAppGo Contributors <maintainers@whatsappgo.org> - 0.1.25-1
- Answer mouse clicks in the terminal client on the Linux console with gpm

* Thu Dec 17 2026 WhatsAppGo Contributors <maintainers@whatsappgo.org> - 0.1.24-1
- Link a profile WhatsApp logged out again without restarting
- Notify when WhatsApp logs a profile out, and record why in account.log

* Wed Dec 16 2026 WhatsAppGo Contributors <maintainers@whatsappgo.org> - 0.1.23-1
- Offer no message box in a group where only admins send, to anybody else
- Draw the terminal client in TWin and on the Linux console without boxes
- Give the AppImage its version and update information for AppImage managers

* Tue Dec 15 2026 WhatsAppGo Contributors <maintainers@whatsappgo.org> - 0.1.22-1
- Let the terminal client start its own background service and link a phone
- Post text in a channel this account owns or administers

* Sun Dec 13 2026 WhatsAppGo Contributors <maintainers@whatsappgo.org> - 0.1.21-1
- Leave a minimized window to the window manager, so GNOME can bring it back from the tray and the dock
- New logo: a laptop sending a chat bubble

* Thu Dec 10 2026 WhatsAppGo Contributors <maintainers@whatsappgo.org> - 0.1.20-1
- Play GIFs by themselves in chats and in the GIF picker
- Keep the chat list from going blank after a scroll-bar drag, and scroll it a fixed step per wheel notch
- Draw videos from a frame of their own file, with their length, and keep the still of a sent video

* Tue Dec 08 2026 WhatsAppGo Contributors <maintainers@whatsappgo.org> - 0.1.19-1
- Build the AppImage on Ubuntu 24.04 so it starts on systems with glibc 2.39 or newer

* Mon Dec 07 2026 WhatsAppGo Contributors <maintainers@whatsappgo.org> - 0.1.18-1
- Connect with the client version WhatsApp Web serves, after WhatsApp refused the built-in one
- Draw the stored photo in shared-content and media-library tiles, not the blurred preview
- Accept photos and stickers the phone sends again when the message's key opens them, and ask the phone for old ones

* Sun Dec 06 2026 WhatsAppGo Contributors <maintainers@whatsappgo.org> - 0.1.17-1
- Show each message once in a chat that had no messages when it was opened
- Show beside the message box which key sends, and switch between Enter and Ctrl+Enter with a click
- Show the unread count on the tray icon, and show the icon on GNOME's top bar when its extension starts late
- Add a Download button to the video player, and say when a photo or picture viewer shows only a preview

* Wed Nov 25 2026 WhatsAppGo Contributors <maintainers@whatsappgo.org> - 0.1.16-1
- Show the archived chats in the archive, not chats reused from the list after scrolling
- Send a video from the window with a still of its first frame, its length and its size
- Ask a background service started without notifications to present them while the window is connected
- Never replace or close a notification on GNOME Shell, which stopped showing banners until the next log-in

* Fri Nov 13 2026 WhatsAppGo Contributors <maintainers@whatsappgo.org> - 0.1.15-1
- Add a terminal client, whatsapptui, on the same background service as the window
- Ctrl+Enter sends and Enter starts a new line; Ctrl+Enter also saves what is written in a dialog
- Draw a shared contact as WhatsApp Web does, with Message and Save contact
- Ask for profile pictures by person, ending the red 400 error on opening the window

* Tue Sep 29 2026 WhatsAppGo Contributors <maintainers@whatsappgo.org> - 0.1.13-1
- Build with libwebp, so animated stickers play instead of reporting themselves unavailable
- Draw a message that arrives late where it happened rather than at the end
- Draw a message that is nothing but emoji at twice the size
- Say how long there is to wait for a scheduled message

* Sun Sep 27 2026 WhatsAppGo Contributors <maintainers@whatsappgo.org> - 0.1.12-1
- Remove the app and everything it put on the computer, on request
- Write a message now and send it at a chosen moment
- Read a channel you follow, and list a community joined through its group
- Move through a voice note, and see when one was listened to
- Stop a freshly linked account inventing unread badges and splitting a contact
- Keep message notifications from going missing during a busy spell

* Sat Sep 12 2026 WhatsAppGo Contributors <maintainers@whatsappgo.org> - 0.1.10-1
- Bound photo panning by the photo instead of the viewer around it
- Start a right-to-left contact name beside the avatar, as a Latin one does
- State the Terms of Service and account-ban risk of an unofficial client

* Fri Sep 11 2026 WhatsAppGo Contributors <maintainers@whatsappgo.org> - 0.1.9-1
- Refuse sends to addresses that are not conversations; guard chat export
- Hand refused notifications back to the window and escape markup bodies
- Bound the alert table and fix stale dialogs, drafts, media pages and receipts

* Fri Sep 11 2026 WhatsAppGo Contributors <maintainers@whatsappgo.org> - 0.1.8-1
- Expand groups, mentions, media controls, search and keyboard navigation
- Fix pinned-chat synchronization, sticker recovery and menu placement

* Mon Sep 07 2026 WhatsAppGo Contributors <maintainers@whatsappgo.org> - 0.1.7-1
- Show a stable unread-message divider and count in light and dark themes
- Keep unread boundaries consistent with paged history and read receipts
- Preserve arrivals during chat loading and reject stale opening responses

* Mon Sep 07 2026 WhatsAppGo Contributors <maintainers@whatsappgo.org> - 0.1.6-1
- Restore chat-tail navigation, compact media bubbles and expiring typing indicators
- Preserve attachment replies, isolate image-copy callbacks and correct download accounting
- Open WhatsAppGo GitHub issues directly for bug reporting

* Sun Sep 06 2026 WhatsAppGo Contributors <maintainers@whatsappgo.org> - 0.1.5-1
- Preserve drafts, message metadata and archived media during failures and identity merges
- Fix image wheel zoom, privacy synchronization and scoped media actions
- Route bug reports to the authenticated WhatsAppGo intake

* Sun Aug 30 2026 WhatsAppGo Contributors <maintainers@whatsappgo.org> - 0.1.0-1
- Initial package
