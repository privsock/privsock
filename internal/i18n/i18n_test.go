package i18n

import "testing"

func TestMatchAndResolve(t *testing.T) {
	for tag, want := range map[string]string{"fr-FR": "fr", "de_CH.UTF-8": "de", "EN": "en", "pt-BR": "", "": ""} {
		if got := match(tag); got != want {
			t.Errorf("match(%q) = %q, want %q", tag, got, want)
		}
	}
	if got := Resolve("it"); got != "it" {
		t.Fatalf("configured language ignored: %q", got)
	}
}

func TestTranslate(t *testing.T) {
	savedEN, savedDE := catalogs["en"], catalogs["de"]
	catalogs["en"] = map[string]string{"test.connect": "cannot connect to %s: %w", "test.only_en": "English only"}
	catalogs["de"] = map[string]string{"test.connect": "Verbindung zu %s nicht möglich: %w"}
	defer func() { catalogs["en"], catalogs["de"] = savedEN, savedDE }()
	defer Set("fr")
	Set("en")
	if err := Errorf("test.connect", "srv", errTest); err.Error() != "cannot connect to srv: boom" {
		t.Fatal(err)
	}
	Set("de")
	if err := Errorf("test.connect", "srv", errTest); err.Error() != "Verbindung zu srv nicht möglich: boom" {
		t.Fatal(err)
	}
	if got := T("test.only_en"); got != "English only" {
		t.Fatalf("missing translation must fall back to English, got %q", got)
	}
	if got := T("test.absent"); got != "test.absent" {
		t.Fatalf("unknown key must fall back to itself, got %q", got)
	}
}

type testErr struct{}

func (testErr) Error() string { return "boom" }

var errTest = testErr{}
