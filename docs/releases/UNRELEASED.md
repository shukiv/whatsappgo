# Unreleased changes

These changes are committed after the `v0.1.34` tag and are not in any
published artifact. Build from source containing them and restart that build to
use them; a rebuild does not replace an already running process.

## Fixed

- On Android, the first voice message asks for the microphone. Before, the
  app never asked, so nothing could be recorded until the microphone was
  allowed by hand in Android's settings; refused, it now says where to allow
  it. Allowed, it records at once, without restarting the app.
- On a touch screen, two fingers zoom a photo in the photo viewer, a double
  tap zooms in and back out, one finger drags a zoomed photo and swipes to
  the next or previous one otherwise. The spot under the fingers stays under
  them, and a photo pinched below its fitted size springs back. Before, a
  pinch opened the photo's actions menu. Two fingers held on a message no
  longer open its menu.
- Voice messages now play in WhatsApp's phone, desktop and Web apps. They
  were sent without the length, waveform and exact type those apps require,
  and the apps dropped them without a word. A voice message that is not Ogg
  Opus is now refused with a message instead of being lost the same way.
- On Android 10 and later, voice messages are recorded as Ogg Opus by
  Android's own recorder. Qt's recorder has no Opus encoder there and wrote
  Ogg FLAC, which WhatsApp's apps do not play. Android 9 cannot record a
  voice message that WhatsApp's apps play, so it is refused there.
- On Android, a tap outside an open menu or reaction row only closes it,
  as in WhatsApp's app. Before, the tap also reached what was under the
  menu: closing the chat menu by tapping the chat opened a photo.
- A phone number keeps its order when the keyboard writes right to left.
  With a Hebrew keyboard, contact info showed "+57 311 2522689" as
  "2522689 311 57+", and a message that was only a number was reversed the
  same way. Its copy button and menu copy the number alone.
- On Android, messages and their notifications keep coming after the app
  is swiped away from the recent apps. Qt ends the app's process with its
  window; Android starts the connection service again, and the service now
  starts the WhatsApp connection itself. Before, nothing arrived until the
  app was opened again. Android 12 and later allow this only when the app
  may run in the background, which it asks for at the first start.
- On Android, Back closes the photo viewer, the video player, the status
  viewer and the photo preview before sending. Before, it sent the app to
  the home screen with the viewer still open.
- On Android, files, photos, videos, stickers and profile or group pictures
  picked from the phone's picker are sent. The picker gives a `content://`
  address the daemon cannot open, so sending failed. Saving a photo or an
  exported chat to a place the picker gives also works now.
- On Android, a video shows its picture. Before, its sound played over a
  black screen on some phones.
- The window opens on Plasma Mobile. Plasma Mobile names its own Qt Quick
  Controls style, `org.kde.breeze`, in `QT_QUICK_CONTROLS_STYLE`; the
  AppImage does not carry it, and the window failed with `module
  "org.kde.breeze" is not installed`. A style named there that is not
  installed is now skipped with a warning, and the default style is used.
- Contact info no longer shows an empty About heading with a copy button
  when the person's About is only spaces or invisible marks.

## Changed

- New chat's search box sits right under the header with WhatsApp Web's
  spacing, and the "(You)" row's default picture takes Web's colour from this
  account's LID, which `status.get` now gives as `user_lid`.

- On Android, `adb shell setprop debug.whatsappgo.logs 1` before the app
  starts now also sends the WhatsApp library's own log to logcat, at INFO,
  and the daemon logs how many conversations each history sync brought.
