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

    function begin() {
        const file = StandardPaths.writableLocation(StandardPaths.TempLocation)
                + "/whatsappgo-voice-" + Date.now() + ".ogg"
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
        const shouldSend = sendWhenStopped
        sendWhenStopped = false
        // A stop straight after the start has nothing to finish.
        if (backend.stopNativeVoice() && shouldSend)
            finished(nativeFile)
    }

    function stop() {
        if (nativeRecording)
            finishNative()
        else
            recorder.stop()
    }

    function cancel() {
        // Set this before stop(): a stop can synchronously emit the state change.
        sendWhenStopped = false
        waitingForPermission = false
        if (nativeRecording)
            finishNative()
        else
            recorder.stop()
    }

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
            }
        }
        onErrorOccurred: (error, errorString) => root.failed(errorString)
    }

    CaptureSession {
        audioInput: root.microphone
        recorder: recorder
    }
}
