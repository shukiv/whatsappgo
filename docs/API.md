# Command-line and bot API

`whatsappctl` is the supported automation interface for WhatsAppGo. It talks to
the backend already owned by the desktop application; it never starts a second
WhatsApp connection or a separate service. Keep WhatsAppGo running and select
the account profile once before controlling it.

The client prints one JSON value to standard output and machine-readable errors
to standard error. Successful commands exit 0 and failures exit non-zero.

> **This API is the fastest way to get a number banned.** WhatsAppGo is an
> unofficial client, and using one breaches WhatsApp's Terms of Service on its
> own; automated sending is what turns that into enforcement against the phone
> number. Automate only accounts and conversations you are authorized to use.
> Do not send spam or bulk messages, contact people who have not asked to hear
> from you, bypass consent, scrape, run many accounts from one place, or build
> reply loops. Rate-limit anything that sends. A ban applies to the number, not
> to this software, and cannot be undone from here. See
> [security and privacy](SECURITY.md) for the rest of the risk.

## Start here

```bash
# The default account
whatsappctl status
whatsappctl --pretty chats --limit 20
whatsappctl messages --chat '15551234567@s.whatsapp.net' --limit 50
whatsappctl search --limit 20 invoice

# A named account tab
whatsappctl --profile work status

# Send by international number or by the JID returned from `chats`
whatsappctl send --to +15551234567 'Hello from my bot'
printf 'First line\nSecond line\n' |
  whatsappctl send --to '15551234567@s.whatsapp.net'

# Files, pictures, audio, and voice notes
whatsappctl send --to +15551234567 --file ./report.pdf --caption 'Report'
whatsappctl send --to +15551234567 --file ./note.ogg --voice

# Validate a WhatsApp number and open its local chat
whatsappctl contact --phone +15551234567

# Save a name in WhatsAppGo's local chat database
whatsappctl contact --phone +15551234567 --name 'Alice'
```

`contact --name` cannot edit the phone's address book. The linked-device
protocol does not offer a supported address-book write operation. It saves a
local WhatsAppGo label so a bot can identify the conversation without inventing
an unsupported phone-side capability.

## Interactive messages and community operations

These RPC methods are exposed through API discovery and the generic RPC command.
They use the existing owner-only local transport and active profile.

| Method | Parameters | Result / safeguards |
| --- | --- | --- |
| `poll.info` | `chat_jid`, `message_id` | Question, options with `name/count/selected`, selection `limit`, `pending` decryption flag. Local received totals only. |
| `poll.create` | `chat_jid`, `question`, `options`, `multiple` | Sent ID. Question ≤255 characters; 2–12 distinct answers, each ≤100. |
| `poll.vote` | `chat_jid`, `message_id`, `options` | Replace own selected option names; empty array retracts. Uses encrypted votes. |
| `event.info` | `chat_jid`, `message_id` | Name, description, millisecond start/end, cancellation and location. No RSVP. |
| `group.invite_preview` | `link` | JID, name, description, participant count, approval requirement; does not join. |
| `group.join_previewed` | `link`, `expected_jid` | Rechecks identity before joining. `joined:false` means membership was not confirmed. |
| `group.invite_qr` | `chat_jid` | Current `link` and `image` PNG data URI; checks invitation permissions. |
| `community.info` | `chat_jid` | Description, `can_manage`, `linked` and `available` groups. |
| `community.description` | `chat_jid`, `description`, `previous` | Current-admin and previous-value checks; ≤2048 characters. |
| `community.link` | `chat_jid`, `child_jid`, `action` (`link`/`unlink`) | Rechecks permissions; protects announcement groups. |
| `status.audience_contacts` | none | Audience `type` and resolved `people`; read-only. |
| `message.send_buttons` | `chat_jid`, `text`, `footer`, `buttons`, `reply_to` | Sent message. 1–3 buttons, each with a distinct `id` (≤256 characters) and a `title` (≤20). Text ≤1024, footer ≤60. A tap arrives as `message.tapped`. Read the warning below before using it. |
| `message.send_list` | `chat_jid`, `text`, `footer`, `button_text`, `sections`, `reply_to` | Sent message. One button (`button_text` ≤20) opens up to 10 choices in all, across up to 10 sections. Each choice needs a distinct `id` (≤256) and `title` (≤24), and may carry a `description` (≤72); a section heading is ≤24. Text ≤4096. A tap arrives as `message.tapped`. Same warning as above. |
| `message.answer_prompt` | `chat_jid`, `message_id`, `choice_id` | Sent message. Presses one of the answers a **received** question offered. The choice is checked against that question as it was stored: a `choice_id` the question did not carry is refused, and so is a question this account asked itself. Arrives at the asker as a reply carrying the chosen title, which is what a tap from a phone looks like. |

`message.tapped` identifies the `chat_jid`, the `message_id` of the prompt that was
tapped, the `selected_id` of the chosen button, its `selected_title`, the
`sender_jid` of whoever tapped and the `tap_id` of the answer itself, so a
repeated answer can be told from a redelivered one.

**`verified` is the field to check before acting on an answer.** Everything in
an answer is written by whoever sent it, including which message it claims to
answer and which button it claims was pressed, so anyone able to write into a
conversation can send something shaped like an answer to a question nobody asked
them. `verified` is `1` only when the quoted message is a question this account itself
asked in that same conversation **and** `selected_id` is one of the choices that
question offered. The choices are recorded when the prompt is sent, so an
ordinary message of ours cannot be quoted and answered, and a genuine prompt
cannot be answered with an identifier it never put on the screen. An answer that
fails the check still arrives, marked `0`, because a dropped answer is the
failure this event exists to end and an answer to a prompt older than this
device's history is unproven rather than forged. A caller acting on an answer -
approving something, say - must require `verified=1`, and must still decide for
itself whether `sender_jid` is the person it asked: in a group, every member can
see the question and press the button. A prompt sent by some other client, or
before this daemon recorded choices, answers `0` for the same reason. The title travels beside the
identifier because the identifier comes out of a JSON document whose key
WhatsApp documents nowhere, while the title is a plain field in every answer
shape: where `selected_id` is empty, `selected_title` still says which button was
pressed.

`message.unmapped` reports a received message this client cannot read, naming
the protobuf `fields` it carries along with `chat_jid`, `message_id` and
`sender_jid`. Such a message used to be dropped without a trace, which is how a
tapped button could be delivered, acknowledged to WhatsApp and then vanish.
Transport envelopes - key distribution, a message context, a protocol message -
are machinery rather than something that failed to be read, and are not
reported. The same tap also arrives as an ordinary `message.upsert`, as a
reply whose body is the chosen title. An interactive answer that is not a button
tap - a form or an address flow, which this client never sends - also reaches
this event, with an empty `selected_id`; treat an empty `selected_id` as "not a
button tap" rather than as a choice. Button titles, like identifiers, must
differ from each other: WhatsApp requires it, and the reader could not tell two
identical answers apart.

`poll.updated` identifies `chat_jid` and `message_id`; `community.updated` identifies
`jid`. Old encrypted votes are retained until their key arrives, and later history
cannot overwrite a newer vote. Revoked/view-once messages never expose these
details. API clients must not automatically retry sends after an uncertain reply.

## Tappable prompts draw on Android, and this client now shows them too

`message.send_buttons` sends the only shape a linked device can send at all: an
interactive message carrying a native flow, with the stanza node WhatsApp's
servers require beside it. The legacy `ButtonsMessage` and `ListMessage` shapes
are refused outright for a linked device, so they are not used here.

This is now established rather than hoped for. On 2026-10-21 a prompt sent this
way was accepted by WhatsApp from an ordinary linked account - a message id and
a `sent` status, no 405 and no 479 - and the account holder photographed the
result on an Android phone: the question, its footer, and two pressable rows
below it. A press arrived back as `message.tapped`. Both halves are therefore
observed, the second one first-hand.

Whether it draws on iOS and on WhatsApp Web is still **not** established here.
Reports from other projects through October 2026 say it renders on all three,
but only Android has been seen from this project.

Receiving one is a separate matter, and was broken until 2026-10-21. WhatsApp
has four shapes for a question with tappable answers, and this client mapped the
four shapes an *answer* arrives in and none of the four a *question* arrives in,
so a received prompt had no kind and was dropped before it was stored: it was
absent from the conversation rather than merely undrawn. All four are now read -
the interactive native flow for both quick replies and lists, and the legacy
buttons, list and hydrated-template shapes - and the choices arrive on the
message as `prompt`, with its `footer`, its `label` when the choices sit behind
a button, and a `choices` array of `id`, `title` and `description`. A link or
dial button on a template is deliberately left out: it answers nothing, and
drawing it as a choice would offer to send something that is not an answer.
Press one with `message.answer_prompt`.

This is also not an official interface. The stanza declares the sender a third
party, which is accurate and deliberate, and sending unofficial message shapes
carries a risk to the account. Where a reliable choice matters more than the way
it looks, `poll.create` is official, renders everywhere, and reports answers
through `poll.updated`.

## Where a message may be sent

`message.send`, `message.send_media`, `message.send_contact`, `message.send_buttons`,
`message.send_list`, `message.answer_prompt`, `message.forward` and `sticker.send` write to a person (`@s.whatsapp.net` or `@lid`) or a group
(`@g.us`). Every other address is refused.

This matters for a bot that answers what it receives. A status update arrives
as an ordinary `message.upsert` whose `chat_jid` is `status@broadcast`, so
replying to the chat an event came from would publish a status update to your
contacts rather than write to a person. Publish a status deliberately with
`status.post`, which carries the audience.

Channel addresses (`@newsletter`) are refused for the same reason: a message to
a channel is a post to everybody who follows it. Posting has a method of its
own, `channel.post`, which takes the channel's `jid` and the `text` and works
only in a channel this account owns or administers; for any other channel it
answers "only the people who run this channel can post in it". `channels.list`
says which those are: each channel carries this account's `role` in it, one of
`owner`, `admin`, `subscriber` or `guest`. Posts are text only for now.

```bash
whatsappctl call channel.post '{"jid":"120363421242390117@newsletter","text":"Opening hours change on Monday"}'
```

Replying to a status is unaffected: address the reply to the person who posted
it and name the status in `reply_chat_jid`.

```bash
whatsappctl call message.send '{"chat_jid":"15551234567@s.whatsapp.net","text":"nice photo","reply_to":"STATUS_ID","reply_chat_jid":"status@broadcast"}'
```

## Group mentions

`message.send` accepts an optional `mentions` array of `{ "jid": "456@lid",
"name": "Alice" }` entries. The destination must be a group (`@g.us`), and
`text` must contain each member's whole wire token, such as `@456`. Only numeric
`@lid` and `@s.whatsapp.net` identities are accepted, with at most 128 unique
members. The name is display text; the member JID is encoded in WhatsApp's
`ContextInfo.MentionedJID`. A typed `@Alice` without explicit metadata is plain
text, not a notification. Mentions can accompany a quote and link preview.

Message results retain the original wire `body` and expose optional `mentions`
for display. Read-side name resolution uses local contact, account and PN/LID
caches; old rows may receive display-only labels without changing their stored
body. Revoked and view-once messages do not expose mention metadata.

## Share one contact card

`contacts.shareable` searches locally stored direct contacts, including archived
chats and known phone aliases. It returns at most 100 entries; an empty query
lists the first page. Opaque identities without a phone mapping are omitted.

```bash
whatsappctl call contacts.shareable '{"query":"Alice"}'
whatsappctl call message.send_contact '{"chat_jid":"15559876543@s.whatsapp.net","reply_to":"","contact":{"name":"Alice","phone":"+15551234567"}}'
```

The second call sends immediately. Review the destination and card first.
Only the supplied name (1–100 characters, single line) and international phone
number (`+`, 7–15 digits; spaces, parentheses, dots and dashes are normalized)
are encoded into a vCard contact message. Direct and group conversations are
supported, not channels or status broadcasts. A successful result is stored as
`kind: "contact"` and emits `message.upsert`. This method does not modify either
party's address book. Multiple-contact cards are not supported yet.

## Live events

`events` is a continuous JSON Lines stream. Each line is independently valid
JSON, making it suitable for `jq`, Python, Go, or a process supervisor.

```bash
whatsappctl events
whatsappctl --profile work events --event message.upsert --event message.receipt

whatsappctl events --event message.upsert |
  jq -c 'select(.data.from_me == false) |
         {chat: .data.chat_jid, id: .data.id, text: .data.body}'
```

Stop it with `Ctrl+C`. A production bot should ignore its own messages, keep a
deduplication set keyed by chat JID and message ID, rate-limit replies, and
persist its last processed IDs before taking an external action.

`chat.presence` carries `chat_jid`, normalized `sender_jid`, `state`
(`composing` or `paused`), and `media` (`audio` for recording). Group composing
events also carry `sender_name` when a local saved name, cached contact name, or
known phone number is available. Names are optional plain text, not markup.
PN/LID aliases are normalized using local mappings; an opaque LID is never
advertised as a phone number. Track group activity by both chat and sender:
one member pausing must not clear another member. Expire activity after ten
seconds without a new composing event, and clear it on disconnection.

## Raw calls

Every backend operation is available through `call`. Parameters can be a
literal JSON object, `-` for standard input, or `@path` for a JSON file.

```bash
whatsappctl call chat.typing '{"chat_jid":"15551234567@s.whatsapp.net","typing":true}'
whatsappctl --pretty call chat.info '{"chat_jid":"15551234567@s.whatsapp.net"}'
whatsappctl --pretty call chat.shared '{"chat_jid":"15551234567@s.whatsapp.net","category":"links","offset":0,"limit":60}'
whatsappctl call chat.set_read '{"chat_jid":"15551234567@s.whatsapp.net","value":true}'
whatsappctl call message.react '{"chat_jid":"15551234567@s.whatsapp.net","message_id":"ID","sender_jid":"","emoji":"👍"}'
whatsappctl call message.pin '{"chat_jid":"15551234567@s.whatsapp.net","message_id":"ID","sender_jid":"","duration_seconds":604800}'
whatsappctl call message.unpin '{"chat_jid":"15551234567@s.whatsapp.net","message_id":"ID","sender_jid":""}'
whatsappctl call message.star '{"chat_jid":"15551234567@s.whatsapp.net","message_id":"ID","sender_jid":"","from_me":true,"starred":true}'
whatsappctl --pretty call messages.starred '{"limit":50}'
whatsappctl call message.forward '{"chat_jid":"15551234567@s.whatsapp.net","message_id":"ID","to_chat_jid":"15559876543@s.whatsapp.net"}'
whatsappctl call message.edit '{"chat_jid":"15551234567@s.whatsapp.net","message_id":"ID","text":"Corrected"}'
whatsappctl --pretty call message.revisions '{"chat_jid":"15551234567@s.whatsapp.net","message_id":"ID"}'
whatsappctl --pretty call message.receipts '{"chat_jid":"120363000000000000@g.us","message_id":"ID"}'
whatsappctl call message.delete @delete.json
printf '{"query":"contract","limit":25}' | whatsappctl call messages.search -
```

Use discovery instead of hardcoding an undocumented list:

```bash
whatsappctl --pretty discover
whatsappctl discover | jq -r '.methods[].name'
```

Discovery reports the protocol version, method names, whether they mutate
state, example parameters, and every event name supported by this build.

## Convenient commands

| Command | Purpose |
| --- | --- |
| `status` | Connection, login, user JID, and last state change |
| `discover` | Machine-readable API and event catalogue |
| `chats` | List/search chats; supports `--limit`, `--offset`, `--query`, `--archived` |
| `messages` | Page a chat with `--chat`, `--before`, and `--limit` |
| `search` | Full-text search of locally stored message bodies |
| `contact` | Resolve an international number and optionally save a local label |
| `send` | Send text, stdin, files, images, audio, voice notes, replies, and link previews |
| `download` | Download one attachment by chat JID and message ID |
| `call` | Invoke any raw API method |
| `events` | Stream live backend events as JSON Lines |

Global flags must precede the command:

```text
--profile NAME       account tab; default is "default"
--socket PATH        explicit Unix socket, primarily for development
--timeout DURATION   call/dial deadline; default is 30s
--pretty             indent one-shot JSON output
--version            print the client version
```

Text sends automatically resolve an Open Graph preview. Add `--no-preview` to
skip that lookup. `--reply-to ID` replies to a message. With `--file`, use
`--caption` for text and `--voice` only for an audio file.

## Method reference

Local per-profile notification preferences:

- `notifications.get` returns booleans: `messages`, `groups`, `calls`, `previews`,
  `sounds` (incoming master), `messages_sound`, `groups_sound`, `calls_sound`, `statuses_sound`
  default true; `statuses`, `messages_reactions`, `groups_reactions`, `outgoing_sound`, `security` default
  false. Existing master-sound preferences are preserved.
- `notifications.set` takes `{"name":"previews","value":false}` and returns
  the saved preferences. Only the names above and a boolean value are valid.
- `notifications.updated` broadcasts the saved values. These settings affect
  desktop alerts, not WhatsApp privacy settings or message/history delivery.
  `sounds` is honored by the Linux notifier; other desktops use OS controls.
- Opt-in `statuses` alerts cover new incoming text/photo/video/audio status
  messages under five minutes old, not history, edits, replays, own updates or
  likes/mentions. Muted senders stay quiet; `previews` and the sound switches
  apply. Their `notification.received` click target is `status@broadcast`, which
  the desktop opens as the Status page without selecting a broadcast chat.
- `notifications.test_sound` takes `{"kind":"incoming"}` or `"outgoing"`.
  It plays the Linux desktop sound without sending a WhatsApp message and
  reports missing audio dependencies/output failures.
- `notifications.present` takes no parameters and keeps a daemon started with
  `--notifications=false` posting desktop notifications until the connection
  that asked closes. It returns `{"presenting":true}` once the daemon posts
  them itself, and fails only when the daemon cannot reach the session bus. A
  notification the daemon then fails to post - no notification service owns the
  name - is sent to clients unhandled, as `notification.received` with
  `handled` `"0"`. A daemon started with notifications on presents them anyway.
  The desktop window sends it on every connection it opens, to the profile it
  shows and to the others it watches, so a daemon it finds already running - one
  the MCP server or a service manager started - still shows notifications while
  the window is open.
- `preferences.get` / `preferences.set` use the same name/boolean contract for
  `download_image`, `download_video`, `download_audio`, `download_document`,
  `download_sticker` (default true) and `disable_link_previews` (default false).
  Updates emit `preferences.updated`. Manual downloads bypass auto-download
  preferences; existing files are preserved and in-flight requests may finish.
- `profile.set_name` takes `{"name":"New name"}` (one line, 1–25 Unicode
  characters), sends a WhatsApp app-state change and updates connection status.
- `profile.get` returns the connected account's `name`, `about`, and locally
  cached `avatar_path`, refreshing the photo with the server's picture ID.
  Missing/private photos do not prevent About readback.
- `profile.set_photo` takes `{"path":"/absolute/prepared.jpg"}` to change the
  connected account's own photo, or `{"remove":true}` with no path to remove it.
  The upload must be a complete 640×640 JPEG under 2 MiB. A recipient/group JID
  is not accepted. Success returns `{"ok":true}` after the server acknowledges
  and emits `profile.changed` with `{"photo":true}`. The desktop prepares a
  private metadata-free copy and requires a preview/Save or removal confirmation;
  API callers must supply their own prepared file and explicit consent.
- `status.audience` returns the default broadcast audience: `type` (`contacts`,
  `blacklist`, or `whitelist`) and `jids`. This is read-only; edit exceptions on
  the phone. It is separate from About visibility.
- `privacy.default_timer.set` takes `{"seconds":86400}`. Only `0` (off), `86400`,
  `604800`, or `7776000` are accepted. Success returns `{"ok":true,"seconds":...}`.
  This changes the WhatsApp account default for **new chats**, not existing chat
  timers. The library has no current-default getter; the acknowledgement must
  not be treated as a current-value read. WhatsAppGo retains local history even
  when disappearing messages are enabled.
- `privacy.get` exposes `about`; `privacy.set` accepts `about` for About
  visibility. The old `status` field/name remains a compatibility alias for
  **About**, not the status-broadcast audience. `contact_blacklist` can be read
  but cannot be selected without an exception-list editor; use the phone.
- Enabling `security` produces recent security-code-change alerts (silent on Linux),
  respecting chat mute and suppressing repeated events for five minutes.
- `privacy.set` additionally accepts `call_add` (`all`, `known`), `messages`
  (`all`, `contacts`) and `defense` (`on_standard`, `off`). These are account
  settings, unlike local notification and download preferences. Unsupported
  values from a server remain unknown rather than becoming a default toggle.

All parameter objects reject unknown fields.

Media message results retain `kind: "video"` for MP4 GIFs and carry
`gif_playback: true` when the protocol marks them as looping animations. The
flag survives persistence, pagination, search and forwarding. It defaults to
false for older records. Sticker display results can additionally include
`sticker_source` (a retained local WebP path) and `sticker_animated: true`;
`media_path` remains the static PNG fallback for clients without WebP support.
The sticker fields are display metadata, not upload paths accepted from a peer.

| Method | Parameters | Result/action |
| --- | --- | --- |
| `rpc.discover` | `{}` | API metadata |
<<<<<<< HEAD
| `status.get` | `{}` | Connection status: `user_jid` is the linked account and `user_phone` its number as WhatsApp writes it (`+57 300 1234567`), `user_lid` its LID. After WhatsApp logs the device out, `state` is `logged_out` and `last_error` carries WhatsApp's reason code, until the profile is linked again |
=======
| `status.get` | `{}` | Connection status: `user_jid` is the linked account and `user_phone` its number as WhatsApp writes it (`+57 300 1234567`). After WhatsApp logs the device out, `state` is `logged_out` and `last_error` carries WhatsApp's reason code, until the profile is linked again |
>>>>>>> privacy-numbers
| `bugreport.environment` | `{}` | Safe environment `fields`, `rendered` text, fixed `program: "whatsappgo"`, intake `endpoint`, public `public_url`, and `authenticated_available` (local key present and readable, not server-validated) |
| `bugreport.submit` | `subject`, `body` | Submit to Jabali Bugs Intake and return `{ "url": "..." }`; requires a daemon-side intake key. See [bug reporting](BUG_REPORTING.md) |
| `update.status` | `{}` | The installed version, any newer release, and whether this build can install one |
| `update.check` | `{}` | Ask GitHub now instead of waiting for the next three-hourly look |
| `update.download` | `{}` | Start downloading this platform's artifact; reports itself with `update.progress`, `update.ready` and `update.failed` |
| `connection.connect` / `connection.disconnect` | `{}` | Connect or disconnect this linked device |
| `pairing.start` | `{}` | Start QR pairing and emit pairing events. The exchange belongs to the daemon, not to the connection that started it, so a client may close its connection and reconnect to watch for the code. A profile that was logged out can be paired again at once, without restarting the daemon |
| `pairing.phone` | `phone` | Return a phone-pairing code. The daemon keeps watching for the phone to accept it, and reports `pairing.success` when it does |
| `account.logout` | `{}` | Unlink the profile; destructive |
| `profile.export` | `path`, `include_media` | Write the account to a portable archive; see [moving an account](#moving-an-account-to-another-machine). The archive carries the device credentials |
| `chats.list` | `limit`, `offset`, `query`, `archived` | Chat array; optional `last_message_sender_jid` and `last_message_sender_name` identify the preview's sender. Group sender names prefer locally saved contact names (including PN/LID aliases), then the message's push name. `scheduled_count` is how many messages are written and waiting to go in that chat; a conversation with one is listed even when nothing has been said in it yet, and sorts by whichever is later, its last message or its most recent scheduling. A direct chat with someone the phone has not saved, and who is not a business, also has `unsaved_number`, the number as WhatsApp writes it (`+57 300 7654321`), and `push_name`, the name the person gave themselves: WhatsApp titles such a chat by the number and shows the name as `~name`. `title` keeps the name either way. `chats.search` and `chat.info`'s `chat` carry the same two fields, and `chats.search` also matches a chat's phone number when the chat is kept under its LID. |
| `chats.archived_count` | `{}` | Archived count |
| `chats.unread_count` | `{}` | Exact unread-message total for the profile's visible chats |
| `chat.info` | `chat_jid` | Contact/chat metadata, phone alias, exact shared-content counts, and a six-item preview |
| `group.info` | `chat_jid` | Live group description, creation metadata, participants, roles and permissions; requires a connected WhatsApp session |
| `group.create` | `name`, `participants` | Create and return a group chat; name 1–100 Unicode characters, 1–1023 user JIDs; validates and deduplicates members before sending |
| `group.set_info` | `chat_jid`, `field`, `value`, `previous` | Save `name` or `description`; checks fresh permissions and expected previous text; empty description removes it |
| `group.set_photo` | `chat_jid`, `path` or `remove: true` | Set a prepared group photo or explicitly remove it; fresh membership/edit-info permission required |
| `group.set_permission` | `chat_jid`, `field`, `value`, `previous` | Save one group permission; explicit boolean value/previous and current admin rights required |
| `group.requests.list` | `chat_jid` | Current admins can read pending join requests, including applicant identity and request timestamp |
| `group.requests.review` | `chat_jid`, `participant`, `requested_at`, `action` | Confirm one still-pending request with `approve` or `reject`; fresh admin and timestamp checks required |
| `group.invite_link` | `chat_jid`, optional `reset` (default false) | `{ "link": "..." }`; permitted members can fetch, only admins can reset/revoke the old link |
| `group.members` | `chat_jid`, `action`, `participants` | Add/remove/promote/demote 1–100 user JIDs; checks current membership and permissions; partial failures return an error |
| `group.leave` | `chat_jid` | Leave the group; preserves local messages and media |
| `chat.shared` | `chat_jid`, `category`, `offset`, `limit` | Page local `media`, `documents`, or `links` for one chat; `all` is also accepted |
| `chat.pin` / `chat.mute` / `chat.archive` / `chat.set_read` | `chat_jid`, `value` | Change synchronized chat state |
| `chat.read` | `chat_jid`, `sender_jid`, `message_ids`, `timestamp` | Send receipts and clear local unread state |
| `chat.typing` | `chat_jid`, `typing` | Set composing/paused presence |
| `chat.avatar` | `chat_jid` | Fetch/cache avatar and return its path |
| `chat.export` | `chat_jid`, `path`, optional `replace` | Write the conversation to an absolute path, owner-only. An existing file is kept and the call fails unless `replace` is true; the desktop passes it after its save dialog has asked. |
| `statuses.list` | `{}` | Active (last 24 hours) status stories grouped by sender; each group contains resolved identity fields and chronologically ordered `items` |
| `calls.list` | `{}` | Locally synchronized call records |
| `contact.about` | `jid` | The About text a person (`@s.whatsapp.net` or `@lid`) shows on their profile; empty when they have none or keep it from this account. Needs a connection. |
| `contacts.all` | `{}` | The people saved in the phone's address book, A to Z, each once: `jid` (the address the person's chat is filed under: the LID when known, as in WhatsApp Web), `name`, `phone`, `avatar_path` when a picture is kept. Not this account itself. |
| `channels.list` | `{}` | Followed channels, each with its `role`, `avatar_path` (the channel's picture, when it has one), and the newest post kept here: `last_message_preview`, `last_message_at` and `unread_count` |
| `communities.list` | `{}` | Joined communities |
| `community.create` | `name` | Create a community and return its metadata; trimmed name 1–100 Unicode characters, no controls, requires a connected WhatsApp session |
| `messages.list` | `chat_jid`, `before`, `before_id`, `limit` | Message page with pagination cursor; newest page also supplies `unread_count` and `first_unread_id` when available, for a stable unread divider. A group message from someone else also has `sender_contact`, the name this phone saved the sender under (found on the LID or the number), or, for someone not saved, `sender_phone`, their number as WhatsApp writes it; `sender_name` stays the name they gave themselves. `sender_avatar_path` is the sender's picture when this computer has one (the picture of their own chat); `chat.avatar` with the sender's address fetches a missing one. A reply also has `reply_sender_jid`, the quoted writer's address, and in a group `reply_sender_contact` or `reply_sender_phone`, named the same way. Live `message.upsert` events carry the same fields. Names are plain text, not markup. |
| `messages.search` | `query`, `limit` | Local text-search results |
| `messages.on_date` | `chat_jid`, `start`, `end` | First locally stored message in the half-open millisecond range `[start,end)`. Returns `chat_jid` and `message_id` (empty if none). Supply local midnight and the next local midnight to preserve DST days. Read-only; rejects invalid ranges or intervals longer than 26 hours. |
| `link.preview` | `text` | Open Graph metadata and thumbnail bytes |
| `history.request` / `history.refresh` | `chat_jid`, `limit` | Ask WhatsApp for older/recent linked-device history |
| `message.get` | `chat_jid`, `message_id` | One stored message with its reactions and quoted line, for applying a small change without reloading a page |
| `message.download` | `chat_jid`, `message_id` | Download/cache media and return its local path |
| `message.send` | `chat_jid`, `text`, `reply_to`, `reply_chat_jid`, `link_preview` | Sent message; `reply_chat_jid` identifies a quoted message stored in a different chat. `chat_jid` must be a person or a group |
| `message.send_media` | `chat_jid`, `path`, `caption`, `reply_to`, `voice`, `document`, `gif`, `sticker`, optional `thumbnail`, `seconds`, `width`, `height` | Sent media message; path must be local. `document` preserves file semantics, `gif` sends a looping MP4 (up to 16 MiB), `sticker` sends WebP (up to 1 MiB, at most 512×512). These flags and `voice` are mutually exclusive and default to false. Stickers have no caption. A video, GIFs included, can say what phones show before downloading it: `thumbnail` is a base64 JPEG (at most 64 KiB and 1024×1024; WhatsApp's apps send about 160 pixels on the longer side), `seconds` its length, `width` and `height` the upright picture size, both or neither. Without them a phone shows a grey box with no length. They are refused with `document`, `voice` or `sticker`, and ignored when the file is not a video. |
| `sticker.send` | `chat_jid`, `message_id`, `to_chat_jid`, optional `reply_to` | Reuse a non-deleted sticker from this account's history. Restores/downloads the original WebP, not its PNG display thumbnail; does not add a forwarded label. |
| `message.react` | `chat_jid`, `message_id`, `sender_jid`, `emoji` | Add reaction; empty emoji removes it |
| `message.pin` | `chat_jid`, `message_id`, `sender_jid`, `duration_seconds` | Pin for 86400, 604800, or 2592000 seconds |
| `message.unpin` | `chat_jid`, `message_id`, `sender_jid` | Remove the chat's pinned message |
| `message.star` | `chat_jid`, `message_id`, `sender_jid`, `from_me`, `starred` | Star or unstar for the whole account |
| `messages.starred` | `limit`, optional `chat_jid` | Starred messages newest first; omit `chat_jid` or leave it empty for all chats. The chat filter resolves aliases and is applied before the limit. A group message from someone else has `sender_contact`, `sender_phone` and `sender_avatar_path`, as in `messages.list`. |
| `message.forward` | `chat_jid`, `message_id`, `to_chat_jid` | Re-send into another chat, marked as forwarded. Media must be downloaded first; a missing attachment returns an error, never a caption-only text forward. |
| `message.edit` | `chat_jid`, `message_id`, `text` | Edit eligible sent text |
| `message.delete` | `chat_jid`, `message_id`, `sender_jid` | Delete an eligible message for everyone |
| `message.delete_for_me` | `chat_jid`, `message_id` | Delete any stored message for this account only, on every linked device, as WhatsApp's "Delete for me" does; the others in the chat keep it. The message's key is read from the stored message. Emits `message.deleted` with `chat_jid` and `message_id`, which also arrives when the phone or another device deleted a message for this account. |
| `message.revisions` | `chat_jid`, `message_id` | Every earlier version of one message, oldest first: `revision`, `body`, `kind`, `recorded_at` (when that version stopped being current) and `reason` (`edited` or `deleted`). A deleted message keeps its text here and nowhere else. Versions are kept from the moment this daemon version stores them, so a message corrected earlier returns an empty list. |
| `message.receipts` | `chat_jid`, `message_id` | For a message you sent to a group: each member whose phone reported on it, with `jid`, `delivered_at`, `read_at` and `played_at` in Unix milliseconds (0 means not yet). Members who have not received it yet are not listed. Receipts are kept from the moment this daemon version stores them, so an older message returns an empty list. |
| `contact.resolve` | `phone` | Validate number and return/create its chat |
| `contact.save` | `phone`, `name` | Resolve number and save a local chat label |

The `params_example` values returned by `rpc.discover` are canonical examples
for the installed version.

`group.info` returns `jid`, `name`, `description`, `created_at` (Unix milliseconds,
zero if unknown), `creator`, `participant_count`, `participants`, `is_member`,
`can_add`, `can_invite`, `can_manage`, `can_edit_info`, `can_edit_permissions`,
`can_send`, and `permissions`. `can_send` is false in a group where only admins
send messages and this account is not an admin; WhatsApp refuses a message sent
there, so clients offer no message box. Each member has `jid`, `aliases`, `name`,
`phone` (without `+`) and `avatar_path` when available, `is_self`, `is_admin`,
and `is_owner`. A member this phone saved also has `contact_name` and
`contact_first_name`; `push_name` is the name they gave themselves, when known.
LID and phone aliases refer to the same person. An uncached avatar
can be requested using `chat.avatar`; group info does not download every photo.

`group.set_info` requires the optional `gateway.GroupInfoEditor` capability.
Names must contain 1–100 Unicode code points (not blank); descriptions can contain
0–2048, including newlines. Unsupported control characters are rejected. Supply
the original field text as `previous`, including an empty string when adding a
description. A fresh group-info read checks membership, the admin-only edit rule,
and whether that field changed since the editor opened. This is an optimistic
preflight, not an atomic compare-and-swap for group names. Description writes also
carry WhatsApp's current topic ID. Community/announcement and suspended groups
are not editable through this route. An already-matching value succeeds without
another write, making a retry after a lost acknowledgment harmless. Saving affects
the real group for all members, not just the local title. Success emits
`group.updated`; a rename also updates the cached title and emits `chat.updated`.

`group.set_permission` requires the optional `gateway.GroupPermissionEditor`
capability. `field` is one of `send_messages`, `edit_info`, `add_members`, or
`approve_new_members`. Both `value` and `previous` must be explicit JSON booleans;
omitted, null, and non-boolean values are rejected. The corresponding
`group.info.permissions` map uses `true` for all members being allowed to
send/edit/add, and for join approval being on. A missing key means unknown,
not false; unknown settings cannot be edited.

Each request reads fresh group metadata, checks current admin identity (including
PN/LID aliases), and changes exactly one permission. Community containers,
default announcement groups, suspended groups, and departed members are excluded.
An already-matching value succeeds without another write; otherwise the original
value must match. This is a preflight check, not an atomic server comparison.
Success returns `{ "ok": true }`. The adapter emits `group.updated` after the
attempt, including errors that might conceal a server-applied change. The desktop
retains the choice/error and refreshes metadata; closing a pending dialog does
not cancel a submitted write. Approval controls the joining policy only; it does
not approve/reject individual pending requests.

`group.set_photo` requires the optional `gateway.GroupPhotoEditor` capability.
Supply a regular, complete 640×640 JPEG at `path` (at most 2 MiB), or an empty/
omitted path with `remove: true`. Other combinations are rejected. The desktop
prepares a private JPEG from a still JPEG/PNG, strips metadata, and leaves the
original unchanged. It retains that private copy until a submitted RPC settles.

The adapter reads fresh group metadata and verifies current membership and
edit-info permission, including PN/LID self aliases and admins. Community
containers, default announcement groups and suspended groups are excluded.
The upstream picture update always uses the group's JID, never the empty
own-profile target. This is a permission preflight, not a comparison against
an expected previous photo ID. Upload requires a returned picture ID; removal
accepts a successful empty response. Success returns
`{ "ok": true, "avatar_path": "…" }` with the refreshed local avatar path,
or an empty path for removal. Only this group's photo cache is removed.
If the server change succeeds but local caching fails, the error explicitly says
so. Uncertain responses require reopening Group info; no automatic retry occurs.
`group.updated` is emitted after attempted writes, and `chat.updated` follows
a fully successful cache update. Closing the dialog does not cancel submission.

`group.requests.list` and `group.requests.review` require the optional
`gateway.GroupRequestManager` capability. Both read fresh group metadata and
require a current admin of an ordinary, non-suspended group (including PN/LID
self aliases and super-admins). Departed members, community containers and
default announcement groups cannot use these methods.

The list response is `{ "requests": [] }`, with each row shaped as
`{ "member": { "jid": "…", "name": "…", "phone": "…", "aliases": [] }, "requested_at": 1700000000000 }`.
Member fields use the same identity model as `group.info.participants`; phone
numbers are only supplied when known. Request times are Unix milliseconds.
A zero timestamp means unavailable, not a request that can be reviewed.
Rows are ordered oldest first. Requests are fetched live, not persisted locally.

Review takes one user JID and the exact positive `requested_at` returned by the
list, plus `action: "approve"` or `"reject"`. Before writing, the adapter reads
the pending list again and requires that same identity and timestamp. Withdrawn
or replaced requests fail without a write. This is a preflight check, **not an
atomic server comparison**: the upstream update accepts the identity and action,
not an expected timestamp. Success requires an acknowledgement for that specific
applicant, without a participant error, and returns `{ "ok": true }`.

An error or missing acknowledgement may conceal an applied change. The adapter
emits `group.updated` after review attempts; the desktop refreshes group metadata
and requires a fresh request list before another decision. It never retries a
review automatically. Closing a pending confirmation does not cancel submission.
Approving affects real group membership; rejecting dismisses that request without
blocking the applicant. Account/chat changes invalidate desktop callbacks.

`group.members.action` is one of `add`, `remove`, `promote`, or `demote`.
Removing/changing your own role or the group owner's role is rejected; use
`group.leave` to exit yourself. A partial server failure may already have changed
some members: refresh `group.info` before retrying. Successful membership changes
and upstream group updates emit `group.updated` with `{ "jid": "...@g.us" }`.
A local leave additionally supplies `left: "true"`. Invitation resets and group
membership writes affect the real WhatsApp group, not just this device.

To reply to a status, send the text to the status owner's direct JID while
quoting the status message from `status@broadcast`:

```bash
whatsappctl send --to alice@lid --text "Great photo" \
  --reply-to STATUS_MESSAGE_ID --reply-chat status@broadcast
```

## Model Context Protocol

`whatsappmcp` serves the same methods to an AI assistant over the Model Context
Protocol. On the first listing it asks the daemon through `rpc.discover` and
turns each method the owner has allowed into a tool (see
[choosing what an assistant may do](#choosing-what-an-assistant-may-do)), so a
method removed from the daemon stops being offered. A tool is the method name with underscores where the method uses dots
(`message.send` becomes `message_send`), and a tool that changes the account is
described as `[mutating]`.

```bash
make mcp                        # builds bin/whatsappmcp
bin/whatsappmcp --profile default
```

It speaks JSON-RPC over standard input and output, one object per line, so a
client starts it as a subprocess. Standard output carries the protocol and
nothing else; the daemon's own log and this server's notices go to standard
error.

| Flag | Meaning |
| --- | --- |
| `--profile` | Which account profile to control. Default `default`. |
| `--socket` | Talk to this socket instead of the profile's own. |
| `--daemon` | Path to `whatsappd`. By default the copy beside this binary, else whatever is on `PATH`. |
| `--no-start` | Never start a daemon; fail if none is listening. |
| `--timeout` | How long one call may take. Default 30s. |
| `--allow-changes` | Opt-in. Also offer the tools that change the account beyond messaging. |
| `--allow-account-tools` | Opt-in. Also offer exporting the account, unlinking it, and linking it. |
| `--files-dir` | Opt-in. The one folder whose files tools may send, and where they may write. |
| `--allow-any-path` | Opt-in. Let tools use any file, not only those in `--files-dir`. |
| `--allow-all` | Opt-in. Offer every tool, including ones the daemon gains later, with any file. |

### Choosing what an assistant may do

Out of the box an assistant may **read the account and send and receive
messages**, and nothing more. Everything else is still there: each further group
of tools is an **opt-in option in the assistant's MCP configuration**, switched
on by adding a flag to the `whatsappmcp` command. Nothing is turned on by the
assistant itself.

| Tools | Offered |
| --- | --- |
| Reading: chats, messages, search, contacts, groups, channels, calls, settings | Always |
| Messaging: send, reply, react, edit, delete, forward, star, pin, polls, read receipts, typing | Always |
| Files, for any tool that takes one: sending media, exporting a chat, a new photo | Only from the folder given with `--files-dir`, or any file with `--allow-any-path` |
| Changes: archive, mute, pin, clear or delete chats; create, join, leave or manage groups, communities and channels; block or save contacts; profile, privacy, settings and status; link previews, updates and bug reports | With `--allow-changes` |
| The linked device: `profile_export`, `account_logout`, `pairing_qr`, `pairing_phone`, `pairing_wait` | With `--allow-account-tools` |
| Every tool, and any file | With `--allow-all` |

A tool that is not switched on is not listed to the assistant. If it is called
anyway, the answer names the flag that would allow it, so the assistant can tell
you what to change. A method added to the daemon in a later version is offered
only with `--allow-all` until it has been sorted into one of these groups.
Editing, deleting or pinning a post in a channel or a status reaches every
follower or contact, so it counts as a change and needs `--allow-changes`.

A file is named by its full path, without `..` or `.` in it, and is judged
after its links are followed: a link inside the folder to a file outside it is
refused, and so is a link to a file that does not exist. The folder must exist
when the server starts.

Most assistants keep the command and its arguments in a JSON configuration
file. An entry that adds a folder for files looks like this:

```json
{
  "mcpServers": {
    "whatsapp": {
      "command": "/opt/whatsappgo/bin/whatsappmcp",
      "args": ["--profile", "default", "--files-dir", "/home/me/WhatsApp files"]
    }
  }
}
```

Add `"--allow-changes"` or `"--allow-account-tools"` to `args` to switch those
groups on, and restart the assistant so it starts the server again.

**It starts a daemon when it needs one.** Every call dials the profile's socket
first, so an account the desktop application is already running is reached
rather than duplicated - two daemons on one profile would fight over the same
files. If nothing answers, `whatsappd` is started headless for that profile
with `--exit-with-parent`, so it goes away when the assistant closes the
server. That makes the whole account usable with no desktop at all.

### Linking an account

A profile with no account linked to it answers `status_get` with
`logged_in: false`, and every other method fails. Linking is an opt-in option:
start `whatsappmcp` with `--allow-account-tools` for these tools to be offered,
and remove it again once the account is linked. Two tools beyond the daemon's
methods exist for this, because linking is the one exchange whose answer does
not arrive as a reply to a call:

| Tool | What it does |
| --- | --- |
| `pairing_qr` | Starts QR pairing and returns the current code twice over: as a PNG, and as text a terminal can draw. Scan it on the phone under WhatsApp, Linked devices, Link a device. |
| `pairing_phone` | Returns the eight-character code to type on the phone instead of scanning. |
| `pairing_wait` | Returns the next thing that happens: the phone accepted the code, the code expired and was replaced (with the new one), or pairing failed. |

A QR code expires in under a minute, so `pairing_qr` is normally followed by
`pairing_wait` until it answers `paired`. The pairing tools refuse an account
that is already linked; unlink it with `account_logout` first.

### ⚠️ WARNING: ONE ACCOUNT, ONE MACHINE

**Never run the same exported profile in two places. It will get your device
unlinked, and it can lose messages permanently.**

A WhatsApp linked device is not a login you can share. It is one cryptographic
identity holding one **message ratchet** - a key that steps forward with every
message and never steps back. Two copies of that identity, connected at the
same time, step the same ratchet independently and immediately disagree about
where it is. What follows:

- Messages arrive that one copy cannot decrypt, and they are **not
  recoverable** - the sender has moved on and will not re-encrypt them.
- WhatsApp sees two devices claiming one registration and unlinks it.
- In the worst case the account is flagged for abuse. A ban applies to the
  phone number, not to this software, and cannot be undone from here.

This is not a warning about inconvenience. Exporting a profile makes a second
copy of a credential, and a credential that exists twice is one you have to
actively stop from being used twice.

#### Use `deactivate` and let the software remember for you

`profile.export` takes `deactivate`. It writes the archive first, and only once
the archive exists does it retire this copy - so there is never a moment when
the account is neither exported nor usable. After that, **`whatsappd` refuses
to open this copy at all**:

```text
profile "israeli" was exported to another machine on 2026-09-17 05:41 and this
copy was retired. Running one account in two places gets the device unlinked.
If the move did not happen, delete retired.json from the profile directory to
use this copy again
```

The daemon serving that profile also shuts down shortly after answering, so the
retirement takes effect immediately rather than at the next start.

**Always pass `deactivate: true` when you are moving an account.** Leave it
false only for a copy you are not going to run anywhere - and remember that
such an archive is still a live credential sitting on disk.

```bash
# Moving the account. This is the safe form.
whatsappctl --profile israeli call profile.export \
  '{"path": "/tmp/israeli.wagprofile", "include_media": false, "deactivate": true}'
```

#### If you want both machines live, do not export

Export moves an account. It does not duplicate one, and no flag makes it
duplicate one safely. WhatsApp permits **four linked devices**, so the
supported way to have a second machine is to link it as its own device:

```bash
whatsappmcp --profile israeli-pi --allow-account-tools   # then call pairing_qr and scan it
```

The cost is history: WhatsApp sends a newly linked device only a recent window,
not the full archive. That is the trade. Two live copies of one device is not
an alternative to it - it is the failure this section exists to prevent.

#### If you exported without `deactivate`

Retire the source copy by hand before starting the account anywhere else:

```bash
printf '{"retired_at":0,"archive":"moved"}' \
  > ~/.local/share/whatsappgo/profiles/israeli/retired.json
chmod 600 ~/.local/share/whatsappgo/profiles/israeli/retired.json
```

Deleting that file is the undo, for the case where the move never happened and
this is once again the only copy.

### Moving an account to another machine

An account can be lifted off one machine and put down on another, keeping its
history and staying the same linked device. This is what makes an always-on
headless deployment possible: export where the account lives today, move one
file, import there, and serve it with `whatsappmcp`.

A profile is three SQLite databases - the device identity, the history, and the
attachments. Only the attachments are large, and only they can be fetched
again, so they are left out unless asked for. On a real account whose profile
is 3.6 GB the archive is **under 50 MB**, and holds every message.

```bash
# On the machine that has the account. The daemon can stay running: each
# database is snapshotted through VACUUM INTO, so nothing is half-copied.
whatsappctl --profile israeli call profile.export \
  '{"path": "/tmp/israeli.wagprofile", "include_media": false}'

# Move it, then on the receiving machine:
whatsappmcp --profile israeli --import /tmp/israeli.wagprofile
shred -u /tmp/israeli.wagprofile      # on both machines
```

`whatsappmcp` then serves that profile normally, starting its own headless
daemon. `--import` refuses a profile that already holds databases unless
`--force` is passed, and refuses outright while a daemon is serving that
profile - importing replaces files a running daemon has open.

Pass `"deactivate": true` on the export whenever you are moving the account -
see the warning above. It retires this copy once the archive exists, so the
account cannot be opened here again and nothing depends on you remembering.

> **The archive is a credential, not a backup.** It carries the linked-device
> keys: whoever holds the file can read and send as that account. Move it the
> way you would move a password, and delete it from both machines afterwards.

Attachments are not in a default archive, and the receiving machine downloads
new ones as they arrive. On a small disk, turn that off:

```bash
whatsappctl --profile israeli call preferences.set '{"name": "download_video", "value": false}'
whatsappctl --profile israeli call preferences.set '{"name": "download_image", "value": false}'
```

`download_audio`, `download_document` and `download_sticker` work the same way.
These are local choices about network use; they are not account settings and do
not follow the account anywhere.

#### As a systemd user service

The daemon needs no desktop, display, tray or session bus. It does need
`XDG_RUNTIME_DIR`, which a **user** unit is given and a system unit is not -
the socket's access control rests on that directory being private and per-user.
Do not pass `--exit-with-parent` here: it is for a daemon owned by the desktop
application, and under a service manager there is no such parent to watch.

```ini
[Unit]
Description=WhatsAppGo backend (israeli)

[Service]
ExecStart=%h/.local/bin/whatsappd --profile israeli --notifications=false
Restart=on-failure

[Install]
WantedBy=default.target
```

`loginctl enable-linger <user>` keeps it running when nobody is logged in.
With `--notifications=false` it posts no notifications of its own, but a
desktop window that attaches to it asks for them with `notifications.present`
and gets them for as long as it stays open.

## Socket protocol

Programs that cannot invoke a subprocess may connect directly to the same Unix
socket. Packets are UTF-8, newline-delimited JSON. Requests and responses use
protocol version 1; events can be interleaved at any time.

```json
{"version":1,"id":"bot-42","method":"message.send","params":{"chat_jid":"15551234567@s.whatsapp.net","text":"hello","reply_to":"","link_preview":{}}}
{"version":1,"id":"bot-42","result":{"id":"MESSAGE_ID","status":"sent"}}
{"version":1,"event":"message.upsert","data":{"id":"MESSAGE_ID","chat_jid":"15551234567@s.whatsapp.net"}}
```

Match responses by `id`; do not assume the next packet is the response. The
default profile socket is `$XDG_RUNTIME_DIR/whatsappgo/whatsappd.sock`. Named
profiles use `whatsappd-<profile>.sock` in the same directory.

## Security and deployment

The runtime directory is mode `0700` and the socket is mode `0600`, so only the
logged-in Unix user can control the account. The API intentionally has no TCP
listener, HTTP server, access token, or permissive network bind. Any program
running as that Unix user can nevertheless send messages or unlink the account;
run bots with the same care as the desktop application.

For automation on another machine, prefer SSH execution:

```bash
ssh desktop.example whatsappctl --profile work status
```

Do not expose or proxy the socket to a network. With Flatpak, invoke the bundled
client inside the sandbox:

```bash
flatpak run --command=whatsappctl org.whatsappgo.Desktop status
```

The desktop application must remain open (it may be hidden in the tray), because
it owns and supervises the backend. `whatsappctl` does not create a second daemon.
