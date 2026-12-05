# Unreleased changes

These changes are committed after the `v0.1.16` tag and are not in any
published artifact. Build from source containing them and restart that build to
use them; a rebuild does not replace an already running process.

## Fixed

- A conversation that was empty when opened - a new chat - could show every
  message written in it twice, one block after the other, while the phone
  showed each once. Writing in it asked the phone for older history, and when
  that history arrived the window fetched the page before a cursor that was
  still 0 from the empty opening, which is the newest page, and put it above
  the messages already shown. It now asks for what is older than the oldest
  message on screen, and never adds a message that is already shown.

- A photo opened before its full file was on this computer showed the small
  preview that comes inside the message, stretched to the window, and nothing
  said so. The viewer asks for the full photo as it opens; when that failed -
  as it can for a photo old enough to have expired on WhatsApp's servers - the
  blurred preview stayed as if it were the photo. The viewer now says while it
  is loading the full photo, and says when it could not be loaded, with the
  reason and Retry.

- A contact's profile picture opened from the contact's details could show
  WhatsApp's 96-pixel preview, blurred to the window, for the rest of the
  session. The viewer opened before the full-size picture arrived, and kept
  the preview after it did: the full picture is saved under the preview's file
  name, and the viewer's image cache answered with what it held. The viewer
  now shows the full picture when it arrives, says while it is loading, and
  says when WhatsApp sends only the preview.

- On GNOME in an X11 session, the WhatsAppGo icon never appeared in the top
  bar when the window started before the AppIndicator extension was running,
  as it can at login. Qt chooses how an icon reaches the tray when the icon is
  made, and one made without the extension waits for a kind of tray GNOME does
  not have. The window now makes a new icon when a tray comes up.

## Changed

- Beside the message box, keycaps show which key sends: Ctrl ⏎ or ⏎. A click
  switches between them. It is the same setting as "Enter is send" in
  Settings, and Ctrl+Enter still sends either way.

- The tray icon shows the number of unread messages, across all accounts,
  in a red badge - the same total as the account button's badge.

- The video player has a Download button beside its close button. It saves
  the video to the Downloads folder, as Download does for a photo, fetching
  it first when it is not on this computer.

## Known issues

- Nothing yet.
