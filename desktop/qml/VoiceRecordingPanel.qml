import QtQuick
import QtQuick.Controls

// A locked voice recording on a phone, as in WhatsApp's app: the time and a
// live waveform above, and below a red bin that throws it away, Pause or
// Continue, and a green Send. Paused, the waveform shows the whole recording
// and its length.
Rectangle {
    id: root

    // The VoiceRecorder: elapsed, levels, paused and canPause are read here.
    property var recorder: null
    readonly property bool paused: Boolean(recorder && recorder.paused)
    readonly property real elapsed: recorder ? recorder.elapsed : 0
    readonly property var levels: recorder ? recorder.levels : []

    signal discardRequested()
    signal pauseRequested()
    signal resumeRequested()
    signal sendRequested()

    function clock(milliseconds) {
        const seconds = Math.floor(Math.max(0, milliseconds) / 1000)
        return Math.floor(seconds / 60) + ":" + String(seconds % 60).padStart(2, "0")
    }

    objectName: "voiceRecordingPanel"
    implicitHeight: 136
    radius: 26
    color: Theme.dark ? "#12181C" : Theme.composer
    border.width: Theme.dark ? 0 : 1
    border.color: Theme.border

    Label {
        objectName: "voiceRecordingTime"
        visible: !root.paused
        x: 20
        y: 8
        height: 56
        verticalAlignment: Text.AlignVCenter
        text: root.clock(root.elapsed)
        color: Theme.text
        font.pixelSize: 22
        Accessible.name: qsTr("Recording, %1").arg(text)
    }

    Canvas {
        id: wave
        x: root.paused ? 20 : root.width * 0.45
        y: 22
        width: root.paused ? root.width - 20 - 76 : root.width * 0.55 - 20
        height: 28
        onPaint: {
            const ctx = getContext("2d")
            ctx.reset()
            const step = 5
            const count = Math.max(1, Math.floor(width / step))
            const all = root.levels || []
            let shown = []
            if (root.paused) {
                // The whole recording, squeezed into the width.
                const buckets = Math.min(count, all.length)
                for (let i = 0; i < buckets; ++i) {
                    const from = Math.floor(i * all.length / buckets)
                    const to = Math.max(from + 1, Math.floor((i + 1) * all.length / buckets))
                    let loudest = 0
                    for (let j = from; j < to; ++j)
                        loudest = Math.max(loudest, all[j])
                    shown.push(loudest)
                }
            } else {
                // The newest on the right, older ones moving left.
                shown = all.slice(-count)
            }
            ctx.fillStyle = Theme.textMuted
            const start = root.paused ? 0 : width - shown.length * step
            for (let i = 0; i < shown.length; ++i) {
                const tall = Math.max(3, shown[i] * height)
                ctx.fillRect(start + i * step, (height - tall) / 2, 3, tall)
            }
        }
        Connections {
            target: root
            function onLevelsChanged() { wave.requestPaint() }
            function onPausedChanged() { wave.requestPaint() }
        }
        onWidthChanged: requestPaint()
    }

    Label {
        objectName: "voiceRecordingLength"
        visible: root.paused
        anchors.right: parent.right
        anchors.rightMargin: 20
        y: 8
        height: 56
        verticalAlignment: Text.AlignVCenter
        text: root.clock(root.elapsed)
        color: Theme.text
        font.pixelSize: 22
    }

    AbstractButton {
        id: discardButton
        objectName: "voiceDiscardButton"
        x: 12
        y: 72
        width: 52
        height: 52
        Accessible.name: qsTr("Delete recording")
        onClicked: root.discardRequested()
        background: Rectangle {
            radius: width / 2
            color: Theme.dark ? "#321622" : Qt.rgba(0.92, 0, 0.22, 0.10)
        }
        contentItem: Item {
            TintedIcon {
                anchors.centerIn: parent
                width: 26
                height: 26
                source: Qt.resolvedUrl("icons/delete.svg")
                tint: Theme.danger
            }
        }
    }

    AbstractButton {
        objectName: "voicePauseButton"
        visible: Boolean(root.recorder && root.recorder.canPause)
        anchors.left: discardButton.right
        anchors.leftMargin: 12
        anchors.right: sendButton.left
        anchors.rightMargin: 12
        y: 72
        height: 52
        Accessible.name: root.paused ? qsTr("Continue recording") : qsTr("Pause recording")
        onClicked: root.paused ? root.resumeRequested() : root.pauseRequested()
        background: Rectangle {
            radius: height / 2
            color: root.paused ? (Theme.dark ? "#103529" : Theme.primaryContainer)
                               : (Theme.dark ? "#2A3033" : Theme.surfaceMuted)
        }
        contentItem: Item {
            Row {
                anchors.centerIn: parent
                spacing: 10
                TintedIcon {
                    anchors.verticalCenter: parent.verticalCenter
                    width: 24
                    height: 24
                    source: root.paused ? Qt.resolvedUrl("icons/mic.svg") : Qt.resolvedUrl("icons/pause.svg")
                    tint: root.paused ? (Theme.dark ? "#D8FCD2" : Theme.primaryContainerText) : Theme.text
                }
                Label {
                    anchors.verticalCenter: parent.verticalCenter
                    text: root.paused ? qsTr("Continue") : qsTr("Pause")
                    color: root.paused ? (Theme.dark ? "#D8FCD2" : Theme.primaryContainerText) : Theme.text
                    font.pixelSize: 17
                    font.weight: Font.Medium
                }
            }
        }
    }

    AbstractButton {
        id: sendButton
        objectName: "voiceSendButton"
        anchors.right: parent.right
        anchors.rightMargin: 12
        y: 72
        width: 52
        height: 52
        Accessible.name: qsTr("Send voice message")
        onClicked: root.sendRequested()
        background: Rectangle {
            radius: width / 2
            color: Theme.dark ? "#21C063" : "#1DAA61"
        }
        contentItem: Item {
            TintedIcon {
                anchors.centerIn: parent
                width: 26
                height: 26
                source: Qt.resolvedUrl("icons/send.svg")
                tint: Theme.dark ? "#0B141A" : "#FFFFFF"
            }
        }
    }
}
