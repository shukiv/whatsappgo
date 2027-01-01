import QtQuick
import QtQuick.Controls
import QtQuick.Layouts
import QtQuick.Window

ThemedToolButton {
    id: root
    property var profiles: []
    property string currentProfile: "default"
    property var displayNames: ({})
    property var unreadCounts: ({})
    property Item popupParent
    // The menu is clamped inside whatever it is parented to. A caller that does
    // not name a surface still gets the window's own, so the menu cannot open
    // past the edge of the window as it did on the pairing page.
    readonly property Item menuSurface: popupParent
        || (Window.window ? Window.window.contentItem : null)
    // Lets a caller drop its tooltip while the menu is up: a tooltip left on
    // screen covers the menu the reader just opened.
    readonly property bool menuOpen: accountMenu.visible
    signal switchRequested(string profile)
    signal removeRequested(string profile)
    signal renameRequested(string profile)

    // The open account's WhatsApp name or number, for when nobody has named
    // it here; otherwise the first account reads as "default".
    property string currentAccountName: ""

    function displayName(profile) {
        const saved = String(displayNames[profile] || "")
        if (saved)
            return saved
        if (profile === currentProfile && currentAccountName)
            return currentAccountName
        return String(profile)
    }

    readonly property int totalUnread: {
        let total = 0
        for (let i = 0; i < profiles.length; ++i)
            total += Number(unreadCounts[profiles[i]] || 0)
        return total
    }

    width: 44
    height: 44
    iconSource: Qt.resolvedUrl("icons/user.svg")
    iconSize: 20
    Accessible.name: qsTr("Switch account. Current account: %1").arg(displayName(currentProfile))
    Accessible.description: totalUnread > 0
        ? (totalUnread === 1 ? qsTr("1 unread message across all accounts")
           : qsTr("%1 unread messages across all accounts").arg(totalUnread))
        : qsTr("No unread messages")
    onClicked: accountMenu.toggleUnder(root)

    contentItem: Item {
        TintedIcon {
            objectName: "accountSwitcherIcon"
            anchors.centerIn: parent
            width: 20
            height: 20
            source: root.iconSource
            tint: Theme.icon
        }

        Rectangle {
            id: unreadBadge
            parent: root
            objectName: "accountSwitcherUnreadBadge"
            visible: root.totalUnread > 0
            anchors.top: parent.top
            anchors.right: parent.right
            // Leave the profile's head clear even when the count reads 99+.
            anchors.topMargin: -6
            anchors.rightMargin: -2
            width: root.totalUnread > 99 ? 26 : 19
            height: 19
            radius: height / 2
            color: Theme.primary
            border.color: Theme.surface
            border.width: 2

            Label {
                anchors.centerIn: parent
                text: root.totalUnread > 99 ? "99+" : root.totalUnread
                color: Theme.primaryText
                font.pixelSize: 10
                font.weight: Font.Bold
            }
        }
    }

    background: Rectangle {
        radius: width / 2
        color: root.down ? Theme.pressedRow : root.hovered || root.activeFocus ? Theme.hoverRow : "transparent"
        border.color: root.activeFocus ? Theme.primary : "transparent"
        border.width: root.activeFocus ? 2 : 0
    }

    WhatsAppMenuPopup {
        id: accountMenu
        objectName: "accountSwitcherMenu"
        parent: root.menuSurface || root
        width: 244
        anchorItem: root

        Item {
            width: parent.width
            height: 34
            Label {
                anchors.left: parent.left
                anchors.leftMargin: 12
                anchors.verticalCenter: parent.verticalCenter
                text: qsTr("Accounts")
                color: Theme.textMuted
                font.pixelSize: 12
                font.weight: Font.DemiBold
            }
        }

        // The popup takes focus when it opens, and focus lands on the first
        // item in it. That drew the ring around whichever account happened to
        // be first, which reads as "this is the one you are on" and contradicts
        // the tick beside the account actually in use. Start on the current
        // one, which is also where a keyboard reader expects to be.
        onOpened: Qt.callLater(() => {
            // A finger has no use for the keyboard ring; the tick marks the account in use.
            if (Qt.platform.os === "android" || Qt.platform.os === "ios")
                return
            for (let i = 0; i < accountItems.count; ++i) {
                const item = accountItems.itemAt(i)
                if (item && item.checked) {
                    item.forceActiveFocus(Qt.TabFocusReason)
                    return
                }
            }
        })

        Repeater {
            id: accountItems
            model: root.profiles
            WhatsAppMenuItem {
                required property string modelData
                objectName: "accountSwitcherMenuItem"
                text: root.displayName(modelData)
                trailingText: Number(root.unreadCounts[modelData] || 0) > 0
                    ? String(root.unreadCounts[modelData])
                    : ""
                iconSource: Qt.resolvedUrl("icons/user.svg")
                actionIconSource: Qt.resolvedUrl("icons/edit.svg")
                actionAccessibleName: qsTr("Rename %1").arg(root.displayName(modelData))
                actionObjectName: "accountRenameButton"
                // The first account holds the shared application data, so it has
                // nothing to remove; an account is also never the last one left.
                secondaryActionIconSource: backend.profileRemovable(modelData)
                    ? Qt.resolvedUrl("icons/delete.svg") : ""
                secondaryActionAccessibleName: qsTr("Remove %1").arg(root.displayName(modelData))
                secondaryActionObjectName: "accountRemoveButton"
                checkable: true
                checked: modelData === root.currentProfile
                onActionTriggered: {
                    accountMenu.close()
                    root.renameRequested(modelData)
                }
                onSecondaryActionTriggered: {
                    accountMenu.close()
                    root.removeRequested(modelData)
                }
                onClicked: {
                    accountMenu.close()
                    root.switchRequested(modelData)
                }
            }
        }
    }
}
