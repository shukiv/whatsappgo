import QtQuick
import QtQuick.Controls
import QtQuick.Layouts
import org.whatsappgo

Rectangle {
    id: root
    objectName: "messageInfoDrawer"

    property bool opened: false
    property var message: ({})
    property string chatJid: ""
    // The group's roster, to put a name and picture to each receipt.
    property var members: []
    property var receipts: []
    property string loadToken: ""
    property int serial: 0
    signal closeRequested()

    readonly property string messageId: String(message.id || "")
    readonly property bool groupReceipts: chatJid.endsWith("@g.us") && Boolean(message.from_me)

    function reloadReceipts() {
        if (!opened || !groupReceipts || messageId === "") {
            loadToken = ""
            receipts = []
            return
        }
        serial += 1
        loadToken = "receipts-" + serial
        backend.loadMessageReceipts(chatJid, messageId, loadToken)
    }
    onOpenedChanged: reloadReceipts()
    onMessageIdChanged: { receipts = []; reloadReceipts() }
    onChatJidChanged: { receipts = []; reloadReceipts() }

    Connections {
        target: backend
        function onMessageReceiptsLoaded(token, loaded, error) {
            // A failed reload keeps what is on screen rather than blanking it.
            if (token === "" || token !== root.loadToken || error !== "") return
            root.receipts = loaded
        }
        function onMessageReceiptReported(chat, ids) {
            if (root.opened && chat === root.chatJid && ids.indexOf(root.messageId) >= 0)
                root.reloadReceipts()
        }
    }

    function memberFor(jid) {
        for (let i = 0; i < members.length; ++i) {
            const member = members[i]
            if (String(member.jid || "") === jid || (member.aliases || []).indexOf(jid) >= 0)
                return member
        }
        return null
    }

    function memberName(entry) {
        const member = entry.member
        if (member && member.name)
            return String(member.name)
        if (member && member.phone)
            return "+" + String(member.phone)
        if (entry.jid.endsWith("@s.whatsapp.net"))
            return "+" + entry.jid.split("@")[0]
        return qsTr("WhatsApp member")
    }

    // Each member once, under the furthest step they reached, newest first,
    // like the phone's Message info.
    readonly property var receiptSections: {
        if (!groupReceipts || receipts.length === 0)
            return []
        const entries = {}
        const order = []
        for (let i = 0; i < receipts.length; ++i) {
            const receipt = receipts[i]
            const jid = String(receipt.jid || "")
            const member = memberFor(jid)
            if (member && member.is_self)
                continue
            const key = member ? String(member.jid) : jid
            let entry = entries[key]
            if (!entry) {
                entry = { key: key, jid: jid, member: member, delivered_at: 0, read_at: 0, played_at: 0 }
                entries[key] = entry
                order.push(entry)
            }
            for (const field of ["delivered_at", "read_at", "played_at"]) {
                const at = Number(receipt[field] || 0)
                if (at > 0 && (entry[field] === 0 || at < entry[field]))
                    entry[field] = at
            }
        }
        const playable = message.kind === "audio" || message.kind === "video"
        const played = [], read = [], delivered = []
        for (const entry of order) {
            if (playable && entry.played_at > 0) played.push(entry)
            else if (entry.read_at > 0) read.push(entry)
            else if (entry.delivered_at > 0) delivered.push(entry)
        }
        const newestFirst = field => (a, b) => b[field] - a[field]
        played.sort(newestFirst("played_at"))
        read.sort(newestFirst("read_at"))
        delivered.sort(newestFirst("delivered_at"))
        let total = 0
        for (let i = 0; i < members.length; ++i)
            if (!members[i].is_self) total += 1
        const known = list => list.filter(entry => entry.member !== null).length
        const remaining = reached => total > 0 ? Math.max(0, total - reached) : 0
        const sections = []
        if (playable)
            sections.push({ kind: "played", title: qsTr("Played by"), field: "played_at",
                            people: played, remaining: remaining(known(played)) })
        sections.push({ kind: "read", title: qsTr("Read by"), field: "read_at",
                        people: read, remaining: remaining(known(played) + known(read)) })
        sections.push({ kind: "delivered", title: qsTr("Delivered to"), field: "delivered_at",
                        people: delivered, remaining: remaining(known(played) + known(read) + known(delivered)) })
        return sections.filter(section => section.people.length > 0 || section.remaining > 0)
    }

    width: Math.min(540, parent ? parent.width : 540)
    visible: opened
    color: Theme.surface
    border.width: 1
    border.color: Theme.border
    z: 42
    focus: opened
    Keys.onEscapePressed: closeRequested()
    Accessible.role: Accessible.Pane
    Accessible.name: qsTr("Message info")

    readonly property int statusRank: {
        switch (String(message.status || "")) {
        case "played": return 4
        case "read": return 3
        case "delivered": return 2
        case "sent": return 1
        default: return 0
        }
    }

    function formatTimestamp(value, reached) {
        let timestamp = Number(value || 0)
        if (timestamp <= 0)
            return reached ? qsTr("Time unavailable") : qsTr("Pending")
        if (timestamp < 1000000000000)
            timestamp *= 1000
        const date = new Date(timestamp)
        const today = new Date()
        const sameDay = date.getFullYear() === today.getFullYear()
            && date.getMonth() === today.getMonth() && date.getDate() === today.getDate()
        const day = sameDay ? qsTr("Today") : Qt.formatDate(date, Qt.DefaultLocaleShortDate)
        return qsTr("%1 at %2").arg(day).arg(Qt.formatTime(date, Qt.DefaultLocaleShortDate))
    }

    readonly property var milestones: {
        const rows = []
        if (message.kind === "audio" || message.kind === "video") {
            rows.push({ label: qsTr("Played"), kind: "played",
                        reached: statusRank >= 4, timestamp: Number(message.played_at || 0) })
        }
        rows.push({ label: qsTr("Read"), kind: "read",
                    reached: statusRank >= 3, timestamp: Number(message.read_at || 0) })
        rows.push({ label: qsTr("Delivered"), kind: "delivered",
                    reached: statusRank >= 2, timestamp: Number(message.delivered_at || 0) })
        return rows
    }

    ColumnLayout {
        anchors.fill: parent
        spacing: 0

        Rectangle {
            Layout.fillWidth: true
            Layout.preferredHeight: 64
            color: Theme.surface

            RowLayout {
                anchors.fill: parent
                anchors.leftMargin: 10
                anchors.rightMargin: 16
                spacing: 8

                ThemedToolButton {
                    objectName: "messageInfoCloseButton"
                    Layout.preferredWidth: 48
                    Layout.preferredHeight: 48
                    iconSource: Qt.resolvedUrl("icons/close.svg")
                    iconSize: 22
                    Accessible.name: qsTr("Close message info")
                    onClicked: root.closeRequested()
                    background: Rectangle { radius: 24; color: parent.hovered ? Theme.hoverRow : "transparent" }
                }

                Label {
                    Layout.fillWidth: true
                    text: qsTr("Message info")
                    color: Theme.text
                    font.pixelSize: 18
                    font.weight: Font.Medium
                }
            }

            Rectangle {
                anchors.left: parent.left
                anchors.right: parent.right
                anchors.bottom: parent.bottom
                height: 1
                color: Theme.border
            }
        }

        ScrollView {
            Layout.fillWidth: true
            Layout.fillHeight: true
            clip: true
            ScrollBar.horizontal.policy: ScrollBar.AlwaysOff
            ScrollBar.vertical: OverlayScrollBar {}

            Column {
                width: parent.width
                spacing: 0

                Rectangle {
                    width: parent.width
                    height: Math.max(160, messagePreview.implicitHeight + 40)
                    color: Theme.chatBackground
                    clip: true

                    Image {
                        anchors.fill: parent
                        source: Qt.resolvedUrl("assets/chat-background.png")
                        fillMode: Image.Tile
                        opacity: Theme.patternOpacity
                    }

                    MessageDelegate {
                        id: messagePreview
						objectName: "messageInfoPreview"
                        anchors.left: parent.left
                        anchors.right: parent.right
                        anchors.verticalCenter: parent.verticalCenter
                        anchors.leftMargin: 16
                        anchors.rightMargin: 16
                        modelData: root.message
                        actionsEnabled: false
                        // One message on its own page: there is nothing for it
                        // to crowd out, so it is shown whole.
                        bodyExpanded: true
                    }
                }

                Repeater {
                    // Group messages listed member by member say all of this
                    // already; messages from before that was kept have only it.
                    model: root.receiptSections.length > 0 ? [] : root.milestones

                    Rectangle {
                        required property var modelData
                        width: parent.width
                        height: 104
                        color: Theme.surface

                        RowLayout {
                            anchors.fill: parent
                            anchors.leftMargin: 24
                            anchors.rightMargin: 24
                            spacing: 18

                            Item {
                                Layout.preferredWidth: 28
                                Layout.preferredHeight: 28

                                TintedIcon {
                                    visible: modelData.kind === "played"
                                    anchors.fill: parent
                                    anchors.margins: 3
                                    source: Qt.resolvedUrl("icons/mic.svg")
                                    tint: modelData.reached ? Theme.readReceipt : Theme.textMuted
                                }

                                ReadReceipt {
                                    visible: modelData.kind !== "played"
                                    anchors.centerIn: parent
                                    scale: 1.55
                                    status: modelData.kind === "read" && modelData.reached
                                        ? "read" : modelData.reached ? "delivered" : "sent"
                                }
                            }

                            ColumnLayout {
                                Layout.fillWidth: true
                                spacing: 5

                                Label {
                                    Layout.fillWidth: true
                                    text: modelData.label
                                    color: Theme.text
                                    font.pixelSize: 17
                                    font.weight: Font.Medium
                                }
                                Label {
                                    Layout.fillWidth: true
                                    text: root.formatTimestamp(modelData.timestamp, modelData.reached)
                                    color: Theme.textMuted
                                    font.pixelSize: 14
                                }
                            }
                        }

                        Rectangle {
                            anchors.left: parent.left
                            anchors.right: parent.right
                            anchors.bottom: parent.bottom
                            anchors.leftMargin: 70
                            height: 1
                            color: Theme.border
                        }
                    }
                }

                Repeater {
                    model: root.receiptSections

                    Column {
                        id: section
                        required property var modelData
                        objectName: "messageInfoReceiptSection_" + modelData.kind
                        width: parent.width

                        RowLayout {
                            width: parent.width
                            height: 56
                            spacing: 18

                            Item {
                                Layout.leftMargin: 24
                                Layout.preferredWidth: 28
                                Layout.preferredHeight: 28

                                TintedIcon {
                                    visible: section.modelData.kind === "played"
                                    anchors.fill: parent
                                    anchors.margins: 3
                                    source: Qt.resolvedUrl("icons/mic.svg")
                                    tint: Theme.readReceipt
                                }

                                ReadReceipt {
                                    visible: section.modelData.kind !== "played"
                                    anchors.centerIn: parent
                                    scale: 1.55
                                    status: section.modelData.kind === "read" ? "read" : "delivered"
                                }
                            }

                            Label {
                                Layout.fillWidth: true
                                Layout.rightMargin: 24
                                text: section.modelData.title
                                color: Theme.text
                                font.pixelSize: 17
                                font.weight: Font.Medium
                            }
                        }

                        Repeater {
                            model: section.modelData.people

                            RowLayout {
                                id: receiptRow
                                required property var modelData
                                objectName: "messageInfoReceipt_" + modelData.key
                                property string name: root.memberName(modelData)
                                property string time: root.formatTimestamp(modelData[section.modelData.field], true)
                                width: parent.width
                                height: 64
                                spacing: 14
                                Accessible.role: Accessible.ListItem
                                Accessible.name: name + ", " + time
                                // The roster has no picture for a member until
                                // someone asks; Group info asks the same way.
                                Component.onCompleted: {
                                    const member = modelData.member
                                    if (member && member.jid && !member.avatar_path)
                                        backend.refreshChatAvatar(String(member.jid))
                                }

                                Avatar {
                                    Layout.leftMargin: 24
                                    diameter: 40
                                    title: receiptRow.name
                                    source: Theme.fileUrl(receiptRow.modelData.member ? receiptRow.modelData.member.avatar_path || "" : "")
                                    fallbackIdentity: !(receiptRow.modelData.member && receiptRow.modelData.member.avatar_path)
                                }

                                ColumnLayout {
                                    Layout.fillWidth: true
                                    Layout.rightMargin: 24
                                    spacing: 3

                                    Label {
                                        objectName: "messageInfoReceiptName_" + receiptRow.modelData.key
                                        Layout.fillWidth: true
                                        // Names are chosen by other people: never markup.
                                        textFormat: Text.PlainText
                                        text: receiptRow.name
                                        color: Theme.text
                                        font.pixelSize: 16
                                        elide: Text.ElideRight
                                    }
                                    Label {
                                        Layout.fillWidth: true
                                        textFormat: Text.PlainText
                                        text: receiptRow.time
                                        color: Theme.textMuted
                                        font.pixelSize: 13
                                        elide: Text.ElideRight
                                    }
                                }
                            }
                        }

                        Label {
                            objectName: "messageInfoRemaining_" + section.modelData.kind
                            visible: section.modelData.remaining > 0
                            x: 24
                            width: parent.width - 48
                            height: visible ? 44 : 0
                            verticalAlignment: Text.AlignVCenter
                            text: qsTr("%n remaining", "", section.modelData.remaining)
                            color: Theme.textMuted
                            font.pixelSize: 14
                        }

                        Rectangle {
                            width: parent.width
                            height: 8
                            color: Theme.emptyBackground
                        }
                    }
                }
            }
        }
    }
}
