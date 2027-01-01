import QtQuick
import QtQuick.Controls

// What the composer shows while a finger holds the record button on a
// phone, as in WhatsApp's app: a blinking red dot, the time, and "Slide to
// cancel", which follows the finger. Thrown away, the mic drops into a bin.
Rectangle {
    id: root

    property bool holding: false
    property real elapsed: 0
    // How far the finger has moved left (negative), and how far it must go.
    property real dragX: 0
    property real cancelDistance: 120
    property bool discarding: false

    function discard() {
        discarding = true
        discardAnimation.restart()
    }

    objectName: "voiceHoldStrip"
    visible: holding || discarding
    color: Theme.dark ? "#20272B" : Theme.composer

    Rectangle {
        id: dot
        visible: root.holding
        x: 18
        anchors.verticalCenter: parent.verticalCenter
        width: 10
        height: 10
        radius: 5
        color: Theme.danger
        SequentialAnimation on opacity {
            running: root.holding
            loops: Animation.Infinite
            NumberAnimation { from: 1; to: 0.15; duration: 500 }
            NumberAnimation { from: 0.15; to: 1; duration: 500 }
        }
    }

    Label {
        objectName: "voiceHoldTime"
        visible: root.holding
        x: 36
        anchors.verticalCenter: parent.verticalCenter
        text: {
            const seconds = Math.floor(Math.max(0, root.elapsed) / 1000)
            return Math.floor(seconds / 60) + ":" + String(seconds % 60).padStart(2, "0")
        }
        color: Theme.text
        font.pixelSize: 20
    }

    Row {
        visible: root.holding
        spacing: 6
        anchors.verticalCenter: parent.verticalCenter
        x: Math.max(96, root.width - width - 24) + root.dragX
        opacity: 1 - Math.min(0.8, -root.dragX / root.cancelDistance)
        TintedIcon {
            anchors.verticalCenter: parent.verticalCenter
            width: 18
            height: 18
            rotation: 90
            source: Qt.resolvedUrl("icons/chevron-down.svg")
            tint: Theme.textMuted
        }
        Label {
            anchors.verticalCenter: parent.verticalCenter
            text: qsTr("Slide to cancel")
            color: Theme.textMuted
            font.pixelSize: 16
        }
    }

    // The bin rises, the red mic drops into it, and both go.
    TintedIcon {
        id: bin
        visible: root.discarding
        x: 18
        y: root.height
        width: 26
        height: 26
        source: Qt.resolvedUrl("icons/delete.svg")
        tint: Theme.textMuted
    }
    TintedIcon {
        id: droppingMic
        visible: root.discarding
        x: 18
        y: (root.height - height) / 2
        width: 26
        height: 26
        source: Qt.resolvedUrl("icons/mic.svg")
        tint: Theme.danger
    }
    SequentialAnimation {
        id: discardAnimation
        ParallelAnimation {
            NumberAnimation { target: droppingMic; property: "y"; from: (root.height - 26) / 2; to: -30; duration: 220; easing.type: Easing.OutQuad }
            NumberAnimation { target: bin; property: "y"; from: root.height; to: (root.height - 26) / 2; duration: 220 }
        }
        NumberAnimation { target: droppingMic; property: "y"; to: (root.height - 26) / 2; duration: 260; easing.type: Easing.InQuad }
        PropertyAction { target: droppingMic; property: "opacity"; value: 0 }
        NumberAnimation { target: bin; property: "y"; to: root.height; duration: 200 }
        PropertyAction { target: droppingMic; property: "opacity"; value: 1 }
        PropertyAction { target: root; property: "discarding"; value: false }
    }
}
