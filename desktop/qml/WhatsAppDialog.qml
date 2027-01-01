import QtQuick
import QtQuick.Controls
import QtQuick.Layouts
import org.whatsappgo

// The application's own modal, replacing Kirigami's platform dialogs: a centred
// card on a dimmed page, with the title, the body and the actions stacked the
// way WhatsApp Web stacks them.
Popup {
    id: root

    property string title
    property string subtitle
    property string acceptText: qsTr("OK")
    property string cancelText: qsTr("Cancel")
    property bool showAccept: true
    property bool showCancel: true
    // WhatsApp Web's larger dialogs have a larger, regular-weight title.
    property int titlePixelSize: 17
    property int titleWeight: Font.Medium
    property color cancelColour: textButtons ? Theme.primary : Theme.text
    property bool acceptEnabled: true
    property bool closeOnAccept: true
    // Opt-in ownership for operations whose target is the selected chat.
    property bool chatScoped: false
    property string confirmationChat: ""
    property string confirmationProfile: ""
    readonly property bool confirmationMatches: !chatScoped ||
        (confirmationChat !== "" && confirmationChat === String(backend.selectedChat.jid || "")
         && confirmationProfile === backend.profile)
    onAboutToShow: {
        if (chatScoped) {
            confirmationChat = String(backend.selectedChat.jid || "")
            confirmationProfile = backend.profile
        }
    }
    onConfirmationMatchesChanged: if (visible && !confirmationMatches) close()
    // A dialog opened from a menu lost the focus to the menu closing behind
    // it. Without it Android's Back missed the dialog and left the app.
    Connections {
        target: root
        function onOpened() {
            Qt.callLater(() => { if (root.visible && !root.activeFocus) root.forceActiveFocus() })
        }
    }
    // Named so a caller's own tests and accessibility tooling can address the
    // confirming action by what it does, not by its place in the dialog.
    property string acceptName: "dialogAcceptButton"
    // A destructive confirmation puts its weight on the red action, the way
    // WhatsApp Web does for leaving, clearing and deleting.
    property bool destructive: false
    // WhatsApp's Android app has both actions as plain coloured words.
    readonly property bool textButtons: Theme.androidPalette
    property int preferredWidth: 420
    property int preferredHeight: 0

    default property alias dialogContent: bodyColumn.data

    signal accepted()
    signal rejected()

    parent: Overlay.overlay
    anchors.centerIn: Overlay.overlay
    width: parent ? Math.min(parent.width - 80, preferredWidth) : preferredWidth
    height: preferredHeight > 0
        ? (parent ? Math.min(parent.height - 80, preferredHeight) : preferredHeight)
        : implicitHeight
    modal: true
    focus: true
    padding: 0
    closePolicy: Popup.CloseOnEscape | Popup.CloseOnPressOutside

    function accept() {
        if (!visible || !acceptEnabled || !confirmationMatches) return
        root.accepted()
        if (closeOnAccept) root.close()
    }

    function reject() {
        root.rejected()
        root.close()
    }

    Overlay.modal: Rectangle { color: Theme.dark ? "#B3000000" : "#99000000" }

    background: Rectangle {
        radius: 12
        color: Theme.surface
        border.color: Theme.border
        border.width: 1
    }

    contentItem: ColumnLayout {
        id: dialogContent
        spacing: 0

        // Ctrl+Enter confirms what is being written, as it sends from the
        // message box: in a field of several lines, where Enter only starts a
        // new one. A one-line field answers Enter itself, and a destructive
        // confirmation waits for its button.
        Keys.onPressed: event => {
            if ((event.key === Qt.Key_Return || event.key === Qt.Key_Enter)
                    && (event.modifiers & (Qt.ControlModifier | Qt.MetaModifier))
                    && dialogContent.Window.activeFocusItem instanceof TextEdit && !root.destructive) {
                root.accept()
                event.accepted = true
            }
        }

        Label {
            objectName: "dialogTitle"
            Layout.fillWidth: true
            Layout.leftMargin: 24
            Layout.rightMargin: 24
            Layout.topMargin: 22
            visible: root.title !== ""
            text: root.title
            color: Theme.text
            font.pixelSize: root.titlePixelSize
            font.weight: root.titleWeight
            wrapMode: Text.Wrap
        }

        Label {
            objectName: "dialogSubtitle"
            Layout.fillWidth: true
            Layout.leftMargin: 24
            Layout.rightMargin: 24
            Layout.topMargin: root.title !== "" ? 8 : 22
            visible: root.subtitle !== ""
            text: root.subtitle
            color: Theme.textMuted
            font.pixelSize: 14
            wrapMode: Text.Wrap
        }

        // Bodyless confirmations collapse to nothing rather than leaving a gap
        // between the subtitle and the actions.
        ColumnLayout {
            id: bodyColumn
            objectName: "dialogBody"
            Layout.fillWidth: true
            Layout.fillHeight: root.preferredHeight > 0
            Layout.leftMargin: 24
            Layout.rightMargin: 24
            Layout.topMargin: children.length > 0 ? 16 : 0
            spacing: 12
        }

        RowLayout {
            Layout.fillWidth: true
            Layout.margins: 20
            spacing: 8
            visible: root.showAccept || root.showCancel

            Item { Layout.fillWidth: true }

            AbstractButton {
                id: cancelButton
                objectName: "dialogCancelButton"
                visible: root.showCancel
                implicitWidth: cancelLabel.implicitWidth + 36
                implicitHeight: 38
                Accessible.name: root.cancelText
                onClicked: root.reject()
                background: Rectangle {
                    radius: 19
                    color: cancelButton.hovered || cancelButton.down ? Theme.hoverRow : "transparent"
                }
                contentItem: Label {
                    id: cancelLabel
                    text: root.cancelText
                    color: root.cancelColour
                    font.pixelSize: 14
                    font.weight: Font.Medium
                    horizontalAlignment: Text.AlignHCenter
                    verticalAlignment: Text.AlignVCenter
                }
            }

            AbstractButton {
                id: acceptButton
                objectName: root.acceptName
                visible: root.showAccept
                enabled: root.acceptEnabled
                implicitWidth: acceptLabel.implicitWidth + 40
                implicitHeight: 38
                Accessible.name: root.acceptText
                onClicked: root.accept()
                background: Rectangle {
                    radius: 19
                    color: root.textButtons
                        ? (acceptButton.hovered || acceptButton.down ? Theme.hoverRow : "transparent")
                        : !acceptButton.enabled
                        ? Theme.surfaceMuted
                        : root.destructive
                            ? (acceptButton.hovered ? Qt.darker(Theme.danger, 1.1) : Theme.danger)
                            : (acceptButton.hovered ? Qt.darker(Theme.primary, 1.1) : Theme.primary)
                }
                contentItem: Label {
                    id: acceptLabel
                    text: root.acceptText
                    color: !acceptButton.enabled ? Theme.textMuted
                        : !root.textButtons ? Theme.primaryText
                        : root.destructive ? Theme.danger : Theme.primary
                    font.pixelSize: 14
                    font.weight: Font.Medium
                    horizontalAlignment: Text.AlignHCenter
                    verticalAlignment: Text.AlignVCenter
                }
            }
        }
    }
}
