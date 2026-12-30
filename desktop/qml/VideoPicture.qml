import QtQuick
import QtMultimedia
import org.whatsappgo

// Where a video's picture is drawn. Give a MediaPlayer `output` as its
// videoOutput.
//
// The desktop runs on Qt Quick's software renderer, which cannot draw a
// VideoOutput (see src/videosurface.h), so VideoSurface paints each frame on
// the CPU there. Android draws with the GPU, and a hardware decoder's frame is
// a GPU texture. VideoSurface copies it back to the CPU through a sink with no
// GPU context of its own, and on one phone the sound played with no picture.
// VideoOutput takes the window's context and draws the texture as it is.
Item {
    id: root
    // Set only by the tests, which run on the software renderer.
    property bool gpu: Qt.platform.os === "android"
    readonly property QtObject output: gpu ? gpuPicture : paintedPicture
    // True once a frame has arrived, so a thumbnail can stay up until then.
    readonly property bool hasFrame: gpu ? gpuPicture.shown : paintedPicture.hasFrame

    VideoSurface {
        id: paintedPicture
        anchors.fill: parent
        visible: !root.gpu
    }
    VideoOutput {
        id: gpuPicture
        property bool shown: false
        anchors.fill: parent
        visible: root.gpu
        Connections {
            target: gpuPicture.videoSink
            function onVideoFrameChanged() { gpuPicture.shown = true }
        }
    }
}
