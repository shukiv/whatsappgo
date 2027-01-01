import QtQuick
import QtQuick.Controls
import QtQuick.Layouts
import org.whatsappgo

// Starred messages as WhatsApp's phone app shows them: a page of its own, a
// row per message with who wrote it to whom, and the message in a bubble
// under that. The desktop keeps its dialog; this is the phone's.
Rectangle {
    id: root

    // Empty for every chat, or the one chat the page was opened for.
    property string chatJid: ""
    // Newest first, as the daemon sends them.
    property var messages: []
    property bool loading: false
    property string errorText: ""
    // To find a writer's picture by address.
    property var chats: []
    property string ownAvatar: ""
    property bool searchActive: false
    property string query: ""
    // A hold starts picking messages, as in WhatsApp's app; a tap then adds
    // or drops one.
    property var selectedIds: []
    readonly property bool selecting: selectedIds.length > 0
    readonly property var selectedItems: root.messages.filter(item => root.selectedIds.indexOf(String(item.id)) >= 0)
    // Delete and Pin act in the open chat, so only a page for that chat has
    // them, and only for messages of that chat.
    property bool chatActions: false
    readonly property bool ownChatPicks: root.chatActions && root.selectedItems.length > 0
        && root.selectedItems.every(item => String(item.chat_jid) === root.chatJid)

    signal backRequested()
    signal messageActivated(var item)
    signal unstarAllRequested()
    signal retryRequested()
    signal forwardRequested(var pairs)
    signal deleteRequested(var items)
    signal pinRequested(var item)

    readonly property var avatars: {
        const byJid = {}
        for (let i = 0; i < root.chats.length; ++i) {
            const chat = root.chats[i]
            if (chat && chat.jid && chat.avatar_path)
                byJid[String(chat.jid)] = String(chat.avatar_path)
        }
        return byJid
    }

    readonly property var shown: {
        const needle = root.query.trim().toLocaleLowerCase()
        if (!root.searchActive || !needle)
            return root.messages
        return root.messages.filter(item =>
            (MessageSummary.body(item) + " " + root.heading(item)).toLocaleLowerCase().indexOf(needle) >= 0)
    }

    function directChat(item) {
        return !/@g\.us$/.test(String(item.chat_jid || ""))
    }

    // "You ▸ Ana" for one's own message, "Ana ▸ You" for hers, and
    // "Ana ▸ Family" for hers in a group: the writer, then where it went.
    function headingParts(item) {
        const chat = String(item.chat_title || item.chat_jid || "")
        if (item.from_me)
            return [qsTr("You"), chat]
        if (root.directChat(item))
            return [chat, qsTr("You")]
        return [String(item.sender_contact || "") || MessageSummary.sender(item), chat]
    }

    function heading(item) {
        return root.headingParts(item).join(" \u25B8 ")
    }

    function writerAvatar(item) {
        if (item.from_me)
            return root.ownAvatar
        if (item.sender_avatar_path)
            return String(item.sender_avatar_path)
        return root.avatars[String(root.directChat(item) ? item.chat_jid : item.sender_jid)] || ""
    }

    function endSearch() {
        root.query = ""
        root.searchActive = false
    }

    function toggleSelected(item) {
        const id = String(item.id || "")
        const next = root.selectedIds.filter(chosen => chosen !== id)
        if (next.length === root.selectedIds.length && id !== "")
            next.push(id)
        root.selectedIds = next
    }

    function endSelection() {
        root.selectedIds = []
    }

    function runSelectionAction(name) {
        const items = root.selectedItems
        root.endSelection()
        if (items.length === 0)
            return
        if (name === "starredUnstarSelected")
            backend.unstarStarredMessages(items.map(item => String(item.id)))
        else if (name === "starredCopySelected")
            backend.copyText(String(items[0].body || ""))
        else if (name === "starredForwardSelected")
            root.forwardRequested(items.map(item => ({ id: String(item.id), chat_jid: String(item.chat_jid) })))
        else if (name === "starredDeleteSelected")
            root.deleteRequested(items)
        else if (name === "starredPinSelected")
            root.pinRequested(items[0])
    }

    onVisibleChanged: if (!visible) { root.endSearch(); root.endSelection() }

    color: Theme.androidDark ? "#000000" : Theme.surface

    // The page covers the chat list; taps on its empty parts must not reach it.
    MouseArea { anchors.fill: parent }

    ColumnLayout {
        anchors.fill: parent
        spacing: 0

        Rectangle {
            Layout.fillWidth: true
            Layout.preferredHeight: 64
            color: Theme.surface

            RowLayout {
                anchors.fill: parent
                anchors.leftMargin: 4
                anchors.rightMargin: 4
                spacing: 4

                ThemedToolButton {
                    objectName: "starredBackButton"
                    Layout.preferredWidth: 48
                    Layout.preferredHeight: 48
                    iconSource: Qt.resolvedUrl("icons/back.svg")
                    iconSize: 22
                    Accessible.name: root.selecting ? qsTr("Cancel selection")
                        : root.searchActive ? qsTr("Close search") : qsTr("Back")
                    onClicked: root.selecting ? root.endSelection()
                        : root.searchActive ? root.endSearch() : root.backRequested()
                    background: Rectangle { radius: 24; color: parent.down ? Theme.pressedRow : "transparent" }
                }

                Label {
                    objectName: "starredTitle"
                    Layout.fillWidth: true
                    Layout.leftMargin: 12
                    visible: !root.searchActive || root.selecting
                    text: root.selecting ? String(root.selectedIds.length) : qsTr("Starred")
                    color: Theme.text
                    font.pixelSize: 20
                    font.weight: Font.Medium
                    elide: Text.ElideRight
                }

                TextField {
                    id: searchField
                    objectName: "starredSearchField"
                    Layout.fillWidth: true
                    visible: root.searchActive && !root.selecting
                    placeholderText: qsTr("Search…")
                    placeholderTextColor: Theme.textMuted
                    color: Theme.text
                    font.pixelSize: 18
                    inputMethodHints: Qt.ImhNoPredictiveText
                    EnterKey.type: Qt.EnterKeySearch
                    text: root.query
                    onTextEdited: root.query = text
                    background: Item {}
                    Accessible.name: qsTr("Search starred messages")
                }

                ThemedToolButton {
                    objectName: "starredSearchButton"
                    Layout.preferredWidth: 48
                    Layout.preferredHeight: 48
                    visible: !root.searchActive && !root.selecting && root.messages.length > 0
                    iconSource: Qt.resolvedUrl("icons/search.svg")
                    iconSize: 22
                    Accessible.name: qsTr("Search")
                    onClicked: {
                        root.searchActive = true
                        searchField.forceActiveFocus()
                    }
                    background: Rectangle { radius: 24; color: parent.down ? Theme.pressedRow : "transparent" }
                }

                ThemedToolButton {
                    objectName: "starredClearButton"
                    Layout.preferredWidth: 48
                    Layout.preferredHeight: 48
                    visible: root.searchActive && !root.selecting && root.query !== ""
                    iconSource: Qt.resolvedUrl("icons/close.svg")
                    iconSize: 22
                    Accessible.name: qsTr("Clear search")
                    onClicked: {
                        root.query = ""
                        searchField.forceActiveFocus()
                    }
                    background: Rectangle { radius: 24; color: parent.down ? Theme.pressedRow : "transparent" }
                }

                // Kept while searching, as in the app.
                ThemedToolButton {
                    id: menuButton
                    objectName: "starredMenuButton"
                    Layout.preferredWidth: 48
                    Layout.preferredHeight: 48
                    visible: !root.selecting && root.messages.length > 0
                    iconSource: Qt.resolvedUrl("icons/menu.svg")
                    iconSize: 22
                    Accessible.name: qsTr("More options")
                    onClicked: starredMenu.toggleUnder(menuButton)
                    background: Rectangle { radius: 24; color: parent.down ? Theme.pressedRow : "transparent" }
                }

                // The picked messages' actions, in the app's order.
                Repeater {
                    model: [
                        { name: "starredUnstarSelected", icon: "icons/star.svg", label: qsTr("Unstar"), shown: true },
                        { name: "starredDeleteSelected", icon: "icons/delete.svg", label: qsTr("Delete"), shown: root.ownChatPicks },
                        { name: "starredCopySelected", icon: "icons/copy.svg", label: qsTr("Copy"), shown: root.selectedIds.length === 1 },
                        { name: "starredForwardSelected", icon: "icons/forward.svg", label: qsTr("Forward"), shown: true },
                        { name: "starredPinSelected", icon: "icons/pin.svg", label: qsTr("Pin"), shown: root.ownChatPicks && root.selectedIds.length === 1 }
                    ]
                    ThemedToolButton {
                        required property var modelData
                        objectName: modelData.name
                        Layout.preferredWidth: 48
                        Layout.preferredHeight: 48
                        visible: root.selecting && modelData.shown
                        iconSource: Qt.resolvedUrl(modelData.icon)
                        iconSize: 22
                        Accessible.name: modelData.label
                        onClicked: root.runSelectionAction(modelData.name)
                        background: Rectangle { radius: 24; color: parent.down ? Theme.pressedRow : "transparent" }
                    }
                }
            }

            Rectangle {
                anchors.left: parent.left
                anchors.right: parent.right
                anchors.bottom: parent.bottom
                height: 1
                color: Theme.border
                opacity: 0.4
            }
        }

        ListView {
            id: starredList
            objectName: "starredList"
            Layout.fillWidth: true
            Layout.fillHeight: true
            visible: root.shown.length > 0
            clip: true
            model: root.shown
            boundsBehavior: Flickable.StopAtBounds

            delegate: ItemDelegate {
                id: row
                required property var modelData
                required property int index
                objectName: "starredRow_" + index
                width: ListView.view.width
                padding: 0
                readonly property bool picked: root.selectedIds.indexOf(String(modelData.id)) >= 0
                Accessible.name: root.heading(modelData) + ". " + MessageSummary.body(modelData)
                onClicked: root.selecting ? root.toggleSelected(modelData) : root.messageActivated(modelData)
                onPressAndHold: root.toggleSelected(modelData)
                background: Rectangle {
                    color: row.picked ? Theme.touchSelection : row.down ? Theme.pressedRow : "transparent"
                }

                // Measured off the phone app: 81 points from one row to the
                // next, the bubble lined up with the names above it.
                contentItem: Item {
                    implicitHeight: Math.max(81, bubble.y + bubble.height + 6)

                    Avatar {
                        id: writerPicture
                        objectName: "starredWriterAvatar"
                        x: 8
                        y: 9
                        diameter: 24
                        // The heading's writer: a one-to-one chat's saved name, not the push name.
                        title: headingLine.parts[0]
                        jid: String(row.modelData.from_me ? "" : (root.directChat(row.modelData) ? row.modelData.chat_jid : row.modelData.sender_jid) || "")
                        source: Theme.fileUrl(root.writerAvatar(row.modelData))
                    }

                    // Each name is a label of its own, as wide as its text, so
                    // a Hebrew name neither turns the line right to left nor
                    // pushes it to the right edge; the arrow is drawn, as not
                    // every phone font has "\u25B8".
                    Item {
                        id: headingLine
                        objectName: "starredHeading"
                        readonly property var parts: root.headingParts(row.modelData)
                        x: 41
                        anchors.verticalCenter: writerPicture.verticalCenter
                        width: Math.max(0, when.x - x - 8)
                        height: fromName.height

                        Label {
                            id: fromName
                            objectName: "starredHeadingFrom"
                            // Names and group titles are written by other people.
                            textFormat: Text.PlainText
                            width: Math.min(implicitWidth, Math.max(0, headingLine.width - 22 - Math.min(toName.implicitWidth, headingLine.width / 2)))
                            text: headingLine.parts[0]
                            color: Theme.text
                            font.pixelSize: 16
                            font.weight: Font.Medium
                            elide: Text.ElideRight
                        }

                        Canvas {
                            id: arrow
                            x: fromName.width + 8
                            anchors.verticalCenter: parent.verticalCenter
                            width: 5
                            height: 7
                            property color fillColor: Theme.text
                            onFillColorChanged: requestPaint()
                            onPaint: {
                                const ctx = getContext("2d")
                                ctx.reset()
                                ctx.fillStyle = fillColor
                                ctx.beginPath()
                                ctx.moveTo(0, 0)
                                ctx.lineTo(width, height / 2)
                                ctx.lineTo(0, height)
                                ctx.closePath()
                                ctx.fill()
                            }
                        }

                        Label {
                            id: toName
                            objectName: "starredHeadingTo"
                            textFormat: Text.PlainText
                            x: arrow.x + arrow.width + 9
                            width: Math.min(implicitWidth, Math.max(0, headingLine.width - x))
                            text: headingLine.parts[1]
                            color: Theme.text
                            font.pixelSize: 16
                            font.weight: Font.Medium
                            elide: Text.ElideRight
                        }
                    }

                    Label {
                        id: when
                        objectName: "starredTime"
                        anchors.right: chevron.left
                        anchors.rightMargin: 10
                        anchors.verticalCenter: writerPicture.verticalCenter
                        text: RowTime.label(row.modelData.timestamp)
                        color: Theme.textMuted
                        font.pixelSize: 13
                        font.capitalization: Font.AllUppercase
                    }

                    TintedIcon {
                        id: chevron
                        anchors.right: parent.right
                        anchors.rightMargin: 11
                        anchors.verticalCenter: writerPicture.verticalCenter
                        width: 14
                        height: 14
                        source: Qt.resolvedUrl("icons/chevron-right.svg")
                        tint: Theme.textMuted
                    }

                    Rectangle {
                        id: bubble
                        objectName: "starredBubble"
                        x: 41
                        y: 37
                        width: Math.min(bubbleText.implicitWidth + meta.width + 34, parent.width - x - 48)
                        height: Math.max(38, bubbleText.height + 14)
                        radius: 19
                        topLeftRadius: 0
                        color: row.modelData.from_me ? Theme.outgoingBubble : Theme.incomingBubble

                        // WhatsApp's tail, on the left for every row here.
                        Canvas {
                            x: -width
                            width: 7
                            height: 11
                            property color fillColor: bubble.color
                            onFillColorChanged: requestPaint()
                            onPaint: {
                                const ctx = getContext("2d")
                                ctx.reset()
                                ctx.fillStyle = fillColor
                                ctx.beginPath()
                                ctx.moveTo(width, 0)
                                ctx.lineTo(0, 0)
                                ctx.lineTo(width, height)
                                ctx.closePath()
                                ctx.fill()
                            }
                        }

                        Label {
                            id: bubbleText
                            objectName: "starredBody"
                            x: 12
                            y: 7
                            width: Math.min(implicitWidth, bubble.width - meta.width - 34)
                            // The dark theme boxes the match, which needs rich
                            // text; the body is escaped either way.
                            readonly property bool boxed: Theme.androidDark && root.searchActive && root.query.trim() !== ""
                            text: boxed
                                ? SearchHighlight.boxMarkup(MessageSummary.body(row.modelData), root.query, Theme.searchMatchBox, Theme.searchMatchBoxText)
                                : SearchHighlight.markup(MessageSummary.body(row.modelData), root.searchActive ? root.query : "", Theme.searchMatch)
                            textFormat: boxed ? Text.RichText : Text.StyledText
                            // Rich text ignores maximumLineCount, so a boxed
                            // body is cut at three lines here instead.
                            height: boxed ? Math.min(implicitHeight, Math.ceil(lineMetrics.lineSpacing * 3)) : implicitHeight
                            clip: boxed
                            FontMetrics { id: lineMetrics; font: bubbleText.font }
                            color: Theme.text
                            font.pixelSize: 16
                            wrapMode: Text.Wrap
                            maximumLineCount: 3
                            elide: Text.ElideRight
                        }

                        Row {
                            id: meta
                            anchors.right: parent.right
                            anchors.rightMargin: 12
                            anchors.bottom: parent.bottom
                            anchors.bottomMargin: 6
                            spacing: 4

                            TintedIcon {
                                anchors.verticalCenter: parent.verticalCenter
                                width: 11
                                height: 11
                                source: Qt.resolvedUrl("icons/star-filled.svg")
                                tint: Theme.textMuted
                            }
                            Label {
                                text: RowTime.clock(new Date(Number(row.modelData.timestamp || 0)))
                                color: Theme.textMuted
                                font.pixelSize: 12
                            }
                            ReadReceipt {
                                anchors.verticalCenter: parent.verticalCenter
                                visible: Boolean(row.modelData.from_me)
                                status: String(row.modelData.status || "")
                            }
                        }
                    }

                    Rectangle {
                        anchors.left: parent.left
                        anchors.right: parent.right
                        anchors.bottom: parent.bottom
                        anchors.leftMargin: 12
                        anchors.rightMargin: 12
                        height: 1
                        color: Theme.androidDark ? "#1A1A1A" : Theme.border
                    }
                }
            }
        }

        // Nothing starred: WhatsApp's green star and a line on how to star.
        Rectangle {
            objectName: "starredEmpty"
            Layout.fillWidth: true
            Layout.fillHeight: true
            visible: !starredList.visible
            color: Theme.surface

            Column {
                anchors.centerIn: parent
                width: Math.min(parent.width - 64, 260)
                spacing: 56

                Rectangle {
                    anchors.horizontalCenter: parent.horizontalCenter
                    visible: !root.loading && root.errorText === "" && root.messages.length === 0
                    width: 66
                    height: 66
                    radius: 33
                    color: Theme.primary
                    Rectangle {
                        anchors.centerIn: parent
                        width: 56
                        height: 56
                        radius: 28
                        color: "transparent"
                        border.width: 2
                        border.color: Theme.surface
                    }
                    TintedIcon {
                        anchors.centerIn: parent
                        width: 30
                        height: 30
                        source: Qt.resolvedUrl("icons/star.svg")
                        tint: Theme.surface
                    }
                }

                Label {
                    objectName: "starredEmptyText"
                    textFormat: Text.PlainText
                    width: parent.width
                    text: root.loading ? qsTr("Loading starred messages…")
                        : root.errorText !== "" ? root.errorText
                        : root.messages.length > 0 ? qsTr("No results found for '%1'").arg(root.query.trim())
                        : qsTr("Tap and hold on any message to star it, so you can easily find it later.")
                    color: Theme.textMuted
                    font.pixelSize: 16
                    wrapMode: Text.Wrap
                    horizontalAlignment: Text.AlignHCenter
                }

                Button {
                    anchors.horizontalCenter: parent.horizontalCenter
                    visible: !root.loading && root.errorText !== ""
                    text: qsTr("Try again")
                    onClicked: root.retryRequested()
                }
            }
        }
    }

    WhatsAppMenuPopup {
        id: starredMenu
        objectName: "starredMenu"
        parent: Overlay.overlay
        WhatsAppMenuItem {
            objectName: "starredUnstarAll"
            text: qsTr("Unstar all")
            onClicked: {
                starredMenu.close()
                root.unstarAllRequested()
            }
        }
    }
}
