import QtQuick
import QtQuick.Controls
import QtQuick.Layouts
import org.whatsappgo

// A poll drawn in its bubble, as WhatsApp draws it: the question, a hint
// about how many may be chosen, one row per option with its count and bar,
// then "View votes". A tap on an option votes at once; there is no Save.
ColumnLayout {
    id: root

    required property var client
    property string chatJid: ""
    property string messageId: ""
    // The question as the message carries it, until the poll is read.
    property string fallbackQuestion: ""
    // Off while picking messages, for a deleted poll, or a preview.
    property bool interactive: true
    property bool outgoing: false
    // Room for the bubble's time, which sits above the divider in the app.
    property real metaSpace: 0
    // The divider and "View votes" under the time.
    readonly property real footerHeight: viewVotesDivider.Layout.topMargin + viewVotesDivider.Layout.preferredHeight
        + viewVotes.Layout.preferredHeight
    readonly property color muted: outgoing ? Theme.pollMutedOutgoing : Theme.textMuted
    signal viewVotesRequested()

    readonly property var info: read.result || ({})
    readonly property var options: info.options || []
    readonly property int limit: Number(info.limit || 0)
    // The options this account chose, or the ones just tapped while that
    // vote is on its way.
    property var pending: null
    readonly property var chosen: pending !== null ? pending
        : options.filter(option => option.selected).map(option => String(option.name))
    readonly property int topCount: options.reduce((top, option) => Math.max(top, Number(option.count || 0)), 0)
    property bool readAgain: false
    property bool ready: false

    spacing: 0

    function refresh() {
        if (root.chatJid === "" || root.messageId === "")
            return
        if (read.busy) {
            root.readAgain = true
            return
        }
        read.run("poll.info", { chat_jid: root.chatJid, message_id: root.messageId })
    }

    function vote(name) {
        if (!root.interactive || write.busy)
            return
        const current = root.chosen
        let next
        if (current.indexOf(name) >= 0)
            next = current.filter(item => item !== name)
        else if (root.limit === 1)
            next = [name]
        else if (root.limit > 0 && current.length >= root.limit)
            return
        else
            next = current.concat([name])
        root.pending = next
        write.run("poll.vote", { chat_jid: root.chatJid, message_id: root.messageId, options: next })
    }

    Component.onCompleted: { root.ready = true; refresh() }
    // A delegate reused for another poll reads that one.
    onMessageIdChanged: if (root.ready) { root.pending = null; read.reset(); refresh() }

    FeatureRequest {
        id: read
        client: root.client
        onFinished: {
            if (root.readAgain) {
                root.readAgain = false
                Qt.callLater(root.refresh)
            }
        }
    }
    FeatureRequest {
        id: write
        client: root.client
        onFinished: (result, error) => {
            root.pending = null
            root.refresh()
        }
    }
    Connections {
        target: root.client
        function onPollUpdated(chatJid, messageId) {
            if (chatJid === root.chatJid && messageId === root.messageId)
                root.refresh()
        }
    }

    Label {
        objectName: "pollQuestion"
        Layout.fillWidth: true
        text: String(root.info.question || root.fallbackQuestion)
        textFormat: Text.PlainText
        color: Theme.text
        font.pixelSize: 15
        font.weight: Font.DemiBold
        wrapMode: Text.Wrap
    }

    RowLayout {
        Layout.topMargin: 4
        Layout.bottomMargin: 6
        spacing: 4
        TintedIcon {
            Layout.preferredWidth: 16
            Layout.preferredHeight: 16
            source: Qt.resolvedUrl("icons/check-check.svg")
            tint: root.muted
        }
        Label {
            objectName: "pollHint"
            text: root.limit === 1 ? qsTr("Select one.") : qsTr("Select one or more.")
            color: root.muted
            font.pixelSize: 13
        }
    }

    Repeater {
        model: root.options
        delegate: Item {
            id: optionRow
            required property var modelData
            readonly property string name: String(modelData.name || "")
            readonly property int count: Number(modelData.count || 0)
            readonly property bool picked: root.chosen.indexOf(name) >= 0
            objectName: "pollOption-" + name
            Layout.fillWidth: true
            // 59 high in the app: the line, then the bar under the name; a
            // long name wraps and the row grows with it.
            implicitHeight: Math.max(59, optionLine.implicitHeight + 37)

            RowLayout {
                id: optionLine
                anchors.left: parent.left
                anchors.right: parent.right
                anchors.top: parent.top
                anchors.topMargin: 9
                spacing: 10

                Rectangle {
                    objectName: "pollOptionMark"
                    Layout.preferredWidth: 20
                    Layout.preferredHeight: 20
                    Layout.alignment: Qt.AlignVCenter
                    radius: 10
                    color: optionRow.picked ? Theme.primary : "transparent"
                    border.width: optionRow.picked ? 0 : 2
                    border.color: root.muted
                    // The tick is cut out in the bubble's own colour.
                    TintedIcon {
                        anchors.centerIn: parent
                        width: 14
                        height: 14
                        visible: optionRow.picked
                        source: Qt.resolvedUrl("icons/check.svg")
                        tint: root.outgoing ? Theme.outgoingBubble : Theme.incomingBubble
                    }
                }
                Label {
                    objectName: "pollOptionName"
                    Layout.fillWidth: true
                    text: optionRow.name
                    textFormat: Text.PlainText
                    color: Theme.text
                    font.pixelSize: 15
                    wrapMode: Text.Wrap
                }
                Label {
                    objectName: "pollOptionCount"
                    text: String(optionRow.count)
                    color: Theme.text
                    font.pixelSize: 15
                }
            }
            // The share of the votes, against the option with the most.
            Rectangle {
                id: track
                anchors.left: parent.left
                anchors.leftMargin: 30
                anchors.right: parent.right
                anchors.bottom: parent.bottom
                anchors.bottomMargin: 10
                height: 8
                radius: 4
                color: Theme.pollTrack
                Rectangle {
                    objectName: "pollOptionBar"
                    width: root.topCount > 0 ? track.width * optionRow.count / root.topCount : 0
                    height: parent.height
                    radius: parent.radius
                    color: Theme.primary
                }
            }
            MouseArea {
                anchors.fill: parent
                enabled: root.interactive
                onClicked: root.vote(optionRow.name)
            }
            Accessible.role: Accessible.CheckBox
            Accessible.name: optionRow.name + ", " + (optionRow.count === 1 ? qsTr("1 vote") : qsTr("%1 votes").arg(optionRow.count))
            Accessible.checked: optionRow.picked
        }
    }

    Label {
        objectName: "pollError"
        Layout.fillWidth: true
        visible: text !== ""
        text: read.error || write.error
        textFormat: Text.PlainText
        color: Theme.danger
        font.pixelSize: 12
        wrapMode: Text.Wrap
    }

    Item {
        Layout.preferredHeight: root.metaSpace
    }
    Rectangle {
        id: viewVotesDivider
        Layout.fillWidth: true
        Layout.topMargin: 6
        Layout.preferredHeight: 1
        color: Theme.pollTrack
    }
    ToolButton {
        id: viewVotes
        objectName: "pollViewVotes"
        Layout.fillWidth: true
        Layout.preferredHeight: 50
        text: qsTr("View votes")
        flat: true
        enabled: root.interactive
        contentItem: Label {
            text: parent.text
            horizontalAlignment: Text.AlignHCenter
            verticalAlignment: Text.AlignVCenter
            color: Theme.touchLink
            font.pixelSize: 15
            font.weight: Font.Medium
        }
        padding: 0
        background: Item {}
        onClicked: root.viewVotesRequested()
    }
}
