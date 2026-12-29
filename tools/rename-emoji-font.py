#!/usr/bin/env python3
"""Rename Noto Color Emoji so the Android app can bundle it beside the system's.

GrapheneOS ships its "Noto Color Emoji" as an sbix font with strikes up to 164
ppem, and Qt 6.9 lays a line holding one of its glyphs out at 308 px for a
16 px font. Every chat row with an emoji in its name or preview spilled out of
its 72 px and was covered by the next one. The upstream CBDT build lays out at
the height of the text around it, but under the same family name Qt cannot be
told to prefer it over the system's, so the copy the app bundles is renamed.

Only the name table changes; the glyphs and metrics are upstream's. The OFL
permits the modification, and Noto reserves no font name.

Usage: rename-emoji-font.py <NotoColorEmoji.ttf> <output.ttf>
Requires fonttools (pip install fonttools).
"""

import sys

from fontTools.ttLib import TTFont

FAMILY = "WhatsAppGo Emoji"
NAMES = {
    1: FAMILY,  # family
    4: FAMILY,  # full name
    6: "WhatsAppGoEmoji",  # PostScript name
    16: FAMILY,  # typographic family
    17: "Regular",  # typographic subfamily
}


def main() -> int:
    if len(sys.argv) != 3:
        print(__doc__, file=sys.stderr)
        return 2
    font = TTFont(sys.argv[1])
    if "CBDT" not in font:
        print("expected the CBDT build of Noto Color Emoji", file=sys.stderr)
        return 1
    for record in font["name"].names:
        if record.nameID in NAMES:
            record.string = NAMES[record.nameID]
    font.save(sys.argv[2])
    return 0


if __name__ == "__main__":
    sys.exit(main())
