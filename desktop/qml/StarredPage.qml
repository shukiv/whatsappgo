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

    signal backRequested()
    signal messageActivated(var item)
    signal unstarAllRequested()
    signal retryRequested()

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
            [MessageSummary.body(item), MessageSummary.sender(item), item.chat_title]
            .join(" ").toLocaleLowerCase().indexOf(needle) >= 0)
    }

    function directChat(item) {
        return !/@g\.us$/.test(String(item.chat_jid || ""))
    }

    // "You ▸ Ana" for one's own message, "Ana ▸ You" for hers, and
    // "Ana ▸ Family" for hers in a group.
    function heading(item) {
        const chat = String(item.chat_title || item.chat_jid || "")
        if (item.from_me)
            return qsTr("You") + " \u25B8 " + chat
        if (root.directChat(item))
            return chat + " \u25B8 " + qsTr("You")
        return MessageSummary.sender(item) + " \u25B8 " + chat
    }

    function writerAvatar(item) {
        if (item.from_me)
            return root.ownAvatar
        return root.avatars[String(root.directChat(item) ? item.chat_jid : item.sender_jid)] || ""
    }

    function endSearch() {
        root.query = ""
        root.searchActive = false
    }

    onVisibleChanged: if (!visible) root.endSearch()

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
                    Accessible.name: root.searchActive ? qsTr("Close search") : qsTr("Back")
                    onClicked: root.searchActive ? root.endSearch() : root.backRequested()
                    background: Rectangle { radius: 24; color: parent.down ? Theme.pressedRow : "transparent" }
                }

                Label {
                    Layout.fillWidth: true
                    Layout.leftMargin: 12
                    visible: !root.searchActive
                    text: qsTr("Starred")
                    color: Theme.text
                    font.pixelSize: 20
                    font.weight: Font.Medium
                    elide: Text.ElideRight
                }

                TextField {
                    id: searchField
                    objectName: "starredSearchField"
                    Layout.fillWidth: true
                    visible: root.searchActive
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
                    visible: !root.searchActive && root.messages.length > 0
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
                    id: menuButton
                    objectName: "starredMenuButton"
                    Layout.preferredWidth: 48
                    Layout.preferredHeight: 48
                    visible: !root.searchActive && root.messages.length > 0
                    iconSource: Qt.resolvedUrl("icons/menu.svg")
                    iconSize: 22
                    Accessible.name: qsTr("More options")
                    onClicked: starredMenu.toggleUnder(menuButton)
                    background: Rectangle { radius: 24; color: parent.down ? Theme.pressedRow : "transparent" }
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
                Accessible.name: root.heading(modelData) + ". " + MessageSummary.body(modelData)
                onClicked: root.messageActivated(modelData)
                background: Rectangle { color: row.down ? Theme.pressedRow : "transparent" }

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
                        title: row.modelData.from_me ? qsTr("You") : MessageSummary.sender(row.modelData)
                        jid: String(row.modelData.from_me ? "" : (root.directChat(row.modelData) ? row.modelData.chat_jid : row.modelData.sender_jid) || "")
                        source: Theme.fileUrl(root.writerAvatar(row.modelData))
                    }

                    Label {
                        objectName: "starredHeading"
                        // Names and group titles are written by other people.
                        textFormat: Text.PlainText
                        x: 41
                        anchors.verticalCenter: writerPicture.verticalCenter
                        width: Math.max(0, when.x - x - 8)
                        text: root.heading(row.modelData)
                        color: Theme.text
                        font.pixelSize: 16
                        font.weight: Font.Medium
                        elide: Text.ElideRight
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
                            text: SearchHighlight.markup(MessageSummary.body(row.modelData), root.searchActive ? root.query : "", Theme.searchMatch)
                            textFormat: Text.StyledText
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
