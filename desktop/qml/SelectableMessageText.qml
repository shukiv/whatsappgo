import QtQuick
import org.whatsappgo

Item {
    id: root

    property string plainText: ""
    property var mentions: []
    property bool mentionNavigationEnabled: true
    signal mentionActivated(string jid, string name)
    // A tap on a phone number asks for its actions; see DetectedItemSheet.
    signal detectedItemRequested(string kind, string value, string href)
    readonly property var navigableMentions: mentionNavigationEnabled
        ? Theme.mentionParts(plainText, mentions).filter(part => part.mention) : []
    property int focusedMentionIndex: 0
    readonly property string displayText: Theme.mentionDisplayText(plainText, mentions)
    property real maximumWidth: 420
    // Room before the text, for an icon the message puts there.
    property real leadingInset: 0
    property color color: Theme.text
    property font font: Qt.font({ pixelSize: 14 })
    // What the chat's search bar holds; every match in the text is marked.
    property string searchQuery: ""
    readonly property alias selectedText: editor.selectedText
    // A message that fits on one line can carry its timestamp beside it.
    //
    // This is decided from the text itself, never from the width the item was
    // given: the width depends on this answer, so reading the editor's line
    // count here would make the two chase each other.
    readonly property bool wrapped: displayText.indexOf("\n") >= 0
        || Math.ceil(naturalMeasure.implicitWidth) + leadingInset + 2 > maximumWidth

    implicitWidth: Math.min(maximumWidth, Math.max(24, Math.ceil(naturalMeasure.implicitWidth) + leadingInset + 2))
    implicitHeight: Math.ceil(editor.contentHeight)
    activeFocusOnTab: navigableMentions.length > 0
    Accessible.role: navigableMentions.length ? Accessible.Link : Accessible.StaticText
    Accessible.name: activeFocus && navigableMentions[focusedMentionIndex]
        ? qsTr("Open chat with %1").arg(navigableMentions[focusedMentionIndex].name) : displayText
    Accessible.description: navigableMentions.length
        ? qsTr("Press Tab or Shift+Tab to move between tagged names, and Enter to open a chat.") : ""
    Accessible.onPressAction: activateFocusedMention()
    onActiveFocusChanged: {
        focusedMentionIndex = 0
        if (activeFocus) editor.deselect()
    }
    Keys.onPressed: event => {
        if (!activeFocus || !navigableMentions.length) return
        if (event.key === Qt.Key_Return || event.key === Qt.Key_Enter) {
            event.accepted = true
            activateFocusedMention()
        } else if (event.key === Qt.Key_Tab || event.key === Qt.Key_Backtab) {
            const backwards = event.key === Qt.Key_Backtab || (event.modifiers & Qt.ShiftModifier)
            const next = focusedMentionIndex + (backwards ? -1 : 1)
            if (next >= 0 && next < navigableMentions.length) {
                focusedMentionIndex = next
                event.accepted = true
            }
            // Let normal focus traversal leave the message at either end.
        }
    }

    Rectangle {
        anchors.fill: parent
        anchors.margins: -2
        visible: root.activeFocus && root.navigableMentions.length > 0
        color: "transparent"
        border.color: Theme.primary
        radius: 3
    }

    function activateFocusedMention() {
        const member = navigableMentions[focusedMentionIndex]
        if (member) mentionActivated(member.jid, member.name)
    }

    function copy() {
        editor.copy()
    }

    function activateLink(link) {
        const value = String(link)
        if (value.startsWith("whatsappgo-mention:")) {
            // Only a rendered mention can navigate. Never send an internal
            // identifier to the browser or treat arbitrary message text as one.
            const jid = value.slice("whatsappgo-mention:".length)
            const member = Theme.mentionParts(plainText, mentions).find(part => part.mention && part.jid === jid)
            if (mentionNavigationEnabled && member)
                mentionActivated(member.jid, member.name)
            return
        }
        if (/^https?:\/\//i.test(value) || value.startsWith("mailto:"))
            backend.openExternally(value)
        else if (value.startsWith("tel:"))
            detectedItemRequested("phone", anchorText(value), value)
        // A date is only underlined, as in WhatsApp's app.
    }

    // The words a link is drawn as, for a sheet's title.
    function anchorText(href) {
        const ranges = backend.anchorRanges(editor, [href])
        for (const range of ranges) {
            if (range.href === href)
                return editor.getText(range.start, range.end)
        }
        return href.replace(/^(tel|mailto):/, "")
    }

    // The link, number or address at a point of this item, as
    // { kind, value, href }, or null. A date is { kind: "date" }.
    function detectedAt(x, y) {
        const href = String(editor.linkAt(x, y) || "")
        if (!href)
            return null
        const kind = /^https?:/i.test(href) ? "link" : href.startsWith("tel:") ? "phone"
            : href.startsWith("mailto:") ? "email" : href.startsWith("whatsappgo-date:") ? "date" : ""
        if (!kind)
            return null
        return { kind: kind, value: kind === "link" ? href : anchorText(href), href: href }
    }

    // The dotted lines under numbers, addresses and dates on a phone, one
    // per line of text they cover: { x, y, width }.
    property var dottedRuns: []
    function updateDottedRuns() {
        if (!Theme.touchLinks) {
            dottedRuns = []
            return
        }
        const runs = []
        const ranges = backend.anchorRanges(editor, ["tel:", "mailto:", "whatsappgo-date:"])
        for (const range of ranges) {
            let run = null
            for (let i = range.start; i < range.end; ++i) {
                const here = editor.positionToRectangle(i)
                const next = editor.positionToRectangle(i + 1)
                if (Math.abs(next.y - here.y) >= 1)
                    continue
                const left = Math.min(here.x, next.x)
                const right = Math.max(here.x, next.x)
                if (run && Math.abs(run.top - here.y) < 1) {
                    run.left = Math.min(run.left, left)
                    run.right = Math.max(run.right, right)
                } else {
                    if (run)
                        runs.push(run)
                    run = { top: here.y, bottom: here.y + here.height, left: left, right: right }
                }
            }
            if (run)
                runs.push(run)
        }
        dottedRuns = runs.map(run => ({ x: run.left, y: run.bottom - 2, width: run.right - run.left }))
    }
    onWidthChanged: Qt.callLater(updateDottedRuns)
    Component.onCompleted: Qt.callLater(updateDottedRuns)
    Connections {
        target: Theme
        function onTouchLinksChanged() { Qt.callLater(root.updateDottedRuns) }
    }

    TextEdit {
        id: editor
        objectName: "messageBody"
        property string activeLink: ""
        anchors.fill: parent
        leftPadding: root.leadingInset
        // A message that is only a number reads left to right whatever the
        // keyboard's direction; see Theme.numberOnly. The block's own
        // direction puts no invisible marks into a copy.
        text: (Theme.numberOnly(root.plainText) ? "<div dir=\"ltr\">" : "")
            + Theme.mentionRichText(root.plainText, root.mentions, root.activeFocus ? root.focusedMentionIndex : -1)
            + (Theme.numberOnly(root.plainText) ? "</div>" : "")
        textFormat: TextEdit.RichText
        readOnly: true
        // A phone selects no text in a bubble, as in WhatsApp's app: a hold
        // anywhere on the message opens its menu, which has Copy. Android's
        // own selection took the hold for one word, with its handles drawn
        // elsewhere on the screen.
        selectByMouse: !Theme.touchLinks
        // Nor does a press give it the focus: a message text holding the
        // focus swallowed Back, so ending a selection took a second press.
        activeFocusOnPress: !Theme.touchLinks
        // Keeping a selection alive after the editor loses focus left the
        // highlight painted in every message that had ever been selected, so
        // a drag appeared to select across several bubbles at once.
        persistentSelection: false
        wrapMode: TextEdit.Wrap
        color: root.color
        selectionColor: Theme.primary
        selectedTextColor: Theme.primaryText
        font: root.font
        renderType: Text.NativeRendering
        onLinkActivated: link => root.activateLink(link)
        onTextChanged: Qt.callLater(root.updateDottedRuns)
        onContentHeightChanged: Qt.callLater(root.updateDottedRuns)
        onLinkHovered: link => activeLink = link

        HoverHandler {
            objectName: "messageLinkHover"
            cursorShape: editor.activeLink !== "" ? Qt.PointingHandCursor : Qt.IBeamCursor
        }
    }

    SearchMarks {
        editor: editor
        query: root.searchQuery
        background: Theme.bubbleSearchMark
        foreground: Theme.bubbleSearchMarkText
    }

    Repeater {
        model: root.dottedRuns
        delegate: Row {
            required property var modelData
            objectName: "detectedDottedLine"
            x: modelData.x
            y: modelData.y
            spacing: 2
            Repeater {
                model: Math.max(1, Math.floor(modelData.width / 4))
                Rectangle { width: 2; height: 1; color: root.color }
            }
        }
    }

    // The width the editor needs, measured the way the editor draws: same rich
    // text, same renderer. Measuring plain text in the default renderer was a
    // few pixels short of what native rendering actually painted, which stayed
    // invisible until an emoji-only message enlarged the font and those few
    // pixels became a wrapped line.
    Text {
        id: naturalMeasure
        visible: false
        text: Theme.mentionRichText(root.plainText, root.mentions)
        textFormat: Text.RichText
        renderType: Text.NativeRendering
        wrapMode: Text.NoWrap
        font: root.font
    }
}
