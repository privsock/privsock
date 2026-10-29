// Package i18n translates the messages produced by the Go side (errors,
// session states…) shown in the UI. The code uses text keys
// ("namespace.name"), translated by the catalogs locales/<lang>.json (French
// is the reference language, kept in sync by scripts/i18n.py).
//
// Use T for plain strings and Tf / Errorf when the message has fmt verbs; the
// key must be a string literal so that scripts/i18n.py can find it. Messages
// built at package initialisation are not translated: translate at the point
// of use.
package i18n

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
)

// Fallback is used when the system language is not supported.
const Fallback = "en"

// Supported languages, in the order shown in the settings.
var Supported = []string{"fr", "en", "de", "es", "it"}

//go:embed locales/*.json
var files embed.FS

var (
	catalogs = map[string]map[string]string{}
	current  atomic.Value // string
)

func init() {
	current.Store(Fallback)
	for _, lang := range Supported {
		data, err := files.ReadFile("locales/" + lang + ".json")
		if err != nil {
			continue
		}
		var m map[string]string
		if json.Unmarshal(data, &m) == nil {
			catalogs[lang] = m
		}
	}
}

// Resolve returns the language to use: the configured one when supported,
// otherwise the system language, otherwise Fallback.
func Resolve(configured string) string {
	if lang := match(configured); lang != "" {
		return lang
	}
	for _, tag := range systemLanguages() {
		if lang := match(tag); lang != "" {
			return lang
		}
	}
	return Fallback
}

// match maps a language tag ("fr-FR", "de_CH.UTF-8"…) to a supported language.
func match(tag string) string {
	tag = strings.ToLower(strings.TrimSpace(tag))
	if i := strings.IndexAny(tag, "-_.@"); i >= 0 {
		tag = tag[:i]
	}
	for _, lang := range Supported {
		if tag == lang {
			return lang
		}
	}
	return ""
}

// Set selects the language of the messages.
func Set(lang string) {
	if match(lang) != "" {
		current.Store(match(lang))
	}
}

// Lang returns the current language.
func Lang() string { return current.Load().(string) }

// T translates a text key: current language, then Fallback, then the key
// itself.
func T(key string) string {
	if tr := catalogs[Lang()][key]; tr != "" {
		return tr
	}
	if tr := catalogs[Fallback][key]; tr != "" {
		return tr
	}
	return key
}

// Tf translates a format string, then formats it.
func Tf(format string, args ...any) string { return fmt.Sprintf(T(format), args...) }

// Errorf is fmt.Errorf with a translated format (%w is kept).
func Errorf(format string, args ...any) error { return fmt.Errorf(T(format), args...) }

// Error is errors.New with a translated message.
func Error(src string) error { return errors.New(T(src)) }
