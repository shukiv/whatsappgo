import QtQuick
import QtQuick.Controls
import QtQuick.Layouts
import org.whatsappgo

RowLayout {
    id: root
    objectName: "featureSection"

    required property string section
    // One pane only: the list fills the section and the empty side goes.
    property bool narrow: false
    spacing: 0
    property string searchText: ""
    readonly property var filteredModel: {
        const query = searchText.trim().toLocaleLowerCase()
        if (!query) return sectionModel
        return sectionModel.filter(row => [row.name, row.description, row.peer_name, row.peer_jid,
            row.sender_name, row.sender_jid, row.body, row.result,
            section === "calls" ? (row.video ? qsTr("Video") : qsTr("Voice")) : ""]
            .map(value => String(value || "")).join(" ").toLocaleLowerCase().indexOf(query) >= 0)
    }
    onSectionChanged: sectionSearch.clear()
    Connections { target: backend; function onProfileChanged() { sectionSearch.clear() } }
    CommunityDetailsDialog { id: communityDetails; client: backend }

    readonly property string sectionTitle: {
        switch (section) {
        case "status": return qsTr("Status")
        case "calls": return qsTr("Calls")
        // On a phone, channels are half of the Updates tab.
        case "channels": return root.narrow ? qsTr("Updates") : qsTr("Channels")
        case "communities": return qsTr("Communities")
        case "profile": return qsTr("Profile")
        default: return ""
        }
    }
    // Only the sections this component draws have empty-state artwork. A section
    // it never shows, such as the media library, must not ask the icon provider
    // for a name that is not bundled while the binding passes through it.
    readonly property string emptyIcon: {
        switch (section) {
        case "status": return "status"
        case "calls": return "calls"
        case "channels": return "channels"
        case "communities": return "communities"
        case "profile": return "profile"
        default: return ""
        }
    }
    readonly property var sectionModel: {
        switch (section) {
        case "status": return backend.statusUpdates
        case "calls": return backend.callLogs
        case "channels": return backend.channels
        case "communities": return backend.communities
        default: return []
        }
    }
    readonly property string emptyTitle: {
        switch (section) {
        case "status": return qsTr("Share status updates")
        case "calls": return qsTr("Your call history")
        case "channels": return qsTr("Stay updated with channels")
        case "communities": return qsTr("Keep communities organized")
        case "profile": return qsTr("WhatsAppGo for %1").arg(Theme.platformName)
        default: return ""
        }
    }
    readonly property string emptyDescription: {
        switch (section) {
        case "status": return qsTr("Recent status photos and messages received by the daemon appear here.")
        case "calls": return qsTr("Synced voice and video call records appear here. Placing calls is not supported by the protocol library yet.")
        case "channels": return qsTr("Channels you follow are loaded directly from WhatsApp.")
        case "communities": return qsTr("Communities associated with your joined groups appear here.")
        case "profile": return qsTr("Your linked-device identity and application preferences are available on %1.").arg(Theme.thisDevice)
        default: return ""
        }
    }

    // A channel or community description carries its own line breaks, and rich
    // text honours them however the label is elided, so the row collapses them
    // before showing one line of it.
    function oneLine(text) {
        return String(text || "").replace(/\s+/g, " ").trim()
    }

    // A call row names its day the way a chat row does. A time alone could be
    // any day, and WhatsApp Web writes the weekday or the date.
    function callTime(epochMillis) {
        return RowTime.label(epochMillis)
    }

    // What WhatsApp Web's status line under a call says: which way it went,
    // and whether it was missed.
    function callSummary(call) {
        if (call.incoming && call.result === "missed")
            return call.video ? qsTr("↙ Missed video call") : qsTr("↙ Missed voice call")
        if (call.incoming)
            return call.video ? qsTr("↙ Incoming video call") : qsTr("↙ Incoming voice call")
        return call.video ? qsTr("↗ Outgoing video call") : qsTr("↗ Outgoing voice call")
    }

    signal createChannelRequested()
    signal followChannelRequested()
    signal createCommunityRequested()
    signal channelRequested(string jid, string name)
    signal statusRequested()

    function jidLabel(jid) {
        const value = String(jid || "")
        const local = (value.indexOf("@") >= 0 ? value.slice(0, value.indexOf("@")) : value).replace(/:[0-9]+$/, "")
        return value.endsWith("@s.whatsapp.net") ? "+" + local : qsTr("Contact · %1").arg(local.slice(-4))
    }

    Rectangle {
        Layout.preferredWidth: root.narrow ? -1 : Math.max(360, Math.min(520, root.width * 0.30))
        Layout.fillWidth: root.narrow
        Layout.fillHeight: true
        color: Theme.surface
        border.color: Theme.border

        ColumnLayout {
            anchors.fill: parent
            spacing: 0

            RowLayout {
                Layout.fillWidth: true
                Layout.preferredHeight: 64
                Layout.leftMargin: 18
                Layout.rightMargin: 12
                Label {
                    Layout.fillWidth: true
                    text: root.sectionTitle
                    color: Theme.text
                    font.pixelSize: 22
                    font.weight: Font.Bold
                }
                ThemedToolButton {
                    id: sectionAddButton
                    objectName: "featureSectionAddButton"
                    visible: root.section === "channels" || root.section === "communities"
                    Layout.preferredWidth: 40
                    Layout.preferredHeight: 40
                    iconSource: Qt.resolvedUrl("icons/plus.svg")
                    iconSize: 18
                    Accessible.name: root.section === "channels"
                        ? qsTr("New channel or follow one") : qsTr("New community")
                    onClicked: {
                        if (root.section === "communities") {
                            root.createCommunityRequested()
                            return
                        }
                        sectionAddMenu.toggleUnder(sectionAddButton)
                    }
                    background: Rectangle { radius: 20; color: parent.hovered ? Theme.hoverRow : "transparent" }
                    ToolTip.visible: hovered
                    ToolTip.text: Accessible.name
                }
            }

            Row {
                visible: root.narrow && root.section === "channels"
                Layout.leftMargin: 18
                Layout.bottomMargin: 8
                spacing: 8
                ChatFilterChip {
                    objectName: "updatesStatusChip"
                    text: qsTr("Status")
                    onClicked: root.statusRequested()
                }
                ChatFilterChip {
                    objectName: "updatesChannelsChip"
                    text: qsTr("Channels")
                    selected: true
                }
            }

            Rectangle {
                visible: root.section !== "profile"
                Layout.fillWidth: true
                Layout.preferredHeight: 64
                color: Theme.surface
                Rectangle {
                    anchors.fill: parent
                    anchors.leftMargin: 12
                    anchors.rightMargin: 12
                    anchors.topMargin: 8
                    anchors.bottomMargin: 8
                    radius: height / 2
                    color: Theme.surfaceMuted
                    TintedIcon {
                        anchors.left: parent.left
                        anchors.leftMargin: 14
                        anchors.verticalCenter: parent.verticalCenter
                        width: 18
                        height: 18
                        source: "search.svg"
                        tint: Theme.icon
                    }
                    TextField {
                        id: sectionSearch
                        objectName: "featureSectionSearch"
                        anchors.fill: parent
                        leftPadding: 42
                        rightPadding: 12
                        placeholderText: qsTr("Search")
                        color: Theme.text
                        background: Item {}
                        selectByMouse: true
                        Accessible.name: qsTr("Search %1").arg(root.sectionTitle)
                        onTextChanged: root.searchText = text
                    }
                }
            }

            ListView {
                id: featureList
                objectName: "featureSectionList"
                visible: root.section !== "profile"
                Layout.fillWidth: true
                Layout.fillHeight: true
                model: root.filteredModel
                clip: true
                reuseItems: true
                boundsBehavior: Flickable.StopAtBounds
                ScrollBar.vertical: OverlayScrollBar {}
                delegate: ItemDelegate {
                    required property var modelData
                    width: ListView.view.width
                    // A channel's row is a chat row, as in WhatsApp Web.
                    readonly property bool channelRow: root.section === "channels"
                    height: channelRow ? 72 : 84
                    leftPadding: 16
                    rightPadding: 16
                    background: Rectangle { color: parent.hovered ? Theme.hoverRow : Theme.surface }
                    contentItem: RowLayout {
                        spacing: 12
                        Avatar {
                            Layout.preferredWidth: diameter
                            Layout.preferredHeight: diameter
                            diameter: root.section === "channels" ? 48 : 56
                            title: {
                                if (root.section === "status") return modelData.sender_name || root.jidLabel(modelData.sender_jid)
								if (root.section === "calls") return modelData.peer_name || root.jidLabel(modelData.peer_jid)
                                return modelData.name || "?"
                            }
						source: root.section === "calls" ? Theme.fileUrl(modelData.peer_avatar_path)
							: root.section === "channels" ? Theme.fileUrl(modelData.avatar_path) : ""
                        }
                        ColumnLayout {
                            Layout.fillWidth: true
                            Layout.minimumWidth: 0
                            spacing: 3
                            Label {
                                objectName: "featureRowTitle"
                                Layout.fillWidth: true
                                // Without this the label's own width becomes the
                                // column's minimum, so a long name pushes the row
                                // past the edge of the panel instead of eliding.
                                Layout.minimumWidth: 0
                                // The row reads left to right - avatar, then the
                                // actions - so the name starts in the same place
                                // whatever script it is written in.
                                horizontalAlignment: Text.AlignLeft
                                text: {
                                    if (root.section === "status") return modelData.sender_name || root.jidLabel(modelData.sender_jid)
									if (root.section === "calls") return modelData.peer_name || root.jidLabel(modelData.peer_jid)
                                    return modelData.name || qsTr("Unnamed")
                                }
                                color: Theme.text
                                font.pixelSize: 16
                                font.weight: root.section === "channels" ? Font.Normal : Font.Medium
                                elide: Text.ElideRight
                            }
                            Label {
                                objectName: "featureRowSubtitle"
                                Layout.fillWidth: true
                                Layout.minimumWidth: 0
                                horizontalAlignment: Text.AlignLeft
                                readonly property string plain: root.section === "status"
                                        ? modelData.body || (modelData.kind === "image" ? qsTr("Photo") : modelData.kind)
                                        : root.section === "calls"
                                            ? root.callSummary(modelData)
                                            : root.section === "channels"
                                                // The newest post, as Web shows it; the description
                                                // only while no post is kept here.
                                                ? root.oneLine(modelData.last_message_preview) || root.oneLine(modelData.description)
                                                    || qsTr("%1 followers").arg(modelData.subscriber_count || 0)
                                                : root.oneLine(modelData.description) || qsTr("%1 participants").arg(modelData.participant_count || 0)
                                text: Theme.plainTextEmoji ? plain : Theme.emojiRichText(plain)
                                color: root.section === "calls" && modelData.incoming && modelData.result === "missed"
                                       ? Theme.danger : Theme.textMuted
                                font.pixelSize: 14
                                elide: Text.ElideRight
                                // A channel description carries its own line
                                // breaks; without a cap the row grows past its
                                // height and runs under the actions beside it.
                                maximumLineCount: 1
                                wrapMode: Text.NoWrap
                                // Rich text cannot elide, so it is cut at the edge instead.
                                textFormat: Theme.plainTextEmoji ? Text.PlainText : Text.RichText
                                clip: true
                            }
                        }
                        Label {
                            visible: root.section === "status" || root.section === "calls"
                            text: root.section === "calls" ? root.callTime(modelData.timestamp)
                                  : RowTime.clock(new Date(modelData.timestamp || 0))
                            color: Theme.textMuted
                            font.pixelSize: 11
                        }
                        // When the newest post came and how many are unread,
                        // drawn as a chat row draws them.
                        ColumnLayout {
                            visible: root.section === "channels" && Number(modelData.last_message_at || 0) > 0
                            Layout.alignment: Qt.AlignTop | Qt.AlignRight
                            Layout.topMargin: 2
                            spacing: 6
                            readonly property int unread: Number(modelData.unread_count || 0)
                            Label {
                                objectName: "channelRowTime"
                                Layout.alignment: Qt.AlignRight
                                text: RowTime.label(modelData.last_message_at)
                                color: parent.unread > 0 ? Theme.primary : Theme.textMuted
                                font.pixelSize: 12
                                font.weight: parent.unread > 0 ? Font.DemiBold : Font.Normal
                            }
                            Rectangle {
                                objectName: "channelUnreadBadge"
                                visible: parent.unread > 0
                                Layout.alignment: Qt.AlignRight
                                Layout.preferredWidth: parent.unread > 99 ? 26 : 20
                                Layout.preferredHeight: 20
                                radius: height / 2
                                color: Theme.primary
                                Accessible.name: qsTr("%1 unread posts").arg(parent.unread)
                                Label {
                                    anchors.centerIn: parent
                                    text: parent.parent.unread > 99 ? "99+" : parent.parent.unread
                                    color: Theme.primaryText
                                    font.pixelSize: 11
                                    font.weight: Font.DemiBold
                                }
                            }
                        }
                        // A followed channel can be muted or left from its row,
                        // which is what the PWA offers on the channel itself.
                        ThemedToolButton {
                            objectName: "channelMuteButton"
                            visible: root.section === "channels"
                            Layout.preferredWidth: 36
                            Layout.preferredHeight: 36
                            iconSource: Qt.resolvedUrl("icons/mute.svg")
                            iconSize: 17
                            iconTint: modelData.muted ? Theme.primary : Theme.icon
                            Accessible.name: modelData.muted ? qsTr("Unmute channel") : qsTr("Mute channel")
                            onClicked: backend.setChannelMuted(modelData.jid, !modelData.muted)
                            background: Rectangle { radius: 18; color: parent.hovered ? Theme.hoverRow : "transparent" }
                            ToolTip.visible: hovered
                            ToolTip.text: Accessible.name
                        }
                        AbstractButton {
                            id: leaveChannel
                            objectName: "channelLeaveButton"
                            visible: root.section === "channels"
                            implicitWidth: leaveLabel.implicitWidth + 28
                            implicitHeight: 32
                            Accessible.name: qsTr("Leave %1").arg(modelData.name || "")
                            onClicked: backend.setChannelFollowed(modelData.jid, false)
                            background: Rectangle {
                                radius: 16
                                color: leaveChannel.hovered ? Theme.hoverRow : "transparent"
                                border.width: 1
                                border.color: Theme.border
                            }
                            contentItem: Label {
                                id: leaveLabel
                                text: qsTr("Leave")
                                color: Theme.danger
                                font.pixelSize: 13
                                horizontalAlignment: Text.AlignHCenter
                                verticalAlignment: Text.AlignVCenter
                            }
                        }
                    }
                    onClicked: {
                        if (root.section === "status" && modelData.media_path)
                            backend.openFile(modelData.media_path)
                        else if (root.section === "communities") communityDetails.showFor(modelData.jid)
                        // A followed channel exists to be read. Clicking its
                        // row used to do nothing at all.
                        else if (root.section === "channels")
                            root.channelRequested(String(modelData.jid || ""), String(modelData.name || ""))
                    }
                }

                Label {
                    anchors.centerIn: parent
                    visible: featureList.count === 0
                    width: parent.width - 48
                    text: root.searchText.trim() ? qsTr("No matching results") : root.section === "calls" ? qsTr("No call history synced yet") : qsTr("Nothing here yet")
                    color: Theme.textMuted
                    horizontalAlignment: Text.AlignHCenter
                }
            }

            ScrollView {
                visible: root.section === "profile"
                Layout.fillWidth: true
                Layout.fillHeight: true
                contentWidth: availableWidth
                ScrollBar.vertical: OverlayScrollBar {}
                ColumnLayout {
                    width: parent.width
                    spacing: 4
                    Item { Layout.preferredHeight: 18 }
                    Avatar {
                        Layout.alignment: Qt.AlignHCenter
                        Layout.preferredWidth: 116
                        Layout.preferredHeight: 116
                        diameter: 116
                        title: backend.status.user_name || backend.profile
                    }
                    Label {
                        Layout.alignment: Qt.AlignHCenter
                        text: backend.status.user_name || backend.profile
                        color: Theme.text
                        font.pixelSize: 21
                        font.weight: Font.Medium
                    }
                    Label {
                        Layout.alignment: Qt.AlignHCenter
                        text: root.jidLabel(backend.status.user_jid)
                        color: Theme.textMuted
                        font.pixelSize: 13
                    }
                    Item { Layout.preferredHeight: 18 }
                    Repeater {
                        model: [
                            {title: qsTr("Account"), subtitle: qsTr("Security and linked-device identity")},
                            {title: qsTr("Privacy"), subtitle: qsTr("Contacts and blocked messages")},
                            {title: qsTr("Chats"), subtitle: qsTr("Theme, wallpaper and history")},
                            {title: qsTr("Notifications"), subtitle: qsTr("Messages, groups and calls")}
                        ]
                        ItemDelegate {
                            required property var modelData
                            Layout.fillWidth: true
                            Layout.preferredHeight: 72
                            leftPadding: 22
                            rightPadding: 22
                            background: Rectangle { color: parent.hovered ? Theme.hoverRow : Theme.surface }
                            contentItem: Column {
                                spacing: 3
                                Label { text: modelData.title; color: Theme.text; font.pixelSize: 15 }
                                Label { text: modelData.subtitle; color: Theme.textMuted; font.pixelSize: 12 }
                            }
                        }
                    }
                }
            }
        }
    }

    Rectangle {
        Layout.fillWidth: true
        Layout.fillHeight: true
        visible: !root.narrow
        color: Theme.emptyBackground
        Column {
            anchors.centerIn: parent
            width: Math.min(520, parent.width - 80)
            spacing: 14
            Rectangle {
                anchors.horizontalCenter: parent.horizontalCenter
                width: 86
                height: 86
                radius: 43
                color: Theme.surfaceMuted
                TintedIcon {
                    objectName: "featureSectionEmptyIcon"
                    anchors.centerIn: parent
                    width: 42
                    height: 42
                    source: root.emptyIcon === "" ? "" : root.emptyIcon + ".svg"
                    tint: Theme.icon
                }
            }
            Label {
                width: parent.width
                text: root.emptyTitle
                color: Theme.text
                font.pixelSize: 28
                font.weight: Font.Light
                horizontalAlignment: Text.AlignHCenter
            }
            Label {
                width: parent.width
                text: root.emptyDescription
                color: Theme.textMuted
                font.pixelSize: 14
                wrapMode: Text.Wrap
                horizontalAlignment: Text.AlignHCenter
                lineHeight: 1.35
            }
        }
    }


    WhatsAppMenuPopup {
        id: sectionAddMenu
        objectName: "featureSectionAddMenu"
        parent: Overlay.overlay
        width: 240
        anchorItem: sectionAddButton

        WhatsAppMenuItem {
            objectName: "newChannelItem"
            text: qsTr("New channel")
            iconSource: Qt.resolvedUrl("icons/channels.svg")
            onClicked: {
                sectionAddMenu.close()
                root.createChannelRequested()
            }
        }
        WhatsAppMenuItem {
            objectName: "followChannelItem"
            text: qsTr("Follow with a link")
            iconSource: Qt.resolvedUrl("icons/link.svg")
            onClicked: {
                sectionAddMenu.close()
                root.followChannelRequested()
            }
        }
    }
}
