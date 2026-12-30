import QtQuick
import QtQuick.Controls
import QtQuick.Layouts
import org.whatsappgo

Rectangle {
    id: root

    property var chats: []
    // The phone's address book, A to Z. Until it arrives, or with a daemon
    // that cannot read it, the chats are offered instead.
    property var contacts: []
    property string ownJid: ""
    // This account's number as WhatsApp writes it ("+57 311 2522689").
    property string ownPhone: ""
    // Its LID, which picks the default picture's colour as on Web.
    property string ownLid: ""
    // Pictures fetched while the pane is open, by address: the list itself
    // is not replaced for each one, which would scroll it back to the top.
    property var fetchedAvatars: ({})
    function noteAvatar(jid, path) {
        if (!jid || !path || root.fetchedAvatars[jid] === path)
            return
        const next = Object.assign({}, root.fetchedAvatars)
        next[jid] = path
        root.fetchedAvatars = next
    }
    readonly property bool addressBookMode: contacts.length > 0
    // The phone-number entry, opened by the dial pad or by New contact.
    property bool phoneEntryOpen: false
    readonly property string ownNumber: {
        if (root.ownPhone)
            return root.ownPhone
        const user = String(root.ownJid || "").split(/[:@]/)[0]
        return user ? "+" + user : ""
    }
    signal closeRequested()
    signal chatSelected(string jid, string title)
    signal phoneRequested(string phone)
    signal groupRequested()
    signal joinRequested()
    signal communityRequested()
    signal unavailableRequested(string feature)
    // A contact's picture is fetched once its row is shown without one.
    signal avatarRequested(string jid)

    readonly property var filteredChats: {
        const source = root.addressBookMode ? root.contacts : root.chats
        const needle = searchField.text.trim().toLowerCase()
        if (!needle)
            return source
        const result = []
        for (let i = 0; i < source.length; ++i) {
            const chat = source[i]
            const haystack = [chat.name, chat.title, chat.phone, chat.jid].map(part => String(part || "")).join(" ").toLowerCase()
            if (haystack.indexOf(needle) >= 0)
                result.push(chat)
        }
        return result
    }

    function displayTitle(chat) {
        if (chat.name)
            return String(chat.name)
        const jid = String(chat.jid || "")
        const local = jid.indexOf("@") >= 0 ? jid.slice(0, jid.indexOf("@")) : jid
        const title = String(chat.title || "")
        if (title && title !== local && title !== jid)
            return title
        if (jid.endsWith("@s.whatsapp.net"))
            return "+" + local
        return jid.endsWith("@g.us") ? qsTr("Group") : qsTr("Contact · %1").arg(local.slice(-4))
    }

    // The first letter a contact is filed under; "#" for a digit or a sign.
    function sectionLetter(chat) {
        const first = Array.from(String(chat && chat.name || "").trim())[0] || ""
        const upper = first.toUpperCase()
        return upper !== first.toLowerCase() ? upper : "#"
    }

    // Web focuses the search as the pane opens and starts it empty.
    onVisibleChanged: if (visible) {
        searchField.text = ""
        root.phoneEntryOpen = false
        searchField.forceActiveFocus()
        Qt.callLater(contactsList.positionViewAtBeginning)
    }


    color: Theme.surface
    border.color: Theme.border

    ColumnLayout {
        anchors.fill: parent
        spacing: 0

        Rectangle {
            Layout.fillWidth: true
            Layout.preferredHeight: 64
            color: Theme.surface

            RowLayout {
                anchors.fill: parent
                anchors.leftMargin: 12
                anchors.rightMargin: 12
                spacing: 8

                ThemedToolButton {
                    Layout.preferredWidth: 48
                    Layout.preferredHeight: 48
                    iconSource: "back.svg"
                    iconSize: 22
                    Accessible.name: qsTr("Back to chats")
                    onClicked: root.closeRequested()
                    background: Rectangle {
                        radius: 24
                        color: parent.down ? Theme.pressedRow : parent.hovered || parent.activeFocus ? Theme.hoverRow : "transparent"
                        border.width: parent.activeFocus ? 2 : 0
                        border.color: Theme.primary
                    }
                }

                Label {
                    Layout.fillWidth: true
                    text: qsTr("New chat")
                    color: Theme.text
                    font.pixelSize: 16
                    font.weight: Font.Medium
                }

                // Web's dial pad: a chat with a number nobody saved.
                ThemedToolButton {
                    objectName: "newChatDialPadButton"
                    Layout.preferredWidth: 40
                    Layout.preferredHeight: 40
                    iconSource: "dialpad.svg"
                    iconSize: 24
                    Accessible.name: qsTr("Phone number")
                    ToolTip.visible: hovered
                    ToolTip.text: Accessible.name
                    onClicked: {
                        root.phoneEntryOpen = true
                        contactsList.positionViewAtBeginning()
                    }
                    background: Rectangle {
                        radius: width / 2
                        color: parent.down ? Theme.pressedRow : parent.hovered || parent.activeFocus ? Theme.hoverRow : "transparent"
                        border.width: parent.activeFocus ? 2 : 0
                        border.color: Theme.primary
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

        // Web: the search box sits right under the header, 27 px above the
        // first action's circle.
        Rectangle {
            objectName: "newChatSearchRow"
            Layout.fillWidth: true
            Layout.preferredHeight: 56
            color: Theme.surface

            Rectangle {
                anchors.fill: parent
                anchors.leftMargin: 12
                anchors.rightMargin: 12
                anchors.bottomMargin: 8
                radius: height / 2
                color: Theme.surfaceMuted
                border.width: searchField.activeFocus ? 2 : 0
                border.color: Theme.primary

                TintedIcon {
                    anchors.left: parent.left
                    anchors.leftMargin: 16
                    anchors.verticalCenter: parent.verticalCenter
                    width: 20
                    height: 20
                    source: Qt.resolvedUrl("icons/search.svg")
                    tint: Theme.icon
                }

                TextField {
                    id: searchField
                    objectName: "newChatSearchField"
                    anchors.fill: parent
                    leftPadding: 48
                    rightPadding: 14
                    placeholderText: qsTr("Search name, number or username")
                    color: Theme.text
                    font.pixelSize: 14
                    Accessible.name: qsTr("Search contacts")
                    background: Item {}
                    Keys.onEscapePressed: root.closeRequested()
                }
            }
        }

        ListView {
            id: contactsList
            objectName: "newChatContactList"
            Layout.fillWidth: true
            Layout.fillHeight: true
            model: root.filteredChats
            clip: true
            reuseItems: true
            boundsBehavior: Flickable.StopAtBounds
            ScrollBar.vertical: OverlayScrollBar {}

            header: Column {
                width: contactsList.width
                // A ListView keeps its first contact in place when the header
                // grows, as it does when the address book adds the self row
                // after the pane opened: that half hid New group.
                onHeightChanged: if (root.visible && !contactsList.moving) Qt.callLater(contactsList.positionViewAtBeginning)

                Item {
                    width: parent.width
                    height: 5
                }

                Repeater {
                    model: [
                        { title: qsTr("New group"), icon: "group-add.svg", action: "group" },
                        { title: qsTr("New contact"), icon: "user-add.svg", action: "contact" },
                        { title: qsTr("New community"), icon: "communities.svg", action: "community" },
                        { title: qsTr("Join group with link"), icon: "link.svg", action: "join" }
                    ]

                    ItemDelegate {
                        required property var modelData
                        objectName: "newChatAction_" + modelData.action
                        width: contactsList.width
                        height: 64
                        leftPadding: 16
                        rightPadding: 16
                        hoverEnabled: true
                        background: Rectangle {
                            color: parent.down ? Theme.pressedRow : parent.hovered || parent.activeFocus ? Theme.hoverRow : Theme.surface
                            border.width: parent.activeFocus ? 2 : 0
                            border.color: Theme.primary
                        }
                        // Web: a 49 px green circle, its text at x+87.
                        contentItem: RowLayout {
                            spacing: 22
                            Rectangle {
                                Layout.preferredWidth: 49
                                Layout.preferredHeight: 49
                                radius: width / 2
                                color: Theme.primary
                                TintedIcon {
                                    anchors.centerIn: parent
                                    width: 29
                                    height: 29
                                    source: modelData.icon
                                    tint: Theme.primaryText
                                }
                            }
                            Label {
                                Layout.fillWidth: true
                                text: modelData.title
                                color: Theme.text
                                font.pixelSize: 16
                            }
                        }
                        Accessible.name: modelData.title
                        onClicked: {
                            if (modelData.action === "contact") {
                                root.phoneEntryOpen = true
                            } else if (modelData.action === "group") {
                                root.groupRequested()
                            } else if (modelData.action === "join") {
                                root.joinRequested()
                            } else if (modelData.action === "community") {
                                forceActiveFocus(Qt.MouseFocusReason)
                                root.communityRequested()
                            } else {
                                root.unavailableRequested(modelData.title)
                            }
                        }
                    }
                }

                Rectangle {
                    id: phoneEditor
                    width: parent.width
                    height: visible ? 74 : 0
                    visible: root.phoneEntryOpen
                    onVisibleChanged: if (visible) phoneField.forceActiveFocus()
                    color: Theme.surface
                    clip: true
                    RowLayout {
                        anchors.fill: parent
                        anchors.leftMargin: 16
                        anchors.rightMargin: 16
                        spacing: 8
                        Rectangle {
                            Layout.fillWidth: true
                            Layout.preferredHeight: 46
                            radius: 23
                            color: Theme.surfaceMuted
                            border.width: phoneField.activeFocus ? 2 : 1
                            border.color: phoneField.activeFocus ? Theme.primary : Theme.border
                            TextField {
                                id: phoneField
                                objectName: "newChatPhoneField"
                                anchors.fill: parent
                                leftPadding: 16
                                rightPadding: 16
                                placeholderText: qsTr("International phone number")
                                inputMethodHints: Qt.ImhDialableCharactersOnly
                                color: Theme.text
                                font.pixelSize: 14
                                background: Item {}
                                Accessible.name: qsTr("Phone number in international format")
                                onAccepted: if (text.trim()) root.phoneRequested(text.trim())
                            }
                        }
                        Button {
                            Layout.preferredWidth: 72
                            Layout.preferredHeight: 46
                            text: qsTr("Chat")
                            enabled: Boolean(phoneField.text.trim())
                            contentItem: Label {
                                text: parent.text
                                color: parent.enabled ? Theme.primaryText : Theme.textMuted
                                font.pixelSize: 14
                                font.weight: Font.DemiBold
                                horizontalAlignment: Text.AlignHCenter
                                verticalAlignment: Text.AlignVCenter
                            }
                            background: Rectangle {
                                radius: 23
                                color: parent.enabled ? Theme.primary : Theme.surfaceMuted
                            }
                            onClicked: root.phoneRequested(phoneField.text.trim())
                        }
                    }
                }

                ItemDelegate {
                    id: selfRow
                    objectName: "newChatSelfRow"
                    readonly property string title: qsTr("%1 (You)").arg(root.ownNumber)
                    width: contactsList.width
                    height: visible ? 72 : 0
                    visible: root.addressBookMode && root.ownNumber !== ""
                        && (!searchField.text.trim() || title.toLowerCase().indexOf(searchField.text.trim().toLowerCase()) >= 0)
                    leftPadding: 16
                    rightPadding: 16
                    hoverEnabled: true
                    background: Rectangle {
                        color: parent.down ? Theme.pressedRow : parent.hovered || parent.activeFocus ? Theme.hoverRow : Theme.surface
                        border.width: parent.activeFocus ? 2 : 0
                        border.color: Theme.primary
                    }
                    contentItem: RowLayout {
                        spacing: 22
                        Avatar {
                            Layout.preferredWidth: 49
                            Layout.preferredHeight: 49
                            diameter: 49
                            title: selfRow.title
                            jid: root.ownLid || root.ownJid
                            fallbackIdentity: true
                        }
                        ColumnLayout {
                            Layout.fillWidth: true
                            Layout.minimumWidth: 0
                            spacing: 2
                            Label {
                                Layout.fillWidth: true
                                horizontalAlignment: Text.AlignLeft
                                text: selfRow.title
                                textFormat: Text.PlainText
                                color: Theme.text
                                font.pixelSize: 16
                                elide: Text.ElideRight
                            }
                            Label {
                                Layout.fillWidth: true
                                horizontalAlignment: Text.AlignLeft
                                text: qsTr("Message yourself")
                                color: Theme.textMuted
                                font.pixelSize: 14
                                elide: Text.ElideRight
                            }
                        }
                    }
                    Accessible.name: title
                    onClicked: root.chatSelected(String(root.ownJid).replace(/:\d+@/, "@"), title)
                }

                Label {
                    visible: !root.addressBookMode
                    width: parent.width - 32
                    height: visible ? 42 : 0
                    leftPadding: 16
                    text: qsTr("Contacts and recent chats")
                    color: Theme.textMuted
                    font.pixelSize: 13
                    verticalAlignment: Text.AlignVCenter
                }
            }

            delegate: Column {
                id: contactRow
                required property var modelData
                required property int index
                readonly property string letter: root.addressBookMode ? root.sectionLetter(modelData) : ""
                // A letter heads the first contact filed under it.
                readonly property bool firstOfLetter: letter !== ""
                    && (index === 0 || root.sectionLetter(root.filteredChats[index - 1]) !== letter)
                width: contactsList.width

                function requestAvatar() {
                    const jid = String(contactRow.modelData.jid || "")
                    if (root.addressBookMode && jid && !contactRow.modelData.avatar_path && !root.fetchedAvatars[jid])
                        root.avatarRequested(jid)
                }
                Component.onCompleted: Qt.callLater(contactRow.requestAvatar)
                onModelDataChanged: Qt.callLater(contactRow.requestAvatar)

                Label {
                    objectName: "newChatSectionLetter"
                    visible: contactRow.firstOfLetter
                    width: parent.width
                    height: visible ? 72 : 0
                    leftPadding: 30
                    text: contactRow.letter
                    textFormat: Text.PlainText
                    color: Theme.textMuted
                    font.pixelSize: 14
                    verticalAlignment: Text.AlignVCenter
                }

                ItemDelegate {
                    objectName: "newChatContactRow"
                    width: parent.width
                    height: 72
                    leftPadding: 16
                    rightPadding: 16
                    hoverEnabled: true
                    background: Rectangle {
                        color: parent.down ? Theme.pressedRow : parent.hovered || parent.activeFocus ? Theme.hoverRow : Theme.surface
                        border.width: parent.activeFocus ? 2 : 0
                        border.color: Theme.primary
                    }
                    contentItem: RowLayout {
                        spacing: 22
                        // Web: the photo, or the default avatar with the
                        // person icon, never a letter.
                        Avatar {
                            Layout.preferredWidth: 49
                            Layout.preferredHeight: 49
                            diameter: 49
                            title: root.displayTitle(contactRow.modelData)
                            fallbackIdentity: root.addressBookMode
                            jid: String(contactRow.modelData.jid || "")
                            source: Theme.fileUrl(root.fetchedAvatars[String(contactRow.modelData.jid || "")] || contactRow.modelData.avatar_path)
                        }
                        ColumnLayout {
                            Layout.fillWidth: true
                            Layout.minimumWidth: 0
                            spacing: 2
                            // Left to right like the row, whatever the script.
                            Label {
                                objectName: "newChatContactName"
                                Layout.fillWidth: true
                                horizontalAlignment: Text.AlignLeft
                                text: root.displayTitle(contactRow.modelData)
                                textFormat: Text.PlainText
                                color: Theme.text
                                font.pixelSize: 16
                                elide: Text.ElideRight
                            }
                            // Web shows the About here; reading it is a
                            // request per person, so the address book shows
                            // the name alone.
                            Label {
                                visible: !root.addressBookMode
                                Layout.fillWidth: true
                                horizontalAlignment: Text.AlignLeft
                                text: contactRow.modelData.is_group ? qsTr("Group") : (contactRow.modelData.last_message || qsTr("WhatsApp contact"))
                                textFormat: Text.PlainText
                                color: Theme.textMuted
                                font.pixelSize: 14
                                elide: Text.ElideRight
                            }
                        }
                    }
                    Accessible.name: root.displayTitle(contactRow.modelData)
                    onClicked: root.chatSelected(contactRow.modelData.jid, root.displayTitle(contactRow.modelData))
                }
            }

            Label {
                anchors.centerIn: parent
                visible: contactsList.count === 0
                text: qsTr("No matching contacts")
                color: Theme.textMuted
            }
        }
    }
}
