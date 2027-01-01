import QtQuick
import QtQuick.Controls
import org.whatsappgo

// WhatsApp Web's start page: what the right side shows with no chat open,
// and beside Settings. A card, and under it round buttons for what can be
// started from here. Web's own card advertises a feature of the day and it
// has more buttons; these are the ones this app has.
Rectangle {
    id: root
    objectName: "startPage"
    color: Theme.startPane
    clip: true

    signal newChatRequested()
    signal newGroupRequested()

    Column {
        anchors.horizontalCenter: parent.horizontalCenter
        // Web's card starts about a quarter of the way down the pane.
        y: Math.max(24, Math.round(root.height * 0.26))
        spacing: 32

        Rectangle {
            objectName: "startCard"
            width: Math.min(352, root.width - 48)
            height: cardColumn.implicitHeight + 64
            radius: 24
            color: Theme.startCard

            Column {
                id: cardColumn
                anchors.centerIn: parent
                width: parent.width - 64
                spacing: 14

                TintedIcon {
                    anchors.horizontalCenter: parent.horizontalCenter
                    width: 76
                    height: 76
                    source: Qt.resolvedUrl("icons/new-chat.svg")
                    tint: Theme.primary
                    Accessible.ignored: true
                }
                Label {
                    objectName: "startTitle"
                    width: parent.width
                    text: qsTr("WhatsAppGo for %1").arg(Theme.platformName)
                    color: Theme.text
                    font.pixelSize: 22
                    font.weight: Font.Normal
                    wrapMode: Text.Wrap
                    horizontalAlignment: Text.AlignHCenter
                }
                Label {
                    width: parent.width
                    text: qsTr("Send and receive messages without keeping your phone online. Your history is stored locally on %1.").arg(Theme.thisDevice)
                    color: Theme.textMuted
                    font.pixelSize: 14
                    wrapMode: Text.Wrap
                    horizontalAlignment: Text.AlignHCenter
                    lineHeight: 1.35
                }
                Label {
                    anchors.horizontalCenter: parent.horizontalCenter
                    text: qsTr("End-to-end encrypted")
                    color: Theme.textMuted
                    font.pixelSize: 12
                }
            }
        }

        Row {
            objectName: "startActions"
            anchors.horizontalCenter: parent.horizontalCenter
            // Web: 60 px buttons on about 122 px centres.
            spacing: 62

            Repeater {
                model: [
                    { key: "newChat", label: qsTr("New chat"), icon: "icons/new-chat.svg" },
                    { key: "newGroup", label: qsTr("New group"), icon: "icons/group-add.svg" }
                ]
                delegate: Column {
                    id: action
                    required property var modelData
                    spacing: 16

                    AbstractButton {
                        objectName: "startAction_" + action.modelData.key
                        anchors.horizontalCenter: parent.horizontalCenter
                        width: 60
                        height: 60
                        Accessible.name: action.modelData.label
                        onClicked: action.modelData.key === "newChat" ? root.newChatRequested() : root.newGroupRequested()
                        background: Rectangle {
                            anchors.centerIn: parent
                            width: 56
                            height: 56
                            radius: width / 2
                            color: parent.hovered ? Theme.hoverRow : Theme.startAction
                        }
                        contentItem: Item {
                            TintedIcon {
                                anchors.centerIn: parent
                                width: 24
                                height: 24
                                source: Qt.resolvedUrl(action.modelData.icon)
                                tint: Theme.text
                            }
                        }
                    }
                    Label {
                        anchors.horizontalCenter: parent.horizontalCenter
                        text: action.modelData.label
                        color: Theme.text
                        font.pixelSize: 12
                    }
                }
            }
        }
    }
}
