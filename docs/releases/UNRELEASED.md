# Unreleased changes

These changes are committed after the `v0.1.25` tag and are not in any
published artifact. Build from source containing them and restart that build to
use them; a rebuild does not replace an already running process.

## Fixed

- Nothing yet.

## Changed

- The terminal client (`--tui`) has a new look: navy panels with a mint green
  in a dark terminal, and the same in light colours in a light one. The list
  has a search box that finds conversations as you type (`/`, `esc` empties
  it) and All, Unread and Groups tabs (`1` to `3`, or a click). Conversations
  and the account have square initials, the account sits at the foot of the
  list, and the open conversation's head says who is in a group or when the
  other person was last on WhatsApp ("Online" while they are). Bubbles have a
  bar down their outer side, quoted messages and reactions sit inside them,
  and the message box is a framed row with `[+]`, an emoji button and Send.
  The keys at the foot are coloured and spread across the bar. The list says
  when in short ("Wed", "9 Nov"), a read message shows blue ticks instead of
  the word "read" (the Linux console and a terminal without colours still
  say it), a bubble's reactions stand a row below its words with room
  between them ("👍 2  🙌"), and a name with no letters ("!!!?") shows its
  first character in its square. The bubble the keys are on has a
  "↩ Reply" tag at its top right that starts a reply when clicked (as `r`
  does), and the reply row above the message box names the writer in green
  beside what they said, with an `×` that drops the reply and keeps what was
  typed (`esc` does the same; a dropped change still clears the box).
- In a group, each writer's name above their messages has its own colour, as
  in WhatsApp, in the desktop app and the terminal client. The colour comes
  from the writer's address, so a person keeps the same colour in every group
  and on every computer, and both clients pick the same one. Each colour is
  readable on the light and dark themes.

## Known issues

- Nothing yet.
