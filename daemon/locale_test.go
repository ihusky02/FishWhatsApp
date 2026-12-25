package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseLocaleString(t *testing.T) {
	cases := []struct {
		raw         string
		wantLang    string
		wantCountry string
	}{
		{"pl_PL.UTF-8", "pl", "PL"},
		{"en_GB.UTF-8", "en", "GB"},
		{"de_DE@euro", "de", "DE"},
		{"fi", "fi", "FI"},
		{"pl:en_US", "pl", "PL"},
		{"C.UTF-8", "en", "US"},
		{"POSIX", "en", "US"},
		{"", "en", "US"},
	}
	for _, tc := range cases {
		lang, country := parseLocaleString(tc.raw)
		if lang != tc.wantLang || country != tc.wantCountry {
			t.Errorf("parseLocaleString(%q) = (%q, %q), want (%q, %q)", tc.raw, lang, country, tc.wantLang, tc.wantCountry)
		}
	}
}

func TestDetectRawLocaleFallsBackToLocaleConf(t *testing.T) {
	dir := t.TempDir()
	conf := filepath.Join(dir, "locale.conf")
	if err := os.WriteFile(conf, []byte("# Sailfish locale\nLANG=\"de_DE.UTF-8\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	getenv := func(k string) string {
		if k == "LANG" {
			return "C.UTF-8"
		}
		return ""
	}
	raw := detectRawLocaleFrom(getenv, []string{conf})
	lang, country := parseLocaleString(raw)
	if lang != "de" || country != "DE" {
		t.Fatalf("got (%q, %q), want (de, DE)", lang, country)
	}
}

func TestTrDaemonFallbackToEnglish(t *testing.T) {
	if got := trDaemonFor("pl", "incoming_voice_call"); got != "Połączenie głosowe WhatsApp" {
		t.Fatalf("pl mismatch: %q", got)
	}
	if got := trDaemonFor("en", "incoming_voice_call"); got != "WhatsApp Voice Call" {
		t.Fatalf("en mismatch: %q", got)
	}
	if got := trDaemonFor("fi", "incoming_voice_call"); got != "WhatsApp Voice Call" {
		t.Fatalf("fallback mismatch: %q", got)
	}
}
