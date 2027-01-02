import QtQuick
import QtQuick.Controls
import QtQuick.Layouts
import QtQuick.Dialogs
import QtMultimedia
import QtCore
import org.whatsappgo

ApplicationWindow {
    id: window
    width: 1280
    height: 800
    minimumWidth: 360
    minimumHeight: 480
    visible: true
    title: qsTr("WhatsAppGo")
    color: Theme.surface
    palette.window: Theme.surface
    palette.windowText: Theme.text
    palette.base: Theme.surface
    palette.alternateBase: Theme.surfaceMuted
    palette.text: Theme.text
    palette.button: Theme.surfaceRaised
    palette.buttonText: Theme.text
    palette.highlight: Theme.primary
    palette.highlightedText: Theme.primaryText
    palette.placeholderText: Theme.textMuted
    palette.link: Theme.primary

    property string transientError: ""
    // A phone or a portrait screen has room for one pane: the chat list, or
    // the open conversation with a way back to the list. 760 was the
    // narrowest the two panes were ever laid out for; below it the
    // conversation is left too little room to type in.
    readonly property bool narrow: width < 760
    readonly property bool narrowConversation: narrow && activeSection === "chats" && Boolean(backend.selectedChat.jid)
    // A phone, where the keyboard is on the screen. Focus there raises it, so
    // the message box takes the focus only when it is tapped, not whenever a
    // chat opens or a dialog closes. Not read-only so a test can be a phone.
    property bool touchFirst: Qt.platform.os === "android" || Qt.platform.os === "ios"
    Binding {
        target: backend
        property: "conversationActive"
        value: window.visible && window.active && window.visibility !== Window.Minimized
               && window.activeSection === "chats" && !window.statusViewerRequested
               && !chatMediaViewer.previewActive && !videoOverlay.active
    }
    property string transientNotice: ""
    readonly property string bugReportUrl: "https://github.com/shukiv/whatsappgo/issues"
    property bool ownPhotoRequested: false
    property var openBugReportUrl: function(url) { return backend.openExternally(url) }
    function reportBug() {
        if (!openBugReportUrl(bugReportUrl)) {
            window.transientError = qsTr("Could not open your browser. Visit %1").arg(bugReportUrl)
            errorTimer.restart()
        }
    }
    property bool recordingVoice: Boolean(voiceRecorderLoader.item && voiceRecorderLoader.item.recording)
    // On a phone: "holding" while a finger records with the green button,
    // "locked" once the recording goes on without it, otherwise "".
    property string voiceMode: ""
    // Set while an account file is being saved: true hands the account to
    // another machine and retires this copy, false keeps a copy that must
    // never be run anywhere.
    property bool savingAccountForMove: true
    property string replyTargetId: ""
    // The group the quoted message is in, for a private reply to it; empty
    // for a reply in the same chat.
    property string replyChatJid: ""
    onReplyTargetIdChanged: if (replyTargetId === "") replyChatJid = ""
    // Only text carries a private reply; a file, voice note or sticker sent
    // meanwhile goes without the quote.
    readonly property string localReplyId: replyChatJid ? "" : replyTargetId
    property string replyPreview: ""
    // Who wrote the message being answered, and their colour, for the strip
    // above the box.
    property string replySender: ""
    property color replySenderColor: Theme.primary
    // On a phone a message is edited in the box, as in WhatsApp's app: which
    // message, its words before the edit, the save under way and its error.
    // The draft that was in the box waits, parked, until the edit ends.
    property string composerEditId: ""
    property string composerEditOriginal: ""
    property string composerEditToken: ""
    property string composerEditError: ""
    property int composerEditSerial: 0
    // A text that did not go stays marked above the box until the next try or
    // a dismiss. The banner at the bottom leaves after 5 s, and a reader who
    // looked away found the words back in the box with nothing saying why.
    property string failedSendKey: ""
    property string failedSendReason: ""
    // A draft belongs to the conversation it was written in, the way WhatsApp
    // Web keeps one per chat. Without this, switching chats mid-sentence sent
    // one person's words - and the message they were replying to - to another.
    property var chatDrafts: ({})
    property int draftRevision: 0
    property string draftChatJid: ""
    // Which account and conversation the composer is holding words for. It is
    // remembered rather than recomputed because switching accounts changes the
    // account before the conversation is put down: parking the draft under a
    // freshly computed key filed the account being left under the account
    // being opened, which is how a draft crossed accounts.
    property string draftHeldKey: ""
    property var pendingTextMentions: ({})
    // The same person can be a conversation in two accounts, and those are two
    // conversations. The account is part of what a draft belongs to.
    function draftKey(jid) {
        return String(backend.profile || "") + "\u0000" + String(jid || "")
    }
    function draftPreviewForChat(jid) {
        const revision = window.draftRevision
        const key = window.draftKey(jid)
        if (key === window.draftHeldKey)
            return composer.text
        return String((window.chatDrafts[key] || {}).text || "")
    }
    function rememberDraft() {
        // The words of a message being edited are not a draft.
        if (window.draftChatJid === "" || window.composerEditId !== "")
            return
        const key = window.draftHeldKey || window.draftKey(window.draftChatJid)
        const text = composer.text
        if (text === "" && window.replyTargetId === "")
            delete window.chatDrafts[key]
        else
            window.chatDrafts[key] = {
                text: text, replyTargetId: window.replyTargetId, replyChatJid: window.replyChatJid, replyPreview: window.replyPreview,
                replySender: window.replySender, replySenderColor: String(window.replySenderColor),
                // Copy Qt's reference sequence; a draft must not continue
                // reading the live document after another chat replaces it.
                mentions: JSON.parse(JSON.stringify(composerMentions.ranges))
            }
        ++window.draftRevision
    }
    function restoreDraft(jid) {
        window.composerEditId = ""
        window.composerEditToken = ""
        window.composerEditError = ""
        const key = window.draftKey(jid)
        const draft = window.chatDrafts[key] || ({})
        composer.text = String(draft.text || "")
        composerMentions.ranges = draft.mentions || []
        window.replyTargetId = String(draft.replyTargetId || "")
        window.replyChatJid = String(draft.replyChatJid || "")
        window.replyPreview = String(draft.replyPreview || "")
        window.replySender = String(draft.replySender || "")
        window.replySenderColor = draft.replySenderColor || Theme.primary
        window.draftChatJid = String(jid || "")
        window.draftHeldKey = key
    }
    // WhatsApp Web empties the box the moment a message is sent, and shows the
    // message as pending until it is acknowledged. Waiting for the
    // acknowledgement instead left the words sitting in the box for the whole
    // round trip, beside the message they had already become. The parked draft
    // is deliberately kept: it is what a refused send is restored from.
    function clearSentComposer() {
        composer.clear()
        window.replyTargetId = ""
        window.replyPreview = ""
        ++window.draftRevision
    }
    function clearDraft() {
        if (window.composerEditId === "")
            composer.clear()
        window.replyTargetId = ""
        window.replyPreview = ""
        if (window.draftChatJid !== "")
            delete window.chatDrafts[window.draftHeldKey || window.draftKey(window.draftChatJid)]
        ++window.draftRevision
    }
    // Only an acknowledgement may consume the draft, and only the revision
    // that was actually sent. A late answer must not erase newer typing.
    function finishTextSend(profile, jid, text, replyTo, success) {
        const key = String(profile) + "\u0000" + String(jid)
        const pending = window.pendingTextMentions[key]
        delete window.pendingTextMentions[key]
        if (!success) {
            // The daemon's reason reached the banner just before this answer.
            window.failedSendKey = key
            window.failedSendReason = String(window.transientError || "").replace(/\.$/, "")
            // The words left the box when the message was sent. A send that
            // failed has to put them back - but only into the box they came
            // from, and only while it is still empty. Newer typing, or another
            // conversation, keeps what it has, and the parked draft waits
            // under its own key for the reader to come back to it.
            if (key === window.draftHeldKey && composer.text === "")
                window.restoreDraft(window.draftChatJid)
            return
        }
        if (key === window.draftHeldKey)
            window.rememberDraft()
        const draft = window.chatDrafts[key]
        if (!draft || draft.text !== text || draft.replyTargetId !== replyTo)
            return
        if (pending && JSON.stringify(draft.mentions || []) !== pending)
            return
        delete window.chatDrafts[key]
        ++window.draftRevision
        if (key === window.draftHeldKey) {
            window.clearDraft()
            backend.clearComposerLinkPreview()
        }
    }
    function finishImageReply(key, replyTo) {
        if (key === window.draftHeldKey)
            window.rememberDraft()
        const draft = window.chatDrafts[key]
        if (!draft || draft.replyTargetId !== replyTo)
            return
        draft.replyTargetId = ""
        draft.replyPreview = ""
        if (key === window.draftHeldKey) {
            window.replyTargetId = ""
            window.replyPreview = ""
        }
    }
    function finishAttachmentSend(profile, jid, replyTo, success) {
        if (success && replyTo !== "")
            window.finishImageReply(String(profile) + "\u0000" + String(jid), replyTo)
    }
    property string pendingMessageJumpId: ""
    property int pendingMessageJumpAttempts: 0
    property string highlightedMessageId: ""
    property string currentAnimationId: ""
    // Chat animations stop while the window is in the background, another
    // section or the picker is shown, or a video is playing.
    readonly property bool chatAnimationsAllowed: window.active && window.activeSection === "chats"
        && !emojiPicker.opened && !Playback.videoActive
    // GIFs the reader paused, or that could not be played. Every other GIF in
    // view plays by itself. Replaced, never mutated, so bindings see changes.
    property var stoppedGifs: ({})
    // The GIF the reader last asked to play: only its failure is reported.
    property string resumedGifId: ""
    function toggleGif(messageId) {
        const stopped = Object.assign({}, stoppedGifs)
        if (stopped[messageId]) {
            delete stopped[messageId]
            resumedGifId = messageId
        } else {
            stopped[messageId] = true
        }
        stoppedGifs = stopped
    }
    function stopGif(messageId) {
        const stopped = Object.assign({}, stoppedGifs)
        stopped[messageId] = true
        stoppedGifs = stopped
    }
    onActiveChanged: if (!active) currentAnimationId = ""
    // A window closed to the tray stops a recording instead of listening on
    // for hours with nobody there. Android keeps recording in the background,
    // as WhatsApp's app does.
    onVisibleChanged: {
        if (!visible && Qt.platform.os !== "android" && window.voiceRecordingContext) {
            window.cancelVoiceRecording()
        }
    }
    onActiveSectionChanged: currentAnimationId = ""
    property string chatFilter: "all"
    onChatFilterChanged: backend.setChatListFilter(chatFilter)
    property bool newChatOpen: false
    // The phone's Starred page, and the chat a tap on it opened: Back from
    // that chat comes back to the page, as in WhatsApp's app.
    property bool starredOpen: false
    // On a phone the disappearing timer is a page of its own, as in the app;
    // a desktop keeps the dialog.
    property bool disappearingOpen: false
    function openDisappearing() {
        if (!backend.selectedChat.jid)
            return
        if (touchFirst)
            disappearingOpen = true
        else
            disappearingDialog.open()
    }
    property string starredReturnChat: ""
    property bool showArchived: false
    property bool infoDrawerOpen: false
    // WhatsApp Web searches inside the open conversation from a panel beside
    // it, not from a dialog over the whole window.
    property bool chatSearchOpen: false
    readonly property bool phoneChatSearch: chatSearchOpen && touchFirst
    // As in WhatsApp's app, every match in the bubbles is marked while the
    // phone's search bar is open.
    readonly property string bubbleSearchQuery: phoneChatSearch ? conversationSearchField.text.trim() : ""
    function openConversationSearch() {
        if (!backend.selectedChat.jid)
            return
        chatSearchOpen = true
        backend.searchMessages("")
        if (touchFirst) {
            conversationSearchField.text = ""
            conversationSearchField.forceActiveFocus()
        } else {
            chatSearchPanel.focusField()
        }
    }
    function closeConversationSearch() {
        chatSearchOpen = false
        backend.searchMessages("")
    }
    property string infoDrawerChatJid: ""
	property bool messageInfoOpen: false
	property var messageInfoMessage: ({})
	property string messageInfoChatJid: ""
    property bool statusViewerRequested: false
    property var statusReturnFocusItem: null
    property string statusReturnSection: ""
    // Remembered so an account that lands on the linking screen can go back to
    // the one that was open before it.
    property string previousProfile: ""

    // The rail carries the update control as well as the settings page does:
    // an update nobody sees is an update nobody installs. What pressing it
    // means depends on how far along the update is - see SettingsPane, which
    // spells the same three steps out in words.
    readonly property bool updateDownloading: backend.updateStatus.downloading === true
    readonly property bool updateDownloaded: String(backend.updateStatus.downloaded || "") !== ""
    readonly property bool updateOffered: backend.updateStatus.available === true
    // What this copy calls itself, in the same words the Help page uses: a
    // build from a working copy carries a commit id, not a version.
    readonly property string updateVersionText: {
        const current = String(backend.updateStatus.current || "")
        if (/^v?\d+\.\d+(\.\d+)?([-+].*)?$/.test(current))
            return qsTr("WhatsAppGo %1").arg(current)
        return current === "" || current === "dev"
            ? qsTr("WhatsAppGo, built from source")
            : qsTr("WhatsAppGo, built from source (%1)").arg(current)
    }
    readonly property string updateActionText: {
        if (backend.checkingForUpdates)
            return qsTr("Checking for updates…")
        if (window.updateDownloading)
            return qsTr("Downloading version %1…").arg(String(backend.updateStatus.latest || ""))
        if (window.updateDownloaded)
            return qsTr("Install version %1 and restart").arg(String(backend.updateStatus.latest || ""))
        if (window.updateOffered)
            return backend.updateInstallable()
                ? qsTr("Download version %1").arg(String(backend.updateStatus.latest || ""))
                : qsTr("Open the release page for version %1").arg(String(backend.updateStatus.latest || ""))
        return qsTr("Update WhatsAppGo")
    }

    // editLastOwnMessage opens the edit dialog on the newest message this
    // account sent, and reports whether there was one to edit.
    function editLastOwnMessage() {
        const message = backend.messages.lastOwnEditableMessage()
        const id = String(message.id || "")
        if (id === "")
            return false
        editDialog.messageId = id
        editField.text = String(message.body || "")
        editDialog.open()
        return true
    }

    // The box takes the cursor back after anything is sent. Typing does this on
    // its own; a picture, a file or a recording went through a dialog, which
    // leaves the focus where it was rather than where the next message is
    // written. Returns whether the box took it, so a caller - or a test - can
    // tell this ran from a call that quietly did nothing.
    function focusComposer() {
        if (window.activeSection !== "chats" || window.touchFirst)
            return false
        composer.forceActiveFocus()
        return composer.activeFocus
    }

    // sendAttachment sends a file as a reply when the composer is showing one,
    // which is what WhatsApp Web does with an attachment picked while replying.
    function sendAttachment(fileUrl, caption, document) {
        const replyTo = window.localReplyId
        window.rememberDraft()
        backend.sendFile(fileUrl, caption || "", replyTo, document === true, settingsPane.photoQuality)
        // After the dialog that chose the file, not during it: the focus is
        // still the dialog's until it has finished closing.
        Qt.callLater(window.focusComposer)
    }

    property var voiceRecordingContext: null
    function startVoiceRecording() {
        const jid = String(backend.selectedChat.jid || "")
        if (!jid || window.voiceRecordingContext)
            return
        const context = { chatJid: jid, profile: backend.profile, replyTo: window.localReplyId }
        window.voiceRecordingContext = context
        voiceRecorderLoader.active = true
        Qt.callLater(function() {
            // Navigation may cancel the recording before the loader is ready.
            if (window.voiceRecordingContext === context && voiceRecorderLoader.item)
                voiceRecorderLoader.item.start()
        })
    }

    function cancelVoiceRecording() {
        window.voiceRecordingContext = null
        window.voiceMode = ""
        if (voiceRecorderLoader.item)
            voiceRecorderLoader.item.cancel()
    }

    // Sends what was recorded. A recording still waiting for the microphone
    // permission has nothing yet, and is dropped: otherwise the answer would
    // start one with no finger on the button.
    function stopVoiceRecording() {
        const recorder = voiceRecorderLoader.item
        if (!recorder || recorder.waitingForPermission || !recorder.recording) {
            window.cancelVoiceRecording()
            return
        }
        window.voiceMode = ""
        recorder.stop()
    }

    function sendRecordedVoice(path) {
        const context = window.voiceRecordingContext
        window.voiceRecordingContext = null
        window.voiceMode = ""
        if (!context || context.profile !== backend.profile
                || context.chatJid !== String(backend.selectedChat.jid || "")) {
            backend.discardVoiceRecording(path)
            return
        }
        window.rememberDraft()
        backend.sendVoice(path, context.chatJid, context.profile, context.replyTo)
    }

    // What has to be put down when the reader moves to another conversation.
    // Everything here belongs to the chat being left, and acting on it against
    // the new one is how a draft, a quotation, or a selection reached the wrong
    // person.
    function handleChatSwitched(jid) {
        if (window.draftKey(jid) === window.draftHeldKey)
            return false
        if (window.voiceRecordingContext) {
            window.cancelVoiceRecording()
            window.transientNotice = qsTr("Voice recording canceled because the conversation changed.")
            noticeTimer.restart()
        }
        // Compared by key, not by conversation: the same person in a second
        // account is a second conversation with a draft of its own.
        if (window.draftKey(jid) !== window.draftHeldKey) {
            window.rememberDraft()
            window.restoreDraft(jid)
            // Results found in another conversation are not results in this
            // one: clicking one used to search this chat for somebody else's
            // message.
            if (window.chatSearchOpen)
                window.closeConversationSearch()
        }
        // A search result opens the chat it was found in; clearing the target
        // here left the jump with nothing to look for by the time the first
        // page arrived.
        if (window.pendingMessageJumpChat !== jid) {
            window.pendingMessageJumpId = ""
            window.pendingMessageJumpAttempts = 0
        }
        // Messages picked in another conversation are not a selection in this
        // one: Star, Delete and Forward used to act on them against the new
        // chat.
        if (window.messageSelectionActive)
            window.endMessageSelection()
        // Nor is a message opened in another conversation still open here.
        window.expandedMessages = []
        return true
    }

    function applyUpdateAction() {
        if (window.updateDownloading)
            return
        if (window.updateDownloaded) {
            backend.installUpdate()
            return
        }
        if (window.updateOffered) {
            if (backend.updateInstallable())
                backend.downloadUpdate()
            else
                backend.openReleasePage()
            return
        }
        backend.checkForUpdates()
    }

    function switchProfile(profile) {
        if (String(profile) === backend.profile)
            return
        window.previousProfile = backend.profile
        backend.switchProfile(profile)
    }
    property string activeSection: {
        const allowed = ["chats", "status", "calls", "channels", "communities", "media", "profile"]
        const args = Qt.application.arguments
        for (let i = 0; i < args.length - 1; ++i) {
            if (args[i] === "--section" && allowed.indexOf(args[i + 1]) >= 0)
                return args[i + 1]
        }
        return "chats"
    }
    // The sidebar swaps the chat list for grouped results while a query is
    // live, which several rows below need to know about.
    // Only the people who run a channel - its owner and its admins - may post
    // in it. A composer that always fails is worse than none, so a channel
    // this account only follows has none.
    readonly property bool selectedIsChannel:
        String(backend.selectedChat.jid || "").endsWith("@newsletter")
    // The open channel as the followed-channels list describes it: its role,
    // and whether it is muted.
    readonly property var selectedChannel: {
        if (!selectedIsChannel)
            return ({})
        const jid = String(backend.selectedChat.jid || "")
        const channels = backend.channels || []
        for (let i = 0; i < channels.length; ++i) {
            if (String(channels[i].jid || "") === jid)
                return channels[i]
        }
        return ({})
    }
    readonly property bool runsSelectedChannel: selectedChannel.role === "owner" || selectedChannel.role === "admin"
    // WhatsApp refuses a message from anybody but an admin in a group where
    // only admins send, so nobody else gets a message box there either. Until
    // the group's settings arrive the box stays.
    readonly property bool groupAdminsOnly: {
        const jid = String(backend.selectedChat.jid || "")
        const info = backend.groupInfo || {}
        return jid.endsWith("@g.us") && String(info.jid || "") === jid && info.can_send === false
    }
    readonly property bool canWriteHere: (!selectedIsChannel || runsSelectedChannel) && !groupAdminsOnly
    readonly property bool searching: String(backend.chatQuery || "").trim().length > 0
    function clearChatSearch() {
        searchField.clear()
        searchTimer.stop()
        backend.searchChats("")
    }
    // On a phone a search takes the whole screen, as in WhatsApp's app: the
    // title, the filters and the tab bar make way for the hits.
    readonly property bool phoneSearch: touchFirst && narrow && activeSection === "chats" && !narrowConversation
        && !newChatOpen && (searchField.activeFocus || searchField.text !== "")
    function leavePhoneSearch() {
        clearChatSearch()
        searchField.focus = false
        Qt.inputMethod.hide()
    }
    // On a phone the keyboard goes away before a search hit opens: closing
    // it during the change of page left the window black for a moment.
    property var afterKeyboardStep: null
    function afterKeyboard(step) {
        if (!touchFirst || !Qt.inputMethod.visible) {
            step()
            return
        }
        afterKeyboardStep = step
        searchField.focus = false
        Qt.inputMethod.hide()
        keyboardGone.restart()
    }
    Timer {
        id: keyboardGone
        // About as long as Android's keyboard takes to slide away.
        interval: 300
        onTriggered: {
            const step = window.afterKeyboardStep
            window.afterKeyboardStep = null
            if (step)
                step()
        }
    }

    // A message hit opens its chat. A phone keeps the search for Back to
    // return to and puts the keyboard away; a desktop's search is done with.
    function settleChatSearch() {
        if (touchFirst) {
            searchField.focus = false
            Qt.inputMethod.hide()
        } else {
            clearChatSearch()
        }
    }
    readonly property int totalUnreadCount: {
        let total = 0
        for (let i = 0; i < backend.chats.length; ++i)
            total += Number(backend.chats[i].unread_count || 0)
        return total
    }
    Settings {
        id: appearanceSettings
        category: "appearance"
        property string themeMode: "system"
    }
    Settings {
        id: updateSettings
        category: "updates"
        // The version the reader has already been offered. Without this, a
        // release that stays newest for a week asks again every few hours and
        // at every start.
        property string offeredVersion: ""
    }
    Component.onCompleted: {
        Theme.preferredMode = appearanceSettings.themeMode
        if (backend.daemonConnected) {
            backend.refreshStatuses()
            if (activeSection !== "chats")
                Qt.callLater(() => showSection(activeSection))
        }
    }
    Connections {
        target: Theme
        function onPreferredModeChanged() {
            appearanceSettings.themeMode = Theme.preferredMode
        }
    }

    // Tips look as on WhatsApp Web, whatever the platform's style: white
    // words on a small dark box with round corners, centred just above the
    // control and kept inside the window. Every control shares one tip.
    Item {
        id: toolTipStyle
        objectName: "toolTipStyle"
        Component {
            id: toolTipBox
            // Web turns its tips light in the dark theme.
            Rectangle { color: Theme.dark && !Theme.androidPalette ? "#EEEEEE" : "#242626"; radius: 4 }
        }
        Component {
            id: toolTipWords
            Text {
                required property var tip
                text: tip.text
                // No tip here is markup; names in tips must never be.
                textFormat: Text.PlainText
                color: Theme.dark && !Theme.androidPalette ? "#0A0A0A" : "#FFFFFF"
                font.pixelSize: 13
                wrapMode: Text.Wrap
            }
        }
        // One line of a tip's words, for the padding that makes a one-line
        // tip 24 px high, as Web's is, whatever the font's own line height.
        Text {
            id: toolTipLine
            visible: false
            font.pixelSize: 13
            text: "X"
        }
        // A phone has no pointer to move away, so a tip shown by a touch
        // would stay; Android's own tips go after a moment.
        Timer {
            id: touchTipTimer
            interval: 1500
            onTriggered: toolTipStyle.ToolTip.toolTip.close()
        }
        Connections {
            target: toolTipStyle.ToolTip.toolTip
            function onOpened() {
                if (window.touchFirst)
                    touchTipTimer.restart()
            }
        }
        Component.onCompleted: {
            const tip = ToolTip.toolTip
            const box = toolTipBox.createObject(toolTipStyle)
            const words = toolTipWords.createObject(toolTipStyle, { tip: tip })
            // A control takes in a content item only when it has no parent
            // yet; left here, the words were drawn here, not in the tip.
            box.parent = null
            words.parent = null
            tip.background = box
            tip.contentItem = words
            tip.leftPadding = 8
            tip.rightPadding = 8
            tip.topPadding = Qt.binding(() => Math.max(1, Math.floor((24 - toolTipLine.implicitHeight) / 2)))
            tip.bottomPadding = Qt.binding(() => Math.max(1, 24 - toolTipLine.implicitHeight - tip.topPadding))
            tip.margins = 8
            tip.x = Qt.binding(() => tip.parent ? (tip.parent.width - tip.width) / 2 : 0)
            tip.y = Qt.binding(() => -tip.height - 3)
        }
    }

    function friendlyTitle(title, jid) {
        const fullJid = String(jid || "")
        const local = fullJid.indexOf("@") >= 0 ? fullJid.slice(0, fullJid.indexOf("@")) : fullJid
        const candidate = String(title || "")
        if (candidate && candidate !== fullJid && candidate !== local)
            return candidate
        if (fullJid.endsWith("@s.whatsapp.net"))
            return "+" + local
        if (fullJid.endsWith("@g.us"))
            return qsTr("Group")
        return qsTr("Contact · %1").arg(local.slice(-4))
    }

    property var sectionHistory: []
    function showSection(section) {
        if (activeSection !== section) {
            const history = sectionHistory.slice(-31)
            history.push(activeSection)
            sectionHistory = history
        }
        newChatOpen = false
        activeSection = section
        if (section === "status") backend.refreshStatuses()
        else if (section === "calls") backend.refreshCalls()
        else if (section === "channels") backend.refreshChannels()
        else if (section === "communities") backend.refreshCommunities()
        else if (section === "media") backend.refreshMediaLibrary("media", false)
        else if (section === "chats") {
            backend.refreshBlockedContacts()
            backend.refreshChatLabels()
        }
    }

    function statusGroupIndexForJid(jid) {
        const target = String(jid || "")
        const groups = backend.statusUpdates
        for (let index = 0; index < groups.length; ++index) {
            if (String(groups[index].sender_jid || "") === target)
                return index
        }
        return -1
    }

    function openStatusAt(index) {
        if (index < 0)
            return
        if (!statusViewerRequested) {
            statusReturnFocusItem = window.activeFocusItem
            statusReturnSection = activeSection
        }
        statusViewerRequested = true
        Qt.callLater(function() {
            if (window.statusViewerRequested && statusViewerLoader.item)
                statusViewerLoader.item.openAt(index)
        })
    }

    function closeStatusViewer() {
        const returnItem = statusReturnFocusItem
        const returnSection = statusReturnSection
        statusReturnFocusItem = null
        statusReturnSection = ""
        statusViewerRequested = false
        Qt.callLater(function() {
            if (window.statusViewerRequested || window.activeSection !== returnSection)
                return
            if (returnItem && returnItem.visible && returnItem.enabled)
                returnItem.forceActiveFocus()
            else if (window.activeSection === "chats" && backend.selectedChat.jid)
                window.focusComposer()
        })
    }

    // The rail no longer offers search — WhatsApp Web has no rail entry for it
    // either — but focusing the sidebar field is still the app's one way in,
    // and the desktop suite drives it through here.
    function openChatSearch() {
        showSection("chats")
        searchField.forceActiveFocus()
    }

    // WhatsApp Web's "Select messages" turns the conversation into a picker and
    // replaces the header with a bar of bulk actions. Whole message records are
    // kept rather than ids, because starring and deleting both need the sender
    // and direction, which are not derivable from an id alone.
    property bool messageSelectionActive: false
    property var selectedMessages: []

    function beginMessageSelection() {
        selectedMessages = []
        messageSelectionActive = true
    }

    function endMessageSelection() {
        messageSelectionActive = false
        selectedMessages = []
    }

    // On a phone, holding a message starts the selection with it, as in
    // WhatsApp's app, and letting go of the last one ends it.
    function beginTouchSelection(message) {
        selectedMessages = []
        messageSelectionActive = true
        toggleMessageSelection(message)
    }

    readonly property var soleSelectedMessage: messageSelectionActive && selectedMessages.length === 1
        ? (selectedMessages[0].message || null) : null
    readonly property bool selectionAllStarred: selectedMessages.length > 0
        && selectedMessages.every(m => m.starred)
    // What the bar offers holds for every selected message, as in the menu.
    readonly property bool selectionStarrable: selectedMessages.length > 0
        && selectedMessages.every(m => messageActionAllowed(m.message, "star"))
    readonly property bool selectionForwardable: selectedMessages.length > 0
        && selectedMessages.every(m => messageActionAllowed(m.message, "forward"))
    // Any message can be deleted for oneself; the dialog offers "for
    // everyone" only when every one of them is one's own.
    readonly property bool selectionDeletable: selectedMessages.length > 0

    // The message menu's rules for its rows, for the phone's selection bar.
    function messageActionAllowed(message, action) {
        if (!message || !message.id || message.kind === "system")
            return false
        const viewOnce = message.kind === "view_once"
        switch (action) {
        case "reply":
        case "pin":
            return !message.revoked && !selectedIsChannel && !groupAdminsOnly
        case "star":
        case "forward":
            return !message.revoked && !viewOnce
        case "delete":
            return true
        case "info":
            return Boolean(message.from_me)
        case "copy":
            return Boolean(message.body) && !viewOnce && !message.revoked
        case "copyImage":
            return (message.kind === "image" || message.kind === "sticker") && !message.revoked
        case "history":
            return Boolean(message.edited) || Boolean(message.revoked)
        case "edit":
            // WhatsApp takes an edit for 15 minutes after the send.
            return Boolean(message.from_me) && message.kind === "text" && !message.revoked && !groupAdminsOnly
                && Date.now() - Number(message.timestamp || 0) < 15 * 60 * 1000
        }
        return false
    }

    function runSoleSelectionAction(action) {
        const message = soleSelectedMessage
        if (!messageActionAllowed(message, action))
            return
        endMessageSelection()
        const id = String(message.id)
        const sender = String(message.sender_jid || "")
        switch (action) {
        case "reply": requestReply(id, MessageSummary.body(message), message); break
        case "star": backend.starMessage(id, sender, Boolean(message.from_me), !message.starred); break
        case "forward": requestForward(id); break
        case "delete": requestDelete([message]); break
        case "info": requestInfo(message); break
        case "copy": backend.copyText(String(message.body || "")); break
        case "pin": requestPin(id, sender, MessageSummary.body(message)); break
        case "edit": requestEdit(id, String(message.body || "")); break
        case "copyImage": backend.copyImage(id, String(message.media_path || "")); break
        case "history": messageHistoryDialog.show(String(backend.selectedChat.jid || ""), message); break
        }
    }

    // The name and colour WhatsApp's app puts on a quoted message: "You" in
    // green for one's own, the sender's colour otherwise.
    function replyAuthorOf(messageId, message) {
        let found = message
        if (!found) {
            const row = messageList.itemAtIndex(backend.messageIndex(messageId))
            found = row ? row.modelData : null
        }
        if (!found)
            return { name: "", color: Theme.primary }
        if (found.from_me)
            return { name: qsTr("You"), color: Theme.primary }
        const jid = String(found.sender_jid || backend.selectedChat.jid || "")
        // The saved contact name, as the chat's title shows it; the name a
        // person gave themselves only where nothing better is known.
        const name = (backend.selectedChat.is_group ? "" : backend.selectedChat.title) || found.sender_contact || found.sender_name
        return { name: String(name || jid.split("@")[0]), color: Theme.senderColor(jid) }
    }

    // What a message's menu asks for, whether from the menu or the selection bar.
    function requestReply(messageId, body, message) {
        // A post answers nothing: the reply would be dropped.
        if (selectedIsChannel || groupAdminsOnly)
            return
        const author = replyAuthorOf(messageId, message)
        replyTargetId = messageId
        replyChatJid = ""
        replyPreview = body
        replySender = author.name
        replySenderColor = author.color
        composer.forceActiveFocus()
    }

    // Reply privately, as on Web and in the app: the writer's own chat
    // opens with their group message quoted.
    function requestPrivateReply(message, body) {
        const group = String(backend.selectedChat.jid || "")
        // The writer's chat, not their device's: messages stored before the
        // daemon dropped the device part name one ("123:3@lid").
        const writer = String(message && message.sender_jid || "").replace(/:\d+@/, "@")
        if (!group.endsWith("@g.us") || !writer || message.from_me || writer === group)
            return
        const author = replyAuthorOf(String(message.id || ""), message)
        backend.openChat(writer, author.name)
        // The switch above put the writer's own draft in the box.
        replyTargetId = String(message.id || "")
        replyChatJid = group
        replyPreview = body
        replySender = author.name
        replySenderColor = author.color
        composer.forceActiveFocus()
    }

    function requestEdit(messageId, body) {
        // A change is sent like a message, and refused like one.
        if (groupAdminsOnly)
            return
        if (window.touchFirst) {
            window.startComposerEdit(messageId, body)
            return
        }
        editDialog.messageId = messageId
        editField.text = body
        editDialog.open()
    }

    // WhatsApp's app edits in the box: the words in it, the cursor at their
    // end, a strip above saying what is being edited, a check to save.
    function startComposerEdit(messageId, body) {
        window.rememberDraft()
        composerMentions.ranges = []
        composer.text = body
        window.composerEditId = messageId
        window.composerEditOriginal = body
        window.composerEditToken = ""
        window.composerEditError = ""
        composer.cursorPosition = composer.length
        composer.forceActiveFocus()
    }
    function endComposerEdit() {
        if (window.composerEditId === "")
            return
        window.restoreDraft(window.draftChatJid)
        backend.clearComposerLinkPreview()
    }
    function saveComposerEdit() {
        if (window.composerEditId === "" || window.composerEditToken !== "" || composer.text.trim() === "")
            return
        if (composer.text === window.composerEditOriginal) {
            window.endComposerEdit()
            return
        }
        window.composerEditError = ""
        window.composerEditToken = "composer-edit-" + (++window.composerEditSerial)
        backend.editMessage(window.composerEditId, composer.text, window.composerEditToken)
    }
    Connections {
        target: backend
        function onMessageEditFinished(token, profile, chat, messageId, success, error) {
            if (token === "" || token !== window.composerEditToken)
                return
            window.composerEditToken = ""
            if (messageId !== window.composerEditId)
                return
            if (success)
                window.endComposerEdit()
            else
                window.composerEditError = error || qsTr("Could not save this edit. Please try again.")
        }
    }

    // Each is a message, or a selection record carrying one.
    function requestDelete(messages) {
        // WhatsApp allows "Delete for everyone" for two days after sending.
        const now = Date.now()
        deleteDialog.messages = messages.map(m => {
            const sent = Number(m.timestamp || (m.message && m.message.timestamp) || 0)
            return {
                id: String(m.id), sender_jid: String(m.sender_jid || ""), from_me: Boolean(m.from_me),
                revoked: Boolean(m.revoked || (m.message && m.message.revoked)),
                fresh: !(sent > 0) || now - sent < 2 * 24 * 3600 * 1000
            }
        })
        deleteDialog.open()
    }

    function requestPin(messageId, senderJid, body) {
        pinDialog.messageId = messageId
        pinDialog.senderJid = senderJid
        pinDialog.messagePreview = body
        pinSevenDays.checked = true
        pinDialog.open()
    }

    function requestForward(messageId) {
        forwardDialog.messageId = messageId
        forwardDialog.open()
    }

    function requestInfo(message) {
        infoDrawerOpen = false
        messageInfoMessage = message
        messageInfoChatJid = String(backend.selectedChat.jid || "")
        messageInfoOpen = true
    }

    function isMessageSelected(messageId) {
        const id = String(messageId || "")
        for (let i = 0; i < selectedMessages.length; ++i) {
            if (String(selectedMessages[i].id) === id)
                return true
        }
        return false
    }

    function toggleMessageSelection(message) {
        const id = String(message.id || "")
        if (id === "" || message.kind === "system")
            return
        const next = []
        let found = false
        for (let i = 0; i < selectedMessages.length; ++i) {
            if (String(selectedMessages[i].id) === id)
                found = true
            else
                next.push(selectedMessages[i])
        }
        if (!found)
            next.push({ id: id, sender_jid: String(message.sender_jid || ""),
                        from_me: Boolean(message.from_me), starred: Boolean(message.starred),
                        message: message })
        selectedMessages = next
        if (touchFirst && next.length === 0)
            endMessageSelection()
    }

    // Which long messages the reader has opened. They are held here rather
    // than in the delegate because the message list reuses delegates: state
    // kept in one would show against a different message after a scroll, and
    // would be forgotten every time the message left the viewport.
    property var expandedMessages: []

    function isMessageExpanded(messageId) {
        return expandedMessages.indexOf(String(messageId || "")) >= 0
    }

    // Pressing one of a received question's answers. The daemon checks the
    // choice against the question it stored, so a wrong identifier is refused
    // there rather than sent to whoever asked.
    function answerPrompt(messageId, choiceId) {
        if (!messageId || !choiceId || !backend.selectedChat.jid)
            return
        promptAnswerRequest.run("message.answer_prompt", {
            chat_jid: String(backend.selectedChat.jid),
            message_id: String(messageId),
            choice_id: String(choiceId)
        })
    }

    function toggleMessageExpanded(messageId) {
        const id = String(messageId || "")
        if (id === "")
            return
        const next = []
        let found = false
        for (let i = 0; i < expandedMessages.length; ++i) {
            if (expandedMessages[i] === id)
                found = true
            else
                next.push(expandedMessages[i])
        }
        if (!found)
            next.push(id)
        expandedMessages = next
    }

    function starSelectedMessages(starred) {
        const chosen = selectedMessages
        for (let i = 0; i < chosen.length; ++i)
            backend.starMessage(chosen[i].id, chosen[i].sender_jid, chosen[i].from_me, starred)
        endMessageSelection()
    }


    // The PWA's "Select chats" turns the sidebar into a picker with the row
    // menu's own actions applied in bulk.
    property bool chatSelectionActive: false
    property var selectedChatJids: []

    function beginChatSelection() {
        selectedChatJids = []
        chatSelectionActive = true
    }

    function endChatSelection() {
        chatSelectionActive = false
        selectedChatJids = []
    }

    function toggleChatSelection(jid) {
        const value = String(jid || "")
        if (value === "")
            return
        const next = selectedChatJids.slice()
        const at = next.indexOf(value)
        if (at >= 0)
            next.splice(at, 1)
        else
            next.push(value)
        selectedChatJids = next
        // A phone leaves picking when the last chat is dropped, as the app does.
        if (touchFirst && next.length === 0)
            endChatSelection()
    }

    // The picked chats' own rows, for the phone bar's toggles.
    readonly property var selectedChatRows: {
        const rows = []
        const lists = [backend.chats, backend.archivedChats]
        for (let l = 0; l < lists.length; ++l)
            for (let i = 0; i < lists[l].length; ++i)
                if (selectedChatJids.indexOf(String(lists[l][i].jid || "")) >= 0)
                    rows.push(lists[l][i])
        return rows
    }
    readonly property bool selectedChatsAllPinned: selectedChatRows.length > 0 && selectedChatRows.every(chat => Boolean(chat.pinned))
    readonly property bool selectedChatsAllMuted: selectedChatRows.length > 0
        && selectedChatRows.every(chat => Number(chat.muted_until || 0) > Date.now())
    readonly property bool selectedChatsAnyUnread: selectedChatRows.some(chat => Number(chat.unread_count || 0) > 0)
    readonly property bool selectedChatsAllFavorite: selectedChatRows.length > 0 && selectedChatRows.every(chat => Boolean(chat.favorite))

    function pinSelectedChats() {
        const pin = !selectedChatsAllPinned
        const chosen = selectedChatJids
        for (let i = 0; i < chosen.length; ++i)
            backend.setChatPinned(chosen[i], pin)
        endChatSelection()
    }

    function muteSelectedChats() {
        if (selectedChatsAllMuted) {
            const chosen = selectedChatJids
            for (let i = 0; i < chosen.length; ++i)
                backend.setChatMuted(chosen[i], false)
            endChatSelection()
            return
        }
        muteDialog.bulkJids = selectedChatJids.slice()
        muteDialog.open()
    }

    function favoriteSelectedChats() {
        const favorite = !selectedChatsAllFavorite
        const chosen = selectedChatJids
        for (let i = 0; i < chosen.length; ++i)
            backend.setChatFavorite(chosen[i], favorite)
        endChatSelection()
    }

    function markSelectedChats() {
        const read = selectedChatsAnyUnread
        const chosen = selectedChatJids
        for (let i = 0; i < chosen.length; ++i)
            backend.setChatRead(chosen[i], read)
        endChatSelection()
    }

    function selectAllChats() {
        const all = (window.showArchived ? backend.archivedChats : backend.chats).map(chat => String(chat.jid || ""))
        selectedChatJids = all.filter(jid => jid !== "")
    }

    function archiveSelectedChats() {
        const chosen = selectedChatJids
        for (let i = 0; i < chosen.length; ++i)
            backend.setChatArchived(chosen[i], !window.showArchived)
        endChatSelection()
    }

    function readSelectedChats() {
        const chosen = selectedChatJids
        for (let i = 0; i < chosen.length; ++i)
            backend.setChatRead(chosen[i], true)
        endChatSelection()
    }

    function openNewChat() {
        activeSection = "chats"
        newChatOpen = true
    }

    // A phone gets WhatsApp's Starred page; the desktop keeps its dialog.
    function openStarred(jid) {
        if (!touchFirst) {
            starredMessagesDialog.openForChat(jid)
            return
        }
        starredPage.chatJid = String(jid || "")
        starredReturnChat = ""
        backend.loadStarredMessages(starredPage.chatJid)
        starredOpen = true
    }

    function openContactInfo() {
        if (!backend.selectedChat.jid)
            return
        infoDrawerChatJid = backend.selectedChat.jid
        infoDrawerOpen = true
		messageInfoOpen = false
		messageInfoMessage = ({})
		messageInfoChatJid = ""
        backend.refreshChatInfo()
        backend.refreshGroupInfo()
        contactInfoDrawer.forceActiveFocus()
    }

    function insertComposerEmoji(emoji) {
        const position = Math.max(0, composer.cursorPosition)
        composer.insert(position, emoji)
        composer.cursorPosition = position + emoji.length
        // On a phone focus would bring the keyboard up over the open picker.
        if (!window.touchFirst) composer.forceActiveFocus()
    }

    function toggleAttachmentMenu() {
        emojiPicker.close()
        attachmentMenu.toggleUnder(attachmentButton)
    }

    function prepareClipboardPaste() {
        // A post in a channel is text alone, for now.
        if (mediaPreview.sending || window.selectedIsChannel || window.groupAdminsOnly)
            return
        const imageUrl = backend.prepareClipboardImage()
        if (!imageUrl)
            return
        if (mediaPreview.previewActive)
            backend.discardClipboardImage(mediaPreview.imageUrl)
        mediaPreview.picked = false
        mediaPreview.ownerKey = window.draftHeldKey
        mediaPreview.openImage(imageUrl)
    }

    // A picked photo opens in the preview first, for a caption or a turn, as
    // in WhatsApp's apps and WhatsApp Web. A video or any other file goes at
    // once, as before.
    function attachPickedMedia(fileUrl) {
        if (mediaPreview.sending || !backend.previewablePhoto(String(fileUrl))) {
            window.sendAttachment(fileUrl)
            return
        }
        if (mediaPreview.previewActive)
            backend.discardClipboardImage(mediaPreview.imageUrl)
        mediaPreview.picked = true
        mediaPreview.ownerKey = window.draftHeldKey
        mediaPreview.openImage(fileUrl)
    }

    function localMediaUrl(path) {
        return Theme.fileUrl(path)
    }

    function formatMessageDate(value) {
        let timestamp = Number(value || 0)
        if (!timestamp)
            return ""
        if (timestamp < 1000000000000)
            timestamp *= 1000
        return Qt.formatDateTime(new Date(timestamp), Qt.DefaultLocaleShortDate)
    }

    function presenceText(presence, cachedLastSeen) {
        if (String(presence.chat_state || "") === "composing")
            return String(presence.media || "") === "audio" ? qsTr("Recording audio…") : qsTr("Typing…")
        const state = String(presence.state || "")
        if (state === "online")
            return qsTr("Online")
        const timestamp = Number(presence.last_seen || cachedLastSeen || 0)
        if (timestamp <= 0)
            return ""
        if (state !== "" && state !== "offline")
            return ""
        const seen = new Date(timestamp)
        const today = new Date()
        const sameDay = seen.getFullYear() === today.getFullYear()
            && seen.getMonth() === today.getMonth() && seen.getDate() === today.getDate()
        if (sameDay)
            return qsTr("Last seen today at %1").arg(RowTime.clock(seen))
        const yesterday = new Date(today.getFullYear(), today.getMonth(), today.getDate() - 1)
        const wasYesterday = seen.getFullYear() === yesterday.getFullYear()
            && seen.getMonth() === yesterday.getMonth() && seen.getDate() === yesterday.getDate()
        if (wasYesterday)
            return qsTr("Last seen yesterday at %1").arg(RowTime.clock(seen))
        return qsTr("Last seen %1 at %2").arg(Qt.formatDate(seen, Qt.DefaultLocaleShortDate))
            .arg(RowTime.clock(seen))
    }

    // Who is in the open group, as WhatsApp's app lists them under its name:
    // the people this phone saved, by first name, then the others as "~" and
    // the name they gave themselves, then any known only by number or
    // address, and this account last as "You". Each part is alphabetical.
    function groupMembersLine() {
        const info = backend.groupInfo || {}
        if (String(info.jid || "") !== String(backend.selectedChat.jid || ""))
            return ""
        const members = info.participants || []
        const clean = value => String(value || "").replace(/[\u0000-\u001f\u007f\u2028\u2029]/g, " ").trim()
        const saved = []
        const unsaved = []
        const others = []
        let self = false
        for (let i = 0; i < members.length; ++i) {
            const member = members[i]
            if (member.is_self) {
                self = true
                continue
            }
            const first = clean(member.contact_first_name || member.contact_name)
            const own = clean(member.push_name)
            if (first !== "")
                saved.push(first)
            else if (own !== "")
                unsaved.push("~\u00a0" + own)
            else if (clean(member.name) !== "")
                others.push(clean(member.name))
        }
        const byName = (a, b) => a.localeCompare(b)
        // Each name isolated, so a right-to-left one does not reorder the list.
        const line = saved.sort(byName).concat(unsaved.sort(byName), others.sort(byName))
            .map(name => "\u2068" + name + "\u2069")
        if (self)
            line.push(qsTr("You"))
        return line.join(", ")
    }

    function selectedPresenceText() {
        const presence = backend.selectedPresence || ({})
        if (String(backend.selectedChat.jid || "").endsWith("@g.us")) {
            const participants = presence.participants || []
            const roster = (backend.groupInfo || {}).participants || []
            const typing = []
            const recording = []
            for (let i = 0; i < participants.length; ++i) {
                const member = participants[i]
                const jid = String(member.sender_jid || "")
                let name = String(member.sender_name || "")
                if (!name) {
                    for (let j = 0; j < roster.length; ++j) {
                        if (String(roster[j].jid || "") === jid || (roster[j].aliases || []).indexOf(jid) >= 0) {
                            name = String(roster[j].name || "")
                            break
                        }
                    }
                }
                if (!name) {
                    const number = jid.split("@")[0]
                    name = jid.endsWith("@s.whatsapp.net")
                        ? "+" + number : qsTr("Member · %1").arg(number.slice(-4))
                }
                // Keep mixed RTL/LTR names isolated from the activity text.
                name = "\u2068" + name.replace(/[\u0000-\u001f\u007f\u2028\u2029]/g, " ") + "\u2069"
                if (String(member.media || "") === "audio")
                    recording.push(name)
                else
                    typing.push(name)
            }
            function joinedNames(names) {
                return names.length === 1 ? names[0]
                    : qsTr("%1 and %2").arg(names.slice(0, -1).join(", ")).arg(names[names.length - 1])
            }
            const statuses = []
            if (typing.length)
                statuses.push((typing.length === 1 ? qsTr("%1 is typing…") : qsTr("%1 are typing…")).arg(joinedNames(typing)))
            if (recording.length)
                statuses.push((recording.length === 1 ? qsTr("%1 is recording audio…") : qsTr("%1 are recording audio…")).arg(joinedNames(recording)))
            if (statuses.length)
                return statuses.join(" · ")
            return groupMembersLine()
        }
        const info = backend.chatInfo || ({})
        return presenceText(presence, Number(info.last_seen || 0))
    }

    // A channel is read in the conversation view, because that is where a
    // message with a picture, a link preview or a reply already draws
    // correctly. Nothing else has to know it is a channel except the composer,
    // which is offered only in a channel this account runs.
    function openChannelConversation(jid, name) {
        if (String(jid || "") === "")
            return false
        window.showSection("chats")
        backend.openChannel(String(jid), String(name || ""))
        return true
    }

    // Scheduling takes the words out of the composer and gives them to the
    // daemon, which sends them at the chosen moment. The composer is only
    // cleared once the message is queued: losing what somebody wrote because a
    // dialog was dismissed would be worse than an unscheduled message.
    function openScheduleDialog() {
        // The word still being typed is part of the message.
        Qt.inputMethod.commit()
        if (composer.text.trim().length === 0)
            return false
        return scheduleSendDialog.openFor(composer.text, String(backend.selectedChat.title || ""))
    }

    function scheduleComposedMessage(sendAt) {
        const body = composer.text
        if (String(body).trim().length === 0)
            return false
        backend.scheduleMessage(body, sendAt)
        backend.setTyping(false)
        window.clearSentComposer()
        return true
    }

    function openScheduledMessages() {
        scheduledMessagesDialog.open()
        return true
    }

    function openChatImage(message) {
        if (!message || message.kind !== "image" || message.revoked)
            return
        const chat = String(backend.selectedChat.jid || "")
        const photos = ({})
        function include(item) {
            if (!item || !item.id || item.kind !== "image" || item.revoked
                    || String(item.chat_jid || chat) !== chat) return
            photos[String(item.id)] = item
        }
        for (const item of backend.sharedContent || []) include(item)
        for (let row = 0; row < backend.messages.rowCount(); ++row)
            include(backend.messages.data(backend.messages.index(row, 0), Qt.UserRole + 1))
        include(message)
        const ordered = Object.values(photos).sort((a, b) => Number(a.timestamp) - Number(b.timestamp)
                                                   || String(a.id).localeCompare(String(b.id)))
        const entries = ordered.map(item => {
            const mine = Boolean(item.from_me)
            const path = String(item.media_path || item.media_thumbnail || "")
            return {
                message: item,
                url: path ? localMediaUrl(path) : "",
                title: mine ? qsTr("You") : (item.sender_name || friendlyTitle(backend.selectedChat.title, chat)),
                avatar: !mine && !backend.selectedChat.is_group && backend.selectedChat.avatar_path
                    ? localMediaUrl(backend.selectedChat.avatar_path) : "",
                sentAt: formatMessageDate(item.timestamp)
            }
        })
        const selectedIndex = ordered.findIndex(item => item.id === message.id)
        if (!chat && selectedIndex >= 0) {
            // A standalone preview has no conversation authority. Keep viewing,
            // copying and saving available, but never expose message actions.
            const item = entries[selectedIndex]
            chatMediaViewer.openImage(item.url, item.title, item.avatar, item.sentAt,
                                      item.message.body || "", item.message.id)
            return
        }
        chatMediaViewer.openGallery(entries, selectedIndex,
                                    chat, String(backend.profile))
    }

    function completeChatImageDownload(messageId, path) {
        Playback.fileReady(messageId, path)
        if (chatMediaViewer.previewActive && chatMediaViewer.messageId === messageId)
            chatMediaViewer.replaceImage(window.localMediaUrl(path))
        if (window.infoDrawerOpen) {
            backend.refreshChatInfo()
            if (contactInfoDrawer.sharedView)
                backend.refreshSharedContent(contactInfoDrawer.activeCategory)
        }
    }

    function finishMessageJump(messageId, index) {
        pendingMessageJumpId = ""
        pendingMessageJumpAttempts = 0
        messageJumpRetry.stop()
        messageList.followTail = false
        highlightedMessageId = messageId
        Qt.callLater(function() {
            messageList.positionViewAtIndex(index, ListView.Center)
        })
        messageJumpHighlight.restart()
    }

    function resolvePendingMessageJump() {
        const messageId = pendingMessageJumpId
        if (!messageId)
            return
        const index = backend.messageIndex(messageId)
        if (index >= 0) {
            finishMessageJump(messageId, index)
            return
        }

        // A quoted message may sit outside the current 50-message page. Load
        // history page by page until it becomes part of the model, while
        // keeping the reader's viewport away from the conversation tail.
        if (pendingMessageJumpAttempts > 0 && !backend.canLoadOlderMessages()) {
            pendingMessageJumpId = ""
            pendingMessageJumpAttempts = 0
            messageJumpRetry.stop()
            transientNotice = qsTr("The quoted message is not available in this chat.")
            noticeTimer.restart()
            return
        }
        if (pendingMessageJumpAttempts >= 80) {
            pendingMessageJumpId = ""
            pendingMessageJumpAttempts = 0
            messageJumpRetry.stop()
            transientNotice = qsTr("The quoted message could not be loaded.")
            noticeTimer.restart()
            return
        }
        messageList.followTail = false
        pendingMessageJumpAttempts += 1
        backend.loadOlderMessages()
        if (!messageJumpRetry.running)
            messageJumpRetry.start()
    }

    // A search result names a message in a chat that is not open yet. The
    // existing jump pages history back until it finds the message, which would
    // page the conversation being left if it started before the new one had
    // loaded, so this waits for the first page to arrive.
    property string pendingMessageJumpChat: ""
    function jumpToMessageInChat(chatJid, chatTitle, messageId) {
        const jid = String(chatJid || "")
        const target = String(messageId || "")
        if (!jid || !target)
            return
        pendingMessageJumpChat = jid
        pendingMessageJumpId = target
        pendingMessageJumpAttempts = 0
        backend.openChat(jid, chatTitle)
        messageJumpArrival.ticks = 0
        messageJumpArrival.restart()
    }

    function jumpToMessage(messageId) {
        const target = String(messageId || "")
        if (!target)
            return
        pendingMessageJumpId = target
        pendingMessageJumpAttempts = 0
        resolvePendingMessageJump()
    }

    Loader {
        id: voiceRecorderLoader
        active: false
        sourceComponent: VoiceRecorder {
            onFinished: path => window.sendRecordedVoice(path)
            onFailed: message => {
                window.cancelVoiceRecording()
                window.transientError = message
                errorTimer.restart()
            }
        }
    }

    Connections {
        target: backend
        function onStatusPageRequested() {
            window.showSection("status")
        }
        // The rail's profile button shows the user's photo, which is only
        // read when Settings opens; ask once the account is connected.
        function onStatusChanged() {
            if (backend.status.connected === true && !backend.ownProfile.avatar_path && !backend.ownProfileLoading
                    && !window.ownPhotoRequested) {
                window.ownPhotoRequested = true
                backend.refreshOwnProfile()
            }
        }
        function onProfileChanged() {
            window.ownPhotoRequested = false
            // Cancel both active playback and downloads waiting to start it.
            // The shared player must never carry media into another account.
            Playback.stop()
            window.currentAnimationId = ""
            starredMessagesDialog.close()
            starredMessagesDialog.chatJid = ""
            window.starredOpen = false
            window.starredReturnChat = ""
        }
        function onErrorOccurred(message) {
            window.transientError = message
            errorTimer.restart()
        }
        function onNoticeOccurred(message) {
            window.transientNotice = message
            noticeTimer.restart()
        }
        function onUpdateAvailable(version) {
            if (!version || version === updateSettings.offeredVersion)
                return
            updateSettings.offeredVersion = version
            updatePromptDialog.open()
        }
        function onUpdateReady(path, version) {
            updateReadyDialog.open()
        }
        function onUpdateCheckFinished(available, version, error) {
            // A check that says nothing looks like a button that does nothing.
            if (error) {
                window.transientNotice = qsTr("Could not check for updates: %1").arg(error)
            } else if (available) {
                window.transientNotice = qsTr("Version %1 is available.").arg(version)
            } else {
                window.transientNotice = qsTr("WhatsAppGo is up to date.")
            }
            noticeTimer.restart()
        }
        function onUpdateFailed(message) {
            window.transientError = message
            errorTimer.restart()
        }
        function onDaemonConnectedChanged() {
            if (!backend.daemonConnected)
                return
            backend.refreshStatuses()
            // showSection() is what normally loads a section's side data, and it
            // never runs for the section the window already starts on.
            if (window.activeSection === "chats") {
                backend.refreshBlockedContacts()
                backend.refreshChatLabels()
            } else {
                window.showSection(window.activeSection)
            }
        }
        function onMediaReady(messageId, path) {
            window.completeChatImageDownload(messageId, path)
        }
        function onChatAvatarFetched(jid, path, error) {
            newChatPane.noteAvatar(jid, path)
            if (!chatMediaViewer.previewActive || jid !== chatMediaViewer.avatarJid)
                return
            if (path)
                chatMediaViewer.replaceImage(window.localMediaUrl(contactInfoDrawer.originalAvatarPath(path)))
            else
                chatMediaViewer.fullFailed(error)
        }
    }
    Timer { id: errorTimer; interval: 5000; onTriggered: window.transientError = "" }
    Timer { id: noticeTimer; interval: 3000; onTriggered: window.transientNotice = "" }
    Timer {
        id: messageJumpRetry
        interval: 250
        repeat: true
        onTriggered: window.resolvePendingMessageJump()
    }
    Timer {
        id: messageJumpArrival
        interval: 120
        repeat: true
        property int ticks: 0
        onTriggered: {
            if (window.pendingMessageJumpChat === "") {
                stop()
                return
            }
            ticks += 1
            if (backend.selectedChat.jid === window.pendingMessageJumpChat && messageList.count > 0) {
                stop()
                window.pendingMessageJumpChat = ""
                window.resolvePendingMessageJump()
                return
            }
            // The chat opened but never produced a page; give up rather than
            // leaving a jump armed for whatever the reader opens next.
            if (ticks > 60) {
                stop()
                window.pendingMessageJumpChat = ""
                window.pendingMessageJumpId = ""
                window.pendingMessageJumpAttempts = 0
            }
        }
    }
    Timer {
        id: messageJumpHighlight
        interval: 1600
        onTriggered: window.highlightedMessageId = ""
    }

    // Not being connected to the daemon is not the same as not being linked.
    // WhatsApp Web never answers a dropped connection with its QR page, and a
    // paired account that briefly loses the daemon must not be sent back to
    // linking, so the QR page waits until the daemon has actually reported the
    // account's state.
    readonly property bool accountStateKnown: backend.daemonConnected
        && String(backend.status.state || "") !== ""

    PairingPage {
        anchors.fill: parent
        visible: window.accountStateKnown && !backend.loggedIn
        previousProfile: window.previousProfile
        onSwitchRequested: profile => window.switchProfile(profile)
        onRenameRequested: profile => {
            renameAccountDialog.profile = profile
            renameAccountDialog.initialName = String(backend.profileDisplayNames[profile] || profile)
            renameAccountDialog.open()
        }
        // The switcher offers removal wherever it appears, so the pairing page
        // needs the same confirmation the main window uses; without it the
        // delete control on this page did nothing at all.
        onRemoveRequested: profile => {
            removeAccountDialog.profile = profile
            removeAccountDialog.open()
        }
    }

    // The connecting state keeps the account's own screen rather than showing
    // either the QR page or a blank window.
    ColumnLayout {
        anchors.centerIn: parent
        spacing: 12
        visible: !backend.loggedIn && !window.accountStateKnown
        BusyIndicator {
            Layout.alignment: Qt.AlignHCenter
            running: parent.visible
        }
        Label {
            objectName: "connectingLabel"
            Layout.alignment: Qt.AlignHCenter
            text: qsTr("Connecting to the WhatsAppGo service\u2026")
            color: Theme.textMuted
            font.pixelSize: 14
        }
    }

    RowLayout {
        anchors.fill: parent
        anchors.bottomMargin: bottomTabBar.height
        spacing: 0
        visible: backend.loggedIn

        Rectangle {
            id: navigationRail
            objectName: "navigationRail"
            Layout.preferredWidth: 64
            Layout.fillHeight: true
            // A narrow window has the bottom tab bar instead.
            visible: !window.narrow
            color: Theme.navigation

            ColumnLayout {
                objectName: "navigationRailColumn"
                anchors.fill: parent
                anchors.topMargin: 10
                anchors.bottomMargin: 10
                spacing: 4

                ThemedToolButton {
                    Layout.alignment: Qt.AlignHCenter
                    Layout.preferredWidth: 40
                    Layout.preferredHeight: 40
                    iconSource: Qt.resolvedUrl("icons/chats.svg")
                    iconTint: window.activeSection === "chats" ? Theme.text : Theme.icon
                    Accessible.name: qsTr("Chats")
                    Accessible.checked: window.activeSection === "chats"
                    onClicked: window.showSection("chats")
                    background: Rectangle {
                        objectName: "navigationChatsBackground"
                        radius: 12
                        color: parent.down ? Theme.navigationPressed
                            : window.activeSection === "chats" ? Theme.navigationSelected
                            : parent.hovered || parent.activeFocus ? Theme.navigationHover : "transparent"
                    }
                    Rectangle {
                        visible: window.totalUnreadCount > 0
                        anchors.right: parent.right
                        anchors.rightMargin: 2
                        anchors.top: parent.top
                        anchors.topMargin: 2
                        implicitWidth: Math.max(18, railUnread.implicitWidth + 8)
                        implicitHeight: 18
                        radius: 9
                        color: Theme.primary
                        Label {
                            id: railUnread
                            anchors.centerIn: parent
                            text: window.totalUnreadCount > 99 ? "99+" : window.totalUnreadCount
                            color: Theme.primaryText
                            font.pixelSize: 10
                            font.weight: Font.DemiBold
                        }
                    }
                    ToolTip.visible: hovered
                    ToolTip.text: Accessible.name
                }

                ThemedToolButton {
                    Layout.alignment: Qt.AlignHCenter
                    Layout.preferredWidth: 40
                    Layout.preferredHeight: 40
                    iconSource: "calls.svg"
                    iconTint: window.activeSection === "calls" ? Theme.text : Theme.icon
                    Accessible.name: qsTr("Calls")
                    onClicked: window.showSection("calls")
                    background: Rectangle {
                        radius: 12
                        color: parent.down ? Theme.navigationPressed
                            : window.activeSection === "calls" ? Theme.navigationSelected
                            : parent.hovered || parent.activeFocus ? Theme.navigationHover : "transparent"
                    }
                    ToolTip.visible: hovered
                    ToolTip.text: Accessible.name
                }

                ThemedToolButton {
                    Layout.alignment: Qt.AlignHCenter
                    Layout.preferredWidth: 40
                    Layout.preferredHeight: 40
                    iconSource: "status.svg"
                    iconTint: window.activeSection === "status" ? Theme.text : Theme.icon
                    Accessible.name: qsTr("Status")
                    onClicked: window.showSection("status")
                    background: Rectangle {
                        radius: 12
                        color: parent.down ? Theme.navigationPressed
                            : window.activeSection === "status" ? Theme.navigationSelected
                            : parent.hovered || parent.activeFocus ? Theme.navigationHover : "transparent"
                    }
                    ToolTip.visible: hovered
                    ToolTip.text: Accessible.name
                }

                ThemedToolButton {
                    Layout.alignment: Qt.AlignHCenter
                    Layout.preferredWidth: 40
                    Layout.preferredHeight: 40
                    iconSource: "channels.svg"
                    iconTint: window.activeSection === "channels" ? Theme.text : Theme.icon
                    Accessible.name: qsTr("Channels")
                    onClicked: window.showSection("channels")
                    background: Rectangle {
                        radius: 12
                        color: parent.down ? Theme.navigationPressed
                            : window.activeSection === "channels" ? Theme.navigationSelected
                            : parent.hovered || parent.activeFocus ? Theme.navigationHover : "transparent"
                    }
                    ToolTip.visible: hovered
                    ToolTip.text: Accessible.name
                }

                ThemedToolButton {
                    Layout.alignment: Qt.AlignHCenter
                    Layout.preferredWidth: 40
                    Layout.preferredHeight: 40
                    iconSource: "communities.svg"
                    iconTint: window.activeSection === "communities" ? Theme.text : Theme.icon
                    Accessible.name: qsTr("Communities")
                    onClicked: window.showSection("communities")
                    background: Rectangle {
                        radius: 12
                        color: parent.down ? Theme.navigationPressed
                            : window.activeSection === "communities" ? Theme.navigationSelected
                            : parent.hovered || parent.activeFocus ? Theme.navigationHover : "transparent"
                    }
                    ToolTip.visible: hovered
                    ToolTip.text: Accessible.name
                }

                Item { Layout.fillHeight: true }

                ThemedToolButton {
                    objectName: "navigationMediaButton"
                    Layout.alignment: Qt.AlignHCenter
                    Layout.preferredWidth: 40
                    Layout.preferredHeight: 40
                    iconSource: Qt.resolvedUrl("icons/gallery.svg")
                    iconTint: window.activeSection === "media" ? Theme.text : Theme.icon
                    Accessible.name: qsTr("Media from all chats")
                    onClicked: window.showSection("media")
                    background: Rectangle {
                        radius: 12
                        color: parent.down ? Theme.navigationPressed
                            : window.activeSection === "media" ? Theme.navigationSelected
                            : parent.hovered || parent.activeFocus ? Theme.navigationHover : "transparent"
                    }
                    ToolTip.visible: hovered
                    ToolTip.text: Accessible.name
                }

                ThemedToolButton {
                    Layout.alignment: Qt.AlignHCenter
                    Layout.preferredWidth: 40
                    Layout.preferredHeight: 40
                    objectName: "navigationProfileButton"
                    // WhatsApp Web's profile button is the user's own photo,
                    // or its default picture in the account's colour.
                    readonly property url photo: Theme.fileUrl(backend.ownProfile.avatar_path || "")
                    iconSource: ""
                    iconTint: window.activeSection === "profile" ? Theme.text : Theme.icon
                    Accessible.name: qsTr("Profile")
                    onClicked: window.showSection("profile")
                    background: Rectangle {
                        radius: 12
                        color: parent.down ? Theme.navigationPressed
                            : window.activeSection === "profile" ? Theme.navigationSelected
                            : parent.hovered || parent.activeFocus ? Theme.navigationHover : "transparent"
                    }
                    Avatar {
                        objectName: "navigationProfilePhoto"
                        anchors.centerIn: parent
                        diameter: 28
                        title: backend.status.user_name || ""
                        source: parent.photo
                        jid: String(backend.status.user_lid || "")
                        fallbackIdentity: true
                    }
                    // Updates live in Settings > Help; a release waiting to be
                    // installed is still worth noticing from the rail.
                    Rectangle {
                        objectName: "navigationUpdateDot"
                        visible: window.updateOffered || window.updateDownloaded
                        anchors.right: parent.right
                        anchors.top: parent.top
                        anchors.rightMargin: 4
                        anchors.topMargin: 4
                        width: 9
                        height: 9
                        radius: 4.5
                        color: Theme.brand
                        border.color: Theme.navigation
                        border.width: 2
                    }
                    Rectangle {
                        objectName: "navigationConnectionDot"
                        anchors.right: parent.right
                        anchors.bottom: parent.bottom
                        width: 11
                        height: 11
                        radius: 5.5
                        color: backend.status.state === "connected" ? Theme.brand : Theme.textMuted
                        border.color: Theme.navigation
                        border.width: 2
                    }
                    ToolTip.visible: hovered
                    ToolTip.text: Accessible.name
                }
            }

            Rectangle {
                anchors.right: parent.right
                anchors.top: parent.top
                anchors.bottom: parent.bottom
                width: 1
                color: Theme.border
            }
        }

        Rectangle {
            id: sidebar
            objectName: "chatSidebar"
            Layout.preferredWidth: window.narrow ? -1 : Math.max(360, Math.min(560, window.width * 0.40))
            Layout.fillWidth: window.narrow
            Layout.fillHeight: true
            color: Theme.surface
            border.color: Theme.border
            visible: window.activeSection === "chats" && !window.narrowConversation

            ColumnLayout {
                anchors.fill: parent
                spacing: 0

                Rectangle {
                    objectName: "chatSelectionBar"
                    Layout.fillWidth: true
                    Layout.preferredHeight: visible ? 64 : 0
                    visible: window.chatSelectionActive
                    color: Theme.surface

                    RowLayout {
                        anchors.fill: parent
                        anchors.leftMargin: 14
                        anchors.rightMargin: 14
                        spacing: 8

                        ThemedToolButton {
                            objectName: "chatSelectionCancelButton"
                            Layout.preferredWidth: 40
                            Layout.preferredHeight: 40
                            // A back arrow on a phone, as in WhatsApp's app.
                            iconSource: Qt.resolvedUrl(window.touchFirst ? "icons/back.svg" : "icons/close.svg")
                            iconSize: 20
                            Accessible.name: qsTr("Cancel selection")
                            onClicked: window.endChatSelection()
                            background: Rectangle { radius: 20; color: parent.hovered ? Theme.hoverRow : "transparent" }
                            ToolTip.visible: hovered
                            ToolTip.text: Accessible.name
                        }
                        Label {
                            objectName: "chatSelectionCountLabel"
                            Layout.fillWidth: true
                            text: window.touchFirst ? String(window.selectedChatJids.length)
                                : qsTr("%1 selected").arg(window.selectedChatJids.length)
                            color: Theme.text
                            font.pixelSize: 16
                            font.weight: Font.Medium
                        }
                        // The app's bar: Pin, Delete, Mute, Archive, then a menu.
                        Repeater {
                            model: window.touchFirst ? [
                                { name: "chatSelectionPinButton", icon: "icons/pin.svg",
                                  label: window.selectedChatsAllPinned ? qsTr("Unpin chats") : qsTr("Pin chats") },
                                { name: "chatSelectionDeleteButton", icon: "icons/delete.svg", label: qsTr("Delete chats") },
                                { name: "chatSelectionMuteButton", icon: window.selectedChatsAllMuted ? "icons/volume.svg" : "icons/mute.svg",
                                  label: window.selectedChatsAllMuted ? qsTr("Unmute chats") : qsTr("Mute chats") }
                            ] : []
                            ThemedToolButton {
                                required property var modelData
                                objectName: modelData.name
                                Layout.preferredWidth: 40
                                Layout.preferredHeight: 40
                                iconSource: Qt.resolvedUrl(modelData.icon)
                                iconSize: 20
                                Accessible.name: modelData.label
                                onClicked: {
                                    if (modelData.name === "chatSelectionPinButton") window.pinSelectedChats()
                                    else if (modelData.name === "chatSelectionDeleteButton") deleteChatsDialog.open()
                                    else window.muteSelectedChats()
                                }
                                background: Rectangle { radius: 20; color: parent.down ? Theme.pressedRow : "transparent" }
                            }
                        }
                        ThemedToolButton {
                            objectName: "chatSelectionReadButton"
                            visible: !window.touchFirst
                            Layout.preferredWidth: 40
                            Layout.preferredHeight: 40
                            enabled: window.selectedChatJids.length > 0
                            iconSource: Qt.resolvedUrl("icons/chats.svg")
                            iconSize: 20
                            Accessible.name: qsTr("Mark selected chats as read")
                            onClicked: window.readSelectedChats()
                            background: Rectangle { radius: 20; color: parent.hovered ? Theme.hoverRow : "transparent" }
                            ToolTip.visible: hovered
                            ToolTip.text: Accessible.name
                        }
                        ThemedToolButton {
                            objectName: "chatSelectionArchiveButton"
                            Layout.preferredWidth: 40
                            Layout.preferredHeight: 40
                            enabled: window.selectedChatJids.length > 0
                            iconSource: Qt.resolvedUrl("icons/archive.svg")
                            iconSize: 20
                            Accessible.name: window.showArchived ? qsTr("Restore selected chats") : qsTr("Archive selected chats")
                            onClicked: window.archiveSelectedChats()
                            background: Rectangle { radius: 20; color: parent.hovered ? Theme.hoverRow : "transparent" }
                            ToolTip.visible: hovered
                            ToolTip.text: Accessible.name
                        }
                        ThemedToolButton {
                            id: chatSelectionMenuButton
                            objectName: "chatSelectionMenuButton"
                            visible: window.touchFirst
                            Layout.preferredWidth: 40
                            Layout.preferredHeight: 40
                            iconSource: Qt.resolvedUrl("icons/menu.svg")
                            iconSize: 20
                            Accessible.name: qsTr("More options")
                            onClicked: chatSelectionMenu.toggleUnder(chatSelectionMenuButton)
                            background: Rectangle { radius: 20; color: parent.down ? Theme.pressedRow : "transparent" }
                        }
                    }

                    WhatsAppMenuPopup {
                        id: chatSelectionMenu
                        objectName: "chatSelectionMenu"
                        parent: Overlay.overlay
                        WhatsAppMenuItem {
                            objectName: "chatSelectionMarkItem"
                            text: window.selectedChatsAnyUnread ? qsTr("Mark as read") : qsTr("Mark as unread")
                            onClicked: { chatSelectionMenu.close(); window.markSelectedChats() }
                        }
                        WhatsAppMenuItem {
                            objectName: "chatSelectionAllItem"
                            text: qsTr("Select all")
                            onClicked: { chatSelectionMenu.close(); window.selectAllChats() }
                        }
                        WhatsAppMenuItem {
                            objectName: "chatSelectionFavoriteItem"
                            text: window.selectedChatsAllFavorite ? qsTr("Remove from Favorites") : qsTr("Add to Favorites")
                            onClicked: { chatSelectionMenu.close(); window.favoriteSelectedChats() }
                        }
                        // One picked chat also gets the row menu's Clear chat
                        // and, for a person, Block: a hold no longer opens that menu.
                        WhatsAppMenuItem {
                            objectName: "chatSelectionClearItem"
                            visible: window.selectedChatJids.length === 1
                            text: qsTr("Clear chat")
                            onClicked: { chatSelectionMenu.close(); clearPickedChatDialog.open() }
                        }
                        WhatsAppMenuItem {
                            objectName: "chatSelectionBlockItem"
                            readonly property string jid: window.selectedChatJids.length === 1 ? window.selectedChatJids[0] : ""
                            readonly property string domain: jid.split("@")[1] || ""
                            readonly property string userPart: jid.split("@")[0]
                            readonly property bool blocked: backend.blockedContacts.some(
                                other => String(other).split("@")[0] === userPart)
                            visible: jid !== "" && domain !== "g.us" && domain !== "newsletter" && domain !== "broadcast"
                            text: blocked ? qsTr("Unblock") : qsTr("Block")
                            onClicked: {
                                chatSelectionMenu.close()
                                backend.setContactBlocked(jid, !blocked)
                                window.endChatSelection()
                            }
                        }
                    }
                }

                Rectangle {
                    objectName: "chatListHeader"
                    Layout.fillWidth: true
                    Layout.preferredHeight: visible ? 64 : 0
                    visible: !window.chatSelectionActive && !window.phoneSearch
                    color: Theme.surface

                    RowLayout {
                        anchors.fill: parent
                        anchors.leftMargin: 20
                        anchors.rightMargin: 12
                        spacing: 4

                        Label {
                            Layout.fillWidth: true
                            Layout.minimumWidth: 0
                            elide: Text.ElideRight
                            // The archived list replaces the chats, so it is named the way a page is.
                            text: window.showArchived ? qsTr("Archived") : qsTr("WhatsAppGo")
                            color: window.showArchived ? Theme.text : Theme.primary
                            font.pixelSize: 18
                            font.weight: Font.Bold
                        }

                        AccountSwitcherButton {
                            id: accountSwitcherButton
                            objectName: "accountSwitcherButton"
                            // WhatsApp Web has one account and no switcher. A
                            // second one is added from Settings > WhatsAppGo.
                            visible: (backend.profiles || []).length > 1
                            Layout.preferredWidth: 40
                            Layout.preferredHeight: 40
                            profiles: backend.profiles
                            currentProfile: backend.profile
                            currentAccountName: backend.status.user_name
                                || (backend.status.user_jid ? "+" + String(backend.status.user_jid).split(/[:@]/)[0] : "")
                            displayNames: backend.profileDisplayNames
                            unreadCounts: backend.profileUnreadCounts
                            onSwitchRequested: profile => window.switchProfile(profile)
                            onRenameRequested: profile => {
                                renameAccountDialog.profile = profile
                                renameAccountDialog.initialName = String(backend.profileDisplayNames[profile] || profile)
                                renameAccountDialog.open()
                            }
                            onRemoveRequested: profile => {
                                removeAccountDialog.profile = profile
                                removeAccountDialog.open()
                            }
                            ToolTip.visible: hovered && !accountSwitcherButton.menuOpen
                            ToolTip.text: Accessible.name
                        }

                        ThemedToolButton {
                            id: sidebarMenuButton
                            objectName: "sidebarMenuButton"
                            Layout.preferredWidth: 40
                            Layout.preferredHeight: 40
                            iconSource: Qt.resolvedUrl("icons/menu.svg")
                            iconSize: 20
                            Accessible.name: qsTr("Main menu")
                            Accessible.description: sidebarMenu.opened ? qsTr("Menu open") : qsTr("Menu closed")
                            onClicked: sidebarMenu.toggleUnder(sidebarMenuButton)
                            background: Rectangle { radius: 20; color: parent.hovered ? Theme.hoverRow : "transparent" }
                            // A tooltip that stays up once the menu is open
                            // covers the menu it belongs to.
                            ToolTip.visible: hovered && !sidebarMenu.visible
                            ToolTip.text: Accessible.name

                            WhatsAppMenuPopup {
                                id: sidebarMenu
                                objectName: "sidebarMenu"
                                parent: Overlay.overlay
                                anchorItem: sidebarMenuButton

                                // WhatsApp Web's order: New group, Starred messages,
                                // Select chats, Mark all as read, then Log out. WhatsAppGo's own
                                // controls live in Settings > WhatsAppGo, and Join
                                // group with link is in New chat.
                                WhatsAppMenuItem {
                                    objectName: "newGroupMenuItem"
                                    text: qsTr("New group")
                                    iconSource: Qt.resolvedUrl("icons/communities.svg")
                                    onClicked: { sidebarMenu.close(); newGroupDialog.open() }
                                }
                                WhatsAppMenuItem {
                                    objectName: "starredMessagesMenuItem"
                                    text: qsTr("Starred messages")
                                    iconSource: Qt.resolvedUrl("icons/star.svg")
                                    onClicked: { sidebarMenu.close(); window.openStarred("") }
                                }
                                WhatsAppMenuItem {
                                    objectName: "selectChatsMenuItem"
                                    text: qsTr("Select chats")
                                    iconSource: Qt.resolvedUrl("icons/copy.svg")
                                    onClicked: { sidebarMenu.close(); window.beginChatSelection() }
                                }
                                // Web offers it only while something is unread.
                                WhatsAppMenuItem {
                                    objectName: "markAllReadMenuItem"
                                    visible: window.totalUnreadCount > 0
                                    height: visible ? implicitHeight : 0
                                    text: qsTr("Mark all as read")
                                    iconSource: Qt.resolvedUrl("icons/chats.svg")
                                    onClicked: { sidebarMenu.close(); backend.markAllChatsRead() }
                                }
                                // The rail has the media library; the bottom tab bar does not.
                                WhatsAppMenuItem {
                                    objectName: "mediaLibraryMenuItem"
                                    visible: window.narrow
                                    height: visible ? implicitHeight : 0
                                    text: qsTr("Media from all chats")
                                    iconSource: Qt.resolvedUrl("icons/gallery.svg")
                                    onClicked: { sidebarMenu.close(); window.showSection("media") }
                                }
                                Rectangle {
                                    width: parent.width
                                    height: 1
                                    color: Theme.border
                                }
                                WhatsAppMenuItem {
                                    objectName: "logoutMenuItem"
                                    text: qsTr("Log out")
                                    iconSource: Qt.resolvedUrl("icons/logout.svg")
                                    // Plain here, as on Web; red on the Settings page.
                                    onClicked: { sidebarMenu.close(); logoutDialog.open() }
                                }
                            }

                        }

                        ThemedToolButton {
                            Layout.preferredWidth: 40
                            Layout.preferredHeight: 40
                            iconSource: Qt.resolvedUrl("icons/new-chat.svg")
                            iconTint: Theme.primaryText
                            iconSize: 20
                            Accessible.name: qsTr("Start a new chat")
                            onClicked: window.openNewChat()
                            background: Rectangle {
                                radius: 20
                                color: parent.down ? Qt.darker(Theme.primary, 1.12) : Theme.primary
                            }
                            ToolTip.visible: hovered
                            ToolTip.text: Accessible.name
                        }
                    }
                }

                Rectangle {
                    Layout.fillWidth: true
                    Layout.preferredHeight: 64
                    color: Theme.surface

                    Rectangle {
                        anchors.fill: parent
                        anchors.leftMargin: 22
                        anchors.rightMargin: 22
                        anchors.topMargin: 12
                        anchors.bottomMargin: 12
                        radius: height / 2
                        color: Theme.surfaceMuted
                        // WhatsApp Web rings the pill in green while it has the
                        // caret, which is the only cue that typing searches.
                        // WhatsApp's app has no ring: a Back arrow says it.
                        border.width: searchField.activeFocus && !window.phoneSearch ? 2 : 0
                        border.color: Theme.primary

                        TintedIcon {
                            anchors.left: parent.left
                            anchors.leftMargin: 13
                            anchors.verticalCenter: parent.verticalCenter
                            visible: !window.phoneSearch
                            width: 18
                            height: 18
                            source: Qt.resolvedUrl("icons/search.svg")
                            tint: Theme.icon
                        }
                        ThemedToolButton {
                            objectName: "chatSearchBackButton"
                            anchors.left: parent.left
                            anchors.leftMargin: 4
                            anchors.verticalCenter: parent.verticalCenter
                            visible: window.phoneSearch
                            width: 36
                            height: 36
                            iconSource: Qt.resolvedUrl("icons/back.svg")
                            iconTint: Theme.icon
                            iconSize: 20
                            Accessible.name: qsTr("Close search")
                            onClicked: window.leavePhoneSearch()
                            background: Item {}
                        }
                        TextField {
                            id: searchField
                            objectName: "chatSearchField"
                            anchors.fill: parent
                            leftPadding: 42
                            rightPadding: 40
                            placeholderText: qsTr("Search or start a new chat")
                            EnterKey.type: Qt.EnterKeySearch
                            color: Theme.text
                            font.pixelSize: 14
                            Accessible.name: qsTr("Search chats")
                            // Programmatic clears do not raise onTextEdited, so
                            // the query follows the text itself.
                            onTextChanged: searchTimer.restart()
                            Keys.onEscapePressed: window.clearChatSearch()
                            background: Item {}
                        }
                        ThemedToolButton {
                            objectName: "chatSearchClear"
                            anchors.right: parent.right
                            anchors.rightMargin: 6
                            anchors.verticalCenter: parent.verticalCenter
                            visible: searchField.text.length > 0
                            width: 28
                            height: 28
                            iconSource: Qt.resolvedUrl("icons/close.svg")
                            iconTint: Theme.icon
                            iconSize: 16
                            Accessible.name: qsTr("Clear search")
                            onClicked: window.clearChatSearch()
                            background: Item {}
                        }
                    }
                }

                ChatFilterBar {
                    id: chatFilterBar
                    objectName: "chatFilterBar"
                    visible: !window.showArchived && !window.phoneSearch
                    Layout.fillWidth: true
                    Layout.preferredHeight: visible ? implicitHeight : 0
                    selectedFilter: window.chatFilter
                    unreadCount: window.totalUnreadCount
                    onFilterSelected: filter => window.chatFilter = filter
                    onNewListRequested: newListDialog.open()
                }

                // WhatsApp places filters first, then the archived-chat
                // destination before the conversation rows.
                ItemDelegate {
                    id: archivedRow
                    objectName: "archivedRow"
                    Layout.fillWidth: true
                    visible: !window.searching && !window.phoneSearch && (backend.archivedCount > 0 || window.showArchived)
                    height: visible ? 49 : 0
                    leftPadding: 7
                    rightPadding: 15
                    Accessible.name: window.showArchived ? qsTr("Back to chats") : qsTr("Archived chats")
                    onClicked: window.showArchived = !window.showArchived
                    background: Rectangle {
                        color: archivedRow.hovered ? Theme.hoverRow : Theme.surface
                    }
                    contentItem: RowLayout {
                        spacing: 13
                        // The glyph sits in the same column the chat avatars
                        // use, so the row's label starts on the chat titles
                        // rather than 20 px to their left.
                        Item {
                            Layout.preferredWidth: 56
                            Layout.preferredHeight: 40
                            Layout.leftMargin: 11
                            TintedIcon {
                                anchors.centerIn: parent
                                width: 20
                                height: 20
                                source: Qt.resolvedUrl(window.showArchived ? "icons/back.svg" : "icons/archive.svg")
                                tint: Theme.icon
                            }
                        }
                        Label {
                            Layout.fillWidth: true
                            text: window.showArchived ? qsTr("Back to chats") : qsTr("Archived")
                            color: Theme.textMuted
                            font.pixelSize: 15
                        }
                        Label {
                            visible: !window.showArchived && backend.archivedCount > 0
                            text: backend.archivedCount
                            color: Theme.textMuted
                            font.pixelSize: 12
                        }
                    }
                }

                Timer { id: searchTimer; interval: 120; onTriggered: backend.searchChats(searchField.text) }

                Item {
                    id: chatListViewport
                    objectName: "chatListViewport"
                    Layout.fillWidth: true
                    Layout.fillHeight: true

                    ListView {
                        id: chatList
                        objectName: "chatList"
                        anchors.left: parent.left
                        anchors.top: parent.top
                        anchors.bottom: parent.bottom
                        anchors.right: parent.right
                        anchors.leftMargin: 7
                        anchors.rightMargin: 8
                        visible: !window.searching
                        model: backend.chatListModel
                        spacing: 2
                        clip: true
                        reuseItems: true
                        // A row pooled while the chats were scrolled kept its
                        // chat when the archive reused it, so the archive showed
                        // chats that are not archived. Turning reuse off empties
                        // the pool, and it has to happen before the model
                        // changes: the new rows are made during that change.
                        Connections {
                            target: window
                            function onShowArchivedChanged() {
                                chatList.reuseItems = false
                                chatList.model = window.showArchived
                                    ? backend.archivedChatListModel : backend.chatListModel
                                chatList.reuseItems = true
                            }
                        }
                        boundsBehavior: Flickable.StopAtBounds
                        // Qt's own wheel handling flings: a quick turn of the
                        // wheel builds up speed and throws the list hundreds of
                        // rows. Move a fixed distance per notch instead, as the
                        // conversation does.
                        WheelHandler {
                            target: null
                            blocking: true
                            onWheel: event => {
                                chatList.cancelFlick()
                                const pixels = event.pixelDelta.y !== 0
                                    ? event.pixelDelta.y
                                    : event.angleDelta.y * 0.5
                                const end = chatList.originY + chatList.contentHeight - chatList.height
                                chatList.contentY = Math.max(chatList.originY,
                                    Math.min(end, chatList.contentY - pixels))
                            }
                        }
                        // The list arrives a page at a time. Nearing the end of
                        // what is loaded asks for the next page, so an account
                        // with more conversations than one page can be scrolled
                        // through rather than stopping dead. The end is measured
                        // from originY: a chat that moves to the top while the
                        // reader is further down grows the list upward, and
                        // originY goes negative by a row each time.
                        onContentYChanged: {
                            if (!window.showArchived && contentHeight > 0
                                    && contentY + height > originY + contentHeight - 600)
                                backend.loadMoreChats()
                        }
                        delegate: ChatListDelegate {
                            current: backend.selectedChat.jid === modelData.jid
                            draftText: window.draftPreviewForChat(String(modelData.jid || ""))
                            selectionActive: window.chatSelectionActive
                            selected: window.chatSelectionActive
                                && window.selectedChatJids.indexOf(String(modelData.jid || "")) >= 0
                            onSelectionToggled: jid => window.toggleChatSelection(jid)
                            holdSelects: window.touchFirst
                            onSelectionStarted: jid => {
                                window.beginChatSelection()
                                window.toggleChatSelection(jid)
                            }
                            statusGroupIndex: window.statusGroupIndexForJid(modelData.jid)
                            statusItemCount: statusGroupIndex >= 0
                                ? (backend.statusUpdates[statusGroupIndex].items || []).length : 0
                            onChosen: (jid, title) => backend.openChat(jid, title)
                            onStatusRequested: jid => window.openStatusAt(window.statusGroupIndexForJid(jid))
                            onAvatarRequested: jid => backend.refreshChatAvatar(jid)
                        }

                        Column {
                            anchors.centerIn: parent
                            spacing: 10
                            visible: chatList.count === 0 && !window.searching
                            Label {
                                anchors.horizontalCenter: parent.horizontalCenter
                                text: {
                                    if (searchField.text)
                                        return qsTr("No matching chats")
                                    if (window.chatFilter === "unread")
                                        return qsTr("No unread chats")
                                    if (window.chatFilter === "favorites")
                                        return qsTr("No favorite chats")
                                    if (window.chatFilter === "groups")
                                        return qsTr("No groups")
                                    return qsTr("No chats synced yet")
                                }
                                color: Theme.textMuted
                            }
                            Button {
                                anchors.horizontalCenter: parent.horizontalCenter
                                text: qsTr("Refresh")
                                flat: true
                                onClicked: backend.refreshChats()
                            }
                        }
                    }

                    OverlayScrollBar {
                        id: chatListScrollBar
                        objectName: "chatListScrollBar"
                        visible: !window.searching
                        anchors.top: parent.top
                        anchors.bottom: parent.bottom
                        anchors.right: parent.right
                        size: chatList.visibleArea.heightRatio
                        position: chatList.visibleArea.yPosition
                        active: chatList.moving
                        // position counts from originY, which a chat moving to
                        // the top makes negative. Leaving it out parked a drag
                        // to the bottom past the last row, on an empty list.
                        onPositionChanged: {
                            if (pressed)
                                chatList.contentY = chatList.originY + position * chatList.contentHeight
                        }
                    }

                    SearchResultsPane {
                        id: searchResultsPane
                        objectName: "searchResultsPane"
                        anchors.fill: parent
                        visible: window.searching
                        query: backend.chatQuery
                        chatHits: backend.chatSearchHits
                        contactHits: backend.contactSearchHits
                        messageHits: backend.messageSearchHits
                        // A chat or contact hit ends the search, on a phone
                        // too: WhatsApp's app keeps it only for a message hit.
                        onChatChosen: (jid, title) => window.afterKeyboard(() => {
                            backend.openChat(jid, title)
                            if (window.touchFirst)
                                window.leavePhoneSearch()
                            else
                                window.clearChatSearch()
                        })
                        // The conversation has to be open before the row can be
                        // found, and jumpToMessage pages back until it is.
                        onMessageChosen: (chatJid, chatTitle, messageId) => window.afterKeyboard(() => {
                            window.settleChatSearch()
                            window.jumpToMessageInChat(chatJid, chatTitle, messageId)
                        })
                    }
                }
            }

            NewChatPane {
                id: newChatPane
                objectName: "newChatPane"
                anchors.fill: parent
                visible: window.newChatOpen
                z: 10
                chats: backend.chats
                contacts: backend.addressBook
                ownJid: String(backend.status.user_jid || "")
                ownPhone: String(backend.status.user_phone || "")
                ownLid: String(backend.status.user_lid || "")
                onAvatarRequested: jid => backend.refreshChatAvatar(jid)
                // Asked for each time it opens: a contact saved on the phone
                // since shows up without a restart.
                onVisibleChanged: if (visible) backend.refreshAddressBook()
                onCloseRequested: window.newChatOpen = false
                onGroupRequested: newGroupDialog.open()
                onJoinRequested: joinGroupDialog.open()
                onCommunityRequested: newCommunityDialog.open()
                onChatSelected: (jid, title) => {
                    backend.openChat(jid, title)
                    window.newChatOpen = false
                }
                onPhoneRequested: phone => {
                    backend.startChat(phone)
                    window.newChatOpen = false
                }
                onUnavailableRequested: feature => {
                    window.transientNotice = qsTr("%1 is not supported yet").arg(feature)
                    noticeTimer.restart()
                }
            }
        }

        Rectangle {
            id: conversationPane
            Layout.fillWidth: true
            Layout.fillHeight: true
            objectName: "conversationPane"
            color: backend.selectedChat.jid ? Theme.chatBackground : Theme.emptyBackground
            visible: window.activeSection === "chats" && (!window.narrow || Boolean(backend.selectedChat.jid))

            Image {
                objectName: "chatBackgroundPattern"
                anchors.fill: parent
                source: Qt.resolvedUrl("assets/chat-background.png")
                fillMode: Image.Tile
                horizontalAlignment: Image.AlignLeft
                verticalAlignment: Image.AlignTop
                opacity: Theme.patternOpacity
                visible: Boolean(backend.selectedChat.jid) && settingsPane.showWallpaper
                smooth: false
                cache: true
                Accessible.ignored: true
            }

            StartPage {
                anchors.fill: parent
                visible: !backend.selectedChat.jid
                onNewChatRequested: window.openNewChat()
                onNewGroupRequested: newGroupDialog.open()
            }

            ColumnLayout {
                anchors.fill: parent
                visible: Boolean(backend.selectedChat.jid)
                spacing: 0

                // On a phone the bar is WhatsApp's app's: a back arrow, the
                // count, and for one message Reply, Star, Delete, Forward and
                // a menu; for several, Star, Delete and Forward.
                Rectangle {
                    objectName: "messageSelectionBar"
                    Layout.fillWidth: true
                    Layout.preferredHeight: visible ? 64 : 0
                    visible: window.messageSelectionActive
                    color: Theme.surface

                    readonly property bool phone: window.touchFirst
                    readonly property var sole: window.soleSelectedMessage

                    RowLayout {
                        anchors.fill: parent
                        anchors.leftMargin: parent.phone ? 4 : 14
                        anchors.rightMargin: parent.phone ? 4 : 14
                        spacing: parent.phone ? 2 : 10

                        ThemedToolButton {
                            objectName: "messageSelectionCancelButton"
                            Layout.preferredWidth: 40
                            Layout.preferredHeight: 40
                            iconSource: Qt.resolvedUrl(parent.parent.phone ? "icons/back.svg" : "icons/close.svg")
                            iconSize: parent.parent.phone ? 22 : 20
                            Accessible.name: qsTr("Cancel selection")
                            onClicked: window.endMessageSelection()
                            background: Rectangle { radius: 20; color: parent.hovered ? Theme.hoverRow : "transparent" }
                            ToolTip.visible: hovered
                            ToolTip.text: Accessible.name
                        }
                        Label {
                            objectName: "messageSelectionCountLabel"
                            Layout.fillWidth: true
                            text: parent.parent.phone ? String(window.selectedMessages.length)
                                                      : qsTr("%1 selected").arg(window.selectedMessages.length)
                            color: Theme.text
                            font.pixelSize: parent.parent.phone ? 20 : 16
                            font.weight: Font.Medium
                        }
                        ThemedToolButton {
                            objectName: "messageSelectionReplyButton"
                            Layout.preferredWidth: 40
                            Layout.preferredHeight: 40
                            visible: parent.parent.phone && window.messageActionAllowed(parent.parent.sole, "reply")
                            iconSource: Qt.resolvedUrl("icons/reply.svg")
                            iconSize: 20
                            Accessible.name: qsTr("Reply")
                            onClicked: window.runSoleSelectionAction("reply")
                            background: Rectangle { radius: 20; color: parent.hovered ? Theme.hoverRow : "transparent" }
                        }
                        // A message that can still be edited has Edit here,
                        // and Star moves into the menu.
                        ThemedToolButton {
                            objectName: "messageSelectionEditButton"
                            Layout.preferredWidth: 40
                            Layout.preferredHeight: 40
                            visible: parent.parent.phone && window.messageActionAllowed(parent.parent.sole, "edit")
                            iconSource: Qt.resolvedUrl("icons/edit.svg")
                            iconSize: 20
                            Accessible.name: qsTr("Edit")
                            onClicked: window.runSoleSelectionAction("edit")
                            background: Rectangle { radius: 20; color: parent.hovered ? Theme.hoverRow : "transparent" }
                        }
                        ThemedToolButton {
                            objectName: "messageSelectionStarButton"
                            Layout.preferredWidth: 40
                            Layout.preferredHeight: 40
                            // A phone leaves out what a deleted message cannot do.
                            visible: !(parent.parent.phone && window.messageActionAllowed(parent.parent.sole, "edit"))
                                && (!parent.parent.phone || window.selectionStarrable)
                            enabled: window.selectionStarrable
                            iconSource: Qt.resolvedUrl(window.selectionAllStarred ? "icons/star-filled.svg" : "icons/star.svg")
                            iconSize: 20
                            Accessible.name: window.selectionAllStarred ? qsTr("Unstar selected messages") : qsTr("Star selected messages")
                            onClicked: window.starSelectedMessages(!window.selectionAllStarred)
                            background: Rectangle { radius: 20; color: parent.hovered ? Theme.hoverRow : "transparent" }
                            ToolTip.visible: hovered
                            ToolTip.text: Accessible.name
                        }
                        // The phone puts Delete before Forward, and not in red.
                        ThemedToolButton {
                            objectName: "messageSelectionPhoneDeleteButton"
                            Layout.preferredWidth: 40
                            Layout.preferredHeight: 40
                            visible: parent.parent.phone && window.selectionDeletable
                            iconSource: Qt.resolvedUrl("icons/delete.svg")
                            iconSize: 20
                            Accessible.name: qsTr("Delete selected messages")
                            onClicked: {
                                window.requestDelete(window.selectedMessages)
                                window.endMessageSelection()
                            }
                            background: Rectangle { radius: 20; color: parent.hovered ? Theme.hoverRow : "transparent" }
                        }
                        ThemedToolButton {
                            objectName: "messageSelectionForwardButton"
                            Layout.preferredWidth: 40
                            Layout.preferredHeight: 40
                            visible: !parent.parent.phone || window.selectionForwardable
                            enabled: window.selectionForwardable
                            iconSource: Qt.resolvedUrl("icons/forward.svg")
                            iconSize: 20
                            Accessible.name: qsTr("Forward selected messages")
                            onClicked: {
                                forwardDialog.messageIds = window.selectedMessages.map(m => m.id)
                                forwardDialog.messageId = ""
                                window.endMessageSelection()
                                forwardDialog.open()
                            }
                            background: Rectangle { radius: 20; color: parent.hovered ? Theme.hoverRow : "transparent" }
                            ToolTip.visible: hovered
                            ToolTip.text: Accessible.name
                        }
                        ThemedToolButton {
                            objectName: "messageSelectionDeleteButton"
                            Layout.preferredWidth: 40
                            Layout.preferredHeight: 40
                            visible: !parent.parent.phone
                            enabled: window.selectionDeletable
                            iconSource: Qt.resolvedUrl("icons/delete.svg")
                            iconSize: 20
                            iconTint: Theme.danger
                            Accessible.name: qsTr("Delete selected messages")
                            onClicked: {
                                window.requestDelete(window.selectedMessages)
                                window.endMessageSelection()
                            }
                            background: Rectangle { radius: 20; color: parent.hovered ? Theme.hoverRow : "transparent" }
                            ToolTip.visible: hovered
                            ToolTip.text: Accessible.name
                        }
                        ThemedToolButton {
                            id: messageSelectionMenuButton
                            objectName: "messageSelectionMenuButton"
                            Layout.preferredWidth: 40
                            Layout.preferredHeight: 40
                            visible: parent.parent.phone && parent.parent.sole !== null
                            iconSource: Qt.resolvedUrl("icons/menu.svg")
                            iconSize: 20
                            Accessible.name: qsTr("More options")
                            onClicked: messageSelectionMenu.toggleUnder(messageSelectionMenuButton)
                            background: Rectangle { radius: 20; color: parent.hovered ? Theme.hoverRow : "transparent" }

                            WhatsAppMenuPopup {
                                id: messageSelectionMenu
                                objectName: "messageSelectionMenu"
                                parent: Overlay.overlay
                                width: 200
                                anchorItem: messageSelectionMenuButton
                                readonly property var sole: window.soleSelectedMessage

                                // Official's order, without what WhatsApp's
                                // linked devices cannot do (security code,
                                // translate).
                                WhatsAppMenuItem {
                                    objectName: "messageSelectionStarItem"
                                    visible: window.messageActionAllowed(messageSelectionMenu.sole, "edit")
                                        && window.messageActionAllowed(messageSelectionMenu.sole, "star")
                                    height: visible ? implicitHeight : 0
                                    text: messageSelectionMenu.sole && messageSelectionMenu.sole.starred ? qsTr("Unstar") : qsTr("Star")
                                    onClicked: { messageSelectionMenu.close(); window.runSoleSelectionAction("star") }
                                }
                                WhatsAppMenuItem {
                                    objectName: "messageSelectionInfoItem"
                                    visible: window.messageActionAllowed(messageSelectionMenu.sole, "info")
                                    height: visible ? implicitHeight : 0
                                    text: qsTr("Info")
                                    onClicked: { messageSelectionMenu.close(); window.runSoleSelectionAction("info") }
                                }
                                WhatsAppMenuItem {
                                    objectName: "messageSelectionCopyItem"
                                    visible: window.messageActionAllowed(messageSelectionMenu.sole, "copy")
                                    height: visible ? implicitHeight : 0
                                    text: qsTr("Copy")
                                    onClicked: { messageSelectionMenu.close(); window.runSoleSelectionAction("copy") }
                                }
                                WhatsAppMenuItem {
                                    objectName: "messageSelectionCopyImageItem"
                                    visible: window.messageActionAllowed(messageSelectionMenu.sole, "copyImage")
                                    height: visible ? implicitHeight : 0
                                    text: qsTr("Copy image")
                                    onClicked: { messageSelectionMenu.close(); window.runSoleSelectionAction("copyImage") }
                                }
                                WhatsAppMenuItem {
                                    objectName: "messageSelectionPinItem"
                                    visible: window.messageActionAllowed(messageSelectionMenu.sole, "pin")
                                    height: visible ? implicitHeight : 0
                                    text: qsTr("Pin")
                                    onClicked: { messageSelectionMenu.close(); window.runSoleSelectionAction("pin") }
                                }
                                WhatsAppMenuItem {
                                    objectName: "messageSelectionHistoryItem"
                                    visible: window.messageActionAllowed(messageSelectionMenu.sole, "history")
                                    height: visible ? implicitHeight : 0
                                    text: qsTr("Edit history")
                                    onClicked: { messageSelectionMenu.close(); window.runSoleSelectionAction("history") }
                                }
                            }
                        }
                    }
                }

                // On a phone the search lives in the header, as in WhatsApp's
                // app: the chat stays in view under it while the keyboard is up.
                Rectangle {
                    id: conversationSearchBar
                    objectName: "conversationSearchBar"
                    Layout.fillWidth: true
                    Layout.preferredHeight: visible ? 60 : 0
                    visible: window.phoneChatSearch && !window.messageSelectionActive
                    color: Theme.surface
                    // Results come newest first: Enter goes to the newest,
                    // the up arrow to older ones.
                    property int hit: -1
                    readonly property var results: backend.searchResults
                    readonly property string hitId: hit >= 0 && hit < results.length ? String(results[hit].id || "") : ""
                    onResultsChanged: hit = -1
                    function go(index) {
                        if (index < 0 || index >= results.length)
                            return
                        hit = index
                        window.jumpToMessage(hitId)
                    }

                    // One rounded bar on the header, as in the app.
                    Rectangle {
                        objectName: "conversationSearchPill"
                        anchors.fill: parent
                        anchors.leftMargin: 16
                        anchors.rightMargin: 16
                        anchors.topMargin: 10
                        anchors.bottomMargin: 2
                        radius: height / 2
                        color: Theme.conversationSearchPill

                        RowLayout {
                            anchors.fill: parent
                            anchors.leftMargin: 4
                            anchors.rightMargin: 4
                            spacing: 4

                            ThemedToolButton {
                                objectName: "conversationSearchBackButton"
                                Layout.preferredWidth: 44
                                Layout.preferredHeight: 44
                                iconSource: Qt.resolvedUrl("icons/back.svg")
                                iconSize: 22
                                Accessible.name: qsTr("Close search")
                                onClicked: window.closeConversationSearch()
                                background: Rectangle { radius: 22; color: parent.down ? Theme.pressedRow : "transparent" }
                            }
                            TextField {
                                id: conversationSearchField
                                objectName: "conversationSearchField"
                                Layout.fillWidth: true
                                placeholderText: qsTr("Search…")
                                placeholderTextColor: Theme.textMuted
                                color: Theme.text
                                font.pixelSize: 18
                                inputMethodHints: Qt.ImhNoPredictiveText
                                EnterKey.type: Qt.EnterKeySearch
                                background: Item {}
                                Accessible.name: qsTr("Search messages in this chat")
                                onTextEdited: backend.searchMessages(text)
                                onAccepted: conversationSearchBar.go(0)
                            }
                            ThemedToolButton {
                                objectName: "conversationSearchOlderButton"
                                visible: conversationSearchBar.results.length > 0
                                Layout.preferredWidth: 44
                                Layout.preferredHeight: 44
                                iconSource: Qt.resolvedUrl("icons/chevron-down.svg")
                                rotation: 180
                                iconSize: 22
                                enabled: conversationSearchBar.hit < conversationSearchBar.results.length - 1
                                Accessible.name: qsTr("Older match")
                                onClicked: conversationSearchBar.go(conversationSearchBar.hit + 1)
                                background: Rectangle { radius: 22; color: parent.down ? Theme.pressedRow : "transparent" }
                            }
                            ThemedToolButton {
                                objectName: "conversationSearchNewerButton"
                                visible: conversationSearchBar.results.length > 0
                                Layout.preferredWidth: 44
                                Layout.preferredHeight: 44
                                iconSource: Qt.resolvedUrl("icons/chevron-down.svg")
                                iconSize: 22
                                enabled: conversationSearchBar.hit > 0
                                Accessible.name: qsTr("Newer match")
                                onClicked: conversationSearchBar.go(conversationSearchBar.hit - 1)
                                background: Rectangle { radius: 22; color: parent.down ? Theme.pressedRow : "transparent" }
                            }
                            ThemedToolButton {
                                objectName: "conversationSearchDateButton"
                                visible: conversationSearchBar.results.length === 0
                                Layout.preferredWidth: 44
                                Layout.preferredHeight: 44
                                iconSource: Qt.resolvedUrl("icons/calendar.svg")
                                iconSize: 22
                                Accessible.name: qsTr("Go to date")
                                onClicked: messageDateDialog.open()
                                background: Rectangle { radius: 22; color: parent.down ? Theme.pressedRow : "transparent" }
                            }
                        }
                    }
                }

                Rectangle {
                    Layout.fillWidth: true
                    Layout.preferredHeight: visible ? 64 : 0
                    visible: !window.messageSelectionActive && !window.phoneChatSearch
                    color: Theme.surface

                    RowLayout {
                        anchors.fill: parent
                        anchors.leftMargin: window.narrow ? 4 : 14
                        anchors.rightMargin: window.narrow ? 4 : 10
                        spacing: window.narrow ? 4 : 10

                        // The list is hidden behind a conversation in a narrow
                        // window; this is the way back to it.
                        ThemedToolButton {
                            objectName: "conversationBackButton"
                            visible: window.narrow
                            Layout.preferredWidth: 44
                            Layout.preferredHeight: 44
                            iconSource: Qt.resolvedUrl("icons/back.svg")
                            iconSize: 22
                            Accessible.name: qsTr("Back to chats")
                            onClicked: backend.closeChat()
                            background: Rectangle { radius: 22; color: parent.down ? Theme.pressedRow : parent.hovered ? Theme.hoverRow : "transparent" }
                        }

                        Button {
                            id: contactHeaderButton
                            objectName: "contactHeaderButton"
                            Layout.fillWidth: true
                            Layout.preferredHeight: 56
                            flat: true
                            leftPadding: 0
                            rightPadding: 8
                            Accessible.name: qsTr("Open contact information for %1").arg(window.friendlyTitle(backend.selectedChat.title, backend.selectedChat.jid))
                            Accessible.description: window.selectedPresenceText()
                            onClicked: window.openContactInfo()
                            background: Rectangle {
                                radius: 10
                                color: parent.down ? Theme.pressedRow : parent.hovered ? Theme.hoverRow : "transparent"
                            }
                            contentItem: RowLayout {
                                spacing: 10
                                Avatar {
                                    objectName: "conversationAvatar"
                                    Layout.preferredWidth: 48
                                    Layout.preferredHeight: 48
                                    diameter: 48
                                    title: window.friendlyTitle(backend.selectedChat.title, backend.selectedChat.jid)
                                    jid: String(backend.selectedChat.jid || "")
                                    fallbackIdentity: title.startsWith("+") || title.startsWith(qsTr("Contact ·"))
                                    letterName: String(backend.selectedChat.push_name || "")
                                    source: Theme.fileUrl(backend.selectedChat.avatar_path)
                                    Accessible.ignored: true
                                    // While the chat's timer is on, Web marks the
                                    // picture with the timer's clock: a disc 60 %
                                    // of the picture, centred a quarter in from
                                    // the corner, the clock 40 %.
                                    Rectangle {
                                        objectName: "conversationTimerBadge"
                                        visible: Number(backend.selectedChat.disappearing_seconds || 0) > 0
                                        width: Math.round(parent.width * 0.6)
                                        height: width
                                        radius: width / 2
                                        x: Math.round(parent.width * 0.75 - width / 2)
                                        y: Math.round(parent.height * 0.75 - height / 2)
                                        color: Theme.surface
                                        TintedIcon {
                                            objectName: "conversationTimerClock"
                                            anchors.centerIn: parent
                                            width: Math.round(parent.parent.width * 0.4)
                                            height: width
                                            source: Qt.resolvedUrl("icons/timer-badge.svg")
                                            tint: Theme.iconMuted
                                        }
                                    }
                                }
                                ColumnLayout {
                                    Layout.fillWidth: true
                                    Layout.minimumWidth: 0
                                    spacing: 1
                                    Label {
                                        objectName: "conversationTitle"
                                        Layout.fillWidth: true
                                        Layout.minimumWidth: 0
                                        text: window.friendlyTitle(backend.selectedChat.title, backend.selectedChat.jid)
                                        color: Theme.text
                                        font.pixelSize: 17
                                        font.weight: Font.Medium
                                        // The header reads left to right, so the
                                        // name begins beside the avatar whatever
                                        // script it is written in.
                                        horizontalAlignment: Text.AlignLeft
                                        elide: Text.ElideRight
                                    }
                                    Label {
                                        objectName: "contactPresenceLabel"
                                        Layout.fillWidth: true
                                        Layout.minimumWidth: 0
                                        text: window.selectedPresenceText()
                                        textFormat: Text.PlainText
                                        // A list of members is cut at its end, as WhatsApp cuts it.
                                        elide: String(backend.selectedChat.jid || "").endsWith("@g.us") ? Text.ElideRight : Text.ElideMiddle
                                        visible: text !== ""
                                        color: Theme.textMuted
                                        font.pixelSize: 12
                                        ToolTip.visible: truncated && (contactHeaderButton.hovered || contactHeaderButton.activeFocus)
                                        ToolTip.text: Theme.toolTipText(text)
                                    }
                                }
                            }
                        }

                        ThemedToolButton {
                            // A fingertip needs more room than a pointer.
                            Layout.preferredWidth: window.narrow ? 44 : 40
                            Layout.preferredHeight: window.narrow ? 44 : 40
                            iconSource: Qt.resolvedUrl("icons/search.svg")
                            iconSize: 20
                            Accessible.name: qsTr("Search message history")
                            onClicked: window.openConversationSearch()
                            background: Rectangle { radius: 20; color: parent.hovered ? Theme.hoverRow : "transparent" }
                            ToolTip.visible: hovered
                            ToolTip.text: Accessible.name
                        }

                        ThemedToolButton {
                            id: conversationMenuButton
                            objectName: "conversationMenuButton"
                            Layout.preferredWidth: window.narrow ? 44 : 40
                            Layout.preferredHeight: window.narrow ? 44 : 40
                            iconSource: Qt.resolvedUrl("icons/menu.svg")
                            iconSize: 20
                            Accessible.name: qsTr("Conversation menu")
                            Accessible.description: conversationMenu.opened ? qsTr("Menu open") : qsTr("Menu closed")
                            onClicked: conversationMenu.toggleUnder(conversationMenuButton)
                            background: Rectangle { radius: 20; color: parent.hovered ? Theme.hoverRow : "transparent" }
                            ToolTip.visible: hovered && !conversationMenu.visible
                            ToolTip.text: Accessible.name

                            WhatsAppMenuPopup {
                                id: conversationMenu
                                objectName: "conversationMenu"
                                parent: Overlay.overlay
                                width: 238
                                anchorItem: conversationMenuButton

                                WhatsAppMenuItem {
                                    objectName: "conversationContactInfoItem"
                                    text: backend.selectedChat.is_group ? qsTr("Group info") : qsTr("Contact info")
                                    iconSource: Qt.resolvedUrl("icons/info.svg")
                                    onClicked: { conversationMenu.close(); window.openContactInfo() }
                                }
                                WhatsAppMenuItem {
                                    objectName: "conversationSearchItem"
                                    text: qsTr("Search")
                                    iconSource: Qt.resolvedUrl("icons/search.svg")
                                    onClicked: { conversationMenu.close(); window.openConversationSearch() }
                                }
                                WhatsAppMenuItem {
                                    objectName: "conversationSelectItem"
                                    text: qsTr("Select messages")
                                    iconSource: Qt.resolvedUrl("icons/select.svg")
                                    onClicked: { conversationMenu.close(); window.beginMessageSelection() }
                                }
                                // WhatsApp's app has nothing beside the box but
                                // send, so on a phone scheduling lives here.
                                WhatsAppMenuItem {
                                    objectName: "conversationScheduleItem"
                                    readonly property bool offered: window.touchFirst && !window.selectedIsChannel
                                        && (composer.text.trim().length > 0 || composer.preeditText.length > 0)
                                    visible: offered
                                    height: visible ? implicitHeight : 0
                                    text: qsTr("Schedule message")
                                    iconSource: Qt.resolvedUrl("icons/calendar.svg")
                                    onClicked: { conversationMenu.close(); window.openScheduleDialog() }
                                }
                                WhatsAppMenuItem {
                                    objectName: "conversationMuteItem"
                                    // A channel is muted on WhatsApp's side, not
                                    // for a while here.
                                    readonly property bool muted: window.selectedIsChannel
                                        ? Boolean(window.selectedChannel.muted)
                                        : Number(backend.selectedChat.muted_until || 0) > Date.now()
                                    text: muted ? qsTr("Unmute notifications") : qsTr("Mute notifications")
                                    iconSource: Qt.resolvedUrl("icons/mute.svg")
                                    onClicked: {
                                        conversationMenu.close()
                                        if (window.selectedIsChannel)
                                            backend.setChannelMuted(backend.selectedChat.jid, !muted)
                                        else
                                            window.requestChatMute(!muted)
                                    }
                                }
                                // Leaving a followed channel is done from the
                                // channel, as on Web. Its owner cannot leave it.
                                WhatsAppMenuItem {
                                    objectName: "conversationUnfollowItem"
                                    readonly property bool offered: window.selectedIsChannel
                                        && Boolean(window.selectedChannel.jid) && window.selectedChannel.role !== "owner"
                                    visible: offered
                                    text: qsTr("Unfollow channel")
                                    iconSource: Qt.resolvedUrl("icons/logout.svg")
                                    onClicked: {
                                        conversationMenu.close()
                                        backend.setChannelFollowed(backend.selectedChat.jid, false)
                                    }
                                }
                                // WhatsApp Web's order: the chat's own entries,
                                // then, below a divider, the ones that end or
                                // empty it. Web does not colour those red.
                                WhatsAppMenuItem {
                                    objectName: "conversationDisappearingItem"
                                    text: qsTr("Disappearing messages")
                                    iconSource: Qt.resolvedUrl("icons/disappearing.svg")
                                    onClicked: { conversationMenu.close(); window.openDisappearing() }
                                }
                                WhatsAppMenuItem {
                                    objectName: "conversationFavoriteItem"
                                    readonly property bool favorite: Boolean(backend.selectedChat.favorite)
                                    text: favorite ? qsTr("Remove from Favorites") : qsTr("Add to Favorites")
                                    iconSource: Qt.resolvedUrl("icons/heart.svg")
                                    onClicked: {
                                        conversationMenu.close()
                                        backend.setChatFavorite(backend.selectedChat.jid, !favorite)
                                    }
                                }
                                WhatsAppMenuItem {
                                    objectName: "conversationAddToListItem"
                                    text: qsTr("Add to list")
                                    iconSource: Qt.resolvedUrl("icons/sort.svg")
                                    submenu: true
                                    onClicked: {
                                        conversationMenu.close()
                                        shortcutListsMenu.targetJid = String(backend.selectedChat.jid)
                                        shortcutListsMenu.targetProfile = String(backend.profile)
                                        shortcutListsMenu.open()
                                    }
                                }
                                WhatsAppMenuItem {
                                    objectName: "conversationExportItem"
                                    text: qsTr("Export chat")
                                    iconSource: Qt.resolvedUrl("icons/download.svg")
                                    onClicked: { conversationMenu.close(); exportChatDialog.open() }
                                }
                                WhatsAppMenuItem {
                                    objectName: "conversationCloseItem"
                                    text: qsTr("Close chat")
                                    iconSource: Qt.resolvedUrl("icons/close.svg")
                                    onClicked: { conversationMenu.close(); backend.closeChat() }
                                }
                                WhatsAppMenuDivider { objectName: "conversationMenuDivider" }
                                WhatsAppMenuItem {
                                    objectName: "conversationBlockItem"
                                    readonly property bool blocked:
                                        backend.blockedContacts.indexOf(String(backend.selectedChat.jid || "")) >= 0
                                    // Groups have no block, so the entry stays
                                    // out of a group's menu rather than failing
                                    // when pressed.
                                    visible: !backend.selectedChat.is_group
                                    text: blocked ? qsTr("Unblock") : qsTr("Block")
                                    iconSource: Qt.resolvedUrl("icons/block.svg")
                                    onClicked: {
                                        conversationMenu.close()
                                        backend.setContactBlocked(backend.selectedChat.jid, !blocked)
                                    }
                                }
                                WhatsAppMenuItem {
                                    objectName: "conversationClearItem"
                                    text: qsTr("Clear chat")
                                    iconSource: Qt.resolvedUrl("icons/clear-chat.svg")
                                    onClicked: { conversationMenu.close(); conversationClearDialog.open() }
                                }
                                WhatsAppMenuItem {
                                    objectName: "conversationDeleteItem"
                                    text: qsTr("Delete chat")
                                    iconSource: Qt.resolvedUrl("icons/delete.svg")
                                    onClicked: { conversationMenu.close(); conversationDeleteDialog.open() }
                                }
                            }
                        }
                    }

                    Rectangle {
                        anchors.left: parent.left
                        anchors.right: parent.right
                        anchors.bottom: parent.bottom
                        height: 1
                        color: Theme.border
                    }
                }

                Rectangle {
                    id: pinnedMessageBar
                    objectName: "pinnedMessageBar"
                    readonly property var pinned: backend.chatInfo.pinned_message || ({})
                    Layout.fillWidth: true
                    Layout.preferredHeight: visible ? 46 : 0
                    visible: Boolean(pinned.id)
                    color: Theme.surfaceRaised
                    border.color: Theme.border

                    RowLayout {
                        anchors.fill: parent
                        anchors.leftMargin: 16
                        anchors.rightMargin: 10
                        spacing: 12

                        TintedIcon {
                            Layout.preferredWidth: 20
                            Layout.preferredHeight: 20
                            source: Qt.resolvedUrl("icons/pin.svg")
                            tint: Theme.textMuted
                        }
                        Label {
                            Layout.fillWidth: true
                            text: pinnedMessageBar.pinned.body
                                  || pinnedMessageBar.pinned.media_name
                                  || qsTr("Pinned message")
                            color: Theme.textMuted
                            font.pixelSize: 13
                            elide: Text.ElideRight
                            maximumLineCount: 1
                            Accessible.name: qsTr("Pinned message: %1").arg(text)
                        }
                        ThemedToolButton {
                            id: pinnedMessageMenuButton
                            Layout.preferredWidth: 40
                            Layout.preferredHeight: 40
                            iconSource: Qt.resolvedUrl("icons/chevron-right.svg")
                            iconSize: 18
                            rotation: 90
                            Accessible.name: qsTr("Pinned message actions")
                            onClicked: pinnedMessageMenu.open()
                            background: Rectangle { radius: 20; color: parent.hovered ? Theme.hoverRow : "transparent" }
                        }
                    }

                    TapHandler {
                        onTapped: pinnedMessageMenu.openUnder(pinnedMessageBar)
                    }

                    WhatsAppMenuPopup {
                        id: pinnedMessageMenu
                        objectName: "pinnedMessageMenu"
                        parent: Overlay.overlay
                        width: 210
                        anchorItem: pinnedMessageBar
                        anchorOffsetX: -10

                        WhatsAppMenuItem {
                            text: qsTr("Unpin")
                            iconSource: Qt.resolvedUrl("icons/pin.svg")
                            onClicked: {
                                pinnedMessageMenu.close()
                                backend.unpinMessage(pinnedMessageBar.pinned.id,
                                                     pinnedMessageBar.pinned.sender_jid || "")
                            }
                        }
                        WhatsAppMenuItem {
                            text: qsTr("Go to message")
                            iconSource: Qt.resolvedUrl("icons/chevron-right.svg")
                            onClicked: {
                                pinnedMessageMenu.close()
                                window.jumpToMessage(pinnedMessageBar.pinned.id)
                            }
                        }
                    }
                }

                Item {
                    Layout.fillWidth: true
                    Layout.fillHeight: true

                    ListView {
                        id: messageList
                        objectName: "messageList"
                        property bool initialPositionPending: false
                        property string positionedChatJid: ""
                        anchors.fill: parent
                        model: backend.messages
                        clip: true
                        reuseItems: true
                        verticalLayoutDirection: ListView.BottomToTop
                        // Qt estimates a variable-height ListView from its
                        // instantiated delegates. Keep several screens around
                        // the viewport so alternating text and tall media do
                        // not make that estimate lurch during each wheel tick.
                        // Media dimensions are known before delegate creation,
                        // so this cache no longer triggers decode-time relayouts.
                        cacheBuffer: height * 3
                        spacing: 1
                        // Short conversations grow upward from the composer,
                        // just like long conversations whose tail is visible.
                        // ListView's contentHeight excludes its margins.
                        topMargin: count > 0 ? Math.max(10, height - contentHeight - bottomMargin) : 10
                        // Web leaves 20 px between the newest bubble and the
                        // composer, as much as a tip on the composer's
                        // buttons reaches above it; a row ends 2 px below its
                        // bubble. A header, not bottomMargin: running bottom
                        // to top, positionViewAtBeginning() leaves the margin
                        // out, and the newest row of a long chat sat on the
                        // composer. The header is at the bottom here.
                        // A desktop row ends 4 px under its bubble, a phone's 2.
                        header: Item { width: 1; height: window.narrow ? 10 : window.touchFirst ? 18 : 16 }
                        boundsBehavior: Flickable.StopAtBounds
                        ScrollBar.vertical: OverlayScrollBar {
                            objectName: "messageScrollBar"
                            hideAtRest: window.touchFirst
                            interactive: !window.touchFirst
                            onPressedChanged: {
                                if (pressed) {
                                    messageList.releaseTail()
                                } else {
                                    messageList.followTail = messageList.nearTail()
                                    messageList.scheduleTailPosition()
                                }
                            }
                        }
                        // In a bottom-to-top chat, Qt's default wheel mapping
                        // points toward the composer. Consume the wheel once
                        // and move toward older rows explicitly; this also
                        // avoids two competing kinetic-scroll animations.
                        WheelHandler {
                            target: null
                            blocking: true
                            onWheel: event => {
                                messageList.releaseTail()
                                messageList.cancelFlick()
                                const pixels = event.pixelDelta.y !== 0
                                    ? event.pixelDelta.y
                                    : event.angleDelta.y * 0.5
                                const historyEdge = messageList.originY
                                const composerEdge = messageList.originY
                                    + messageList.contentHeight - messageList.height
                                const minimum = Math.min(historyEdge, composerEdge)
                                const maximum = Math.max(historyEdge, composerEdge)
                                messageList.contentY = Math.max(minimum,
                                    Math.min(maximum, messageList.contentY - pixels))
                                messageList.followTail = messageList.nearTail()
                                messageList.scheduleTailPosition()
                                if (messageList.nearHistoryStart())
                                    olderMessagesTimer.restart()
                            }
                        }
                        delegate: MessageDelegate {
                            required property int index
                            // The view runs bottom to top: the last row is the oldest.
                            startsChat: index === messageList.count - 1 && backend.historyStartReached
                            searchQuery: window.bubbleSearchQuery
                            animationSelected: window.currentAnimationId !== ""
                                && window.currentAnimationId === String(modelData.id || "")
                                && window.chatAnimationsAllowed
                            gifAutoplay: window.chatAnimationsAllowed
                                && !window.stoppedGifs[String(modelData.id || "")]
                            onAnimationRequested: messageId => {
                                if (gifKind)
                                    window.toggleGif(messageId)
                                else
                                    window.currentAnimationId = window.currentAnimationId === messageId ? "" : messageId
                            }
                            onAnimationFailed: message => {
                                if (gifKind) {
                                    // A GIF that started by itself falls back
                                    // to its still quietly; one the reader
                                    // asked for says why it did not play.
                                    const messageId = String(modelData.id || "")
                                    window.stopGif(messageId)
                                    if (messageId !== window.resumedGifId)
                                        return
                                } else {
                                    window.currentAnimationId = ""
                                }
                                window.transientError = message
                                errorTimer.restart()
                            }
                            bodyExpanded: window.isMessageExpanded(modelData.id)
                            onReadMoreToggled: messageId => window.toggleMessageExpanded(messageId)
                            onPromptAnswered: (messageId, choiceId) => window.answerPrompt(messageId, choiceId)
                            onTimerNoticeTapped: window.openDisappearing()
                            navigationHighlighted: String(modelData.id || "") === window.highlightedMessageId
                            touchFirst: window.touchFirst
                            selectionActive: window.messageSelectionActive
                            selected: window.messageSelectionActive && window.isMessageSelected(modelData.id)
                            soleSelected: selected && window.selectedMessages.length === 1
                            onSelectionToggled: message => window.toggleMessageSelection(message)
                            onSelectionStarted: message => window.beginTouchSelection(message)
                            chatTitle: backend.selectedChat.title || ""
                            chatAvatarSource: Theme.fileUrl(backend.selectedChat.avatar_path)
                            ownTitle: backend.status.user_name || ""
                            onEditRequested: (messageId, body) => window.requestEdit(messageId, body)
                            onDeleteRequested: (messageId, senderJid) => window.requestDelete([modelData])
                            onReplyRequested: (messageId, body) => window.requestReply(messageId, body)
                            onPrivateReplyRequested: (message, body) => window.requestPrivateReply(message, body)
                            onQuotedMessageRequested: messageId => window.jumpToMessage(messageId)
                            onMentionRequested: (jid, name) => backend.openChat(jid, name)
                            onSenderDetailsRequested: details => senderSheet.show(details)
                            onInteractiveRequested: message => interactiveMessageDialog.showMessage(message)
                            onViewOnceNoticeRequested: {
                                window.transientNotice = qsTr("This is a view-once message. Open WhatsApp on your phone to view it.")
                                noticeTimer.restart()
                            }
                            onPinRequested: (messageId, senderJid, body) => window.requestPin(messageId, senderJid, body)
                            onStarRequested: (messageId, senderJid, fromMe, starred) =>
                                backend.starMessage(messageId, senderJid, fromMe, starred)
                            onForwardRequested: messageId => window.requestForward(messageId)
                            onImagePreviewRequested: message => window.openChatImage(message)
                            onHistoryRequested: message =>
                                messageHistoryDialog.show(String(backend.selectedChat.jid || ""), message)
                            onInfoRequested: message => window.requestInfo(message)
                        }
                        property bool followTail: true
                        property bool positioningTail: false

                        function nearTail() {
                            return contentY >= originY + contentHeight - height - 48
                        }

                        function nearHistoryStart() {
                            return contentY <= originY + 80
                        }

                        function scheduleTailPosition() {
                            if (followTail)
                                tailPositionTimer.restart()
                        }

                        function releaseTail() {
                            tailPositionTimer.stop()
                            // A physical wheel event can arrive in the single
                            // frame between tail positioning and callLater.
                            // It still owns the scroll position: never let the
                            // programmatic-positioning guard ignore it.
                            followTail = false
                        }

                        function returnToTail() {
                            cancelFlick()
                            followTail = true
                            initialPositionPending = count === 0
                            scheduleTailPosition()
                        }

                        function jumpToLatest() {
                            // Stop a pending quoted/search-message lookup from
                            // pulling the viewport back into history afterward.
                            window.pendingMessageJumpId = ""
                            window.pendingMessageJumpChat = ""
                            window.pendingMessageJumpAttempts = 0
                            window.highlightedMessageId = ""
                            messageJumpRetry.stop()
                            messageJumpArrival.stop()
                            messageJumpHighlight.stop()
                            olderMessagesTimer.stop()
                            returnToTail()
                        }

                        function prepareForChat(chatJid, explicitlyOpened) {
                            const jid = String(chatJid || "")
                            // selectedChatChanged also reports refreshed titles
                            // and avatars. Only changing or explicitly opening
                            // a conversation requests a jump to its newest row.
                            if (jid === positionedChatJid && !explicitlyOpened)
                                return
                            positionedChatJid = jid
                            tailPositionTimer.stop()
                            if (jid !== "")
                                returnToTail()
                            else {
                                followTail = false
                                initialPositionPending = false
                            }
                        }

                        // Geometry can change several times while a batch of
                        // delegates and image previews settles. One position
                        // per event-loop turn avoids visible stop-start jumps.
                        Timer {
                            id: tailPositionTimer
                            interval: 16
                            repeat: false
                            onTriggered: {
                                if (!messageList.followTail)
                                    return
                                messageList.positioningTail = true
                                // Model changes are batched until polish. Apply
                                // them before choosing the newest row's edge.
                                messageList.forceLayout()
                                messageList.positionViewAtBeginning()
                                Qt.callLater(() => {
                                    messageList.positioningTail = false
                                })
                            }
                        }

                        Timer {
                            id: olderMessagesTimer
                            objectName: "olderMessagesTimer"
                            interval: 120
                            repeat: false
                            onTriggered: backend.loadOlderMessages()
                        }

                        // Only physical movement by the reader changes whether
                        // the tail is followed. Layout-driven contentY changes
                        // must not turn following off halfway through a batch.
                        onMovementStarted: {
                            // A wheel gesture may begin while a media resize or
                            // appended row still has a tail update queued. The
                            // reader's gesture always takes precedence.
                            releaseTail()
                        }
                        onContentYChanged: {
                            if (!positioningTail && nearHistoryStart())
                                olderMessagesTimer.restart()
                        }
                        onMovementEnded: {
                            if (!positioningTail)
                                followTail = nearTail()
                            if (followTail)
                                scheduleTailPosition()
                            if (nearHistoryStart())
                                olderMessagesTimer.restart()
                        }
                        onHeightChanged: scheduleTailPosition()
                        onCountChanged: {
                            if (window.pendingMessageJumpId)
                                Qt.callLater(() => window.resolvePendingMessageJump())
                            if (count > 0 && initialPositionPending) {
                                initialPositionPending = false
                                followTail = true
                                scheduleTailPosition()
                            }
                        }

                        Connections {
                            target: backend.messages
                            function onModelReset() {
                                messageList.scheduleTailPosition()
                            }
                            function onAppended() {
                                messageList.scheduleTailPosition()
                                if (window.infoDrawerOpen) {
                                    backend.refreshChatInfo()
                                    if (contactInfoDrawer.sharedView)
                                        backend.refreshSharedContent(contactInfoDrawer.activeCategory)
                                }
                            }
							function onDataChanged() {
								if (!window.messageInfoOpen || !window.messageInfoMessage.id)
									return
								const refreshed = backend.messageById(String(window.messageInfoMessage.id))
								if (refreshed && refreshed.id)
									window.messageInfoMessage = refreshed
							}
                        }
                    }

                    ThemedToolButton {
                        id: jumpToLatestButton
                        objectName: "jumpToLatestButton"
                        anchors.right: parent.right
                        anchors.bottom: parent.bottom
                        anchors.rightMargin: 16
                        anchors.bottomMargin: 12
                        // WhatsApp's app: a smaller button with a double chevron.
                        width: window.touchFirst ? 36 : 44
                        height: width
                        z: 2
                        visible: messageList.count > 0 && !messageList.followTail
                                 && !messageList.nearTail()
                        iconSource: Qt.resolvedUrl(window.touchFirst ? "icons/chevrons-down.svg" : "icons/chevron-down.svg")
                        iconSize: window.touchFirst ? 20 : 22
                        iconTint: Theme.iconMuted
                        focusPolicy: Qt.StrongFocus
                        Accessible.name: qsTr("Scroll to latest message")
                        ToolTip.text: qsTr("Scroll to latest message")
                        ToolTip.visible: hovered || activeFocus
                        ToolTip.delay: 650
                        onClicked: {
                            messageList.jumpToLatest()
                            // On a phone the focus would open the keyboard.
                            if (!window.touchFirst)
                                composer.forceActiveFocus()
                        }
                        background: Item {
                            Rectangle {
                                x: -1
                                y: 2
                                width: parent.width + 2
                                height: parent.height + 2
                                radius: width / 2
                                color: Theme.text
                                opacity: Theme.dark ? 0.06 : 0.10
                            }
                            Rectangle {
                                anchors.fill: parent
                                radius: width / 2
                                color: jumpToLatestButton.down ? Theme.pressedRow
                                       : jumpToLatestButton.hovered ? Theme.hoverRow : Theme.surfaceRaised
                                border.width: jumpToLatestButton.visualFocus ? 2 : 0
                                border.color: Theme.primary
                            }
                        }
                    }

                    Connections {
                        target: backend
                        function onChatOpened(chatJid) {
                            if (window.pendingMessageJumpChat === String(chatJid)
                                    && window.pendingMessageJumpId) {
                                messageList.releaseTail()
                                messageList.initialPositionPending = false
                                return
                            }
                            messageList.prepareForChat(chatJid, true)
                        }
                        function onTextSendFinished(profile, chatJid, text, replyTo, success) {
                            window.finishTextSend(profile, chatJid, text, replyTo, success)
                        }
                        function onAttachmentSendFinished(profile, chatJid, replyTo, success) {
                            window.finishAttachmentSend(profile, chatJid, replyTo, success)
                        }
                        function onClipboardSendFinished(profile, chatJid, localUrl, replyTo, success) {
                            const key = String(profile) + "\u0000" + String(chatJid)
                            if (key !== mediaPreview.ownerKey || String(localUrl) !== mediaPreview.pendingUrl)
                                return
                            // The original stays available for retry, including
                            // the chosen rotation; temporary rotated copies do not.
                            if (String(localUrl) !== String(mediaPreview.imageUrl))
                                backend.discardClipboardImage(localUrl)
                            mediaPreview.pendingUrl = ""
                            mediaPreview.sending = false
                            if (success) {
                                window.finishImageReply(key, replyTo)
                                mediaPreview.closePreview()
                                window.focusComposer()
                            }
                        }
                        function onSelectedChatChanged() {
                            if (!window.handleChatSwitched(String(backend.selectedChat.jid || "")))
                                return
                            window.highlightedMessageId = ""
                            window.currentAnimationId = ""
                            messageJumpRetry.stop()
                            messageJumpHighlight.stop()
                            messageList.prepareForChat(backend.selectedChat.jid)
                            if (window.infoDrawerOpen && backend.selectedChat.jid !== window.infoDrawerChatJid) {
                                window.infoDrawerOpen = false
                                backend.clearChatInfo()
                            }
							if (window.messageInfoOpen
									&& backend.selectedChat.jid !== window.messageInfoChatJid) {
								window.messageInfoOpen = false
								window.messageInfoMessage = ({})
								window.messageInfoChatJid = ""
							}
                        }
                    }

                    Column {
                        anchors.centerIn: parent
                        width: Math.min(parent.width - 48, 420)
                        spacing: 6
                        visible: messageList.count === 0

                        Label {
                            width: parent.width
                            horizontalAlignment: Text.AlignHCenter
                            text: qsTr("No synced messages in this conversation")
                            color: Theme.text
                            font.pixelSize: 16
                            font.weight: Font.Medium
                        }

                        Label {
                            width: parent.width
                            horizontalAlignment: Text.AlignHCenter
                            text: qsTr("New messages will appear here.")
                            color: Theme.textMuted
                            font.pixelSize: 13
                        }
                    }
                }

                Rectangle {
                    objectName: "readOnlyBar"
                    Layout.fillWidth: true
                    visible: !window.canWriteHere
                    implicitHeight: 56
                    color: "transparent"
                    Label {
                        anchors.centerIn: parent
                        width: parent.width - 48
                        text: window.groupAdminsOnly ? qsTr("Only admins can send messages.")
                                                     : qsTr("Only the people who run this channel can post in it.")
                        color: Theme.textMuted
                        font.pixelSize: 13
                        horizontalAlignment: Text.AlignHCenter
                        wrapMode: Text.Wrap
                    }
                }

                Rectangle {
                    objectName: "composerBar"
                    Layout.fillWidth: true
                    // The app hides the composer while a chat is searched.
                    visible: window.canWriteHere && !window.phoneChatSearch
                    // As in WhatsApp Web: the pill sits 12 from the bottom and
                    // the sides, with nothing above it.
                    implicitHeight: composerColumn.implicitHeight + 12
                    color: "transparent"

                    ColumnLayout {
                        id: composerColumn
                        anchors.left: parent.left
                        anchors.right: parent.right
                        anchors.bottom: parent.bottom
                        anchors.leftMargin: 12
                        anchors.rightMargin: 12
                        anchors.bottomMargin: 12
                        spacing: 6

                        Rectangle {
                            objectName: "composerSendFailedStrip"
                            Layout.fillWidth: true
                            visible: window.failedSendKey !== "" && window.failedSendKey === window.draftHeldKey
                            implicitHeight: sendFailedRow.implicitHeight + 10
                            radius: 10
                            color: Theme.composer
                            border.color: Theme.danger
                            RowLayout {
                                id: sendFailedRow
                                anchors.fill: parent
                                anchors.leftMargin: 12
                                anchors.rightMargin: 4
                                spacing: 8
                                Label {
                                    objectName: "composerSendFailedLabel"
                                    Layout.fillWidth: true
                                    Layout.minimumWidth: 0
                                    Layout.topMargin: 4
                                    Layout.bottomMargin: 4
                                    text: window.failedSendReason
                                          ? qsTr("Not sent: %1. Send again to retry.").arg(window.failedSendReason)
                                          : qsTr("Not sent. Send again to retry.")
                                    textFormat: Text.PlainText
                                    color: Theme.danger
                                    font.pixelSize: 13
                                    maximumLineCount: 3
                                    wrapMode: Text.Wrap
                                    elide: Text.ElideRight
                                    Accessible.role: Accessible.AlertMessage
                                    Accessible.name: text
                                }
                                ThemedToolButton {
                                    objectName: "composerSendFailedDismiss"
                                    Layout.preferredWidth: 36
                                    Layout.preferredHeight: 36
                                    iconSource: Qt.resolvedUrl("icons/close.svg")
                                    iconSize: 18
                                    Accessible.name: qsTr("Dismiss")
                                    onClicked: window.failedSendKey = ""
                                }
                            }
                        }

                        Rectangle {
                            objectName: "composerEditStrip"
                            Layout.fillWidth: true
                            visible: window.composerEditId !== ""
                            implicitHeight: editStripRow.implicitHeight + 10
                            radius: 10
                            color: Theme.composer
                            border.color: Theme.border
                            RowLayout {
                                id: editStripRow
                                anchors.fill: parent
                                anchors.leftMargin: 6
                                anchors.rightMargin: 4
                                spacing: 8
                                Rectangle {
                                    Layout.preferredWidth: 4
                                    Layout.fillHeight: true
                                    Layout.topMargin: 5
                                    Layout.bottomMargin: 5
                                    radius: 2
                                    color: Theme.primary
                                }
                                ColumnLayout {
                                    Layout.fillWidth: true
                                    Layout.minimumWidth: 0
                                    Layout.topMargin: 4
                                    Layout.bottomMargin: 4
                                    spacing: 1
                                    Label {
                                        Layout.fillWidth: true
                                        text: qsTr("Edit message")
                                        color: Theme.primary
                                        font.pixelSize: 13
                                        font.weight: Font.DemiBold
                                        elide: Text.ElideRight
                                    }
                                    Label {
                                        objectName: "composerEditOriginal"
                                        Layout.fillWidth: true
                                        Layout.minimumWidth: 0
                                        text: window.composerEditError || Theme.quotedExcerpt(window.composerEditOriginal)
                                        textFormat: Text.PlainText
                                        color: window.composerEditError ? Theme.danger : Theme.textMuted
                                        font.pixelSize: 13
                                        maximumLineCount: Theme.quotedExcerptLines
                                        wrapMode: Text.Wrap
                                        elide: Text.ElideRight
                                    }
                                }
                                ThemedToolButton {
                                    Layout.preferredWidth: 36
                                    Layout.preferredHeight: 36
                                    iconSource: Qt.resolvedUrl("icons/close.svg")
                                    iconSize: 18
                                    Accessible.name: qsTr("Cancel edit")
                                    onClicked: window.endComposerEdit()
                                }
                            }
                        }

                        Rectangle {
                            Layout.fillWidth: true
                            visible: Boolean(window.replyTargetId) && window.composerEditId === ""
                            implicitHeight: replyRow.implicitHeight + 10
                            radius: 10
                            color: Theme.composer
                            border.color: Theme.border
                            // As in WhatsApp's app: a bar in the author's colour,
                            // their name, then the words being answered.
                            RowLayout {
                                id: replyRow
                                anchors.fill: parent
                                anchors.leftMargin: 6
                                anchors.rightMargin: 4
                                spacing: 8
                                Rectangle {
                                    objectName: "replyStripBar"
                                    Layout.preferredWidth: 4
                                    Layout.fillHeight: true
                                    Layout.topMargin: 5
                                    Layout.bottomMargin: 5
                                    radius: 2
                                    color: window.replySenderColor
                                }
                                ColumnLayout {
                                    Layout.fillWidth: true
                                    Layout.minimumWidth: 0
                                    Layout.topMargin: 4
                                    Layout.bottomMargin: 4
                                    spacing: 1
                                Label {
                                    objectName: "replyStripSender"
                                    Layout.fillWidth: true
                                    visible: text !== ""
                                    text: window.replySender
                                    textFormat: Text.PlainText
                                    color: window.replySenderColor
                                    font.pixelSize: 13
                                    font.weight: Font.DemiBold
                                    elide: Text.ElideRight
                                }
                                Label {
                                    Layout.fillWidth: true
                                    Layout.minimumWidth: 0
                                    text: window.replySender
                                        ? Theme.quotedExcerpt(window.replyPreview)
                                        : qsTr("Replying to: %1").arg(Theme.quotedExcerpt(window.replyPreview))
                                    color: Theme.textMuted
                                    font.pixelSize: 13
                                    // Answering a long message must not push the
                                    // composer off the bottom of the window.
                                    maximumLineCount: Theme.quotedExcerptLines
                                    wrapMode: Text.Wrap
                                    elide: Text.ElideRight
                                }
                                }
                                ThemedToolButton {
                                    Layout.preferredWidth: 36
                                    Layout.preferredHeight: 36
                                    iconSource: Qt.resolvedUrl("icons/close.svg")
                                    iconSize: 18
                                    Accessible.name: qsTr("Cancel reply")
                                    onClicked: { window.replyTargetId = ""; window.replyPreview = "" }
                                }
                            }
                        }

                        ComposerLinkPreview {
                            Layout.fillWidth: true
                            preview: backend.composerLinkPreview
                            onDismissed: backend.clearComposerLinkPreview()
                        }

                        // What this conversation still owes. A message waiting
                        // to go is invisible everywhere else - it is in no
                        // conversation yet - so the only place it can be seen
                        // or taken back is here.
                        Rectangle {
                            id: scheduledStrip
                            objectName: "scheduledStrip"
                            Layout.fillWidth: true
                            visible: backend.scheduledMessages.length > 0
                            implicitHeight: visible ? scheduledRow.implicitHeight + 10 : 0
                            radius: 10
                            color: Theme.composer
                            border.color: Theme.border
                            // The wait has to keep counting down. Read once, it
                            // would still say "in about 8 hours" the following
                            // morning, which is worse than not saying it.
                            property double nowMillis: Date.now()
                            Timer {
                                running: scheduledStrip.visible
                                interval: 30000
                                repeat: true
                                onTriggered: scheduledStrip.nowMillis = Date.now()
                            }
                            RowLayout {
                                id: scheduledRow
                                anchors.fill: parent
                                anchors.leftMargin: 12
                                anchors.rightMargin: 8
                                spacing: 8
                                TintedIcon {
                                    width: 14
                                    height: 14
                                    source: Qt.resolvedUrl("icons/calendar.svg")
                                    tint: Theme.primary
                                }
                                Label {
                                    objectName: "scheduledStripLabel"
                                    Layout.fillWidth: true
                                    Layout.minimumWidth: 0
                                    // The daemon hands these back soonest
                                    // first, so the first one is the next to
                                    // go and the one worth counting down to.
                                    readonly property double nextSendAt: backend.scheduledMessages.length > 0
                                        ? Number(backend.scheduledMessages[0].send_at || 0) : 0
                                    readonly property string wait: RowTime.untilLabel(nextSendAt, scheduledStrip.nowMillis)
                                    text: backend.scheduledMessages.length === 1
                                        ? qsTr("1 message scheduled for %1 — %2").arg(
                                            Qt.formatDateTime(new Date(nextSendAt), "d MMM, HH:mm")).arg(wait)
                                        : qsTr("%1 messages scheduled — the next %2").arg(backend.scheduledMessages.length).arg(wait)
                                    color: Theme.textMuted
                                    font.pixelSize: 12
                                    elide: Text.ElideRight
                                }
                                AbstractButton {
                                    objectName: "openScheduledMessagesButton"
                                    implicitWidth: scheduledViewLabel.implicitWidth + 20
                                    implicitHeight: 28
                                    Accessible.name: qsTr("Show scheduled messages")
                                    onClicked: window.openScheduledMessages()
                                    background: Rectangle {
                                        radius: 14
                                        color: parent.hovered ? Theme.hoverRow : "transparent"
                                    }
                                    contentItem: Label {
                                        id: scheduledViewLabel
                                        text: qsTr("View")
                                        color: Theme.primary
                                        font.pixelSize: 13
                                        horizontalAlignment: Text.AlignHCenter
                                        verticalAlignment: Text.AlignVCenter
                                    }
                                }
                            }
                        }

                        Rectangle {
                            objectName: "composerPill"
                            Layout.fillWidth: true
                            // A phone's send and record button is round and
                            // green, beside the box, as in WhatsApp's app.
                            Layout.rightMargin: window.touchFirst ? voiceHoldButton.width + 6 : 0
                            visible: window.voiceMode !== "locked"
                            // The box grows with the message and then stops and
                            // scrolls. Sizing it to the text's unbounded height
                            // let a long message inflate it to fill the window,
                            // and a radius of half that turned it into a blob.
                            implicitHeight: Math.max(52, Math.min(composer.implicitHeight, 148) + 8)
                            radius: Math.min(height / 2, 26)
                            color: Theme.composer

                            // Web draws a soft shadow (0 1px 6px, 12% black)
                            // rather than a border. Faint layers, each a pixel
                            // wider, add up to its falloff without an effects
                            // module: about 7 px below and 4 above. Opacities
                            // are whole 255ths, the steps a colour is stored
                            // in, so a change between two of them is not lost
                            // to rounding; fitted to a pixel comparison.
                            Repeater {
                                model: Theme.dark ? [] : [4, 2, 2, 2, 1, 1, 1]
                                Rectangle {
                                    required property int index
                                    required property real modelData
                                    readonly property int reach: index + 1
                                    z: -1
                                    anchors.fill: parent
                                    anchors.leftMargin: -(reach - 1)
                                    anchors.rightMargin: -(reach - 1)
                                    anchors.topMargin: -Math.max(0, reach - 2)
                                    anchors.bottomMargin: -reach
                                    radius: parent.radius + reach - 1
                                    color: Qt.rgba(0, 0, 0, modelData / 255)
                                }
                            }

                            RowLayout {
                                id: composerRow
                                anchors.fill: parent
                                anchors.leftMargin: 5
                                anchors.rightMargin: 5
                                spacing: 0
                                // 40 as in Web; a finger needs a little more.
                                readonly property int buttonSize: window.touchFirst ? 44 : 40

                                ThemedToolButton {
                                    id: attachmentButton
                                    objectName: "attachmentButton"
                                    // A post in a channel is text alone, for now.
                                    visible: !window.selectedIsChannel
                                    Layout.minimumWidth: composerRow.buttonSize
                                    Layout.preferredWidth: composerRow.buttonSize
                                    Layout.maximumWidth: composerRow.buttonSize
                                    Layout.preferredHeight: composerRow.buttonSize
                                    iconSource: Qt.resolvedUrl("icons/attach.svg")
                                    Accessible.name: qsTr("Attach")
                                    Accessible.description: attachmentMenu.opened
                                        ? qsTr("Attachment options open") : qsTr("Attachment options closed")
                                    onClicked: window.toggleAttachmentMenu()
                                    background: Rectangle {
                                        radius: width / 2
                                        color: parent.hovered || attachmentMenu.opened ? Theme.hoverRow : "transparent"
                                    }
                                    ToolTip.visible: hovered && !attachmentMenu.visible
                                    ToolTip.text: Accessible.name

                                    AttachmentMenu {
                                        id: attachmentMenu
                                        parent: Overlay.overlay
                                        anchorItem: attachmentButton
                                        anchorAlignLeft: true
                                        anchorAbove: true
                                        // Web's opens 57 px left of the paperclip.
                                        anchorOffsetX: -57
                                        onDocumentRequested: documentFileDialog.open()
                                        onPhotosVideosRequested: photosVideosFileDialog.open()
                                        onAudioRequested: audioFileDialog.open()
                                        onStickerRequested: emojiPicker.openStickerCreator()
                                        onContactRequested: contactShareDialog.showFor(window.localReplyId)
                                        onPollRequested: pollCreationDialog.open()
                                        onUnavailableRequested: feature => {
                                            window.transientNotice = qsTr("%1 is not supported yet").arg(feature)
                                            noticeTimer.restart()
                                        }
                                    }
                                }

                                ThemedToolButton {
                                    id: emojiButton
                                    objectName: "emojiButton"
                                    Layout.minimumWidth: composerRow.buttonSize
                                    Layout.preferredWidth: composerRow.buttonSize
                                    Layout.maximumWidth: composerRow.buttonSize
                                    Layout.preferredHeight: composerRow.buttonSize
                                    iconSource: Qt.resolvedUrl("icons/smile.svg")
                                    Accessible.name: qsTr("Choose an emoji")
                                    Accessible.description: emojiPicker.opened ? qsTr("Emoji picker open") : qsTr("Emoji picker closed")
                                    onClicked: {
                                        attachmentMenu.close()
                                        emojiPicker.opened ? emojiPicker.close() : emojiPicker.open()
                                    }
                                    background: Rectangle { radius: width / 2; color: parent.hovered || emojiPicker.opened ? Theme.hoverRow : "transparent" }
                                    ToolTip.visible: hovered
                                    ToolTip.text: Accessible.name
                                }

                                ScrollView {
                                    objectName: "composerScroll"
                                    Layout.fillWidth: true
                                    Layout.minimumHeight: 44
                                    Layout.maximumHeight: 140
                                    clip: true
                                    ScrollBar.horizontal.policy: ScrollBar.AlwaysOff
                                    ScrollBar.vertical: OverlayScrollBar {}

                                TextArea {
                                    id: composer
                                    objectName: "messageComposer"
                                    leftPadding: 6
                                    rightPadding: 10
                                    topPadding: 11
                                    bottomPadding: 8
                                    placeholderText: qsTr("Type a message")
                                    placeholderTextColor: Theme.dark ? Theme.textMuted : Qt.rgba(0, 0, 0, 0.60)
                                    color: Theme.text
                                    font.family: Application.font.family
                                    font.pixelSize: 15
                                    wrapMode: TextEdit.Wrap
                                    textFormat: TextEdit.PlainText
                                    ComposerText {
                                        id: composerText
                                        editor: composer
                                        mentionRanges: composerMentions.ranges
                                        mentionColor: Theme.primary
                                        spellChecking: settingsPane.spellChecking
                                        spellLanguage: settingsPane.spellLanguage
                                    }
                                    ComposerMentions { id: composerMentions; objectName: "composerMentions"; editor: composer }
                                    function openEditMenu(position, x, y) {
                                        composerText.suggestAt(position)
                                        const point = composer.mapToItem(composerEditMenu.parent, x, y)
                                        composerEditMenu.x = point.x
                                        composerEditMenu.y = point.y
                                        composerEditMenu.open()
                                    }
                                    MouseArea {
                                        anchors.fill: parent
                                        acceptedButtons: Qt.RightButton
                                        onPressed: mouse => composer.openEditMenu(composer.positionAt(mouse.x, mouse.y), mouse.x, mouse.y)
                                    }
                                    WhatsAppMenuPopup {
                                        id: composerEditMenu
                                        objectName: "composerEditMenu"
                                        parent: Overlay.overlay
                                        width: 230
                                        Repeater {
                                            model: composerText.suggestions
                                            WhatsAppMenuItem {
                                                required property string modelData
                                                text: modelData
                                                onClicked: { composerEditMenu.close(); composerText.replaceSpelling(modelData) }
                                            }
                                        }
                                        WhatsAppMenuItem {
                                            visible: composerText.misspelledWord !== ""
                                            text: composerText.suggestions.length > 0 ? qsTr("Ignore word") : qsTr("Ignore word (no suggestions)")
                                            onClicked: { composerEditMenu.close(); composerText.ignoreSpelling() }
                                        }
                                        WhatsAppMenuItem {
                                            text: qsTr("Cut")
                                            enabled: composer.selectedText !== ""
                                            onClicked: { composer.cut(); composerEditMenu.close() }
                                        }
                                        WhatsAppMenuItem {
                                            text: qsTr("Copy")
                                            enabled: composer.selectedText !== ""
                                            onClicked: { composer.copy(); composerEditMenu.close() }
                                        }
                                        WhatsAppMenuItem {
                                            text: qsTr("Paste")
                                            enabled: composer.canPaste || backend.clipboardHasImage
                                            onClicked: {
                                                composerEditMenu.close()
                                                if (backend.clipboardHasImage) window.prepareClipboardPaste()
                                                else composer.paste()
                                            }
                                        }
                                        WhatsAppMenuItem {
                                            text: qsTr("Select all")
                                            enabled: composer.text !== ""
                                            onClicked: { composer.selectAll(); composerEditMenu.close() }
                                        }
                                    }
                                    Accessible.name: qsTr("Message")
                                    onTextChanged: {
                                        composerEditMenu.close()
                                        typingTimer.restart()
                                        linkPreviewTimer.restart()
                                    }
                                    Keys.onReleased: event => {
                                        if ((event.key === Qt.Key_Space || event.key === Qt.Key_Return || event.key === Qt.Key_Enter)
                                                && !(event.modifiers & (Qt.ControlModifier | Qt.AltModifier | Qt.MetaModifier)))
                                            if (settingsPane.replaceEmoticons) composerText.convertEmoticons()
                                    }
                                    Keys.onPressed: event => {
                                        if (mentionPicker.handleKey(event)) { event.accepted = true; return }
                                        if (event.key === Qt.Key_Menu || (event.key === Qt.Key_F10 && event.modifiers === Qt.ShiftModifier)) {
                                            composer.openEditMenu(composer.cursorPosition, composer.cursorRectangle.x, composer.cursorRectangle.y)
                                            event.accepted = true
                                            return
                                        }
                                        if (event.matches(StandardKey.Paste) && backend.clipboardHasImage) {
                                            window.prepareClipboardPaste()
                                            event.accepted = true
                                            return
                                        }
                                        // What WhatsApp Web does with Up on an
                                        // empty composer: the last thing this
                                        // account said opens for editing. A
                                        // composer with something in it keeps
                                        // the arrow for moving the cursor.
                                        if (event.key === Qt.Key_Up && event.modifiers === Qt.NoModifier
                                                && composer.text === "") {
                                            if (window.editLastOwnMessage())
                                                event.accepted = true
                                            return
                                        }
                                        // Ctrl+Enter sends, whatever the setting.
                                        // Enter opens a line, unless "Enter is
                                        // send" is on, when it sends as well.
                                        const enterSends = settingsPane.enterIsSend
                                        const plainReturn = (event.key === Qt.Key_Return || event.key === Qt.Key_Enter)
                                            && !(event.modifiers & Qt.ShiftModifier)
                                            && !(event.modifiers & Qt.ControlModifier)
                                        const controlReturn = (event.key === Qt.Key_Return || event.key === Qt.Key_Enter)
                                            && (event.modifiers & (Qt.ControlModifier | Qt.MetaModifier))
                                        if ((enterSends && plainReturn) || controlReturn) {
                                            sendButton.clicked()
                                            event.accepted = true
                                        }
                                    }
                                    background: Item {}
                                }
                                }

                                // The key that sends, drawn as keycaps. A
                                // click swaps Ctrl+Enter and Enter; it is
                                // the same setting as "Enter is send".
                                ToolButton {
                                    id: sendKeySwitch
                                    objectName: "composerSendKeySwitch"
                                    visible: !window.touchFirst
                                    Layout.preferredHeight: 32
                                    focusPolicy: Qt.NoFocus
                                    leftPadding: 6
                                    rightPadding: 6
                                    Accessible.name: settingsPane.enterIsSend
                                        ? qsTr("Enter sends. Switch to Ctrl+Enter")
                                        : qsTr("Ctrl+Enter sends. Switch to Enter")
                                    onClicked: settingsPane.enterIsSend = !settingsPane.enterIsSend
                                    background: Rectangle {
                                        radius: 16
                                        color: sendKeySwitch.hovered ? Theme.hoverRow : "transparent"
                                    }
                                    contentItem: Row {
                                        spacing: 4
                                        Repeater {
                                            model: settingsPane.enterIsSend ? ["enter"] : ["Ctrl", "enter"]
                                            Rectangle {
                                                required property string modelData
                                                anchors.verticalCenter: parent.verticalCenter
                                                width: Math.max(22, keyLabel.implicitWidth + 10)
                                                height: 22
                                                radius: 5
                                                color: "transparent"
                                                border.color: Theme.textMuted
                                                Text {
                                                    id: keyLabel
                                                    anchors.centerIn: parent
                                                    text: modelData === "enter" ? "" : modelData
                                                    color: Theme.textMuted
                                                    font.pixelSize: 12
                                                }
                                                TintedIcon {
                                                    anchors.centerIn: parent
                                                    visible: modelData === "enter"
                                                    width: 14
                                                    height: 14
                                                    source: Qt.resolvedUrl("icons/corner-down-left.svg")
                                                    tint: Theme.textMuted
                                                }
                                            }
                                        }
                                    }
                                    ToolTip.visible: hovered
                                    ToolTip.text: Accessible.name
                                }

                                ThemedToolButton {
                                    id: scheduleButton
                                    objectName: "messageScheduleButton"
                                    // Only with something written. A clock
                                    // beside an empty composer is a control
                                    // for a message that does not exist.
                                    visible: !window.touchFirst && composer.text.trim().length > 0 && !window.selectedIsChannel
                                    Layout.preferredWidth: composerRow.buttonSize
                                    Layout.preferredHeight: composerRow.buttonSize
                                    iconSource: Qt.resolvedUrl("icons/clock.svg")
                                    iconTint: Theme.icon
                                    Accessible.name: qsTr("Schedule this message")
                                    enabled: !backend.busy
                                    background: Rectangle {
                                        radius: width / 2
                                        color: parent.hovered ? Theme.hoverRow : "transparent"
                                    }
                                    onClicked: window.openScheduleDialog()
                                    ToolTip.visible: hovered
                                    ToolTip.text: Accessible.name
                                }

                                ThemedToolButton {
                                    id: sendButton
                                    objectName: "messageSendButton"
                                    // Empty, it records a voice note, which a
                                    // channel post cannot be. A phone has the
                                    // green button beside the box instead.
                                    visible: !window.touchFirst && (!window.selectedIsChannel || composer.text.trim().length > 0)
                                    Layout.preferredWidth: composerRow.buttonSize
                                    Layout.preferredHeight: composerRow.buttonSize
                                    iconSource: composer.text.trim().length > 0 ? Qt.resolvedUrl("icons/send.svg") : (window.recordingVoice ? Qt.resolvedUrl("icons/stop.svg") : Qt.resolvedUrl("icons/mic.svg"))
                                    iconTint: composer.text.trim().length > 0 ? Theme.primaryText : Theme.icon
                                    Accessible.name: composer.text.trim().length > 0 ? qsTr("Send message") : (window.recordingVoice ? qsTr("Stop and send voice message") : qsTr("Record voice message"))
                                    enabled: !backend.busy
                                    background: Rectangle {
                                        radius: width / 2
                                        color: composer.text.trim().length > 0 ? Theme.primary : parent.hovered ? Theme.hoverRow : "transparent"
                                    }
                                    onClicked: {
                                        if (!enabled)
                                            return
                                        if (window.composerEditId !== "") {
                                            if (settingsPane.replaceEmoticons) composerText.convertEmoticons(true)
                                            window.saveComposerEdit()
                                            return
                                        }
                                        if (composer.text.trim().length > 0) {
                                            if (settingsPane.replaceEmoticons) composerText.convertEmoticons(true)
                                            const body = composer.text
                                            const replyTo = window.replyTargetId
                                            window.failedSendKey = ""
                                            window.rememberDraft()
                                            window.pendingTextMentions[window.draftHeldKey] = JSON.stringify(composerMentions.ranges)
                                            messageList.returnToTail()
                                            const outgoing = composerMentions.outgoing()
                                            backend.sendMessage(body, replyTo, outgoing.text, outgoing.mentions, window.replyChatJid)
                                            backend.setTyping(false)
                                            window.clearSentComposer()
                                        } else if (window.recordingVoice) {
                                            voiceRecorderLoader.item.stop()
                                        } else {
                                            window.startVoiceRecording()
                                        }
                                    }
                                    // As on WhatsApp Web, the tip stays while
                                    // the pointer does: Send turns into the
                                    // microphone and the tip says so, above it.
                                    ToolTip.visible: hovered
                                    ToolTip.text: Accessible.name
                                }
                            }

                            VoiceHoldStrip {
                                id: voiceHoldStrip
                                anchors.fill: parent
                                radius: parent.radius
                                z: 3
                                holding: window.voiceMode === "holding"
                                elapsed: voiceRecorderLoader.item ? voiceRecorderLoader.item.elapsed : 0
                                dragX: voiceHoldButton.dragX
                                cancelDistance: voiceHoldButton.cancelDistance
                            }
                        }

                        VoiceRecordingPanel {
                            Layout.fillWidth: true
                            visible: window.voiceMode === "locked"
                            recorder: voiceRecorderLoader.item
                            onDiscardRequested: {
                                backend.hapticTick()
                                window.cancelVoiceRecording()
                            }
                            onPauseRequested: if (voiceRecorderLoader.item) voiceRecorderLoader.item.pause()
                            onResumeRequested: if (voiceRecorderLoader.item) voiceRecorderLoader.item.resume()
                            onSendRequested: window.stopVoiceRecording()
                        }
                    }

                    VoiceHoldButton {
                        id: voiceHoldButton
                        objectName: "voiceHoldButton"
                        anchors.right: composerColumn.right
                        anchors.bottom: composerColumn.bottom
                        width: 52
                        height: 52
                        z: 5
                        // Hidden only once locked, when no finger is on it:
                        // hiding it under a finger would end the touch.
                        visible: window.touchFirst && window.voiceMode !== "locked"
                            && (!window.selectedIsChannel || hasText)
                        // A phone's keyboard holds the word being typed apart
                        // until it is done; it is text all the same.
                        hasText: composer.text.trim().length > 0 || composer.preeditText.length > 0 || editing
                        editing: window.composerEditId !== ""
                        cancelDistance: Math.max(100, composerColumn.width / 3)
                        onSendTextRequested: {
                            // The word still being typed goes with the message,
                            // and the box keeps the keyboard: text typed after a
                            // send was lost when a button took the focus.
                            Qt.inputMethod.commit()
                            const typing = composer.activeFocus
                            sendButton.clicked()
                            Qt.inputMethod.reset()
                            if (typing)
                                composer.forceActiveFocus()
                        }
                        onRecordStarted: {
                            window.startVoiceRecording()
                            if (window.voiceRecordingContext) {
                                backend.hapticTick()
                                window.voiceMode = "holding"
                            }
                        }
                        onRecordLocked: {
                            if (!window.voiceRecordingContext)
                                return
                            backend.hapticTick()
                            window.voiceMode = "locked"
                        }
                        onRecordCanceled: {
                            if (window.voiceRecordingContext) {
                                backend.hapticTick()
                                voiceHoldStrip.discard()
                            }
                            window.cancelVoiceRecording()
                        }
                        onRecordReleased: window.stopVoiceRecording()
                    }
                    Timer { id: typingTimer; interval: 700; onTriggered: backend.setTyping(composer.text.length > 0) }
                    Timer { id: linkPreviewTimer; interval: 450; onTriggered: backend.requestLinkPreview(composer.text) }
                }
            }

            ScheduleSendDialog {
        id: scheduleSendDialog
        onScheduleRequested: sendAt => window.scheduleComposedMessage(sendAt)
    }

    ScheduledMessagesDialog {
        id: scheduledMessagesDialog
        messages: backend.scheduledMessages
        onCancelRequested: id => backend.cancelScheduledMessage(id)
    }

    MediaPreview {
                id: mediaPreview
                enterIsSend: settingsPane.enterIsSend
                replaceEmoticons: settingsPane.replaceEmoticons
                spellChecking: settingsPane.spellChecking
                spellLanguage: settingsPane.spellLanguage
                property string ownerKey: ""
                property string pendingUrl: ""
                // A preview belongs to its original account/chat. Hide it on
                // navigation; returning there restores it, even after failure.
                visible: previewActive && ownerKey === window.draftHeldKey
                sendAllowed: !backend.busy
                anchors.fill: parent
                anchors.topMargin: 64
                z: 20
                onSendRequested: (imageUrl, caption, rotation) => {
                    const replyTo = window.localReplyId
                    window.rememberDraft()
                    pendingUrl = backend.rotatedImage(imageUrl, rotation)
                    // A picked photo left as it was is the reader's own file:
                    // it goes as any attachment does, and stays where it is.
                    // A turned one is a copy, which goes the clipboard's way.
                    if (picked && pendingUrl === String(imageUrl)) {
                        pendingUrl = ""
                        sending = false
                        mediaPreview.imageUrl = ""
                        window.sendAttachment(String(imageUrl), caption)
                        return
                    }
                    backend.sendClipboardImage(pendingUrl, caption, replyTo, settingsPane.photoQuality)
                }
                onCanceled: imageUrl => backend.discardClipboardImage(imageUrl)
                onAddRequested: picked ? photosVideosFileDialog.open() : window.prepareClipboardPaste()
            }

            ChatSearchPanel {
                id: chatSearchPanel
                objectName: "chatSearchPanel"
                anchors.top: parent.top
                anchors.right: parent.right
                anchors.bottom: parent.bottom
                width: Math.min(460, parent ? parent.width : 460)
                visible: window.chatSearchOpen && !window.touchFirst
                query: backend.conversationQuery
                results: backend.searchResults
                loading: backend.searchLoading
                errorText: backend.searchError
                onRetryRequested: backend.searchMessages(query)
                onDateRequested: messageDateDialog.open()
                onCloseRequested: window.closeConversationSearch()
                onQueryEdited: text => backend.searchMessages(text)
                onMessageChosen: messageId => window.jumpToMessage(messageId)
            }

            ContactInfoDrawer {
                id: contactInfoDrawer
                anchors.top: parent.top
                anchors.right: parent.right
                anchors.bottom: parent.bottom
                opened: window.infoDrawerOpen
                selectedChat: backend.selectedChat
                info: backend.chatInfo
                profile: backend.profile
                documentDownloads: backend.documentDownloads
                groupInfo: backend.groupInfo
                groupLoading: backend.groupInfoLoading
                groupBusy: backend.groupActionBusy
                groupError: backend.groupInfoError
                onMemberAvatarRequested: jid => backend.refreshChatAvatar(jid)
                onCopyRequested: value => backend.copyText(value)
                onGroupActionRequested: (action, member) => {
                    if (action === "retry") backend.refreshGroupInfo()
                    else if (action === "starred") window.openStarred(backend.selectedChat.jid)
                    else if (action === "disappearing") window.openDisappearing()
                    else if (action === "favorite") backend.setChatFavorite(backend.selectedChat.jid, !backend.selectedChat.favorite)
                    else if (action === "archive") backend.setChatArchived(backend.selectedChat.jid, !backend.selectedChat.archived)
                    else if (action === "export") exportChatDialog.open()
                    else if (action === "clear") conversationClearDialog.open()
                    else if (action === "delete") conversationDeleteDialog.open()
                    else groupActions.show(action, member)
                }
                sharedContent: backend.sharedContent
                sharedContentHasMore: backend.sharedContentHasMore
                sharedContentLoading: backend.sharedContentLoading
                onCloseRequested: {
                    window.infoDrawerOpen = false
                    backend.clearChatInfo()
                }
                onSharedRequested: category => backend.refreshSharedContent(category)
                onLoadMoreRequested: category => backend.refreshSharedContent(category, true)
                onSearchRequested: window.openConversationSearch()
                onMuteChanged: muted => window.requestChatMute(muted)
                onArchiveChanged: archived => {
                    backend.setChatArchived(backend.selectedChat.jid, archived)
                    window.infoDrawerOpen = false
                    backend.clearChatInfo()
                }
                onFavoriteChanged: favorite => backend.setChatFavorite(backend.selectedChat.jid, favorite)
                onBlockChanged: blocked => backend.setContactBlocked(backend.selectedChat.jid, blocked)
                onDisappearingRequested: window.openDisappearing()
                onStarredRequested: window.openStarred(backend.selectedChat.jid)
                onExportRequested: exportChatDialog.open()
                onClearRequested: conversationClearDialog.open()
                onDeleteRequested: conversationDeleteDialog.open()
                onOpenFileRequested: path => backend.openFile(path)
                onSaveDocumentRequested: message => backend.downloadDocument(message)
                onForwardSharedRequested: items => {
                    forwardDialog.messageIds = []
                    forwardDialog.messagePairs = items
                    forwardDialog.open()
                }
                onAllMediaRequested: category => {
                    window.infoDrawerOpen = false
                    window.showSection("media")
                    if (category !== "media") mediaLibraryPane.reload(category)
                }
                onImagePreviewRequested: message => window.openChatImage(message)
                onVideoPreviewRequested: message => Playback.start(String(message.id), String(message.media_path || ""), true)
                onFullAvatarRequested: jid => backend.refreshChatAvatar(jid)
                onAvatarPreviewRequested: (path, title) => {
                    chatMediaViewer.openImage(window.localMediaUrl(path), title,
                                              window.localMediaUrl(path), "", "", "")
                    // Asked for even inside the list's cooldown, so the viewer
                    // always hears whether the full-size picture came.
                    const jid = String(contactInfoDrawer.chat ? contactInfoDrawer.chat.jid || "" : "")
                    chatMediaViewer.followAvatar(jid, backend.refreshChatAvatar(jid, true))
                }
                onDownloadRequested: messageId => backend.downloadMedia(messageId)
                onOpenLinkRequested: url => {
                    if (url)
                        backend.openExternally(url)
                }
            }

			MessageInfoDrawer {
				id: messageInfoDrawer
				anchors.top: parent.top
				anchors.right: parent.right
				anchors.bottom: parent.bottom
				opened: window.messageInfoOpen
				message: window.messageInfoMessage
				chatJid: window.messageInfoChatJid
				members: String((backend.groupInfo || {}).jid || "") === window.messageInfoChatJid
					? (backend.groupInfo.participants || []) : []
				onCloseRequested: {
					window.messageInfoOpen = false
					window.messageInfoMessage = ({})
					window.messageInfoChatJid = ""
				}
			}
        }

        FeatureSection {
            Layout.fillWidth: true
            Layout.fillHeight: true
            visible: window.activeSection !== "chats" && window.activeSection !== "status"
                && window.activeSection !== "media" && window.activeSection !== "profile"
            section: window.activeSection
            narrow: window.narrow
            onCreateChannelRequested: newChannelDialog.open()
            onFollowChannelRequested: followChannelDialog.open()
            onCreateCommunityRequested: newCommunityDialog.open()
            onChannelRequested: (jid, name) => window.openChannelConversation(jid, name)
            onStatusRequested: window.showSection("status")
        }

        RowLayout {
            Layout.fillWidth: true
            Layout.fillHeight: true
            visible: window.activeSection === "profile"
            spacing: 0
            SettingsPane {
                id: settingsPane
                spellingDictionaries: composerText.dictionaries
                spellingError: composerText.spellError
                objectName: "settingsPane"
                tabRoot: window.narrow
                Layout.minimumWidth: 0
                Layout.preferredWidth: window.narrow ? -1 : Math.min(parent.width, 460)
                Layout.maximumWidth: window.narrow ? Number.POSITIVE_INFINITY : Math.min(parent.width, 460)
                Layout.fillWidth: window.narrow
                Layout.fillHeight: true
                onLogoutRequested: logoutDialog.open()
                onSaveAccountFileRequested: saveAccountDialog.open()
                onShortcutsRequested: shortcutsDialog.open()
                onBugReportRequested: window.reportBug()
                onAppSettingsRequested: appSettings.open()
                onAddAccountRequested: addAccountDialog.open()
                onBackRequested: window.leaveSection()
            }
            // As on Web: beside Settings, the start page.
            StartPage {
                objectName: "settingsStartPage"
                Layout.fillWidth: true
                Layout.fillHeight: true
                visible: !window.narrow
                onNewChatRequested: window.openNewChat()
                onNewGroupRequested: newGroupDialog.open()
                Rectangle { width: 1; height: parent.height; color: Theme.border }
            }
        }

        MediaLibraryPane {
            id: mediaLibraryPane
            objectName: "mediaLibraryPane"
            Layout.fillWidth: true
            Layout.fillHeight: true
            visible: window.activeSection === "media"
            onMessageRequested: (chatJid, messageId) => {
                if (chatJid === "")
                    return
                window.showSection("chats")
                window.jumpToMessageInChat(chatJid, "", messageId)
            }
            onCloseRequested: window.showSection("chats")
            onForwardRequested: items => {
                // Items from the media browser carry their own chat, so they are
                // forwarded from where they were found rather than from whatever
                // conversation happens to be open.
                forwardDialog.messagePairs = items
                forwardDialog.messageIds = []
                forwardDialog.open()
            }
        }

        StatusPage {
            Layout.fillWidth: true
            Layout.fillHeight: true
            visible: window.activeSection === "status"
            narrow: window.narrow
            groups: backend.statusUpdates
            ownName: backend.status.user_name || backend.profile
            onGroupRequested: index => {
                window.openStatusAt(index)
            }
            onAvatarRequested: jid => backend.fetchStatusAvatar(jid)
            onTextStatusRequested: textStatusDialog.open()
            onPhotoStatusRequested: statusMediaDialog.open()
            onStatusPrivacyRequested: {
                window.showSection("profile")
                settingsPane.openSection = "privacy"
            }
            onChannelsRequested: window.showSection("channels")
        }
    }

    // A phone, or any window too narrow for two panes, has its sections as tabs
    // along the bottom, the way phone apps have them, in place of the rail,
    // which took a sixth of a phone's width. Status and channels share one tab;
    // the media library and the theme are in the chat list's menu.
    Rectangle {
        id: bottomTabBar
        objectName: "bottomTabBar"
        anchors.left: parent.left
        anchors.right: parent.right
        anchors.bottom: parent.bottom
        height: visible ? 64 : 0
        // Hidden in an open chat, in New chat and on a page of Settings, as
        // in the phone app.
        visible: backend.loggedIn && window.narrow && !window.narrowConversation && !window.newChatOpen
            && !window.phoneSearch && !(window.activeSection === "profile" && settingsPane.openSection !== "")
        color: Theme.navigation

        Rectangle {
            anchors.top: parent.top
            width: parent.width
            height: 1
            color: Theme.border
        }

        RowLayout {
            anchors.fill: parent
            anchors.topMargin: 1
            spacing: 0

            Repeater {
                model: [
                    { section: "chats", label: qsTr("Chats"), icon: Qt.resolvedUrl("icons/chats.svg") },
                    { section: "status", label: qsTr("Updates"), icon: Qt.resolvedUrl("status.svg") },
                    { section: "communities", label: qsTr("Communities"), icon: Qt.resolvedUrl("communities.svg") },
                    { section: "calls", label: qsTr("Calls"), icon: Qt.resolvedUrl("calls.svg") },
                    { section: "profile", label: qsTr("You"), icon: Qt.resolvedUrl("profile.svg") }
                ]
                delegate: AbstractButton {
                    id: tab
                    required property var modelData
                    readonly property bool current: window.activeSection === modelData.section
                        || (modelData.section === "status" && window.activeSection === "channels")
                    objectName: "bottomTab-" + modelData.section
                    Layout.fillWidth: true
                    Layout.fillHeight: true
                    focusPolicy: Qt.NoFocus
                    Accessible.role: Accessible.PageTab
                    Accessible.name: modelData.label
                    Accessible.checked: current
                    onClicked: window.showSection(modelData.section)
                    contentItem: Column {
                        spacing: 4
                        topPadding: 8
                        Rectangle {
                            anchors.horizontalCenter: parent.horizontalCenter
                            width: 56
                            height: 30
                            radius: 15
                            color: tab.current ? Theme.navigationSelected
                                : tab.down ? Theme.navigationPressed : "transparent"
                            TintedIcon {
                                anchors.centerIn: parent
                                width: 22
                                height: 22
                                source: tab.modelData.icon
                                tint: tab.current ? Theme.text : Theme.icon
                            }
                            Rectangle {
                                visible: tab.modelData.section === "chats" && window.totalUnreadCount > 0
                                anchors.right: parent.right
                                anchors.top: parent.top
                                anchors.rightMargin: 6
                                anchors.topMargin: -2
                                width: Math.max(16, unreadTabLabel.implicitWidth + 8)
                                height: 16
                                radius: 8
                                color: Theme.primary
                                Label {
                                    id: unreadTabLabel
                                    anchors.centerIn: parent
                                    text: window.totalUnreadCount > 99 ? "99+" : window.totalUnreadCount
                                    color: Theme.primaryText
                                    font.pixelSize: 10
                                    font.weight: Font.Medium
                                }
                            }
                        }
                        Label {
                            anchors.horizontalCenter: parent.horizontalCenter
                            text: tab.modelData.label
                            color: tab.current ? Theme.text : Theme.textMuted
                            font.pixelSize: 12
                            font.weight: tab.current ? Font.Medium : Font.Normal
                        }
                    }
                }
            }
        }
    }

    ChatMediaViewer {
        id: chatMediaViewer
        anchors.fill: parent
        z: 120
        onMessageActionRequested: (action, message) => {
            if (!chatMediaViewer.messageEligible) return
            if (action === "jump") {
                chatMediaViewer.closePreview()
                window.jumpToMessage(message.id)
            } else if (action === "reply") {
                chatMediaViewer.closePreview()
                if (window.selectedIsChannel || window.groupAdminsOnly)
                    return
                window.requestReply(message.id, message.body || qsTr("Photo"), message)
            } else if (action === "forward") {
                forwardDialog.photoViewerSource = true
                forwardDialog.messageId = message.id
                forwardDialog.open()
            }
        }
        onSessionEnded: {
            if (forwardDialog.photoViewerSource) forwardDialog.close()
            if (window.activeSection === "chats") window.focusComposer()
        }
    }

    DisappearingPage {
        id: disappearingPage
        objectName: "disappearingPage"
        anchors.fill: parent
        z: 51
        // Settings' default timer, opened from here, goes over it.
        visible: window.disappearingOpen && backend.loggedIn && window.activeSection === "chats"
        people: String(backend.selectedChat.jid || "").endsWith("@g.us") ? window.groupMembersLine()
            : qsTr("You") + ", " + window.friendlyTitle(backend.selectedChat.title, backend.selectedChat.jid)
        current: Number(backend.selectedChat.disappearing_seconds || 0)
        onBackRequested: window.disappearingOpen = false
        onTimerChosen: seconds => backend.setChatDisappearing(String(backend.selectedChat.jid || ""), seconds)
        onDefaultTimerRequested: {
            window.showSection("profile")
            settingsPane.openSection = "default_timer"
            settingsPane.defaultTimerLeaves = true
        }
        Connections {
            target: backend
            // The page is the open chat's; another chat closes it.
            function onSelectedChatChanged() {
                if (window.disappearingOpen && !backend.selectedChat.jid)
                    window.disappearingOpen = false
            }
        }
    }

    StarredPage {
        id: starredPage
        objectName: "starredPage"
        anchors.fill: parent
        z: 50
        visible: window.starredOpen && backend.loggedIn
        messages: backend.starredMessages
        loading: backend.starredMessagesLoading
        errorText: backend.starredMessagesError
        chats: backend.chats
        ownAvatar: String(backend.ownProfile.avatar_path || "")
        onBackRequested: window.starredOpen = false
        onRetryRequested: backend.loadStarredMessages(chatJid)
        onUnstarAllRequested: unstarAllDialog.open()
        chatActions: chatJid !== "" && chatJid === String(backend.selectedChat.jid || "")
        onForwardRequested: pairs => {
            forwardDialog.messagePairs = pairs
            forwardDialog.open()
        }
        onDeleteRequested: items => window.requestDelete(items)
        onPinRequested: item => window.requestPin(String(item.id), String(item.sender_jid || ""), String(item.body || ""))
        onMessageActivated: item => window.afterKeyboard(() => {
            window.starredOpen = false
            window.infoDrawerOpen = false
            window.starredReturnChat = String(item.chat_jid || "")
            window.jumpToMessageInChat(item.chat_jid, item.chat_title || item.chat_jid, item.id)
        })
    }
    WhatsAppDialog {
        id: unstarAllDialog
        objectName: "unstarAllDialog"
        // WhatsApp's app asks in one line, with green Cancel and Unstar all.
        title: qsTr("Unstar all messages?")
        acceptText: qsTr("Unstar all")
        onAccepted: backend.unstarLoadedStarred()
    }

    Loader {
        id: statusViewerLoader
        anchors.fill: parent
        z: 100
        active: window.activeSection === "status" || window.statusViewerRequested
        sourceComponent: StatusViewer {
            profile: backend.profile
            groups: backend.statusUpdates
            onCloseRequested: window.closeStatusViewer()
            onMediaRequested: messageId => backend.ensureStatusMedia(messageId)
            onReplyRequested: (recipientJid, statusMessageId, text) =>
                backend.sendStatusReply(recipientJid, statusMessageId, text)
        }
    }

    Connections {
        target: backend
        function onStatusReplyFinished(recipientJid, statusMessageId, success, message) {
            if (statusViewerLoader.item)
                statusViewerLoader.item.finishReply(recipientJid, statusMessageId, success, message)
        }
    }

    // A conversation opened is a conversation about to be written in, so the
    // cursor goes to the box without a second click, the way WhatsApp Web does
    // it. A channel has no box to put it in. One turn later, because the box is
    // revealed by bindings that have not run when this arrives, and a hidden
    // box cannot hold the cursor. A dialog that has the cursor by then keeps
    // it: a conversation opened behind it, from a notification or in the same
    // turn the dialog opened, would take the typing out of the dialog.
    Connections {
        target: backend
        function onChatOpened(chatJid) {
            Qt.callLater(function() {
                if (String(backend.selectedChat.jid || "") === chatJid && !window.selectedIsChannel
                        && !Theme.popupOwnsFocus(window.Overlay.overlay, window.activeFocusItem))
                    window.focusComposer()
            })
        }
    }

    // Videos and voice notes play inside the window. Handing them to the
    // desktop opened a web browser on systems with no registered player.
    //
    // The overlay is loaded only while a video plays: declaring a VideoOutput
    // up front starts the FFmpeg backend during application startup, which
    // prints hardware-decoder probing warnings before anything is played.
    Loader {
        id: videoOverlay
        objectName: "videoOverlay"
        anchors.fill: parent
        z: 60
        active: Playback.videoActive
        visible: active
        sourceComponent: VideoViewer {}
    }

    Connections {
        target: Playback
        function onDownloadRequested(messageId) {
            backend.downloadMedia(messageId)
        }
        function onFailed(message) {
            window.transientError = message
            errorTimer.restart()
        }
        function onFinished(messageId) {
            const next = backend.nextAudioAfter(messageId)
            if (next && next.id)
                Playback.start(next.id, next.media_path || "", false)
        }
		function onStarted(messageId) {
			backend.markMediaPlayed(messageId)
		}
    }

    Rectangle {
        visible: Boolean(window.transientError)
        anchors.horizontalCenter: parent.horizontalCenter
        anchors.bottom: parent.bottom
        anchors.bottomMargin: 24
        width: Math.min(errorLabel.implicitWidth + 32, parent.width - 32)
        height: errorLabel.implicitHeight + 20
        radius: Theme.radiusMedium
        color: Theme.danger
        z: 100
        Label {
            id: errorLabel
            objectName: "errorBannerLabel"
            anchors.centerIn: parent
            width: parent.width - 24
            text: window.transientError
            color: Theme.dangerText
            wrapMode: Text.Wrap
            // A failure from the daemon can carry a whole download address.
            // Three lines is enough to say what went wrong; the rest would
            // paint a wall across the conversation.
            maximumLineCount: 3
            elide: Text.ElideRight
            horizontalAlignment: Text.AlignHCenter
            ToolTip.visible: bannerHover.hovered && truncated
            ToolTip.text: window.transientError
            HoverHandler { id: bannerHover }
        }
    }

    Rectangle {
        visible: Boolean(window.transientNotice) && !Boolean(window.transientError)
        anchors.horizontalCenter: parent.horizontalCenter
        anchors.bottom: parent.bottom
        anchors.bottomMargin: 24
        width: Math.min(noticeLabel.implicitWidth + 32, parent.width - 32)
        height: noticeLabel.implicitHeight + 20
        radius: Theme.radiusMedium
        color: Theme.primary
        z: 100
        Label {
            id: noticeLabel
            anchors.centerIn: parent
            width: parent.width - 24
            text: window.transientNotice
            color: Theme.primaryText
            wrapMode: Text.Wrap
            horizontalAlignment: Text.AlignHCenter
        }
    }

    WhatsAppGoSettings { id: appSettings }
    GroupActions {
        id: groupActions
        client: backend
        onNotice: message => { window.transientNotice = message; noticeTimer.restart() }
    }

    EmojiPicker {
        id: emojiPicker
        parent: Overlay.overlay
        anchorItem: emojiButton
        allowMedia: true
        client: backend
        replyTo: window.localReplyId
        touchFirst: window.touchFirst
        onEmojiChosen: emoji => window.insertComposerEmoji(emoji)
        onSettingsRequested: appSettings.open()
    }

    FileDialog {
        id: exportChatDialog
        objectName: "exportChatDialog"
        title: qsTr("Export chat")
        fileMode: FileDialog.SaveFile
        nameFilters: [qsTr("Text files (*.txt)"), qsTr("All files (*)")]
        // Named after the conversation, the way WhatsApp names its own exports.
        currentFile: StandardPaths.writableLocation(StandardPaths.DocumentsLocation)
            + "/WhatsApp Chat - " + String(backend.selectedChat.title || backend.selectedChat.jid || "chat").replace(/[\/]/g, " ") + ".txt"
        onAccepted: backend.exportChat(backend.selectedChat.jid, selectedFile)
    }

    // Writes the account to a file another machine can import. Whether this
    // copy keeps working afterwards is the question the dialog above asks.
    FileDialog {
        id: saveAccountFileDialog
        objectName: "saveAccountFileDialog"
        title: qsTr("Save account file")
        fileMode: FileDialog.SaveFile
        nameFilters: [qsTr("WhatsAppGo account (*.wagprofile)"), qsTr("All files (*)")]
        currentFile: StandardPaths.writableLocation(StandardPaths.DocumentsLocation)
            + "/" + String(backend.profile || "account").replace(/[\/]/g, " ") + ".wagprofile"
        onAccepted: backend.exportProfile(selectedFile, false, window.savingAccountForMove)
    }

    FileDialog {
        id: documentFileDialog
        title: qsTr("Choose a document")
        nameFilters: [qsTr("All files (*)")]
        onAccepted: { const picked = backend.pickedFile(String(selectedFile)); if (picked) window.sendAttachment(picked, "", true) }
    }
    FileDialog {
        id: photosVideosFileDialog
        title: qsTr("Choose photos or videos")
        nameFilters: [
            qsTr("Photos and videos (*.jpg *.jpeg *.png *.gif *.webp *.bmp *.heic *.heif *.mp4 *.mov *.mkv *.webm *.avi *.3gp)"),
            qsTr("All files (*)")
        ]
        onAccepted: { const picked = backend.pickedFile(String(selectedFile)); if (picked) window.attachPickedMedia(picked) }
    }
    FileDialog {
        id: audioFileDialog
        title: qsTr("Choose audio")
        nameFilters: [
            qsTr("Audio files (*.mp3 *.m4a *.ogg *.opus *.wav *.aac *.flac)"),
            qsTr("All files (*)")
        ]
        onAccepted: { const picked = backend.pickedFile(String(selectedFile)); if (picked) window.sendAttachment(picked) }
    }
    function leaveSection() {
        const history = sectionHistory.slice()
        // A narrow window's sections are tabs of the bottom bar, and as on a
        // phone Back from any of them goes to Chats, not to the tab before.
        const previous = window.narrow ? "chats" : history.length ? history.pop() : "chats"
        sectionHistory = window.narrow ? [] : history
        // Going back must not push the page being left onto the stack again.
        activeSection = previous
        if (previous === "chats") window.focusComposer()
    }

    // Returns whether it went somewhere: Android's Back leaves the app when
    // there is nowhere left to go.
    function navigateBack() {
        if (mentionPicker.visible) { mentionPicker.dismiss(); return true }
        if (Playback.videoActive) {
            if (videoOverlay.item) videoOverlay.item.goBack()
            else Playback.stop()
            return true
        }
        if (window.disappearingOpen && window.activeSection === "chats") {
            window.disappearingOpen = false
            return true
        }
        if (window.starredOpen) {
            if (starredPage.selecting) starredPage.endSelection()
            else if (starredPage.searchActive) starredPage.endSearch()
            else window.starredOpen = false
            return true
        }
        if (window.activeSection === "profile") { settingsPane.goBack(); return true }
        if (window.activeSection === "media") {
            if (mediaLibraryPane.selectionActive) { mediaLibraryPane.endSelection(); return true }
            if (mediaLibraryPane.searchActive) {
                mediaLibraryPane.searchText = ""
                mediaLibraryPane.searchActive = false
                return true
            }
        }
        if (window.activeSection === "chats") {
            if (window.messageInfoOpen) { window.messageInfoOpen = false; return true }
            if (window.infoDrawerOpen) {
                if (contactInfoDrawer.selectionActive) contactInfoDrawer.endSharedSelection()
                else if (contactInfoDrawer.sharedView) contactInfoDrawer.sharedView = false
                else window.infoDrawerOpen = false
                return true
            }
            if (window.chatSearchOpen) { window.closeConversationSearch(); return true }
            if (window.messageSelectionActive) { window.endMessageSelection(); return true }
            if (window.composerEditId !== "") { window.endComposerEdit(); return true }
            if (window.narrowConversation) {
                // A chat opened from the Starred page goes back to it. The page
                // for every chat sits over the list; one chat's, over that chat.
                const toStarred = window.starredReturnChat !== ""
                    && window.starredReturnChat === String(backend.selectedChat.jid || "")
                window.starredReturnChat = ""
                if (!toStarred || starredPage.chatJid === "") backend.closeChat()
                if (toStarred) window.starredOpen = true
                return true
            }
            if (window.chatSelectionActive) { window.endChatSelection(); return true }
            if (window.newChatOpen) { window.newChatOpen = false; return true }
            if (window.phoneSearch) { window.leavePhoneSearch(); return true }
            if (window.searching || searchField.text !== "") { window.clearChatSearch(); return true }
            if (window.showArchived) { window.showArchived = false; return true }
        }
        if (window.activeSection !== "chats" || (sectionHistory.length && !window.narrow)) {
            window.leaveSection()
            return true
        }
        window.focusComposer()
        return false
    }

    MentionPicker {
        id: mentionPicker
        parent: window.Overlay.overlay
        client: backend
        editor: composer
        mentionComposer: composerMentions
        contextKey: window.draftHeldKey
        available: window.activeSection === "chats" && window.draftHeldKey === window.draftKey(backend.selectedChat.jid)
            && !window.infoDrawerOpen && !window.chatSearchOpen && !mediaPreview.previewActive
    }

    ContactShareDialog {
        id: contactShareDialog
        client: backend
        onClosed: Qt.callLater(function() {
            if (window.activeSection === "chats" && backend.selectedChat.jid)
                window.focusComposer()
        })
    }

    // Popups and full-screen viewers own Escape and Back while open. Leaving
    // these shortcuts enabled alongside theirs makes Qt treat them as ambiguous.
    readonly property bool backKeysFree: !newGroupDialog.visible && !newCommunityDialog.visible && !Theme.popupOwnsFocus(window.Overlay.overlay, window.activeFocusItem) && !chatMediaViewer.previewActive
        && !mediaPreview.previewActive
        && !(statusViewerLoader.item && statusViewerLoader.item.opened)

    Shortcut {
        sequence: "Escape"
        autoRepeat: false
        enabled: window.backKeysFree
        onActivated: window.navigateBack()
    }

    // Android's Back, which nothing handled, closed the window and with it the
    // app. It goes back inside the app as Escape does; with nowhere left to go
    // it closes the window, which main.cpp turns into going to the background.
    // A field that kept the focus while the app was in the background did not
    // bring the keyboard back on the first tap after it returned, and typing
    // went nowhere. The focus leaves text fields when the app does.
    Connections {
        target: Qt.application
        enabled: window.touchFirst
        function onStateChanged() {
            if (Qt.application.state !== Qt.ApplicationActive)
                window.contentItem.forceActiveFocus()
        }
    }

    Shortcut {
        objectName: "androidBackShortcut"
        sequences: ["Back"]
        autoRepeat: false
        enabled: window.touchFirst && window.backKeysFree
        onActivated: if (!window.navigateBack()) window.close()
    }

    // Verified against the live Web shortcut dialog. Keep window-owned
    // bindings out of delegates and don't let them reach behind another page,
    // viewer, selection mode or popup (including native file dialogs).
    readonly property bool shortcutSurfaceReady: window.active && backend.loggedIn
        && !Theme.popupOwnsFocus(window.Overlay.overlay, window.activeFocusItem)
        && !chatMediaViewer.previewActive && !mediaPreview.previewActive
        && !Playback.videoActive && !window.statusViewerRequested
        && !newGroupDialog.visible && !newCommunityDialog.visible
    readonly property bool chatShortcutReady: shortcutSurfaceReady
        && activeSection === "chats" && !newChatOpen
        && !chatSelectionActive && !messageSelectionActive && !recordingVoice
        && !infoDrawerOpen && !messageInfoOpen
    readonly property bool conversationShortcutReady: chatShortcutReady
        && Boolean(backend.selectedChat.jid)

    function navigateChatShortcut(step) {
        if (!chatShortcutReady || window.searching || chatList.count === 0)
            return
        // Read the displayed model, including its active filter and archive
        // scope. Backend.chats is the unfiltered collection.
        const model = chatList.model
        const at = row => model.data(model.index(row, 0), Qt.UserRole + 1)
        const jid = String(backend.selectedChat.jid || "")
        let current = -1
        for (let i = 0; i < chatList.count; ++i) {
            if (String(at(i).jid || "") === jid) { current = i; break }
        }
        const next = current < 0 ? (step > 0 ? 0 : chatList.count - 1) : current + step
        if (next < 0 || next >= chatList.count)
            return
        const chat = at(next)
        if (!chat || !chat.jid)
            return
        window.rememberDraft()
        chatList.positionViewAtIndex(next, ListView.Contain)
        backend.openChat(chat.jid, chat.title || "")
    }

    function messageShortcut(action) {
        if (!conversationShortcutReady)
            return
        let target = null
        // Keyboard focus wins over a parked mouse. Restrict both paths to
        // instantiated, on-screen delegates of this conversation's ListView.
        for (let i = 0; i < messageList.contentItem.children.length; ++i) {
            const item = messageList.contentItem.children[i]
            if (!item.triggerKeyboardAction || !item.inViewport)
                continue
            for (let focus = window.activeFocusItem; focus; focus = focus.parent) {
                if (focus === item) { target = item; break }
            }
            if (target) break
        }
        if (!target) {
            for (let i = 0; i < messageList.contentItem.children.length; ++i) {
                const item = messageList.contentItem.children[i]
                if (item.triggerKeyboardAction && item.inViewport && item.shortcutHovered) {
                    target = item
                    break
                }
            }
        }
        if (!target || !target.triggerKeyboardAction(action)) {
            window.transientNotice = qsTr("Focus or hover over an eligible message first.")
            noticeTimer.restart()
        }
    }

    Shortcut {
        objectName: "globalSearchShortcut"
        sequence: "Ctrl+Alt+/"
        autoRepeat: false
        enabled: window.shortcutSurfaceReady
        onActivated: window.openChatSearch()
    }
    Shortcut {
        objectName: "nextChatShortcut"
        sequence: "Ctrl+Alt+Shift+]"
        autoRepeat: false
        enabled: window.chatShortcutReady && !window.searching
        onActivated: window.navigateChatShortcut(1)
    }
    Shortcut {
        objectName: "previousChatShortcut"
        sequence: "Ctrl+Alt+Shift+["
        autoRepeat: false
        enabled: window.chatShortcutReady && !window.searching
        onActivated: window.navigateChatShortcut(-1)
    }
    Shortcut {
        objectName: "chatListShortcut"
        sequence: "Ctrl+Alt+Shift+L"
        autoRepeat: false
        enabled: window.conversationShortcutReady
        onActivated: {
            shortcutListsMenu.targetJid = String(backend.selectedChat.jid)
            shortcutListsMenu.targetProfile = String(backend.profile)
            shortcutListsMenu.open()
        }
    }
    Shortcut {
        objectName: "stickerPanelShortcut"
        sequence: "Ctrl+Alt+S"
        autoRepeat: false
        enabled: window.conversationShortcutReady
        onActivated: { attachmentMenu.close(); emojiPicker.selectedTab = 2; emojiPicker.open() }
    }
    Shortcut {
        objectName: "chatInfoShortcut"
        sequence: "Alt+I"
        autoRepeat: false
        enabled: window.conversationShortcutReady
        onActivated: window.openContactInfo()
    }
    Shortcut {
        objectName: "attachmentShortcut"
        sequence: "Alt+A"
        autoRepeat: false
        enabled: window.conversationShortcutReady
        onActivated: window.toggleAttachmentMenu()
    }
    Shortcut {
        objectName: "replyMessageShortcut"
        sequence: "Alt+R"
        autoRepeat: false
        enabled: window.conversationShortcutReady
        onActivated: window.messageShortcut("reply")
    }
    Shortcut {
        objectName: "replyPrivatelyShortcut"
        sequence: "Ctrl+Alt+R"
        autoRepeat: false
        enabled: window.conversationShortcutReady
        onActivated: window.messageShortcut("replyPrivately")
    }
    Shortcut {
        objectName: "forwardMessageShortcut"
        sequence: "Ctrl+Alt+D"
        autoRepeat: false
        enabled: window.conversationShortcutReady
        onActivated: window.messageShortcut("forward")
    }
    Shortcut {
        objectName: "starMessageShortcut"
        sequence: "Alt+8"
        autoRepeat: false
        enabled: window.conversationShortcutReady
        onActivated: window.messageShortcut("star")
    }
    // Web's keys for the speed of the voice message playing. They are
    // characters too, so a text field keeps them.
    readonly property bool typingInField: activeFocusItem instanceof TextEdit || activeFocusItem instanceof TextInput
    Shortcut {
        objectName: "voiceFasterShortcut"
        sequences: [">", "Shift+>", "Shift+."]
        enabled: Playback.active && !Playback.isVideo && !window.typingInField
        onActivated: Playback.changeVoiceRate(1)
        onActivatedAmbiguously: Playback.changeVoiceRate(1)
    }
    Shortcut {
        objectName: "voiceSlowerShortcut"
        sequences: ["<", "Shift+<", "Shift+,"]
        enabled: Playback.active && !Playback.isVideo && !window.typingInField
        onActivated: Playback.changeVoiceRate(-1)
        onActivatedAmbiguously: Playback.changeVoiceRate(-1)
    }
    Shortcut {
        objectName: "editLastMessageShortcut"
        sequence: "Ctrl+Up"
        autoRepeat: false
        enabled: window.conversationShortcutReady && composer.activeFocus
            && composer.text === ""
        onActivated: window.editLastOwnMessage()
    }

    WhatsAppMenuPopup {
        id: shortcutListsMenu
        objectName: "shortcutListsMenu"
        parent: Overlay.overlay
        width: 238
        x: Math.max(8, (parent.width - width) / 2)
        y: 72
        property string targetJid: ""
        property string targetProfile: ""
        readonly property bool targetCurrent: targetJid !== ""
            && targetJid === String(backend.selectedChat.jid || "")
            && targetProfile === String(backend.profile)
        onTargetCurrentChanged: if (!targetCurrent) close()
        onClosed: {
            if (targetCurrent && window.activeSection === "chats") window.focusComposer()
        }
        Repeater {
            model: backend.chatLabels
            WhatsAppMenuItem {
                required property var modelData
                objectName: "shortcutList_" + String(modelData.id)
                text: modelData.name || modelData.id
                checkable: true
                enabled: shortcutListsMenu.targetCurrent
                checked: (backend.selectedChat.label_ids || []).indexOf(String(modelData.id)) >= 0
                onClicked: {
                    if (!shortcutListsMenu.targetCurrent) return
                    const jid = shortcutListsMenu.targetJid
                    const label = String(modelData.id)
                    const member = (backend.selectedChat.label_ids || []).indexOf(label) >= 0
                    checked = Qt.binding(function() {
                        return (backend.selectedChat.label_ids || []).indexOf(String(modelData.id)) >= 0
                    })
                    shortcutListsMenu.close()
                    backend.setChatLabeled(jid, label, !member)
                }
            }
        }
        WhatsAppMenuItem {
            visible: backend.chatLabels.length === 0
            enabled: false
            text: qsTr("No lists yet")
        }
    }

    // The keyboard shortcuts the settings dialog lists. They are declared here so
    // that list describes something real rather than copying the PWA's.
    Shortcut {
        sequences: [StandardKey.Find]
        onActivated: {
            if (!backend.selectedChat.jid)
                return
            window.showSection("chats")
            window.openChatSearch()
        }
    }
    Shortcut {
        sequence: "Ctrl+Shift+F"
        onActivated: window.openConversationSearch()
    }
    // Web's key for a voice message.
    Shortcut {
        sequence: "Ctrl+Alt+Shift+R"
        enabled: Boolean(backend.selectedChat.jid) && !window.voiceRecordingContext
        onActivated: window.startVoiceRecording()
    }
    Shortcut {
        sequences: ["Ctrl+N", "Ctrl+Alt+N"]
        onActivated: { window.showSection("chats"); window.newChatOpen = true }
    }
    Shortcut {
        sequences: ["Ctrl+Shift+N", "Ctrl+Alt+Shift+N"]
        onActivated: newGroupDialog.open()
    }
    Shortcut {
        sequences: ["Ctrl+E", "Ctrl+Alt+Shift+E"]
        onActivated: {
            if (backend.selectedChat.jid)
                backend.setChatArchived(backend.selectedChat.jid, !backend.selectedChat.archived)
        }
    }
    Shortcut {
        sequences: ["Ctrl+Shift+M", "Ctrl+Alt+Shift+M"]
        onActivated: {
            if (!backend.selectedChat.jid)
                return
            const muted = Number(backend.selectedChat.muted_until || 0) > Date.now()
            backend.setChatMuted(backend.selectedChat.jid, !muted, 0)
        }
    }
    Shortcut {
        sequences: ["Ctrl+Shift+U", "Ctrl+Alt+Shift+U"]
        onActivated: {
            if (backend.selectedChat.jid)
                backend.setChatRead(backend.selectedChat.jid, false)
        }
    }

    Shortcut {
        sequences: ["Ctrl+,", "Ctrl+Alt+,"]
        onActivated: { window.showSection("profile"); settingsPane.openSection = "" }
    }
    Shortcut {
        sequence: "Ctrl+Alt+P"
        onActivated: { window.showSection("profile"); settingsPane.openSection = "profile" }
    }
    Shortcut {
        sequence: "Ctrl+Alt+E"
        enabled: window.activeSection === "chats" && Boolean(backend.selectedChat.jid) && !mediaPreview.previewActive
        onActivated: { attachmentMenu.close(); emojiPicker.opened ? emojiPicker.close() : emojiPicker.open() }
    }
    Shortcut {
        sequence: "Ctrl+Alt+Shift+P"
        onActivated: {
            if (backend.selectedChat.jid)
                backend.setChatPinned(backend.selectedChat.jid, !backend.selectedChat.pinned)
        }
    }

    Shortcut {
        sequence: "Ctrl+Alt+G"
        enabled: window.activeSection === "chats" && Boolean(backend.selectedChat.jid) && !mediaPreview.previewActive
        onActivated: { attachmentMenu.close(); emojiPicker.selectedTab = 1; emojiPicker.open() }
    }

    // An account can be moved to a machine with no desktop - a server, a
    // Raspberry Pi - and served there over the local API or to an AI assistant.
    // What the file holds is the account itself, so this asks before writing it
    // rather than after.
    WhatsAppDialog {
        id: saveAccountDialog
        objectName: "saveAccountDialog"
        title: qsTr("Save account file")
        subtitle: qsTr("Writes this account to one file another machine can import: its history and its "
                       + "identity, without the attachments. The file holds the account's keys, so treat it "
                       + "like a password and delete it once it has arrived.")
        acceptText: qsTr("Choose file…")
        preferredWidth: 480
        onOpened: window.savingAccountForMove = true
        onAccepted: saveAccountFileDialog.open()

        ColumnLayout {
            Layout.fillWidth: true
            spacing: 10

            CheckBox {
                objectName: "saveAccountMoveCheck"
                Layout.fillWidth: true
                text: qsTr("This account is moving to the other machine")
                checked: window.savingAccountForMove
                onToggled: window.savingAccountForMove = checked
                contentItem: Label {
                    text: parent.text
                    color: Theme.text
                    font.pixelSize: 14
                    leftPadding: parent.indicator.width + 8
                    verticalAlignment: Text.AlignVCenter
                    wrapMode: Text.Wrap
                }
            }
            Label {
                objectName: "saveAccountMoveExplanation"
                Layout.fillWidth: true
                wrapMode: Text.Wrap
                font.pixelSize: 13
                lineHeight: 1.3
                color: window.savingAccountForMove ? Theme.textMuted : Theme.danger
                text: window.savingAccountForMove
                    ? qsTr("This copy will be retired as soon as the file is written, and will not open again. "
                           + "That is what keeps one account from running in two places.")
                    : qsTr("WARNING: this copy keeps working. One WhatsApp account must never run on two "
                           + "machines at once - both would share one message key, messages would arrive that "
                           + "neither can read, and WhatsApp is expected to unlink the device. Leave this "
                           + "unticked only if the file will not be run anywhere.")
            }
        }
    }

    WhatsAppDialog {
        id: newChannelDialog
        objectName: "newChannelDialog"
        title: qsTr("New channel")
        subtitle: qsTr("A channel is public: anyone with its link can follow it and see what you post.")
        acceptText: qsTr("Create")
        preferredWidth: 440
        acceptEnabled: newChannelName.text.trim() !== ""
        onOpened: {
            newChannelName.text = ""
            newChannelDescription.text = ""
            newChannelName.forceActiveFocus()
        }
        onAccepted: backend.createChannel(newChannelName.text, newChannelDescription.text)
        ColumnLayout {
            Layout.fillWidth: true
            spacing: 8
            DialogTextField {
                id: newChannelName
                objectName: "newChannelNameField"
                Layout.fillWidth: true
                maximumLength: 75
                placeholderText: qsTr("Channel name")
            }
            DialogTextField {
                id: newChannelDescription
                objectName: "newChannelDescriptionField"
                Layout.fillWidth: true
                maximumLength: 500
                placeholderText: qsTr("Description (optional)")
            }
        }
    }

    // A newer release exists. Nothing has been downloaded yet: this asks first,
    // because an update is a hundred megabytes on somebody else's connection.
    WhatsAppDialog {
        id: updatePromptDialog
        objectName: "updateAvailableDialog"
        title: qsTr("Update WhatsAppGo")
        subtitle: {
            const status = backend.updateStatus
            const latest = String(status.latest || "")
            const current = String(status.current || "")
            return backend.updateInstallable()
                ? qsTr("Version %1 is out. This copy is %2.").arg(latest).arg(current)
                : qsTr("Version %1 is out. This copy is %2, and it was not installed in a way that can replace itself, so the download is on the release page.").arg(latest).arg(current)
        }
        acceptText: backend.updateInstallable() ? qsTr("Download it") : qsTr("Open the release page")
        cancelText: qsTr("Not now")
        preferredWidth: 460
        onAccepted: {
            if (backend.updateInstallable())
                backend.downloadUpdate()
            else
                backend.openReleasePage()
        }
    }

    // The file is downloaded and checked. Installing it closes this window, so
    // it happens when the reader says so and not in the middle of a message.
    WhatsAppDialog {
        id: updateReadyDialog
        objectName: "updateReadyDialog"
        title: qsTr("The update is ready")
        subtitle: qsTr("Version %1 has been downloaded. Installing it closes WhatsAppGo and opens the new version.")
            .arg(String(backend.updateStatus.latest || ""))
        acceptText: qsTr("Install and restart")
        cancelText: qsTr("Later")
        preferredWidth: 460
        onAccepted: backend.installUpdate()
    }

    WhatsAppDialog {
        id: followChannelDialog
        objectName: "followChannelDialog"
        title: qsTr("Follow a channel")
        subtitle: qsTr("Paste a channel link. There is no channel directory to browse from here, so a link is how a channel is found.")
        acceptText: qsTr("Follow")
        preferredWidth: 440
        acceptEnabled: followChannelLink.text.trim() !== ""
        onOpened: {
            followChannelLink.text = ""
            followChannelLink.forceActiveFocus()
        }
        onAccepted: backend.followChannelLink(followChannelLink.text)
        DialogTextField {
            id: followChannelLink
            objectName: "followChannelLinkField"
            Layout.fillWidth: true
            placeholderText: qsTr("https://whatsapp.com/channel/…")
            onAccepted: if (followChannelDialog.acceptEnabled) followChannelDialog.accept()
        }
    }

    CommunityCreationDialog {
        id: newCommunityDialog
        client: backend
        onCreated: {
            window.showSection("communities")
            window.transientNotice = qsTr("Community created")
            noticeTimer.restart()
        }
    }

    GroupInvitationDialog { id: joinGroupDialog; client: backend }
    PollCreationDialog { id: pollCreationDialog; client: backend }
    InteractiveMessageDialog { id: interactiveMessageDialog; client: backend }
    FeatureRequest {
        id: promptAnswerRequest
        objectName: "promptAnswerRequest"
        client: backend
        onFinished: (result, error) => {
            if (error) {
                window.transientError = error
                errorTimer.restart()
            }
        }
    }

    WhatsAppDialog {
        id: textStatusDialog
        objectName: "textStatusDialog"
        title: qsTr("Text status")
        subtitle: qsTr("Everyone who can see your status will see this for 24 hours.")
        acceptText: qsTr("Post")
        preferredWidth: 460
        acceptEnabled: statusTextField.text.trim() !== ""
        property int backgroundChoice: 0
        onOpened: {
            statusTextField.text = ""
            backgroundChoice = 0
            statusTextField.forceActiveFocus()
        }
        onAccepted: backend.postTextStatus(statusTextField.text, backgroundChoice)
        ColumnLayout {
            Layout.fillWidth: true
            spacing: 12
            Rectangle {
                Layout.fillWidth: true
                Layout.preferredHeight: 120
                radius: 10
                // The chosen colour is shown behind the text, the way the status
                // itself will look.
                color: textStatusDialog.backgroundChoice === 0 ? "#128C7E"
                    : textStatusDialog.backgroundChoice === 1 ? "#25D366"
                    : textStatusDialog.backgroundChoice === 2 ? "#E91E63"
                    : textStatusDialog.backgroundChoice === 3 ? "#0B84CC" : "#C0C0C0"
                TextArea {
                    id: statusTextField
                    objectName: "statusTextField"
                    anchors.fill: parent
                    anchors.margins: 12
                    background: null
                    color: "#FFFFFF"
                    font.pixelSize: 18
                    horizontalAlignment: Text.AlignHCenter
                    verticalAlignment: Text.AlignVCenter
                    wrapMode: TextEdit.Wrap
                    selectByMouse: true
                    Accessible.name: qsTr("Status text")
                }
                // The style's own placeholder is drawn in a colour that cannot be
                // read on these backgrounds, so the hint is drawn here instead.
                Label {
                    anchors.centerIn: parent
                    visible: statusTextField.text === ""
                    text: qsTr("Type a status update")
                    color: "#CCFFFFFF"
                    font.pixelSize: 18
                }
            }
            RowLayout {
                Layout.fillWidth: true
                spacing: 8
                Repeater {
                    model: ["#128C7E", "#25D366", "#E91E63", "#0B84CC", "#C0C0C0"]
                    AbstractButton {
                        required property string modelData
                        required property int index
                        objectName: "statusBackgroundSwatch"
                        implicitWidth: 32
                        implicitHeight: 32
                        Accessible.name: qsTr("Background %1").arg(index + 1)
                        onClicked: textStatusDialog.backgroundChoice = index
                        background: Rectangle {
                            radius: 16
                            color: modelData
                            border.width: textStatusDialog.backgroundChoice === index ? 3 : 0
                            border.color: Theme.text
                        }
                    }
                }
                Item { Layout.fillWidth: true }
            }
        }
    }

    FileDialog {
        id: statusMediaDialog
        objectName: "statusMediaDialog"
        title: qsTr("Choose a photo or video for your status")
        nameFilters: [
            qsTr("Photos and videos (*.jpg *.jpeg *.png *.webp *.mp4 *.mov *.mkv *.webm)"),
            qsTr("All files (*)")
        ]
        onAccepted: { const picked = backend.pickedFile(String(selectedFile)); if (picked) backend.postMediaStatus(picked, "") }
    }

    WhatsAppDialog {
        id: shortcutsDialog
        objectName: "keyboardShortcutsDialog"
        title: qsTr("Keyboard shortcuts")
        // As on Web: a large regular title and one green OK.
        titlePixelSize: 22
        titleWeight: Font.Normal
        preferredWidth: 880
        preferredHeight: 600
        showCancel: false
        acceptText: qsTr("OK")
        ScrollView {
            objectName: "shortcutHelpScroll"
            Layout.fillWidth: true
            Layout.fillHeight: true
            clip: true
            // Room for the bar, which otherwise covers the right column's keys.
            contentWidth: availableWidth - 12
            ScrollBar.horizontal.policy: ScrollBar.AlwaysOff
            // The style's bar hides at rest, and the list's last rows were
            // below the edge with no sign of them; Web's bar stays in view.
            ScrollBar.vertical: OverlayScrollBar { objectName: "shortcutHelpScrollBar" }
            GridLayout {
                objectName: "shortcutHelpGrid"
                width: parent.width
                columns: shortcutsDialog.width >= 700 ? 2 : 1
                columnSpacing: 28
                rowSpacing: 4
                Repeater {
                    // Only shortcuts this client actually binds. A list copied from
                    // the PWA would promise keys that do nothing here.
                    model: [
                        { keys: "Ctrl+F", label: qsTr("Search this conversation") },
                        { keys: "Ctrl+Shift+F", label: qsTr("Search message history") },
                        { keys: "Ctrl+N", label: qsTr("New chat") },
                        { keys: "Ctrl+Shift+N", label: qsTr("New group") },
                        { keys: "Ctrl+E", label: qsTr("Archive chat") },
                        { keys: "Ctrl+Shift+M", label: qsTr("Mute chat") },
                        { keys: "Ctrl+Shift+U", label: qsTr("Mark as unread") },
                        { keys: "Ctrl+Alt+Shift+P", label: qsTr("Pin or unpin chat") },
                        { keys: "Ctrl+,", label: qsTr("Settings") },
                        { keys: "Ctrl+Alt+P", label: qsTr("Profile") },
                        { keys: "Ctrl+Alt+E", label: qsTr("Emoji picker") },
                        { keys: "Ctrl+Alt+G", label: qsTr("GIF picker") },
                        { keys: "Ctrl+Alt+/", label: qsTr("Search all chats") },
                        { keys: "Ctrl+Alt+Shift+] / [", label: qsTr("Next / previous chat") },
                        { keys: "Ctrl+Alt+Shift+L", label: qsTr("Add chat to list") },
                        { keys: "Ctrl+Alt+S", label: qsTr("Sticker picker") },
                        { keys: "Alt+I", label: qsTr("Open chat info") },
                        { keys: "Alt+A", label: qsTr("Attachments") },
                        { keys: "Alt+R", label: qsTr("Reply to focused or hovered message") },
                        { keys: "Ctrl+Alt+R", label: qsTr("Reply privately to focused or hovered group message") },
                        { keys: "Ctrl+Alt+D", label: qsTr("Forward focused or hovered message") },
                        { keys: "Alt+8", label: qsTr("Star / unstar focused or hovered message") },
                        { keys: "Ctrl+Up", label: qsTr("Edit last message (empty composer)") },
                        { keys: "Ctrl+Alt+Shift+R", label: qsTr("Start a voice message") },
                        { keys: "Shift+. / Shift+,", label: qsTr("Faster / slower voice message playing") },
                        { keys: "Esc", label: qsTr("Back one level (Chats is the starting page)") },
                        { keys: settingsPane.enterIsSend ? "Enter / Ctrl+Enter" : "Ctrl+Enter", label: qsTr("Send the message") },
                        { keys: settingsPane.enterIsSend ? "Shift+Enter" : "Enter", label: qsTr("New line in the message") },
                        { keys: "Ctrl+Enter", label: qsTr("Save or post what you wrote in a dialog") }
                    ]
                    RowLayout {
                        required property var modelData
                        Layout.fillWidth: true
                        Layout.minimumHeight: 38
                        spacing: 12
                        Label {
                            Layout.fillWidth: true
                            text: modelData.label
                            color: Theme.text
                            font.pixelSize: 14
                            wrapMode: Text.Wrap
                        }
                        // Each key its own keycap, as on Web; " / " between
                        // two combinations stays a word.
                        Row {
                            objectName: "shortcutKeys"
                            spacing: 4
                            Repeater {
                                // " / " between combinations; a bare "/" is a key.
                                model: String(modelData.keys).split(" / ").reduce((parts, combination, at) =>
                                    parts.concat(at > 0 ? [" / "] : [], combination.split("+")), [])
                                delegate: Rectangle {
                                    required property string modelData
                                    readonly property bool separator: modelData === " / "
                                    objectName: separator ? "shortcutSeparator" : "shortcutKeycap"
                                    width: separator ? keyLabel.implicitWidth : Math.max(24, keyLabel.implicitWidth + 12)
                                    height: 24
                                    radius: 4
                                    color: separator ? "transparent" : Theme.surfaceMuted
                                    border.width: separator ? 0 : 1
                                    border.color: Theme.border
                                    Label {
                                        id: keyLabel
                                        anchors.centerIn: parent
                                        text: parent.modelData
                                        color: Theme.textMuted
                                        font.pixelSize: 12
                                    }
                                }
                            }
                        }
                    }
                }
            }
        }
    }

    WhatsAppDialog {
        id: logoutDialog
        objectName: "logoutDialog"
        title: qsTr("Unlink %1?").arg(Theme.thisDevice)
        subtitle: qsTr("Local message history remains until you remove the application data.")
        acceptText: qsTr("Unlink")
        destructive: true
        onAccepted: backend.logout()
    }
    MessageHistoryDialog {
        id: messageHistoryDialog
    }
    MessageDateDialog {
        id: messageDateDialog
        onMessageChosen: (chatJid, messageId) => window.jumpToMessage(messageId)
    }
    WhatsAppDialog {
        id: starredMessagesDialog
        objectName: "starredMessagesDialog"
        title: qsTr("Starred messages")
        subtitle: qsTr("Search up to 100 recently starred messages stored on %1.").arg(Theme.thisDevice)
        preferredWidth: 640
        preferredHeight: 560
        showAccept: false
        cancelText: qsTr("Close")
        // The list is read on open rather than kept in sync: stars change
        // rarely, and a stale list would be worse than a short wait.
        property string chatJid: ""
        property string query: ""
        readonly property bool loading: backend.starredMessagesLoading
        function openForChat(jid) {
            chatJid = String(jid || "")
            query = ""
            open()
        }
        onAboutToShow: backend.loadStarredMessages(chatJid)
        onOpened: starredSearch.focusField()
        ChatSearchPanel {
            id: starredSearch
            objectName: "starredSearchPanel"
            Layout.fillWidth: true
            Layout.fillHeight: true
            showHeader: false
            showChat: true
            query: starredMessagesDialog.query
            searchLabel: qsTr("Search loaded starred messages")
            emptyText: qsTr("Nothing is starred yet. Star a message to keep it here.")
            loading: starredMessagesDialog.loading
            errorText: backend.starredMessagesError
            results: {
                const needle = query.trim().toLocaleLowerCase()
                return backend.starredMessages.filter(item => !needle ||
                    [MessageSummary.body(item), MessageSummary.sender(item), item.chat_title]
                    .join(" ").toLocaleLowerCase().indexOf(needle) >= 0)
            }
            onQueryEdited: text => starredMessagesDialog.query = text
            onRetryRequested: backend.loadStarredMessages(starredMessagesDialog.chatJid)
            onCloseRequested: starredMessagesDialog.close()
            onMessageActivated: item => {
                starredMessagesDialog.close()
                window.jumpToMessageInChat(item.chat_jid, item.chat_title || item.chat_jid, item.id)
            }
        }
    }
    Popup {
        id: addAccountDialog
        parent: Overlay.overlay
        anchors.centerIn: parent
        width: Math.min(430, window.width - 48)
        height: accountDialogContent.implicitHeight + 48
        modal: true
        focus: true
        closePolicy: Popup.CloseOnEscape | Popup.CloseOnPressOutside
        onOpened: {
            accountName.clear()
            accountName.forceActiveFocus()
        }
        background: Item {
            Rectangle {
                anchors.fill: parent
                anchors.leftMargin: 3
                anchors.topMargin: 6
                radius: 16
                color: Theme.dark ? "#66000000" : "#26000000"
            }
            Rectangle {
                anchors.fill: parent
                anchors.rightMargin: 3
                anchors.bottomMargin: 6
                radius: 16
                color: Theme.surfaceRaised
                border.color: Theme.border
            }
        }
        contentItem: ColumnLayout {
            id: accountDialogContent
            spacing: 16

            Label {
                Layout.fillWidth: true
                text: qsTr("Add another account")
                color: Theme.text
                font.pixelSize: 22
                font.weight: Font.DemiBold
            }
            Label {
                Layout.fillWidth: true
                text: qsTr("Give this account a short name. You will link its WhatsApp number on the next screen.")
                color: Theme.textMuted
                font.pixelSize: 14
                wrapMode: Text.Wrap
                lineHeight: 1.3
            }
            // An account can be created here to live somewhere else: linked on
            // this screen, then saved to a file and imported on a machine with
            // no desktop, where it is served to scripts or an AI assistant.
            CheckBox {
                id: accountForAnotherMachine
                objectName: "accountForAnotherMachineCheck"
                Layout.fillWidth: true
                text: qsTr("This account is for another machine")
                onToggled: window.savingAccountForMove = true
                contentItem: Label {
                    text: parent.text
                    color: Theme.text
                    font.pixelSize: 14
                    leftPadding: parent.indicator.width + 8
                    verticalAlignment: Text.AlignVCenter
                    wrapMode: Text.Wrap
                }
            }
            Label {
                objectName: "accountForAnotherMachineHint"
                Layout.fillWidth: true
                visible: accountForAnotherMachine.checked
                wrapMode: Text.Wrap
                font.pixelSize: 13
                lineHeight: 1.3
                color: Theme.textMuted
                text: qsTr("Link it here as usual, then choose Save account file in Settings > Account. The file "
                           + "imports on a server or a Raspberry Pi, which serves the account with no desktop. "
                           + "Saving it retires this copy, so the account runs in one place only.")
            }
            Rectangle {
                Layout.fillWidth: true
                Layout.preferredHeight: 50
                radius: 10
                color: Theme.surfaceMuted
                border.width: accountName.activeFocus ? 2 : 1
                border.color: accountName.activeFocus ? Theme.primary : Theme.border
                TextField {
                    id: accountName
                    anchors.fill: parent
                    leftPadding: 14
                    rightPadding: 14
                    placeholderText: qsTr("Account name, e.g. Work")
                    color: Theme.text
                    font.pixelSize: 15
                    Accessible.name: qsTr("New account profile name")
                    background: Item {}
                    onAccepted: if (text.trim()) {
                        backend.addProfile(text.trim())
                        addAccountDialog.close()
                    }
                }
            }
            RowLayout {
                Layout.alignment: Qt.AlignRight
                spacing: 8
                Button {
                    Layout.preferredWidth: 96
                    Layout.preferredHeight: 44
                    text: qsTr("Cancel")
                    flat: true
                    onClicked: addAccountDialog.close()
                }
                Button {
                    Layout.preferredWidth: 108
                    Layout.preferredHeight: 44
                    text: qsTr("Continue")
                    enabled: Boolean(accountName.text.trim())
                    contentItem: Label {
                        text: parent.text
                        color: parent.enabled ? Theme.primaryText : Theme.textMuted
                        font.pixelSize: 14
                        font.weight: Font.DemiBold
                        horizontalAlignment: Text.AlignHCenter
                        verticalAlignment: Text.AlignVCenter
                    }
                    background: Rectangle {
                        radius: 22
                        color: parent.enabled ? Theme.primary : Theme.surfaceMuted
                    }
                    onClicked: {
                        backend.addProfile(accountName.text.trim())
                        addAccountDialog.close()
                    }
                }
            }
        }
    }
    WhatsAppDialog {
        id: removeAccountDialog
        objectName: "removeAccountDialog"
        property string profile: ""
        readonly property string profileName: String(backend.profileDisplayNames[profile] || profile)
        title: qsTr("Remove %1?").arg(profileName)
        subtitle: qsTr("The account is unlinked from %1 and its messages, media and login are deleted from it. Your WhatsApp account itself is not affected.").arg(Theme.thisDevice)
        acceptText: qsTr("Remove")
        destructive: true
        onAccepted: backend.removeProfile(profile)
    }

    WhatsAppDialog {
        id: renameAccountDialog
        objectName: "renameAccountDialog"
        property string profile: ""
        property string initialName: ""
        title: qsTr("Rename account")
        subtitle: qsTr("This changes only the local label. Your WhatsApp name and account data stay unchanged.")
        preferredWidth: 430
        acceptText: qsTr("Save")
        acceptEnabled: renameAccountName.text.trim() !== ""
        onOpened: {
            renameAccountName.text = initialName
            renameAccountName.forceActiveFocus()
            renameAccountName.selectAll()
        }
        onAccepted: backend.renameProfile(profile, renameAccountName.text)
        DialogTextField {
            id: renameAccountName
            Layout.fillWidth: true
            placeholderText: qsTr("Account display name")
            maximumLength: 64
            onAccepted: if (text.trim()) renameAccountDialog.accept()
        }
    }
    WhatsAppDialog {
        id: pinDialog
        chatScoped: true
        objectName: "pinMessageDialog"
        property string messageId: ""
        property string senderJid: ""
        property string messagePreview: ""
        title: qsTr("Choose how long to pin this message")
        subtitle: qsTr("You can unpin it at any time.")
        acceptText: qsTr("Pin")
        onAccepted: {
            let duration = 7 * 24 * 60 * 60
            if (pinOneDay.checked)
                duration = 24 * 60 * 60
            else if (pinThirtyDays.checked)
                duration = 30 * 24 * 60 * 60
            backend.pinMessage(messageId, senderJid, duration)
        }
        ColumnLayout {
            Layout.fillWidth: true
            spacing: 8
            ButtonGroup { id: pinDurationGroup }
            DialogRadioButton {
                id: pinOneDay
                Layout.fillWidth: true
                text: qsTr("24 hours")
                ButtonGroup.group: pinDurationGroup
            }
            DialogRadioButton {
                id: pinSevenDays
                Layout.fillWidth: true
                text: qsTr("7 days")
                checked: true
                ButtonGroup.group: pinDurationGroup
            }
            DialogRadioButton {
                id: pinThirtyDays
                Layout.fillWidth: true
                text: qsTr("30 days")
                ButtonGroup.group: pinDurationGroup
            }
        }
    }
    WhatsAppDialog {
        id: newListDialog
        objectName: "newListDialog"
        acceptName: "newListCreateAction"
        title: qsTr("New list")
        subtitle: qsTr("Lists group chats together and sync to your other devices.")
        acceptText: qsTr("Create")
        acceptEnabled: newListName.text.trim() !== ""
        onOpened: {
            newListName.text = ""
            newListName.forceActiveFocus()
        }
        onAccepted: backend.createChatLabel(newListName.text.trim())
        DialogTextField {
            id: newListName
            objectName: "newListNameField"
            Layout.fillWidth: true
            placeholderText: qsTr("List name")
            onAccepted: if (newListDialog.acceptEnabled) newListDialog.accept()
        }
    }
    // Muting asks for how long, as WhatsApp's apps do; unmuting is one tap.
    function requestChatMute(muted) {
        if (!backend.selectedChat.jid)
            return
        if (muted)
            muteDialog.open()
        else
            backend.setChatMuted(backend.selectedChat.jid, false)
    }
    WhatsAppDialog {
        id: muteDialog
        // Chats picked in the list name themselves; otherwise it is the open chat.
        property var bulkJids: []
        chatScoped: bulkJids.length === 0
        objectName: "muteNotificationsDialog"
        title: qsTr("Mute message notifications")
        subtitle: qsTr("Other members will not see that you muted this chat. You will still be notified if you are mentioned.")
        acceptText: qsTr("OK")
        onOpened: muteEightHours.checked = true
        onClosed: bulkJids = []
        // Zero is "Always" to the daemon.
        onAccepted: {
            const seconds = muteEightHours.checked ? 8 * 60 * 60 : muteWeek.checked ? 7 * 24 * 60 * 60 : 0
            const targets = bulkJids.length > 0 ? bulkJids : [confirmationChat]
            for (let i = 0; i < targets.length; ++i)
                backend.setChatMuted(targets[i], true, seconds)
            if (bulkJids.length > 0)
                window.endChatSelection()
        }
        ColumnLayout {
            Layout.fillWidth: true
            spacing: 8
            ButtonGroup { id: muteGroup }
            DialogRadioButton {
                id: muteEightHours
                objectName: "muteEightHours"
                Layout.fillWidth: true
                checked: true
                text: qsTr("8 hours")
                ButtonGroup.group: muteGroup
            }
            DialogRadioButton {
                id: muteWeek
                objectName: "muteWeek"
                Layout.fillWidth: true
                text: qsTr("1 week")
                ButtonGroup.group: muteGroup
            }
            DialogRadioButton {
                id: muteAlways
                objectName: "muteAlways"
                Layout.fillWidth: true
                text: qsTr("Always")
                ButtonGroup.group: muteGroup
            }
        }
    }
    WhatsAppDialog {
        id: clearPickedChatDialog
        objectName: "clearPickedChatDialog"
        title: qsTr("Clear this chat?")
        subtitle: qsTr("The messages are removed from %1 and from your other devices. The chat itself stays in the list.").arg(Theme.thisDevice)
        acceptText: qsTr("Clear chat")
        destructive: true
        onAccepted: {
            if (window.selectedChatJids.length === 1)
                backend.clearChat(window.selectedChatJids[0])
            window.endChatSelection()
        }
    }
    WhatsAppDialog {
        id: deleteChatsDialog
        objectName: "deleteChatsDialog"
        readonly property int count: window.selectedChatJids.length
        title: count === 1 ? qsTr("Delete this chat?") : qsTr("Delete %1 chats?").arg(count)
        subtitle: qsTr("The conversation is removed from %1 and from your other devices. This cannot be undone.").arg(Theme.thisDevice)
        acceptText: qsTr("Delete")
        destructive: true
        onAccepted: {
            const chosen = window.selectedChatJids
            for (let i = 0; i < chosen.length; ++i)
                backend.deleteChat(chosen[i])
            window.endChatSelection()
        }
    }
    WhatsAppDialog {
        id: disappearingDialog
        chatScoped: true
        objectName: "disappearingMessagesDialog"
        title: qsTr("Disappearing messages")
        subtitle: qsTr("New messages in this chat disappear after the chosen time. Messages already sent are not affected, and WhatsAppGo still keeps its copies on %1.").arg(Theme.thisDevice)
        // As in WhatsApp's app and on the Web, a tap on a timer applies it:
        // there is no Save.
        showAccept: false
        cancelText: qsTr("Close")
        readonly property int current: Number(backend.selectedChat.disappearing_seconds || 0)
        // The chat's timer is marked on each opening; a timer the app does
        // not offer shows as Off.
        onOpened: {
            const offered = [86400, 604800, 7776000].indexOf(current) >= 0
            for (let i = 0; i < disappearingOptions.count; ++i) {
                const option = disappearingOptions.itemAt(i)
                option.checked = offered ? option.modelData.seconds === current : option.modelData.seconds === 0
            }
        }
        function choose(seconds) {
            if (!visible || !confirmationMatches)
                return
            if (seconds !== current)
                backend.setChatDisappearing(confirmationChat, seconds)
            close()
        }
        ColumnLayout {
            Layout.fillWidth: true
            spacing: 8
            ButtonGroup { id: disappearingGroup }
            Repeater {
                id: disappearingOptions
                // The app's order: shortest first, Off last.
                model: [
                    { seconds: 86400, label: qsTr("24 hours") },
                    { seconds: 604800, label: qsTr("7 days") },
                    { seconds: 7776000, label: qsTr("90 days") },
                    { seconds: 0, label: qsTr("Off") }
                ]
                DialogRadioButton {
                    required property var modelData
                    objectName: "disappearingOption_" + modelData.seconds
                    Layout.fillWidth: true
                    text: modelData.label
                    ButtonGroup.group: disappearingGroup
                    onClicked: disappearingDialog.choose(modelData.seconds)
                }
            }
        }
    }

    WhatsAppDialog {
        id: conversationClearDialog
        chatScoped: true
        objectName: "conversationClearDialog"
        title: qsTr("Clear this chat?")
        subtitle: qsTr("The messages are removed from %1 and from your other devices. The chat itself stays in the list.").arg(Theme.thisDevice)
        acceptText: qsTr("Clear chat")
        destructive: true
        onAccepted: backend.clearChat(confirmationChat)
    }

    WhatsAppDialog {
        id: conversationDeleteDialog
        chatScoped: true
        objectName: "conversationDeleteDialog"
        title: qsTr("Delete this chat?")
        subtitle: qsTr("The conversation is removed from %1 and from your other devices. This cannot be undone.").arg(Theme.thisDevice)
        acceptText: qsTr("Delete")
        destructive: true
        onAccepted: backend.deleteChat(confirmationChat)
    }
    GroupCreationDialog {
        id: newGroupDialog
        client: backend
        onCreated: (jid, title) => {
            window.newChatOpen = false
            backend.openChat(jid, title)
        }
    }
    WhatsAppDialog {
        id: forwardDialog
        // Pairs name their own chat, so they need no open chat behind them.
        chatScoped: messagePairs.length === 0
        objectName: "forwardMessageDialog"
        acceptName: "forwardSendAction"
        property string messageId: ""
        // A batch from the selection bar; the single-message path leaves it
        // empty and uses messageId.
        property var messageIds: []
        // Pairs of {id, chat_jid} from the media browser, where the source chat
        // is not the open one.
        property var messagePairs: []
        property bool photoViewerSource: false
        property string targetJid: ""
        property string targetTitle: ""
        title: qsTr("Forward to")
        // Forwarding needs a destination, so the dialog offers the chat list
        // rather than a free-text field: a mistyped JID would send a private
        // message to the wrong person.
        //
        // Picking a chat only selects it. Sending is a second, explicit press,
        // because a stray click in a filtered list would otherwise put someone
        // else's message in front of the wrong contact with no way back.
        preferredWidth: 440
        acceptText: qsTr("Send")
        acceptEnabled: forwardDialog.targetJid !== ""
        onAccepted: {
            if (forwardDialog.messagePairs.length > 0) {
                for (let i = 0; i < forwardDialog.messagePairs.length; ++i) {
                    const pair = forwardDialog.messagePairs[i]
                    backend.forwardMessageFrom(String(pair.chat_jid), String(pair.id), forwardDialog.targetJid)
                }
            } else if (forwardDialog.messageIds.length > 0) {
                for (let i = 0; i < forwardDialog.messageIds.length; ++i)
                    backend.forwardMessage(forwardDialog.messageIds[i], forwardDialog.targetJid)
            } else {
                backend.forwardMessage(forwardDialog.messageId, forwardDialog.targetJid)
            }
        }
        onClosed: {
            messageIds = []
            messagePairs = []
            if (photoViewerSource && chatMediaViewer.previewActive) chatMediaViewer.forceActiveFocus()
            photoViewerSource = false
        }
        onOpened: {
            forwardFilter.text = ""
            targetJid = ""
            targetTitle = ""
            forwardFilter.forceActiveFocus()
        }
        ColumnLayout {
            Layout.fillWidth: true
            spacing: 8
            DialogTextField {
                id: forwardFilter
                objectName: "forwardChatFilter"
                Layout.fillWidth: true
                search: true
                placeholderText: qsTr("Search chats")
            }
            ListView {
                objectName: "forwardChatList"
                Layout.fillWidth: true
                Layout.preferredWidth: 360
                Layout.preferredHeight: 320
                clip: true
                model: backend.chatListModel
                delegate: ItemDelegate {
                    required property var modelData
                    width: ListView.view ? ListView.view.width : 0
                    // Filtering happens here rather than in a proxy model so the
                    // shared chat model keeps its identity and ordering.
                    readonly property bool matches: forwardFilter.text.trim() === ""
                        || String(modelData.title || "").toLowerCase()
                            .indexOf(forwardFilter.text.trim().toLowerCase()) >= 0
                    visible: matches
                    height: visible ? 48 : 0
                    text: modelData.title || modelData.jid
                    Accessible.name: text
                    highlighted: forwardDialog.targetJid === String(modelData.jid)
                    onClicked: {
                        forwardDialog.targetJid = String(modelData.jid)
                        forwardDialog.targetTitle = text
                    }
                }
            }
            Label {
                objectName: "forwardTargetLabel"
                Layout.fillWidth: true
                elide: Text.ElideRight
                color: Theme.textMuted
                text: forwardDialog.targetJid === ""
                    ? qsTr("Pick a chat, then press Send.")
                    : qsTr("Send to %1").arg(forwardDialog.targetTitle)
                Accessible.name: text
            }
        }
    }
    SenderSheet {
        id: senderSheet
        onMessageRequested: (jid, name) => backend.openChat(jid, name)
        onInfoRequested: (jid, name) => {
            backend.openChat(jid, name)
            Qt.callLater(window.openContactInfo)
        }
        onSaveRequested: (phone, name) => backend.saveContact(phone, name)
    }
    WhatsAppDialog {
        id: editDialog
        chatScoped: true
        objectName: "editMessageDialog"
        property string messageId: ""
        property string ownerProfile: ""
        property string ownerChat: ""
        property bool saving: false
        property int saveSerial: 0
        property string saveError: ""
        title: qsTr("Edit message")
        subtitle: saveError
        closeOnAccept: false
        acceptText: saving ? qsTr("Saving…") : qsTr("Save")
        acceptEnabled: !saving && editField.text.trim() !== "" && ownerProfile === backend.profile && ownerChat === String(backend.selectedChat.jid || "")
        onOpened: {
            ++saveSerial
            saving = false
            saveError = ""
            ownerProfile = backend.profile
            ownerChat = String(backend.selectedChat.jid || "")
            editField.forceActiveFocus()
            // Typing goes after the words, not before them.
            editField.cursorPosition = editField.length
        }
        onAccepted: {
            if (settingsPane.replaceEmoticons) editedText.convertEmoticons(true)
            saving = true
            saveError = ""
            backend.editMessage(messageId, editField.text, String(++saveSerial))
        }
        Connections {
            target: backend
            function onMessageEditFinished(token, profile, chat, messageId, success, error) {
                if (!editDialog.visible || token !== String(editDialog.saveSerial)
                    || profile !== editDialog.ownerProfile || chat !== editDialog.ownerChat
                    || messageId !== editDialog.messageId) return
                editDialog.saving = false
                if (success) editDialog.close()
                else {
                    editDialog.saveError = error || qsTr("Could not save this edit. Please try again.")
                    editField.forceActiveFocus()
                }
            }
        }
        Rectangle {
            Layout.fillWidth: true
            Layout.preferredHeight: Math.min(240, Math.max(100, editField.contentHeight + 24))
            radius: 8
            color: Theme.surfaceMuted
            ScrollView {
                anchors.fill: parent
                anchors.margins: 6
                clip: true
                contentWidth: availableWidth
                ScrollBar.horizontal.policy: ScrollBar.AlwaysOff
                ScrollBar.vertical: OverlayScrollBar {}
            TextArea {
                id: editField
                readOnly: editDialog.saving
                padding: 8
                background: null
                color: Theme.text
                font.pixelSize: 14
                wrapMode: TextEdit.Wrap
                selectByMouse: true
                textFormat: TextEdit.PlainText
                ComposerText {
                    id: editedText
                    editor: editField
                    spellChecking: settingsPane.spellChecking && editDialog.opened
                    spellLanguage: settingsPane.spellLanguage
                }
                // Built on first use: a menu per text box added hundreds of objects to the start.
                Loader { id: editMessageMenu; active: false; function showAt(position, x, y) { active = true; item.showAt(position, x, y) }
                    sourceComponent: ComposerEditMenu { editor: editField; formatter: editedText } }
                MouseArea {
                    anchors.fill: parent
                    acceptedButtons: Qt.RightButton
                    onPressed: mouse => editMessageMenu.showAt(editField.positionAt(mouse.x, mouse.y), mouse.x, mouse.y)
                }
                Keys.onPressed: event => {
                    if (event.key === Qt.Key_Menu || (event.key === Qt.Key_F10 && event.modifiers & Qt.ShiftModifier)) {
                        editMessageMenu.showAt(editField.cursorPosition, editField.cursorRectangle.x, editField.cursorRectangle.y + editField.cursorRectangle.height)
                        event.accepted = true
                    }
                }
                Accessible.name: qsTr("Edited message")
            }
            }
        }
    }
    // WhatsApp's "Delete message?": its choices stacked at the right, "for
    // everyone" only when every message is one's own and still there.
    component DeleteChoice: AbstractButton {
        id: choice
        Layout.alignment: Qt.AlignRight
        implicitWidth: choiceLabel.implicitWidth + 36
        // A phone's are plain green words, as in WhatsApp's app.
        implicitHeight: window.touchFirst ? 48 : 38
        Accessible.name: text
        background: Rectangle {
            radius: 19
            color: choice.hovered || choice.visualFocus ? Theme.hoverRow : "transparent"
            border.width: window.touchFirst ? 0 : 1
            border.color: Theme.border
        }
        contentItem: Label {
            id: choiceLabel
            text: choice.text
            color: Theme.primary
            font.pixelSize: window.touchFirst ? 16 : 14
            font.weight: Font.Medium
            horizontalAlignment: Text.AlignHCenter
            verticalAlignment: Text.AlignVCenter
        }
    }
    WhatsAppDialog {
        id: deleteDialog
        chatScoped: true
        objectName: "deleteMessageDialog"
        // Each is { id, sender_jid, from_me, revoked, fresh }, from the menu or the selection.
        property var messages: []
        readonly property bool everyoneAllowed: messages.length > 0 && messages.every(m => m.from_me && !m.revoked && m.fresh)
        title: messages.length > 1 ? qsTr("Delete %1 messages?").arg(messages.length) : qsTr("Delete message?")
        showAccept: false
        showCancel: false
        function deleteAll(forEveryone) {
            if (!visible || !confirmationMatches || (forEveryone && !everyoneAllowed))
                return
            const chosen = messages
            close()
            chosen.forEach(m => forEveryone ? backend.deleteMessage(m.id, m.sender_jid) : backend.deleteMessageForMe(m.id))
        }
        ColumnLayout {
            Layout.fillWidth: true
            // A layout of buttons that do not stretch is no wider than they
            // are, and the dialog's body with it; then "right" is the body's
            // right, not the dialog's.
            Layout.maximumWidth: Number.POSITIVE_INFINITY
            Layout.alignment: Qt.AlignRight
            Layout.bottomMargin: 20
            spacing: 8
            DeleteChoice {
                objectName: "deleteForEveryoneButton"
                visible: deleteDialog.everyoneAllowed
                text: qsTr("Delete for everyone")
                onClicked: deleteDialog.deleteAll(true)
            }
            DeleteChoice {
                objectName: "deleteForMeButton"
                text: qsTr("Delete for me")
                onClicked: deleteDialog.deleteAll(false)
            }
            DeleteChoice {
                objectName: "deleteCancelButton"
                text: qsTr("Cancel")
                onClicked: deleteDialog.reject()
            }
        }
    }

    // Dropping a file onto the conversation attaches it, as WhatsApp Web does.
    // A drop never sends on its own: sending is irreversible and a stray drag
    // over the window should not put a file in front of a contact, so the drop
    // opens a confirmation with the file list and a caption.
    DropArea {
        id: fileDropArea
        objectName: "fileDropArea"
        anchors.fill: parent
        // Nothing can be sent to a channel but a text post, nor to a group
        // where only admins send.
        enabled: Boolean(backend.selectedChat.jid) && !window.selectedIsChannel && !window.groupAdminsOnly

        onEntered: drag => {
            if (!drag.hasUrls) {
                drag.accepted = false
                return
            }
            drag.accepted = true
        }

        onDropped: drop => {
            const accepted = []
            for (let i = 0; i < drop.urls.length; ++i) {
                const url = String(drop.urls[i])
                // Only real files: a dragged link or a directory has nothing to
                // upload, and the daemon would reject it later and less clearly.
                if (url.startsWith("file://"))
                    accepted.push(url)
            }
            if (accepted.length === 0) {
                drop.accepted = false
                return
            }
            drop.acceptProposedAction()
            dropSendDialog.files = accepted
            dropSendDialog.open()
        }
    }

    Rectangle {
        objectName: "fileDropOverlay"
        anchors.fill: parent
        z: 100
        visible: fileDropArea.containsDrag
        color: Theme.surface
        opacity: 0.92

        ColumnLayout {
            anchors.centerIn: parent
            spacing: 10
            TintedIcon {
                Layout.alignment: Qt.AlignHCenter
                width: 48
                height: 48
                source: Qt.resolvedUrl("icons/attach.svg")
                tint: Theme.primary
            }
            Label {
                Layout.alignment: Qt.AlignHCenter
                text: qsTr("Drop to attach")
                color: Theme.text
                font.pixelSize: 19
                font.weight: Font.Medium
            }
            Label {
                Layout.alignment: Qt.AlignHCenter
                text: qsTr("Sending to %1").arg(window.friendlyTitle(backend.selectedChat.title, backend.selectedChat.jid))
                color: Theme.textMuted
                font.pixelSize: 13
            }
        }
    }

    // The send preview is built rather than borrowed from Kirigami: a stock
    // dialog puts a raw path and mnemonic-underlined buttons in front of the
    // user, which reads nothing like the rest of the app.
    Popup {
        id: dropSendDialog
        objectName: "dropSendDialog"
        property var files: []
        readonly property string firstFile: files.length > 0 ? String(files[0]) : ""
        readonly property string firstPath: Theme.localPath(firstFile)
        readonly property bool firstIsImage: /\.(png|jpe?g|gif|webp|bmp)$/i.test(firstPath)

        function fileName(url) {
            const path = Theme.localPath(url)
            const at = path.lastIndexOf("/")
            return at >= 0 ? path.substring(at + 1) : path
        }

        parent: Overlay.overlay
        anchors.centerIn: Overlay.overlay
        modal: true
        focus: true
        padding: 0
        width: Math.min(window.width - 80, 560)
        closePolicy: Popup.CloseOnEscape | Popup.CloseOnPressOutside
        onOpened: dropCaption.text = ""
        onClosed: files = []

        Overlay.modal: Rectangle { color: Theme.dark ? "#B3000000" : "#99000000" }

        background: Rectangle {
            radius: 12
            color: Theme.surface
            border.color: Theme.border
            border.width: 1
        }

        contentItem: ColumnLayout {
            spacing: 0

            RowLayout {
                Layout.fillWidth: true
                Layout.margins: 12
                spacing: 10
                ThemedToolButton {
                    objectName: "dropCancelButton"
                    Layout.preferredWidth: 36
                    Layout.preferredHeight: 36
                    iconSource: Qt.resolvedUrl("icons/close.svg")
                    iconSize: 18
                    Accessible.name: qsTr("Cancel")
                    onClicked: dropSendDialog.close()
                    background: Rectangle { radius: 18; color: parent.hovered ? Theme.hoverRow : "transparent" }
                }
                Label {
                    Layout.fillWidth: true
                    text: dropSendDialog.files.length === 1
                        ? qsTr("Send to %1").arg(window.friendlyTitle(backend.selectedChat.title, backend.selectedChat.jid))
                        : qsTr("Send %1 files to %2").arg(dropSendDialog.files.length)
                            .arg(window.friendlyTitle(backend.selectedChat.title, backend.selectedChat.jid))
                    color: Theme.text
                    font.pixelSize: 16
                    font.weight: Font.Medium
                    elide: Text.ElideRight
                }
            }

            // One file gets a preview the way WhatsApp Web shows it; several are
            // listed by name, because a wall of thumbnails would not fit.
            Rectangle {
                Layout.fillWidth: true
                Layout.leftMargin: 16
                Layout.rightMargin: 16
                Layout.preferredHeight: dropSendDialog.files.length === 1 ? 240 : Math.min(240, 28 + dropSendDialog.files.length * 26)
                radius: 10
                color: Theme.surfaceMuted

                Image {
                    anchors.fill: parent
                    anchors.margins: 8
                    visible: dropSendDialog.files.length === 1 && dropSendDialog.firstIsImage
                    fillMode: Image.PreserveAspectFit
                    asynchronous: true
                    source: visible ? dropSendDialog.firstFile : ""
                }

                ColumnLayout {
                    anchors.centerIn: parent
                    spacing: 8
                    visible: dropSendDialog.files.length === 1 && !dropSendDialog.firstIsImage
                    TintedIcon {
                        Layout.alignment: Qt.AlignHCenter
                        width: 44
                        height: 44
                        source: Qt.resolvedUrl("icons/document.svg")
                        tint: Theme.icon
                    }
                    Label {
                        Layout.alignment: Qt.AlignHCenter
                        Layout.maximumWidth: dropSendDialog.width - 80
                        text: dropSendDialog.fileName(dropSendDialog.firstFile)
                        color: Theme.text
                        font.pixelSize: 15
                        elide: Text.ElideMiddle
                    }
                }

                ColumnLayout {
                    anchors.fill: parent
                    anchors.margins: 14
                    spacing: 4
                    visible: dropSendDialog.files.length > 1
                    Repeater {
                        model: dropSendDialog.files
                        RowLayout {
                            required property var modelData
                            spacing: 8
                            TintedIcon {
                                Layout.preferredWidth: 16
                                Layout.preferredHeight: 16
                                source: Qt.resolvedUrl("icons/document.svg")
                                tint: Theme.icon
                            }
                            Label {
                                Layout.fillWidth: true
                                text: dropSendDialog.fileName(modelData)
                                color: Theme.text
                                font.pixelSize: 13
                                elide: Text.ElideMiddle
                            }
                        }
                    }
                    Item { Layout.fillHeight: true }
                }
            }

            RowLayout {
                Layout.fillWidth: true
                Layout.margins: 16
                spacing: 12

                Rectangle {
                    Layout.fillWidth: true
                    Layout.preferredHeight: 44
                    // A caption belongs to one file. WhatsApp asks per item when
                    // there are several, and this dialog does not, so it offers
                    // none rather than one that would apply to the wrong thing.
                    visible: dropSendDialog.files.length === 1
                    radius: 22
                    color: Theme.surfaceMuted
                    TextArea {
                        id: dropCaption
                        objectName: "dropCaptionField"
                        clip: true
                        anchors.fill: parent
                        anchors.leftMargin: 16
                        anchors.rightMargin: 16
                        background: null
                        color: Theme.text
                        placeholderText: qsTr("Add a caption")
                        Accessible.name: placeholderText
                        textFormat: TextEdit.PlainText
                        selectByMouse: true
                        ComposerText {
                            id: dropCaptionFormatter
                            editor: dropCaption
                            spellChecking: settingsPane.spellChecking && dropSendDialog.opened
                            spellLanguage: settingsPane.spellLanguage
                        }
                        // Built on first use: a menu per text box added hundreds of objects to the start.
                        Loader { id: dropCaptionMenu; active: false; function showAt(position, x, y) { active = true; item.showAt(position, x, y) }
                            sourceComponent: ComposerEditMenu { editor: dropCaption; formatter: dropCaptionFormatter } }
                        MouseArea {
                            anchors.fill: parent
                            acceptedButtons: Qt.RightButton
                            onPressed: mouse => dropCaptionMenu.showAt(dropCaption.positionAt(mouse.x, mouse.y), mouse.x, mouse.y)
                        }
                        Keys.onPressed: event => {
                            if (event.key === Qt.Key_Menu || (event.key === Qt.Key_F10 && event.modifiers & Qt.ShiftModifier)) {
                                dropCaptionMenu.showAt(dropCaption.cursorPosition, dropCaption.cursorRectangle.x, dropCaption.cursorRectangle.y + dropCaption.cursorRectangle.height)
                                event.accepted = true
                            } else if (event.key === Qt.Key_Return || event.key === Qt.Key_Enter) {
                                event.accepted = true
                                dropSendDialog.sendNow()
                            }
                        }
                    }
                }
                Item { Layout.fillWidth: dropSendDialog.files.length !== 1 }

                ThemedToolButton {
                    objectName: "dropSendAction"
                    Layout.preferredWidth: 48
                    Layout.preferredHeight: 48
                    enabled: dropSendDialog.files.length > 0
                    iconSource: Qt.resolvedUrl("icons/send.svg")
                    iconSize: 20
                    iconTint: Theme.primaryText
                    Accessible.name: qsTr("Send")
                    onClicked: dropSendDialog.sendNow()
                    background: Rectangle { radius: 24; color: parent.enabled ? Theme.primary : Theme.textMuted }
                    ToolTip.visible: hovered
                    ToolTip.text: Accessible.name
                }
            }
        }

        function sendNow() {
            const caption = dropSendDialog.files.length === 1 ? dropCaption.text : ""
            for (let i = 0; i < dropSendDialog.files.length; ++i)
                window.sendAttachment(dropSendDialog.files[i], i === 0 ? caption : "")
            dropSendDialog.close()
            Qt.callLater(window.focusComposer)
        }
    }
}
