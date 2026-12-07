package main

import (
	"errors"
	"regexp"
	"strings"
	"unicode/utf8"

	"privsock/internal/i18n"
	"privsock/internal/store"
)

// Custom views of the sidebar: named lists of connections in a manual order,
// grouped in sections (store.View). The tree of every target stays the
// default view ("" in Settings.CurrentView).

// Limits of the views (input coming from the interface).
const (
	maxViews        = 100
	maxViewName     = 80   // runes, view and section names
	maxViewSections = 100  // per view
	maxViewItems    = 5000 // connections per view
	maxViewItemID   = 512  // bytes of a connection ID
)

// sectionIDPattern is the form of the section IDs generated here; any other
// ID sent by the interface (a new section) is replaced by a generated one.
var sectionIDPattern = regexp.MustCompile(`^sec-[0-9a-f]{16}$`)

// ListViews returns the custom views, in their order.
func (a *App) ListViews() []store.View { return a.store.Views() }

// SaveView creates (empty ID) or replaces a view, and returns it as saved:
// names trimmed, IDs generated, duplicate and empty items dropped, at least
// one section.
func (a *App) SaveView(v store.View) (store.View, error) {
	v, err := normalizeView(v)
	if err != nil {
		return v, err
	}
	if v.ID == "" {
		if len(a.store.Views()) >= maxViews {
			return v, i18n.Errorf("views.too_many_views", maxViews)
		}
		v.ID = newID("view-")
		return v, a.store.AddView(v)
	}
	if err := a.store.UpdateView(v); err != nil {
		if errors.Is(err, store.ErrViewNotFound) {
			return v, i18n.Error("views.not_found")
		}
		return v, err
	}
	return v, nil
}

// DeleteView removes a view (nothing to do when it does not exist).
func (a *App) DeleteView(id string) error { return a.store.DeleteView(id) }

// SetCurrentView remembers the view shown in the sidebar ("" = every target).
func (a *App) SetCurrentView(id string) error {
	if err := a.store.SetCurrentView(id); err != nil {
		if errors.Is(err, store.ErrViewNotFound) {
			return i18n.Error("views.not_found")
		}
		return err
	}
	return nil
}

// cleanName trims a name and checks its length ("" is left to the caller).
func cleanName(s string) (string, error) {
	s = strings.TrimSpace(strings.ToValidUTF8(s, ""))
	if utf8.RuneCountInString(s) > maxViewName {
		return s, i18n.Errorf("views.name_too_long", maxViewName)
	}
	return s, nil
}

// normalizeView validates a view sent by the interface (see SaveView).
func normalizeView(v store.View) (store.View, error) {
	var err error
	if v.Name, err = cleanName(v.Name); err != nil {
		return v, err
	}
	if v.Name == "" {
		return v, i18n.Error("views.name_required")
	}
	if len(v.Sections) > maxViewSections {
		return v, i18n.Errorf("views.too_many_sections", maxViewSections)
	}
	seenSections := map[string]bool{}
	seenItems := map[string]bool{}
	sections := make([]store.ViewSection, 0, max(1, len(v.Sections)))
	for _, s := range v.Sections {
		if s.Name, err = cleanName(s.Name); err != nil {
			return v, err
		}
		if !sectionIDPattern.MatchString(s.ID) || seenSections[s.ID] {
			s.ID = newID("sec-")
		}
		seenSections[s.ID] = true
		items := make([]string, 0, len(s.Items))
		for _, id := range s.Items {
			id = strings.TrimSpace(id)
			if id == "" || seenItems[id] {
				continue
			}
			if len(id) > maxViewItemID || !utf8.ValidString(id) {
				return v, i18n.Error("views.invalid_item")
			}
			seenItems[id] = true
			items = append(items, id)
		}
		if len(seenItems) > maxViewItems {
			return v, i18n.Errorf("views.too_many_items", maxViewItems)
		}
		s.Items = items
		sections = append(sections, s)
	}
	if len(sections) == 0 {
		sections = append(sections, store.ViewSection{ID: newID("sec-"), Items: []string{}})
	}
	v.Sections = sections
	return v, nil
}
