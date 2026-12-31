package main

// locale.go - Sailfish OS locale detection and bilingual daemon string lookup for previews and notifications.

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
)

// === Locale Parsing & Configuration Reading ===
// Normalizes POSIX/BCP-47 locale strings and reads fallback settings from user or system locale.conf files.
var defaultCountryForLang = map[string]string{
	"pl": "PL",
	"en": "US",
	"de": "DE",
	"fr": "FR",
	"es": "ES",
	"it": "IT",
	"fi": "FI",
	"sv": "SE",
	"cs": "CZ",
	"sk": "SK",
	"nl": "NL",
	"pt": "PT",
	"ru": "RU",
	"uk": "UA",
	"no": "NO",
	"da": "DK",
	"hu": "HU",
	"ro": "RO",
	"tr": "TR",
	"ja": "JP",
	"ko": "KR",
	"zh": "CN",
}

func isUnsetLocale(val string) bool {
	low := strings.ToLower(strings.TrimSpace(val))
	return low == "" || low == "c" || low == "posix" || low == "c.utf-8" || low == "c.utf8"
}

func parseLocaleString(raw string) (string, string) {
	s := strings.TrimSpace(raw)
	if idx := strings.IndexByte(s, ':'); idx >= 0 {
		s = s[:idx]
	}
	if idx := strings.IndexAny(s, ".@"); idx >= 0 {
		s = s[:idx]
	}
	s = strings.TrimSpace(s)
	if isUnsetLocale(s) {
		return "en", "US"
	}

	parts := strings.FieldsFunc(s, func(r rune) bool {
		return r == '_' || r == '-'
	})
	if len(parts) == 0 {
		return "en", "US"
	}
	lang := strings.ToLower(parts[0])
	if len(lang) != 2 || lang[0] < 'a' || lang[0] > 'z' || lang[1] < 'a' || lang[1] > 'z' {
		return "en", "US"
	}

	country := ""
	if len(parts) > 1 {
		cand := strings.ToUpper(parts[1])
		if len(cand) == 2 && cand[0] >= 'A' && cand[0] <= 'Z' && cand[1] >= 'A' && cand[1] <= 'Z' {
			country = cand
		}
	}
	if country == "" {
		if def, ok := defaultCountryForLang[lang]; ok {
			country = def
		} else {
			country = "US"
		}
	}
	return lang, country
}

func readLocaleFromConfFile(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()

	found := map[string]string{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.Trim(strings.TrimSpace(v), `"'`)
		if !isUnsetLocale(v) {
			found[k] = v
		}
	}
	for _, key := range []string{"LC_ALL", "LC_MESSAGES", "LANG", "LANGUAGE"} {
		if v, ok := found[key]; ok {
			return v
		}
	}
	return ""
}

func detectRawLocaleFrom(getenv func(string) string, confPaths []string) string {
	for _, key := range []string{"LC_ALL", "LC_MESSAGES", "LANG", "LANGUAGE"} {
		if v := strings.TrimSpace(getenv(key)); !isUnsetLocale(v) {
			return v
		}
	}
	for _, p := range confPaths {
		if p == "" {
			continue
		}
		if v := readLocaleFromConfFile(p); !isUnsetLocale(v) {
			return v
		}
	}
	return "en_US.UTF-8"
}

// === System Locale Detection ===
// Resolves the active 2-letter language, country code, and BCP-47 tag for WhatsApp client identity and UI text.
// DetectSystemLocale detects the active Sailfish OS system language and region.
func DetectSystemLocale() (lang string, country string, bcp47 string) {
	var confs []string
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		confs = append(confs, filepath.Join(home, ".config", "locale.conf"))
	}
	confs = append(confs, "/etc/locale.conf")
	raw := detectRawLocaleFrom(os.Getenv, confs)
	lang, country = parseLocaleString(raw)
	return lang, country, lang + "-" + country
}

// === Daemon Notification & Preview Translations ===
// Supplies English and Polish fallback labels for message previews, call notifications, and session alerts.
var daemonStrings = map[string]map[string]string{
	"en": {
		"you":                 "You",
		"msg_deleted":         "Message deleted",
		"preview_photo":       "📷 Photo",
		"preview_video":       "🎥 Video",
		"preview_voice":       "🎤 Voice message",
		"preview_document":    "📄 Document",
		"preview_sticker":     "✨ Sticker",
		"preview_location":    "📍 Location",
		"preview_contact":     "👤 Contact",
		"incoming_voice_call": "WhatsApp Voice Call",
		"incoming_video_call": "WhatsApp Video Call",
		"stream_replaced":     "Session replaced — tap Reconnect if this was unexpected",
	},
	"pl": {
		"you":                 "Ty",
		"msg_deleted":         "Wiadomość usunięta",
		"preview_photo":       "📷 Zdjęcie",
		"preview_video":       "🎥 Wideo",
		"preview_voice":       "🎤 Wiadomość głosowa",
		"preview_document":    "📄 Dokument",
		"preview_sticker":     "✨ Naklejka",
		"preview_location":    "📍 Lokalizacja",
		"preview_contact":     "👤 Kontakt",
		"incoming_voice_call": "Połączenie głosowe WhatsApp",
		"incoming_video_call": "Połączenie wideo WhatsApp",
		"stream_replaced":     "Sesja przejęta — użyj Połącz ponownie, jeśli to błąd",
	},
}

func trDaemonFor(lang, key string) string {
	dict, ok := daemonStrings[lang]
	if !ok {
		dict = daemonStrings["en"]
	}
	if v, ok := dict[key]; ok {
		return v
	}
	return daemonStrings["en"][key]
}

func trDaemon(key string) string {
	lang, _, _ := DetectSystemLocale()
	return trDaemonFor(lang, key)
}
