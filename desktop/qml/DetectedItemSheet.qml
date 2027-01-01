import QtQuick
import QtQuick.Controls

// What can be done with a link, a phone number or an email address in a
// message. On a phone it is a sheet from the bottom, as in WhatsApp's app;
// on a desktop a small menu where the pointer is, as WhatsApp Web shows for a
// number.
Popup {
    id: root

    property bool touchFirst: Qt.platform.os === "android" || Qt.platform.os === "ios"
    // "link", "phone" or "email"; value is what the message shows, href what
    // it points to.
    property string kind: ""
    property string value: ""
    property string href: ""
    property real desktopX: 0
    property real desktopY: 0

    function show(itemKind, itemValue, itemHref, pointerX, pointerY) {
        kind = itemKind
        value = itemValue
        href = itemHref
        if (!touchFirst) {
            desktopX = Math.max(8, Math.min(parent.width - width - 8, pointerX))
            desktopY = Math.max(8, Math.min(parent.height - implicitHeight - 8, pointerY))
        }
        open()
    }

    // In the order of WhatsApp's app: a link's copy comes first.
    readonly property var actions: kind === "link"
        ? [{ name: qsTr("Copy link"), icon: "copy", action: "copy" },
           { name: qsTr("Open link"), icon: "link", action: "open" }]
        : kind === "email"
        ? [{ name: qsTr("Open with email"), icon: "link", action: "open" },
           { name: qsTr("Copy"), icon: "copy", action: "copy" }]
        : [{ name: qsTr("Chat with %1").arg(value), icon: "chats", action: "chat" },
           { name: qsTr("Copy phone number"), icon: "copy", action: "copy" }]

    function run(action) {
        close()
        if (action === "open")
            backend.openExternally(href)
        else if (action === "copy")
            backend.copyText(value)
        else if (action === "chat")
            backend.startChat(href.replace(/^tel:/, ""))
    }

    objectName: "detectedItemSheet"
    parent: Overlay.overlay
    modal: true
    dim: touchFirst
    focus: true
    closePolicy: Popup.CloseOnEscape | Popup.CloseOnPressOutside
    width: touchFirst ? parent.width : 280
    x: touchFirst ? 0 : desktopX
    y: touchFirst ? parent.height - height : desktopY
    padding: 0
    topPadding: touchFirst ? 8 : 6
    bottomPadding: touchFirst ? 16 : 6

    background: Rectangle {
        color: Theme.surfaceRaised
        radius: root.touchFirst ? 20 : 8
        border.width: root.touchFirst ? 0 : 1
        border.color: Theme.border
        // The bottom of a sheet meets the screen's edge square.
        Rectangle {
            visible: root.touchFirst
            anchors.left: parent.left
            anchors.right: parent.right
            anchors.bottom: parent.bottom
            height: parent.radius
            color: parent.color
        }
    }

    contentItem: Column {
        spacing: 0
        Rectangle {
            visible: root.touchFirst
            anchors.horizontalCenter: parent.horizontalCenter
            width: 32
            height: 4
            radius: 2
            color: Theme.textMuted
            opacity: 0.6
        }
        Item { visible: root.touchFirst; width: 1; height: 12 }
        Label {
            objectName: "detectedItemTitle"
            width: parent.width
            leftPadding: 20
            rightPadding: 20
            bottomPadding: 8
            text: root.value
            color: root.touchFirst ? Theme.text : Theme.textMuted
            font.pixelSize: root.touchFirst ? 16 : 13
            font.weight: root.touchFirst ? Font.Medium : Font.Normal
            elide: Text.ElideMiddle
            // A number or an address reads left to right in any language.
            horizontalAlignment: Text.AlignLeft
            LayoutMirroring.enabled: false
        }
        Repeater {
            model: root.actions
            delegate: AbstractButton {
                required property var modelData
                objectName: "detectedItemAction-" + modelData.action
                width: parent ? parent.width : 0
                height: root.touchFirst ? 52 : 40
                Accessible.name: modelData.name
                onClicked: root.run(modelData.action)
                background: Rectangle {
                    color: parent.down ? Theme.pressedRow : parent.hovered ? Theme.hoverRow : "transparent"
                }
                contentItem: Item {
                    TintedIcon {
                        x: 20
                        anchors.verticalCenter: parent.verticalCenter
                        width: 22
                        height: 22
                        source: Qt.resolvedUrl("icons/" + modelData.icon + ".svg")
                        tint: Theme.icon
                    }
                    Label {
                        x: 60
                        width: parent.width - 80
                        anchors.verticalCenter: parent.verticalCenter
                        text: modelData.name
                        color: Theme.text
                        font.pixelSize: root.touchFirst ? 16 : 14
                        elide: Text.ElideRight
                    }
                }
            }
        }
    }
}
