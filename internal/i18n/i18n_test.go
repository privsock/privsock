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
	saved := catalogs["en"]
	catalogs["en"] = map[string]string{"connexion à %s impossible : %w": "cannot connect to %s: %w"}
	defer func() { catalogs["en"] = saved }()
	defer Set(Source)
	Set("en")
	err := Errorf("connexion à %s impossible : %w", "srv", errTest)
	if err.Error() != "cannot connect to srv: boom" {
		t.Fatal(err)
	}
	if T("absent du catalogue") != "absent du catalogue" {
		t.Fatal("missing translations must fall back to the source")
	}
}

type testErr struct{}

func (testErr) Error() string { return "boom" }

var errTest = testErr{}
