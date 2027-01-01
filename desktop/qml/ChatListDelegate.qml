import QtQuick
import QtQuick.Controls
import QtQuick.Layouts
import QtQuick.Window
import org.whatsappgo

ItemDelegate {
    id: root
    required property var modelData
    required property bool current
    property int statusGroupIndex: -1
    property int statusItemCount: 0
    // Set while the row stands for a search hit, so the matched run is tinted
    // the way WhatsApp Web tints it.
    property string highlightQuery: ""
    property string draftText: ""
    readonly property bool hasDraft: draftText.trim().length > 0
    // A message written here and waiting to go. Nothing about it exists for
    // the other person, so the row is the only place it is visible from.
    readonly property int scheduledCount: Number(modelData.scheduled_count || 0)
    readonly property bool hasScheduled: scheduledCount > 0
    property double muteClock: Date.now()
    readonly property bool muted: Number(modelData.muted_until || 0) > muteClock
    signal chosen(string jid, string title)
    signal statusRequested(string jid)
    signal avatarRequested(string jid)

    // The chevron sticks around while its own menu is open, so the row does not
    // appear to lose the control the pointer just used.
    readonly property bool showRowMenu: !root.selectionActive && (root.hovered || chatMenu.opened)

    // Clamped inside the overlay so a row near an edge still gets a whole menu.
    function openChatMenuAt(item, x, y) {
        if (root.selectionActive)
            return
        root.muteClock = Date.now()
        const mapped = item.mapToItem(chatMenu.parent, x, y)
        chatMenu.x = Math.max(8, Math.min(chatMenu.parent.width - chatMenu.width - 8, mapped.x))
        // The list's own bottom, not the window's: on a phone the tab bar sits
        // below it. A menu with no room below the row opens above it instead.
        const view = root.ListView.view
        const bottom = view ? view.mapToItem(chatMenu.parent, 0, view.height).y : chatMenu.parent.height
        const height = chatMenu.implicitHeight
        chatMenu.y = mapped.y + height <= bottom - 8 ? mapped.y
            : Math.max(8, Math.min(bottom - height - 8, mapped.y - (item === root ? 0 : item.height) - height))
        chatMenu.open()
    }

    // Both mute menus close together: the duration list is a branch of the row
    // menu, not a popup that should outlive it.
    function applyMute(durationSeconds) {
        muteDurationMenu.close()
        chatMenu.close()
        backend.setChatMuted(root.modelData.jid, true, durationSeconds)
    }

    // WhatsApp Web labels the last message with a type icon rather than the
    // word for it, and only when there is no text to show instead.
    readonly property string previewKindIcon: {
        if (root.hasDraft || String(root.modelData.last_message_preview || "").length === 0)
            return ""
        switch (String(root.modelData.last_message_kind || "")) {
        case "image": return "gallery.svg"
        case "video": return "camera.svg"
        case "audio": return "mic.svg"
        case "document": return "document.svg"
        case "sticker": return "sticker.svg"
        case "contact": return "contact.svg"
        case "location": return "pin.svg"
        case "view_once": return "view-once.svg"
        // A deleted message, with the no-entry mark the conversation shows.
        case "revoked": return "block.svg"
        default: return ""
        }
    }

    // Somebody's recording that has not been listened to yet. Our own
    // recordings are never this: the mark is about what is owed to the reader.
    readonly property bool unplayedVoiceNote:
        String(root.modelData.last_message_kind || "") === "audio"
        && !root.modelData.last_message_from_me
        && String(root.modelData.last_message_status || "") !== "played"

    // A voice note reads as its length in the list, the way it does in the
    // conversation; everything else keeps the stored preview text.
    readonly property string previewText: {
        if (root.hasDraft)
            return root.draftText.replace(/\s+/g, " ").trim()
        const preview = String(root.modelData.last_message_preview || "").replace(/\s+/g, " ").trim()
        if (preview.length === 0)
            return qsTr("No messages yet")
        const duration = Number(root.modelData.last_message_duration || 0)
        if (preview === "Audio" && duration > 0) {
            const minutes = Math.floor(duration / 60)
            const seconds = Math.floor(duration % 60)
            return minutes + ":" + (seconds < 10 ? "0" : "") + seconds
        }
        return preview
    }

    readonly property string rowTimestampText: RowTime.label(root.modelData.last_message_at)

    // A timer notice names its writer itself and has no receipt.
    readonly property bool previewIsNotice: String(root.modelData.last_message_kind || "") === "timer"
    readonly property string previewSender: {
        if (root.hasDraft || !(root.modelData.is_group || String(root.modelData.jid || "").endsWith("@g.us"))
                || !String(root.modelData.last_message_preview || "").trim() || root.previewIsNotice)
            return ""
        if (root.modelData.last_message_from_me)
            return qsTr("You")
        const jid = String(root.modelData.last_message_sender_jid || "")
        const local = jid.split("@")[0].split(":")[0]
        const name = String(root.modelData.last_message_sender_name || "").replace(/\s+/g, " ").trim()
        if (name && name !== jid && name !== local && name !== "+" + local)
            return name
        if (jid.endsWith("@s.whatsapp.net") && local)
            return "+" + local
        // A LID is an opaque identifier, not a phone number.
        return local ? qsTr("Contact · %1").arg(local.slice(-4)) : qsTr("Group member")
    }

    function requestAvatarRefresh() {
        const jid = String(root.modelData.jid || "")
        if (root.visible && jid.length > 0)
            root.avatarRequested(jid)
    }

    Component.onCompleted: Qt.callLater(root.requestAvatarRefresh)
    onModelDataChanged: {
        root.muteClock = Date.now()
        Qt.callLater(root.requestAvatarRefresh)
    }
    onVisibleChanged: {
        if (visible)
            Qt.callLater(root.requestAvatarRefresh)
    }
    ListView.onReused: Qt.callLater(root.requestAvatarRefresh)

    readonly property string displayTitle: {
        const jid = String(root.modelData.jid || "")
        const local = jid.indexOf("@") >= 0 ? jid.slice(0, jid.indexOf("@")) : jid
        const title = String(root.modelData.title || "")
        if (title && title !== local && title !== jid)
            return title
        if (jid.endsWith("@s.whatsapp.net"))
            return "+" + local
        if (jid.endsWith("@g.us"))
            return qsTr("Group")
        return qsTr("Contact · %1").arg(local.slice(-4))
    }
    readonly property bool fallbackIdentity: displayTitle.startsWith("+") || displayTitle.startsWith(qsTr("Contact ·"))

    x: 8
    width: Math.max(0, (ListView.view ? ListView.view.width : 376) - 16)
    height: 72
    padding: 0
    leftPadding: 12
    rightPadding: 12
    // A touch on Android counts as a hover that never ends: the row kept its
    // hover colour and its menu chevron after the finger had left.
    hoverEnabled: Qt.platform.os !== "android" && Qt.platform.os !== "ios"
    clip: true
    Accessible.name: displayTitle
        + (modelData.unread_count > 0 ? (modelData.unread_count === 1 ? qsTr(", 1 unread message") : qsTr(", %1 unread messages").arg(modelData.unread_count)) : "")
        + (muted ? qsTr(", notifications muted") : "")
        + (statusGroupIndex >= 0 ? qsTr(", has a status update") : "")
    Accessible.description: (hasDraft ? qsTr("Draft: ") : previewSender ? previewSender + ": " : "") + previewText
    // In selection mode a row is a checkbox, not a way into the conversation.
    property bool selectionActive: false
    property bool selected: false
    signal selectionToggled(string jid)
    // On a phone a hold picks the chat, as in WhatsApp's app, instead of
    // opening the row's menu.
    property bool holdSelects: false
    signal selectionStarted(string jid)

    Keys.onPressed: event => {
        if (!root.selectionActive && (event.key === Qt.Key_Menu
                || (event.key === Qt.Key_F10 && event.modifiers === Qt.ShiftModifier))) {
            root.openChatMenuAt(root, root.width / 2, root.height)
            event.accepted = true
        }
    }

    // WHATSAPPGO_DEBUG_ROWS (on Android: the "rows" render option) logs how
    // the row's parts were laid out, to chase rows that draw only in part on
    // a phone. Lengths and kinds only: no names, numbers or message text.
    Timer {
        interval: 3000
        running: typeof debugRows !== "undefined" && debugRows
        onTriggered: {
            const parts = []
            const walk = (item, depth) => {
                if (depth > 8 || parts.length > 80)
                    return
                const type = String(item).split("(")[0].split("_QML")[0]
                let line = depth + ":" + type + (item.objectName ? "#" + item.objectName : "")
                    + (item.visible ? "" : ":hidden") + (item.opacity < 1 ? ":op" + item.opacity.toFixed(2) : "")
                    + "@" + Math.round(item.x) + "," + Math.round(item.y) + "," + Math.round(item.width) + "x" + Math.round(item.height)
                if (typeof item.text === "string") {
                    const text = item.text
                    line += ":len" + text.length
                        + (/[\uD800-\uDBFF]/.test(text) ? ":emoji" : "")
                        + (/[\u0590-\u08FF]/.test(text) ? ":rtl" : "")
                        + (/[\u200B-\u200F\u202A-\u202E\u2066-\u2069]/.test(text) ? ":bidi" : "")
                        + (typeof item.implicitWidth === "number" ? ":iw" + Math.round(item.implicitWidth) : "")
                }
                if (typeof item.status === "number" && typeof item.source !== "undefined")
                    line += ":status" + item.status
                parts.push(line)
                for (let i = 0; i < item.children.length; ++i)
                    walk(item.children[i], depth + 1)
            }
            walk(root, 0)
            const jid = String(root.modelData.jid || "")
            console.warn("rowdump y=" + Math.round(root.y) + " domain=" + jid.split("@")[1]
                + " status=" + root.statusGroupIndex + " fallback=" + root.fallbackIdentity
                + " keys=" + Object.keys(root.modelData).length + " | " + parts.join(" "))
        }
    }

    // An expiry timer avoids frequent polling for every chat. Long/permanent
    // mutes are rechecked daily to stay within the native timer's integer range.
    Timer {
        interval: Math.max(1, Math.min(86400000, Number(root.modelData.muted_until || 0) - root.muteClock + 1))
        running: root.muted
        onTriggered: root.muteClock = Date.now()
        repeat: true
    }

    onClicked: {
        if (selectionActive)
            selectionToggled(String(modelData.jid || ""))
        else
            chosen(modelData.jid, displayTitle)
    }
    // Holding a row opens its menu: a touch screen has no right button and no
    // hover for the row's menu arrow. A row held this way is not opened.
    onPressAndHold: {
        const jid = String(modelData.jid || "")
        if (!root.holdSelects)
            root.openChatMenuAt(root, root.pressX, root.pressY)
        else if (root.selectionActive)
            root.selectionToggled(jid)
        else
            root.selectionStarted(jid)
    }

    background: Rectangle {
        objectName: "chatRowBackground"
        radius: 12
        color: root.holdSelects && root.selected ? Theme.touchSelection
            : root.down ? Theme.pressedRow : root.current ? Theme.selectedRow : root.hovered ? Theme.hoverRow : Theme.surface
        Rectangle {
            visible: root.activeFocus
            anchors.fill: parent
            anchors.margins: 2
            color: "transparent"
            border.color: Theme.primary
            border.width: 2
            radius: 4
        }
    }

    contentItem: RowLayout {
        spacing: 13

        Button {
            id: statusButton
            objectName: "chatStatusButton"
            Layout.preferredWidth: 56
            Layout.preferredHeight: 56
            Layout.alignment: Qt.AlignVCenter
            padding: 0
            flat: true
            Accessible.name: root.selectionActive ? qsTr("Select %1").arg(root.displayTitle) : root.statusGroupIndex >= 0
                ? qsTr("View %1's status").arg(root.displayTitle)
                : qsTr("Open chat with %1").arg(root.displayTitle)
            onClicked: {
                if (root.selectionActive)
                    root.selectionToggled(String(root.modelData.jid || ""))
                else if (root.statusGroupIndex >= 0)
                    root.statusRequested(root.modelData.jid)
                else
                    root.chosen(root.modelData.jid, root.displayTitle)
            }
            background: Rectangle {
                radius: width / 2
                color: statusButton.hovered ? Theme.hoverRow : "transparent"
            }
            contentItem: Item {
                StatusAvatar {
                    objectName: "chatStatusAvatar"
                    anchors.centerIn: parent
                    visible: root.statusGroupIndex >= 0
                    diameter: 56
                    itemCount: Math.max(1, root.statusItemCount)
                    title: root.displayTitle
                    source: Theme.fileUrl(root.modelData.avatar_path)
                }
                Avatar {
                    objectName: "chatAvatar"
                    anchors.centerIn: parent
                    visible: root.statusGroupIndex < 0
                    diameter: 49
                    title: root.displayTitle
                    jid: String(root.modelData.jid || "")
                    fallbackIdentity: root.fallbackIdentity
                    letterName: String(root.modelData.push_name || "")
                    source: Theme.fileUrl(root.modelData.avatar_path)
                }
                // A picked chat on a phone: a green tick on the picture.
                Rectangle {
                    objectName: "chatSelectedBadge"
                    visible: root.holdSelects && root.selected
                    anchors.right: parent.right
                    anchors.bottom: parent.bottom
                    anchors.rightMargin: 2
                    anchors.bottomMargin: 2
                    width: 20
                    height: 20
                    radius: 10
                    color: Theme.primary
                    border.width: 2
                    border.color: Theme.surface
                    TintedIcon {
                        anchors.centerIn: parent
                        width: 12
                        height: 12
                        source: Qt.resolvedUrl("icons/check.svg")
                        tint: Theme.primaryText
                    }
                }
            }
            HoverHandler { cursorShape: Qt.PointingHandCursor }
        }

        // Name and preview belong together as one block, so they sit on
        // consecutive lines rather than being pushed to opposite edges of
        // the row.
        ColumnLayout {
            Layout.fillWidth: true
            Layout.minimumWidth: 0
            Layout.alignment: Qt.AlignVCenter
            spacing: 2

            RowLayout {
                Layout.fillWidth: true
                spacing: 8
                Label {
                    id: chatTitle
                    objectName: "chatTitle"
                    Layout.fillWidth: true
                    Layout.minimumWidth: 0
                    text: root.highlightQuery.length > 0
                        ? SearchHighlight.markup(root.displayTitle, root.highlightQuery, Theme.primary)
                        : root.displayTitle
                    textFormat: root.highlightQuery.length > 0 ? Text.StyledText : Text.PlainText
                    color: Theme.text
                    font.pixelSize: 16
                    // The row itself reads left to right - avatar, name, then the
                    // timestamp on the right - so the name starts at the same
                    // place whatever script it is written in. Left to itself a
                    // Text aligns to its own writing direction, which pushed a
                    // Hebrew or Arabic name across to the timestamp.
                    horizontalAlignment: Text.AlignLeft
                    elide: Text.ElideRight
                    maximumLineCount: 1
                    ToolTip.visible: truncated && (titleHover.hovered || root.activeFocus)
                    ToolTip.text: Theme.toolTipText(root.displayTitle)
                    ToolTip.delay: 500
                    HoverHandler { id: titleHover }
                }
                Label {
                    objectName: "chatTimestamp"
                    text: root.rowTimestampText
                    color: root.modelData.unread_count > 0 ? Theme.primary : Theme.textMuted
                    font.pixelSize: 12
                    font.weight: root.modelData.unread_count > 0 ? Font.Medium : Font.Normal
                }
            }

            RowLayout {
                Layout.fillWidth: true
                spacing: 4

                ReadReceipt {
                    objectName: "chatPreviewReceipt"
                    visible: !root.hasDraft && Boolean(root.modelData.last_message_from_me)
                        && String(root.modelData.last_message_status || "") !== "" && !root.previewIsNotice
                    Layout.alignment: Qt.AlignVCenter
                    status: root.modelData.last_message_status || ""
                }

                Label {
                    objectName: "chatDraftLabel"
                    visible: root.hasDraft
                    text: qsTr("Draft:")
                    textFormat: Text.PlainText
                    color: Theme.primary
                    font.pixelSize: 14
                    font.weight: Font.Medium
                }

                TintedIcon {
                    objectName: "chatScheduledIcon"
                    visible: root.hasScheduled && !root.hasDraft
                    width: visible ? 14 : 0
                    height: 14
                    Layout.alignment: Qt.AlignVCenter
                    source: Qt.resolvedUrl("icons/calendar.svg")
                    tint: Theme.primary
                }

                Label {
                    objectName: "chatScheduledLabel"
                    visible: root.hasScheduled && !root.hasDraft
                    text: root.scheduledCount > 1
                        ? qsTr("%1 scheduled").arg(root.scheduledCount)
                        : qsTr("Scheduled")
                    textFormat: Text.PlainText
                    color: Theme.primary
                    font.pixelSize: 14
                    font.weight: Font.Medium
                }

                Label {
                    objectName: "chatPreviewSender"
                    visible: root.previewSender !== ""
                    // The enclosing layout negotiates its implicit width from
                    // this label. Basing the limit on that same width recurses
                    // when long participant names are incubated in the list.
                    Layout.maximumWidth: Math.max(0, (root.availableWidth - 69) * 0.4)
                    Layout.minimumWidth: 0
                    text: "\u2068" + root.previewSender + "\u2069:"
                    textFormat: Text.PlainText
                    color: Theme.textMuted
                    font.pixelSize: 14
                    elide: Text.ElideRight
                    maximumLineCount: 1
                    ToolTip.visible: senderHover.hovered || (root.activeFocus && truncated)
                    ToolTip.text: root.previewSender
                    ToolTip.delay: 500
                    HoverHandler { id: senderHover }
                }

                TintedIcon {
                    objectName: "chatPreviewKindIcon"
                    visible: root.previewKindIcon !== ""
                    Layout.preferredWidth: visible ? 15 : 0
                    Layout.preferredHeight: 15
                    Layout.alignment: Qt.AlignVCenter
                    source: root.previewKindIcon !== "" ? Qt.resolvedUrl("icons/" + root.previewKindIcon) : ""
                    // A recording waiting to be listened to is marked here as
                    // well as in the conversation, so a list of chats says
                    // which one is holding something unheard.
                    tint: root.unplayedVoiceNote ? Theme.primary : Theme.textMuted
                }

                Label {
                    objectName: "chatPreview"
                    Layout.fillWidth: true
                    Layout.minimumWidth: 0
                    Layout.leftMargin: root.previewKindIcon !== "" ? 2 : 0
                    text: Theme.plainTextEmoji ? root.previewText : Theme.emojiRichText(root.previewText)
                    color: Theme.textMuted
                    font.pixelSize: 14
                    elide: Text.ElideRight
                    maximumLineCount: 1
                    textFormat: Theme.plainTextEmoji ? Text.PlainText : Text.RichText
                    clip: true
                }
                // Search results reach onto the archived shelf, so a row from
                // there says where it came from. The chat list itself never
                // needs the mark: everything in it is unarchived.
                Rectangle {
                    objectName: "chatArchivedBadge"
                    visible: root.highlightQuery.length > 0 && Boolean(root.modelData.archived)
                    Layout.preferredWidth: visible ? archivedBadgeLabel.implicitWidth + 12 : 0
                    Layout.preferredHeight: visible ? 18 : 0
                    Layout.leftMargin: visible ? 6 : 0
                    Layout.alignment: Qt.AlignVCenter
                    radius: 4
                    color: Theme.surfaceMuted
                    Label {
                        id: archivedBadgeLabel
                        anchors.centerIn: parent
                        text: qsTr("Archived")
                        color: Theme.textMuted
                        font.pixelSize: 11
                    }
                }

                // WhatsApp Web reveals a chevron on the hovered row that opens the
                // same menu as right-click, and hides the pin/unread marks while
                // it shows.
                AbstractButton {
                    id: rowMenuButton
                    objectName: "chatRowMenuButton"
                    visible: root.showRowMenu
                    Layout.preferredWidth: visible ? 20 : 0
                    Layout.preferredHeight: 20
                    Layout.alignment: Qt.AlignVCenter
                    Accessible.name: qsTr("Chat menu")
                    contentItem: TintedIcon {
                        source: Qt.resolvedUrl("icons/chevron-down.svg")
                        tint: Theme.textMuted
                    }
                    onClicked: root.openChatMenuAt(rowMenuButton, 0, rowMenuButton.height)
                }

                Rectangle {
                    objectName: "chatSelectionMark"
                    visible: root.selectionActive && !root.holdSelects
                    Layout.preferredWidth: visible ? 22 : 0
                    Layout.preferredHeight: 22
                    radius: 11
                    color: root.selected ? Theme.primary : "transparent"
                    border.width: root.selected ? 0 : 2
                    border.color: Theme.textMuted
                    TintedIcon {
                        anchors.centerIn: parent
                        width: 14
                        height: 14
                        visible: root.selected
                        source: Qt.resolvedUrl("icons/check.svg")
                        tint: Theme.primaryText
                    }
                }
                TintedIcon {
                    objectName: "chatMutedMark"
                    visible: root.muted && !root.selectionActive && !root.showRowMenu
                    Layout.preferredWidth: visible ? 16 : 0
                    Layout.preferredHeight: 16
                    source: Qt.resolvedUrl("icons/mute.svg")
                    tint: Theme.iconMuted
                    Accessible.name: qsTr("Notifications muted")
                }
                TintedIcon {
                    objectName: "pinnedMark"
                    visible: Boolean(root.modelData.pinned) && !root.selectionActive && !root.showRowMenu
                    // The glyph is traced in device pixels, so the box is
                    // sized to put one of its units on one screen pixel at
                    // this display's scale: 24 units at 1.25 is 19.2. Off that
                    // grid every hairline is drawn across two pixels at half
                    // strength and the mark turns pale and blurry.
                    Layout.preferredWidth: visible ? Math.round(24 / Screen.devicePixelRatio * 100) / 100 : 0
                    Layout.preferredHeight: Math.round(24 / Screen.devicePixelRatio * 100) / 100
                    source: Qt.resolvedUrl("icons/pin.svg")
                    tint: Theme.iconMuted
                    Accessible.name: qsTr("Pinned")
                }
                Rectangle {
                    objectName: "unreadBadge"
                    visible: root.modelData.unread_count > 0 && !root.showRowMenu
                    Layout.preferredWidth: root.modelData.unread_count > 99 ? 26 : 20
                    Layout.preferredHeight: 20
                    radius: height / 2
                    color: Theme.primary
                    Label {
                        anchors.centerIn: parent
                        text: root.modelData.unread_count > 99 ? "99+" : Number(root.modelData.unread_count || 0)
                        color: Theme.primaryText
                        font.pixelSize: 11
                        font.weight: Font.DemiBold
                    }
                }
            }
        }
    }

    TapHandler {
        enabled: !root.selectionActive
        acceptedButtons: Qt.RightButton
        // A finger has no buttons, so a touch passes any button filter: left
        // alone, every tap on a row opened its menu as well as the chat.
        acceptedDevices: PointerDevice.Mouse | PointerDevice.TouchPad
        onTapped: (eventPoint, button) => root.openChatMenuAt(root, eventPoint.position.x, eventPoint.position.y)
    }

    WhatsAppMenuPopup {
        id: chatMenu
        objectName: "chatContextMenu"
        parent: Overlay.overlay
        width: 238
        onClosed: {
            muteDurationMenu.close()
            chatListsMenu.close()
        }

        WhatsAppMenuItem {
            text: root.modelData.archived ? qsTr("Unarchive chat") : qsTr("Archive chat")
            iconSource: Qt.resolvedUrl("icons/archive.svg")
            onClicked: {
                chatMenu.close()
                backend.setChatArchived(root.modelData.jid, !root.modelData.archived)
            }
        }
        WhatsAppMenuItem {
            id: muteItem
            objectName: "chatMuteItem"
            readonly property bool muted: root.muted
            text: muted ? qsTr("Unmute notifications") : qsTr("Mute notifications")
            iconSource: Qt.resolvedUrl("icons/mute.svg")
            // Muting asks for how long, the way WhatsApp Web does; unmuting has
            // nothing to ask, so it stays a single click.
            onClicked: {
                if (muted) {
                    chatMenu.close()
                    backend.setChatMuted(root.modelData.jid, false)
                    return
                }
                muteDurationMenu.opened ? muteDurationMenu.close() : muteDurationMenu.open()
            }
        }
        WhatsAppMenuItem {
            text: root.modelData.pinned ? qsTr("Unpin chat") : qsTr("Pin chat")
            iconSource: Qt.resolvedUrl("icons/pin.svg")
            onClicked: {
                chatMenu.close()
                backend.setChatPinned(root.modelData.jid, !root.modelData.pinned)
            }
        }
        WhatsAppMenuItem {
            text: Number(root.modelData.unread_count || 0) > 0 ? qsTr("Mark as read") : qsTr("Mark as unread")
            iconSource: Qt.resolvedUrl("icons/chats.svg")
            onClicked: {
                chatMenu.close()
                backend.setChatRead(root.modelData.jid, Number(root.modelData.unread_count || 0) > 0)
            }
        }

        WhatsAppMenuItem {
            objectName: "chatFavoriteItem"
            text: Boolean(root.modelData.favorite) ? qsTr("Remove from Favorites") : qsTr("Add to Favorites")
            iconSource: Qt.resolvedUrl("icons/heart.svg")
            onClicked: {
                chatMenu.close()
                backend.setChatFavorite(root.modelData.jid, !Boolean(root.modelData.favorite))
            }
        }

        WhatsAppMenuItem {
            id: listsItem
            objectName: "chatListsItem"
            text: qsTr("Add to list")
            iconSource: Qt.resolvedUrl("icons/poll.svg")
            onClicked: chatListsMenu.opened ? chatListsMenu.close() : chatListsMenu.open()
        }

        WhatsAppMenuDivider {}

        WhatsAppMenuItem {
            objectName: "chatBlockItem"
            readonly property string domain: String(root.modelData.jid || "").split("@")[1] || ""
            visible: domain !== "g.us" && domain !== "newsletter" && domain !== "broadcast" 
            // Compared on the user part: the blocklist comes back in phone form
            // while a chat may be keyed by its LID alias.
            readonly property string userPart: String(root.modelData.jid || "").split("@")[0]
            readonly property bool blocked: backend.blockedContacts.some(
                jid => String(jid).split("@")[0] === userPart)
            text: blocked ? qsTr("Unblock") : qsTr("Block")
            iconSource: Qt.resolvedUrl("icons/block.svg")
            onClicked: {
                chatMenu.close()
                backend.setContactBlocked(root.modelData.jid, !blocked)
            }
        }

        WhatsAppMenuItem {
            objectName: "chatClearItem"
            text: qsTr("Clear chat")
            iconSource: Qt.resolvedUrl("icons/clear-chat.svg")
            onClicked: {
                chatMenu.close()
                clearChatDialog.open()
            }
        }

        WhatsAppMenuItem {
            objectName: "chatDeleteItem"
            text: qsTr("Delete chat")
            destructive: true
            iconSource: Qt.resolvedUrl("icons/delete.svg")
            onClicked: {
                chatMenu.close()
                deleteChatDialog.open()
            }
        }
    }

    WhatsAppDialog {
        id: clearChatDialog
        objectName: "chatClearDialog"
        title: qsTr("Clear this chat?")
        subtitle: qsTr("The messages are removed from %1 and from your other devices. The chat itself stays in the list.").arg(Theme.thisDevice)
        acceptText: qsTr("Clear chat")
        destructive: true
        onAccepted: backend.clearChat(root.modelData.jid)
    }

    WhatsAppDialog {
        id: deleteChatDialog
        objectName: "chatDeleteDialog"
        title: qsTr("Delete this chat?")
        subtitle: qsTr("The conversation is removed from %1 and from your other devices. This cannot be undone.").arg(Theme.thisDevice)
        acceptText: qsTr("Delete")
        destructive: true
        onAccepted: backend.deleteChat(root.modelData.jid)
    }

    WhatsAppMenuPopup {
        id: chatListsMenu
        objectName: "chatListsMenu"
        parent: Overlay.overlay
        width: 220
        x: Math.max(8, Math.min(Overlay.overlay.width - width - 8, chatMenu.x + chatMenu.width - 12))
        y: Math.max(8, Math.min(Overlay.overlay.height - height - 8, chatMenu.y + 4 * 36))
        onAboutToShow: backend.refreshChatLabels()
        onClosed: {
            if (chatMenu.visible)
                listsItem.forceActiveFocus()
        }

        Repeater {
            model: backend.chatLabels
            WhatsAppMenuItem {
                required property var modelData
                objectName: "chatListMembership_" + String(modelData.id)
                checkable: true
                checked: (root.modelData.label_ids || []).indexOf(String(modelData.id)) >= 0
                text: modelData.name || modelData.id
                iconSource: Qt.resolvedUrl("icons/poll.svg")
                onClicked: {
                    // Read the source membership: AbstractButton has already
                    // toggled its checked state before emitting clicked.
                    const member = (root.modelData.label_ids || []).indexOf(String(modelData.id)) >= 0
                    // Membership is server-owned. Restore the binding so a
                    // failed write does not leave a false checkmark on reopen.
                    checked = Qt.binding(function() {
                        return (root.modelData.label_ids || []).indexOf(String(modelData.id)) >= 0
                    })
                    chatListsMenu.close()
                    chatMenu.close()
                    backend.setChatLabeled(root.modelData.jid, String(modelData.id), !member)
                }
            }
        }

        WhatsAppMenuItem {
            objectName: "chatListsEmptyItem"
            visible: backend.chatLabels.length === 0
            enabled: false
            text: qsTr("No lists yet")
        }
    }

    WhatsAppMenuPopup {
        id: muteDurationMenu
        objectName: "chatMuteDurationMenu"
        parent: Overlay.overlay
        width: 190
        x: Math.max(8, Math.min(Overlay.overlay.width - width - 8, chatMenu.x + chatMenu.width - 12))
        y: Math.max(8, Math.min(Overlay.overlay.height - height - 8, chatMenu.y + 36))
        onClosed: {
            if (chatMenu.visible)
                muteItem.forceActiveFocus()
        }

        WhatsAppMenuItem {
            objectName: "chatMuteEightHoursItem"
            text: qsTr("8 hours")
            onClicked: root.applyMute(8 * 60 * 60)
        }
        WhatsAppMenuItem {
            objectName: "chatMuteOneWeekItem"
            text: qsTr("1 week")
            onClicked: root.applyMute(7 * 24 * 60 * 60)
        }
        WhatsAppMenuItem {
            objectName: "chatMuteAlwaysItem"
            text: qsTr("Always")
            onClicked: root.applyMute(0)
        }
    }

}
