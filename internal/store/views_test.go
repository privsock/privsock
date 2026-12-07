package store

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
)

func sampleView(id string) View {
	return View{ID: id, Name: "Prod", Sections: []ViewSection{
		{ID: "s1", Items: []string{"pam:acme:1", "local-1"}},
		{ID: "s2", Name: "DB", Collapsed: true, Items: []string{"pam:acme:2"}},
	}}
}

func TestViewsCRUD(t *testing.T) {
	t.Parallel()
	s, path := openTemp(t)
	if v := s.Views(); v == nil || len(v) != 0 {
		t.Fatalf("expected an empty (non nil) list, got %#v", v)
	}
	if err := s.AddView(sampleView("v1")); err != nil {
		t.Fatal(err)
	}
	if err := s.AddView(View{ID: "v2", Name: "Other"}); err != nil {
		t.Fatal(err)
	}
	got := s.Views()
	if len(got) != 2 || !reflect.DeepEqual(got[0], sampleView("v1")) || got[1].ID != "v2" {
		t.Fatalf("views %+v", got)
	}
	if got[1].Sections == nil {
		t.Fatal("nil sections returned")
	}
	if v, ok := s.View("v1"); !ok || !reflect.DeepEqual(v, sampleView("v1")) {
		t.Fatalf("View(v1) = %+v %v", v, ok)
	}
	if _, ok := s.View("nope"); ok {
		t.Fatal("unknown view found")
	}

	// The returned copies do not share memory with the store.
	got[0].Sections[0].Items[0] = "changed"
	got[0].Sections = append(got[0].Sections, ViewSection{ID: "x"})
	if v, _ := s.View("v1"); !reflect.DeepEqual(v, sampleView("v1")) {
		t.Fatalf("store changed through a copy: %+v", v)
	}

	// Update keeps the position, an unknown view is refused.
	upd := sampleView("v1")
	upd.Name = "Production"
	upd.Sections[0].Items = []string{"local-1", "pam:acme:1"}
	if err := s.UpdateView(upd); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateView(View{ID: "gone", Name: "x"}); !errors.Is(err, ErrViewNotFound) {
		t.Fatalf("update of an unknown view: %v", err)
	}
	if got := s.Views(); got[0].Name != "Production" || got[0].Sections[0].Items[0] != "local-1" || len(got) != 2 {
		t.Fatalf("after update: %+v", got)
	}

	// Current view.
	if err := s.SetCurrentView("v2"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetCurrentView("gone"); !errors.Is(err, ErrViewNotFound) {
		t.Fatalf("unknown current view: %v", err)
	}
	if s.Settings().CurrentView != "v2" {
		t.Fatalf("current view %q", s.Settings().CurrentView)
	}

	// Persistence.
	reopened, err := openPath(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(reopened.Views(), s.Views()) || reopened.Settings().CurrentView != "v2" {
		t.Fatalf("not persisted: %+v %q", reopened.Views(), reopened.Settings().CurrentView)
	}

	// Deleting the current view goes back to the tree; deleting twice is fine.
	if err := s.DeleteView("v2"); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteView("v2"); err != nil {
		t.Fatal(err)
	}
	if len(s.Views()) != 1 || s.Settings().CurrentView != "" {
		t.Fatalf("after delete: %+v %q", s.Views(), s.Settings().CurrentView)
	}
	if d := readDoc(t, path); len(d.Views) != 1 || d.Settings.CurrentView != "" {
		t.Fatalf("on disk after delete: %+v", d)
	}
	if err := s.SetCurrentView(""); err != nil {
		t.Fatal(err)
	}
}

func TestDeleteEntryRemovesItFromViews(t *testing.T) {
	t.Parallel()
	s, path := openTemp(t)
	if err := s.SaveEntry(Entry{ID: "local-1", Protocol: "ssh", Address: "a"}); err != nil {
		t.Fatal(err)
	}
	if err := s.AddView(sampleView("v1")); err != nil {
		t.Fatal(err)
	}
	other := View{ID: "v2", Name: "B", Sections: []ViewSection{{ID: "a", Items: []string{"local-1"}}, {ID: "b", Items: []string{"local-2"}}}}
	if err := s.AddView(other); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteEntry("local-1"); err != nil {
		t.Fatal(err)
	}
	want := [][]string{{"pam:acme:1"}, {"pam:acme:2"}, {}, {"local-2"}}
	var got [][]string
	for _, v := range s.Views() {
		for _, sec := range v.Sections {
			got = append(got, sec.Items)
		}
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("items %v, want %v", got, want)
	}
	reopened, err := openPath(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(reopened.Views(), s.Views()) {
		t.Fatalf("not persisted: %+v", reopened.Views())
	}
}

func TestOlderConfigWithoutViews(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"settings":{"theme":"light"},"entries":[],"favorites":["x"]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := openPath(path)
	if err != nil {
		t.Fatal(err)
	}
	if v := s.Views(); v == nil || len(v) != 0 || s.Settings().CurrentView != "" {
		t.Fatalf("views %#v, current %q", v, s.Settings().CurrentView)
	}
	if err := s.AddView(View{ID: "v1", Name: "A"}); err != nil {
		t.Fatal(err)
	}
	if !s.IsFavorite("x") || s.Settings().Theme != "light" {
		t.Fatal("older data lost")
	}
}

func TestHandEditedViews(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "config.json")
	// Null lists are read as empty ones.
	raw := `{"views":[{"id":"v1","name":"A","sections":null},{"id":"v2","name":"B","sections":[{"id":"s","items":null}]}],"settings":{"currentView":"v2"}}`
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := openPath(path)
	if err != nil {
		t.Fatal(err)
	}
	v := s.Views()
	if len(v) != 2 || v[0].Sections == nil || len(v[0].Sections) != 0 || v[1].Sections[0].Items == nil || s.Settings().CurrentView != "v2" {
		t.Fatalf("views %#v", v)
	}
	// A views field of the wrong type is a corrupted file, like any other field.
	if err := os.WriteFile(path, []byte(`{"views":{"id":1}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := openPath(path); err == nil {
		t.Fatal("corrupted views accepted")
	}
}

func TestFailedSaveKeepsViews(t *testing.T) {
	t.Parallel()
	s, _ := openTemp(t)
	if err := s.AddView(sampleView("v1")); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveEntry(Entry{ID: "local-1", Protocol: "ssh", Address: "a"}); err != nil {
		t.Fatal(err)
	}
	before := s.Views()
	s.mu.Lock()
	s.path = filepath.Join(t.TempDir(), "missing", "config.json")
	s.mu.Unlock()
	upd := sampleView("v1")
	upd.Name = "changed"
	upd.Sections[0].Items = nil
	if err := s.UpdateView(upd); err == nil {
		t.Fatal("update saved")
	}
	if err := s.AddView(View{ID: "v2", Name: "x"}); err == nil {
		t.Fatal("add saved")
	}
	if err := s.DeleteView("v1"); err == nil {
		t.Fatal("delete saved")
	}
	if err := s.DeleteEntry("local-1"); err == nil {
		t.Fatal("entry deleted")
	}
	if err := s.SetCurrentView("v1"); err == nil || s.Settings().CurrentView != "" {
		t.Fatal("current view kept after a failed save")
	}
	if !reflect.DeepEqual(s.Views(), before) {
		t.Fatalf("views changed by failed saves: %+v", s.Views())
	}
}

func TestConcurrentViews(t *testing.T) {
	t.Parallel()
	s, _ := openTemp(t)
	if err := s.AddView(sampleView("v1")); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 10 {
				v := s.Views()[0]
				v.Sections[0].Items = append(v.Sections[0].Items, "x")
				_ = s.UpdateView(v)
				if i%2 == 0 {
					_ = s.DeleteEntry("local-1")
				}
			}
		}()
	}
	wg.Wait()
	if len(s.Views()) != 1 {
		t.Fatalf("views %+v", s.Views())
	}
}
