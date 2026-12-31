// SettingsPage.qml - Account diagnostics, VoIP engine switch, manual sync, reconnect, and unlink controls.
import QtQuick 2.0
import Sailfish.Silica 1.0

Page {
    id: settingsPage

    // === Settings Form & Account Actions ===
    // Displays connection/client identity details, toggles the VoIP engine, and invokes sync/reconnect/logout APIs.
    property string infoNotice: ""

    RemorsePopup {
        id: resetRemorse
    }

    SilicaFlickable {
        anchors.fill: parent
        contentHeight: col.height + Theme.paddingLarge * 2

        Column {
            id: col
            width: parent.width
            spacing: Theme.paddingMedium

            PageHeader {
                title: appWindow.tr("settings")
                description: "FishWhatsApp v" + appWindow.appVersion
            }

            SectionHeader { text: appWindow.tr("section_account_connection") }

            DetailItem {
                label: appWindow.tr("label_status")
                value: appWindow.connected ? appWindow.tr("connected") : (appWindow.localizedStatus(appWindow.statusText) || appWindow.tr("disconnected"))
            }
            DetailItem {
                label: "JID"
                value: appWindow.selfJID || "—"
            }
            DetailItem {
                label: appWindow.tr("label_name")
                value: appWindow.selfName || "—"
            }
            DetailItem {
                label: appWindow.tr("label_language")
                value: appWindow.tr("language_auto_value", { locale: appWindow.clientLocale })
            }
            DetailItem {
                label: appWindow.tr("label_client_identity")
                value: "Chrome / Linux (" + appWindow.clientLocale + ")"
            }
            DetailItem {
                label: appWindow.tr("label_voip_engine")
                value: appWindow.activeCall.hook_error
                       ? appWindow.tr("voip_error_fmt", { err: appWindow.activeCall.hook_error })
                       : (appWindow.voipEnabled ? appWindow.tr("voip_active") : appWindow.tr("voip_disabled"))
            }
            DetailItem {
                label: appWindow.tr("label_local_daemon")
                value: appWindow.daemonUrl
            }

            SectionHeader { text: appWindow.tr("section_security_voip") }

            TextSwitch {
                text: appWindow.tr("voip_switch_title")
                description: appWindow.tr("voip_switch_desc")
                checked: appWindow.voipEnabled
                onClicked: {
                    appWindow.apiCall("set_voip_enabled", [checked], function(res) {
                        if (res && res.ok) {
                            appWindow.voipEnabled = !!res.voip_enabled
                        }
                    })
                }
            }

            SectionHeader { text: appWindow.tr("section_actions") }

            Button {
                anchors.horizontalCenter: parent.horizontalCenter
                text: appWindow.tr("sync_contacts_groups")
                visible: appWindow.paired
                onClicked: {
                    appWindow.apiCall("manual_sync", [], function() {
                        infoNotice = appWindow.tr("sync_started")
                    })
                }
            }

            Button {
                anchors.horizontalCenter: parent.horizontalCenter
                text: appWindow.tr("reconnect")
                onClicked: {
                    appWindow.apiCall("reconnect", [], function(res) {
                        infoNotice = (res && res.ok) ? appWindow.tr("reconnect_requested") : (res.error || appWindow.tr("error_generic"))
                    })
                }
            }

            Button {
                anchors.horizontalCenter: parent.horizontalCenter
                visible: !appWindow.paired
                text: appWindow.tr("open_pairing_screen")
                onClicked: pageStack.push(Qt.resolvedUrl("PairingPage.qml"))
            }

            Button {
                anchors.horizontalCenter: parent.horizontalCenter
                visible: appWindow.paired
                text: appWindow.tr("logout_unlink")
                onClicked: {
                    appWindow.apiCall("logout", [], function() {
                        infoNotice = appWindow.tr("logged_out_notice")
                        pageStack.push(Qt.resolvedUrl("PairingPage.qml"))
                    })
                }
            }

            Button {
                anchors.horizontalCenter: parent.horizontalCenter
                text: appWindow.tr("clear_all_data_reset")
                onClicked: {
                    resetRemorse.execute(appWindow.tr("clearing_all_data_remorse"), function() {
                        appWindow.apiCall("reset_all_data", [], function(res) {
                            if (res && res.ok) {
                                infoNotice = appWindow.tr("data_cleared_notice")
                                appWindow.chatsChanged()
                                appWindow.statusesChanged()
                                appWindow.callLogsChanged()
                                if (pageStack.currentPage && pageStack.currentPage.objectName !== "PairingPage") {
                                    pageStack.push(Qt.resolvedUrl("PairingPage.qml"))
                                }
                            } else {
                                infoNotice = (res && res.error) ? res.error : appWindow.tr("error_generic")
                            }
                        })
                    })
                }
            }

            Label {
                visible: infoNotice !== "" || appWindow.lastError !== ""
                x: Theme.horizontalPageMargin
                width: parent.width - Theme.horizontalPageMargin * 2
                wrapMode: Text.Wrap
                horizontalAlignment: Text.AlignHCenter
                font.pixelSize: Theme.fontSizeExtraSmall
                color: Theme.secondaryHighlightColor
                text: infoNotice || appWindow.lastError
            }
        }
    }
}
