import QtQuick
import QtQuick.Controls
import org.whatsappgo

Item {
    id: root
    property string title: ""
    property url source
    property bool fallbackIdentity: false
    // The name the letter comes from when the title is not a name (a phone
    // number): what the person called themselves.
    property string letterName: ""
    property int diameter: 49
    // Width of the default person. Web draws it across the circle, except in
    // Settings' big picture, where it is small in the middle.
    property int personSize: diameter
    // The address picks the colour, as WhatsApp Web does: the last digit of
    // its user part (0 when that is not a digit). Web takes the LID, which is
    // what a chat is filed under here once its two addresses are linked. A
    // broadcast list, and an avatar with no address, stay grey.
    property string jid: ""
    readonly property int paletteIndex: {
        const address = String(root.jid || "")
        const at = address.indexOf("@")
        if (at <= 0 || address.slice(at + 1) === "broadcast")
            return -1
        const user = address.slice(0, at).split(":")[0].split(".")[0]
        const last = user.charAt(user.length - 1)
        return last >= "0" && last <= "9" ? Number(last) : 0
    }
    // WhatsApp's app and Web both draw a group with no picture as the
    // outline of people on grey, not as its letter.
    readonly property bool groupIcon: /@g\.us$/.test(String(root.jid || ""))
    readonly property bool paletted: paletteIndex >= 0 && !Theme.dark && !groupIcon
    readonly property color background: paletted ? Theme.avatarPalette[paletteIndex] : Theme.avatar
    readonly property color foreground: paletted ? Theme.avatarPaletteText[paletteIndex] : Theme.avatarText
    // Web's letter: the first of the name, past a leading "@" or "~"; for a
    // chat titled by its number, the first of the name the person gave
    // themselves. With no name at all, the person icon.
    readonly property string letter: {
        const name = String((root.fallbackIdentity ? root.letterName : root.title) || "").replace(/^[\s@~]+/, "")
        return name.length > 0 ? Array.from(name)[0].toUpperCase() : ""
    }
    readonly property bool personIcon: letter === "" || groupIcon

    implicitWidth: diameter
    implicitHeight: diameter
    Accessible.name: source ? qsTr("Profile picture for %1").arg(title) : qsTr("Default profile picture for %1").arg(title)

    Rectangle {
        anchors.fill: parent
        radius: width / 2
        color: root.background
    }
    Label {
        anchors.centerIn: parent
        visible: !root.personIcon && avatarSource.status !== Image.Ready
        text: root.letter
        color: root.foreground
        // Web: 20 px at weight 545 on a 48 px avatar.
        font.pixelSize: Math.round(root.diameter * 20 / 48)
        font.weight: Font.Medium
    }
    // A person with no picture is Web's filled head and shoulders across the
    // whole circle; a group, the outline of people.
    TintedIcon {
        objectName: "avatarPerson"
        anchors.centerIn: parent
        visible: root.personIcon && avatarSource.status !== Image.Ready
        width: root.groupIcon ? Math.round(root.diameter * 0.51) : root.personSize
        height: width
        source: Qt.resolvedUrl(root.groupIcon ? "icons/users.svg" : "icons/person-default.svg")
        tint: root.foreground
        Accessible.ignored: true
    }
    Image {
        id: avatarSource
        anchors.fill: parent
        source: root.source
        sourceSize.width: root.diameter * 2
        sourceSize.height: root.diameter * 2
        fillMode: Image.PreserveAspectCrop
        asynchronous: true
        cache: true
        visible: status === Image.Ready
    }
}
