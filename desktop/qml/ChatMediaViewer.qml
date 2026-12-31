import QtQuick
import QtQuick.Controls
import QtQuick.Layouts
import QtQuick.Dialogs
import QtCore
import org.whatsappgo

FocusScope {
    id: root
    objectName: "chatMediaViewer"

    property url imageUrl: ""
    property string messageId: ""
    property string contactTitle: ""
    property url contactAvatarSource
    property string sentAt: ""
    property string caption: ""
    property real zoomFactor: 1.0
    property real panX: 0
    property real panY: 0
    property var gallery: []
    property int galleryIndex: -1
    property var sourceMessage: ({})
    property string ownerChat: ""
    property string ownerProfile: ""
    property int messageRevision: 0
    // The full-size file behind a preview: "loading" while it is fetched,
    // "failed" when it could not be. Without this a preview stretched to the
    // window passed for the photo itself.
    property string fullState: ""
    property string fullError: ""
    // The contact whose profile picture is open, when it is one.
    property string avatarJid: ""
    readonly property bool previewActive: String(imageUrl).length > 0 || galleryIndex >= 0
    readonly property bool ownerCurrent: ownerChat !== "" && ownerChat === String(backend.selectedChat.jid || "")
        && ownerProfile === String(backend.profile)
    readonly property var currentMessage: {
        const revision = messageRevision
        const loaded = ownerCurrent && messageId ? backend.messageById(messageId) : ({})
        return loaded.id ? loaded : sourceMessage
    }
    readonly property bool messageEligible: ownerCurrent && Boolean(currentMessage.id)
        && currentMessage.kind === "image" && !currentMessage.revoked
    readonly property bool downloadBusy: (backend.documentDownloads || []).indexOf(
        ownerChat + "/" + messageId) >= 0
    onCurrentMessageChanged: Qt.callLater(validateCurrentPhoto)
    readonly property bool inputReady: previewActive && !Theme.popupOwnsFocus(root.Overlay.overlay,
        root.Window.window ? root.Window.window.activeFocusItem : null)
    signal messageActionRequested(string action, var message)
    signal sessionEnded()
    readonly property real minimumZoom: 1.0
    // With debug.whatsappgo.logs set on Android, each pinch step and the
    // frame drawn after it are logged, to tell a slow pinch from a wrong one.
    readonly property bool pinchLogging: backend.debugLogging()
    property real pinchLoggedAt: 0
    Connections {
        target: root.Window.window
        enabled: root.pinchLogging
        function onFrameSwapped() {
            if (root.pinchLoggedAt <= 0)
                return
            console.log("pinch frame", Date.now(), "after", Date.now() - root.pinchLoggedAt, "ms")
            root.pinchLoggedAt = 0
        }
    }
    readonly property real maximumZoom: 5.0
    readonly property real zoomRatio: 1.2

    visible: previewActive
    focus: previewActive
    Accessible.role: Accessible.Pane
    Accessible.name: qsTr("Photo viewer")

    function openImage(url, title, avatarSource, timestampText, imageCaption, sourceMessageId) {
        gallery = []
        galleryIndex = -1
        sourceMessage = ({})
        ownerChat = ""
        ownerProfile = ""
        imageUrl = url
        fullState = ""
        fullError = ""
        avatarJid = ""
        messageId = sourceMessageId || ""
        contactTitle = title || qsTr("Photo")
        contactAvatarSource = avatarSource || ""
        sentAt = timestampText || ""
        caption = imageCaption || ""
        zoomFactor = minimumZoom
        panX = 0
        panY = 0
        forceActiveFocus()
    }

    function closePreview() {
        imageActionMenu.close()
        photoReactionPicker.close()
        photoPinDialog.close()
        saveImageDialog.close()
        gallery = []
        galleryIndex = -1
        sourceMessage = ({})
        ownerChat = ""
        ownerProfile = ""
        imageUrl = ""
        fullState = ""
        fullError = ""
        avatarJid = ""
        messageId = ""
        zoomFactor = minimumZoom
        panX = 0
        panY = 0
        sessionEnded()
    }

    function openGallery(items, index, chat, profile) {
        if (!items.length || index < 0 || index >= items.length) return
        gallery = items
        ownerChat = chat
        ownerProfile = profile
        selectPhoto(index)
    }

    function selectPhoto(index) {
        if (!ownerCurrent || index < 0 || index >= gallery.length) return
        imageActionMenu.close()
        photoReactionPicker.close()
        const item = gallery[index]
        sourceMessage = item.message
        messageId = String(item.message.id)
        imageUrl = item.url || ""
        contactTitle = item.title
        contactAvatarSource = item.avatar || ""
        sentAt = item.sentAt
        caption = String(item.message.body || "")
        galleryIndex = index
        zoomFactor = minimumZoom
        panX = 0
        panY = 0
        messageRevision++
        thumbnails.positionViewAtIndex(index, ListView.Contain)
        fullState = ""
        fullError = ""
        avatarJid = ""
        // The gallery is built when it opens; the file may have arrived since.
        const cached = String(backend.messageById(messageId).media_path || item.message.media_path || "")
        if (cached) imageUrl = Theme.fileUrl(cached)
        else fullState = backend.ensureMedia(messageId) ? "loading" : "failed"
        forceActiveFocus()
    }

    function followAvatar(jid, pending) {
        avatarJid = jid || ""
        fullError = ""
        fullState = avatarJid && pending ? "loading" : ""
    }

    function fullFailed(message) {
        if (fullState !== "loading")
            return
        fullState = "failed"
        fullError = message || ""
    }

    function retryFull() {
        fullError = ""
        if (avatarJid) fullState = backend.refreshChatAvatar(avatarJid, true) ? "loading" : "failed"
        else if (messageId) fullState = backend.ensureMedia(messageId) ? "loading" : "failed"
    }

    Connections {
        target: backend
        function onMediaFailed(failedId, message) {
            if (!root.avatarJid && failedId === root.messageId) root.fullFailed(message)
        }
    }

    function requestMessageAction(action) {
        if (!messageEligible) return
        if (action === "download") backend.downloadPhoto(currentMessage)
        else if (action === "star") backend.starMessage(messageId, currentMessage.sender_jid || "",
                                                       Boolean(currentMessage.from_me), !currentMessage.starred)
        else if (action === "pin") { photoPinSevenDays.checked = true; photoPinDialog.open() }
        else if (action === "react") photoReactionPicker.open()
        else messageActionRequested(action, currentMessage)
    }

    function panBy(dx, dy) {
        if (zoomFactor <= minimumZoom) return
        panX += dx
        panY += dy
        clampPan()
    }

    function validateCurrentPhoto() {
        if (galleryIndex >= 0 && currentMessage.id
                && (currentMessage.revoked || currentMessage.kind !== "image")) closePreview()
    }

    Connections {
        target: backend
        function onSelectedChatChanged() {
            if (root.galleryIndex >= 0 && root.ownerChat !== String(backend.selectedChat.jid || ""))
                root.closePreview()
        }
        function onProfileChanged() { if (root.previewActive) root.closePreview() }
    }
    Connections {
        target: backend.messages
        function onDataChanged() { root.messageRevision++ }
        function onModelReset() { root.messageRevision++ }
        function onRowsRemoved() { root.messageRevision++ }
    }

    Shortcut {
        sequence: "Left"
        enabled: root.inputReady && root.galleryIndex > 0
        onActivated: root.selectPhoto(root.galleryIndex - 1)
    }
    Shortcut {
        sequence: "Right"
        enabled: root.inputReady && root.galleryIndex >= 0 && root.galleryIndex + 1 < root.gallery.length
        onActivated: root.selectPhoto(root.galleryIndex + 1)
    }
    Shortcut { sequence: "Shift+Left"; enabled: root.inputReady; onActivated: root.panBy(60, 0) }
    Shortcut { sequence: "Shift+Right"; enabled: root.inputReady; onActivated: root.panBy(-60, 0) }
    Shortcut { sequence: "Shift+Up"; enabled: root.inputReady; onActivated: root.panBy(0, 60) }
    Shortcut { sequence: "Shift+Down"; enabled: root.inputReady; onActivated: root.panBy(0, -60) }

    function replaceImage(url) {
        fullState = ""
        fullError = ""
        if (!url || String(imageUrl) === String(url))
            return
        imageUrl = url
        zoomFactor = minimumZoom
        panX = 0
        panY = 0
    }

    // The extent the photo actually covers at the current zoom. A photo whose
    // aspect differs from the stage is letterboxed, so the stage box is wider or
    // taller than the picture inside it.
    //
    // This repeats what PreserveAspectFit does rather than reading paintedWidth,
    // because the painted size depends on the surface geometry, which the pan
    // offset moves - reading it here would close a binding loop through
    // clampPan. sourceSize is the decoded size and does not move.
    readonly property size drawnSize: {
        const sourceWidth = fullImage.sourceSize.width
        const sourceHeight = fullImage.sourceSize.height
        if (sourceWidth <= 0 || sourceHeight <= 0 || stage.width <= 0 || stage.height <= 0)
            return Qt.size(stage.width * zoomFactor, stage.height * zoomFactor)
        const fit = Math.min(stage.width / sourceWidth, stage.height / sourceHeight)
        return Qt.size(sourceWidth * fit * zoomFactor, sourceHeight * fit * zoomFactor)
    }

    function clampPan() {
        // Pan is bounded by the photo, not by the stage around it. Measuring the
        // stage would let a drag pull the picture off its own edge and leave the
        // reader looking at the empty surface beside it.
        const maxX = Math.max(0, (drawnSize.width - stage.width) / 2)
        const maxY = Math.max(0, (drawnSize.height - stage.height) / 2)
        panX = Math.max(-maxX, Math.min(maxX, panX))
        panY = Math.max(-maxY, Math.min(maxY, panY))
    }

    function setZoomAt(value, pointerX, pointerY) {
        const oldZoom = zoomFactor
        const nextZoom = Math.max(minimumZoom, Math.min(maximumZoom, value))
        if (Math.abs(nextZoom - oldZoom) < 0.0001)
            return
        if (nextZoom <= minimumZoom) {
            zoomFactor = minimumZoom
            panX = 0
            panY = 0
            return
        }
        const centerX = stage.width / 2
        const centerY = stage.height / 2
        const ratio = nextZoom / oldZoom
        panX = pointerX - centerX - (pointerX - centerX - panX) * ratio
        panY = pointerY - centerY - (pointerY - centerY - panY) * ratio
        zoomFactor = nextZoom
        clampPan()
    }

    function zoomIn() {
        setZoomAt(zoomFactor * zoomRatio, stage.width / 2, stage.height / 2)
    }

    function zoomOut() {
        setZoomAt(zoomFactor / zoomRatio, stage.width / 2, stage.height / 2)
    }

    function adjustZoomFromWheel(delta, pointerX, pointerY) {
        if (delta === 0)
            return
        // Multiplicative zoom respects both a mouse-wheel notch and the smaller,
        // continuous deltas emitted by a touchpad.
        const factor = Math.exp(delta * 0.0015)
        setZoomAt(zoomFactor * factor,
                  pointerX === undefined ? stage.width / 2 : pointerX,
                  pointerY === undefined ? stage.height / 2 : pointerY)
    }

    function imageFileName() {
        const source = String(imageUrl || "").split("?")[0]
        const candidate = decodeURIComponent(source.substring(source.lastIndexOf("/") + 1))
        return candidate || "WhatsApp image.jpg"
    }

    function openActionMenu(pointerX, pointerY) {
        if (!previewActive)
            return
        const overlay = Overlay.overlay
        const mapped = stage.mapToItem(overlay, pointerX, pointerY)
        imageActionMenu.x = Math.max(8, Math.min(overlay.width - imageActionMenu.width - 8, mapped.x))
        imageActionMenu.y = Math.max(8, Math.min(overlay.height - imageActionMenu.implicitHeight - 8, mapped.y))
        imageActionMenu.open()
    }

    function chooseSaveDestination() {
        const pictures = StandardPaths.writableLocation(StandardPaths.PicturesLocation)
        saveImageDialog.currentFile = String(pictures) + "/" + imageFileName()
        saveImageDialog.open()
    }

    // Android's Back closes the viewer; unhandled, it sent the app to the
    // background with the viewer still open.
    Shortcut {
        sequences: [StandardKey.Cancel, "Back"]
        enabled: root.previewActive && !Theme.popupOwnsFocus(root.Overlay.overlay,
            root.Window.window ? root.Window.window.activeFocusItem : null)
        onActivated: root.closePreview()
    }

    Rectangle {
        anchors.fill: parent
        color: Theme.surface
    }

    // A full-window input shield keeps clicks from activating the chat behind
    // the viewer. Controls declared later remain above it.
    MouseArea {
        anchors.fill: parent
        acceptedButtons: Qt.AllButtons
    }

    Rectangle {
        id: toolbar
        anchors.left: parent.left
        anchors.right: parent.right
        anchors.top: parent.top
        height: 64
        color: Theme.surface

        RowLayout {
            anchors.left: parent.left
            anchors.leftMargin: 20
            anchors.right: toolbarActions.left
            anchors.rightMargin: 12
            anchors.verticalCenter: parent.verticalCenter
            spacing: 10

            Avatar {
                Layout.preferredWidth: 44
                Layout.preferredHeight: 44
                diameter: 44
                title: root.contactTitle
                source: root.contactAvatarSource
                fallbackIdentity: source.toString() === ""
                Accessible.ignored: true
            }

            ColumnLayout {
                Layout.fillWidth: true
                Layout.minimumWidth: 0
                spacing: 1

                Label {
                    Layout.fillWidth: true
                    text: root.contactTitle
                    textFormat: Text.PlainText
                    color: Theme.text
                    font.pixelSize: 15
                    font.weight: Font.Medium
                    elide: Text.ElideRight
                }

                Label {
                    Layout.fillWidth: true
                    visible: text.length > 0
                    text: root.sentAt
                    color: Theme.textMuted
                    font.pixelSize: 12
                    elide: Text.ElideRight
                }
            }
        }

        RowLayout {
            id: toolbarActions
            anchors.right: closeButton.left
            anchors.rightMargin: 4
            anchors.verticalCenter: parent.verticalCenter
            spacing: 4

            ThemedToolButton {
                id: zoomOutButton
                objectName: "chatMediaViewerZoomOut"
                Layout.preferredWidth: 44
                Layout.preferredHeight: 44
                enabled: root.zoomFactor > root.minimumZoom
                Accessible.name: qsTr("Zoom out")
                onClicked: root.zoomOut()
                contentItem: Label {
                    text: "−"
                    color: parent.enabled ? Theme.icon : Theme.textMuted
                    font.pixelSize: 25
                    horizontalAlignment: Text.AlignHCenter
                    verticalAlignment: Text.AlignVCenter
                }
                background: Rectangle {
                    radius: 22
                    color: parent.down ? Theme.pressedRow : parent.hovered ? Theme.hoverRow : "transparent"
                }
                ToolTip.visible: hovered
                ToolTip.text: Accessible.name
            }

            Label {
                Layout.preferredWidth: 54
                text: Math.round(root.zoomFactor * 100) + "%"
                color: Theme.textMuted
                font.pixelSize: 12
                horizontalAlignment: Text.AlignHCenter
            }

            ThemedToolButton {
                id: zoomInButton
                objectName: "chatMediaViewerZoomIn"
                Layout.preferredWidth: 44
                Layout.preferredHeight: 44
                enabled: root.zoomFactor < root.maximumZoom
                Accessible.name: qsTr("Zoom in")
                onClicked: root.zoomIn()
                contentItem: Label {
                    text: "+"
                    color: parent.enabled ? Theme.icon : Theme.textMuted
                    font.pixelSize: 23
                    horizontalAlignment: Text.AlignHCenter
                    verticalAlignment: Text.AlignVCenter
                }
                background: Rectangle {
                    radius: 22
                    color: parent.down ? Theme.pressedRow : parent.hovered ? Theme.hoverRow : "transparent"
                }
                ToolTip.visible: hovered
                ToolTip.text: Accessible.name
            }

            Repeater {
                model: [
                    { action: "jump", title: qsTr("Go to message"), icon: "chats" },
                    { action: "reply", title: qsTr("Reply"), icon: "reply" },
                    { action: "star", title: root.currentMessage.starred ? qsTr("Unstar") : qsTr("Star"), icon: "star" },
                    { action: "pin", title: qsTr("Pin"), icon: "pin" },
                    { action: "react", title: qsTr("React"), icon: "smile" },
                    { action: "forward", title: qsTr("Forward"), icon: "forward" },
                    { action: "download", title: qsTr("Download"), icon: "download" }
                ]
                ThemedToolButton {
                    required property var modelData
                    objectName: "photoAction_" + modelData.action
                    visible: root.galleryIndex >= 0 && toolbar.width >= 1000
                    enabled: root.messageEligible && (modelData.action !== "download" || !root.downloadBusy)
                    Layout.preferredWidth: 36
                    Layout.preferredHeight: 40
                    iconSource: Qt.resolvedUrl("icons/" + modelData.icon + ".svg")
                    iconSize: 20
                    Accessible.name: modelData.title
                    iconSpinning: modelData.action === "download" && root.downloadBusy
                    onClicked: root.requestMessageAction(modelData.action)
                    ToolTip.visible: root.inputReady && (hovered || activeFocus)
                    ToolTip.text: Accessible.name
                }
            }
            ThemedToolButton {
                objectName: "photoActionsMenuButton"
                Layout.preferredWidth: 40
                Layout.preferredHeight: 40
                iconSource: Qt.resolvedUrl("icons/menu.svg")
                Accessible.name: qsTr("Photo actions")
                onClicked: imageActionMenu.openUnder(this)
                ToolTip.visible: !imageActionMenu.visible && root.inputReady && (hovered || activeFocus)
                ToolTip.text: Accessible.name
            }
        }

        ThemedToolButton {
            id: closeButton
            objectName: "chatMediaViewerCloseButton"
            anchors.right: parent.right
            anchors.rightMargin: 16
            anchors.verticalCenter: parent.verticalCenter
            width: 44
            height: 44
            iconSource: Qt.resolvedUrl("icons/close.svg")
            iconSize: 21
            Accessible.name: qsTr("Close photo viewer")
            onClicked: root.closePreview()
            background: Rectangle {
                radius: 22
                color: parent.down ? Theme.pressedRow : parent.hovered ? Theme.hoverRow : "transparent"
            }
            ToolTip.visible: hovered
            ToolTip.text: Accessible.name
        }

        Rectangle {
            anchors.left: parent.left
            anchors.right: parent.right
            anchors.bottom: parent.bottom
            height: 1
            color: Theme.border
        }
    }

    Item {
        id: stage
        anchors.left: parent.left
        anchors.right: parent.right
        anchors.top: toolbar.bottom
        anchors.bottom: filmstrip.top
        anchors.margins: 20
        clip: true
        onWidthChanged: root.clampPan()
        onHeightChanged: root.clampPan()

        Item {
            id: zoomSurface
            objectName: "chatMediaViewerZoomSurface"
            anchors.fill: parent
            anchors.leftMargin: root.panX
            anchors.rightMargin: -root.panX
            anchors.topMargin: root.panY
            anchors.bottomMargin: -root.panY
            scale: root.zoomFactor
            transformOrigin: Item.Center
            // Do not cache this transformed subtree. With Qt's software scene
            // graph a layer can retain only the previously exposed rectangle,
            // leaving a cropped photo surrounded by black after the viewer is
            // opened or resized. Image already renders its texture efficiently.
            readonly property bool renderCached: false

            Image {
                id: fullImage
                objectName: "chatMediaViewerImage"
                anchors.fill: parent
                source: root.imageUrl
                fillMode: Image.PreserveAspectFit
                asynchronous: true
                cache: true
                smooth: true
                mipmap: true
                // A photo that has just decoded, or one replaced by the next in
                // the gallery, changes the bounds a pan is allowed to reach.
                onSourceSizeChanged: root.clampPan()
                Accessible.name: root.caption || qsTr("Shared photo")
            }
        }

        WheelHandler {
            objectName: "chatMediaViewerZoomWheel"
            target: null
            acceptedDevices: PointerDevice.Mouse | PointerDevice.TouchPad
            onWheel: event => {
                const delta = event.angleDelta.y !== 0 ? event.angleDelta.y : event.pixelDelta.y
                root.adjustZoomFromWheel(delta, event.x, event.y)
                event.accepted = true
            }
        }

        MouseArea {
            objectName: "chatMediaViewerClickHandler"
            anchors.fill: parent
            acceptedButtons: Qt.LeftButton | Qt.RightButton
            cursorShape: root.zoomFactor > root.minimumZoom ? (pressed ? Qt.ClosedHandCursor : Qt.OpenHandCursor) : Qt.ArrowCursor
            property point pressPoint
            property point initialPan
            property bool panned: false
            onPressed: mouse => {
                // A finger belongs to the touch handlers below. Taken here as
                // a mouse, the first finger of a pinch ended as a click and
                // opened the actions menu instead of zooming.
                if (mouse.source !== Qt.MouseEventNotSynthesized) {
                    mouse.accepted = false
                    return
                }
                pressPoint = Qt.point(mouse.x, mouse.y)
                initialPan = Qt.point(root.panX, root.panY)
                panned = false
            }
            onPositionChanged: mouse => {
                if (!(pressedButtons & Qt.LeftButton) || root.zoomFactor <= root.minimumZoom) return
                const dx = mouse.x - pressPoint.x
                const dy = mouse.y - pressPoint.y
                if (!panned && Math.abs(dx) + Math.abs(dy) < 8) return
                panned = true
                root.panX = initialPan.x + dx
                root.panY = initialPan.y + dy
                root.clampPan()
            }
            onClicked: mouse => { if (!panned) root.openActionMenu(mouse.x, mouse.y) }
        }

        // A touch screen works as a phone's gallery does: two fingers pinch
        // to zoom, a double tap zooms in or back out, one finger drags a
        // zoomed photo and otherwise swipes to the next or previous one.
        // The actions are behind the toolbar's button, so a tap or a hold
        // opens nothing.
        Item {
            objectName: "chatMediaViewerTouchSurface"
            anchors.fill: parent
            // Sibling PointHandlers each take a different finger, so both
            // active is two fingers down: a pinch, never a swipe.
            //
            // The pinch is worked out from those two fingers, not by a
            // PinchHandler. On a phone the PinchHandler did nothing for the
            // first seconds of a pinch, then jumped to the maximum, and let
            // the photo slide from under the fingers. Here the zoom is the
            // fingers' distance over their distance when the second one
            // landed, from the first pixel, and the photo's point that was
            // between them stays between them.
            id: touchSurface
            readonly property bool twoFingers: firstFinger.active && secondFinger.active
            property bool pinched: false
            property real pinchStartDistance: 1
            property real pinchStartZoom: 1
            // Set when the second finger lands. The pinch starts once that
            // touch has been delivered: while the handlers turn active, a
            // finger's position can still be the one from its last touch.
            property bool pinchPending: false
            function startPendingPinch() {
                if (!pinchPending || !twoFingers)
                    return
                pinchPending = false
                beginPinch()
            }
            // The photo's point between the fingers when the pinch began, from
            // the centre of the photo at its own size.
            property point held
            function fingersCentre() {
                return Qt.point((firstFinger.point.position.x + secondFinger.point.position.x) / 2,
                                (firstFinger.point.position.y + secondFinger.point.position.y) / 2)
            }
            function fingersDistance() {
                return Math.max(1, Math.hypot(firstFinger.point.position.x - secondFinger.point.position.x,
                                              firstFinger.point.position.y - secondFinger.point.position.y))
            }
            onTwoFingersChanged: {
                if (twoFingers) {
                    pinched = true
                    pinchPending = true
                    Qt.callLater(startPendingPinch)
                    return
                }
                pinchPending = false
                // Lifted: a photo pinched below its fitted size springs back,
                // and one pushed past its edge comes back to it.
                if (root.zoomFactor < root.minimumZoom)
                    root.setZoomAt(root.minimumZoom, 0, 0)
                else
                    root.clampPan()
            }
            function beginPinch() {
                const centre = fingersCentre()
                pinchStartDistance = fingersDistance()
                pinchStartZoom = root.zoomFactor
                held = Qt.point((centre.x - stage.width / 2 - root.panX) / pinchStartZoom,
                                (centre.y - stage.height / 2 - root.panY) / pinchStartZoom)
                if (root.pinchLogging)
                    console.log("pinch start", Date.now(), "distance", pinchStartDistance.toFixed(1),
                                "zoom", pinchStartZoom.toFixed(3), "pan", root.panX.toFixed(1), root.panY.toFixed(1),
                                "stage", stage.width.toFixed(1), stage.height.toFixed(1))
            }
            function followPinch() {
                if (!twoFingers)
                    return
                if (pinchPending)
                    return
                const fingers = fingersCentre()
                const wanted = pinchStartZoom * fingersDistance() / pinchStartDistance
                // Below the fitted size the photo gives a little, then springs
                // back when the fingers lift.
                const zoom = Math.max(root.minimumZoom * 0.75, Math.min(root.maximumZoom, wanted))
                root.zoomFactor = zoom
                // Not held to the photo's edges while the fingers are down:
                // that moved it from under them.
                root.panX = fingers.x - stage.width / 2 - held.x * zoom
                root.panY = fingers.y - stage.height / 2 - held.y * zoom
                if (root.pinchLogging) {
                    root.pinchLoggedAt = Date.now()
                    console.log("pinch", root.pinchLoggedAt,
                                "fingers", firstFinger.point.position.x.toFixed(1), firstFinger.point.position.y.toFixed(1),
                                secondFinger.point.position.x.toFixed(1), secondFinger.point.position.y.toFixed(1),
                                "scale wanted", wanted.toFixed(3), "applied", zoom.toFixed(3),
                                "photo point under centre",
                                ((fingers.x - stage.width / 2 - root.panX) / zoom).toFixed(1),
                                ((fingers.y - stage.height / 2 - root.panY) / zoom).toFixed(1),
                                "held", held.x.toFixed(1), held.y.toFixed(1))
                }
            }

            PointHandler {
                id: firstFinger
                acceptedDevices: PointerDevice.TouchScreen
                onPointChanged: touchSurface.followPinch()
            }
            PointHandler {
                id: secondFinger
                acceptedDevices: PointerDevice.TouchScreen
                onPointChanged: touchSurface.followPinch()
            }

            DragHandler {
                objectName: "chatMediaViewerSwipe"
                target: null
                acceptedDevices: PointerDevice.TouchScreen
                maximumPointCount: 1
                property vector2d travel
                property vector2d applied
                onActiveChanged: {
                    if (active) {
                        travel = Qt.vector2d(0, 0)
                        applied = Qt.vector2d(0, 0)
                        parent.pinched = parent.twoFingers
                        return
                    }
                    if (parent.pinched)
                        return
                    // Lifted: an unzoomed photo swiped sideways gives way to
                    // its neighbour, the way the phone's viewer does.
                    if (root.zoomFactor > root.minimumZoom || Math.abs(travel.x) < 60
                            || Math.abs(travel.x) < Math.abs(travel.y) * 1.5)
                        return
                    const next = root.galleryIndex + (travel.x < 0 ? 1 : -1)
                    if (next >= 0 && next < root.gallery.length)
                        root.selectPhoto(next)
                }
                onTranslationChanged: {
                    if (!active)
                        return
                    travel = activeTranslation
                    // By steps, and not while a pinch moves the photo: a
                    // finger that began as a drag fought the pinch, and the
                    // one left after a pinch carries on from where it is.
                    const step = activeTranslation.minus(applied)
                    applied = activeTranslation
                    if (parent.twoFingers || root.zoomFactor <= root.minimumZoom)
                        return
                    root.panX += step.x
                    root.panY += step.y
                    root.clampPan()
                }
            }

            TapHandler {
                objectName: "chatMediaViewerDoubleTap"
                acceptedDevices: PointerDevice.TouchScreen
                onDoubleTapped: eventPoint => {
                    if (root.zoomFactor > root.minimumZoom)
                        root.setZoomAt(root.minimumZoom, 0, 0)
                    else
                        root.setZoomAt(2.5, eventPoint.position.x, eventPoint.position.y)
                }
            }
        }

        ThemedToolButton {
            objectName: "photoPrevious"
            anchors.left: parent.left
            anchors.verticalCenter: parent.verticalCenter
            width: 44; height: 44
            visible: root.gallery.length > 1
            enabled: root.galleryIndex > 0
            iconSource: Qt.resolvedUrl("icons/back.svg")
            Accessible.name: qsTr("Previous photo")
            onClicked: root.selectPhoto(root.galleryIndex - 1)
            ToolTip.visible: hovered || activeFocus
            ToolTip.text: Accessible.name
        }
        ThemedToolButton {
            objectName: "photoNext"
            anchors.right: parent.right
            anchors.verticalCenter: parent.verticalCenter
            width: 44; height: 44
            visible: root.gallery.length > 1
            enabled: root.galleryIndex + 1 < root.gallery.length
            iconSource: Qt.resolvedUrl("icons/chevron-right.svg")
            Accessible.name: qsTr("Next photo")
            onClicked: root.selectPhoto(root.galleryIndex + 1)
            ToolTip.visible: hovered || activeFocus
            ToolTip.text: Accessible.name
        }

        BusyIndicator {
            anchors.centerIn: parent
            width: 44
            height: 44
            running: fullImage.status === Image.Loading
            visible: running
            Accessible.name: qsTr("Loading photo")
        }

        Label {
            anchors.centerIn: parent
            visible: fullImage.status === Image.Error || String(root.imageUrl) === ""
            text: qsTr("This photo is not available yet. Use Download to fetch it.")
            color: Theme.textMuted
            font.pixelSize: 15
        }

        Rectangle {
            objectName: "chatMediaViewerFullState"
            visible: root.fullState !== "" && String(root.imageUrl) !== ""
            anchors.horizontalCenter: parent.horizontalCenter
            anchors.bottom: parent.bottom
            anchors.bottomMargin: 12
            width: Math.min(parent.width - 24, fullStateRow.implicitWidth + 28)
            height: Math.max(40, fullStateRow.implicitHeight + 12)
            radius: height / 2
            color: "#D9000000"
            RowLayout {
                id: fullStateRow
                anchors.centerIn: parent
                width: parent.width - 28
                spacing: 10
                // A BusyIndicator takes its colour from the style, and the KDE
                // style's is dark on this dark pill; a tinted icon is white in all.
                TintedIcon {
                    id: fullStateSpinner
                    visible: root.fullState === "loading"
                    Layout.preferredWidth: 18
                    Layout.preferredHeight: 18
                    source: Qt.resolvedUrl("icons/reconnect.svg")
                    tint: "white"
                    RotationAnimator on rotation {
                        running: fullStateSpinner.visible
                        from: 0
                        to: 360
                        duration: 900
                        loops: Animation.Infinite
                    }
                }
                Label {
                    objectName: "chatMediaViewerFullStateText"
                    Layout.fillWidth: true
                    color: "white"
                    elide: Text.ElideRight
                    textFormat: Text.PlainText
                    text: root.fullState === "loading"
                        ? (root.avatarJid ? qsTr("Loading the full-size picture…") : qsTr("Loading the full photo…"))
                        : (root.avatarJid ? qsTr("Only a small preview of this picture could be loaded.")
                                          : qsTr("Couldn't load the full photo; this is a small preview."))
                          + (root.fullError ? " (" + root.fullError + ")" : "")
                    ToolTip.visible: truncated && fullStateHover.hovered
                    ToolTip.text: Theme.toolTipText(text)
                    HoverHandler { id: fullStateHover }
                }
                Button {
                    objectName: "chatMediaViewerRetry"
                    visible: root.fullState === "failed"
                    text: qsTr("Retry")
                    onClicked: root.retryFull()
                }
            }
        }
    }

    Rectangle {
        id: filmstrip
        anchors.left: parent.left
        anchors.right: parent.right
        anchors.bottom: parent.bottom
        height: root.galleryIndex >= 0 ? 116 : 92
        color: Theme.surface

        Rectangle {
            visible: root.galleryIndex < 0
            anchors.centerIn: parent
            width: 64
            height: 64
            radius: 6
            color: "transparent"
            border.width: 3
            border.color: Theme.primary

            Image {
                anchors.fill: parent
                anchors.margins: 4
                source: root.imageUrl
                fillMode: Image.PreserveAspectCrop
                asynchronous: true
                cache: false
            }
        }

        Label {
            anchors.left: parent.left
            anchors.leftMargin: 20
            anchors.verticalCenter: parent.verticalCenter
            width: Math.max(0, (parent.width - 180) / 2)
            text: root.caption
            visible: root.galleryIndex < 0 && text.length > 0
            color: Theme.textMuted
            font.pixelSize: 13
            elide: Text.ElideRight
        }

        Label {
            id: galleryCaption
            objectName: "photoGalleryCaption"
            anchors.left: parent.left
            anchors.right: parent.right
            anchors.top: parent.top
            anchors.margins: 12
            visible: root.galleryIndex >= 0
            text: (root.galleryIndex + 1) + " / " + root.gallery.length + (root.caption ? " · " + root.caption : "")
            textFormat: Text.PlainText
            color: Theme.textMuted
            elide: Text.ElideRight
            font.pixelSize: 13
        }
        ListView {
            id: thumbnails
            objectName: "photoThumbnails"
            anchors.left: parent.left
            anchors.right: parent.right
            anchors.top: galleryCaption.bottom
            anchors.bottom: parent.bottom
            anchors.margins: 8
            visible: root.galleryIndex >= 0
            orientation: ListView.Horizontal
            spacing: 8
            clip: true
            model: root.gallery
            currentIndex: root.galleryIndex
            delegate: ThemedToolButton {
                required property var modelData
                required property int index
                objectName: "photoThumbnail_" + index
                width: 68; height: 68
                padding: 4
                Accessible.name: qsTr("Photo %1 of %2, %3").arg(index + 1).arg(root.gallery.length).arg(modelData.title)
                Accessible.description: modelData.message.body || ""
                Accessible.selected: index === root.galleryIndex
                onClicked: root.selectPhoto(index)
                background: Rectangle {
                    radius: 6
                    color: Theme.surfaceMuted
                    border.width: 3
                    border.color: parent.activeFocus || parent.index === root.galleryIndex ? Theme.primary : "transparent"
                }
                contentItem: Image {
                    source: parent.index === root.galleryIndex ? root.imageUrl : parent.modelData.url
                    fillMode: Image.PreserveAspectCrop
                    asynchronous: true
                }
                ToolTip.visible: hovered || activeFocus
                ToolTip.text: Accessible.name
            }
            ScrollBar.horizontal: ScrollBar {}
        }

        Rectangle {
            anchors.left: parent.left
            anchors.right: parent.right
            anchors.top: parent.top
            height: 1
            color: Theme.border
        }
    }

    WhatsAppMenuPopup {
        id: imageActionMenu
        objectName: "chatMediaViewerActionMenu"
        parent: Overlay.overlay
        width: 230

        Repeater {
            model: [
                { action: "jump", title: qsTr("Go to message") }, { action: "reply", title: qsTr("Reply") },
                { action: "star", title: root.currentMessage.starred ? qsTr("Unstar") : qsTr("Star") },
                { action: "pin", title: qsTr("Pin") }, { action: "react", title: qsTr("React") },
                { action: "forward", title: qsTr("Forward") }, { action: "download", title: qsTr("Download") }
            ]
            WhatsAppMenuItem {
                required property var modelData
                objectName: "photoMenu_" + modelData.action
                text: modelData.title
                visible: root.galleryIndex >= 0
                enabled: root.messageEligible && (modelData.action !== "download" || !root.downloadBusy)
                onClicked: { imageActionMenu.close(); root.requestMessageAction(modelData.action) }
            }
        }

        WhatsAppMenuItem {
            objectName: "chatMediaViewerCopyAction"
            text: qsTr("Copy image")
            iconSource: Qt.resolvedUrl("icons/copy.svg")
            onClicked: {
                imageActionMenu.close()
                backend.copyImage(root.messageId, String(root.imageUrl))
            }
        }

        WhatsAppMenuItem {
            objectName: "chatMediaViewerSaveAction"
            text: qsTr("Save image as…")
            iconSource: Qt.resolvedUrl("icons/document.svg")
            onClicked: {
                imageActionMenu.close()
                root.chooseSaveDestination()
            }
        }
    }

    EmojiPicker {
        id: photoReactionPicker
        objectName: "photoReactionPicker"
        parent: Overlay.overlay
        x: Math.max(8, Math.min(parent.width - width - 8, (parent.width - width) / 2))
        y: Math.max(8, (parent.height - height) / 2)
        onEmojiChosen: emoji => {
            if (!root.messageEligible) return
            const self = String(backend.status.user_jid || "").split("@")[0].split(":")[0]
            const own = (root.currentMessage.reactions || []).find(r => String(r.sender_jid || "").split("@")[0].split(":")[0] === self)
            backend.reactMessage(root.messageId, root.currentMessage.sender_jid || "", own && own.emoji === emoji ? "" : emoji)
            close()
        }
        onClosed: if (root.previewActive) root.forceActiveFocus()
    }

    WhatsAppDialog {
        id: photoPinDialog
        objectName: "photoPinDialog"
        title: qsTr("Choose how long to pin this message")
        subtitle: qsTr("You can unpin it at any time.")
        acceptText: qsTr("Pin")
        acceptEnabled: root.messageEligible
        onAccepted: {
            if (root.messageEligible)
                backend.pinMessage(root.messageId, root.currentMessage.sender_jid || "",
                    (photoPinOneDay.checked ? 1 : photoPinThirtyDays.checked ? 30 : 7) * 86400)
        }
        onClosed: if (root.previewActive) root.forceActiveFocus()
        ButtonGroup { id: photoPinDurations }
        DialogRadioButton { id: photoPinOneDay; text: qsTr("24 hours"); ButtonGroup.group: photoPinDurations }
        DialogRadioButton { id: photoPinSevenDays; text: qsTr("7 days"); checked: true; ButtonGroup.group: photoPinDurations }
        DialogRadioButton { id: photoPinThirtyDays; text: qsTr("30 days"); ButtonGroup.group: photoPinDurations }
    }

    FileDialog {
        id: saveImageDialog
        objectName: "chatMediaViewerSaveDialog"
        title: qsTr("Save image as")
        fileMode: FileDialog.SaveFile
        nameFilters: [
            qsTr("Images (*.jpg *.jpeg *.png *.gif *.webp *.bmp)"),
            qsTr("All files (*)")
        ]
        onAccepted: backend.saveImage(String(root.imageUrl), String(selectedFile))
    }
}
