# Unreleased changes

These changes are committed after the `v0.1.33` tag and are not in any
published artifact. Build from source containing them and restart that build to
use them; a rebuild does not replace an already running process.

## Fixed

- Contacts' status updates are received. WhatsApp sends most of them in a form
  the older whatsmeow acknowledged and then discarded, so only a few of the
  statuses WhatsApp Web shows ever appeared here. The updated whatsmeow
  decrypts them like any other message.
- Reading a chat on the phone no longer marks messages that arrived after it as
  read here: the chat stays unread from the first message the phone had not
  seen.

## Changed

- whatsmeow, the library that speaks WhatsApp's protocol, is updated from its
  2026-08-28 commit to its 2026-12-22 one, with the libraries it needs. The
  first start migrates the session database by one step, which adds a column
  the older version ignores, so an older build still opens it. Blocked
  contacts are now listed by both their LID and their phone number, so Block
  and Unblock show correctly in either kind of chat.
- An AI assistant using `whatsappmcp` is offered reading and messaging by
  default. The other tools are opt-in options in the assistant's MCP
  configuration: `--files-dir FOLDER` for sending files from one folder,
  `--allow-changes` for changing chats, groups, contacts and settings,
  `--allow-account-tools` for exporting, unlinking and linking the account,
  and `--allow-all` for everything. A tool that is not switched on says which
  flag allows it. An assistant set up before this change keeps reading and
  messaging; add the flags it needs to its configuration.
- A chat with someone your phone has not saved is titled by their number, as
  WhatsApp writes it ("+57 310 8863302"), with the name they gave themselves
  shown as "~name" in contact info. Saved contacts and businesses keep their
  names. Searching finds such a chat by either. As in WhatsApp Web.
- A contact or group with no photo gets WhatsApp Web's colours: one of ten
  pastel backgrounds with a matching letter, picked from the address as Web
  picks it, and the person icon when there is no name.
- Times are written as the system's locale writes them, without a leading zero
  on the hour ("7:04", or "7:04 PM"), in the chat list, bubbles and last seen,
  as in WhatsApp Web.
- The chat ⋮ menu follows WhatsApp Web's order and gains "Add to list". Block,
  Clear chat and Delete chat sit below a divider at the end, not in red, as in
  Web.
- The message box is drawn as in WhatsApp Web: a rounder pill with a soft
  shadow and no border, 12 from the window's edges, round 40-pixel buttons,
  and 15-pixel text. The keycaps that choose Enter or Ctrl+Enter stay.
- Contact info shows the About a person has on their profile, under the photo
  as in WhatsApp Web, when they have one and let this account see it. It is
  read once per person while the window is open; `contact.about` reads it from
  the API.
- A followed channel's row reads as in WhatsApp Web: the channel's photo, its
  newest post rather than its description, when that came, and how many posts
  are unread, at a chat row's size.
- A channel's Mute and Leave moved from its row in the Channels list into the
  open channel's ⋮ menu, as in WhatsApp Web: "Mute notifications" there mutes
  the channel, and "Unfollow channel" leaves it (not offered to its owner).
- New chat lists the people saved in the phone's address book, A to Z under
  their letters, as in WhatsApp Web, after a row for this account with its
  number written as WhatsApp writes it ("+57 311 2522689 (You)", "Message
  yourself"); before, it listed recent chats. Each person has their picture,
  fetched as the list scrolls, or the default picture in Web's colour. The
  search is ready for typing as it opens, and the dial pad at the top opens
  the number entry for a chat with someone not saved. Web's About line under
  each name is left out: it would take a request per person.
  `contacts.all` reads the list from the API, and `status.get` gives this
  account's number as `user_phone`.
- Contact info is laid out as in WhatsApp Web: rounder action tiles without a
  border, row icons and text at Web's positions, and wider section gaps. The
  number under the name is written as WhatsApp writes it ("+57 311
  2000000"); chats carry it as `display_phone`. Its rows follow Web's order
  (Starred messages, Mute notifications with Web's toggle, Disappearing
  messages, Encryption; then Add to Favorites and Export chat), and Clear
  chat, "Block <name>" and Delete chat end it in Web's red.
- The Chats menu matches WhatsApp Web's: "Mark all as read" appears only while
  a chat is unread, "Join group with link" moved to New chat, and a menu opened
  with the mouse shows no focus ring until an arrow key is pressed.
- An Android app, as a beta: `WhatsAppGo-android-arm64.apk`, for arm64 phones
  with Android 9 or newer, with the background service running inside it. It
  needs no Google services. It is signed with the project's release key, whose
  certificate's SHA-256 the README gives; every later version is signed with
  the same key, so it installs over this one. See "Android" in
  docs/CROSS_PLATFORM.md for what is still missing.
- The Android app notifies new messages, and stays connected in the
  background for them. A tap on one opens its chat.

## Known issues

- On Android, swiping the app away from the recent apps stops its connection,
  and its notifications, until it is opened again.
