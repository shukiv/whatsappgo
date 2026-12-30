# WhatsApp Web measurements (2026-12-29)

Measured on the live, authenticated WhatsApp Web with Playwright, read only,
at a 1007 × 686 viewport with device pixel ratio 1.25, in CSS pixels, the same
way as [the PWA gap audit](WHATSAPP_WEB_PWA_GAP_AUDIT.md). The browser locale
was Spanish; English names are WhatsApp's own. Web changes often: keep the
relationships, then the numbers.

Colours are light theme unless stated. Text colour #0a0a0a; secondary text
rgba(0,0,0,0.60); divider 1 px rgba(0,0,0,0.10).

## Menus (panel and rows)

- Panel: background #ffffff, radius 16, padding 4, shadow rgba(10,10,10,0.1)
  0 12px 16px -4px. A menu taller than the window scrolls with a thin scrollbar.
- Row: height 36, radius 12. Icon 18 × 18, 11 px in, vertically centred. Label
  at x+40, Roboto 14 px weight 400, #0a0a0a; icons are #0a0a0a too. Hover
  rgba(194,189,184,0.10).
- Submenu: an 18 × 18 right arrow about 11 px from the row's right edge.
- Divider: 1 px rgba(0,0,0,0.10), margin 4 px 8 px (8 in from each side).

### Chat ⋮ menu (one-to-one chat)

The panel is 238.7 wide, right edge 16 px from the window's, just under the
header. Order (Web icon names):

1. Add to contacts (person-add), only for a contact the phone has not saved,
   then a divider
2. Contact info (info)
3. Search (search)
4. Select messages (check-box)
5. Mute notifications ▸ (notifications-off)
6. Disappearing messages (disappearing-messages)
7. Chat theme (palette)
8. Add to Favorites (favorite)
9. Add to list ▸ (switch-account)
10. Export chat (download)
11. Close chat (cancel)
12. divider; Send call link (link); New group call (person-add)
13. divider; Report (thumb-down); Block (block); Clear chat
    (do-not-disturb-on); Delete chat (delete)

None of the last four is red in this menu.

### Attach menu

Opens above the composer, its left edge 56.7 px left of the paperclip. Sized
to its longest label, so nothing is cut short (153.8 wide in Spanish). No
dividers. Icon colours, in order: Document #7f66ff, Photos and videos #007bfc,
Camera #ff2e74, Audio #fa6533, Contact #009de2, Poll #ffb938, Event #ff2e74,
New sticker #06cf9c.

## Composer (empty, one-to-one chat)

- Footer 64 high, transparent: the wallpaper shows around the pill.
- Pill: inset 12 left, right and bottom; 52 high; #ffffff; radius 26; padding
  5; shadow rgba(0,0,0,0.12) 0 1px 6px 0; no border and no divider above it.
- Inside, left to right: attach (40 × 40 round, 24 px icon), emoji / GIF /
  sticker (40 × 40, directly after it), the text field 6 px after that
  (15 px weight 400, line height 22.05, placeholder "Type a message" in
  rgba(0,0,0,0.60)), and the voice-message button (40 × 40) at the end, which
  becomes Send once there is text. Nothing else: no send-mode chip.
  WhatsAppGo keeps its Enter / Ctrl+Enter keycaps there all the same: they
  were asked for, and Web has no Ctrl+Enter mode to show.

## Default avatar (no photo)

From Web's bundle (module useWAWebDefaultProfileColors):

- The colour index is the last digit of the user part of the contact's LID:
  the chat's LID, or a phone-number user's LID, else the address itself. A last
  character that is not a digit gives 0. A contact that is not active, and a
  broadcast list, are grey.
- Palette, index: background / letter and icon:
  0 #FFDAE7 / #D42A66, 1 #CAECFA / #027EB5, 2 #FFF0D4 / #9D6C2C,
  3 #E8E0FF / #5E47DE, 4 #CBF2EE / #028377, 5 #FEE2D8 / #C4532D,
  6 #D2E8FE / #0063CB, 7 #F4DED1 / #855538, 8 #FBD8DC / #B80531,
  9 #D9FDD3 / #1B8755. The dark theme has its own set (not extracted).
- Status-ring accent by index: #FF72A1 #53BDEB #FFD279 #A791FF #42C7B8
  #FC9775 #53A6FD #DBA685 #FB5061 #25D366.
- The letter is the first letter of the display name, 20 px weight 545 on a
  48 px avatar; with no name, a filled person icon in the letter colour. New
  chat's contact rows always show the person icon, never a letter.

## Times in the chat list

Web follows the browser locale. Spanish (Colombia): today "22:27", "7:04" (24
hours, no leading zero on the hour), "Ayer" (yesterday), a weekday name within
the last week, then d/M/yyyy with no leading zeros ("9/12/2026"). In English
these are the locale's forms ("Yesterday", the weekday, M/d/yyyy, 12-hour
"7:04 PM").

## Contact info (one-to-one chat)

At this width the panel replaces the conversation (540 wide); it is not a
third column.

- Header 64: close (24) at the left, title "Contact info" 16 px, edit (24) at
  the right.
- One white scrolling column. Sections are separated by a 21 px band holding a
  1 px divider, 20 px in from each side.
- Hero (323): photo 120 centred; name 24 px; the @username under it, 16 px
  secondary, the only place the username appears; three round buttons 60 × 48,
  gap 16, background rgba(194,189,184,0.15), 24 px icons, labels under them
  12 px: Call, Video, Search.
- Phone number: label 14 px weight 600 secondary, value 16 px.
- About: label 14 px weight 600 secondary, text 16 px, emoji as 20 px images.
- Media, links and docs: 24 px secondary icon, title 16 px, count and chevron
  at the right, then three thumbnails about 115 wide; one not yet downloaded
  shows a 50 px round rgba(11,20,26,0.35) button with a white download icon.
- Rows 58 to 62 high, 24 px secondary icon at x+38, text 16 px at x+84,
  subtitle 14 px secondary: Starred messages; Mute notifications with a toggle
  (40 × 24, radius 16; off: #f7f5f3 with a 2 px #959393 border and a 12 px
  #959393 knob); Disappearing messages (Off); Limited chat (Off); Chat theme;
  Encryption with two lines.
- Then Add to Favorites, Add to list, Export chat.
- Then, in red #b80531 (text and icon), unlike the ⋮ menu: Clear chat, Block
  <name>, Report <name>, Delete chat.

## New chat

Replaces the chat list (402 wide).

- Header 64: back, title "New chat" 16 px, dial pad (24) at the right, which
  opens a phone-number entry.
- Search focused on open (2 px green border), placeholder "Search name, number
  or username".
- Action rows 64 high: a 49 px green circle with a white 29 px icon, text
  16 px at x+87: New group, New contact, New community.
- Self row: a default avatar with the person icon in this account's palette
  colour; title "<own number> (You)"; subtitle "Message yourself".
- Then every contact A to Z under section letters (14 px secondary, about 30 px
  above and below). Rows: 49 px avatar (photo, or the default avatar with the
  person icon), name 16 px, About as the subtitle. Row pitch 72.

## Channels

- Header "Channels" 22 px, a create-or-find button (add-circle) at the right,
  then the search pill.
- A followed channel's row has the chat-row geometry: the channel's photo
  (48), the name 16 px, the time at the right (12 px; weight 600 and #1daa61
  when unread), the latest post as the second line (14 px secondary,
  truncated; not the description), and a green unread badge under the time.
- Then "Find channels to follow" (14 px weight 600 secondary) with suggestion
  rows (49 px photo, name with a verified tick #0085f4, follower count, a
  "Follow" pill 14 px weight 600 #15603e), and the links "Discover more" and
  "Create channel" (14 px weight 600 #1b8755).
