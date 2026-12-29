import QtQuick
import QtQuick.Controls
import QtQuick.Layouts
import org.whatsappgo

RowLayout {
    id: root
    property var groups: []
    property string ownName: qsTr("My status")
    property url ownAvatar
    // One pane only: the list fills the page and the empty side goes.
    property bool narrow: false
    signal groupRequested(int index)
    signal avatarRequested(string jid)
    signal textStatusRequested()
    signal photoStatusRequested()
    signal statusPrivacyRequested()
    signal channelsRequested()
    spacing: 0

    function relativeTime(milliseconds) {
        const date = new Date(Number(milliseconds || 0))
        const today = new Date()
        const sameDay = date.getFullYear() === today.getFullYear()
            && date.getMonth() === today.getMonth() && date.getDate() === today.getDate()
        const time = Qt.formatTime(date, "HH:mm")
        return sameDay ? qsTr("Today at %1").arg(time) : qsTr("Yesterday at %1").arg(time)
    }

    Rectangle {
        Layout.preferredWidth: root.narrow ? -1 : Math.max(420, Math.min(560, root.width * 0.34))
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
                Layout.leftMargin: 24
                Layout.rightMargin: 16

                Label {
                    Layout.fillWidth: true
                    text: root.narrow ? qsTr("Updates") : qsTr("Status")
                    color: Theme.text
                    font.pixelSize: 22
                    font.weight: Font.DemiBold
                }
                ThemedToolButton {
                    id: statusMenuButton
                    objectName: "statusMenuButton"
                    Layout.preferredWidth: 44
                    Layout.preferredHeight: 44
                    iconSource: Qt.resolvedUrl("icons/menu.svg")
                    Accessible.name: qsTr("Status menu")
                    onClicked: statusMenu.toggleUnder(statusMenuButton)
                    background: Rectangle { radius: 22; color: parent.hovered ? Theme.hoverRow : "transparent" }
                }
                ThemedToolButton {
                    id: addStatusButton
                    objectName: "addStatusButton"
                    Layout.preferredWidth: 44
                    Layout.preferredHeight: 44
                    Accessible.name: qsTr("Add status update")
                    onClicked: addStatusMenu.toggleUnder(addStatusButton)
                    contentItem: Label {
                        text: "+"
                        color: Theme.text
                        font.pixelSize: 27
                        horizontalAlignment: Text.AlignHCenter
                        verticalAlignment: Text.AlignVCenter
                    }
                    background: Rectangle { radius: 22; color: parent.hovered ? Theme.hoverRow : "transparent" }
                }
            }

            // On a phone, status and channels share the Updates tab.
            Row {
                visible: root.narrow
                Layout.leftMargin: 24
                Layout.bottomMargin: 8
                spacing: 8
                ChatFilterChip {
                    objectName: "updatesStatusChip"
                    text: qsTr("Status")
                    selected: true
                }
                ChatFilterChip {
                    objectName: "updatesChannelsChip"
                    text: qsTr("Channels")
                    onClicked: root.channelsRequested()
                }
            }

            ItemDelegate {
                Layout.fillWidth: true
                Layout.preferredHeight: 86
                leftPadding: 24
                rightPadding: 20
                background: Rectangle { color: parent.hovered ? Theme.hoverRow : Theme.surface }
                contentItem: RowLayout {
                    spacing: 14
                    Item {
                        Layout.preferredWidth: 56
                        Layout.preferredHeight: 56
                        Avatar {
                            anchors.fill: parent
                            diameter: 56
                            title: root.ownName
                            source: root.ownAvatar
                            fallbackIdentity: !root.ownAvatar
                        }
                        Rectangle {
                            anchors.right: parent.right
                            anchors.bottom: parent.bottom
                            width: 22
                            height: 22
                            radius: 11
                            color: Theme.primary
                            border.color: Theme.surface
                            border.width: 2
                            Label {
                                anchors.centerIn: parent
                                text: "+"
                                color: Theme.primaryText
                                font.pixelSize: 17
                                font.weight: Font.Bold
                            }
                        }
                    }
                    ColumnLayout {
                        Layout.fillWidth: true
                        spacing: 2
                        Label {
                            Layout.fillWidth: true
                            text: qsTr("My status")
                            color: Theme.text
                            font.pixelSize: 16
                            font.weight: Font.Medium
                        }
                        Label {
                            Layout.fillWidth: true
                            text: Qt.platform.os === "android" || Qt.platform.os === "ios"
                                ? qsTr("Tap to add a status update") : qsTr("Click to add a status update")
                            color: Theme.textMuted
                            font.pixelSize: 14
                            elide: Text.ElideRight
                        }
                    }
                }
            }

            Label {
                Layout.fillWidth: true
                Layout.leftMargin: 24
                Layout.topMargin: 24
                Layout.bottomMargin: 12
                text: qsTr("RECENT")
                color: Theme.textMuted
                font.pixelSize: 12
                font.weight: Font.Medium
            }

            ListView {
                id: statusGroupList
                objectName: "statusGroupList"
                Layout.fillWidth: true
                Layout.fillHeight: true
                model: root.groups
                clip: true
                reuseItems: true
                boundsBehavior: Flickable.StopAtBounds
                ScrollBar.vertical: OverlayScrollBar {}

                delegate: ItemDelegate {
                    required property var modelData
                    required property int index
                    width: ListView.view.width
                    height: 90
                    leftPadding: 24
                    rightPadding: 20
                    background: Rectangle {
                        color: parent.hovered ? Theme.hoverRow : Theme.surface
                    }
                    contentItem: RowLayout {
                        spacing: 14
                        StatusAvatar {
                            Layout.preferredWidth: 60
                            Layout.preferredHeight: 60
                            diameter: 60
                            title: modelData.sender_name || "?"
                            source: Theme.fileUrl(modelData.avatar_path)
                            itemCount: modelData.items ? modelData.items.length : 1
                        }
                        ColumnLayout {
                            Layout.fillWidth: true
                            Layout.minimumWidth: 0
                            spacing: 3
                            Label {
                                Layout.fillWidth: true
                                text: modelData.sender_name || qsTr("Unknown contact")
                                color: Theme.text
                                font.pixelSize: 16
                                font.weight: Font.Medium
                                elide: Text.ElideRight
                            }
                            Label {
                                Layout.fillWidth: true
                                text: root.relativeTime(modelData.latest_at)
                                color: Theme.textMuted
                                font.pixelSize: 14
                                elide: Text.ElideRight
                            }
                        }
                    }
                    onClicked: root.groupRequested(index)
                    Component.onCompleted: {
                        if (!modelData.avatar_path && modelData.sender_jid)
                            root.avatarRequested(modelData.sender_jid)
                    }
                }

                Label {
                    anchors.centerIn: parent
                    visible: statusGroupList.count === 0
                    text: qsTr("No recent status updates")
                    color: Theme.textMuted
                    font.pixelSize: 14
                }
            }
        }
    }

    Rectangle {
        Layout.fillWidth: true
        Layout.fillHeight: true
        visible: !root.narrow
        color: Theme.emptyBackground

        ColumnLayout {
            anchors.centerIn: parent
            width: Math.min(parent.width - 64, 520)
            spacing: 14
            Label {
                Layout.alignment: Qt.AlignHCenter
                text: "◎"
                color: Theme.icon
                font.pixelSize: 60
            }
            Label {
                Layout.fillWidth: true
                text: qsTr("Share status updates")
                color: Theme.text
                font.pixelSize: 29
                horizontalAlignment: Text.AlignHCenter
            }
            Label {
                Layout.fillWidth: true
                text: qsTr("Share photos, videos and text that disappear after 24 hours.")
                color: Theme.textMuted
                font.pixelSize: 15
                wrapMode: Text.Wrap
                horizontalAlignment: Text.AlignHCenter
            }
        }
    }

    WhatsAppMenuPopup {
        id: statusMenu
        objectName: "statusMenu"
        parent: Overlay.overlay
        width: 220
        anchorItem: statusMenuButton

        WhatsAppMenuItem {
            objectName: "statusPrivacyItem"
            text: qsTr("Status privacy")
            iconSource: Qt.resolvedUrl("icons/block.svg")
            onClicked: {
                statusMenu.close()
                root.statusPrivacyRequested()
            }
        }
    }

    WhatsAppMenuPopup {
        id: addStatusMenu
        objectName: "addStatusMenu"
        parent: Overlay.overlay
        width: 220
        anchorItem: addStatusButton

        WhatsAppMenuItem {
            objectName: "addPhotoStatusItem"
            text: qsTr("Photos and videos")
            iconSource: Qt.resolvedUrl("icons/gallery.svg")
            onClicked: {
                addStatusMenu.close()
                root.photoStatusRequested()
            }
        }
        WhatsAppMenuItem {
            objectName: "addTextStatusItem"
            text: qsTr("Text")
            iconSource: Qt.resolvedUrl("icons/edit.svg")
            onClicked: {
                addStatusMenu.close()
                root.textStatusRequested()
            }
        }
    }
}
