pragma Singleton
import QtQuick

// WhatsApp Web tints the matched run inside a search result rather than
// leaving the reader to find it. Styled text is the only way to colour part of
// a label, so the surrounding text has to be escaped before the tags go in.
QtObject {
    function escapeHtml(text) {
        return String(text === undefined || text === null ? "" : text)
            .replace(/&/g, "&amp;")
            .replace(/</g, "&lt;")
            .replace(/>/g, "&gt;")
    }

    // Embedded newlines survive elide and maximumLineCount in rich text, so a
    // two-line body would push the row past its height; they collapse here.
    function oneLine(text) {
        return String(text === undefined || text === null ? "" : text).replace(/\s+/g, " ").trim()
    }

    // Matching is case-insensitive on a lowercased copy, and the slices come
    // from the original so the result keeps the sender's own capitalisation.
    function around(text, query, open, close) {
        const source = oneLine(text)
        const needle = oneLine(query)
        if (needle.length === 0)
            return escapeHtml(source)
        const haystack = source.toLowerCase()
        let at = haystack.indexOf(needle.toLowerCase())
        let end = at + needle.length
        if (at < 0) {
            const run = digitRun(source, needle)
            at = run[0]
            end = run[1]
        }
        if (at < 0)
            return escapeHtml(source)
        return escapeHtml(source.slice(0, at))
            + open + escapeHtml(source.slice(at, end)) + close
            + escapeHtml(source.slice(end))
    }

    // A number typed without its spaces still matches a title written
    // "+57 300 1234567": digits are compared alone, and the run spans the
    // separators between them. Returns [start, end), or [-1, -1].
    function digitRun(source, needle) {
        if (!/^[+\d\s().-]+$/.test(needle))
            return [-1, -1]
        // Two digits are too few to tell a number from "1.2" in a sentence.
        const wanted = needle.replace(/\D/g, "")
        if (wanted.length < 3)
            return [-1, -1]
        const positions = []
        let digits = ""
        for (let i = 0; i < source.length; ++i) {
            if (source[i] >= "0" && source[i] <= "9") {
                positions.push(i)
                digits += source[i]
            }
        }
        for (let found = digits.indexOf(wanted); found >= 0; found = digits.indexOf(wanted, found + 1)) {
            const start = positions[found]
            const end = positions[found + wanted.length - 1] + 1
            // Only a number's own separators may sit between the digits.
            if (/^[\d\s().+-]+$/.test(source.slice(start, end)))
                return [start, end]
        }
        return [-1, -1]
    }

    function markup(text, query, color) {
        return around(text, query, "<font color=\"" + color + "\"><b>", "</b></font>")
    }

    // The matched run on a box of its own, as WhatsApp's app draws it in
    // Starred. Styled text has no background, so this is for Text.RichText.
    function boxMarkup(text, query, background, color) {
        return around(text, query, "<span style=\"background-color:" + background + ";color:" + color + "\">", "</span>")
    }
}
