# Unreleased changes

These changes are committed after the `v0.1.34` tag and are not in any
published artifact. Build from source containing them and restart that build to
use them; a rebuild does not replace an already running process.

## Fixed

- A message deleted for everyone starts with WhatsApp's no-entry mark, as in
  its apps.
- A message deleted for everyone updates the chat list at once, and the list
  reads "You deleted this message" or "This message was deleted" as the
  conversation does. It kept the deleted text until the chat was opened, and
  then read "Message deleted".
- Holding a link offers Copy link first, then Open link, as in WhatsApp's app.

- One of something is written in the singular: "1 vote", "1 unread
  message", "1 member", "1 participant", "1 follower", "1 item". They read
  "1 votes" and so on.

- WhatsApp's text formatting is shown: *bold*, _italic_, ~strikethrough~,
  `code` (on a light box), ``` blocks and bulleted lists, with the markers
  hidden as in WhatsApp's apps. Messages showed the markers as typed. Links keep their
  markers, and a_b_c or 2*3*4 stay as written.

- A message deleted for everyone reads "You deleted this message" to its
  sender and "This message was deleted" to everyone else, as in WhatsApp's
  apps. It showed "Unsupported message".
- On Android, words typed straight after sending a message reach the message
  box. The send button took the keyboard's focus, so the keyboard stayed open
  and the next words went nowhere until the box was tapped again. The word
  still being typed also goes with the message.
- On Android, holding the words of a message opens its menu, as holding the
  rest of the bubble does. It selected one word, with Android's selection
  handles drawn elsewhere on the screen.

- A chat muted from this app can be unmuted again. The unmute was sent with
  an end time 100 years ahead, and the server's copy of it came back as a
  mute until then, so every way of unmuting left the chat muted. A chat stuck
  that way is unmuted by unmuting it once more.

- On Android, the first voice message asks for the microphone. Before, the
  app never asked, so nothing could be recorded until the microphone was
  allowed by hand in Android's settings; refused, it now says where to allow
  it. Allowed, it records at once, without restarting the app.
- On a touch screen, two fingers zoom a photo in the photo viewer, a double
  tap zooms in and back out, one finger drags a zoomed photo and swipes to
  the next or previous one otherwise. The zoom follows the fingers from
  their first movement, the spot under the fingers stays under them, and a
  photo pinched below its fitted size springs back. Before, a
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
  With a Hebrew keyboard, contact info showed "+57 300 1234567" as
  "1234567 300 57+", and a message that was only a number was reversed the
  same way. Its copy button and menu copy the number alone.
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

- On Android the reactions above a selected message are WhatsApp's app's
  seven, ending with 🎉, in larger cells, with the plus in a grey circle.
- The strip above the box while answering a message shows a bar and the
  author's name in their colour ("You" in green for one's own), then the
  words being answered, as in WhatsApp's apps. It read "Replying to: …".

- On Android the calendar button beside the message box is gone, as in
  WhatsApp's app, which has only send there. **Schedule message** is in the
  chat's menu while something is written.

- On Android, holding a message selects it, as in WhatsApp's app, instead of
  opening a menu over it. The top bar shows the count and the message's
  actions, and its reactions float just above it. One tap adds another
  message; letting go of the last one, Back or the arrow ends the selection.
  Selected rows are tinted green, without check boxes.
- Deleting selected messages asks first, and only one's own messages can be
  deleted that way. Before, the selection's Delete removed every selected
  message at once without asking, including other people's.

- Muting a chat from its menu or from Contact info asks for how long, as in
  WhatsApp's apps: 8 hours (chosen first), 1 week or Always. It muted for
  ever at once. Unmuting is still one tap.

- On Android, pulling a message to the right answers it, as in WhatsApp's
  app: the bubble follows the finger, a reply arrow shows beside it, and
  letting go past the arrow opens the reply with the keyboard. A short pull
  springs back and does nothing, and the conversation still scrolls up and
  down over the bubbles.

- Phone numbers and email addresses in a message are links: a click on a
  number offers to start a chat with it or copy it, as WhatsApp Web does, and
  a click on an address opens the email app. On Android they are drawn as in
  WhatsApp's app: a link green and underlined, a number, an address or a date
  with a dotted line under it. Holding a link, number or address there opens
  what can be done with it (open, copy, start a chat), and holding anything
  else in the message still opens the message's menu.

- On Android, recording a voice message works as in WhatsApp's app. The
  round green button beside the message box sends what is written, and with
  nothing written it records: hold it and lift your finger to send, slide
  left to throw the recording away, or slide up onto the lock to go on with
  your finger off. A tap also starts a recording that goes on by itself.
  That recording shows its time and a live waveform, with a bin, Pause or
  Continue, and Send. Before, a tap started recording and a stop square
  sent it, with no time shown and no way to throw it away.

- A photo chosen with Photos & videos opens in the preview first, as in
  WhatsApp's apps, so it can get a caption or a turn, or be put back. Before,
  it was sent at once. The photo file itself is left where it was. Videos
  still go at once.

- New chat's search box sits right under the header with WhatsApp Web's
  spacing, and the "(You)" row's default picture takes Web's colour from this
  account's LID, which `status.get` now gives as `user_lid`.

- On Android, `adb shell setprop debug.whatsappgo.logs 1` before the app
  starts now also sends the WhatsApp library's own log to logcat, at INFO,
  and the daemon logs how many conversations each history sync brought.

## Known issues

- On Android, swiping the app away from the recent apps stops its connection,
  and its notifications, until it is opened again.
