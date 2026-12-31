import QtQuick
import QtQuick.Controls
import QtQuick.Layouts
import org.whatsappgo

// The disappearing-messages timer as WhatsApp's Android app shows it: a full
// screen with the people under the title, a picture, what the timer does,
// then "Message timer" and the four choices. A tap applies a choice at once.
Rectangle {
    id: root

    // Who is in the chat, under the title ("You, Ana").
    property string people: ""
    // The chat's timer now, in seconds.
    property int current: 0
    signal backRequested()
    signal timerChosen(int seconds)

    // The choice just tapped, until the chat reports it.
    property int pending: -1
    onCurrentChanged: pending = -1
    onVisibleChanged: pending = -1
    readonly property int shown: {
        const value = pending >= 0 ? pending : current
        return [86400, 604800, 7776000].indexOf(value) >= 0 ? value : 0
    }

    color: Theme.surface

    ColumnLayout {
        anchors.fill: parent
        spacing: 0

        RowLayout {
            Layout.fillWidth: true
            Layout.preferredHeight: 64
            Layout.leftMargin: 4
            spacing: 8
            ThemedToolButton {
                objectName: "disappearingBackButton"
                Layout.preferredWidth: 48
                Layout.preferredHeight: 48
                iconSource: Qt.resolvedUrl("icons/back.svg")
                iconSize: 22
                Accessible.name: qsTr("Back")
                onClicked: root.backRequested()
                background: Rectangle { radius: 24; color: parent.down ? Theme.pressedRow : "transparent" }
            }
            ColumnLayout {
                Layout.fillWidth: true
                spacing: 0
                Label {
                    Layout.fillWidth: true
                    text: qsTr("Disappearing messages")
                    color: Theme.text
                    font.pixelSize: 20
                    font.weight: Font.Medium
                    elide: Text.ElideRight
                }
                Label {
                    objectName: "disappearingPeople"
                    Layout.fillWidth: true
                    visible: text !== ""
                    text: root.people
                    textFormat: Text.PlainText
                    color: Theme.text
                    font.pixelSize: 13
                    elide: Text.ElideRight
                }
            }
        }
        Rectangle { Layout.fillWidth: true; Layout.preferredHeight: 1; color: Theme.pageRule }

        Flickable {
            Layout.fillWidth: true
            Layout.fillHeight: true
            clip: true
            contentHeight: body.implicitHeight
            boundsBehavior: Flickable.StopAtBounds

            ColumnLayout {
                id: body
                width: parent.width
                spacing: 0

                // A timer dial, as the app's picture has one at its heart.
                Canvas {
                    objectName: "disappearingPicture"
                    Layout.alignment: Qt.AlignHCenter
                    Layout.topMargin: 24
                    Layout.preferredWidth: 178
                    Layout.preferredHeight: 118
                    onPaint: {
                        const ctx = getContext("2d")
                        ctx.reset()
                        const cx = width / 2, cy = height / 2, r = 44
                        ctx.fillStyle = Theme.dark ? "#103529" : "#D9FDD3"
                        ctx.beginPath(); ctx.arc(cx - 52, cy + 14, 22, 0, 2 * Math.PI); ctx.fill()
                        ctx.fillStyle = Theme.dark ? "#2A2F32" : "#FFF0D4"
                        ctx.beginPath(); ctx.arc(cx + 54, cy - 12, 26, 0, 2 * Math.PI); ctx.fill()
                        ctx.fillStyle = Theme.primary
                        ctx.beginPath(); ctx.arc(cx, cy, r, 0, 2 * Math.PI); ctx.fill()
                        ctx.strokeStyle = Theme.dark ? "#0A1014" : "#FFFFFF"
                        ctx.lineWidth = 5
                        ctx.lineCap = "round"
                        ctx.beginPath(); ctx.moveTo(cx, cy); ctx.lineTo(cx, cy - r * 0.6); ctx.stroke()
                        ctx.beginPath(); ctx.moveTo(cx, cy); ctx.lineTo(cx + r * 0.45, cy + r * 0.2); ctx.stroke()
                    }
                }
                Label {
                    Layout.fillWidth: true
                    Layout.leftMargin: 24
                    Layout.rightMargin: 24
                    Layout.topMargin: 24
                    text: qsTr("Turn on disappearing messages in this chat")
                    color: Theme.textMuted
                    font.pixelSize: 15
                    font.weight: Font.Medium
                    wrapMode: Text.Wrap
                }
                Label {
                    objectName: "disappearingExplanation"
                    Layout.fillWidth: true
                    Layout.leftMargin: 24
                    Layout.rightMargin: 24
                    Layout.topMargin: 8
                    Layout.bottomMargin: 20
                    // Rich text: the only kind that draws a link without a line.
                    textFormat: Text.RichText
                    // This app keeps its own copies on purpose; see USER_GUIDE.md.
                    text: qsTr("New messages in this chat will disappear for everyone after the selected time, unless someone keeps them. WhatsAppGo still keeps its copies on %1.").arg(Theme.thisDevice)
                        + " <a href=\"learn\" style=\"color:" + Theme.touchLink + ";text-decoration:none\"><b>"
                        + qsTr("Learn more") + "</b></a>"
                    color: Theme.textMuted
                    linkColor: Theme.touchLink
                    font.pixelSize: 14
                    wrapMode: Text.Wrap
                    onLinkActivated: Qt.openUrlExternally("https://faq.whatsapp.com/")
                }
                Rectangle { Layout.fillWidth: true; Layout.preferredHeight: 3; color: Theme.pageRule }
                Label {
                    Layout.fillWidth: true
                    Layout.leftMargin: 24
                    Layout.topMargin: 20
                    Layout.bottomMargin: 8
                    text: qsTr("Message timer")
                    color: Theme.text
                    font.pixelSize: 17
                }
                Repeater {
                    model: [
                        { seconds: 86400, label: qsTr("24 hours") },
                        { seconds: 604800, label: qsTr("7 days") },
                        { seconds: 7776000, label: qsTr("90 days") },
                        { seconds: 0, label: qsTr("Off") }
                    ]
                    delegate: ItemDelegate {
                        id: timerRow
                        required property var modelData
                        readonly property bool chosen: root.shown === modelData.seconds
                        objectName: "disappearingRow_" + modelData.seconds
                        Layout.fillWidth: true
                        Layout.preferredHeight: 45
                        Accessible.role: Accessible.RadioButton
                        Accessible.name: modelData.label
                        Accessible.checked: chosen
                        background: Rectangle { color: timerRow.down ? Theme.pressedRow : "transparent" }
                        contentItem: Item {
                            // The ring centred 48 in, the words 82 in.
                            Rectangle {
                                x: 38 - timerRow.leftPadding
                                anchors.verticalCenter: parent.verticalCenter
                                width: 20
                                height: 20
                                radius: 10
                                color: "transparent"
                                border.width: 2
                                border.color: timerRow.chosen ? Theme.primary : Theme.radioRing
                                Rectangle {
                                    anchors.centerIn: parent
                                    width: 10
                                    height: 10
                                    radius: 5
                                    visible: timerRow.chosen
                                    color: Theme.primary
                                }
                            }
                            Label {
                                x: 82 - timerRow.leftPadding
                                anchors.verticalCenter: parent.verticalCenter
                                text: timerRow.modelData.label
                                color: Theme.dark ? "#FFFFFF" : "#000000"
                                font.pixelSize: 16
                            }
                        }
                        onClicked: {
                            if (timerRow.chosen)
                                return
                            root.pending = modelData.seconds
                            root.timerChosen(modelData.seconds)
                        }
                    }
                }
                Item { Layout.preferredHeight: 24 }
            }
        }
    }
}
