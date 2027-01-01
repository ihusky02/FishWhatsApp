%define debug_package %{nil}
%global __os_install_post %{nil}
%global _binaries_in_noarch_packages_terminate_build 0

Name:       harbour-fishwhatsapp
Summary:    Native Sailfish OS WhatsApp client with VoIP audio & video calling
Version:    %{?_pkg_version:%{_pkg_version}}%{!?_pkg_version:0.1.10}
Release:    1
License:    MIT
URL:        https://github.com/ihusky02/FishWhatsApp
Source0:    %{name}-%{version}.tar.gz
ExclusiveArch: aarch64
AutoReqProv: no

Requires:   sailfishsilica-qt5 >= 0.10.9
Requires:   libsailfishapp-launcher
Requires:   pyotherside-qml-plugin-python3-qt5 >= 1.5

%description
FishWhatsApp is a native WhatsApp Multi-Device client for Sailfish OS with full
messaging, media, statuses, group chats, persistent Lipstick Events View
notifications with NGFD audio/LED/haptic alerts, and encrypted VoIP audio and
video calling (MLow 16 kHz + H.264) running natively without Android AppSupport.

%prep
%setup -q -n %{name}-%{version}

%build
# Prebuilt linux/arm64 static Go daemon provided in build/harbour-fishwhatsappd

%install
rm -rf %{buildroot}
mkdir -p \
    %{buildroot}%{_bindir} \
    %{buildroot}%{_datadir}/%{name}/qml \
    %{buildroot}%{_datadir}/%{name}/python \
    %{buildroot}%{_datadir}/applications \
    %{buildroot}%{_prefix}/lib/systemd/user \
    %{buildroot}%{_sysconfdir}/pulse/xpolicy.conf.d

install -m 0755 build/harbour-fishwhatsappd %{buildroot}%{_bindir}/harbour-fishwhatsappd
cp -a qml/* %{buildroot}%{_datadir}/%{name}/qml/
cp -a python/* %{buildroot}%{_datadir}/%{name}/python/
install -m 0644 VERSION %{buildroot}%{_datadir}/%{name}/VERSION
if [ -f uninstall.sh ]; then
    install -m 0755 uninstall.sh %{buildroot}%{_datadir}/%{name}/uninstall.sh
fi
install -m 0644 %{name}.desktop %{buildroot}%{_datadir}/applications/%{name}.desktop
install -m 0644 harbour-fishwhatsappd.service %{buildroot}%{_prefix}/lib/systemd/user/harbour-fishwhatsappd.service
if [ -f pulse/60-fishwhatsapp.conf ]; then
    install -m 0644 pulse/60-fishwhatsapp.conf %{buildroot}%{_sysconfdir}/pulse/xpolicy.conf.d/60-fishwhatsapp.conf
fi

for sz in 86 108 128 172; do
    if [ -f icons/%{name}-${sz}.png ]; then
        mkdir -p %{buildroot}%{_datadir}/icons/hicolor/${sz}x${sz}/apps
        install -m 0644 icons/%{name}-${sz}.png %{buildroot}%{_datadir}/icons/hicolor/${sz}x${sz}/apps/%{name}.png
    fi
done

%pre
# Stop running daemon cleanly before upgrading binary
for u in defaultuser nemo; do
    if id "$u" >/dev/null 2>&1 && [ -d "/home/$u" ]; then
        uid="$(id -u "$u" 2>/dev/null || echo 100000)"
        su - "$u" -c "XDG_RUNTIME_DIR=/run/user/${uid} DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/${uid}/dbus/user_bus_socket systemctl --user stop harbour-fishwhatsappd.service" >/dev/null 2>&1 || true
    fi
done
pkill -f "[s]ailfish-qml harbour-fishwhatsapp" >/dev/null 2>&1 || true
pkill -x harbour-fishwhatsappd >/dev/null 2>&1 || true

%post
# Create dedicated pacat alias for Sailfish OS PulseAudio call-group policy matching
if [ -x /usr/bin/pacat ]; then
    rm -f /usr/bin/fishwhatsapp-audio 2>/dev/null || true
    ln /usr/bin/pacat /usr/bin/fishwhatsapp-audio 2>/dev/null || install -m 0755 /usr/bin/pacat /usr/bin/fishwhatsapp-audio 2>/dev/null || true
fi

for u in defaultuser nemo; do
    if id "$u" >/dev/null 2>&1 && [ -d "/home/$u" ]; then
        uid="$(id -u "$u" 2>/dev/null || echo 100000)"
        su - "$u" -c "XDG_RUNTIME_DIR=/run/user/${uid} DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/${uid}/dbus/user_bus_socket systemctl --user daemon-reload && XDG_RUNTIME_DIR=/run/user/${uid} DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/${uid}/dbus/user_bus_socket systemctl --user enable --now harbour-fishwhatsappd.service && XDG_RUNTIME_DIR=/run/user/${uid} DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/${uid}/dbus/user_bus_socket systemctl --user restart harbour-fishwhatsappd.service" >/dev/null 2>&1 || true
    fi
done

update-desktop-database %{_datadir}/applications >/dev/null 2>&1 || true
gtk-update-icon-cache -f %{_datadir}/icons/hicolor >/dev/null 2>&1 || true

%preun
if [ "$1" -eq 0 ]; then
    for u in defaultuser nemo; do
        if id "$u" >/dev/null 2>&1 && [ -d "/home/$u" ]; then
            uid="$(id -u "$u" 2>/dev/null || echo 100000)"
            su - "$u" -c "XDG_RUNTIME_DIR=/run/user/${uid} DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/${uid}/dbus/user_bus_socket systemctl --user disable --now harbour-fishwhatsappd.service" >/dev/null 2>&1 || true
        fi
    done
    pkill -f "[s]ailfish-qml harbour-fishwhatsapp" >/dev/null 2>&1 || true
pkill -x harbour-fishwhatsappd >/dev/null 2>&1 || true
fi

%postun
if [ "$1" -eq 0 ]; then
    rm -f /usr/bin/fishwhatsapp-audio 2>/dev/null || true
    for u in defaultuser nemo; do
        if id "$u" >/dev/null 2>&1 && [ -d "/home/$u" ]; then
            uid="$(id -u "$u" 2>/dev/null || echo 100000)"
            su - "$u" -c "XDG_RUNTIME_DIR=/run/user/${uid} DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/${uid}/dbus/user_bus_socket systemctl --user daemon-reload" >/dev/null 2>&1 || true
        fi
    done
fi
update-desktop-database %{_datadir}/applications >/dev/null 2>&1 || true
gtk-update-icon-cache -f %{_datadir}/icons/hicolor >/dev/null 2>&1 || true

%files
%defattr(-,root,root,-)
%{_bindir}/harbour-fishwhatsappd
%{_datadir}/%{name}
%{_datadir}/applications/%{name}.desktop
%{_prefix}/lib/systemd/user/harbour-fishwhatsappd.service
%config(noreplace) %{_sysconfdir}/pulse/xpolicy.conf.d/60-fishwhatsapp.conf
%{_datadir}/icons/hicolor/*/apps/%{name}.png
