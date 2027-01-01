import QtQuick
import QtQuick.Controls
import org.whatsappgo

// One choice of a disappearing-message timer as WhatsApp's Android app draws
// it: a ring, filled green when chosen, then the words. A chat's timer page
// and the default timer page place them at different distances.
ItemDelegate {
    id: root

    property string label: ""
    property bool chosen: false
    // From the row's left edge: the ring's centre and the words' start.
    property real ringCentre: 48
    property real textLeft: 82

    implicitHeight: 45
    Accessible.role: Accessible.RadioButton
    Accessible.name: label
    Accessible.checked: chosen
    background: Rectangle { color: root.down ? Theme.pressedRow : "transparent" }
    contentItem: Item {
        Rectangle {
            x: root.ringCentre - 10 - root.leftPadding
            anchors.verticalCenter: parent.verticalCenter
            width: 20
            height: 20
            radius: 10
            color: "transparent"
            border.width: 2
            border.color: root.chosen ? Theme.primary : Theme.radioRing
            Rectangle {
                anchors.centerIn: parent
                width: 10
                height: 10
                radius: 5
                visible: root.chosen
                color: Theme.primary
            }
        }
        Label {
            x: root.textLeft - root.leftPadding
            anchors.verticalCenter: parent.verticalCenter
            text: root.label
            color: Theme.dark ? "#FFFFFF" : "#000000"
            font.pixelSize: 16
        }
    }
}
