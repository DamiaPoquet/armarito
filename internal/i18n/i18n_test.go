package i18n

import (
	"testing"
	"time"
)

func TestCatalogKeyParity(t *testing.T) {
	for k, v := range messagesEN {
		esVal, ok := messagesES[k]
		if !ok {
			t.Errorf("missing Spanish translation for key %q", k)
		} else if esVal == "" {
			t.Errorf("empty Spanish translation for key %q", k)
		}
		if v == "" {
			t.Errorf("empty English translation for key %q", k)
		}
	}
	for k := range messagesES {
		if _, ok := messagesEN[k]; !ok {
			t.Errorf("extra Spanish key %q not present in English catalog", k)
		}
	}
}

func TestResolveLanguage(t *testing.T) {
	cases := []struct {
		pref   string
		accept string
		want   string
	}{
		{"es", "en-US,en;q=0.9", "es"},
		{"en", "es-ES,es;q=0.9", "en"},
		{"auto", "es-ES,es;q=0.9,en;q=0.8", "es"},
		{"", "fr-FR,fr;q=0.9,es-MX;q=0.7,en;q=0.5", "es"},
		{"", "en-GB,en;q=0.9,es;q=0.5", "en"},
		{"", "de-DE,de;q=0.9", "en"},
		{"", "", "en"},
	}
	for _, tc := range cases {
		if got := Resolve(tc.pref, tc.accept); got != tc.want {
			t.Fatalf("Resolve(%q, %q) = %q, want %q", tc.pref, tc.accept, got, tc.want)
		}
	}
	if got := Weekday(ES, time.Wednesday); got != "Miércoles" {
		t.Fatalf("Weekday(es, Wed) = %q, want Miércoles", got)
	}
	if got := TxType(ES, "purchase"); got != "Compra" {
		t.Fatalf("TxType(es, purchase) = %q, want Compra", got)
	}
}
