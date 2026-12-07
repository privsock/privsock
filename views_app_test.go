package main

import (
	"reflect"
	"regexp"
	"strings"
	"testing"

	"privsock/internal/i18n"
	"privsock/internal/store"
)

func TestViewsBindings(t *testing.T) {
	a := newTestApp(t)
	if v := a.ListViews(); v == nil || len(v) != 0 {
		t.Fatalf("expected an empty (non nil) list, got %#v", v)
	}

	// Validation.
	_, err := a.SaveView(store.View{Name: "   "})
	wantErr(t, err, i18n.T("views.name_required"))
	_, err = a.SaveView(store.View{Name: strings.Repeat("é", maxViewName+1)})
	wantErr(t, err, i18n.Tf("views.name_too_long", maxViewName))
	_, err = a.SaveView(store.View{Name: "A", Sections: []store.ViewSection{{Name: strings.Repeat("x", maxViewName+1)}}})
	wantErr(t, err, i18n.Tf("views.name_too_long", maxViewName))
	_, err = a.SaveView(store.View{Name: "A", Sections: make([]store.ViewSection, maxViewSections+1)})
	wantErr(t, err, i18n.Tf("views.too_many_sections", maxViewSections))
	_, err = a.SaveView(store.View{Name: "A", Sections: []store.ViewSection{{Items: []string{strings.Repeat("x", maxViewItemID+1)}}}})
	wantErr(t, err, i18n.T("views.invalid_item"))
	many := make([]string, maxViewItems+1)
	for i := range many {
		many[i] = "local-" + string(rune('a'+i%26)) + strings.Repeat("x", i/26)
	}
	_, err = a.SaveView(store.View{Name: "A", Sections: []store.ViewSection{{Items: many}}})
	wantErr(t, err, i18n.Tf("views.too_many_items", maxViewItems))
	// A client cannot choose the ID of a new view.
	_, err = a.SaveView(store.View{ID: "view-mine", Name: "A"})
	wantErr(t, err, i18n.T("views.not_found"))
	if len(a.ListViews()) != 0 {
		t.Fatalf("invalid views saved: %+v", a.ListViews())
	}

	// Creation: trimmed name, generated IDs, one unnamed section.
	v, err := a.SaveView(store.View{Name: "  Prod  "})
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^view-[0-9a-f]{16}$`).MatchString(v.ID) || v.Name != "Prod" {
		t.Fatalf("created view %+v", v)
	}
	if len(v.Sections) != 1 || v.Sections[0].Name != "" || v.Sections[0].Items == nil || !sectionIDPattern.MatchString(v.Sections[0].ID) {
		t.Fatalf("first section %+v", v.Sections)
	}

	// Update: items trimmed and deduplicated across sections, new or
	// duplicate section IDs replaced, existing ones kept.
	keep := v.Sections[0].ID
	v.Sections[0].Items = []string{" pam:acme:1 ", "local-1", "", "pam:acme:1"}
	v.Sections = append(v.Sections,
		store.ViewSection{ID: "new-1", Name: " DB ", Collapsed: true, Items: []string{"local-1", "pam:acme:2"}},
		store.ViewSection{ID: keep, Name: "Dup"},
	)
	saved, err := a.SaveView(v)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Sections[0].ID != keep || !reflect.DeepEqual(saved.Sections[0].Items, []string{"pam:acme:1", "local-1"}) {
		t.Fatalf("first section %+v", saved.Sections[0])
	}
	s1, s2 := saved.Sections[1], saved.Sections[2]
	if s1.ID == "new-1" || !sectionIDPattern.MatchString(s1.ID) || s1.Name != "DB" || !s1.Collapsed || !reflect.DeepEqual(s1.Items, []string{"pam:acme:2"}) {
		t.Fatalf("second section %+v", s1)
	}
	if s2.ID == keep || !sectionIDPattern.MatchString(s2.ID) || len(s2.Items) != 0 {
		t.Fatalf("third section %+v", s2)
	}
	if got := a.ListViews(); len(got) != 1 || !reflect.DeepEqual(got[0], saved) {
		t.Fatalf("listed %+v, want %+v", got, saved)
	}

	// Duplicate (what the interface does: the same view without IDs).
	dup := saved
	dup.ID, dup.Name = "", "Prod (2)"
	dup.Sections = append([]store.ViewSection(nil), saved.Sections...)
	for i := range dup.Sections {
		dup.Sections[i].ID = ""
	}
	copied, err := a.SaveView(dup)
	if err != nil {
		t.Fatal(err)
	}
	if copied.ID == saved.ID || copied.Sections[0].ID == keep || !reflect.DeepEqual(copied.Sections[1].Items, saved.Sections[1].Items) {
		t.Fatalf("duplicate %+v", copied)
	}

	// Current view, kept in the settings.
	if err := a.SetCurrentView(copied.ID); err != nil {
		t.Fatal(err)
	}
	wantErr(t, a.SetCurrentView("view-unknown"), i18n.T("views.not_found"))
	if a.GetSettings().CurrentView != copied.ID {
		t.Fatalf("current view %q", a.GetSettings().CurrentView)
	}

	// Deleting a local entry removes it from the views.
	e, err := a.SaveEntry(store.Entry{Protocol: "ssh", Address: "srv"})
	if err != nil {
		t.Fatal(err)
	}
	saved.Sections[0].Items = append(saved.Sections[0].Items, e.ID)
	if _, err := a.SaveView(saved); err != nil {
		t.Fatal(err)
	}
	if err := a.DeleteEntry(e.ID); err != nil {
		t.Fatal(err)
	}
	if items := a.ListViews()[0].Sections[0].Items; !reflect.DeepEqual(items, []string{"pam:acme:1", "local-1"}) {
		t.Fatalf("items after entry deletion %v", items)
	}

	// Deleting the current view goes back to every target.
	if err := a.DeleteView(copied.ID); err != nil {
		t.Fatal(err)
	}
	if len(a.ListViews()) != 1 || a.GetSettings().CurrentView != "" {
		t.Fatalf("after delete: %+v %q", a.ListViews(), a.GetSettings().CurrentView)
	}
	// An update of a deleted view does not bring it back.
	_, err = a.SaveView(copied)
	wantErr(t, err, i18n.T("views.not_found"))

	// Kept across restarts.
	b := openApp(t)
	if got := b.ListViews(); len(got) != 1 || got[0].ID != saved.ID {
		t.Fatalf("after reopening: %+v", got)
	}
}

func TestViewsLimit(t *testing.T) {
	a := newTestApp(t)
	for range maxViews {
		if _, err := a.SaveView(store.View{Name: "v"}); err != nil {
			t.Fatal(err)
		}
	}
	_, err := a.SaveView(store.View{Name: "one more"})
	wantErr(t, err, i18n.Tf("views.too_many_views", maxViews))
}
