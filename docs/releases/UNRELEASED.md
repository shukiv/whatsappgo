# Unreleased changes

These changes are committed after the `v0.1.21` tag and are not in any
published artifact. Build from source containing them and restart that build to
use them; a rebuild does not replace an already running process.

## Fixed

- `--tui` works without the window. Before, the terminal client only connected
  to the background service the window starts, so with no window running it
  stopped at once with `connect to …/whatsappd.sock: no such file or
  directory` (GitHub issue #34). It now starts the service itself when none
  is running and stops it again when it quits, so it also works over ssh and
  on a machine with no desktop. If the window is running, the terminal client
  shares its service, as before. This removes the known issue
  `whatsappgo-q20`.

## Changed

- The terminal client can link a phone. A profile with no phone linked opens
  on a linking screen that shows the QR code to scan under **Linked devices >
  Link a device**. The code is drawn dark on light whatever the terminal's
  colours, and needs a terminal of about 70 columns by 43 rows; a smaller one
  says how big it has to be. `p` asks for the phone number and shows the code
  to type on the phone under **Link with phone number instead**, which fits
  any terminal. `c` brings the QR code back, with new codes once the old
  ones have expired.
- You can post in a channel you own or administer (GitHub issue #34). Such a
  channel now opens with the message box, and what is written there is posted
  to its followers. Posts are text only for now: the box has no attachment,
  scheduling or voice note buttons in a channel. Channels you only follow stay
  read-only, as before. The background service checks with WhatsApp that this
  account runs the channel before posting, and has a new method for it,
  `channel.post`; `channels.list` now says which channels those are, in
  `role`. A `whatsappd` installed separately, such as the one the MCP server
  runs, has to be updated for this.

## Known issues

- A channel's name, description and picture cannot be changed from
  WhatsAppGo. The WhatsApp library it is built on has no way to do that yet
  (`whatsappgo-b85`).
