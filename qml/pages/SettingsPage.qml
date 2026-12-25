import QtQuick 2.0
import Sailfish.Silica 1.0

Page {
    id: settingsPage

    property string infoNotice: ""

    SilicaFlickable {
        anchors.fill: parent
        contentHeight: col.height + Theme.paddingLarge * 2

        Column {
            id: col
            width: parent.width
            spacing: Theme.paddingMedium

            PageHeader {
                title: "Ustawienia"
                description: "FishWhatsApp v" + appWindow.appVersion
            }

            SectionHeader { text: "Konto i połączenie" }

            DetailItem {
                label: "Status"
                value: appWindow.connected ? "Połączono" : (appWindow.statusText || "Rozłączono")
            }
            DetailItem {
                label: "JID"
                value: appWindow.selfJID || "—"
            }
            DetailItem {
                label: "Nazwa"
                value: appWindow.selfName || "—"
            }
            DetailItem {
                label: "Tożsamość klienta"
                value: "Chrome / Linux (pl-PL)"
            }
            DetailItem {
                label: "Silnik VoIP"
                value: appWindow.activeCall.hook_error
                       ? ("Błąd: " + appWindow.activeCall.hook_error)
                       : (appWindow.voipEnabled ? "meowcaller + MLow 16kHz (aktywny)" : "wyłączony (tryb bezpieczny czatu)")
            }
            DetailItem {
                label: "Demon lokalny"
                value: appWindow.daemonUrl
            }

            SectionHeader { text: "Bezpieczeństwo i VoIP" }

            TextSwitch {
                text: "Obsługa połączeń VoIP (audio/wideo)"
                description: "Wyłącz, jeśli chcesz używać wyłącznie czatu z minimalnym ryzykiem po stronie serwerów WhatsApp"
                checked: appWindow.voipEnabled
                onClicked: {
                    appWindow.apiCall("set_voip_enabled", [checked], function(res) {
                        if (res && res.ok) {
                            appWindow.voipEnabled = !!res.voip_enabled
                        }
                    })
                }
            }

            SectionHeader { text: "Akcje" }

            Button {
                anchors.horizontalCenter: parent.horizontalCenter
                text: "Synchronizuj kontakty i grupy"
                visible: appWindow.paired
                onClicked: {
                    appWindow.apiCall("manual_sync", [], function() {
                        infoNotice = "Rozpoczęto synchronizację kontaktów i grup"
                    })
                }
            }

            Button {
                anchors.horizontalCenter: parent.horizontalCenter
                text: "Połącz ponownie"
                onClicked: {
                    appWindow.apiCall("reconnect", [], function(res) {
                        infoNotice = (res && res.ok) ? "Wysłano żądanie ponownego połączenia" : (res.error || "Błąd")
                    })
                }
            }

            Button {
                anchors.horizontalCenter: parent.horizontalCenter
                visible: !appWindow.paired
                text: "Otwórz ekran parowania (QR / Numer)"
                onClicked: pageStack.push(Qt.resolvedUrl("PairingPage.qml"))
            }

            Button {
                anchors.horizontalCenter: parent.horizontalCenter
                visible: appWindow.paired
                text: "Wyloguj i rozłącz urządzenie"
                onClicked: {
                    appWindow.apiCall("logout", [], function() {
                        infoNotice = "Wylogowano — możesz sparować ponownie"
                        pageStack.push(Qt.resolvedUrl("PairingPage.qml"))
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
