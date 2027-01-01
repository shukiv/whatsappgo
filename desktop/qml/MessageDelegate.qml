import QtQuick
import QtQuick.Controls
import QtQuick.Layouts
import QtQuick.Window
import org.whatsappgo

Item {
    id: root
    required property var modelData
    // Phones get modal popups: a tap outside one only closes it.
    property bool touchFirst: Qt.platform.os === "android" || Qt.platform.os === "ios"
    // The open chat search's words, marked in the body; see SearchMarks.
    property string searchQuery: ""
    property string chatTitle: ""
    property url chatAvatarSource
    property string ownTitle: ""
    property bool navigationHighlighted: false
	property bool actionsEnabled: true
    // Selection mode turns the whole bubble into a checkbox: hover actions and
    // menus are suppressed so a tap cannot both select and act.
    property bool selectionActive: false
    property bool selected: false
    // The only message selected: on a phone its reactions float above it.
    property bool soleSelected: false
    signal selectionToggled(var message)
    // On a phone a held message starts the selection, as in WhatsApp's app.
    signal selectionStarted(var message)
    onSoleSelectedChanged: if (!soleSelected && quickReactionPopup) quickReactionPopup.close()
    signal editRequested(string messageId, string body)
    signal deleteRequested(string messageId, string senderJid)
    // On a phone, a tap on a group writer's picture or name: who they are.
    signal senderDetailsRequested(var details)
    signal replyRequested(string messageId, string body)
    // Reply privately: the writer of a group's message, in their own chat.
    signal privateReplyRequested(var message, string body)
    readonly property bool privateReplyOffered: String(modelData.chat_jid || "").endsWith("@g.us")
        && !modelData.from_me && Boolean(modelData.sender_jid) && !noticeRow && !viewOnceKind
    signal pinRequested(string messageId, string senderJid, string body)
    signal starRequested(string messageId, string senderJid, bool fromMe, bool starred)
    signal forwardRequested(string messageId)
    signal imagePreviewRequested(var message)
    property bool animationSelected: false
    // A GIF plays by itself while it is on screen, as it does in WhatsApp.
    // Main says when that is allowed and whether the reader paused this one;
    // an animated sticker still waits for a click.
    property bool gifAutoplay: false
    signal animationRequested(string messageId)
    signal animationFailed(string message)
    signal quotedMessageRequested(string messageId)
    signal viewOnceNoticeRequested()
    signal mentionRequested(string jid, string name)
    signal interactiveRequested(var message)
    signal infoRequested(var message)
    signal historyRequested(var message)
    signal readMoreToggled(string messageId)
    // One of a received question's answers was pressed.
    signal promptAnswered(string messageId, string choiceId)
    // A tap on a timer notice, which opens the chat's timer as in the app.
    signal timerNoticeTapped()

    // Clicking who said something opens the conversation with them. The name
    // above a group bubble is often the only place somebody outside the
    // address book is named at all, and reaching them meant finding the group,
    // opening its members and looking for the same name there.
    //
    // It is a function rather than only a handler so a test can ask for it: a
    // click on a label is not something an offscreen run can produce.
    function openSenderChat() {
        if (!senderLabel.visible)
            return false
        const jid = String(root.modelData.sender_jid || "")
        if (jid === "")
            return false
        // WhatsApp's app opens a sheet about the writer, with Message in it.
        if (root.touchFirst) {
            root.senderDetailsRequested({
                jid: jid,
                savedName: String(root.modelData.sender_contact || ""),
                ownName: String(root.modelData.sender_name || ""),
                phone: String(root.modelData.sender_phone || ""),
                picture: root.senderPicture
            })
            return true
        }
        root.mentionRequested(jid, String(root.modelData.sender_contact || root.modelData.sender_name || ""))
        return true
    }


    // Only Main dispatches shortcuts. A shared preview in Message info must
    // never compete with the conversation for a window-wide key sequence.
    readonly property bool shortcutHovered: bubbleHover.hovered
        || messageMenuButton.hovered || messageReactionButton.hovered

    function triggerKeyboardAction(action) {
        if (!actionsEnabled || selectionActive || modelData.revoked
                || !modelData.id || root.noticeRow)
            return false
        if (action === "reply") {
            replyRequested(modelData.id, viewOnceKind ? mediaLabel : modelData.body || mediaLabel)
        } else if (action === "replyPrivately" && privateReplyOffered) {
            privateReplyRequested(modelData, modelData.body || mediaLabel)
        } else if (action === "forward" && !viewOnceKind) {
            forwardRequested(modelData.id)
        } else if (action === "star" && !viewOnceKind) {
            starRequested(modelData.id, modelData.sender_jid || "",
                          Boolean(modelData.from_me), !modelData.starred)
        } else {
            return false
        }
        return true
    }

    readonly property bool hasReply: !viewOnceKind && Boolean(modelData.reply_to)
    readonly property bool viewOnceKind: modelData.kind === "view_once"
    readonly property bool hasMedia: !viewOnceKind && Boolean(modelData.media_path)
    readonly property bool mediaKind: ["image", "video", "audio", "document", "sticker"].indexOf(modelData.kind) >= 0
    // A question with tappable answers, as the daemon read it off the wire.
    readonly property var promptChoiceList: (modelData.prompt && modelData.prompt.choices) || []
    readonly property string promptFooterText: (modelData.prompt && modelData.prompt.footer) || ""
    // Only a question somebody else asked can be answered, and a deleted one
    // offers nothing any more.
    readonly property bool promptAnswerable: promptChoiceList.length > 0
        && !modelData.from_me && !modelData.revoked
    // WhatsApp Web puts a sticker on the conversation itself. It is drawn to
    // be seen against the wallpaper, so a panel behind it is wrong twice: it
    // fills in the transparency the sticker was drawn around, and it frames a
    // picture that is meant to be loose on the page.
    readonly property bool stickerKind: modelData.kind === "sticker"
    // WhatsApp's animated stickers drawn with Lottie arrive as application/was,
    // which no image reader decodes. Only the PNG thumbnail WhatsApp may send
    // with one can be shown, and fetching the file again would not change that.
    readonly property bool lottieSticker: stickerKind && String(modelData.media_mime || "") === "application/was"
    // A persisted cache path is not proof that its file survived a restore or
    // cache eviction. Reload a recovered file even when its path is unchanged.
    property int stickerRevision: 0
    readonly property bool stickerPreviewFailed: stickerKind && !lottieSticker && hasPreview && mediaImage.status === Image.Error
    readonly property bool gifKind: modelData.kind === "video" && Boolean(modelData.gif_playback)
    readonly property bool animatedSticker: stickerKind && Boolean(modelData.sticker_animated) && Boolean(modelData.sticker_source)
    readonly property bool animatedKind: gifKind || animatedSticker
    // ListView retains offscreen delegates; visibility alone is not a viewport
    // check. The ID is owned by Main, so at most one chat animation is selected.
    readonly property bool inViewport: {
        const view = root.ListView.view
        // Validate the attached QObject before reading its geometry. A plain
        // JS null guard can still warn in compiled QML during view teardown.
        if (!Qt.isQtObject(view)) return false
        return root.y + root.height > view.contentY && root.y < view.contentY + view.height
    }
    readonly property bool animationRunning: (animationSelected && animatedKind || gifKind && hasMedia && gifAutoplay)
        && inViewport && visible && actionsEnabled && !selectionActive && !modelData.revoked
    readonly property bool visualKind: ["image", "video", "sticker"].indexOf(modelData.kind) >= 0
    readonly property bool framedVisualKind: modelData.kind === "image" || modelData.kind === "video"
    readonly property bool audioKind: modelData.kind === "audio"
    readonly property bool documentKind: modelData.kind === "document"
    // WhatsApp Web marks the reaction the reader themselves left, so it can be
    // replaced or taken back knowingly. The self reaction is the one whose
    // sender is this account; comparison is on the user part because the same
    // person arrives as a phone JID or a LID depending on the chat.
    // Not readonly: a test stands in for the account this is running as, which
    // is otherwise only known once a daemon has answered.
    property string selfUserPart: {
        const jid = String(backend.status.user_jid || "")
        return jid === "" ? "" : jid.split("@")[0].split(":")[0]
    }
    // WhatsApp Web counts a thumb as a thumb whoever left it: the skin tone
    // somebody chose is theirs, not a reaction of its own. The tone modifiers
    // and the emoji presentation selector are dropped for grouping, so 👍 and
    // 👍🏻 land under one heading, the way the group panel shows them.
    function reactionKey(emoji) {
        return String(emoji).replace(/[\u{1F3FB}-\u{1F3FF}\uFE0F]/gu, "")
    }
    readonly property var reactionSummary: {
        const summary = []
        const indexes = ({})
        const reactions = modelData.reactions || []
        for (let i = 0; i < reactions.length; ++i) {
            const emoji = String(reactions[i].emoji || "")
            if (!emoji)
                continue
            const key = root.reactionKey(emoji) || emoji
            const sender = String(reactions[i].sender_jid || "").split("@")[0].split(":")[0]
            const mine = root.selfUserPart !== "" && sender === root.selfUserPart
            if (indexes[key] === undefined) {
                indexes[key] = summary.length
                summary.push({ emoji: key, count: 1, mine: mine })
            } else {
                summary[indexes[key]].count += 1
                summary[indexes[key]].mine = summary[indexes[key]].mine || mine
            }
        }
        return summary
    }
    // One row per person for the panel: who they are, what they left, and
    // whether it is the reader's own, which is the one that can be taken back.
    readonly property var reactionPeople: {
        const people = []
        const reactions = modelData.reactions || []
        for (let i = 0; i < reactions.length; ++i) {
            const emoji = String(reactions[i].emoji || "")
            if (!emoji)
                continue
            const jid = String(reactions[i].sender_jid || "")
            const user = jid.split("@")[0].split(":")[0]
            const name = String(reactions[i].sender_name || "")
            people.push({
                emoji: emoji,
                key: root.reactionKey(emoji) || emoji,
                jid: jid,
                name: name,
                // Only a phone JID carries a number anybody can read; the
                // identifier of a group-only member is not one.
                number: jid.indexOf("@s.whatsapp.net") > 0 ? "+" + user : "",
                avatar: String(reactions[i].sender_avatar_path || ""),
                mine: root.selfUserPart !== "" && user === root.selfUserPart
            })
        }
        return people
    }
    readonly property int reactionTotal: {
        let total = 0
        for (let i = 0; i < root.reactionSummary.length; ++i)
            total += root.reactionSummary[i].count
        return total
    }
    readonly property bool reactedByMe: {
        for (let i = 0; i < root.reactionSummary.length; ++i) {
            if (root.reactionSummary[i].mine)
                return true
        }
        return false
    }
    // The badge is the emoji themselves and, once more than one person has
    // reacted, how many there were in total. WhatsApp Web shows at most three
    // faces before it lets the number speak for the rest.
    readonly property string reactionSummaryText: reactionSummary.slice(0, 3).map(function(reaction) {
        return reaction.emoji
    }).join("")

    // The local file when it has been downloaded, otherwise the inline
    // thumbnail WhatsApp delivers with the message itself. Showing the
    // thumbnail means a photo or video is visible before it is fetched.
    readonly property string previewPath: {
        if ((modelData.kind === "image" || (stickerKind && !lottieSticker)) && modelData.media_path)
            return String(modelData.media_path)
        if (videoPoster.path)
            return String(videoPoster.path)
        return String(modelData.media_thumbnail || "")
    }
    // A stored video is drawn from a frame of its own file, the way the phone
    // draws it. The still a message carries is 160 pixels at most, and one this
    // device sent used to keep none. Only rows on screen ask for one.
    property var videoPoster: ({})
    readonly property bool videoPosterWanted: modelData.kind === "video" && !gifKind && hasMedia && inViewport
    function requestVideoPoster() {
        if (videoPosterWanted)
            videoPoster = VideoPosters.poster(String(modelData.media_path))
    }
    onVideoPosterWantedChanged: requestVideoPoster()
    Connections {
        target: VideoPosters
        function onReady(mediaPath) {
            if (mediaPath === String(root.modelData.media_path || ""))
                root.requestVideoPoster()
        }
    }
    readonly property bool hasPreview: visualKind && previewPath !== ""
    readonly property bool previewIsThumbnail: hasPreview && previewPath !== String(modelData.media_path || "")

    // Every width limit inside the bubble derives from the conversation width.
    // Nothing may size itself from the bubble, because the bubble sizes itself
    // from its content and the two together would form a binding loop.
    readonly property real horizontalPadding: 11
    // A photo/video and its caption share a compact width. Letting the caption
    // use the text-message limit left a large blank panel beside the preview.
    // 336 logical px matches the ~420 px reference at 125% desktop scaling.
    // WhatsApp's app lets a bubble take about four fifths of the screen, a
    // little in from either edge, so a short message keeps its time on its
    // line; Web keeps more room around it.
    readonly property real sideMargin: touchFirst ? 14 : 40
    readonly property real maxBubbleWidth: Math.max(180,
        Math.min(root.width * (touchFirst ? 0.8 : 0.68), framedVisualKind || documentKind ? 336 : 620))
    readonly property real contentMaxWidth: maxBubbleWidth - 2 * horizontalPadding
    readonly property real linkCardWidth: Math.min(contentMaxWidth,
        Math.max(320, Math.min(root.width * 0.46, 420)))
    // Images sit closer to the bubble edge; captions retain the text gutter.
    readonly property real mediaHorizontalPadding: framedVisualKind || documentKind ? 4 : horizontalPadding
    readonly property real mediaOutset: horizontalPadding - mediaHorizontalPadding
    readonly property real mediaWidth: Math.min(contentMaxWidth + 2 * mediaOutset,
        modelData.kind === "sticker" ? 160 : 328)
    readonly property real mediaDisplayHeight: {
        const previewWidth = Number(modelData.preview_width || videoPoster.width || 0)
        const previewHeight = Number(modelData.preview_height || videoPoster.height || 0)
        if (previewWidth <= 0 || previewHeight <= 0)
            return modelData.kind === "sticker" ? 160 : 170
        const natural = mediaWidth * (previewHeight / previewWidth)
        return Math.max(110, Math.min(modelData.kind === "sticker" ? 160 : 320, natural))
    }

    // Keep compact chat density while giving short bubbles a little more
    // presence and a comfortably readable baseline.
    readonly property int bodyFontSize: 15
    // A message that is nothing but emoji is drawn at twice the size, the way
    // WhatsApp Web draws one: sent on its own an emoji is the message rather
    // than punctuation in it, and at body size it reads as a typo.
    //
    // A caption under a photo, a deleted-message notice and a view-once notice
    // stay at the body size: those are labels about the message, not the
    // message itself.
    readonly property bool emojiOnlyBody: !modelData.revoked && !viewOnceKind && !mediaKind
        && Theme.isEmojiOnly(modelData.body || "")
    readonly property int emojiBodyFontSize: bodyFontSize * 2
    readonly property int captionFontSize: 14

    // A long message starts collapsed and opens when the reader asks. Whether
    // this one is open is decided outside the delegate: the message list
    // reuses delegates, so state kept here would follow the delegate onto a
    // different message after a scroll.
    property bool bodyExpanded: false
    // A deleted message reads as in WhatsApp's apps; its body is gone.
    readonly property string fullBodyText: modelData.revoked
        ? (modelData.from_me ? qsTr("You deleted this message") : qsTr("This message was deleted"))
        : viewOnceKind ? "" : modelData.body || ""
    readonly property string bodyExcerptText: Theme.bodyExcerpt(fullBodyText)
    readonly property bool bodyTruncatable: bodyExcerptText !== fullBodyText
    readonly property int metaFontSize: 11

    readonly property bool playingThis: Playback.isCurrent(modelData.id)
    readonly property bool contactKind: modelData.kind === "contact"
    readonly property bool locationKind: modelData.kind === "location"
    // A poll is drawn in its bubble; a deleted one is only the deleted line.
    readonly property bool pollKind: modelData.kind === "poll" && !modelData.revoked
    readonly property string contactName: String(modelData.contact_name || modelData.body || "")
    readonly property string contactPhone: String(modelData.contact_phone || "")
    readonly property bool hasCoordinates: locationKind
        && (Number(modelData.latitude || 0) !== 0 || Number(modelData.longitude || 0) !== 0)

    // A short message keeps its timestamp on the same line, the way WhatsApp
    // does, instead of spending a whole line on it.
    readonly property bool metaBeside: bodyText.visible && !bodyText.wrapped
        && !mediaFrame.visible && !voiceRow.visible && !fileRow.visible
        && !documentCard.visible
        && !linkPreview.visible && !contactCard.visible && !locationCard.visible
        && (bodyText.implicitWidth + metaRow.implicitWidth + 12) <= contentMaxWidth

    // The bubble is exactly as wide as its widest part, capped by the
    // conversation. Every term below is a natural size that does not depend on
    // the width the bubble ends up with, so the two cannot chase each other:
    // a ColumnLayout with filling children could inflate itself instead of
    // hugging the text.
    readonly property real naturalContentWidth: Math.max(
        senderLabel.visible ? Math.min(senderLabel.implicitWidth, contentMaxWidth) : 0,
        forwardedMark.visible ? Math.min(forwardedMark.implicitWidth, contentMaxWidth) : 0,
        replyBox.visible ? Math.min(Math.max(replyBox.naturalWidth, 96), contentMaxWidth) : 0,
        mediaFrame.visible ? mediaWidth - 2 * mediaOutset : 0,
        voiceRow.visible ? 284 : 0,
        documentCard.visible ? 328 - 2 * mediaOutset : 0,
        fileRow.visible ? Math.min(fileRow.implicitWidth, contentMaxWidth) : 0,
        // About 290 wide in the app, with the bubble's padding.
        pollBubble.visible ? Math.min(268, contentMaxWidth) : 0,
        linkPreview.visible ? linkCardWidth : 0,
        contactCard.visible ? Math.min(Math.max(contactCard.naturalWidth, 220), contentMaxWidth) : 0,
        locationCard.visible ? Math.min(260, contentMaxWidth) : 0,
        viewOnceNotice.visible ? Math.min(480, contentMaxWidth) : 0,
        bodyText.visible ? (linkPreview.visible ? Math.min(bodyText.implicitWidth, linkCardWidth)
            : (metaBeside ? bodyText.implicitWidth + metaRow.implicitWidth + 12 : bodyText.implicitWidth)) : 0,
        unsupportedLabel.visible ? unsupportedLabel.implicitWidth : 0,
        metaRow.implicitWidth)
    readonly property real contentWidth: Math.min(Math.max(naturalContentWidth, 54), contentMaxWidth)

    readonly property string mediaLabel: {
        switch (modelData.kind) {
        case "image": return qsTr("Photo")
        case "video": return gifKind ? qsTr("GIF") : qsTr("Video")
        case "audio": return qsTr("Voice message")
        case "document": return modelData.media_name || qsTr("Document")
        case "sticker": return qsTr("Sticker")
        case "contact": return qsTr("Contact")
        case "location": return qsTr("Location")
        case "poll": return qsTr("Poll")
        case "event": return qsTr("Event")
        case "view_once": return qsTr("View once message")
        default: return ""
        }
    }

    // The site a link points at, shown under its preview the way a browser
    // shows the address of a page.
    function linkHost(url) {
        const withoutScheme = String(url || "").replace(/^[a-z]+:\/\//i, "")
        const host = withoutScheme.split("/")[0].split("?")[0]
        return host.replace(/^www\./i, "")
    }

    function openVisualMedia() {
        // A GIF not on this computer yet is fetched, and plays once it is.
        if (gifKind && !hasMedia) {
            backend.downloadMedia(modelData.id)
            return
        }
        if (animatedKind) {
            animationRequested(String(modelData.id || ""))
            if (!hasMedia) backend.downloadMedia(modelData.id)
            return
        }
        if (modelData.kind === "video") {
            Playback.start(modelData.id, modelData.media_path || "", true)
            return
        }
        if ((modelData.kind === "image" || (stickerKind && !lottieSticker)) && hasPreview) {
            if (previewIsThumbnail)
                backend.ensureMedia(modelData.id)
            imagePreviewRequested(modelData)
        }
    }

    readonly property real playProgress: playingThis && Playback.duration > 0
        ? Playback.position / Playback.duration : 0

    // Where the handle is being dragged to, as a share of the recording, or -1
    // while nobody is dragging it. A drag has to be shown as it happens: a
    // handle that only moves once the button is released cannot be aimed.
    property real voiceScrub: -1
    readonly property real voiceHandleFraction:
        voiceScrub >= 0 ? voiceScrub : (playingThis ? playProgress : 0)
    // A recording that has been listened to, in either direction: one of ours
    // the other side has heard, or one of theirs this reader has played. The
    // handle turns from green to blue, which is the only thing separating a
    // recording that arrived from one that was actually listened to.
    readonly property bool voiceHeard: audioKind
        && (modelData.status === "played" || Number(modelData.played_at || 0) > 0)
    // Ours, heard by them. The play control is marked as well in that
    // direction, because nothing else on the message reports it.
    readonly property bool voiceHeardByOther: voiceHeard && Boolean(modelData.from_me)

    // The amplitude bars the sender recorded. Messages that reached this
    // device without them still read as a voice note rather than a flat line:
    // the shape is derived from the message id, so it is stable while
    // scrolling instead of changing on every redraw.
    readonly property var waveformBars: {
        if (!audioKind)
            return []
        const stored = modelData.audio_waveform
        const source = (stored && stored.length > 0) ? stored : syntheticWaveform()
        const target = 44
        if (source.length <= target)
            return source
        const sampled = []
        for (let i = 0; i < target; ++i)
            sampled.push(source[Math.floor(i * source.length / target)])
        return sampled
    }

    function syntheticWaveform() {
        const id = String(modelData.id || "")
        let seed = 7
        for (let i = 0; i < id.length; ++i)
            seed = (seed * 31 + id.charCodeAt(i)) % 2147483647
        const bars = []
        for (let i = 0; i < 40; ++i) {
            seed = (seed * 48271) % 2147483647
            bars.push(22 + (seed % 68))
        }
        return bars
    }

    function formatClock(milliseconds) {
        const total = Math.max(0, Math.round(milliseconds / 1000))
        const minutes = Math.floor(total / 60)
        const seconds = total % 60
        return minutes + ":" + (seconds < 10 ? "0" : "") + seconds
    }

    function clampPopupX(popup, value) {
        return Math.max(8, Math.min(popup.parent.width - popup.width - 8, value))
    }

    function clampPopupY(popup, value) {
        const shownHeight = Math.max(popup.height, popup.implicitHeight)
        return Math.max(8, Math.min(popup.parent.height - shownHeight - 8, value))
    }

    // Menus contain hundreds of objects. Keep them out of the scrolling hot
    // path and construct them synchronously only for the message being used.
    readonly property var contextMenu: actionsLoader.item ? actionsLoader.item.contextMenu : null
    readonly property var quickReactionPopup: actionsLoader.item ? actionsLoader.item.quickReactionPopup : null
    readonly property var fullReactionPicker: actionsLoader.item ? actionsLoader.item.fullReactionPicker : null
    readonly property var reactionDetailsPopup: actionsLoader.item ? actionsLoader.item.reactionDetailsPopup : null
    property string actionMessageId: ""

    function ensureActions() {
        actionMessageId = String(modelData.id || "")
        actionsLoader.active = true
    }

    function releaseActions() {
        closeActionPopups()
        actionsLoader.active = false
        actionMessageId = ""
    }

    ListView.onPooled: releaseActions()

    function openMessageMenuAt(x, y) {
        ensureActions()
        contextMenu.capturedSelection = bodyText.selectedText
        const messageId = actionMessageId
        // Visibility-dependent rows change the popup's implicit height. Let
        // those bindings settle before positioning so the bottom clamp uses
        // the complete menu rather than an earlier, shorter action set.
        Qt.callLater(function() {
            if (!contextMenu || actionMessageId !== messageId)
                return
            try {
                openMessagePopups(x, y)
            } catch (error) {
                // Both popups open from one callback, so an exception halfway
                // through leaves the menu up and the reaction row missing -
                // which is what the interface looks like on CI.
                console.warn("could not open the message popups:", error)
            }
        })
    }

    function openMessagePopups(x, y) {
        ensureActions()
        {
            contextMenu.x = clampPopupX(contextMenu, x)
            contextMenu.y = clampPopupY(contextMenu, y)
            contextMenu.open()

            quickReactionPopup.pairedWithMenu = true
            positionMessagePopups()
            quickReactionPopup.open()
            Qt.callLater(root.positionMessagePopups)
        }
    }

    function positionMessagePopups() {
        if (!contextMenu || !contextMenu.visible || !quickReactionPopup.pairedWithMenu)
            return
        // The menu's visibility-dependent rows are polished during open(), and
        // WhatsAppMenuPopup clamps it again afterwards. Follow those final bounds
        // rather than leaving the tray at the menu's original click position.
        const gap = 6
        const margin = 8
        const menuHeight = Math.max(contextMenu.height, contextMenu.implicitHeight)
        const trayHeight = quickReactionPopup.height
        const bottom = contextMenu.parent.height - margin
        contextMenu.x = clampPopupX(contextMenu, contextMenu.x)
        contextMenu.y = clampPopupY(contextMenu, contextMenu.y)
        let trayY = contextMenu.y - trayHeight - gap
        if (trayY < margin) {
            trayY = contextMenu.y + menuHeight + gap
            if (trayY + trayHeight > bottom) {
                // Neither side fits at the current anchor. Move the pair, not
                // just the tray: an independent clamp would cover menu actions.
                contextMenu.y = margin + trayHeight + gap
                trayY = margin
            }
        }
        quickReactionPopup.x = clampPopupX(
            quickReactionPopup, contextMenu.x + contextMenu.width - quickReactionPopup.width)
        quickReactionPopup.y = trayY
    }

    function openMessageMenuFromButton() {
        ensureActions()
        const mapped = messageMenuButton.mapToItem(
            contextMenu.parent, messageMenuButton.width, messageMenuButton.height)
        openMessageMenuAt(mapped.x - contextMenu.width, mapped.y + 2)
    }

    function openReactionTray(anchorItem) {
        ensureActions()
        contextMenu.close()
        fullReactionPicker.close()
        quickReactionPopup.pairedWithMenu = false
        const mapped = anchorItem.mapToItem(
            quickReactionPopup.parent, anchorItem.width / 2, anchorItem.height / 2)
        const preferredX = root.modelData.from_me
            ? mapped.x - quickReactionPopup.width : mapped.x
        let preferredY = mapped.y - quickReactionPopup.height / 2
        quickReactionPopup.x = clampPopupX(quickReactionPopup, preferredX)
        quickReactionPopup.y = clampPopupY(quickReactionPopup, preferredY)
        quickReactionPopup.open()
    }

    function openFullReactionPicker() {
        ensureActions()
        const preferredX = quickReactionPopup.x + quickReactionPopup.width - fullReactionPicker.width
        let preferredY = quickReactionPopup.y + quickReactionPopup.height + 6
        if (preferredY + fullReactionPicker.height > fullReactionPicker.parent.height - 8)
            preferredY = quickReactionPopup.y - fullReactionPicker.height - 6
        quickReactionPopup.pairedWithMenu = false
        contextMenu.close()
        quickReactionPopup.close()
        fullReactionPicker.x = clampPopupX(fullReactionPicker, preferredX)
        fullReactionPicker.y = clampPopupY(fullReactionPicker, preferredY)
        fullReactionPicker.open()
    }

    // WhatsApp Web opens the badge into a list of who reacted and with what,
    // grouped by emoji, with the reader's own reaction offered for removal.
    function openReactionDetails() {
        if (root.reactionSummary.length === 0)
            return
        closeActionPopups()
        ensureActions()
        reactionDetailsPopup.shownEmoji = ""
        const mapped = reactionsFlow.mapToItem(
            reactionDetailsPopup.parent, 0, reactionsFlow.height)
        const preferredX = root.modelData.from_me
            ? mapped.x + reactionsFlow.width - reactionDetailsPopup.width : mapped.x
        reactionDetailsPopup.x = clampPopupX(reactionDetailsPopup, preferredX)
        reactionDetailsPopup.y = clampPopupY(reactionDetailsPopup, mapped.y + 6)
        reactionDetailsPopup.open()
    }

    function reactWith(emoji) {
        backend.reactMessage(root.modelData.id, root.modelData.sender_jid || "", emoji)
        closeActionPopups()
        // A reaction ends the phone's selection it was chosen from.
        if (selectionActive && selected)
            selectionToggled(modelData)
    }

    // The reaction pill just above a held message on a phone, at its side.
    function openSelectionReactions() {
        ensureActions()
        contextMenu.close()
        fullReactionPicker.close()
        quickReactionPopup.pairedWithMenu = false
        const top = bubble.mapToItem(quickReactionPopup.parent, 0, 0)
        const preferredX = root.modelData.from_me ? top.x + bubble.width - quickReactionPopup.width : top.x
        let preferredY = top.y - quickReactionPopup.height - 6
        if (preferredY < 8)
            preferredY = top.y + bubble.height + 6
        quickReactionPopup.x = clampPopupX(quickReactionPopup, preferredX)
        quickReactionPopup.y = clampPopupY(quickReactionPopup, preferredY)
        quickReactionPopup.open()
    }

    function closeActionPopups() {
        if (contextMenu) contextMenu.close()
        if (quickReactionPopup) quickReactionPopup.close()
        if (fullReactionPicker) fullReactionPicker.close()
        if (reactionDetailsPopup) reactionDetailsPopup.close()
    }

    // A change of the chat's disappearing timer is a notice in the chat's
    // flow, as WhatsApp's apps show it, not a bubble. A deleted message
    // ("system") is a bubble but, like a notice, offers nothing to do.
    readonly property bool timerNotice: modelData.kind === "timer"
    readonly property bool noticeRow: modelData.kind === "system" || timerNotice
    // Who changed it, as the chat names them: "You", the saved name, the
    // name they gave themselves, or their number.
    readonly property string timerNoticeWho: {
        if (!timerNotice)
            return ""
        if (modelData.from_me)
            return qsTr("You")
        const jid = String(modelData.sender_jid || "")
        const user = jid.indexOf("@") > 0 ? jid.substring(0, jid.indexOf("@")) : jid
        const number = jid.endsWith("@s.whatsapp.net") ? "+" + user : ""
        if (!String(modelData.chat_jid || "").endsWith("@g.us") && chatTitle !== "")
            return /^[0-9]{6,}$/.test(chatTitle) ? "+" + chatTitle : chatTitle
        // As a group names a writer: their saved name, else their number.
        return String(modelData.sender_contact || "") || String(modelData.sender_phone || "")
            || String(modelData.sender_name || "") || number || qsTr("Someone")
    }
    function timerDuration(seconds) {
        if (seconds === 86400)
            return qsTr("24 hours")
        if (seconds === 604800)
            return qsTr("7 days")
        if (seconds === 7776000)
            return qsTr("90 days")
        if (seconds % 86400 === 0)
            return qsTr("%n day(s)", "", seconds / 86400)
        return qsTr("%n hour(s)", "", Math.max(1, Math.round(seconds / 3600)))
    }
    // Markup only for the bold "Change timer"; the name is escaped.
    readonly property string timerNoticeWords: {
        if (!timerNotice)
            return ""
        const who = Theme.escapeHtml(timerNoticeWho)
        const seconds = Number(modelData.timer_seconds || 0)
        if (seconds <= 0)
            return qsTr("%1 turned off disappearing messages.").arg(who)
        return qsTr("%1 turned on disappearing messages. New messages will disappear from this chat %2 after they're sent, except when kept.")
            .arg(who).arg(timerDuration(seconds))
    }

    // The first message of a calendar day carries the date above it, which is
    // where WhatsApp Web puts one day's end and the next one's start.
    readonly property bool startsDay: Boolean(modelData.starts_day)
    // Set by the chat on its oldest message once nothing older is left: on a
    // phone that message carries WhatsApp's encryption notice under its date.
    property bool startsChat: false
    // Channels are not end-to-end encrypted, so they have none.
    readonly property bool encryptionNoticeShown: startsChat && touchFirst
        && !String(modelData.chat_jid || "").endsWith("@newsletter")
    // A bubble after another from the same writer: no tail, as in WhatsApp.
    readonly property bool continuesRun: Boolean(modelData.continues_run)
    // The notice sits in the date's space, so everything below moves down.
    readonly property real daySeparatorHeight: (startsDay ? 42 : 0)
        + (encryptionNoticeShown ? encryptionNotice.height + 10 : 0)
    readonly property int unreadCount: actionsEnabled ? Number(modelData.unread_separator_count || 0) : 0
    readonly property real unreadSeparatorHeight: unreadCount > 0 ? 52 : 0
    // WhatsApp's app keeps one writer's run about 3 apart and leaves about 12
    // before the next writer's run.
    // On the desktop, Web's 12 px under a timer notice: the notice keeps 4,
    // the list's spacing is 1.
    readonly property real runGap: touchFirst && !continuesRun ? 9
        : !touchFirst && !noticeRow && Boolean(modelData.follows_notice) ? 7 : 0
    // Room above and below a timer notice's chip: Web's 12 px between items
    // and 20 above the composer on the desktop, the app's on a phone.
    readonly property real noticeAbove: touchFirst ? 6 : 7
    readonly property real noticeBelow: touchFirst ? 6 : 4
    // WhatsApp's app, in a group: the writer's picture beside the first
    // bubble of their run, and each of their bubbles moved in after it.
    readonly property bool senderPictureShown: touchFirst && !modelData.from_me && !noticeRow
        && String(modelData.chat_jid || "").endsWith("@g.us")
    property string fetchedSenderPicture: ""
    property string fetchedSenderPictureFor: ""
    readonly property string senderPicture: String(modelData.sender_avatar_path || "")
        || (fetchedSenderPictureFor !== "" && fetchedSenderPictureFor === String(modelData.sender_jid || "")
            ? fetchedSenderPicture : "")
    readonly property real incomingIndent: senderPictureShown ? 48 : sideMargin

    width: ListView.view ? ListView.view.width : 640
    implicitHeight: root.daySeparatorHeight + root.unreadSeparatorHeight
        + (timerNotice ? timerNoticeChip.height + noticeAbove + noticeBelow
           : root.runGap + bubble.implicitHeight + (reactionsFlow.visible ? 24 : touchFirst ? 2 : 4))

    Rectangle {
        id: daySeparator
        objectName: "messageDaySeparator"
        visible: root.startsDay
        height: visible ? 26 : 0
        width: daySeparatorLabel.implicitWidth + 24
        x: Math.round((root.width - width) / 2)
        y: 8
        radius: 8
        color: Theme.daySeparator
        Label {
            id: daySeparatorLabel
            objectName: "messageDaySeparatorLabel"
            anchors.centerIn: parent
            text: RowTime.daySeparator(root.modelData.timestamp)
            color: Theme.textMuted
            font.pixelSize: 13
            Accessible.name: text
        }
    }

    Rectangle {
        id: encryptionNotice
        objectName: "encryptionNotice"
        visible: root.encryptionNoticeShown
        // About 39 points in from each side, as in the app.
        width: Math.min(root.width - 78, encryptionNoticeText.implicitWidth + 24)
        height: visible ? encryptionNoticeText.height + 16 : 0
        x: Math.round((root.width - width) / 2)
        y: root.startsDay ? 42 : 8
        radius: 8
        color: Theme.encryptionNotice
        // Where the centred first line starts, for the lock in front of it.
        property real firstLineWidth: 0

        Label {
            id: encryptionNoticeText
            objectName: "encryptionNoticeText"
            x: 12
            y: 8
            width: Math.min(implicitWidth, encryptionNotice.width - 24)
            textFormat: Text.StyledText
            // The no-break spaces keep room for the lock.
            text: "&nbsp;&nbsp;&nbsp;&nbsp;"
                + qsTr("Messages and calls are end-to-end encrypted. Only people in this chat can read, listen to, or share them.")
                + " <b>" + qsTr("Learn more") + "</b>"
            color: Theme.encryptionNoticeText
            font.pixelSize: 13
            wrapMode: Text.Wrap
            horizontalAlignment: Text.AlignHCenter
            onLineLaidOut: line => {
                if (line.number === 0)
                    encryptionNotice.firstLineWidth = line.implicitWidth
            }
        }

        TintedIcon {
            objectName: "encryptionNoticeLock"
            x: encryptionNoticeText.x + Math.max(0, (encryptionNoticeText.width - encryptionNotice.firstLineWidth) / 2)
            // A small filled lock, as tall as the capitals, as in the app.
            y: encryptionNoticeText.y + 1.5
            width: 12
            height: 12
            source: Qt.resolvedUrl("icons/lock-filled.svg")
            tint: Theme.encryptionNoticeText
        }

        TapHandler {
            onTapped: Qt.openUrlExternally("https://www.whatsapp.com/security")
        }
        Accessible.role: Accessible.Link
        Accessible.name: qsTr("Messages and calls are end-to-end encrypted. Learn more")
    }

    // A change of the timer, as in WhatsApp's app: a dashed clock before the
    // words on the date chip's colour, the same grey bold "Change timer" at
    // the end, and a tap opens the chat's timer.
    Rectangle {
        id: timerNoticeChip
        objectName: "timerNotice"
        visible: root.timerNotice
        // Web's notice is at most 480 px wide, its words wrapped inside.
        width: Math.min(root.width - 78, 480, timerNoticeText.implicitWidth + 24)
        height: visible ? timerNoticeText.height + 12 : 0
        x: Math.round((root.width - width) / 2)
        y: root.daySeparatorHeight + root.unreadSeparatorHeight + root.noticeAbove
        radius: 8
        color: Theme.daySeparator
        // Where the centred first line starts, for the clock in front of it.
        property real firstLineWidth: 0

        Label {
            id: timerNoticeText
            objectName: "timerNoticeText"
            x: 12
            y: 6
            width: Math.min(implicitWidth, timerNoticeChip.width - 24)
            textFormat: Text.StyledText
            // The no-break spaces keep room for the clock.
            text: root.timerNotice ? "&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;" + root.timerNoticeWords
                + " <b>" + qsTr("Change timer") + "</b>" : ""
            color: Theme.textMuted
            font.pixelSize: 13
            wrapMode: Text.Wrap
            horizontalAlignment: Text.AlignHCenter
            onLineLaidOut: line => {
                if (line.number === 0)
                    timerNoticeChip.firstLineWidth = line.implicitWidth
            }
        }

        TintedIcon {
            objectName: "timerNoticeClock"
            x: timerNoticeText.x + Math.max(0, (timerNoticeText.width - timerNoticeChip.firstLineWidth) / 2)
            y: timerNoticeText.y + 1.5
            width: 12
            height: 12
            source: Qt.resolvedUrl("icons/clock-dashed.svg")
            tint: Theme.textMuted
        }

        TapHandler {
            enabled: root.actionsEnabled && !root.selectionActive
            onTapped: root.timerNoticeTapped()
        }
        Accessible.role: Accessible.Button
        Accessible.name: root.timerNoticeWho + " " + (Number(root.modelData.timer_seconds || 0) > 0
            ? qsTr("turned on disappearing messages") : qsTr("turned off disappearing messages")) + ". " + qsTr("Change timer")
    }

    Rectangle {
        id: unreadSeparator
        objectName: "messageUnreadSeparator"
        visible: root.unreadCount > 0
        x: 0
        y: root.daySeparatorHeight
        width: root.width
        height: 44
        color: Theme.unreadSeparatorBand

        Rectangle {
            anchors.centerIn: parent
            width: Math.min(parent.width - 16, unreadLabel.implicitWidth + 28)
            height: 32
            radius: height / 2
            color: Theme.unreadSeparator

            Label {
                id: unreadLabel
                objectName: "messageUnreadSeparatorLabel"
                anchors.centerIn: parent
                width: Math.min(implicitWidth, parent.width - 20)
                text: root.unreadCount === 1 ? qsTr("1 unread message")
                    : qsTr("%1 unread messages").arg(root.unreadCount)
                font.pixelSize: 12
                font.weight: Font.DemiBold
                color: Theme.unreadSeparatorText
                elide: Text.ElideRight
                Accessible.role: Accessible.StaticText
                Accessible.name: text
            }
        }
    }

    // Attachments that arrived through history synchronisation carry no file,
    // so the conversation fetches the ones it is showing. The view only builds
    // delegates near the viewport, which bounds how much is pulled at once.
    // Videos and documents are allowed to be larger than pictures, but not
    // unlimited: nobody wants a conversation to pull a gigabyte in the
    // background because it scrolled past.
    readonly property int autoDownloadCeiling: {
        switch (modelData.kind) {
        case "image":
        case "sticker": return 8 * 1024 * 1024
        case "video":
        case "document": return 25 * 1024 * 1024
        default: return 0
        }
    }
    readonly property bool needsAutoDownload: autoDownloadCeiling > 0 && !hasMedia
        && Number(modelData.media_size || 0) <= autoDownloadCeiling
    function fetchMediaIfNeeded() {
        if ((needsAutoDownload || (stickerPreviewFailed && actionsEnabled && !modelData.revoked
                && Number(modelData.media_size || 0) <= autoDownloadCeiling)) && modelData.id)
            backend.ensureMedia(modelData.id)
    }
    onStickerPreviewFailedChanged: if (stickerPreviewFailed) fetchMediaIfNeeded()
    Connections {
        target: backend
        function onMediaReady(messageId, path) {
            if (root.stickerKind && messageId === root.modelData.id)
                ++root.stickerRevision
        }
    }
    Component.onCompleted: {
        fetchMediaIfNeeded()
        requestVideoPoster()
    }
    onModelDataChanged: {
        if (actionMessageId !== "" && actionMessageId !== String(modelData.id || ""))
            releaseActions()
        fetchMediaIfNeeded()
        // A reused row must not keep the poster of the message it showed before.
        videoPoster = ({})
        requestVideoPoster()
    }

    Avatar {
        id: senderPictureItem
        objectName: "senderAvatar"
        visible: root.senderPictureShown && !root.continuesRun
        diameter: 28
        x: 6
        y: bubble.y
        jid: String(root.modelData.sender_jid || "")
        title: senderLabel.text
        source: Theme.fileUrl(root.senderPicture)
        // A picture not here yet is fetched once it is to be drawn, as the
        // member list fetches its pictures.
        readonly property string wanted: visible && root.senderPicture === "" ? jid : ""
        onWantedChanged: if (wanted !== "") backend.refreshChatAvatar(wanted)
        Component.onCompleted: if (wanted !== "") backend.refreshChatAvatar(wanted)
        TapHandler {
            enabled: root.actionsEnabled && !root.selectionActive
            onTapped: root.openSenderChat()
        }
    }

    Connections {
        target: backend
        enabled: root.senderPictureShown
        function onChatAvatarFetched(jid, path, error) {
            if (path !== "" && jid === String(root.modelData.sender_jid || "")) {
                root.fetchedSenderPictureFor = jid
                root.fetchedSenderPicture = path
            }
        }
    }

    Rectangle {
        id: bubble
        objectName: "messageBubble"
        visible: !root.timerNotice
        transform: Translate { x: root.swipeOffset }
        implicitWidth: root.contentWidth + 2 * root.horizontalPadding
        width: implicitWidth
        // The meta line is placed rather than stacked, so a short message can
        // keep its timestamp beside the text instead of below it.
        implicitHeight: messageContent.implicitHeight + 14 + (root.metaBeside || root.pollKind ? 0 : metaRow.height + 2)
        // Positioned, never anchored. Anchoring one side or the other by
        // sender needs two bindings, and they do not change together: while a
        // reused delegate is rebound to a message from the other side, both
        // anchors are set for an instant. That stretches the bubble across the
        // conversation and discards its width binding for good.
        x: root.modelData.from_me ? Math.max(0, root.width - width - root.sideMargin) : root.incomingIndent
        y: root.daySeparatorHeight + root.unreadSeparatorHeight + root.runGap
        color: root.stickerKind
            ? "transparent"
            : (root.modelData.from_me ? Theme.outgoingBubble : Theme.incomingBubble)
        radius: Theme.radiusLarge
        // The corner the tail grows out of is square in WhatsApp Web, and the
        // tail continues the bubble's own top edge. Rounding it left the tail
        // hanging beside the bubble with a notch between the two.
        topLeftRadius: (messageTail.visible && !root.modelData.from_me) ? 0 : radius
        topRightRadius: (messageTail.visible && root.modelData.from_me) ? 0 : radius
        border.color: root.navigationHighlighted && !root.touchFirst ? Theme.primary : Theme.bubbleBorder
        border.width: root.navigationHighlighted && !root.touchFirst ? 2 : ((root.modelData.from_me || root.stickerKind) ? 0 : 1)

        HoverHandler { id: bubbleHover }

        Canvas {
            id: messageTail
            objectName: "messageTail"
            // Measured off WhatsApp Web at a 1.25 device scale: the tail is 8
            // device pixels wide and 14 tall, and its flat edge is the bubble's
            // own top edge.
            width: 6.4
            height: 11.2
            y: 0
            x: root.modelData.from_me ? bubble.width : -width
            property color fillColor: bubble.color
            property color edgeColor: bubble.border.width > 0 ? bubble.border.color : bubble.color
            visible: !root.noticeRow && !root.stickerKind && !root.continuesRun

            renderStrategy: Canvas.Immediate
            antialiasing: true
            onFillColorChanged: requestPaint()
            onEdgeColorChanged: requestPaint()
            onPaint: {
                const ctx = getContext("2d")
                ctx.reset()
                ctx.clearRect(0, 0, width, height)
                ctx.fillStyle = fillColor
                ctx.beginPath()
                if (root.modelData.from_me) {
                    ctx.moveTo(0, 0)
                    ctx.lineTo(width, 0)
                    ctx.lineTo(0, height)
                } else {
                    ctx.moveTo(width, 0)
                    ctx.lineTo(0, 0)
                    ctx.lineTo(width, height)
                }
                ctx.closePath()
                ctx.fill()
                // A received bubble is outlined, so the tail has to carry that
                // line along its two outer edges or the outline stops dead at
                // the corner.
                if (bubble.border.width > 0) {
                    ctx.strokeStyle = edgeColor
                    ctx.lineWidth = bubble.border.width
                    ctx.beginPath()
                    if (root.modelData.from_me) {
                        ctx.moveTo(width, 0)
                        ctx.lineTo(0, height)
                    } else {
                        ctx.moveTo(0, 0)
                        ctx.lineTo(width, height)
                    }
                    ctx.stroke()
                }
            }
        }

        Label {
            objectName: "voiceDuration"
            // Recordings synced from history before lengths were stored report
            // nothing; showing "0:00" would just be wrong.
            visible: root.audioKind && (root.playingThis || Number(root.modelData.media_duration || 0) > 0)
            x: root.horizontalPadding
            y: bubble.height - height - 6
            text: root.playingThis && Playback.duration > 0
                ? root.formatClock(Playback.position)
                : root.formatClock(Number(root.modelData.media_duration || 0) * 1000)
            color: Theme.textMuted
            font.pixelSize: root.metaFontSize
        }

        Row {
            id: metaRow
            readonly property color colour: root.modelData.from_me ? Theme.bubbleTimeOutgoing : Theme.bubbleTimeIncoming
            spacing: 4
            x: bubble.width - width - root.horizontalPadding
            // A poll keeps its time above the divider and "View votes".
            y: bubble.height - height - 6 - (root.pollKind && pollBubble.item ? pollBubble.item.footerHeight : 0)

            // WhatsApp Web marks a starred message with a small star next to
            // the clock, which is the only place the state is visible once the
            // menu is closed.
            TintedIcon {
                objectName: "starredMark"
                visible: Boolean(root.modelData.starred)
                width: root.metaFontSize
                height: root.metaFontSize
                source: Qt.resolvedUrl("icons/star-filled.svg")
                tint: metaRow.colour
                anchors.verticalCenter: parent.verticalCenter
            }
            Label {
                objectName: "editedMark"
                visible: Boolean(root.modelData.edited)
                // WhatsApp's app and Web both write "Edited" before the time.
                text: qsTr("Edited")
                color: metaRow.colour
                font.pixelSize: root.metaFontSize
                anchors.verticalCenter: parent.verticalCenter
            }
            Label {
                objectName: "messageTime"
                text: RowTime.clock(new Date(root.modelData.timestamp))
                color: metaRow.colour
                font.pixelSize: root.metaFontSize
                anchors.verticalCenter: parent.verticalCenter
            }
            ReadReceipt {
                objectName: "readReceipt"
                // A message deleted for everyone has no ticks, on Web or in the app.
                visible: Boolean(root.modelData.from_me) && !root.modelData.revoked
                status: root.modelData.status || ""
                unseenColour: metaRow.colour
                anchors.verticalCenter: parent.verticalCenter
            }
        }

        Column {
            id: messageContent
            x: root.horizontalPadding
            y: 7
            width: root.contentWidth
            spacing: 3

            Label {
                id: senderLabel
                objectName: "senderLabel"
                // Only a group needs to say who is talking. Repeating the other
                // person's name above every message in a one-to-one chat is
                // noise, and WhatsApp does not do it.
                // A group bubble is always labelled, as WhatsApp Web labels it.
                // Older synced messages can arrive with no push name at all, and
                // a blank line above the bubble reads as a rendering fault, so
                // the number stands in until the name is known.
                readonly property string senderNumber: {
                    const jid = String(root.modelData.sender_jid || "")
                    const user = jid.indexOf("@") > 0 ? jid.substring(0, jid.indexOf("@")) : jid
                    return /^[0-9]{6,}$/.test(user) ? "+" + user : ""
                }
                // On a phone, once per run, as WhatsApp's app names them.
                visible: !root.modelData.from_me && text.length > 0
                    && String(root.modelData.chat_jid || "").endsWith("@g.us")
                    && !(root.touchFirst && root.continuesRun)
                width: root.contentWidth
                // The name this phone saved them under, as the chat list and
                // the members use. Someone it has not saved is, on a phone,
                // "~" and their own name with their number after it, as
                // WhatsApp's app writes them.
                readonly property string savedName: String(root.modelData.sender_contact || "")
                readonly property string ownName: String(root.modelData.sender_name || "")
                readonly property string otherNumber: root.touchFirst && savedName === "" && ownName !== ""
                    ? String(root.modelData.sender_phone || "") : ""
                readonly property bool rightAligned: effectiveHorizontalAlignment === Text.AlignRight
                text: savedName || (root.touchFirst && ownName !== "" ? "~\u00a0" + ownName : ownName) || senderNumber
                // A name is whatever its owner typed: never markup.
                textFormat: Text.PlainText
                leftPadding: senderPhoneLabel.visible && rightAligned ? senderPhoneLabel.implicitWidth + 6 : 0
                rightPadding: senderPhoneLabel.visible && !rightAligned ? senderPhoneLabel.implicitWidth + 6 : 0
                // Each writer in their own colour, as WhatsApp does (#48).
                color: Theme.senderColor(root.modelData.sender_jid)
                font.pixelSize: 12
                font.weight: Font.DemiBold
                elide: Text.ElideRight
                maximumLineCount: 1

                MouseArea {
                    id: senderNameButton
                    objectName: "senderNameButton"
                    // Only over the name itself. The label is as wide as the
                    // bubble, and a click on the empty half of that line is
                    // not a click on anybody.
                    width: Math.min(senderLabel.contentWidth, senderLabel.width)
                    height: senderLabel.height
                    x: senderLabel.effectiveHorizontalAlignment === Text.AlignRight
                        ? senderLabel.width - width : 0
                    enabled: root.actionsEnabled && !root.selectionActive
                        && String(root.modelData.sender_jid || "") !== ""
                    cursorShape: enabled ? Qt.PointingHandCursor : Qt.ArrowCursor
                    onClicked: root.openSenderChat()
                }

                Label {
                    id: senderPhoneLabel
                    objectName: "senderPhoneLabel"
                    visible: senderLabel.otherNumber !== ""
                    text: senderLabel.otherNumber
                    textFormat: Text.PlainText
                    color: Theme.textMuted
                    font.pixelSize: 12
                    x: senderLabel.rightAligned ? 0
                        : senderLabel.leftPadding + Math.min(senderLabel.contentWidth, senderLabel.width - senderLabel.rightPadding) + 6
                    anchors.baseline: parent.baseline

                    // WhatsApp's app opens the same sheet from the number as
                    // from the name.
                    MouseArea {
                        objectName: "senderPhoneButton"
                        anchors.fill: parent
                        enabled: senderNameButton.enabled
                        onClicked: root.openSenderChat()
                    }
                }
            }

            // A forward is labelled rather than shown as a quote: the reader
            // needs to know the words are not the sender's own. WhatsApp
            // switches to "Forwarded many times" once a chain gets long.
            Row {
                id: forwardedMark
                objectName: "forwardedMark"
                spacing: 4
                visible: Number(root.modelData.forwarding_score || 0) > 0
                height: visible ? forwardedLabel.implicitHeight : 0
                TintedIcon {
                    width: 13
                    height: 13
                    source: Qt.resolvedUrl("icons/forward.svg")
                    tint: Theme.textMuted
                    anchors.verticalCenter: parent.verticalCenter
                }
                Label {
                    id: forwardedLabel
                    objectName: "forwardedLabel"
                    text: Number(root.modelData.forwarding_score || 0) >= 5
                        ? qsTr("Forwarded many times")
                        : qsTr("Forwarded")
                    color: Theme.textMuted
                    font.pixelSize: 12
                    font.italic: true
                    anchors.verticalCenter: parent.verticalCenter
                }
            }

            Rectangle {
                id: replyBox
                visible: root.hasReply
                // What the quoted message would need if it were not elided.
                readonly property real naturalWidth: Math.max(replySender.implicitWidth, replyLabel.implicitWidth + (root.modelData.reply_view_once ? 21 : 0)) + 19
                width: root.contentWidth
                height: visible ? Math.max(44, replyPreviewColumn.implicitHeight + 10) : 0
                color: root.modelData.from_me ? Theme.replyBackgroundOutgoing : Theme.replyBackgroundIncoming
                radius: 5
                Rectangle {
                    anchors.left: parent.left
                    anchors.top: parent.top
                    anchors.bottom: parent.bottom
                    objectName: "replyQuoteBar"
                    width: 4
                    radius: 2
                    color: replySender.groupQuote ? replySender.writerColour
                        : root.modelData.reply_from_me ? Theme.replyOwnBar
                        : replySender.directChat ? Theme.replyOtherBar : Theme.primary
                }
                Column {
                    id: replyPreviewColumn
                    anchors.left: parent.left
                    anchors.leftMargin: 11
                    anchors.right: parent.right
                    anchors.rightMargin: 8
                    anchors.verticalCenter: parent.verticalCenter
                    spacing: 1
                    Label {
                        id: replySender
                        objectName: "replyQuoteSender"
                        width: parent.width
                        // In a one-to-one chat the other writer is the chat's
                        // person, named as its title names them (the saved
                        // name), as the reply strip names them too.
                        readonly property bool directChat: !String(root.modelData.chat_jid || "").endsWith("@g.us")
                            && String(backend.selectedChat.jid || "") === String(root.modelData.chat_jid || "")
                        // In a group on a phone, as WhatsApp's app names the
                        // quoted writer: the saved name, or "~" and their own
                        // name with their number after it in grey, all in the
                        // writer's colour.
                        readonly property bool groupQuote: root.touchFirst && !root.modelData.reply_from_me
                            && String(root.modelData.chat_jid || "").endsWith("@g.us")
                            && String(root.modelData.reply_sender_jid || "") !== ""
                        readonly property string savedName: String(root.modelData.reply_sender_contact || "")
                        readonly property string ownName: String(root.modelData.reply_sender || "")
                        readonly property string number: String(root.modelData.reply_sender_phone || "")
                        // Without the quoted message here its own name is unknown
                        // and the number stands in for it.
                        readonly property bool namedByNumber: ownName === "" || /^[+\d]/.test(ownName)
                        // On the desktop, as on WhatsApp Web, someone not saved is
                        // quoted by the number with "~" and their own name after it.
                        readonly property string directPushName: directChat && !root.touchFirst && !root.modelData.reply_from_me
                            && backend.selectedChat.unsaved_number ? String(backend.selectedChat.push_name || "") : ""
                        // The grey words after the name.
                        readonly property string aside: groupQuote && savedName === "" && !namedByNumber ? number
                            : directPushName !== "" ? "~\u00a0" + directPushName : ""
                        readonly property color writerColour: Theme.senderColor(root.modelData.reply_sender_jid)
                        readonly property bool rightAligned: effectiveHorizontalAlignment === Text.AlignRight
                        text: root.modelData.reply_from_me ? qsTr("You")
                            : groupQuote ? (savedName || (namedByNumber ? number || ownName : "~\u00a0" + ownName))
                            : ((directChat ? String(backend.selectedChat.title || "") : "")
                               || root.modelData.reply_sender || qsTr("Message"))
                        textFormat: Text.PlainText
                        leftPadding: replyNumber.visible && rightAligned ? replyNumber.implicitWidth + 6 : 0
                        rightPadding: replyNumber.visible && !rightAligned ? replyNumber.implicitWidth + 6 : 0
                        color: root.modelData.reply_from_me ? Theme.replyOwnName
                            : groupQuote ? writerColour
                            : directChat ? Theme.replyOtherName : Theme.primary
                        font.pixelSize: 11
                        font.weight: Font.Medium
                        elide: Text.ElideRight

                        Label {
                            id: replyNumber
                            objectName: "replyQuoteNumber"
                            visible: replySender.aside !== ""
                            text: replySender.aside
                            textFormat: Text.PlainText
                            color: replySender.groupQuote ? Theme.textMuted
                                : root.modelData.from_me ? Theme.replyTextOutgoing : Theme.replyTextIncoming
                            font.pixelSize: 11
                            x: replySender.rightAligned ? 0
                                : replySender.leftPadding + Math.min(replySender.contentWidth, replySender.width - replySender.rightPadding) + 6
                            anchors.baseline: parent.baseline
                        }
                    }
                    Row {
                        width: parent.width
                        spacing: root.modelData.reply_view_once ? 5 : 0
                        TintedIcon {
                            visible: Boolean(root.modelData.reply_view_once)
                            width: visible ? 16 : 0
                            height: 16
                            source: Qt.resolvedUrl("icons/view-once.svg")
                            tint: Theme.textMuted
                        }
                        Label {
                            id: replyLabel
                            width: parent.width - (root.modelData.reply_view_once ? 21 : 0)
                            text: root.modelData.reply_view_once ? qsTr("View once message")
                                : Theme.emojiRichText(Theme.quotedExcerpt(
                                    root.modelData.reply_preview || qsTr("Replied message")))
                            color: root.modelData.from_me ? Theme.replyTextOutgoing : Theme.replyTextIncoming
                            font.pixelSize: 12
                            elide: Text.ElideRight
                            // The text is already cut to an excerpt: RichText
                            // honours neither of these, and a quote of a long
                            // list would otherwise fill the whole bubble.
                            maximumLineCount: Theme.quotedExcerptLines
                            wrapMode: Text.Wrap
                            textFormat: Text.RichText
                        }
                    }
                }

                Button {
                    objectName: "quotedMessagePreview"
                    anchors.fill: parent
                    flat: true
                    focusPolicy: Qt.TabFocus
                    Accessible.name: root.modelData.reply_view_once ? qsTr("View once message. Open WhatsApp on your phone.") : qsTr("Go to quoted message")
                    background: Item {}
                    contentItem: Item {}
                    onClicked: {
                        if (root.modelData.reply_view_once)
                            root.viewOnceNoticeRequested()
                        else
                            root.quotedMessageRequested(String(root.modelData.reply_to || ""))
                    }

                    HoverHandler {
                        cursorShape: Qt.PointingHandCursor
                    }
                }
            }

            Item {
                id: mediaFrame
                // A cached preview file can be missing or unreadable. Falling
                // back to the descriptive row keeps the message usable instead
                // of leaving an empty frame in the conversation.
                readonly property bool previewReady: root.hasPreview && mediaImage.status !== Image.Error
                // History synchronisation strips the poster frame from videos.
                // A downloaded video still belongs on screen as a video rather
                // than as a line of text.
                readonly property bool videoPlaceholder: root.modelData.kind === "video" && !previewReady
                readonly property bool stickerPlaceholder: root.stickerKind && !previewReady
                visible: previewReady || videoPlaceholder || stickerPlaceholder
                x: -root.mediaOutset
                width: root.mediaWidth
                height: visible ? (root.stickerKind || previewReady ? root.mediaDisplayHeight : 150) : 0

                Column {
                    visible: mediaFrame.stickerPlaceholder
                    anchors.centerIn: parent
                    width: parent.width
                    spacing: 8
                    Label {
                        objectName: "stickerUnavailable"
                        width: parent.width
                        text: root.lottieSticker ? qsTr("Animated sticker") : qsTr("Sticker unavailable")
                        textFormat: Text.PlainText
                        wrapMode: Text.Wrap
                        horizontalAlignment: Text.AlignHCenter
                        color: Theme.textMuted
                    }
                    Button {
                        objectName: "stickerRetry"
                        visible: !root.lottieSticker
                        anchors.horizontalCenter: parent.horizontalCenter
                        text: qsTr("Retry")
                        enabled: root.actionsEnabled && !root.modelData.revoked
                        Accessible.name: qsTr("Retry loading sticker")
                        onClicked: backend.downloadMedia(root.modelData.id)
                    }
                }

                Rectangle {
                    anchors.fill: parent
                    visible: mediaFrame.videoPlaceholder
                    color: Theme.dark ? "#0C1418" : "#2A3942"
                }

                Image {
                    id: mediaImage
                    objectName: "messageMedia"
                    anchors.fill: parent
                    visible: mediaFrame.previewReady && (!animationLoader.item || !animationLoader.item.hasFrame)
                    source: root.hasPreview ? Theme.fileUrl(root.previewPath)
                        + (root.stickerKind ? "#sticker-" + root.stickerRevision : "") : ""
                    fillMode: root.modelData.kind === "sticker" ? Image.PreserveAspectFit : Image.PreserveAspectCrop
                    asynchronous: true
                    cache: true
                    smooth: true
                    // Limit decoding, not the original file. The viewer still
                    // opens the full-resolution image for zooming.
                    // Error collapses the frame; deriving the decode size
                    // from that frame would reload the failed source, change
                    // status, and reopen the frame in a binding loop. These
                    // metadata-based bounds do not depend on image status.
                    sourceSize: Qt.size(Math.ceil(root.mediaWidth * root.Screen.devicePixelRatio),
                                        Math.ceil(root.mediaDisplayHeight * root.Screen.devicePixelRatio))
                    mipmap: root.previewIsThumbnail
                    Accessible.name: root.modelData.body || root.mediaLabel
                }

                Loader {
                    id: animationLoader
                    objectName: "messageAnimation"
                    anchors.fill: parent
                    active: root.animationRunning && root.hasMedia
                    sourceComponent: InlineAnimation {
                        source: Theme.fileUrl(root.animatedSticker ? root.modelData.sticker_source : root.modelData.media_path)
                        sticker: root.animatedSticker
                        onFailed: message => root.animationFailed(message)
                    }
                }

                Rectangle {
                    objectName: "mediaPlayBadge"
                    visible: (root.modelData.kind === "video" || root.animatedSticker)
                        && (!root.animationRunning || mediaOpenButton.hovered || mediaOpenButton.activeFocus)
                    anchors.centerIn: parent
                    width: root.animatedSticker ? 32 : 48
                    height: width
                    radius: width / 2
                    color: "#99000000"
                    TintedIcon {
                        anchors.centerIn: parent
                        width: root.animatedSticker ? 18 : 24
                        height: width
                        source: (root.animatedKind ? root.animationRunning : root.playingThis && Playback.playing)
                            ? Qt.resolvedUrl("icons/pause.svg") : Qt.resolvedUrl("icons/play.svg")
                        tint: "#FFFFFF"
                    }
                }

                Rectangle {
                    visible: root.gifKind
                    anchors.left: parent.left; anchors.bottom: parent.bottom; anchors.margins: 8
                    width: 32; height: 20; radius: 4
                    color: "#99000000"
                    Label { anchors.centerIn: parent; text: "GIF"; color: "white"; font.pixelSize: 11; font.bold: true }
                }

                // WhatsApp marks a video with a camera and its length in the
                // corner of the picture.
                Rectangle {
                    objectName: "videoDuration"
                    visible: root.modelData.kind === "video" && !root.gifKind
                        && Number(root.modelData.media_duration || 0) > 0
                    anchors.left: parent.left; anchors.bottom: parent.bottom; anchors.margins: 8
                    width: videoDurationRow.implicitWidth + 12; height: 20; radius: 4
                    color: "#99000000"
                    Row {
                        id: videoDurationRow
                        anchors.centerIn: parent
                        spacing: 4
                        TintedIcon {
                            anchors.verticalCenter: parent.verticalCenter
                            width: 14; height: 14
                            source: Qt.resolvedUrl("icons/video.svg")
                            tint: "#FFFFFF"
                        }
                        Label {
                            anchors.verticalCenter: parent.verticalCenter
                            text: root.formatClock(Number(root.modelData.media_duration || 0) * 1000)
                            color: "white"
                            font.pixelSize: 11
                        }
                    }
                }

                Button {
                    objectName: "mediaOverlayAction"
                    z: 2
                    visible: root.visualKind && root.modelData.kind !== "video" && !root.hasMedia
                    anchors.right: parent.right
                    anchors.bottom: parent.bottom
                    anchors.margins: 8
                    height: 26
                    padding: 9
                    text: qsTr("Download")
                    font.pixelSize: root.metaFontSize
                    Accessible.name: qsTr("Download %1").arg(root.mediaLabel)
                    contentItem: Label {
                        text: parent.text
                        color: "#FFFFFF"
                        font: parent.font
                        horizontalAlignment: Text.AlignHCenter
                        verticalAlignment: Text.AlignVCenter
                    }
                    background: Rectangle {
                        radius: height / 2
                        color: parent.down ? "#CC000000" : "#99000000"
                    }
                    onClicked: backend.downloadMedia(root.modelData.id)
                }

                Button {
                    id: mediaOpenButton
                    objectName: "messageMediaOpenArea"
                    z: 1
                    anchors.fill: parent
                    enabled: root.modelData.kind === "video" || mediaFrame.previewReady
                    Accessible.name: root.animatedKind
                        ? (root.animationRunning ? qsTr("Pause %1").arg(root.mediaLabel) : qsTr("Play %1").arg(root.mediaLabel))
                        : qsTr("View %1").arg(root.mediaLabel)
                    background: Rectangle { color: "transparent"; border.width: parent.activeFocus ? 2 : 0; border.color: Theme.primary }
                    contentItem: Item {}
                    HoverHandler { cursorShape: Qt.PointingHandCursor }
                    onClicked: root.openVisualMedia()
                }
            }

            // Voice notes and audio files play in place.
            Loader {
                id: voiceRow
                visible: root.audioKind
                active: root.audioKind
                width: root.contentWidth
                height: item ? item.implicitHeight : 0
                sourceComponent: RowLayout {
                    objectName: "voiceRow"
                    spacing: 8

                    ThemedToolButton {
                        objectName: "voicePlayButton"
                        Layout.preferredWidth: 30
                        Layout.preferredHeight: 30
                        // Solid, not an outline. The web client draws this one
                        // control filled while every other play mark in the
                        // interface is a stroke, and an outlined triangle on a
                        // recording reads as a different control.
                        iconSource: root.playingThis && Playback.playing
                            ? Qt.resolvedUrl("icons/pause-filled.svg")
                            : Qt.resolvedUrl("icons/play-filled.svg")
                        iconSize: 18
                        padding: 0
                        iconTint: root.voiceHeardByOther ? Theme.voicePlayed : Theme.text
                        Accessible.name: root.playingThis && Playback.playing
                            ? qsTr("Pause voice message")
                            : root.voiceHeard
                                ? qsTr("Play voice message, listened to")
                                : qsTr("Play voice message")
                        // WhatsApp Web draws the play control as a bare glyph on the
                        // bubble. A filled circle behind it read as a button pasted
                        // onto the message.
                        background: null
                        onClicked: Playback.start(root.modelData.id, root.modelData.media_path || "", false)
                    }

                    Item {
                        objectName: "voiceProgress"
                        Layout.fillWidth: true
                        Layout.minimumWidth: 0
                        Layout.preferredHeight: 26

                        Row {
                            id: waveform
                            objectName: "voiceWaveform"
                            anchors.left: parent.left
                            anchors.right: parent.right
                            anchors.verticalCenter: parent.verticalCenter
                            height: 24
                            spacing: 2
                            Repeater {
                                model: root.waveformBars
                                Rectangle {
                                    required property int index
                                    required property var modelData
                                    width: Math.max(1, (waveform.width - waveform.spacing * (root.waveformBars.length - 1))
                                        / Math.max(1, root.waveformBars.length))
                                    height: Math.max(3, Math.min(24, modelData * 0.24))
                                    radius: width / 2
                                    anchors.verticalCenter: parent.verticalCenter
                                    // Everything up to the handle is filled in,
                                    // the way a played recording reads.
                                    color: (index / Math.max(1, root.waveformBars.length)) <= root.voiceHandleFraction
                                        && root.voiceHandleFraction > 0
                                        ? Theme.primary
                                        : (root.modelData.from_me ? Qt.darker(Theme.outgoingBubble, 1.35) : Theme.scrollbarHandle)
                                }
                            }
                        }

                        // The handle. It is always there, at the start of a
                        // recording nobody has played yet, because it is what
                        // says a recording can be moved through at all.
                        Rectangle {
                            objectName: "voiceHandle"
                            width: 12
                            height: 12
                            radius: 6
                            color: root.voiceHeard ? Theme.voicePlayed : Theme.voiceUnplayed
                            border.width: 1
                            border.color: root.modelData.from_me ? Theme.outgoingBubble : Theme.surface
                            anchors.verticalCenter: parent.verticalCenter
                            x: Math.max(0, Math.min(parent.width - width,
                                                    parent.width * root.voiceHandleFraction - width / 2))
                        }

                        MouseArea {
                            id: voiceScrubArea
                            objectName: "voiceScrubArea"
                            anchors.fill: parent
                            cursorShape: Qt.PointingHandCursor
                            // Deliberately not preventStealing: a flick that
                            // begins on a waveform has to scroll the
                            // conversation rather than take hold of the
                            // recording. The list steals the press, the drag
                            // is cancelled, and nothing starts playing.
                            function fractionAt(x) {
                                return Math.max(0, Math.min(1, x / Math.max(1, width)))
                            }
                            onPressed: mouse => root.voiceScrub = fractionAt(mouse.x)
                            onPositionChanged: mouse => {
                                if (pressed)
                                    root.voiceScrub = fractionAt(mouse.x)
                            }
                            onCanceled: root.voiceScrub = -1
                            onReleased: mouse => {
                                const target = fractionAt(mouse.x)
                                root.voiceScrub = -1
                                Playback.seekFraction(root.modelData.id,
                                                      root.modelData.media_path || "", target)
                            }
                        }
                    }

                    Item {
                        Layout.preferredWidth: 44
                        Layout.preferredHeight: 44
                        Avatar {
                            id: voiceAvatar
                            objectName: "voiceAvatar"
                            anchors.fill: parent
                            diameter: 44
                            // While the recording plays, its place is the
                            // speed button's, as in WhatsApp.
                            visible: !voiceSpeedButton.visible
                            title: root.modelData.from_me ? root.ownTitle : root.chatTitle
                            source: root.modelData.from_me ? "" : root.chatAvatarSource
                            fallbackIdentity: Boolean(root.modelData.from_me)
                        }
                        AbstractButton {
                            id: voiceSpeedButton
                            objectName: "voiceSpeedButton"
                            visible: root.playingThis && !Playback.isVideo
                            anchors.centerIn: parent
                            width: 40
                            height: 24
                            text: Playback.voiceRate + "×"
                            Accessible.name: qsTr("Playback speed %1").arg(text)
                            onClicked: Playback.changeVoiceRate(0)
                            background: Rectangle { radius: height / 2; color: Theme.textMuted }
                            contentItem: Label {
                                text: voiceSpeedButton.text
                                color: Theme.dark ? Theme.incomingBubble : "#FFFFFF"
                                font.pixelSize: 13
                                font.weight: Font.DemiBold
                                horizontalAlignment: Text.AlignHCenter
                                verticalAlignment: Text.AlignVCenter
                            }
                        }
                    }
                }
            }

            // A shared contact, drawn the way WhatsApp Web draws one: the name
            // beside their picture, and under a rule the two things that can
            // be done with a contact somebody sent - write to them, or keep
            // them. The number itself is not shown; WhatsApp Web does not show
            // it either, and the name is what the card is about.
            Rectangle {
                id: contactCard
                objectName: "contactCard"
                visible: root.contactKind
                readonly property bool several: Number(root.modelData.contact_count || 0) > 1
                // Wide enough for the name, and never so narrow that the two
                // actions under it are squeezed. Measured against what the
                // labels ask for, never against what they are given, which
                // would bind the card's width to itself.
                readonly property real naturalWidth: Math.max(
                    Math.max(contactNameLabel.implicitWidth, contactPhoneLabel.implicitWidth) + 74,
                    contactAction.implicitWidth + contactSaveAction.implicitWidth + 16)
                width: root.contentWidth
                height: visible ? 62 + 1 + contactActions.height : 0
                radius: 6
                clip: true
                color: root.modelData.from_me ? Qt.darker(Theme.outgoingBubble, 1.06) : Theme.replyBackground

                Avatar {
                    id: contactAvatar
                    anchors.left: parent.left
                    anchors.leftMargin: 8
                    anchors.top: parent.top
                    anchors.topMargin: 10
                    width: 42
                    height: 42
                    diameter: 42
                    title: root.contactName
                    fallbackIdentity: root.contactName === ""
                }

                Column {
                    anchors.left: contactAvatar.right
                    anchors.leftMargin: 10
                    anchors.right: parent.right
                    anchors.rightMargin: 10
                    anchors.verticalCenter: contactAvatar.verticalCenter
                    spacing: 1
                    Label {
                        id: contactNameLabel
                        width: parent.width
                        text: root.contactName || qsTr("Contact")
                        color: Theme.text
                        font.pixelSize: root.captionFontSize
                        font.weight: Font.Medium
                        elide: Text.ElideRight
                    }
                    Label {
                        id: contactPhoneLabel
                        width: parent.width
                        // One card for several contacts says how many. A single
                        // contact says nothing here: WhatsApp Web shows the
                        // name alone.
                        visible: contactCard.several
                        text: contactCard.several ? qsTr("%1 contacts").arg(root.modelData.contact_count) : ""
                        color: Theme.textMuted
                        font.pixelSize: root.metaFontSize
                        elide: Text.ElideRight
                    }
                }

                Rectangle {
                    anchors.bottom: contactActions.top
                    anchors.left: parent.left
                    anchors.right: parent.right
                    height: 1
                    color: Theme.border
                }

                Row {
                    id: contactActions
                    anchors.bottom: parent.bottom
                    anchors.left: parent.left
                    anchors.right: parent.right
                    height: 38

                    // Both are offered whatever the card carries, as WhatsApp
                    // Web offers them, and both refuse a card with no number
                    // rather than dialling nothing.
                    ToolButton {
                        id: contactAction
                        objectName: "contactAction"
                        width: (parent.width - 1) / 2
                        height: parent.height
                        flat: true
                        enabled: root.contactPhone !== ""
                        text: qsTr("Message")
                        font.pixelSize: root.metaFontSize
                        contentItem: Label {
                            text: contactAction.text
                            font: contactAction.font
                            color: contactAction.enabled ? Theme.primary : Theme.textMuted
                            horizontalAlignment: Text.AlignHCenter
                            verticalAlignment: Text.AlignVCenter
                            elide: Text.ElideRight
                        }
                        Accessible.name: qsTr("Message %1").arg(root.contactName)
                        // The resolver wants digits, not the punctuation a
                        // vCard uses to make a number readable.
                        onClicked: backend.startChat(root.contactPhone.replace(/[^0-9]/g, ""))
                    }

                    Rectangle {
                        width: 1
                        height: parent.height
                        color: Theme.border
                    }

                    ToolButton {
                        id: contactSaveAction
                        objectName: "contactSaveAction"
                        width: (parent.width - 1) / 2
                        height: parent.height
                        flat: true
                        enabled: root.contactPhone !== ""
                        text: qsTr("Save contact")
                        font.pixelSize: root.metaFontSize
                        contentItem: Label {
                            text: contactSaveAction.text
                            font: contactSaveAction.font
                            color: contactSaveAction.enabled ? Theme.primary : Theme.textMuted
                            horizontalAlignment: Text.AlignHCenter
                            verticalAlignment: Text.AlignVCenter
                            elide: Text.ElideRight
                        }
                        Accessible.name: qsTr("Save %1").arg(root.contactName)
                        onClicked: backend.saveContact(root.contactPhone, root.contactName)
                    }
                }
            }

            // A shared place, with the map picture its sender included.
            Rectangle {
                id: locationCard
                objectName: "locationCard"
                visible: root.locationKind
                width: root.contentWidth
                height: visible ? (locationMap.visible ? 150 : 0) + locationText.implicitHeight + 16 : 0
                radius: 6
                clip: true
                color: root.modelData.from_me ? Qt.darker(Theme.outgoingBubble, 1.06) : Theme.replyBackground

                Image {
                    id: locationMap
                    objectName: "locationMap"
                    visible: Boolean(root.modelData.media_thumbnail) && status !== Image.Error
                    source: visible ? Theme.fileUrl(root.modelData.media_thumbnail) : ""
                    anchors.left: parent.left
                    anchors.right: parent.right
                    anchors.top: parent.top
                    height: visible ? 150 : 0
                    fillMode: Image.PreserveAspectCrop
                    asynchronous: true
                    cache: true
                    Accessible.name: qsTr("Map of the shared place")
                }

                Column {
                    id: locationText
                    anchors.left: parent.left
                    anchors.right: parent.right
                    anchors.top: locationMap.visible ? locationMap.bottom : parent.top
                    anchors.leftMargin: 10
                    anchors.rightMargin: 10
                    anchors.topMargin: 8
                    spacing: 1
                    Label {
                        width: parent.width
                        text: root.modelData.body || qsTr("Location")
                        color: Theme.text
                        font.pixelSize: root.captionFontSize
                        font.weight: Font.Medium
                        elide: Text.ElideRight
                        maximumLineCount: 2
                        wrapMode: Text.Wrap
                    }
                    Label {
                        width: parent.width
                        visible: root.hasCoordinates
                        text: Number(root.modelData.latitude || 0).toFixed(5) + ", "
                            + Number(root.modelData.longitude || 0).toFixed(5)
                        color: Theme.textMuted
                        font.pixelSize: root.metaFontSize
                        elide: Text.ElideRight
                    }
                }

                MouseArea {
                    anchors.fill: parent
                    enabled: root.hasCoordinates
                    cursorShape: enabled ? Qt.PointingHandCursor : Qt.ArrowCursor
                    // There is no map inside the application, so the place is
                    // handed to whatever the desktop uses to show maps.
                    onClicked: backend.openExternally("https://www.openstreetmap.org/?mlat="
                        + Number(root.modelData.latitude || 0) + "&mlon=" + Number(root.modelData.longitude || 0)
                        + "#map=17/" + Number(root.modelData.latitude || 0) + "/" + Number(root.modelData.longitude || 0))
                }
            }

            Loader {
                id: documentCard
                active: root.documentKind
                visible: active
                x: -root.mediaOutset
                width: root.contentWidth + 2 * root.mediaOutset
                sourceComponent: DocumentCard {
                    message: root.modelData
                    enabled: root.actionsEnabled && !root.selectionActive && !root.modelData.revoked
                }
            }

            RowLayout {
                id: fileRow
                // Files that have no picture of their own keep the descriptive
                // row; a photo or video only falls back to it without a preview.
                visible: (root.mediaKind && !root.audioKind && !root.documentKind && !mediaFrame.visible)
                    || root.modelData.kind === "event"
                width: root.contentWidth
                spacing: 8
                Rectangle {
                    Layout.preferredWidth: 30
                    Layout.preferredHeight: 30
                    radius: 15
                    color: Theme.surfaceMuted
                    TintedIcon {
                        anchors.centerIn: parent
                        width: 18
                        height: 18
                        source: root.modelData.kind === "video" ? Qt.resolvedUrl("icons/play.svg")
                            : root.modelData.kind === "document" ? Qt.resolvedUrl("icons/document.svg")
                            : root.modelData.kind === "event" ? Qt.resolvedUrl("icons/calendar.svg")
                            : Qt.resolvedUrl("icons/gallery.svg")
                        tint: Theme.icon
                    }
                }
                Label {
                    Layout.fillWidth: true
                    Layout.minimumWidth: 0
                    text: root.mediaLabel
                    color: Theme.text
                    font.pixelSize: root.captionFontSize
                    font.weight: Font.Medium
                    elide: Text.ElideRight
                }
                ToolButton {
                    objectName: "interactiveMessageAction"
                    visible: root.modelData.kind === "event"
                    text: qsTr("View event")
                    enabled: root.actionsEnabled && !root.selectionActive && !root.modelData.revoked
                    onClicked: root.interactiveRequested(root.modelData)
                }
                ToolButton {
                    objectName: root.documentKind ? "fallbackMediaAction" : "mediaAction"
                    visible: root.mediaKind
                    text: root.modelData.kind === "video"
                        ? qsTr("Play")
                        : root.hasMedia ? qsTr("Open") : qsTr("Download")
                    flat: true
                    font.pixelSize: root.metaFontSize
                    Accessible.name: text + " " + root.mediaLabel
                    onClicked: {
                        if (root.modelData.kind === "video")
                            Playback.start(root.modelData.id, root.modelData.media_path || "", true)
                        else if (root.visualKind && root.hasPreview)
                            root.imagePreviewRequested(root.modelData)
                        else if (root.hasMedia)
                            backend.openFile(root.modelData.media_path)
                        else
                            backend.downloadMedia(root.modelData.id)
                    }
                }
            }

            Loader {
                id: pollBubble
                objectName: "pollBubbleLoader"
                active: root.pollKind
                visible: active
                width: root.contentWidth
                sourceComponent: PollBubble {
                    client: backend
                    chatJid: String(root.modelData.chat_jid || "")
                    messageId: String(root.modelData.id || "")
                    fallbackQuestion: String(root.modelData.body || "")
                    interactive: root.actionsEnabled && !root.selectionActive
                    outgoing: Boolean(root.modelData.from_me)
                    metaSpace: metaRow.height + 2
                    onViewVotesRequested: root.interactiveRequested(root.modelData)
                }
            }

            // The preview the sender's client resolved when the message was
            // written. It is part of the message, so showing it contacts nobody.
            Rectangle {
                id: linkPreview
                objectName: "linkPreview"
                visible: !root.viewOnceKind && Boolean(root.modelData.link_url)
                readonly property real naturalWidth: Math.max(
                    linkTitle.visible ? linkTitle.implicitWidth + 20 : 0,
                    linkDescription.visible ? linkDescription.implicitWidth + 20 : 0,
                    linkHostLabel.implicitWidth + 20)
                width: root.contentWidth
                height: visible ? linkColumn.y + linkColumn.implicitHeight + 8 : 0
                color: root.modelData.from_me ? Qt.darker(Theme.outgoingBubble, 1.06) : Theme.replyBackground
                radius: 6
                clip: true

                Image {
                    id: linkImage
                    objectName: "linkPreviewImage"
                    visible: Boolean(root.modelData.link_thumbnail) && status !== Image.Error
                    source: visible ? Theme.fileUrl(root.modelData.link_thumbnail) : ""
                    anchors.left: parent.left
                    anchors.right: parent.right
                    anchors.top: parent.top
                    height: visible ? Math.min(240, Math.max(120, width * 0.5625)) : 0
                    fillMode: Image.PreserveAspectCrop
                    asynchronous: true
                    cache: true
                    sourceSize: Qt.size(Math.ceil(width * root.Screen.devicePixelRatio),
                                        Math.ceil(height * root.Screen.devicePixelRatio))
                    Accessible.name: root.modelData.link_title || root.linkHost(root.modelData.link_url)
                }

                Column {
                    id: linkColumn
                    y: linkImage.visible ? linkImage.height + 6 : 8
                    anchors.left: parent.left
                    anchors.right: parent.right
                    anchors.leftMargin: 10
                    anchors.rightMargin: 10
                    spacing: 2

                    Label {
                        id: linkTitle
                        visible: Boolean(root.modelData.link_title)
                        width: parent.width
                        text: root.modelData.link_title || ""
                        color: Theme.text
                        font.pixelSize: root.captionFontSize
                        font.weight: Font.DemiBold
                        elide: Text.ElideRight
                        maximumLineCount: 2
                        wrapMode: Text.Wrap
                    }
                    Label {
                        id: linkDescription
                        visible: Boolean(root.modelData.link_description)
                        width: parent.width
                        text: root.modelData.link_description || ""
                        color: Theme.textMuted
                        font.pixelSize: root.metaFontSize + 1
                        elide: Text.ElideRight
                        maximumLineCount: 2
                        wrapMode: Text.Wrap
                    }
                    Label {
                        id: linkHostLabel
                        width: parent.width
                        text: root.linkHost(root.modelData.link_url)
                        color: Theme.textMuted
                        font.pixelSize: root.metaFontSize
                        elide: Text.ElideRight
                    }
                }

                MouseArea {
                    anchors.fill: parent
                    cursorShape: Qt.PointingHandCursor
                    onClicked: backend.openExternally(root.modelData.link_url)
                }
            }

            Row {
                id: viewOnceNotice
                objectName: "viewOnceNotice"
                visible: root.viewOnceKind && !root.modelData.revoked
                width: root.contentWidth
                spacing: 9
                TintedIcon {
                    width: 22
                    height: 22
                    source: Qt.resolvedUrl("icons/view-once.svg")
                    tint: Theme.textMuted
                }
                Label {
                    objectName: "viewOnceNoticeText"
                    width: parent.width - 31
                    text: qsTr("This message was set to view once. For added privacy, you can only open it on your phone.")
                    textFormat: Text.PlainText
                    wrapMode: Text.Wrap
                    color: Theme.textMuted
                    font.pixelSize: root.captionFontSize
                    font.italic: true
                    Accessible.name: text
                }
            }

            SelectableMessageText {
                id: bodyText
                objectName: "messageBodyText"
                visible: (Boolean(root.modelData.body) || Boolean(root.modelData.revoked))
                    && !root.contactKind && !root.locationKind && !root.pollKind && (!root.viewOnceKind || Boolean(root.modelData.revoked))
                width: root.metaBeside ? implicitWidth : root.contentWidth
                maximumWidth: root.contentMaxWidth
                plainText: root.bodyExpanded || !root.bodyTruncatable
                    ? root.fullBodyText : root.bodyExcerptText
                mentions: root.modelData.revoked || root.viewOnceKind ? [] : root.modelData.mentions || []
                searchQuery: root.modelData.revoked ? "" : root.searchQuery
                mentionNavigationEnabled: root.actionsEnabled && !root.selectionActive
                onMentionActivated: (jid, name) => root.mentionRequested(jid, name)
                onDetectedItemRequested: (kind, value, href) => {
                    if (root.actionsEnabled && !root.selectionActive)
                        root.openDetectedItem(kind, value, href, bodyText.x + bodyText.width / 2, bodyText.y + bodyText.height)
                }
                color: root.modelData.revoked ? Theme.textMuted : Theme.text
                font.pixelSize: root.emojiOnlyBody ? root.emojiBodyFontSize : root.bodyFontSize
                font.italic: Boolean(root.modelData.revoked)
                // A deleted message starts with WhatsApp's no-entry mark.
                leadingInset: root.modelData.revoked ? 20 : 0
                TintedIcon {
                    objectName: "deletedMessageIcon"
                    visible: Boolean(root.modelData.revoked)
                    x: 0
                    y: Math.max(0, (Math.min(parent.height, root.bodyFontSize * 1.4) - height) / 2)
                    width: 15
                    height: 15
                    source: Qt.resolvedUrl("icons/block.svg")
                    tint: Theme.textMuted
                }
            }

            Label {
                id: readMoreLink
                objectName: "readMoreLink"
                visible: root.bodyTruncatable && bodyText.visible
                text: root.bodyExpanded ? qsTr("Read less") : qsTr("Read more")
                color: Theme.link
                font.pixelSize: root.bodyFontSize
                Accessible.role: Accessible.Button
                Accessible.name: text
                Accessible.onPressAction: root.readMoreToggled(String(root.modelData.id || ""))
                MouseArea {
                    objectName: "readMoreArea"
                    anchors.fill: parent
                    cursorShape: Qt.PointingHandCursor
                    onClicked: root.readMoreToggled(String(root.modelData.id || ""))
                }
            }

            // A question with tappable answers. WhatsApp draws the choices as
            // full-width rows under the message, divided by a hairline, and
            // that is what the phone shows for the same message.
            Label {
                id: promptFooter
                objectName: "promptFooter"
                visible: Boolean(root.promptFooterText)
                width: root.contentWidth
                text: root.promptFooterText
                wrapMode: Text.Wrap
                color: Theme.textMuted
                font.pixelSize: root.captionFontSize
            }

            Column {
                id: promptChoices
                objectName: "promptChoices"
                visible: root.promptChoiceList.length > 0
                width: root.contentWidth
                spacing: 0
                topPadding: 4

                Repeater {
                    model: root.promptChoiceList
                    delegate: Item {
                        required property var modelData
                        required property int index
                        width: promptChoices.width
                        height: choiceColumn.implicitHeight + 16

                        Rectangle {
                            width: parent.width; height: 1
                            color: Theme.bubbleBorder
                        }
                        Column {
                            id: choiceColumn
                            objectName: "promptChoice"
                            anchors.centerIn: parent
                            width: parent.width - 16
                            spacing: 2
                            // The mark beside the answer, as WhatsApp Web draws
                            // it: pressing one sends a reply, and the arrow is
                            // what says so before it is pressed.
                            Row {
                                id: promptChoiceRow
                                // A Column positions its children vertically and
                                // leaves x alone, so the row centres itself.
                                x: (parent.width - width) / 2
                                spacing: 6
                                // The mark follows the writing direction of the
                                // answer, as it does on WhatsApp Web: left of a
                                // Latin answer, right of a Hebrew one.
                                layoutDirection: promptChoiceTitle.horizontalAlignment === Text.AlignRight
                                    ? Qt.RightToLeft : Qt.LeftToRight
                                TintedIcon {
                                    id: promptChoiceMark
                                    objectName: "promptChoiceMark"
                                    width: root.bodyFontSize
                                    height: root.bodyFontSize
                                    anchors.verticalCenter: parent.verticalCenter
                                    source: Qt.resolvedUrl("icons/reply.svg")
                                    tint: promptChoiceTitle.color
                                }
                                Label {
                                    id: promptChoiceTitle
                                    objectName: "promptChoiceTitle"
                                    // Measured against the column, not the row:
                                    // a width taken from the row that the row
                                    // takes from its children is a binding loop.
                                    width: Math.min(implicitWidth,
                                        choiceColumn.width - promptChoiceMark.width - promptChoiceRow.spacing)
                                    text: String(choiceColumn.parent.modelData.title || choiceColumn.parent.modelData.id || "")
                                    elide: Text.ElideRight
                                    // Pressable only when somebody else asked:
                                    // answering your own question sends nobody
                                    // anything, and the daemon refuses it.
                                    color: root.promptAnswerable ? Theme.link : Theme.textMuted
                                    font.pixelSize: root.bodyFontSize
                                }
                            }
                            Label {
                                objectName: "promptChoiceDescription"
                                visible: Boolean(choiceColumn.parent.modelData.description)
                                width: parent.width
                                horizontalAlignment: Text.AlignHCenter
                                text: String(choiceColumn.parent.modelData.description || "")
                                wrapMode: Text.Wrap
                                color: Theme.textMuted
                                font.pixelSize: root.captionFontSize
                            }
                        }
                        MouseArea {
                            objectName: "promptChoiceArea"
                            anchors.fill: parent
                            enabled: root.promptAnswerable && root.actionsEnabled && !root.selectionActive
                            cursorShape: enabled ? Qt.PointingHandCursor : Qt.ArrowCursor
                            onClicked: root.promptAnswered(String(root.modelData.id || ""),
                                String(parent.modelData.id || ""))
                        }
                        Accessible.role: Accessible.Button
                        Accessible.name: String(modelData.title || modelData.id || "")
                        Accessible.onPressAction: {
                            if (root.promptAnswerable)
                                root.promptAnswered(String(root.modelData.id || ""), String(modelData.id || ""))
                        }
                    }
                }
            }

            Label {
                id: unsupportedLabel
                visible: !Boolean(root.modelData.body) && !root.mediaKind && !root.viewOnceKind && !root.noticeRow
                    && !root.modelData.revoked
                text: root.modelData.kind === "scheduled"
                    ? qsTr("Scheduled message — your phone shows it at its time")
                    : qsTr("Unsupported message")
                color: Theme.textMuted
                font.pixelSize: root.captionFontSize
                font.italic: true
            }

        }

        ToolButton {
            id: messageMenuButton
            objectName: "messageMenuButton"
            width: 32
            height: 32
            x: bubble.width - width - 1
            y: 1
            z: 12
            focusPolicy: Qt.TabFocus
            opacity: bubbleHover.hovered || hovered || activeFocus || (root.contextMenu && root.contextMenu.opened) ? 1 : 0
			visible: root.actionsEnabled && !root.selectionActive && !root.touchFirst
			enabled: visible && !root.noticeRow
            Accessible.name: qsTr("Message actions")
            Accessible.description: root.contextMenu && root.contextMenu.opened ? qsTr("Menu open") : qsTr("Menu closed")
            ToolTip.visible: hovered
            ToolTip.text: Accessible.name
            onClicked: root.openMessageMenuFromButton()
            Behavior on opacity { NumberAnimation { duration: 90 } }
            contentItem: Item {
                TintedIcon {
                    objectName: "messageMenuIcon"
                    anchors.centerIn: parent
                    width: 16
                    height: 16
                    source: Qt.resolvedUrl("icons/chevron-right.svg")
                    tint: Theme.icon
                    rotation: 90
                }
            }
            background: Rectangle {
                objectName: "messageMenuBackground"
                radius: 8
                color: parent.down ? Theme.pressedRow : "transparent"
                border.width: parent.activeFocus ? 2 : 0
                border.color: Theme.primary
            }
        }
    }

    ToolButton {
        id: messageReactionButton
        objectName: "messageReactionButton"
        width: 36
        height: 36
        x: root.modelData.from_me ? bubble.x - width - 8 : bubble.x + bubble.width + 8
        y: bubble.y + Math.max(0, (bubble.height - height) / 2)
        z: 8
        focusPolicy: Qt.TabFocus
        opacity: bubbleHover.hovered || hovered || activeFocus
            || (root.quickReactionPopup && root.quickReactionPopup.opened && !root.quickReactionPopup.pairedWithMenu) ? 1 : 0
		visible: root.actionsEnabled && !root.selectionActive && !root.touchFirst && !root.timerNotice
		enabled: visible && !root.noticeRow && !root.modelData.revoked
        Accessible.name: qsTr("React to message")
        ToolTip.visible: hovered
        ToolTip.text: Accessible.name
        onClicked: root.openReactionTray(messageReactionButton)
        Behavior on opacity { NumberAnimation { duration: 90 } }
        contentItem: Item {
            TintedIcon {
                objectName: "messageReactionIcon"
                anchors.centerIn: parent
                width: 16
                height: 16
                source: Qt.resolvedUrl("icons/smile.svg")
                tint: Theme.icon
            }
        }
        background: Item {
            Rectangle {
                width: 26
                height: 26
                anchors.centerIn: parent
                anchors.horizontalCenterOffset: -1
                anchors.verticalCenterOffset: 1
                radius: 13
                color: Theme.dark ? "#48000000" : "#22000000"
            }
            Rectangle {
                width: 26
                height: 26
                anchors.centerIn: parent
                radius: 13
                color: Theme.surfaceRaised
                border.color: messageReactionButton.activeFocus ? Theme.primary : Theme.border
                border.width: messageReactionButton.activeFocus ? 2 : 1
            }
        }
    }

    Rectangle {
        id: reactionsFlow
        objectName: "messageReactionBadge"
        visible: root.reactionSummary.length > 0
        // Measured against WhatsApp Web: the badge is 30 device pixels tall
        // with the emoji filling 20 of them, and it sits below the bubble with
        // only its top edge under the corner.
        implicitWidth: reactionBadgeRow.implicitWidth + 12
        width: implicitWidth
        height: 24
        x: root.modelData.from_me
            ? bubble.x + bubble.width - width - 7 : bubble.x + 7
        y: bubble.y + bubble.height - 2
        z: 4
        radius: height / 2
        // The reader's own reaction looks like anybody else's here: WhatsApp
        // Web draws the same white pill whoever left it, and says which one is
        // yours in the panel the badge opens. A green pill on the bubble read
        // as a different kind of reaction altogether.
        color: Theme.surfaceRaised
        // WhatsApp Web separates the pill from what is behind it with a soft
        // shadow. Nothing in this application uses an effect, and a hairline
        // does the same work where the bubble under the badge is white.
        border.color: Theme.border
        border.width: 1

        Row {
            id: reactionBadgeRow
            anchors.centerIn: parent
            spacing: 3

            Label {
                id: reactionSummaryLabel
                objectName: "messageReactionSummary"
                anchors.verticalCenter: parent.verticalCenter
                text: root.reactionSummaryText
                font.family: Theme.emojiFontFamily
                font.pixelSize: 16
                Accessible.name: qsTr("Reactions: %1").arg(text)
            }
            Label {
                objectName: "messageReactionCount"
                anchors.verticalCenter: parent.verticalCenter
                visible: root.reactionTotal > 1
                text: root.reactionTotal
                color: Theme.textMuted
                font.pixelSize: 12
            }
        }

        TapHandler {
            // WhatsApp Web opens the list of who reacted with what. Adding a
            // reaction of one's own is the hover control and the menu, not
            // this badge.
            onTapped: root.openReactionDetails()
        }
    }

    TapHandler {
		enabled: root.actionsEnabled && !root.selectionActive
        acceptedButtons: Qt.RightButton
        // A touch passes any button filter; a tap must not open the menu.
        acceptedDevices: PointerDevice.Mouse | PointerDevice.TouchPad
        onTapped: (eventPoint, button) => {
            root.ensureActions()
            const mapped = root.mapToItem(contextMenu.parent, eventPoint.position.x, eventPoint.position.y)
            root.openMessageMenuAt(mapped.x, mapped.y)
        }
    }

    // A touch screen has no right button and no hover: holding a message is
    // how its menu and reactions are reached there. The handler sits above
    // the bubble because text or a link in it takes the touch for itself, and
    // a handler underneath never hears of it. It only watches, so a tap still
    // reaches whatever is under the finger.
    property bool heldForMenu: false
    Binding {
        target: bubble
        property: "enabled"
        value: false
        when: root.heldForMenu
    }
    Item {
        anchors.fill: parent
        z: 1000
        // Sibling PointHandlers each take a different finger. Two down is a
        // pinch, not a hold, and opens no menu.
        // The hold's finger lifting ends the hold, even when the selection it
        // started has turned the long-press handler off under it.
        PointHandler {
            id: firstFinger
            acceptedDevices: PointerDevice.TouchScreen | PointerDevice.Stylus
            onActiveChanged: if (!active) root.heldForMenu = false
        }
        PointHandler { id: secondFinger; acceptedDevices: PointerDevice.TouchScreen | PointerDevice.Stylus }
        TapHandler {
            objectName: "messageLongPressHandler"
			enabled: root.actionsEnabled && !root.selectionActive && !root.noticeRow
            acceptedDevices: PointerDevice.TouchScreen | PointerDevice.Stylus
            onLongPressed: {
                if (firstFinger.active && secondFinger.active)
                    return
                // A link, number or address held opens what can be done with
                // it, as in WhatsApp's app; held anywhere else, the message's
                // menu opens. A date is only underlined.
                const inBody = parent.mapToItem(bodyText, point.position.x, point.position.y)
                const detected = bodyText.visible ? bodyText.detectedAt(inBody.x, inBody.y) : null
                if (detected && detected.kind !== "date") {
                    root.heldForMenu = true
                    const atRoot = parent.mapToItem(root, point.position.x, point.position.y)
                    root.openDetectedItem(detected.kind, detected.value, detected.href, atRoot.x, atRoot.y)
                    return
                }
                // The link or picture under the finger lets go of it, so
                // lifting the finger opens the menu and nothing else.
                root.heldForMenu = true
                if (root.touchFirst) {
                    root.selectionStarted(root.modelData)
                    root.openSelectionReactions()
                    return
                }
                root.ensureActions()
                const mapped = parent.mapToItem(contextMenu.parent, point.position.x, point.position.y)
                root.openMessageMenuAt(mapped.x, mapped.y)
            }
            onPressedChanged: if (!pressed) root.heldForMenu = false
        }
        // On a phone a bubble pulled to the right answers it, as in
        // WhatsApp's app: the bubble follows the finger, a reply arrow shows
        // beside it, and letting go past the arrow starts the reply.
        DragHandler {
            id: swipeToReply
            objectName: "messageSwipeToReply"
            enabled: root.touchFirst && root.actionsEnabled && !root.selectionActive
                && !root.noticeRow && !root.modelData.revoked
            target: null
            acceptedDevices: PointerDevice.TouchScreen | PointerDevice.Stylus
            yAxis.enabled: false
            property bool armed: false
            onTranslationChanged: {
                if (!active)
                    return
                const pulled = Math.max(0, activeTranslation.x)
                // Past the arrow the bubble moves less and less.
                root.swipeOffset = pulled <= root.swipeReplyDistance ? pulled
                    : root.swipeReplyDistance + Math.sqrt(pulled - root.swipeReplyDistance) * 3
                const nowArmed = pulled >= root.swipeReplyDistance
                if (nowArmed && !armed)
                    backend.hapticTick()
                armed = nowArmed
            }
            onActiveChanged: {
                if (active) {
                    armed = false
                    swipeBack.stop()
                    return
                }
                if (armed)
                    root.triggerKeyboardAction("reply")
                armed = false
                swipeBack.restart()
            }
        }
    }
    property real swipeOffset: 0
    readonly property real swipeReplyDistance: 64
    NumberAnimation {
        id: swipeBack
        target: root
        property: "swipeOffset"
        to: 0
        duration: 160
        easing.type: Easing.OutQuad
    }
    Rectangle {
        objectName: "messageSwipeReplyIcon"
        visible: root.swipeOffset > 4
        width: 32
        height: 32
        radius: 16
        x: bubble.x - 8 - width + Math.min(root.swipeOffset, root.swipeReplyDistance) * 0.6
        y: bubble.y + (Math.min(bubble.height, 64) - height) / 2
        color: Theme.dark ? Qt.rgba(1, 1, 1, 0.10) : Qt.rgba(0, 0, 0, 0.06)
        opacity: Math.min(1, root.swipeOffset / root.swipeReplyDistance)
        TintedIcon {
            anchors.centerIn: parent
            width: 18
            height: 18
            source: Qt.resolvedUrl("icons/reply.svg")
            tint: Theme.icon
        }
    }

    Loader {
        id: detectedSheetLoader
        active: false
        sourceComponent: DetectedItemSheet { touchFirst: root.touchFirst }
    }
    // x and y are in this delegate's coordinates.
    function openDetectedItem(kind, value, href, x, y) {
        detectedSheetLoader.active = true
        const sheet = detectedSheetLoader.item
        const at = root.mapToItem(sheet.parent, x, y)
        sheet.show(kind, value, href, at.x, at.y)
    }

    Loader {
        id: actionsLoader
        active: false
        sourceComponent: Item {
            property alias contextMenu: contextMenu
            property alias quickReactionPopup: quickReactionPopup
            property alias fullReactionPicker: fullReactionPicker
            property alias reactionDetailsPopup: reactionDetailsPopup

            Connections {
                target: contextMenu
                function onXChanged() { Qt.callLater(root.positionMessagePopups) }
                function onYChanged() { Qt.callLater(root.positionMessagePopups) }
                function onHeightChanged() { Qt.callLater(root.positionMessagePopups) }
                function onImplicitHeightChanged() { Qt.callLater(root.positionMessagePopups) }
            }
            Connections {
                target: contextMenu.parent
                function onWidthChanged() { Qt.callLater(root.positionMessagePopups) }
                function onHeightChanged() { Qt.callLater(root.positionMessagePopups) }
            }

            Popup {
                id: reactionDetailsPopup
                objectName: "reactionDetailsPopup"
                parent: Overlay.overlay
                // Empty means everybody; otherwise only the people who left this
                // emoji, which is what the headings along the top switch between.
                property string shownEmoji: ""
                readonly property var shownPeople: root.reactionPeople.filter(function(person) {
                    return reactionDetailsPopup.shownEmoji === "" || person.key === reactionDetailsPopup.shownEmoji
                })
                width: 320
                implicitHeight: Math.min(384, reactionDetailsColumn.implicitHeight + 24)
                padding: 12
                // A tap outside only closes it on a phone; see WhatsAppMenuPopup.
                modal: root.touchFirst
                dim: false
                focus: true
                // See quickReactionPopup: this is positioned inside the application
                // window, so it has to be an item in that window's overlay.
                Component.onCompleted: {
                    if (typeof popupType !== "undefined" && typeof Popup.Item !== "undefined")
                        popupType = Popup.Item
                }
                closePolicy: Popup.CloseOnEscape | Popup.CloseOnPressOutside
                background: Rectangle {
                    radius: 12
                    color: Theme.surfaceRaised
                    border.color: Theme.border
                }

                contentItem: Column {
                    id: reactionDetailsColumn
                    spacing: 8

                    Label {
                        objectName: "reactionDetailsTitle"
                        // "1 reaction", "4 reactions": what WhatsApp Web heads the
                        // panel with. "1 emoji reactions" was neither.
                        text: root.reactionTotal === 1
                            ? qsTr("1 reaction") : qsTr("%1 reactions").arg(root.reactionTotal)
                        color: Theme.text
                        font.pixelSize: 14
                        font.weight: Font.DemiBold
                    }

                    Row {
                        spacing: 6

                        Repeater {
                            // "All" is a choice between emoji, so it appears once
                            // there is more than one to choose between.
                            model: (root.reactionSummary.length > 1
                                ? [{ emoji: "", count: root.reactionTotal }] : []).concat(root.reactionSummary)
                            delegate: Rectangle {
                                required property var modelData
                                readonly property bool current: reactionDetailsPopup.shownEmoji === String(modelData.emoji)
                                width: headingRow.implicitWidth + 18
                                height: 28
                                radius: 14
                                color: current ? Theme.selectedRow : "transparent"
                                border.color: current ? Theme.primary : Theme.border
                                border.width: 1

                                Row {
                                    id: headingRow
                                    anchors.centerIn: parent
                                    spacing: 4
                                    Label {
                                        anchors.verticalCenter: parent.verticalCenter
                                        text: String(parent.parent.modelData.emoji) === ""
                                            ? qsTr("All") : String(parent.parent.modelData.emoji)
                                        font.family: Theme.emojiFontFamily
                                        font.pixelSize: 14
                                        color: Theme.text
                                    }
                                    Label {
                                        anchors.verticalCenter: parent.verticalCenter
                                        text: Number(parent.parent.modelData.count)
                                        font.pixelSize: 12
                                        color: Theme.textMuted
                                    }
                                }

                                TapHandler {
                                    onTapped: reactionDetailsPopup.shownEmoji = String(parent.modelData.emoji)
                                }
                            }
                        }
                    }

                    ListView {
                        objectName: "reactionDetailsList"
                        width: parent.width
                        height: Math.min(288, Math.max(48, contentHeight))
                        clip: true
                        model: reactionDetailsPopup.shownPeople
                        boundsBehavior: Flickable.StopAtBounds
                        delegate: Item {
                            required property var modelData
                            width: ListView.view.width
                            height: 48

                            Avatar {
                                id: reactorAvatar
                                anchors.left: parent.left
                                anchors.verticalCenter: parent.verticalCenter
                                diameter: 36
                                title: String(parent.modelData.name || parent.modelData.number)
                                source: parent.modelData.avatar ? Theme.fileUrl(String(parent.modelData.avatar)) : ""
                                fallbackIdentity: source.toString() === ""
                            }

                            Column {
                                anchors.left: reactorAvatar.right
                                anchors.leftMargin: 10
                                anchors.right: reactorEmoji.left
                                anchors.rightMargin: 8
                                anchors.verticalCenter: parent.verticalCenter
                                spacing: 1

                                Label {
                                    width: parent.width
                                    elide: Text.ElideRight
                                    text: parent.parent.modelData.mine
                                        ? qsTr("You")
                                        : (String(parent.parent.modelData.name)
                                            || String(parent.parent.modelData.number)
                                            || qsTr("Unknown"))
                                    color: Theme.text
                                    font.pixelSize: 14
                                }
                                Label {
                                    width: parent.width
                                    elide: Text.ElideRight
                                    // WhatsApp Web puts the number under a saved name,
                                    // and tells the reader their own can be taken back.
                                    visible: text !== ""
                                    text: parent.parent.modelData.mine
                                        ? qsTr("Click to remove")
                                        : (String(parent.parent.modelData.name) !== ""
                                            ? String(parent.parent.modelData.number) : "")
                                    color: Theme.textMuted
                                    font.pixelSize: 12
                                }
                            }

                            Label {
                                id: reactorEmoji
                                anchors.right: parent.right
                                anchors.verticalCenter: parent.verticalCenter
                                text: String(parent.modelData.emoji)
                                font.family: Theme.emojiFontFamily
                                font.pixelSize: 18
                            }

                            TapHandler {
                                enabled: parent.modelData !== undefined && parent.modelData.mine
                                onTapped: {
                                    root.reactWith("")
                                    reactionDetailsPopup.close()
                                }
                            }
                        }
                    }
                }
            }

            Popup {
                id: quickReactionPopup
                objectName: "quickReactionPopup"
                parent: Overlay.overlay
                property bool pairedWithMenu: false
                width: quickReactionRow.implicitWidth + 12
                height: 44
                padding: 6
                // A tap outside only closes it on a phone; see WhatsAppMenuPopup.
                // Beside the menu it stays modeless: a modal row on top took a
                // tap on the menu as one outside itself and closed both. The
                // modal menu under it keeps that tap from going any further.
                // Above a selected message it lets taps through, so the
                // next message is added with one tap.
                modal: root.touchFirst && !pairedWithMenu && !root.selectionActive
                dim: false
                // Above a selected message it takes no focus and no Back:
                // one Back ends the selection, which closes it too.
                focus: !root.selectionActive
                // Qt 6.8 added Popup.popupType, and 6.9 opens a plain Popup in its own
                // window by default. This one is positioned by clamping it inside the
                // application window - see clampPopupX and clampPopupY - so it has to
                // be an item in that window's overlay. The guard keeps the file
                // loadable on the Qt 6.5 the build still supports, where every popup
                // was an item already.
                Component.onCompleted: {
                    if (typeof popupType !== "undefined" && typeof Popup.Item !== "undefined")
                        popupType = Popup.Item
                }
                // Beside the menu, the menu closes both on a press outside.
                closePolicy: pairedWithMenu ? Popup.CloseOnEscape
                    : root.selectionActive ? Popup.CloseOnPressOutside
                    : Popup.CloseOnEscape | Popup.CloseOnPressOutside
                onClosed: {
                    if (pairedWithMenu) {
                        pairedWithMenu = false
                        contextMenu.close()
                    }
                }
                background: Item {
                    Rectangle {
                        anchors.fill: parent
                        anchors.leftMargin: 2
                        anchors.topMargin: 4
                        radius: 24
                        color: Theme.dark ? "#52000000" : "#26000000"
                    }
                    Rectangle {
                        anchors.fill: parent
                        anchors.rightMargin: 2
                        anchors.bottomMargin: 4
                        radius: 24
                        color: Theme.surfaceRaised
                        border.color: Theme.border
                    }
                }
                contentItem: Row {
                    id: quickReactionRow
                    spacing: 1
                    // WhatsApp's app offers a seventh, 🎉, in larger cells.
                    Repeater {
                        model: root.touchFirst ? ["👍", "❤️", "😂", "😮", "😢", "🙏", "🎉"]
                                               : ["👍", "❤️", "😂", "😮", "😢", "🙏"]
                        ToolButton {
                            required property string modelData
                            objectName: "quickReactionButton"
                            width: root.touchFirst ? 42 : 32
                            height: root.touchFirst ? 42 : 32
                            focusPolicy: Qt.TabFocus
                            Accessible.name: qsTr("React with %1").arg(modelData)
                            onClicked: root.reactWith(modelData)
                            contentItem: Label {
                                text: parent.modelData
                                font.family: Theme.emojiFontFamily
                                font.pixelSize: root.touchFirst ? 26 : 18
                                horizontalAlignment: Text.AlignHCenter
                                verticalAlignment: Text.AlignVCenter
                            }
                            background: Rectangle {
                                radius: 16
                                color: parent.down ? Theme.pressedRow
                                    : parent.hovered || parent.activeFocus ? Theme.hoverRow : "transparent"
                                border.width: parent.activeFocus ? 2 : 0
                                border.color: Theme.primary
                            }
                        }
                    }
                    // On a phone a filled grey circle, as in WhatsApp's app.
                    ToolButton {
                        objectName: "moreReactionsButton"
                        width: root.touchFirst ? 36 : 32
                        height: root.touchFirst ? 36 : 32
                        anchors.verticalCenter: parent.verticalCenter
                        focusPolicy: Qt.TabFocus
                        Accessible.name: qsTr("More reactions")
                        onClicked: root.openFullReactionPicker()
                        contentItem: TintedIcon {
                            source: Qt.resolvedUrl("icons/plus.svg")
                            tint: root.touchFirst && Theme.dark ? "#12181c" : Theme.icon
                            anchors.margins: 8
                        }
                        background: Rectangle {
                            radius: width / 2
                            color: root.touchFirst ? (Theme.dark ? "#6c757a" : "#d1d7db")
                                : parent.down ? Theme.pressedRow
                                : parent.hovered || parent.activeFocus ? Theme.hoverRow : "transparent"
                            border.width: parent.activeFocus ? 2 : 0
                            border.color: Theme.primary
                        }
                    }
                }
            }

            EmojiPicker {
                id: fullReactionPicker
                objectName: "messageReactionPicker"
                parent: Overlay.overlay
                onEmojiChosen: emoji => root.reactWith(emoji)
            }

            WhatsAppMenuPopup {
                id: contextMenu
                objectName: "messageContextMenu"
                parent: Overlay.overlay
                touchFirst: root.touchFirst
                width: 196
                property string capturedSelection: ""
                // The menu, not the reaction row beside it, closes the pair on
                // a press outside both. With the row doing it, Qt 6.9 took a
                // press on a menu row as one outside the reaction row: both
                // closed under the finger and the row's action never ran.
                closePolicy: Popup.CloseOnEscape | Popup.CloseOnPressOutside
                onClosed: {
                    if (root.quickReactionPopup && root.quickReactionPopup.pairedWithMenu)
                        root.quickReactionPopup.close()
                }
                // Qt 6.8 added Popup.popupType, and 6.9 opens a plain Popup in its own
                // window by default. This one is positioned by clamping it inside the
                // application window - see clampPopupX and clampPopupY - so it has to
                // be an item in that window's overlay. The guard keeps the file
                // loadable on the Qt 6.5 the build still supports, where every popup
                // was an item already.
                Component.onCompleted: {
                    if (typeof popupType !== "undefined" && typeof Popup.Item !== "undefined")
                        popupType = Popup.Item
                }

                WhatsAppMenuItem {
                    id: messageInfoAction
                    objectName: "messageInfoAction"
                    visible: Boolean(root.modelData.from_me)
                    height: visible ? 36 : 0
                    text: qsTr("Message info")
                    iconSource: Qt.resolvedUrl("icons/info.svg")
                    onClicked: {
                        root.closeActionPopups()
                        root.infoRequested(root.modelData)
                    }
                }

                WhatsAppMenuItem {
                    objectName: "messageHistoryAction"
                    visible: Boolean(root.modelData.edited) || Boolean(root.modelData.revoked)
                    height: visible ? 36 : 0
                    text: qsTr("Edit history")
                    iconSource: Qt.resolvedUrl("icons/info.svg")
                    onClicked: {
                        root.closeActionPopups()
                        root.historyRequested(root.modelData)
                    }
                }

                // WhatsApp Web's order: Reply, Copy, React, Forward, Pin, Star,
                // then Delete under a line.
                WhatsAppMenuItem {
                    text: qsTr("Reply")
                    iconSource: Qt.resolvedUrl("icons/reply.svg")
                    onClicked: {
                        root.closeActionPopups()
                        root.replyRequested(root.modelData.id, root.modelData.body || root.mediaLabel)
                    }
                }
                WhatsAppMenuItem {
                    objectName: "replyPrivatelyAction"
                    visible: root.privateReplyOffered
                    height: visible ? 36 : 0
                    text: qsTr("Reply privately")
                    iconSource: Qt.resolvedUrl("icons/reply.svg")
                    onClicked: {
                        root.closeActionPopups()
                        root.privateReplyRequested(root.modelData, root.modelData.body || root.mediaLabel)
                    }
                }
                WhatsAppMenuItem {
                    visible: Boolean(contextMenu.capturedSelection)
                    height: visible ? 36 : 0
                    text: qsTr("Copy selected text")
                    iconSource: Qt.resolvedUrl("icons/copy.svg")
                    onClicked: {
                        backend.copyText(contextMenu.capturedSelection)
                        root.closeActionPopups()
                    }
                }

                WhatsAppMenuItem {
                    visible: !Boolean(contextMenu.capturedSelection) && Boolean(root.modelData.body) && !root.viewOnceKind
                    height: visible ? 36 : 0
                    text: qsTr("Copy")
                    iconSource: Qt.resolvedUrl("icons/copy.svg")
                    onClicked: {
                        backend.copyText(root.modelData.body || "")
                        root.closeActionPopups()
                    }
                }

                WhatsAppMenuItem {
                    visible: root.modelData.kind === "image" || root.modelData.kind === "sticker"
                    height: visible ? 36 : 0
                    text: qsTr("Copy image")
                    iconSource: Qt.resolvedUrl("icons/copy.svg")
                    onClicked: {
                        root.closeActionPopups()
                        backend.copyImage(root.modelData.id, root.modelData.media_path || "")
                    }
                }

                WhatsAppMenuItem {
                    text: qsTr("React")
                    iconSource: Qt.resolvedUrl("icons/smile.svg")
                    onClicked: {
                        quickReactionPopup.pairedWithMenu = false
                        contextMenu.close()
                        root.openReactionTray(messageReactionButton)
                    }
                }
                WhatsAppMenuItem {
                    objectName: "messageForwardAction"
                    visible: !root.modelData.revoked && !root.viewOnceKind
                    height: visible ? 36 : 0
                    text: qsTr("Forward")
                    iconSource: Qt.resolvedUrl("icons/forward.svg")
                    onClicked: {
                        root.closeActionPopups()
                        root.forwardRequested(root.modelData.id)
                    }
                }
                WhatsAppMenuItem {
                    visible: !root.modelData.revoked
                    height: visible ? 36 : 0
                    text: qsTr("Pin")
                    iconSource: Qt.resolvedUrl("icons/pin.svg")
                    onClicked: {
                        root.closeActionPopups()
                        root.pinRequested(root.modelData.id, root.modelData.sender_jid || "",
                                          root.modelData.body || root.mediaLabel)
                    }
                }
                WhatsAppMenuItem {
                    objectName: "messageStarAction"
                    visible: !root.modelData.revoked && !root.viewOnceKind
                    height: visible ? 36 : 0
                    // The label names the result, matching how the web client flips
                    // between starring and removing a star on the same row.
                    text: root.modelData.starred ? qsTr("Unstar") : qsTr("Star")
                    iconSource: Qt.resolvedUrl(root.modelData.starred ? "icons/star-filled.svg" : "icons/star.svg")
                    onClicked: {
                        root.closeActionPopups()
                        root.starRequested(root.modelData.id, root.modelData.sender_jid || "",
                                           Boolean(root.modelData.from_me), !root.modelData.starred)
                    }
                }
                WhatsAppMenuItem {
                    visible: Boolean(root.modelData.from_me) && root.modelData.kind === "text" && !root.modelData.revoked
                    height: visible ? 36 : 0
                    text: qsTr("Edit")
                    iconSource: Qt.resolvedUrl("icons/edit.svg")
                    onClicked: {
                        root.closeActionPopups()
                        root.editRequested(root.modelData.id, root.modelData.body || "")
                    }
                }
                Rectangle {
                    width: parent.width
                    height: 1
                    color: Theme.border
                }
                // As in WhatsApp: any message can go, for oneself; the dialog
                // offers "for everyone" for one's own.
                WhatsAppMenuItem {
                    objectName: "messageDeleteAction"
                    visible: !root.noticeRow
                    height: visible ? 36 : 0
                    text: qsTr("Delete")
                    iconSource: Qt.resolvedUrl("icons/delete.svg")
                    onClicked: {
                        root.closeActionPopups()
                        root.deleteRequested(root.modelData.id, root.modelData.sender_jid || "")
                    }
                }
            }

        }
    }

    // On a phone the message a search or a quote led to flashes as a green
    // band across the row, as in WhatsApp's app; a desktop rings the bubble.
    Rectangle {
        objectName: "messageJumpBand"
        x: 0
        y: root.daySeparatorHeight + root.unreadSeparatorHeight
        width: root.width
        height: Math.max(0, root.height - y)
        z: 39
        color: Theme.touchSelection
        opacity: root.touchFirst && root.navigationHighlighted ? 1 : 0
        visible: opacity > 0
        Behavior on opacity { NumberAnimation { duration: 300 } }
    }

    // Selection chrome sits above everything else in the row so a tap always
    // toggles, whatever it lands on.
    Rectangle {
        objectName: "messageSelectionOverlay"
        anchors.fill: parent
        z: 40
        // A notice is not a message to pick.
        visible: root.selectionActive && !root.timerNotice
        color: root.selected ? (root.touchFirst ? Theme.touchSelection : Theme.selectedRow) : "transparent"
        opacity: root.selected && !root.touchFirst ? 0.55 : 1

        MouseArea {
            anchors.fill: parent
            onClicked: root.selectionToggled(root.modelData)
        }

        // The phone has no check boxes: the green row is the mark.
        Rectangle {
            visible: !root.touchFirst
            anchors.right: parent.right
            anchors.rightMargin: 10
            anchors.verticalCenter: parent.verticalCenter
            width: 22
            height: 24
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
    }
}
