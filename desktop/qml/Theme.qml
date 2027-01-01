pragma Singleton
import QtQuick

QtObject {
    property string preferredMode: "system"

    // The overlay itself may be visible while empty. Only a focused popup
    // should own Escape; passive tooltips must not block back navigation.
    function popupOwnsFocus(overlay, focusItem) {
        if (!overlay)
            return false
        for (let item = focusItem; item; item = item.parent) {
            if (item === overlay)
                return true
        }
        return false
    }

    // WhatsApp names the platform in its own empty state ("WhatsApp for
    // Windows"), so this application does the same rather than claiming Linux
    // everywhere.
    readonly property string platformName: {
        switch (Qt.platform.os) {
        case "windows": return qsTr("Windows")
        case "osx": return qsTr("Mac")
        default: return qsTr("Linux")
        }
    }

    readonly property string requestedMode: {
        const args = Qt.application.arguments
        for (let i = 0; i < args.length; ++i) {
            if (args[i] === "--theme" && i + 1 < args.length)
                return ["light", "dark", "system"].indexOf(args[i + 1]) >= 0 ? args[i + 1] : ""
            if (args[i].indexOf("--theme=") === 0) {
                const value = args[i].slice(8)
                return ["light", "dark", "system"].indexOf(value) >= 0 ? value : ""
            }
        }
        return ""
    }
    readonly property string mode: requestedMode || preferredMode
    readonly property bool dark: mode === "dark" || (mode === "system" && Application.styleHints.colorScheme === Qt.Dark)

    // WhatsApp's Android app is darker than Web in the dark theme, and its
    // green brighter; these are its values, measured off a phone. Not
    // read-only so a test can be a phone.
    property bool androidPalette: Qt.platform.os === "android"
    readonly property bool androidDark: dark && androidPalette

    readonly property color brand: "#25D366"
    // The light tokens follow the current WhatsApp Web surfaces rather than
    // the older blue-grey/teal palette. Dark mode retains the familiar
    // high-contrast linked-device palette until it is measured independently.
    readonly property color primary: dark ? "#21C063" : "#1DAA61"
    readonly property color primaryText: "#FFFFFF"
    readonly property color primaryContainer: androidDark ? "#005C4B" : dark ? "#103529" : "#D9FDD3"
    // QML reserves onXxx names for signal handlers.
    readonly property color primaryContainerText: dark ? "#E9EDEF" : "#0A0A0A"
    readonly property color navigation: androidDark ? "#0A1014" : dark ? "#1D1F1F" : "#F7F5F3"
    readonly property color navigationSelected: androidDark ? "#2A3942" : dark ? "#343636" : "#E4E2DF"
    readonly property color navigationHover: androidDark ? "#26343C" : dark ? "#2E2F2F" : "#ECEAE7"
    readonly property color navigationPressed: androidDark ? "#31414A" : dark ? "#343636" : "#DCDAD7"
    readonly property color surface: androidDark ? "#0A1014" : dark ? "#161717" : "#FFFFFF"
    readonly property color surfaceRaised: androidDark ? "#20272B" : dark ? "#1D1F1F" : "#FFFFFF"
    readonly property color surfaceMuted: androidDark ? "#2A3942" : dark ? "#2E2F2F" : "#F6F5F4"
    readonly property color chatBackground: androidDark ? "#0A1014" : dark ? "#161717" : "#F5F1EB"
    readonly property color emptyBackground: androidDark ? "#0A1014" : dark ? "#161717" : "#F7F5F3"
    // WhatsApp Web's start page, with no chat open and beside Settings.
    readonly property color startPane: androidDark ? "#0A1014" : dark ? "#1D1F1F" : "#F7F5F3"
    readonly property color startCard: androidDark ? "#111B21" : dark ? "#161717" : "#FFFFFF"
    readonly property color startAction: androidDark ? "#2A3942" : dark ? "#343636" : "#EFECEA"
    readonly property color composer: androidDark ? "#20272B" : dark ? "#242626" : "#FFFFFF"
    readonly property color input: androidDark ? "#2A3942" : dark ? "#2E2F2F" : "#FFFFFF"
    readonly property color text: androidDark ? "#E9EDEF" : dark ? "#FAFAFA" : "#0A0A0A"
    readonly property color textMuted: androidDark ? "#8D9599" : dark ? "#ABACAC" : "#54545A"
    // The small marks along a chat row - pinned, muted, and the rest. WhatsApp
    // Web draws these a shade lighter than its secondary text.
    readonly property color iconMuted: androidDark ? "#8696A0" : dark ? "#A5A5A5" : "#666666"
    // The date pill between one day of a conversation and the next. WhatsApp
    // Web floats it over the wallpaper: white in the light theme, and the same
    // panel colour it uses for received bubbles in the dark one.
    readonly property color daySeparator: androidDark ? "#12181C" : dark ? "#1D1F1F" : "#FFFFFF"
    // The encryption notice at the top of a chat, sampled off the app.
    readonly property color encryptionNotice: androidDark ? "#12181C" : androidLight ? "#FFF0D4" : daySeparator
    readonly property color encryptionNoticeText: androidDark ? "#FFD279" : androidLight ? "#5B6368" : dark ? "#A5A5A5" : textMuted
    readonly property color unreadSeparator: androidDark ? "#12181C" : dark ? "#1D1F1F" : "#FFFFFF"
    readonly property color unreadSeparatorText: androidDark ? "#F7F8FA" : text
    readonly property color unreadSeparatorBand: dark ? "#33202C33" : "#08000000"
    readonly property color border: androidDark ? "#2A3942" : dark ? "#343636" : "#DDDAD6"
    readonly property color icon: androidDark ? "#AEBAC1" : dark ? "#A5A5A5" : "#54545A"
    readonly property color avatar: dark ? "#374248" : "#E7E5E2"
    readonly property color avatarText: dark ? "#DDE5EA" : "#54545A"
    // WhatsApp Web's default-avatar colours (light theme), picked by the last
    // digit of a contact's address; see Avatar.qml and
    // docs/WHATSAPP_WEB_MEASUREMENTS.md. The dark set is not measured yet.
    readonly property var avatarPalette: ["#FFDAE7", "#CAECFA", "#FFF0D4", "#E8E0FF", "#CBF2EE",
                                          "#FEE2D8", "#D2E8FE", "#F4DED1", "#FBD8DC", "#D9FDD3"]
    readonly property var avatarPaletteText: ["#D42A66", "#027EB5", "#9D6C2C", "#5E47DE", "#028377",
                                              "#C4532D", "#0063CB", "#855538", "#B80531", "#1B8755"]
    readonly property color danger: dark ? "#F15C6D" : "#EA0038"
    readonly property color dangerText: "#FFFFFF"
    readonly property color attachmentDocument: dark ? "#A78BFA" : "#7F66FF"
    readonly property color documentPdf: "#D9003A"
    readonly property color attachmentMedia: dark ? "#60A5FA" : "#007BFC"
    readonly property color attachmentCamera: dark ? "#FB7185" : "#FF2E74"
    readonly property color attachmentAudio: dark ? "#FB923C" : "#FA6533"
    readonly property color attachmentContact: dark ? "#38BDF8" : "#009DE2"
    readonly property color attachmentPoll: dark ? "#FBBF24" : "#FFB938"
    readonly property color attachmentEvent: dark ? "#FB7185" : "#FF2E74"
    readonly property color attachmentSticker: dark ? "#34D399" : "#06CF9C"
    // Each writer's name in a group is in one of these, the same one every
    // time for the same person, so who said what can be followed at a glance.
    // The terminal client has the same list (senderColours) and picks the same
    // way. Every one reads at 4.5:1 or better on both bubbles.
    readonly property var senderColorsLight: ["#B5266B", "#0866B0", "#A84F00", "#6A3FB5", "#007457",
        "#B3261E", "#00718A", "#8A5A00", "#5B6B00", "#9C2FA8"]
    readonly property var senderColorsDark: ["#F07AB0", "#53A6F0", "#F0A04B", "#B49AF5", "#3DD6A3",
        "#F28B82", "#4DD0E1", "#E8C547", "#B5D33D", "#E18AEF"]
    // FNV-1a over the address, as Go's hash/fnv does over its bytes. Addresses
    // are ASCII, so its characters are its bytes.
    function senderColor(jid) {
        const text = String(jid || "")
        let hash = 0x811c9dc5
        for (let i = 0; i < text.length; ++i)
            hash = Math.imul(hash ^ text.charCodeAt(i), 0x01000193) >>> 0
        const colors = dark ? senderColorsDark : senderColorsLight
        return colors[hash % colors.length]
    }
    readonly property color incomingBubble: androidDark ? "#20272B" : dark ? "#242626" : "#FFFFFF"
    readonly property color outgoingBubble: dark ? "#144D37" : "#D9FDD3"
    readonly property color bubbleBorder: dark ? "#00000000" : "#14000000"
    readonly property color replyBackground: androidDark ? "#111B21" : dark ? "#1D1E1E" : "#F0EFED"
    // The quoted message inside a bubble. WhatsApp's Android app, dark, gives
    // each kind of bubble its own, measured off a phone; Web uses one.
    // Quotes in the light theme, measured off WhatsApp Web and WhatsApp's
    // Android app: "You" in Web's orange-red, the other person of a one-to-one
    // chat in Web's blue; the app's own dark green and indigo.
    readonly property bool androidLight: androidPalette && !dark
    readonly property color replyBackgroundIncoming: androidDark ? "#1D2429" : dark ? "#1D1E1E" : "#F6F5F4"
    readonly property color replyBackgroundOutgoing: androidDark ? "#134333" : androidLight ? "#D6F3CF" : dark ? "#103E2C" : replyBackground
    readonly property color replyTextIncoming: androidLight ? "#5B6368" : androidDark ? textMuted : dark ? "#A5A5A5" : "#626262"
    readonly property color replyTextOutgoing: androidDark ? "#A1B4AD" : androidLight ? "#4D5C56" : dark ? "#9FB2AB" : textMuted
    readonly property color replyOwnName: androidDark ? "#A6E5C0" : androidLight ? "#144634" : dark ? "#FC9775" : "#C4532D"
    readonly property color replyOwnBar: androidPalette ? primary : dark ? "#FC9775" : "#C4532D"
    // The other person quoted in a one-to-one chat: purple on Android, dark.
    readonly property color replyOtherName: androidDark ? "#DBD3FF" : androidLight ? "#28285A" : dark ? "#53BDEB" : "#027EB5"
    readonly property color replyOtherBar: androidDark ? "#A791FF" : androidLight ? "#5E47DE" : dark ? "#53BDEB" : "#027EB5"
    // WhatsApp Web's `--icon-ack`, measured from the live client. It carries the
    // same value in both themes, which is why this one is not a light/dark pair.
    readonly property color readReceipt: dark && !androidPalette ? "#53BDEB" : "#007BFC"
    // A bubble's time, "Edited" and unread ticks; Web's dark theme tints them
    // to the bubble.
    readonly property color bubbleTimeIncoming: dark && !androidPalette ? "#A7A8A8" : textMuted
    readonly property color bubbleTimeOutgoing: dark && !androidPalette ? "#A1B8AF" : textMuted
    // The handle on a voice note: green until the recording has been listened
    // to, then blue. Both are read off the web client rather than chosen - its
    // green is brighter than the interface green, and its blue is lighter than
    // the blue on a read message, which is a different fact about a different
    // thing.
    readonly property color voiceUnplayed: "#09D261"
    readonly property color voicePlayed: "#4FC3F7"
    // A link inside a bubble is drawn a shade deeper than the accent green so it
    // stays legible on the outgoing bubble's pale fill.
    readonly property color link: androidDark ? "#53BDEB" : dark ? "#21C063" : "#1B8755"
    // A phone draws what a message names the way WhatsApp's app does: a link
    // green and underlined, a number, an address or a date in the text's own
    // colour with a dotted line under it. A desktop keeps Web's links. Not
    // read-only so a test can be a phone.
    property bool touchLinks: Qt.platform.os === "android" || Qt.platform.os === "ios"
    readonly property color touchLink: dark ? "#21C063" : "#1B8755"
    // WhatsApp's app tints a selected message's whole row green.
    // The words a search matched in a message: green on the Web, bold in the
    // text's own colour in WhatsApp's Android app.
    readonly property color searchMatch: androidPalette ? text : primary
    // Starred search in the app's dark theme boxes the match instead: dark
    // letters on a light box, sampled off the phone.
    readonly property color searchMatchBox: "#F7F8FA"
    readonly property color searchMatchBoxText: "#0A1014"
    // A chat's own search marks every match in the bubbles, sampled off the
    // app: a light box in the dark theme, yellow in the light one.
    readonly property color bubbleSearchMark: dark ? "#EAEDEE" : "#FFFF00"
    readonly property color bubbleSearchMarkText: dark ? "#0A1014" : "#12181C"
    // The phone's chat search is one rounded bar on the header.
    // A poll in a sent bubble, sampled off the app: the muted line and empty
    // rings; the bars' track and the divider are the bubble a shade lighter
    // in the dark theme and darker in the light one, whichever bubble.
    readonly property color pollMutedOutgoing: androidDark ? "#A1B8AF" : androidLight ? "#4E5F57" : textMuted
    readonly property color pollTrack: dark ? "#1AFFFFFF" : "#17000000"
    // Full-screen pages in the app (Disappearing messages), sampled: the
    // rules between parts and an unchosen radio ring.
    readonly property color pageRule: androidDark ? "#23282C" : androidLight ? "#E7E8E8" : border
    readonly property color radioRing: androidDark ? "#3E474D" : androidLight ? "#8D9599" : textMuted
    readonly property color conversationSearchPill: androidDark ? "#12181C" : androidLight ? "#F7F5F3" : surfaceMuted
    readonly property color touchSelection: dark ? "#3321C063" : "#3325D366"
    // Chat-filter pills. The live client draws one hairline for every state and
    // marks the selected filter with the fill and a darker green label.
    readonly property color filterChipBorder: androidDark ? "#3B4A54" : dark ? "#2E2F2F" : "#33000000"
    readonly property color filterChipSelectedText: androidDark ? "#E9EDEF" : dark ? "#D9FDD3" : "#15603E"
    readonly property color selectedRow: androidDark ? "#2A3942" : dark ? "#2E2F2F" : "#F6F5F4"
    readonly property color hoverRow: androidDark ? "#26343C" : dark ? "#2E2F2F" : "#F7F5F3"
    readonly property color pressedRow: androidDark ? "#31414A" : dark ? "#343636" : "#EEECE9"
    readonly property color scrollbarHandle: dark ? "#667781" : "#8D8B88"
    readonly property color scrollbarHandleHover: dark ? "#AEBAC1" : "#666461"
    // WhatsApp Web keeps the light-theme doodles faint so the canvas reads as
    // an airy background rather than a second foreground texture.
    readonly property real patternOpacity: dark ? 0.10 : 0.12
    // Android bundles its own copy: the system emoji font there breaks line height.
    // Bundled on Android and Linux (fonts/README.md): Android's own emoji font
    // breaks line height, and a Linux machine may have none.
    readonly property string emojiFontFamily: Qt.platform.os === "android" || Qt.platform.os === "linux"
                                              ? "WhatsAppGo Emoji" : "Noto Color Emoji"
    // Android registers that font as Qt's emoji font, so plain text draws emoji
    // in colour there and, unlike rich text, can elide.
    readonly property bool plainTextEmoji: Qt.platform.os === "android"
    // Where this copy runs, for wording such as "stored on this computer".
    readonly property string thisDevice: Qt.platform.os === "android" || Qt.platform.os === "ios"
        ? qsTr("this phone") : qsTr("this computer")

    readonly property int radiusSmall: 6
    readonly property int radiusMedium: 10
    readonly property int radiusLarge: 8
    readonly property int spacingSmall: 4
    readonly property int spacing: 8
    readonly property int spacingLarge: 16

    // Qt spells a local file as file:///path: three slashes, forward slashes
    // throughout, and the leading slash kept in front of a Windows drive
    // letter. Concatenating "file://" with a path produced file://C:\Users\...
    // on Windows, where C reads as a host name, so every cached image, avatar
    // and video failed to open.
    function fileUrl(path) {
        const value = String(path || "")
        if (!value)
            return ""
        // Two characters at least, so a "C:" drive letter is not read as a
        // URL scheme.
        if (/^[a-z][a-z0-9+.-]+:/i.test(value))
            return value
        const slashed = value.replace(/\\/g, "/")
        return slashed.charAt(0) === "/" ? "file://" + slashed : "file:///" + slashed
    }

    // The inverse: a dropped or chosen file arrives as a URL and the daemon
    // wants a path.
    function localPath(url) {
        const value = String(url || "")
        if (value.indexOf("file://") !== 0)
            return decodeURIComponent(value)
        const path = decodeURIComponent(value.substring("file://".length))
        return /^\/[A-Za-z]:/.test(path) ? path.substring(1) : path
    }

    // A tooltip decides for itself whether its text is markup, so a name
    // someone gave themselves, such as "<img src=...>", would be drawn as
    // markup and could fetch a remote picture. A word joiner after each "<"
    // and "&" keeps any style from reading it as markup and shows nothing.
    function toolTipText(value) {
        return String(value || "").replace(/[<&]/g, character => character + "\u2060")
    }

    function escapeHtml(value) {
        return String(value || "")
            .replace(/&/g, "&amp;")
            .replace(/</g, "&lt;")
            .replace(/>/g, "&gt;")
            .replace(/\"/g, "&quot;")
            .replace(/'/g, "&#39;")
    }

    function emojiMarkup(safe) {
        const atom = "(?:[\\uD83C-\\uDBFF][\\uDC00-\\uDFFF]|[\\u2600-\\u27BF])(?:\\uFE0F|\\uFE0E)?(?:\\uD83C[\\uDFFB-\\uDFFF])?"
        const flags = "(?:\\uD83C[\\uDDE6-\\uDDFF]){2}"
        const cluster = new RegExp("(" + flags + "|" + atom + "(?:\\u200D" + atom + ")*)", "g")
        return safe.replace(cluster, "<span style=\"font-family:'" + emojiFontFamily + "'\">$1</span>")
    }

    function richTextSegment(value) {
        return emojiMarkup(escapeHtml(value)).replace(/\n/g, "<br>")
    }

    function emojiRichText(value) {
        return richTextSegment(value)
    }

    // A quoted message is an excerpt, not a copy. Someone answering a long list
    // should see enough of it to know what they replied to, and the reply
    // itself should stay the size of a reply.
    //
    // The cap is applied to the text before it becomes rich text, because Qt
    // honours neither maximumLineCount nor elide once textFormat is RichText.
    readonly property int quotedExcerptLines: 5
    readonly property int quotedExcerptCharacters: 320
    function quotedExcerpt(value) {
        return excerpt(value, quotedExcerptLines, quotedExcerptCharacters)
    }

    // A message long enough to fill the window is shown as an excerpt with a
    // way to open it, so one wall of text cannot push the conversation around
    // it off the screen. The reader asks for the rest; nothing is hidden from
    // them, and the same cap is used whichever way the text runs.
    readonly property int bodyExcerptLines: 12
    readonly property int bodyExcerptCharacters: 700
    function bodyExcerpt(value) {
        return excerpt(value, bodyExcerptLines, bodyExcerptCharacters)
    }

    // Returns value unchanged when it already fits, so a caller can tell that
    // it was shortened by comparing the two.
    function excerpt(value, maximumLines, maximumCharacters) {
        const source = String(value === undefined || value === null ? "" : value)
        const lines = source.split("\n")
        let kept = lines.slice(0, maximumLines).join("\n")
        let trimmed = lines.length > maximumLines
        if (kept.length > maximumCharacters) {
            kept = kept.slice(0, maximumCharacters)
            trimmed = true
        }
        // A cut that lands mid-word reads as a typo, so step back to the last
        // break when one is close enough to the end to be the same word.
        if (trimmed) {
            const lastBreak = Math.max(kept.lastIndexOf(" "), kept.lastIndexOf("\n"))
            if (lastBreak > kept.length - 16 && lastBreak > 0)
                kept = kept.slice(0, lastBreak)
            kept = kept.replace(/\s+$/, "") + "\u2026"
        }
        return kept
    }

    // linkColor and underlined let a surface that is not the chat background
    // ask for readable links: a status is drawn on solid teal, where the chat
    // link green is close to invisible.
    // The numbers, addresses and dates in text that is not a link: a list
    // of { start, end, kind, value }, in order, none overlapping. A sender
    // writes this text, so every pattern here is bounded or anchored to a
    // short token; none can backtrack across a long message.
    function detectedItems(text) {
        const found = []
        // An address is a whole token, so it is checked on tokens only.
        const tokens = /[^\s<>()"',;]+/g
        let match
        while ((match = tokens.exec(text)) !== null) {
            let token = match[0]
            if (token.length > 254 || token.indexOf("@") < 1)
                continue
            while (token.length > 0 && ".!?:".indexOf(token[token.length - 1]) >= 0)
                token = token.slice(0, -1)
            if (/^[A-Za-z0-9._%+\-]{1,64}@[A-Za-z0-9\-]{1,63}(?:\.[A-Za-z0-9\-]{1,63})*\.[A-Za-z]{2,24}$/.test(token))
                found.push({ start: match.index, end: match.index + token.length, kind: "email", value: token })
        }
        if (touchLinks) {
            const dates = /(^|[^\d])(\d{4}-\d{1,2}-\d{1,2}|\d{1,2}[\/.\-]\d{1,2}[\/.\-](?:\d{4}|\d{2}))(?![\d\/.\-]\d)/g
            while ((match = dates.exec(text)) !== null) {
                const start = match.index + match[1].length
                found.push({ start: start, end: start + match[2].length, kind: "date", value: match[2] })
            }
        }
        // A number: digits with spaces, dashes, dots or brackets, 7 to 15
        // digits in all, as WhatsApp Web links them.
        const phones = /(^|[^\w+@\/])(\+?\(?\d[\d \-().\u00a0]{5,20}\d)(?!\d)/g
        while ((match = phones.exec(text)) !== null) {
            const value = match[2]
            const digits = value.replace(/\D/g, "").length
            // An address like 192.168.1.1 is not a number to call.
            if (digits < 7 || digits > 15 || /^\d{1,3}(?:\.\d{1,3}){3}$/.test(value))
                continue
            const start = match.index + match[1].length
            found.push({ start: start, end: start + value.length, kind: "phone", value: value })
        }
        // Earliest first, then longest; a date beats a number on a tie.
        const rank = { email: 0, date: 1, phone: 2 }
        found.sort((a, b) => a.start - b.start || b.end - a.end || rank[a.kind] - rank[b.kind])
        const kept = []
        for (const item of found) {
            if (!kept.length || item.start >= kept[kept.length - 1].end)
                kept.push(item)
        }
        return kept
    }

    function detectedRichText(source, linkColor, underlined) {
        const items = detectedItems(source)
        if (!items.length)
            return richTextSegment(source)
        let rendered = ""
        let cursor = 0
        for (const item of items) {
            rendered += richTextSegment(source.slice(cursor, item.start))
            const href = item.kind === "email" ? "mailto:" + item.value
                : item.kind === "phone" ? "tel:" + item.value.replace(/[^\d+]/g, "")
                : "whatsappgo-date:"
            // On a phone in the text's colour, with the dotted line drawn
            // by the message; on a desktop a link like any other.
            const color = touchLinks && !linkColor ? text : (linkColor || link)
            const decoration = underlined ? "underline" : "none"
            rendered += "<a href=\"" + escapeHtml(href) + "\" style=\"color:" + color + ";text-decoration:"
                + decoration + "\">" + richTextSegment(item.value) + "</a>"
            cursor = item.end
        }
        return rendered + richTextSegment(source.slice(cursor))
    }

    function linkifiedLine(source, linkColor, underlined) {
        const urlPattern = /https?:\/\/[^\s<>\"']+/gi
        let rendered = ""
        let cursor = 0
        let match
        while ((match = urlPattern.exec(source)) !== null) {
            let url = match[0]
            let suffix = ""
            while (url.length > 0 && /[.,!?;:]/.test(url[url.length - 1])) {
                suffix = url[url.length - 1] + suffix
                url = url.slice(0, -1)
            }
            if (url.endsWith(")") && (url.match(/\)/g) || []).length > (url.match(/\(/g) || []).length) {
                suffix = ")" + suffix
                url = url.slice(0, -1)
            }
            rendered += detectedRichText(source.slice(cursor, match.index), linkColor, underlined)
            const color = linkColor || (touchLinks ? touchLink : link)
            const decoration = underlined || touchLinks ? "underline" : "none"
            rendered += "<a href=\"" + escapeHtml(url) + "\" style=\"color:" + color + ";text-decoration:" + decoration + "\">" + richTextSegment(url) + "</a>"
            rendered += detectedRichText(suffix, linkColor, underlined)
            cursor = match.index + match[0].length
        }
        return rendered + detectedRichText(source.slice(cursor), linkColor, underlined)
    }

    // WhatsApp's own formatting: *bold*, _italic_, ~strike~ and `code`. A
    // marker opens at the start or after a space or punctuation, before a
    // non-space, and closes after a non-space, before the end, a space or
    // punctuation, so a_b_c and 2*3*4 stay as written. The markers are not
    // shown. Each level is one pass, and a marker never nests in itself, so
    // a long hostile text stays linear.
    readonly property var formatTags: ({
        "*": ["<b>", "</b>"], "_": ["<i>", "</i>"], "~": ["<s>", "</s>"],
        "`": ["<code style=\"" + monoFamilies + inlineCodeStyle + "\">", "</code>"]
    })
    // WhatsApp Web draws `code` at about 85% of the 15 px body, and in the
    // light theme muted on a faint box (measured #566153 on #d6f3cf in a
    // sent bubble, #626262 on #f6f5f4 in a received one). Translucent colours
    // give both.
    // The phone keeps the app's box at the body's size.
    readonly property string inlineCodeStyle: androidPalette
        ? "background-color:" + (dark ? "#2a3237" : "#eceff1") + ";"
        // Web's dark: #1d1e1e with #a5a5a5 in a received bubble, #103e2c
        // with #9fb2ab in a sent one; black at 19% and white at 60% give both.
        : dark ? "background-color:#30000000;color:#99ffffff;font-size:13px;"
        : "background-color:#0a0b141a;color:#a60b141a;font-size:13px;"
    // A ``` block is monospace on the bubble itself, without the inline box.
    readonly property var blockTags: ["<code style=\"" + monoFamilies + "\">", "</code>"]
    // Qt's <code> asks only for Courier New and courier, which Android does
    // not have, so a phone drew code in a proportional font. Android's own
    // fixed-pitch families follow; "monospace" is fontconfig's alias.
    readonly property string monoFamilies: "font-family:'Courier New',courier,'Droid Sans Mono','Cutive Mono',monospace;"
    function formatBoundary(character) {
        return character === undefined || /[\s.,!?;:()\[\]{}"'“”‘’<>\-*_~`\/]/.test(character)
    }
    function formattedLine(source, linkColor, underlined, active) {
        const text = String(source || "")
        const nested = active || ""
        // A link is kept whole: no marker in it opens or closes.
        const inLink = new Uint8Array(text.length)
        if (/https?:\/\//i.test(text)) {
            const urlPattern = /https?:\/\/[^\s<>\"']+/gi
            let link
            while ((link = urlPattern.exec(text)) !== null)
                inLink.fill(1, link.index, link.index + link[0].length)
        }
        // Where each marker can close, in order; an opener takes the first
        // one past it.
        const closers = {}
        const next = {}
        for (const marker of ["*", "_", "~", "`"]) {
            closers[marker] = []
            next[marker] = 0
            if (nested.indexOf(marker) >= 0)
                continue
            for (let at = text.indexOf(marker, 1); at >= 0; at = text.indexOf(marker, at + 1)) {
                if (!inLink[at] && !/\s/.test(text[at - 1]) && text[at - 1] !== marker && formatBoundary(text[at + 1]))
                    closers[marker].push(at)
            }
        }
        let html = ""
        let plainFrom = 0
        let at = 0
        while (at < text.length) {
            const marker = text[at]
            const ends = closers[marker]
            if (ends && ends.length && !inLink[at] && formatBoundary(at > 0 ? text[at - 1] : undefined)
                    && at + 1 < text.length && !/\s/.test(text[at + 1]) && text[at + 1] !== marker) {
                while (next[marker] < ends.length && ends[next[marker]] <= at + 1)
                    ++next[marker]
                if (next[marker] < ends.length) {
                    const close = ends[next[marker]]
                    const inner = text.slice(at + 1, close)
                    html += linkifiedLine(text.slice(plainFrom, at), linkColor, underlined)
                        + formatTags[marker][0]
                        + (marker === "`" ? richTextSegment(inner)
                                          : formattedLine(inner, linkColor, underlined, nested + marker))
                        + formatTags[marker][1]
                    at = close + 1
                    plainFrom = at
                    continue
                }
            }
            ++at
        }
        return html + linkifiedLine(text.slice(plainFrom), linkColor, underlined)
    }

    // afterBlock and beforeBlock: the text runs on from or into a ``` block
    // or a mention, so its first line does not start a line: an empty one is
    // the block's own line break, and "- " there is no list.
    function formattedLines(source, linkColor, underlined, afterBlock, beforeBlock) {
        const lines = String(source || "").split("\n")
        const rendered = []
        for (let i = 0; i < lines.length; ++i) {
            if (lines[i] === "" && ((afterBlock && i === 0) || (beforeBlock && i === lines.length - 1))) {
                rendered.push("")
                continue
            }
            const continues = afterBlock && i === 0
            const quoted = !continues && (lines[i].startsWith("▎") || /^\s*>\s?/.test(lines[i]))
            // "* item" and "- item" are a bulleted list.
            const bulleted = !continues && !quoted && /^\s*[-*•]\s+\S/.test(lines[i])
            if (!quoted) {
                rendered.push(bulleted
                    ? "•&nbsp;" + formattedLine(lines[i].replace(/^\s*[-*•]\s+/, ""), linkColor, underlined)
                    : formattedLine(lines[i], linkColor, underlined) || "&nbsp;")
                continue
            }
            const content = lines[i].startsWith("▎")
                ? lines[i].slice(1).replace(/^\s/, "")
                : lines[i].replace(/^\s*>\s?/, "")
            rendered.push("<span style=\"color:" + primary + "\">▎</span>&nbsp;"
                + (formattedLine(content, linkColor, underlined) || "&nbsp;"))
        }
        return rendered.join("<br>")
    }

    // shortcut: formatting is read within each part between mentions, so a
    // marker pair around a mention stays as written; join the parts first if
    // that is ever reported.
    // continued: the text follows a mention on the same line.
    function messageRichText(value, linkColor, underlined, continued) {
        // ```A block``` is monospace and kept as written, across lines.
        const parts = String(value || "").split("```")
        // An odd number of fences leaves the last one as written.
        if (parts.length % 2 === 0) {
            const last = parts.pop()
            parts[parts.length - 1] += "```" + last
        }
        let html = ""
        for (let i = 0; i < parts.length; ++i) {
            if (i % 2 === 1) {
                html += parts[i].trim().length > 0
                    ? blockTags[0] + richTextSegment(parts[i].replace(/^\n/, "").replace(/\n$/, "")) + blockTags[1]
                    : richTextSegment("```" + parts[i] + "```")
            } else if (parts.length === 1 || parts[i] !== "") {
                html += formattedLines(parts[i], linkColor, underlined, i > 0 || Boolean(continued), i < parts.length - 1)
            }
        }
        return html
    }
    // Work on plain-text spans, never replace inside HTML or a link's href.
    function mentionParts(value, mentions) {
        const text = String(value || "")
        const names = {}
        for (const member of (mentions || [])) {
            if (/^[0-9]+@(s\.whatsapp\.net|lid)$/.test(member.jid || "") && member.name)
                names["@" + member.jid.split("@")[0]] = member
        }
        const pattern = /@[0-9]+/g
        // QML's JS engine does not support Unicode property escapes. A
        // conservative separator set handles Hebrew/Arabic names as well.
        const boundary = /[\s()[\]{},.!?;:'"“”‘’<>*~`+\-]/
        const result = []
        let cursor = 0, match
        while ((match = pattern.exec(text)) !== null) {
            const start = match.index, end = start + match[0].length
            if (!names[match[0]] || (start > 0 && !boundary.test(text[start - 1]))
                    || (end < text.length && !boundary.test(text[end])))
                continue
            // A numeric @ segment inside a URL is not a display-name slot.
            const prefix = text.slice(0, start).split(/\s/).pop()
            if (/https?:\/\//i.test(prefix))
                continue
            if (start > cursor) result.push({ text: text.slice(cursor, start), mention: false })
            const member = names[match[0]]
            result.push({ text: "@" + member.name, mention: true, jid: member.jid, name: member.name })
            cursor = end
        }
        if (cursor < text.length) result.push({ text: text.slice(cursor), mention: false })
        return result
    }

    function mentionDisplayText(value, mentions) {
        return mentionParts(value, mentions).map(part => part.text).join("")
    }

    // Text that is only a number: digits with spaces, +, -, dots or brackets.
    // A text field takes the keyboard's direction for text without letters,
    // and with a Hebrew keyboard "+57 300 1234567" read "1234567 300 57+".
    function numberOnly(value) {
        const text = String(value || "")
        // Two linear checks and a cap: a sender controls a message's text,
        // and one pattern with a digit between two runs backtracks on it.
        return text.length <= 40 && /\d/.test(text) && !/[^\s\d+\-().\u00a0]/.test(text)
    }

    function mentionRichText(value, mentions, focusedMention) {
        let index = 0
        return mentionParts(value, mentions).map((part, at) => {
            if (!part.mention) return messageRichText(part.text, undefined, undefined, at > 0)
            const decoration = index++ === focusedMention ? "underline" : "none"
            return "<a href=\"whatsappgo-mention:" + part.jid + "\" style=\"color:" + primary
                + ";font-weight:600;text-decoration:" + decoration + "\">" + richTextSegment(part.text) + "</a>"
        }).join("")
    }

    function emojiClusterPattern() {
        const atom = "(?:[\\uD83C-\\uDBFF][\\uDC00-\\uDFFF]|[\\u2600-\\u27BF])(?:\\uFE0F|\\uFE0E)?(?:\\uD83C[\\uDFFB-\\uDFFF])?"
        const flags = "(?:\\uD83C[\\uDDE6-\\uDDFF]){2}"
        return new RegExp("(" + flags + "|" + atom + "(?:\\u200D" + atom + ")*)", "g")
    }

    function isEmojiOnly(value) {
        const compact = String(value || "").replace(/\s/g, "")
        if (!compact)
            return false
        return compact.replace(emojiClusterPattern(), "").length === 0
    }

    // How many emoji the message is, counting a flag or a joined sequence such
    // as a family as the single character a reader sees.
    function emojiCount(value) {
        const compact = String(value || "").replace(/\s/g, "")
        if (!compact)
            return 0
        const matches = compact.match(emojiClusterPattern())
        return matches ? matches.length : 0
    }
}
