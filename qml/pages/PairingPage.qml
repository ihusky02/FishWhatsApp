import QtQuick 2.0
import Sailfish.Silica 1.0

Page {
    id: pairingPage
    objectName: "PairingPage"

    property bool usePhoneMode: false
    property bool requestingCode: false
    property string errorText: ""

    allowedOrientations: Orientation.All

    SilicaFlickable {
        anchors.fill: parent
        contentHeight: col.height + Theme.paddingLarge * 2

        PullDownMenu {
            MenuItem {
                text: "Odśwież kod QR"
                onClicked: appWindow.apiCall("start_qr", [])
            }
            MenuItem {
                text: "Ustawienia"
                onClicked: pageStack.push(Qt.resolvedUrl("SettingsPage.qml"))
            }
        }

        Column {
            id: col
            width: parent.width
            spacing: Theme.paddingMedium

            PageHeader {
                title: "Połącz WhatsApp"
                description: "FishWhatsApp • Linked Device"
            }

            // Mode toggle buttons
            Row {
                anchors.horizontalCenter: parent.horizontalCenter
                spacing: Theme.paddingMedium

                Button {
                    text: "Kod QR"
                    preferredWidth: (pairingPage.width - Theme.horizontalPageMargin * 2 - Theme.paddingMedium) / 2
                    highlighted: !usePhoneMode
                    onClicked: {
                        usePhoneMode = false
                        if (!appWindow.qrCode) appWindow.apiCall("start_qr", [])
                    }
                }
                Button {
                    text: "Numer telefonu"
                    preferredWidth: (pairingPage.width - Theme.horizontalPageMargin * 2 - Theme.paddingMedium) / 2
                    highlighted: usePhoneMode
                    onClicked: usePhoneMode = true
                }
            }

            // QR Code Mode
            Column {
                visible: !usePhoneMode
                width: parent.width
                spacing: Theme.paddingMedium

                Label {
                    x: Theme.horizontalPageMargin
                    width: parent.width - Theme.horizontalPageMargin * 2
                    wrapMode: Text.Wrap
                    font.pixelSize: Theme.fontSizeSmall
                    color: Theme.secondaryColor
                    text: "Otwórz WhatsApp na głównym telefonie → Ustawienia → Połączone urządzenia → Połącz urządzenie i zeskanuj poniższy kod:"
                }

                Rectangle {
                    anchors.horizontalCenter: parent.horizontalCenter
                    width: Math.min(pairingPage.width - Theme.horizontalPageMargin * 2, Theme.dp(340))
                    height: width
                    radius: Theme.paddingMedium
                    color: "#FFFFFF"

                    Image {
                        anchors.fill: parent
                        anchors.margins: Theme.paddingMedium
                        fillMode: Image.PreserveAspectFit
                        cache: false
                        source: appWindow.qrCode !== "" ? (appWindow.daemonUrl + "/api/qr.png?seq=" + appWindow.qrSeq) : ""
                    }

                    BusyIndicator {
                        anchors.centerIn: parent
                        size: BusyIndicatorSize.Large
                        running: appWindow.qrCode === ""
                    }
                }

                Button {
                    anchors.horizontalCenter: parent.horizontalCenter
                    text: "Wygeneruj nowy kod QR"
                    onClicked: appWindow.apiCall("start_qr", [])
                }
            }

            // Phone Number Pairing Code Mode
            Column {
                visible: usePhoneMode
                width: parent.width
                spacing: Theme.paddingMedium

                Label {
                    x: Theme.horizontalPageMargin
                    width: parent.width - Theme.horizontalPageMargin * 2
                    wrapMode: Text.Wrap
                    font.pixelSize: Theme.fontSizeSmall
                    color: Theme.secondaryColor
                    text: "Podaj swój numer z kierunkowym (np. 48600123456). Następnie w WhatsApp wybierz: Połączone urządzenia → Połącz urządzenie → Połącz za pomocą numeru telefonu i wpisz 8-znakowy kod:"
                }

                TextField {
                    id: phoneField
                    width: parent.width
                    label: "Numer telefonu z kierunkowym"
                    placeholderText: "48600123456"
                    inputMethodHints: Qt.ImhDialableCharactersOnly
                }

                Button {
                    anchors.horizontalCenter: parent.horizontalCenter
                    text: requestingCode ? "Generowanie…" : "Pobierz 8-znakowy kod"
                    enabled: !requestingCode && phoneField.text.trim().length >= 7
                    onClicked: {
                        requestingCode = true
                        errorText = ""
                        appWindow.apiCall("pair_phone", [phoneField.text.trim()], function(res) {
                            requestingCode = false
                            if (res && res.ok && res.code) {
                                appWindow.pairingCode = res.code
                            } else {
                                errorText = (res && res.error) ? res.error : "Nie udało się pobrać kodu"
                            }
                        })
                    }
                }

                Rectangle {
                    visible: appWindow.pairingCode !== ""
                    anchors.horizontalCenter: parent.horizontalCenter
                    width: pairingPage.width - Theme.horizontalPageMargin * 2
                    height: Theme.itemSizeLarge
                    radius: Theme.paddingSmall
                    color: Theme.rgba("#128C7E", 0.35)
                    border.color: "#25D366"
                    border.width: 2

                    Label {
                        anchors.centerIn: parent
                        text: appWindow.pairingCode.length === 8
                              ? (appWindow.pairingCode.slice(0, 4) + " - " + appWindow.pairingCode.slice(4))
                              : appWindow.pairingCode
                        font.pixelSize: Theme.fontSizeExtraLarge
                        font.bold: true
                        color: "#FFFFFF"
                    }
                }
            }

            Label {
                x: Theme.horizontalPageMargin
                width: parent.width - Theme.horizontalPageMargin * 2
                wrapMode: Text.Wrap
                horizontalAlignment: Text.AlignHCenter
                font.pixelSize: Theme.fontSizeExtraSmall
                color: (errorText || appWindow.lastError) ? "#FF6E6E" : Theme.secondaryHighlightColor
                text: errorText || appWindow.lastError || ("Status: " + appWindow.statusText)
            }
        }
    }
}
