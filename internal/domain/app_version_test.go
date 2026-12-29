package domain

import (
	"reflect"
	"testing"
)

func TestWhatAnAppChanged(t *testing.T) {
	page := func(id, title, path, words string) AppPage {
		return AppPage{ID: id, Title: title, Path: path, Filters: []AppFilter{{ID: NewID(), Kind: "period"}},
			Sections: []AppSection{{ID: NewID(), Blocks: []AppBlock{{ID: NewID(), Type: "text", Props: map[string]any{"text": words}}}}}}
	}
	was := App{Name: "Harbor Coffee", Pages: []AppPage{page("1", "Home", "", "a"), page("2", "Prices", "prices", "b"), page("3", "", "old", "c")}}
	for name, c := range map[string]struct {
		change func(*App)
		want   AppChanges
	}{
		// The same file applied again gives everything new ids.
		"nothing": {func(a *App) {
			a.Pages = []AppPage{page("7", "Home", "", "a"), page("8", "Prices", "prices", "b"), page("9", "", "old", "c")}
		}, AppChanges{}},
		"pages": {func(a *App) {
			a.Pages = []AppPage{page("1", "Home", "", "other"), page("2", "Prices", "cost", "b"), page("4", "Contact", "contact", "d")}
		}, AppChanges{Added: []string{"Contact"}, Changed: []string{"Home", "Prices"}, Removed: []string{"/old"}}},
		"the order": {func(a *App) { a.Pages = []AppPage{was.Pages[1], was.Pages[0], was.Pages[2]} }, AppChanges{Order: true}},
		"the theme": {func(a *App) { a.Theme.Accent = "#0a84c6" }, AppChanges{Look: true}},
		"the icon":  {func(a *App) { a.Icon = "/icon-512.png" }, AppChanges{Details: true}},
		"a page in the place of another": {func(a *App) {
			a.Pages = []AppPage{page("1", "Start", "start", "a"), page("4", "Home", "", "e"), was.Pages[1], was.Pages[2]}
		}, AppChanges{Added: []string{"Home"}, Changed: []string{"Start"}}},
	} {
		is := was
		c.change(&is)
		if got := is.ChangedFrom(was); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %+v, want %+v", name, got, c.want)
		}
		if is.SameShape(was) != reflect.DeepEqual(c.want, AppChanges{}) {
			t.Errorf("%s: SameShape says %v", name, is.SameShape(was))
		}
	}
}
