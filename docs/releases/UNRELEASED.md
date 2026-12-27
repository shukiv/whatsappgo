# Unreleased changes

These changes are committed after the `v0.1.28` tag and are not in any
published artifact. Build from source containing them and restart that build to
use them; a rebuild does not replace an already running process.

## Fixed

- Nothing yet.

## Changed

- Message info for a message you sent to a group lists the members one by
  one, as the phone does: **Read by** and **Delivered to**, plus **Played by**
  for a voice note or video, each with the member's name, picture and time,
  and how many members are still to come; that count opens into who they
  are. The list updates while it is open.
  The local API answers the same question with `message.receipts`.

## Known issues

- Who read a group message is kept from this version on. A message sent
  earlier shows only when it was first delivered and first read, until a
  member's phone reports on it again; from then on it lists only the members
  heard from since, and counts the others as still to come.
- The member-by-member list has not yet been checked against a live group.
  A member whose receipt arrives under an address the group's member list
  does not know is shown as "WhatsApp member" and may be counted twice.
