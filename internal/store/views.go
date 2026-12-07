package store

import (
	"errors"
	"slices"
)

// View is a user-defined list of connections in a manual order, shown in the
// sidebar instead of the tree. Its sections keep the order chosen by the user.
type View struct {
	ID       string        `json:"id"`
	Name     string        `json:"name"`
	Sections []ViewSection `json:"sections"`
}

// ViewSection is a group of a view; Items are connection IDs
// ("pam:<tenant>:<asset ID>" or local entry IDs), in their display order.
type ViewSection struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"` // "" for the unnamed (first) section
	Collapsed bool     `json:"collapsed"`
	Items     []string `json:"items"`
}

// cloneViews deep-copies views, with non-nil sections and items (older or
// hand-edited files may have null lists).
func cloneViews(in []View) []View {
	if in == nil {
		return nil
	}
	out := make([]View, len(in))
	for i, v := range in {
		v.Sections = cloneSections(v.Sections)
		out[i] = v
	}
	return out
}

func cloneSections(in []ViewSection) []ViewSection {
	out := make([]ViewSection, len(in))
	for i, s := range in {
		s.Items = slices.Clone(s.Items)
		if s.Items == nil {
			s.Items = []string{}
		}
		out[i] = s
	}
	return out
}

// Views returns a copy of the views, in their saved order (never nil).
func (s *Store) Views() []View {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := cloneViews(s.data.Views)
	if out == nil {
		out = []View{}
	}
	return out
}

// View returns the view with the given ID.
func (s *Store) View(id string) (View, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.data.Views, func(v View) bool { return v.ID == id })
	if i < 0 {
		return View{}, false
	}
	return cloneViews(s.data.Views[i : i+1])[0], true
}

// DeleteView removes a view; the current view falls back to the tree when it
// was this one.
func (s *Store) DeleteView(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.update(func(d *Data) {
		d.Views = slices.DeleteFunc(d.Views, func(v View) bool { return v.ID == id })
		if d.Settings.CurrentView == id {
			d.Settings.CurrentView = ""
		}
	})
}

// removeFromViews drops a connection ID from every view section.
func (d *Data) removeFromViews(id string) {
	for vi := range d.Views {
		for si := range d.Views[vi].Sections {
			sec := &d.Views[vi].Sections[si]
			sec.Items = slices.DeleteFunc(sec.Items, func(x string) bool { return x == id })
		}
	}
}

// ErrViewNotFound is returned when updating a view that does not exist (any more).
var ErrViewNotFound = errors.New("view not found")

// AddView appends a new view. The caller validates it and gives it a unique ID.
func (s *Store) AddView(view View) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	view.Sections = cloneSections(view.Sections)
	return s.update(func(d *Data) { d.Views = append(d.Views, view) })
}

// UpdateView replaces an existing view (ErrViewNotFound when it is gone).
func (s *Store) UpdateView(view View) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.data.Views, func(v View) bool { return v.ID == view.ID })
	if i < 0 {
		return ErrViewNotFound
	}
	view.Sections = cloneSections(view.Sections)
	return s.update(func(d *Data) { d.Views[i] = view })
}

// SetCurrentView records the view shown in the sidebar ("" = the tree);
// ErrViewNotFound for an unknown view.
func (s *Store) SetCurrentView(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if id != "" && !slices.ContainsFunc(s.data.Views, func(v View) bool { return v.ID == id }) {
		return ErrViewNotFound
	}
	return s.update(func(d *Data) { d.Settings.CurrentView = id })
}
