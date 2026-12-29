import QtQuick
import QtQuick.Controls
import org.whatsappgo

WhatsAppMenuPopup {
    id: root
    objectName: "attachmentMenu"
    // WhatsApp Web's width, or wider when the platform's font needs it:
    // Android's cut "Photos and videos" short at 154.
    width: Math.max(154, photosVideosAction.implicitWidth + leftPadding + rightPadding)
    property int actionHeight: 36

    signal documentRequested()
    signal photosVideosRequested()
    signal audioRequested()
    signal stickerRequested()
    signal contactRequested()
    signal pollRequested()
    signal unavailableRequested(string feature)

    // A finger has no use for the keyboard focus ring.
    onOpened: if (Qt.platform.os !== "android" && Qt.platform.os !== "ios") documentAction.forceActiveFocus()

    WhatsAppMenuItem {
        id: documentAction
        objectName: "attachmentDocument"
        height: root.actionHeight
        text: qsTr("Document")
        iconSource: Qt.resolvedUrl("icons/document.svg")
        iconTint: Theme.attachmentDocument
        onClicked: {
            root.close()
            root.documentRequested()
        }
    }

    WhatsAppMenuItem {
        id: photosVideosAction
        objectName: "attachmentPhotosVideos"
        height: root.actionHeight
        text: qsTr("Photos and videos")
        iconSource: Qt.resolvedUrl("icons/gallery.svg")
        iconTint: Theme.attachmentMedia
        onClicked: {
            root.close()
            root.photosVideosRequested()
        }
    }

    WhatsAppMenuItem {
        objectName: "attachmentCamera"
        height: root.actionHeight
        text: qsTr("Camera")
        iconSource: Qt.resolvedUrl("icons/camera.svg")
        iconTint: Theme.attachmentCamera
        Accessible.description: qsTr("Camera capture is not supported by the linked-device API yet")
        onClicked: {
            root.close()
            root.unavailableRequested(text)
        }
    }

    WhatsAppMenuItem {
        objectName: "attachmentAudio"
        height: root.actionHeight
        text: qsTr("Audio")
        iconSource: Qt.resolvedUrl("icons/headphones.svg")
        iconTint: Theme.attachmentAudio
        onClicked: {
            root.close()
            root.audioRequested()
        }
    }

    WhatsAppMenuItem {
        objectName: "attachmentContact"
        height: root.actionHeight
        text: qsTr("Contact")
        iconSource: Qt.resolvedUrl("icons/contact.svg")
        iconTint: Theme.attachmentContact
        Accessible.description: qsTr("Choose a contact and review their name and phone number before sending")
        onClicked: {
            root.close()
            root.contactRequested()
        }
    }

    WhatsAppMenuItem {
        objectName: "attachmentPoll"
        height: root.actionHeight
        text: qsTr("Poll")
        iconSource: Qt.resolvedUrl("icons/poll.svg")
        iconTint: Theme.attachmentPoll
        Accessible.description: qsTr("Review a question and answer options before sending a poll")
        onClicked: {
            root.close()
            root.pollRequested()
        }
    }

    WhatsAppMenuItem {
        objectName: "attachmentEvent"
        height: root.actionHeight
        text: qsTr("Event")
        iconSource: Qt.resolvedUrl("icons/calendar.svg")
        iconTint: Theme.attachmentEvent
        Accessible.description: qsTr("Creating events is not supported by the linked-device API yet")
        onClicked: {
            root.close()
            root.unavailableRequested(text)
        }
    }

    WhatsAppMenuItem {
        objectName: "attachmentSticker"
        height: root.actionHeight
        text: qsTr("New sticker")
        iconSource: Qt.resolvedUrl("icons/sticker.svg")
        iconTint: Theme.attachmentSticker
        Accessible.description: qsTr("Create a sticker from an image and preview it before sending")
        onClicked: {
            root.close()
            root.stickerRequested()
        }
    }
}
