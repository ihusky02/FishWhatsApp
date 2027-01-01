.pragma library
// i18n.js - English/Polish string catalog and formatting helpers for the FishWhatsApp QML UI.

// === Localized String Catalog ===
// Contains English and Polish UI labels covering chats, statuses, VoIP calls, pairing, and settings.
var STRINGS = {
    en: {
        // Common & Status
        starting_daemon: "Starting daemon…",
        daemon_error: "Daemon error",
        connected: "Connected",
        connected_to_wa: "Connected to WhatsApp",
        connected_as: "Connected • {name}",
        connecting: "Connecting…",
        disconnected: "Disconnected",
        not_paired: "Not paired",
        needs_pairing: "Pairing required",
        error_generic: "Error",
        you: "You",
        you_prefix: "You: ",
        whatsapp_call: "WhatsApp Call",
        whatsapp_group: "WhatsApp Group",
        whatsapp_contact: "WhatsApp Contact",
        call_generic: "Call",
        unread_label: "unread",
        status_initializing: "Initializing…",
        status_qr_ready: "QR code ready",
        status_paired: "Paired",
        status_qr_timeout: "QR code expired",
        status_pairing_code_ready: "Pairing code ready",
        status_logged_out: "Logged out",
        status_connected: "Connected",
        status_stream_replaced: "Session replaced",
        status_disconnected: "Disconnected",

        // Call errors
        call_error: "Call error: {err}",
        call_start_failed: "Could not start call",
        video_call_error: "Video call error: {err}",
        video_call_start_failed: "Could not start video call",
        group_call_error: "Group call error: {err}",
        group_call_start_failed: "Could not start group call",

        // Typing & Presence
        typing_recording: "recording voice message…",
        typing_composing: "typing…",
        online: "online",
        last_seen: "last seen: {time}",

        // MainPage
        settings: "Settings",
        show_active_chats: "Show active chats",
        show_archive: "Show archive",
        pairing_qr: "Pairing / QR",
        new_chat_or_group: "New chat / New group",
        refresh: "Refresh",
        archive: "Archive",
        tab_chats: "Chats",
        tab_statuses: "Statuses",
        tab_calls: "Calls",
        search_chats: "Search chats…",
        no_archived_chats: "No archived chats",
        no_chats: "No chats",
        connect_wa_account: "Connect your WhatsApp account",
        pull_down_new_chat: "Pull down to start a new chat",
        pull_down_pairing: "Pull down → Pairing / QR",
        call_audio: "Call (Audio)",
        call_video: "Call (Video)",
        unpin: "Unpin",
        pin: "Pin",
        enable_notifications: "Enable notifications",
        mute_8h: "Mute (8 hours)",
        unarchive: "Unarchive",
        archive_action: "Archive",
        mark_as_read: "Mark as read",
        add_my_status: "Add my status",
        text_or_photo_24h: "Text or photo (24h)",
        no_new_statuses: "No new statuses",
        statuses_24h_hint: "Statuses from the last 24 hours will appear here",
        photo_badge: "📷 Photo",
        video_badge: "🎥 Video",
        new_voip_call: "New VoIP call",
        select_contact_or_number: "Choose a contact or phone number (Audio / Video)",
        no_call_history: "No call history",
        call_history_hint: "WhatsApp audio and video calls (MLow) will appear here",
        video_short: "Video",
        audio_short: "Audio",

        // ConversationPage
        attach_photo: "Attach photo",
        attach_video: "Attach video",
        attach_file: "Attach file / document",
        insert_attachment: "Insert attachment",
        take_photo_rear: "Take photo (rear camera)",
        take_photo_front: "Take photo (front camera)",
        waiting_for_camera: "Waiting for photo from Camera…",
        camera_photo_ready: "Camera photo • deleted from Gallery after sending",
        sending_photo: "Sending photo…",
        photo_caption_placeholder: "Add a caption (optional)…",
        photo_sent_deleted_locally: "Photo sent (deleted from device)",
        chat_info: "Chat info",
        reply: "Reply",
        react_thumbs: "React 👍",
        react_heart: "React ❤️",
        react_laugh: "React 😂",
        copy_text: "Copy text",
        edit: "Edit",
        delete_for_everyone: "Delete for everyone",
        save_to_gallery_downloads: "Save to Gallery / Downloads",
        message_generic: "Message",
        message_deleted: "🚫 This message was deleted",
        voice_message: "🎤 Voice message",
        open_video: "▶ Open video",
        save_file: "Save file",
        download_prefix: "⬇ Download ",
        edited_short: "edited",
        editing_message: "Editing message",
        reply_to: "Replying to: {sender}",
        type_new_text_below: "Type new text below",
        recording_voice: "● Recording voice  {dur}",
        message_placeholder: "Message…",

        // CallPage
        encrypted_e2ee: "🔒 E2EE Encrypted • {codec}",
        participants_list: "Participants ({count}): {names}",
        caller_enabled_camera: "Caller turned on camera",
        turn_on: "Turn on",
        reject: "Decline",
        answer: "Answer",
        muted: "Muted",
        microphone: "Mic",
        speaker: "Speaker",
        earpiece: "Earpiece",
        camera_on: "Camera ON",
        video_btn: "Video",
        reaction_btn: "React",
        call_volume_earpiece: "Earpiece volume",
        call_volume_speaker: "Speaker volume",

        // SettingsPage
        section_account_connection: "Account & connection",
        label_status: "Status",
        label_name: "Name",
        label_client_identity: "Client identity",
        label_voip_engine: "VoIP engine",
        label_local_daemon: "Local daemon",
        label_language: "Language",
        language_auto_value: "Automatic ({locale})",
        voip_error_fmt: "Error: {err}",
        voip_active: "meowcaller + MLow 16kHz (active)",
        voip_disabled: "disabled (chat-only safe mode)",
        section_security_voip: "Security & VoIP",
        voip_switch_title: "VoIP calls (audio/video)",
        voip_switch_desc: "Disable to use chat only with minimal WhatsApp server risk",
        section_actions: "Actions",
        sync_contacts_groups: "Sync contacts & groups",
        sync_started: "Contact and group sync started",
        reconnect: "Reconnect",
        reconnect_requested: "Reconnect request sent",
        open_pairing_screen: "Open pairing screen (QR / Phone)",
        logout_unlink: "Log out & unlink device",
        logged_out_notice: "Logged out and cleared local data — you can pair again",
        clear_all_data_reset: "Clear all local data & reset",
        clearing_all_data_remorse: "Clearing all local chats, media and session",
        data_cleared_notice: "All local data cleared — ready to pair fresh",

        // PairingPage
        refresh_qr: "Refresh QR code",
        connect_whatsapp: "Connect WhatsApp",
        qr_code: "QR Code",
        phone_number: "Phone number",
        qr_instructions: "Open WhatsApp on your primary phone → Settings → Linked Devices → Link a Device and scan the code below:",
        generate_new_qr: "Generate new QR code",
        phone_instructions: "Enter your number with country code (e.g. 48600123456). Then in WhatsApp choose: Linked Devices → Link a Device → Link with phone number instead and enter the 8-character code:",
        phone_with_country: "Phone number with country code",
        generating: "Generating…",
        get_8char_code: "Get 8-character code",
        code_fetch_failed: "Failed to get pairing code",
        status_prefix: "Status: {status}",

        // NewChatPage
        new_group: "New group",
        new_chat: "New chat",
        chat_1on1: "1:1 Chat",
        phone_number_hint: "Phone number (with country code, e.g. 48600123456)",
        open_chat: "Open chat",
        btn_audio: "📞 Audio",
        btn_video: "📹 Video",
        group_name_label: "Group name (max 25 chars)",
        group_name_placeholder: "Family / Project…",
        create_group_count: "Create group ({count})",
        whatsapp_contacts: "WhatsApp Contacts",
        search_contact: "Search contact…",

        // StatusPage
        new_wa_status: "New WhatsApp Status",
        status_text_label: "Status text or photo caption",
        status_placeholder: "What's on your mind?",
        change_photo: "Change photo",
        add_photo_optional: "Add photo (optional)",
        selected_photo: "Selected photo: {path}",
        publishing: "Publishing…",
        publish_status: "Publish status",

        // ChatInfoPage
        group_info: "Group info",
        contact_info: "Contact info",
        participants_count: "Participants ({count})",

        // MediaViewerPage
        save_to_gallery: "Save to Gallery",
        saved_path: "Saved: {path}",

        // SafeFilePickerPage
        pictures_dir: "Pictures (~/Pictures)",
        videos_dir: "Videos (~/Videos)",
        downloads_dir: "Downloads (~/Downloads)",
        home_dir: "Home folder (~)",
        parent_dir: "Parent folder (..)",
        storage_internal: "Internal",
        storage_sdcard: "microSD",
        sdcard_not_detected: "No microSD card detected",
        no_files_here: "No matching files in this folder",
        folder_read_error: "Cannot read folder",
        choose_photo: "Choose photo",
        choose_video: "Choose video",
        choose_file: "Choose file"
    },
    pl: {
        starting_daemon: "Uruchamianie demona…",
        daemon_error: "Błąd demona",
        connected: "Połączono",
        connected_to_wa: "Połączono z WhatsApp",
        connected_as: "Połączono • {name}",
        connecting: "Łączenie…",
        disconnected: "Rozłączono",
        not_paired: "Niesparowano",
        needs_pairing: "Wymaga parowania",
        error_generic: "Błąd",
        you: "Ty",
        you_prefix: "Ty: ",
        whatsapp_call: "Połączenie WhatsApp",
        whatsapp_group: "Grupa WhatsApp",
        whatsapp_contact: "Kontakt WhatsApp",
        call_generic: "Połączenie",
        unread_label: "nieprzeczytanych",
        status_initializing: "Inicjalizacja…",
        status_qr_ready: "Kod QR gotowy",
        status_paired: "Sparowano",
        status_qr_timeout: "Kod QR wygasł",
        status_pairing_code_ready: "Kod parowania gotowy",
        status_logged_out: "Wylogowano",
        status_connected: "Połączono",
        status_stream_replaced: "Sesja przejęta",
        status_disconnected: "Rozłączono",

        call_error: "Błąd połączenia: {err}",
        call_start_failed: "Nie udało się rozpocząć połączenia",
        video_call_error: "Błąd połączenia wideo: {err}",
        video_call_start_failed: "Nie udało się rozpocząć połączenia wideo",
        group_call_error: "Błąd połączenia grupowego: {err}",
        group_call_start_failed: "Nie udało się rozpocząć połączenia grupowego",

        typing_recording: "nagrywa głosówkę…",
        typing_composing: "pisze…",
        online: "online",
        last_seen: "ostatnio: {time}",

        settings: "Ustawienia",
        show_active_chats: "Pokaż aktywne czaty",
        show_archive: "Pokaż archiwum",
        pairing_qr: "Parowanie / QR",
        new_chat_or_group: "Nowy czat / Nowa grupa",
        refresh: "Odśwież",
        archive: "Archiwum",
        tab_chats: "Czaty",
        tab_statuses: "Statusy",
        tab_calls: "Połączenia",
        search_chats: "Szukaj czatów…",
        no_archived_chats: "Brak zarchiwizowanych czatów",
        no_chats: "Brak czatów",
        connect_wa_account: "Połącz konto WhatsApp",
        pull_down_new_chat: "Pociągnij w dół, aby rozpocząć nowy czat",
        pull_down_pairing: "Pociągnij w dół → Parowanie / QR",
        call_audio: "Zadzwoń (Audio)",
        call_video: "Zadzwoń (Wideo)",
        unpin: "Odepnij",
        pin: "Przypnij",
        enable_notifications: "Włącz powiadomienia",
        mute_8h: "Wycisz (8 godz.)",
        unarchive: "Przywróć z archiwum",
        archive_action: "Archiwizuj",
        mark_as_read: "Oznacz jako przeczytane",
        add_my_status: "Dodaj mój status",
        text_or_photo_24h: "Tekst lub zdjęcie (24h)",
        no_new_statuses: "Brak nowych statusów",
        statuses_24h_hint: "Statusy z ostatnich 24 godzin pojawią się tutaj",
        photo_badge: "📷 Zdjęcie",
        video_badge: "🎥 Wideo",
        new_voip_call: "Nowe połączenie VoIP",
        select_contact_or_number: "Wybierz kontakt lub numer (Audio / Wideo)",
        no_call_history: "Brak historii połączeń",
        call_history_hint: "Rozmowy audio i wideo WhatsApp (MLow) pojawią się tutaj",
        video_short: "Wideo",
        audio_short: "Audio",

        attach_photo: "Załącz zdjęcie",
        attach_video: "Załącz wideo",
        attach_file: "Załącz plik / dokument",
        insert_attachment: "Wstaw załącznik",
        take_photo_rear: "Zrób zdjęcie (tylny aparat)",
        take_photo_front: "Zrób zdjęcie (przedni aparat)",
        waiting_for_camera: "Oczekiwanie na zdjęcie z aparatu…",
        camera_photo_ready: "Zdjęcie z aparatu • usunięte z Galerii po wysłaniu",
        sending_photo: "Wysyłanie zdjęcia…",
        photo_caption_placeholder: "Dodaj podpis (opcjonalnie)…",
        photo_sent_deleted_locally: "Zdjęcie wysłane (usunięto z urządzenia)",
        chat_info: "Informacje o czacie",
        reply: "Odpowiedz",
        react_thumbs: "Reaguj 👍",
        react_heart: "Reaguj ❤️",
        react_laugh: "Reaguj 😂",
        copy_text: "Kopiuj tekst",
        edit: "Edytuj",
        delete_for_everyone: "Usuń dla wszystkich",
        save_to_gallery_downloads: "Zapisz do galerii / pobranych",
        message_generic: "Wiadomość",
        message_deleted: "🚫 Wiadomość została usunięta",
        voice_message: "🎤 Wiadomość głosowa",
        open_video: "▶ Otwórz wideo",
        save_file: "Zapisz plik",
        download_prefix: "⬇ Pobierz ",
        edited_short: "edyt.",
        editing_message: "Edycja wiadomości",
        reply_to: "Odpowiedź do: {sender}",
        type_new_text_below: "Wpisz nową treść poniżej",
        recording_voice: "● Nagrywanie głosówki  {dur}",
        message_placeholder: "Wiadomość…",

        encrypted_e2ee: "🔒 Szyfrowane E2EE • {codec}",
        participants_list: "Uczestnicy ({count}): {names}",
        caller_enabled_camera: "Rozmówca włączył kamerę",
        turn_on: "Włącz",
        reject: "Odrzuć",
        answer: "Odbierz",
        muted: "Wyciszono",
        microphone: "Mikrofon",
        speaker: "Głośnik",
        earpiece: "Słuchawka",
        camera_on: "Kamera ON",
        video_btn: "Wideo",
        reaction_btn: "Reakcja",
        call_volume_earpiece: "Głośność słuchawki",
        call_volume_speaker: "Głośność głośnika",

        section_account_connection: "Konto i połączenie",
        label_status: "Status",
        label_name: "Nazwa",
        label_client_identity: "Tożsamość klienta",
        label_voip_engine: "Silnik VoIP",
        label_local_daemon: "Demon lokalny",
        label_language: "Język",
        language_auto_value: "Automatyczny ({locale})",
        voip_error_fmt: "Błąd: {err}",
        voip_active: "meowcaller + MLow 16kHz (aktywny)",
        voip_disabled: "wyłączony (tryb bezpieczny czatu)",
        section_security_voip: "Bezpieczeństwo i VoIP",
        voip_switch_title: "Obsługa połączeń VoIP (audio/wideo)",
        voip_switch_desc: "Wyłącz, jeśli chcesz używać wyłącznie czatu z minimalnym ryzykiem po stronie serwerów WhatsApp",
        section_actions: "Akcje",
        sync_contacts_groups: "Synchronizuj kontakty i grupy",
        sync_started: "Rozpoczęto synchronizację kontaktów i grup",
        reconnect: "Połącz ponownie",
        reconnect_requested: "Wysłano żądanie ponownego połączenia",
        open_pairing_screen: "Otwórz ekran parowania (QR / Numer)",
        logout_unlink: "Wyloguj i rozłącz urządzenie",
        logged_out_notice: "Wylogowano i wyczyszczono dane lokalne — możesz sparować ponownie",
        clear_all_data_reset: "Wyczyść wszystkie dane i zresetuj",
        clearing_all_data_remorse: "Czyszczenie czatów, mediów i sesji lokalnej",
        data_cleared_notice: "Wyczyszczono wszystkie dane lokalne — gotowe do ponownego parowania",

        refresh_qr: "Odśwież kod QR",
        connect_whatsapp: "Połącz WhatsApp",
        qr_code: "Kod QR",
        phone_number: "Numer telefonu",
        qr_instructions: "Otwórz WhatsApp na głównym telefonie → Ustawienia → Połączone urządzenia → Połącz urządzenie i zeskanuj poniższy kod:",
        generate_new_qr: "Wygeneruj nowy kod QR",
        phone_instructions: "Podaj swój numer z kierunkowym (np. 48600123456). Następnie w WhatsApp wybierz: Połączone urządzenia → Połącz urządzenie → Połącz za pomocą numeru telefonu i wpisz 8-znakowy kod:",
        phone_with_country: "Numer telefonu z kierunkowym",
        generating: "Generowanie…",
        get_8char_code: "Pobierz 8-znakowy kod",
        code_fetch_failed: "Nie udało się pobrać kodu",
        status_prefix: "Status: {status}",

        new_group: "Nowa grupa",
        new_chat: "Nowy czat",
        chat_1on1: "Czat 1:1",
        phone_number_hint: "Numer telefonu (z kierunkowym, np. 48600123456)",
        open_chat: "Otwórz czat",
        btn_audio: "📞 Audio",
        btn_video: "📹 Wideo",
        group_name_label: "Nazwa grupy (maks. 25 znaków)",
        group_name_placeholder: "Rodzina / Projekt…",
        create_group_count: "Utwórz grupę ({count})",
        whatsapp_contacts: "Kontakty WhatsApp",
        search_contact: "Szukaj kontaktu…",

        new_wa_status: "Nowy status WhatsApp",
        status_text_label: "Treść statusu lub podpis do zdjęcia",
        status_placeholder: "Co u Ciebie słychać?",
        change_photo: "Zmień zdjęcie",
        add_photo_optional: "Dodaj zdjęcie (opcjonalnie)",
        selected_photo: "Wybrane zdjęcie: {path}",
        publishing: "Publikowanie…",
        publish_status: "Opublikuj status",

        group_info: "Informacje o grupie",
        contact_info: "Informacje o kontakcie",
        participants_count: "Uczestnicy ({count})",

        save_to_gallery: "Zapisz do galerii",
        saved_path: "Zapisano: {path}",

        pictures_dir: "Zdjęcia (~/Pictures)",
        videos_dir: "Wideo (~/Videos)",
        downloads_dir: "Pobrane (~/Downloads)",
        home_dir: "Katalog domowy (~)",
        parent_dir: "Katalog wyżej (..)",
        storage_internal: "Pamięć telefonu",
        storage_sdcard: "microSD",
        sdcard_not_detected: "Nie wykryto karty microSD",
        no_files_here: "Brak pasujących plików w tym folderze",
        folder_read_error: "Nie można odczytać katalogu",
        choose_photo: "Wybierz zdjęcie",
        choose_video: "Wybierz wideo",
        choose_file: "Wybierz plik"
    }
}

// === Translation & Formatting Helpers ===
// Normalizes locale codes, interpolates tokens, and formats timestamps, durations, sizes, avatars, and phone numbers.
function normalizeLang(raw) {
    if (!raw) return "en"
    var low = String(raw).toLowerCase().trim()
    if (low.indexOf("pl") === 0) return "pl"
    return "en"
}

function tr(lang, key, vars) {
    var code = normalizeLang(lang)
    var dict = STRINGS[code] || STRINGS.en
    var s = (dict && dict[key] !== undefined) ? dict[key] : (STRINGS.en[key] !== undefined ? STRINGS.en[key] : key)
    if (vars) {
        for (var k in vars) {
            s = s.split("{" + k + "}").join(String(vars[k]))
        }
    }
    return s
}

function statusTextLabel(lang, raw) {
    if (!raw) return ""
    var mapKey = "status_" + String(raw)
    var code = normalizeLang(lang)
    var dict = STRINGS[code] || STRINGS.en
    if (dict && dict[mapKey] !== undefined) return dict[mapKey]
    return String(raw)
}

function formatTime(ts) {
    if (!ts || ts <= 0) return ""
    var d = new Date(ts * 1000)
    var now = new Date()
    var hh = ("0" + d.getHours()).slice(-2)
    var mm = ("0" + d.getMinutes()).slice(-2)
    if (d.getDate() === now.getDate() && d.getMonth() === now.getMonth() && d.getFullYear() === now.getFullYear()) {
        return hh + ":" + mm
    }
    var dd = ("0" + d.getDate()).slice(-2)
    var mo = ("0" + (d.getMonth() + 1)).slice(-2)
    return dd + "." + mo + " " + hh + ":" + mm
}

function formatDuration(sec) {
    sec = Math.max(0, Math.floor(sec || 0))
    var m = Math.floor(sec / 60)
    var s = sec % 60
    return ("0" + m).slice(-2) + ":" + ("0" + s).slice(-2)
}

function formatSize(bytes) {
    if (!bytes || bytes <= 0) return ""
    if (bytes < 1024) return bytes + " B"
    if (bytes < 1024 * 1024) return (bytes / 1024).toFixed(1) + " KB"
    if (bytes < 1024 * 1024 * 1024) return (bytes / (1024 * 1024)).toFixed(1) + " MB"
    return (bytes / (1024 * 1024 * 1024)).toFixed(1) + " GB"
}

function initials(name) {
    if (!name) return "?"
    var parts = String(name).trim().split(/\s+/)
    if (parts.length >= 2) {
        return (parts[0].charAt(0) + parts[1].charAt(0)).toUpperCase()
    }
    return String(name).trim().slice(0, 2).toUpperCase()
}

function avatarColor(seed) {
    var palette = ["#075E54", "#128C7E", "#25D366", "#1E88E5", "#8E24AA", "#D81B60", "#FB8C00", "#00897B", "#3949AB"]
    var h = 0
    var s = String(seed || "")
    for (var i = 0; i < s.length; i++) {
        h = (h * 31 + s.charCodeAt(i)) & 0x7fffffff
    }
    return palette[h % palette.length]
}

function senderNameColor(seed) {
    var palette = ["#25D366", "#53BDEB", "#FFB74D", "#CE93D8", "#F48FB1", "#80CBC4", "#AED581", "#FF8A65", "#90CAF9"]
    var h = 0
    var s = String(seed || "")
    for (var i = 0; i < s.length; i++) {
        h = (h * 31 + s.charCodeAt(i)) & 0x7fffffff
    }
    return palette[h % palette.length]
}

function callPhaseLabel(lang, phase, direction) {
    var isPl = normalizeLang(lang) === "pl"
    switch (phase) {
    case "calling": return isPl ? "Dzwonienie…" : "Calling…"
    case "ringing": return direction === "incoming"
                           ? (isPl ? "Połączenie przychodzące…" : "Incoming call…")
                           : (isPl ? "Dzwoni…" : "Ringing…")
    case "connecting": return isPl ? "Łączenie szyfrowane (MLow)…" : "Connecting encrypted (MLow)…"
    case "active": return isPl ? "Połączenie aktywne" : "Call active"
    case "waiting_room": return isPl ? "Poczekalnia połączenia…" : "Call waiting room…"
    case "ended": return isPl ? "Połączenie zakończone" : "Call ended"
    default: return isPl ? "Bezczynny" : "Idle"
    }
}

function formatPhone(raw) {
    if (!raw) return ""
    var s = String(raw).trim()
    if (s.indexOf("@lid") >= 0 || s.indexOf("@g.us") >= 0) return ""
    var digits = s.replace(/[^0-9]/g, "")
    if (digits.length < 7 || digits.length > 15) return ""
    if (digits.indexOf("48") === 0 && digits.length === 11) {
        return "+48 " + digits.slice(2, 5) + " " + digits.slice(5, 8) + " " + digits.slice(8, 11)
    }
    if (digits.indexOf("1") === 0 && digits.length === 11) {
        return "+1 " + digits.slice(1, 4) + " " + digits.slice(4, 7) + " " + digits.slice(7, 11)
    }
    if (digits.indexOf("44") === 0 && digits.length === 12) {
        return "+44 " + digits.slice(2, 6) + " " + digits.slice(6, 12)
    }
    if (digits.length === 11) {
        return "+" + digits.slice(0, 2) + " " + digits.slice(2, 5) + " " + digits.slice(5, 8) + " " + digits.slice(8, 11)
    }
    if (digits.length === 12) {
        return "+" + digits.slice(0, 2) + " " + digits.slice(2, 5) + " " + digits.slice(5, 8) + " " + digits.slice(8, 12)
    }
    return "+" + digits
}
