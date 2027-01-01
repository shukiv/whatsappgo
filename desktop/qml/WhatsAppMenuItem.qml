import QtQuick
import QtQuick.Controls
import QtQuick.Layouts
import org.whatsappgo

ItemDelegate {
    id: root
    property url iconSource
    property bool destructive: false
    // Opens another menu: WhatsApp Web draws an arrow at the row's end.
    property bool submenu: false
    property color iconTint: destructive ? Theme.danger : Theme.text
    property string trailingText: ""
    property url actionIconSource
    property string actionAccessibleName: ""
    property string actionObjectName: ""
    signal actionTriggered()
    // A second row action, for entries that both edit and remove something.
    property url secondaryActionIconSource
    property string secondaryActionAccessibleName: ""
    property string secondaryActionObjectName: ""
    property bool secondaryActionDestructive: true
    signal secondaryActionTriggered()

    // A row that carries edit/remove buttons needs a little more height than a
    // plain one, so the buttons are not pressed against its edges.
    readonly property bool hasRowActions: actionIconSource.toString().length > 0
        || secondaryActionIconSource.toString().length > 0

    width: parent ? parent.width : 256
    implicitHeight: hasRowActions ? 44 : 36
    height: implicitHeight
    // WhatsApp Web: the icon 11 px in, the label at 40.
    leftPadding: 11
    rightPadding: 11
    hoverEnabled: true
    focusPolicy: Qt.TabFocus
    Accessible.name: text
    Accessible.checked: checkable && checked

    background: Rectangle {
        // visualFocus, not activeFocus: a menu gives its first item the focus
        // when it opens, and only arrow keys and Tab should show it.
        color: root.down ? Theme.pressedRow : root.hovered || root.visualFocus ? Theme.hoverRow : "transparent"
        radius: 12
        border.color: root.visualFocus ? Theme.primary : "transparent"
        border.width: root.visualFocus ? 2 : 0
    }

    contentItem: RowLayout {
        spacing: 11

        TintedIcon {
            Layout.alignment: Qt.AlignVCenter
            Layout.preferredWidth: 18
            Layout.preferredHeight: 18
            source: root.iconSource
            tint: root.iconTint
        }

        // A RowLayout stretches its children to the row's height, and a Label
        // draws its text at the top of whatever height it is given, so every
        // label here says where it sits.
        Label {
            Layout.alignment: Qt.AlignVCenter
            Layout.fillWidth: true
            Layout.minimumWidth: 0
            text: root.text
            color: root.destructive ? Theme.danger : Theme.text
            font.pixelSize: 14
            verticalAlignment: Text.AlignVCenter
            elide: Text.ElideRight
        }

        // The parts few rows have are built only in the rows that have them:
        // every menu is made when the window starts, and a row carrying all
        // of them cost about 70 objects.
        Loader {
            Layout.alignment: Qt.AlignVCenter
            active: root.trailingText.length > 0
            visible: active
            sourceComponent: Label {
            text: root.trailingText
            color: Theme.primary
            font.pixelSize: 12
            font.weight: Font.DemiBold
            verticalAlignment: Text.AlignVCenter
            }
        }

        Loader {
            active: root.actionIconSource.toString().length > 0
            visible: active
            Layout.alignment: Qt.AlignVCenter
            Layout.preferredWidth: 32
            Layout.preferredHeight: 32
            sourceComponent: ThemedToolButton {
            objectName: root.actionObjectName
            iconSource: root.actionIconSource
            iconSize: 15
            Accessible.name: root.actionAccessibleName
            ToolTip.visible: hovered
            ToolTip.text: Accessible.name
            background: Rectangle {
                radius: width / 2
                color: parent.down ? Theme.pressedRow
                    : parent.hovered || parent.activeFocus ? Theme.navigationHover : "transparent"
                border.color: parent.activeFocus ? Theme.primary : "transparent"
                border.width: parent.activeFocus ? 2 : 0
            }
            onClicked: root.actionTriggered()
            }
        }

        Loader {
            active: root.secondaryActionIconSource.toString().length > 0
            visible: active
            Layout.alignment: Qt.AlignVCenter
            Layout.preferredWidth: 32
            Layout.preferredHeight: 32
            sourceComponent: ThemedToolButton {
            objectName: root.secondaryActionObjectName
            iconSource: root.secondaryActionIconSource
            iconSize: 15
            iconTint: root.secondaryActionDestructive ? Theme.danger : Theme.icon
            Accessible.name: root.secondaryActionAccessibleName
            ToolTip.visible: hovered
            ToolTip.text: Accessible.name
            background: Rectangle {
                radius: width / 2
                color: parent.down ? Theme.pressedRow
                    : parent.hovered || parent.activeFocus ? Theme.navigationHover : "transparent"
                border.color: parent.activeFocus ? Theme.primary : "transparent"
                border.width: parent.activeFocus ? 2 : 0
            }
            onClicked: root.secondaryActionTriggered()
            }
        }

        Loader {
            active: root.submenu
            visible: active
            Layout.alignment: Qt.AlignVCenter
            Layout.preferredWidth: 18
            Layout.preferredHeight: 18
            sourceComponent: TintedIcon {
            objectName: root.objectName.length > 0 ? root.objectName + "_submenuArrow" : ""
            source: Qt.resolvedUrl("icons/chevron-right.svg")
            tint: Theme.text
            }
        }

        Loader {
            Layout.alignment: Qt.AlignVCenter
            active: root.checkable && root.checked
            visible: active
            sourceComponent: Label {
            text: "✓"
            color: Theme.primary
            font.pixelSize: 16
            font.weight: Font.DemiBold
            verticalAlignment: Text.AlignVCenter
            Accessible.ignored: true
            }
        }
    }
}
