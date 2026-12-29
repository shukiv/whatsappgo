import QtQuick
import org.whatsappgo

// WhatsApp Web's menu divider: 1 px, 8 in from each side and 4 above and
// below. A menu lays its rows out in a Column, which ignores Layout margins,
// so the line carries its own.
Item {
    width: parent ? parent.width : 0
    height: 9
    Rectangle {
        x: 8
        width: parent.width - 16
        height: 1
        anchors.verticalCenter: parent.verticalCenter
        color: Theme.dark ? Theme.border : Qt.rgba(0, 0, 0, 0.10)
    }
}
