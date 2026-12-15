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

## Known issues

- Nothing yet.
