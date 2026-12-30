import QtQuick
import org.whatsappgo

// WhatsApp Web's divider: 1 px, 8 in from each side and 4 above and below in
// a menu; 20 in, in a 21-high band, between contact info's sections. A menu
// lays its rows out in a Column, which ignores Layout margins, so the line
// carries its own.
Item {
    property int inset: 8
    width: parent ? parent.width : 0
    height: 9
    Rectangle {
        x: parent.inset
        width: parent.width - 2 * parent.inset
        height: 1
        anchors.verticalCenter: parent.verticalCenter
        color: Theme.dark ? Theme.border : Qt.rgba(0, 0, 0, 0.10)
    }
}
