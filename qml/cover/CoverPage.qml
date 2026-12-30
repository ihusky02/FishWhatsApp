// CoverPage.qml - Sailfish OS active cover displaying WhatsApp connection, unread badge, or active VoIP call status.
import QtQuick 2.0
import Sailfish.Silica 1.0
import "../i18n.js" as Helpers

CoverBackground {
    id: cover

    // === Status Backdrop & Summary ===
    // Renders the gradient cover background along with live call timer or unread message counts.
    Rectangle {
        anchors.fill: parent
        gradient: Gradient {
            GradientStop { position: 0.0; color: appWindow.activeCall.active ? "#1B5E20" : "#075E54" }
            GradientStop { position: 1.0; color: "#0B141A" }
        }
        opacity: 0.78
    }

    Column {
        anchors {
            left: parent.left
            right: parent.right
            top: parent.top
            margins: Theme.paddingMedium
        }
        spacing: Theme.paddingSmall

        Row {
            spacing: Theme.paddingSmall
            Rectangle {
                width: Theme.paddingSmall * 1.4
                height: width
                radius: width / 2
                anchors.verticalCenter: parent.verticalCenter
                color: appWindow.connected ? "#25D366" : "#FFB300"
            }
            Label {
                text: "FishWhatsApp"
                font.pixelSize: Theme.fontSizeSmall
                font.bold: true
                color: Theme.primaryColor
            }
        }

        Label {
            visible: appWindow.activeCall.active
            width: parent.width
            wrapMode: Text.Wrap
            font.pixelSize: Theme.fontSizeMedium
            font.bold: true
            color: "#A5D6A7"
            text: (appWindow.activeCall.is_video ? "📹 " : "📞 ") + (appWindow.activeCall.peer_name || appWindow.tr("call_generic"))
        }

        Label {
            visible: appWindow.activeCall.active
            width: parent.width
            font.pixelSize: Theme.fontSizeSmall
            color: Theme.secondaryColor
            text: appWindow.activeCall.phase === "active"
                  ? Helpers.formatDuration(appWindow.activeCall.duration_sec)
                  : Helpers.callPhaseLabel(appWindow.uiLang, appWindow.activeCall.phase, appWindow.activeCall.direction)
        }

        Label {
            visible: !appWindow.activeCall.active
            width: parent.width
            text: appWindow.totalUnread > 0 ? String(appWindow.totalUnread) : "✓"
            font.pixelSize: Theme.fontSizeHuge
            font.bold: true
            color: appWindow.totalUnread > 0 ? "#25D366" : Theme.primaryColor
        }

        Label {
            visible: !appWindow.activeCall.active
            width: parent.width
            wrapMode: Text.Wrap
            font.pixelSize: Theme.fontSizeExtraSmall
            color: Theme.secondaryColor
            text: !appWindow.paired
                  ? appWindow.tr("needs_pairing")
                  : (appWindow.totalUnread > 0
                     ? appWindow.tr("unread_label")
                     : (appWindow.connected ? appWindow.tr("connected") : appWindow.tr("connecting")))
        }
    }

    // === Context-Aware Cover Actions ===
    // Switches cover buttons between mute/hangup during calls and refresh/new chat while idle.
    CoverActionList {
        enabled: appWindow.activeCall.active

        CoverAction {
            iconSource: appWindow.activeCall.muted ? "image://theme/icon-cover-unmute" : "image://theme/icon-cover-mute"
            onTriggered: appWindow.apiCall("set_call_muted", [!appWindow.activeCall.muted])
        }
        CoverAction {
            iconSource: "image://theme/icon-cover-cancel"
            onTriggered: appWindow.apiCall("hangup_call", [])
        }
    }

    CoverActionList {
        enabled: !appWindow.activeCall.active

        CoverAction {
            iconSource: "image://theme/icon-cover-refresh"
            onTriggered: appWindow.chatsChanged()
        }
        CoverAction {
            iconSource: "image://theme/icon-cover-new"
            onTriggered: {
                appWindow.activate()
                if (appWindow.paired) {
                    pageStack.push(Qt.resolvedUrl("../pages/NewChatPage.qml"))
                }
            }
        }
    }
}
