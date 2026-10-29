package i18n

import (
	"encoding/json"
	"errors"
	"io/fs"
	"path"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strings"
	"testing"
)

// loadLocales reads the embedded catalogs directly (independent of the
// in-memory catalogs, which other tests may replace).
func loadLocales(t *testing.T) map[string]map[string]string {
	t.Helper()
	names, err := fs.Glob(files, "locales/*.json")
	if err != nil || len(names) == 0 {
		t.Fatalf("no catalog embedded: %v", err)
	}
	out := map[string]map[string]string{}
	for _, name := range names {
		raw, err := files.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]string
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Fatalf("%s: invalid JSON: %v", name, err)
		}
		out[strings.TrimSuffix(path.Base(name), ".json")] = m
	}
	return out
}

func TestCatalogsMatchSupportedLanguages(t *testing.T) {
	t.Parallel()
	locales := loadLocales(t)
	var got, want []string
	for lang := range locales {
		got = append(got, lang)
	}
	want = append(want, Supported...)
	sort.Strings(got)
	sort.Strings(want)
	if !slices.Equal(got, want) {
		t.Fatalf("catalogs %v, want one per supported language: %v", got, want)
	}
	if !slices.Contains(Supported, Fallback) {
		t.Fatalf("Fallback %q must be supported: %v", Fallback, Supported)
	}
}

func TestCatalogsSameKeys(t *testing.T) {
	t.Parallel()
	locales := loadLocales(t)
	ref := locales[Fallback]
	if len(ref) == 0 {
		t.Fatalf("empty %s catalog", Fallback)
	}
	for lang, m := range locales {
		for k, v := range m {
			if _, ok := ref[k]; !ok {
				t.Errorf("%s: key %q missing from %s", lang, k, Fallback)
			}
			if strings.TrimSpace(v) == "" {
				t.Errorf("%s: empty translation for %q", lang, k)
			}
		}
		for k := range ref {
			if _, ok := m[k]; !ok {
				t.Errorf("%s: missing translation for %q", lang, k)
			}
		}
	}
}

// verbRE matches fmt verbs (flags, width, precision), %% included.
var verbRE = regexp.MustCompile(`%[-+# 0]*(\d+|\*)?(\.(\d+|\*))?[a-zA-Z%]`)

func verbs(s string) []string { return verbRE.FindAllString(s, -1) }

func TestCatalogsPreservePlaceholders(t *testing.T) {
	t.Parallel()
	locales := loadLocales(t)
	ref := locales["fr"] // reference language
	for lang, m := range locales {
		for k, v := range m {
			// Arguments are positional: same verbs, same order.
			if src, tr := verbs(ref[k]), verbs(v); !slices.Equal(src, tr) {
				t.Errorf("%s: placeholders of %q are %v in fr, translation %q has %v", lang, k, src, v, tr)
			}
			if strings.Count(ref[k], "\n") != strings.Count(v, "\n") {
				t.Errorf("%s: line breaks differ for %q", lang, k)
			}
		}
	}
}

// Keys are "namespace.name" identifiers, never texts.
func TestCatalogKeys(t *testing.T) {
	t.Parallel()
	key := regexp.MustCompile(`^[a-z][a-z0-9_]*(\.[a-z0-9_]+)+$`)
	for k := range loadLocales(t)["fr"] {
		if !key.MatchString(k) {
			t.Errorf("invalid key %q", k)
		}
	}
}

func TestMatch(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"fr": "fr", "fr-FR": "fr", "fr_CA": "fr", "FR-be": "fr",
		"en_US.UTF-8": "en", "en-GB": "en", "  de  ": "de", "de_DE@euro": "de",
		"es.UTF-8": "es", "es-419": "es", "it_IT": "it",
		"pt": "", "pt-BR": "", "zh-Hans": "", "C": "", "POSIX": "", "": "", "-fr": "", "french": "",
	}
	for in, want := range cases {
		if got := match(in); got != want {
			t.Errorf("match(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestResolveConfigured(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{"fr": "fr", "en-US": "en", "de_CH.UTF-8": "de", "ES": "es", "it": "it"} {
		if got := Resolve(in); got != want {
			t.Errorf("Resolve(%q) = %q, want %q", in, got, want)
		}
	}
	// Unsupported or empty: system language or fallback, always a supported one.
	for _, in := range []string{"", "pt", "xx-YY"} {
		if got := Resolve(in); !slices.Contains(Supported, got) {
			t.Errorf("Resolve(%q) = %q, not supported", in, got)
		}
	}
}

// Linux and BSD: the system language comes from the environment only, so it
// can be controlled (not parallel: changes the environment).
func TestResolveFromEnvironment(t *testing.T) {
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		t.Skip("system language not taken from the environment only")
	}
	set := func(language, lcAll, lcMessages, lang string) {
		t.Setenv("LANGUAGE", language)
		t.Setenv("LC_ALL", lcAll)
		t.Setenv("LC_MESSAGES", lcMessages)
		t.Setenv("LANG", lang)
	}
	cases := []struct {
		language, lcAll, lcMessages, lang string
		want                              string
	}{
		{"", "", "", "de_DE.UTF-8", "de"},
		{"pt_BR:es:fr", "", "", "de_DE.UTF-8", "es"}, // LANGUAGE list first, first supported wins
		{"", "it_IT.UTF-8", "", "fr_FR.UTF-8", "it"}, // LC_ALL before LANG
		{"", "", "es_ES", "fr_FR", "es"},             // LC_MESSAGES before LANG
		{"", "C", "POSIX", "fr_FR.UTF-8", "fr"},      // C / POSIX ignored
		{"pt", "C", "", "pt_PT.UTF-8", Fallback},     // nothing supported: fallback
		{"", "", "", "", Fallback},
	}
	for _, c := range cases {
		set(c.language, c.lcAll, c.lcMessages, c.lang)
		if got := Resolve(""); got != c.want {
			t.Errorf("env %+v: Resolve(\"\") = %q, want %q", c, got, c.want)
		}
		if got := Resolve("pt"); got != c.want {
			t.Errorf("env %+v: Resolve(\"pt\") = %q, want %q", c, got, c.want)
		}
		if got := Resolve("de"); got != "de" {
			t.Errorf("configured language must win over the environment: %q", got)
		}
	}
}

// Not parallel: switches the global language.
func TestTfErrorfWithRealCatalog(t *testing.T) {
	defer Set("fr")
	locales := loadLocales(t)
	saved := catalogs
	catalogs = map[string]map[string]string{}
	for lang, m := range locales {
		catalogs[lang] = m
	}
	defer func() { catalogs = saved }()

	const key = "ssh.unable_to_connect_to" // "connexion à %s impossible : %w"
	base := errors.New("timeout")
	for _, lang := range Supported {
		Set(lang)
		if Lang() != lang {
			t.Fatalf("Set(%q) ignored: %q", lang, Lang())
		}
		format := locales[lang][key]
		if format == "" {
			t.Fatalf("%s: %q not translated", lang, key)
		}
		err := Errorf(key, "srv01", base)
		if !errors.Is(err, base) {
			t.Errorf("%s: Errorf must keep %%w wrapping", lang)
		}
		want := strings.Replace(strings.Replace(format, "%s", "srv01", 1), "%w", "timeout", 1)
		if err.Error() != want {
			t.Errorf("%s: Errorf = %q, want %q", lang, err.Error(), want)
		}
		if strings.Contains(err.Error(), "%!") {
			t.Errorf("%s: bad formatting %q", lang, err.Error())
		}
	}

	Set("de")
	if got := Tf("pg.rows_affected_instead_one", 3, "UPDATE t"); got != "3 Zeilen statt einer betroffen, Änderungen zurückgesetzt:\nUPDATE t" {
		t.Errorf("Tf = %q", got)
	}
	if got := Error("test.absent").Error(); got != "test.absent" {
		t.Errorf("Error fallback = %q", got)
	}
	if got := Tf("test.absent %d", 7); got != "test.absent 7" {
		t.Errorf("Tf fallback = %q", got)
	}

	// Unsupported languages leave the current one unchanged.
	Set("pt")
	if Lang() != "de" {
		t.Fatalf("Set(pt) changed the language to %q", Lang())
	}
	Set("en_GB.UTF-8")
	if Lang() != "en" {
		t.Fatalf("Set(en_GB.UTF-8) = %q", Lang())
	}
}

// Every embedded catalog is loaded at start-up.
func TestInitLoadedCatalogs(t *testing.T) {
	t.Parallel()
	for lang := range loadLocales(t) {
		if _, ok := catalogs[lang]; !ok {
			t.Errorf("catalog %s not loaded", lang)
		}
	}
}
