import QtQuick
import QtQuick.Controls
import QtQuick.Layouts

// Who wrote a message in a group, on a phone: the sheet WhatsApp's app opens
// from the writer's picture or name beside a bubble. Their picture, their
// saved name or number, the name they gave themselves, then Message, Call,
// Video and Save, and Info. Calls are not made from a linked device, so
// those two are shown but off, as in contact info.
Popup {
    id: root

    property string jid: ""
    property string savedName: ""
    property string ownName: ""
    property string phone: ""
    property string picture: ""

    signal messageRequested(string jid, string name)
    signal infoRequested(string jid, string name)
    signal saveRequested(string phone, string name)

    readonly property string title: savedName || phone || (ownName ? "~\u00a0" + ownName : "")
    readonly property string subtitle: savedName ? phone : (phone && ownName ? "~\u00a0" + ownName : "")
    readonly property string chatName: savedName || ownName || phone

    function show(details) {
        jid = String(details.jid || "")
        savedName = String(details.savedName || "")
        ownName = String(details.ownName || "")
        phone = String(details.phone || "")
        picture = String(details.picture || "")
        if (jid !== "")
            open()
    }

    objectName: "senderSheet"
    parent: Overlay.overlay
    modal: true
    dim: true
    focus: true
    closePolicy: Popup.CloseOnEscape | Popup.CloseOnPressOutside
    width: parent ? parent.width : 360
    x: 0
    y: parent ? parent.height - height : 0
    padding: 0
    topPadding: 8
    bottomPadding: 16

    background: Rectangle {
        color: Theme.surfaceRaised
        radius: 20
        // The bottom of a sheet meets the screen's edge square.
        Rectangle {
            anchors.left: parent.left
            anchors.right: parent.right
            anchors.bottom: parent.bottom
            height: parent.radius
            color: parent.color
        }
    }

    component Tile: AbstractButton {
        id: tile
        property string iconName: ""
        // Equal shares of the row, whatever their words.
        Layout.fillWidth: true
        Layout.preferredWidth: 1
        implicitHeight: 72
        Accessible.name: text
        opacity: enabled ? 1 : 0.45
        background: Rectangle {
            radius: 14
            color: tile.down ? Theme.pressedRow : "transparent"
            border.width: 1
            border.color: Theme.border
        }
        contentItem: Column {
            spacing: 6
            topPadding: 12
            TintedIcon {
                anchors.horizontalCenter: parent.horizontalCenter
                width: 22
                height: 22
                source: Qt.resolvedUrl("icons/" + tile.iconName + ".svg")
                tint: Theme.primary
            }
            Label {
                anchors.horizontalCenter: parent.horizontalCenter
                text: tile.text
                color: Theme.text
                font.pixelSize: 13
            }
        }
    }

    contentItem: ColumnLayout {
        spacing: 0
        Rectangle {
            Layout.alignment: Qt.AlignHCenter
            width: 32
            height: 4
            radius: 2
            color: Theme.textMuted
            opacity: 0.6
        }
        Avatar {
            objectName: "senderSheetPicture"
            Layout.alignment: Qt.AlignHCenter
            Layout.topMargin: 16
            diameter: 96
            jid: root.jid
            title: root.title
            source: Theme.fileUrl(root.picture)
        }
        Label {
            objectName: "senderSheetTitle"
            Layout.fillWidth: true
            Layout.topMargin: 12
            Layout.leftMargin: 20
            Layout.rightMargin: 20
            text: root.title
            textFormat: Text.PlainText
            horizontalAlignment: Text.AlignHCenter
            color: Theme.text
            font.pixelSize: 20
            elide: Text.ElideRight
        }
        Label {
            objectName: "senderSheetSubtitle"
            Layout.fillWidth: true
            Layout.leftMargin: 20
            Layout.rightMargin: 20
            visible: text !== ""
            text: root.subtitle
            textFormat: Text.PlainText
            horizontalAlignment: Text.AlignHCenter
            color: Theme.textMuted
            font.pixelSize: 15
            elide: Text.ElideRight
        }
        RowLayout {
            Layout.fillWidth: true
            Layout.topMargin: 16
            Layout.leftMargin: 16
            Layout.rightMargin: 16
            spacing: 10
            Tile {
                objectName: "senderSheetMessage"
                text: qsTr("Message")
                iconName: "chats"
                onClicked: {
                    root.close()
                    root.messageRequested(root.jid, root.chatName)
                }
            }
            Tile {
                objectName: "senderSheetCall"
                text: qsTr("Call")
                iconName: "phone"
                enabled: false
            }
            Tile {
                text: qsTr("Video")
                iconName: "video"
                enabled: false
            }
            Tile {
                objectName: "senderSheetSave"
                text: qsTr("Save")
                iconName: "user-add"
                // Only for someone not saved yet, and only with a number to save.
                visible: root.savedName === ""
                enabled: /[0-9]/.test(root.phone)
                onClicked: {
                    root.close()
                    root.saveRequested(root.phone, root.ownName)
                }
            }
        }
        AbstractButton {
            objectName: "senderSheetInfo"
            Layout.fillWidth: true
            Layout.topMargin: 8
            implicitHeight: 52
            text: qsTr("Info")
            Accessible.name: text
            onClicked: {
                root.close()
                root.infoRequested(root.jid, root.chatName)
            }
            background: Rectangle {
                color: parent.down ? Theme.pressedRow : "transparent"
            }
            contentItem: Item {
                TintedIcon {
                    x: 20
                    anchors.verticalCenter: parent.verticalCenter
                    width: 22
                    height: 22
                    source: Qt.resolvedUrl("icons/info.svg")
                    tint: Theme.icon
                }
                Label {
                    x: 60
                    anchors.verticalCenter: parent.verticalCenter
                    text: qsTr("Info")
                    color: Theme.text
                    font.pixelSize: 16
                }
            }
        }
    }
}
