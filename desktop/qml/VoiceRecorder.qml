import QtQuick
import QtMultimedia
import QtCore

Item {
    id: root

    readonly property bool recording: nativeRecording || recorder.recorderState === MediaRecorder.RecordingState
    // From Android 10, Android's own recorder writes the Ogg Opus WhatsApp's
    // apps require. Qt's has no Opus encoder there and wrote Ogg FLAC, which
    // they drop.
    readonly property bool nativeRecorder: Qt.platform.os === "android" && backend.nativeVoiceAvailable()
    property bool nativeRecording: false
    property string nativeFile: ""
    signal finished(url path)
    signal failed(string message)
    property bool sendWhenStopped: false

    // What the recording panel shows: the time recorded, the loudness of
    // each tenth of a second for the waveform, and whether it is paused.
    // Only Android's own recorder can pause and measure loudness.
    readonly property bool canPause: nativeRecorder
    property bool paused: false
    property real elapsed: 0
    property var levels: []
    property real lastTick: 0
    Timer {
        interval: 100
        repeat: true
        running: root.recording && !root.paused
        onRunningChanged: root.lastTick = Date.now()
        onTriggered: {
            const now = Date.now()
            root.elapsed += now - root.lastTick
            root.lastTick = now
            const level = root.nativeRecording ? backend.nativeVoiceLevel() : 0
            // Square root: quiet speech still shows, as in WhatsApp's.
            root.levels = root.levels.concat([Math.sqrt(Math.max(0, level))]).slice(-600)
            // A recorder left running went on for hours and filled the disk.
            if (root.elapsed >= root.limitMs) {
                root.cancel()
                root.failed(qsTr("Recording stopped after 15 minutes. Nothing was sent."))
            }
        }
    }
    readonly property real limitMs: 15 * 60 * 1000

    function pause() {
        if (nativeRecording && !paused && backend.pauseNativeVoice())
            paused = true
    }

    function resume() {
        if (nativeRecording && paused && backend.resumeNativeVoice())
            paused = false
    }

    // Android records nothing until the microphone is allowed, and Qt then
    // says only "Audio device has invalid preferred format". The question is
    // asked on the first recording; refused, the reader is told where to
    // allow it. Elsewhere the system asks by itself or does not ask at all.
    MicrophonePermission { id: microphonePermission }
    property bool waitingForPermission: false
    readonly property bool asksForMicrophone: Qt.platform.os === "android"

    function start() {
        sendWhenStopped = true
        if (asksForMicrophone && microphonePermission.status === Qt.PermissionStatus.Denied) {
            // Refused already: asking again would not change the status, so
            // no answer would ever come.
            refuse()
            return
        }
        if (asksForMicrophone && microphonePermission.status !== Qt.PermissionStatus.Granted) {
            waitingForPermission = true
            microphonePermission.request()
            return
        }
        begin()
    }

    function refuse() {
        sendWhenStopped = false
        failed(qsTr("Voice messages need the microphone. Allow it for WhatsAppGo in Android's settings, under Permissions."))
    }

    // Cleared when a recording ends as well as when one begins: the next
    // one starts a moment after its press, and showed the last one's time
    // and waveform until then.
    function clearShown() {
        paused = false
        elapsed = 0
        levels = []
    }

    function begin() {
        clearShown()
        const file = backend.newVoiceRecordingPath()
        if (!file) {
            sendWhenStopped = false
            failed(qsTr("The voice message could not be recorded."))
            return
        }
        if (nativeRecorder) {
            if (!backend.startNativeVoice(file)) {
                sendWhenStopped = false
                failed(qsTr("The voice message could not be recorded."))
                return
            }
            nativeFile = file
            nativeRecording = true
            return
        }
        if (!microphone)
            microphone = microphoneComponent.createObject(root)
        recorder.outputLocation = file
        recorder.record()
    }

    function finishNative() {
        nativeRecording = false
        paused = false
        const shouldSend = sendWhenStopped
        sendWhenStopped = false
        // A stop straight after the start has nothing to finish. Said, so the
        // window does not wait for a recording that will never come.
        const stopped = backend.stopNativeVoice()
        if (stopped && shouldSend) {
            finished(nativeFile)
            return
        }
        // Canceled, or too short to keep: nothing of it stays on the disk.
        backend.discardVoiceRecording(nativeFile)
        if (!stopped && shouldSend)
            failed(qsTr("The voice message was too short."))
    }

    function stop() {
        clearShown()
        if (nativeRecording)
            finishNative()
        else
            recorder.stop()
    }

    function cancel() {
        // Set this before stop(): a stop can synchronously emit the state change.
        sendWhenStopped = false
        waitingForPermission = false
        clearShown()
        if (nativeRecording)
            finishNative()
        else
            recorder.stop()
    }

    // Closing the window or the app ends a recording and sends nothing.
    Component.onDestruction: if (recording) cancel()

    Connections {
        target: microphonePermission
        function onStatusChanged() {
            if (!root.waitingForPermission)
                return
            root.waitingForPermission = false
            if (microphonePermission.status === Qt.PermissionStatus.Granted) {
                if (root.sendWhenStopped)
                    root.begin()
            } else {
                root.refuse()
            }
        }
    }

    // Made at the first recording, once the microphone is allowed. An input
    // made before that holds a device Android described without the
    // permission, with no valid format, and every recording from it failed
    // ("Audio device has invalid preferred format") until the app restarted.
    property AudioInput microphone: null
    Component {
        id: microphoneComponent
        AudioInput {}
    }

    MediaRecorder {
        id: recorder
        mediaFormat.fileFormat: MediaFormat.Ogg
        mediaFormat.audioCodec: MediaFormat.AudioCodec.Opus
        onRecorderStateChanged: {
            if (recorderState === MediaRecorder.StoppedState) {
                const shouldSend = root.sendWhenStopped
                root.sendWhenStopped = false
                if (shouldSend && actualLocation)
                    root.finished(actualLocation)
                else if (actualLocation)
                    backend.discardVoiceRecording(actualLocation)
            }
        }
        onErrorOccurred: (error, errorString) => root.failed(errorString)
    }

    CaptureSession {
        audioInput: root.microphone
        recorder: recorder
    }
}
