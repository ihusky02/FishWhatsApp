// PairingPage.qml - Linked-device onboarding screen supporting WhatsApp QR code scanning and 8-char phone pairing.
import QtQuick 2.0
import Sailfish.Silica 1.0

Page {
    id: pairingPage
    objectName: "PairingPage"

    // === Pairing Mode State ===
    // Tracks whether QR or phone-number pairing is selected along with request progress and error messages.
    property bool usePhoneMode: false
    property bool requestingCode: false
    property bool requestingQr: false
    property string errorText: ""

    function triggerQrRefresh() {
        if (requestingQr) return
        requestingQr = true
        errorText = ""
        appWindow.lastError = ""
        appWindow.apiCall("start_qr", [], function(res) {
            requestingQr = false
            if (!res || !res.ok) {
                errorText = (res && res.error) ? String(res.error) : appWindow.tr("daemon_error")
            }
        })
    }

    allowedOrientations: Orientation.All

    // === QR Code & Phone Pairing UI ===
    // Renders the mode toggle, live daemon-generated QR image, phone pairing code form, and status feedback.
    SilicaFlickable {
        anchors.fill: parent
        contentHeight: col.height + Theme.paddingLarge * 2

        PullDownMenu {
            MenuItem {
                text: appWindow.tr("refresh_qr")
                onClicked: pairingPage.triggerQrRefresh()
            }
            MenuItem {
                text: appWindow.tr("settings")
                onClicked: pageStack.push(Qt.resolvedUrl("SettingsPage.qml"))
            }
        }

        Column {
            id: col
            width: parent.width
            spacing: Theme.paddingMedium

            PageHeader {
                title: appWindow.tr("connect_whatsapp")
                description: "FishWhatsApp • Linked Device"
            }

            // Mode toggle buttons
            Row {
                anchors.horizontalCenter: parent.horizontalCenter
                spacing: Theme.paddingMedium

                Button {
                    text: appWindow.tr("qr_code")
                    preferredWidth: (pairingPage.width - Theme.horizontalPageMargin * 2 - Theme.paddingMedium) / 2
                    highlighted: !usePhoneMode
                    onClicked: {
                        usePhoneMode = false
                        if (!appWindow.qrCode) pairingPage.triggerQrRefresh()
                    }
                }
                Button {
                    text: appWindow.tr("phone_number")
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
                    text: appWindow.tr("qr_instructions")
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
                        source: appWindow.qrCode !== "" ? (appWindow.daemonUrl + "/api/qr.png?seq=" + appWindow.qrSeq + appWindow.authQuerySuffix()) : ""
                    }

                    BusyIndicator {
                        anchors.centerIn: parent
                        size: BusyIndicatorSize.Large
                        running: appWindow.qrCode === ""
                    }
                }

                Button {
                    anchors.horizontalCenter: parent.horizontalCenter
                    text: appWindow.tr("generate_new_qr")
                    enabled: !pairingPage.requestingQr
                    onClicked: pairingPage.triggerQrRefresh()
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
                    text: appWindow.tr("phone_instructions")
                }

                TextField {
                    id: phoneField
                    width: parent.width
                    label: appWindow.tr("phone_with_country")
                    placeholderText: "48600123456"
                    inputMethodHints: Qt.ImhDialableCharactersOnly
                }

                Button {
                    anchors.horizontalCenter: parent.horizontalCenter
                    text: requestingCode ? appWindow.tr("generating") : appWindow.tr("get_8char_code")
                    enabled: !requestingCode && phoneField.text.trim().length >= 7
                    onClicked: {
                        requestingCode = true
                        errorText = ""
                        appWindow.apiCall("pair_phone", [phoneField.text.trim()], function(res) {
                            requestingCode = false
                            if (res && res.ok && res.code) {
                                appWindow.pairingCode = res.code
                            } else {
                                errorText = (res && res.error) ? res.error : appWindow.tr("code_fetch_failed")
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
                text: errorText || appWindow.lastError || appWindow.tr("status_prefix", { status: appWindow.localizedStatus(appWindow.statusText) })
            }
        }
    }
}
