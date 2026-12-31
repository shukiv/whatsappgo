import QtQuick

// The round green button beside the composer on a phone, as in WhatsApp's
// app. With something written it sends it. With nothing written it records:
// held, it records until the finger lifts, which sends; sliding left throws
// the recording away, and sliding up onto the lock keeps it going with the
// finger off. A tap starts a locked recording at once, as WhatsApp 2.26 does.
//
// It only reports the gesture; the window records. Nothing is sent unless a
// finger that held the button lifts from it: a touch the system takes away
// (a dialog, the notification shade) throws the recording away.
Item {
    id: root

    property bool hasText: false
    // A message being edited: the button saves it, with a check.
    property bool editing: false
    // How far the finger must go, in pixels, to throw away or to lock.
    property real cancelDistance: 120
    property real lockDistance: 90
    // A press shorter than this is a tap.
    property int tapMilliseconds: 400

    // "holding" while a finger records with it, otherwise "".
    property string gesture: ""
    readonly property bool holding: gesture === "holding"
    // How far the finger has moved left and up, as negative numbers.
    property real dragX: 0
    property real dragY: 0

    signal sendTextRequested()
    signal recordStarted()
    signal recordLocked()
    signal recordCanceled()
    signal recordReleased()

    property real pressX: 0
    property real pressY: 0
    property real pressedAt: 0
    property bool pressedWithText: false

    implicitWidth: 52
    implicitHeight: 52

    function finish(how) {
        gesture = ""
        dragX = 0
        dragY = 0
        if (how === "cancel")
            recordCanceled()
        else if (how === "lock")
            recordLocked()
        else
            recordReleased()
    }

    // A call, the permission question or another app coming up takes the
    // finger away without a release: the recording is thrown away.
    Connections {
        target: Qt.application
        function onStateChanged() {
            if (Qt.application.state !== Qt.ApplicationActive && root.holding)
                root.finish("cancel")
        }
    }

    Accessible.role: Accessible.Button
    Accessible.name: editing ? qsTr("Save edit") : hasText ? qsTr("Send message") : qsTr("Record voice message")
    Accessible.description: hasText ? "" : qsTr("Hold to record, release to send. A tap starts a recording that keeps going.")
    Accessible.onPressAction: {
        if (root.hasText) {
            root.sendTextRequested()
        } else if (!root.holding) {
            root.recordStarted()
            root.recordLocked()
        }
    }

    // The lock above the button while it is held. The finger slides up onto
    // it to let go without sending.
    Rectangle {
        objectName: "voiceLockPill"
        visible: root.holding
        width: 44
        height: 104
        radius: width / 2
        color: Theme.dark ? "#20272B" : Theme.composer
        border.width: Theme.dark ? 0 : 1
        border.color: Theme.border
        anchors.horizontalCenter: parent.horizontalCenter
        // Sits well above the grown button and rises with the finger.
        y: -height - 40 + Math.max(-root.lockDistance, root.dragY) / 3
        TintedIcon {
            anchors.horizontalCenter: parent.horizontalCenter
            y: 14
            width: 24
            height: 24
            source: Qt.resolvedUrl("icons/lock.svg")
            tint: -root.dragY > root.lockDistance * 0.6 ? Theme.brand : Theme.text
        }
        TintedIcon {
            anchors.horizontalCenter: parent.horizontalCenter
            y: 62
            width: 20
            height: 20
            rotation: 180
            source: Qt.resolvedUrl("icons/chevron-down.svg")
            tint: Theme.textMuted
        }
    }

    Rectangle {
        id: disc
        anchors.fill: parent
        radius: width / 2
        color: Theme.dark ? "#21C063" : "#1DAA61"
        // Grows under the finger while it records, as WhatsApp's does.
        scale: root.holding ? 1.6 : (area.pressed ? 0.94 : 1)
        Behavior on scale { NumberAnimation { duration: 120 } }
        TintedIcon {
            anchors.centerIn: parent
            width: 26
            height: 26
            source: root.editing ? Qt.resolvedUrl("icons/check.svg")
                : root.hasText ? Qt.resolvedUrl("icons/send.svg") : Qt.resolvedUrl("icons/mic.svg")
            tint: Theme.dark ? "#0B141A" : "#FFFFFF"
        }
    }

    MouseArea {
        id: area
        objectName: "voiceHoldArea"
        anchors.fill: parent
        // A list or a swipe under the composer must not take the finger away
        // while it records.
        preventStealing: true
        onPressed: mouse => {
            root.pressX = mouse.x
            root.pressY = mouse.y
            root.dragX = 0
            root.dragY = 0
            root.pressedWithText = root.hasText
            if (root.pressedWithText)
                return
            root.pressedAt = Date.now()
            root.gesture = "holding"
            root.recordStarted()
        }
        onPositionChanged: mouse => {
            if (!root.holding)
                return
            root.dragX = Math.min(0, mouse.x - root.pressX)
            root.dragY = Math.min(0, mouse.y - root.pressY)
            if (-root.dragX > root.cancelDistance)
                root.finish("cancel")
            else if (-root.dragY > root.lockDistance)
                root.finish("lock")
        }
        onReleased: mouse => {
            if (root.pressedWithText) {
                root.pressedWithText = false
                if (area.containsMouse)
                    root.sendTextRequested()
                return
            }
            if (!root.holding)
                return
            root.finish(Date.now() - root.pressedAt < root.tapMilliseconds ? "lock" : "send")
        }
        onCanceled: {
            root.pressedWithText = false
            if (root.holding)
                root.finish("cancel")
        }
    }
}
