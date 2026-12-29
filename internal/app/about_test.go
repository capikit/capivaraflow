package app

import (
	"context"
	"path/filepath"
	"testing"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/store"
)

// Only an app anyone may open tells its name to who has not signed in.
func TestAboutApp(t *testing.T) {
	st, err := store.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	if _, err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	a := &App{Store: st}
	for access, want := range map[string]string{"public": "Shop", "internal": ""} {
		app, err := st.SaveApp(ctx, domain.App{WorkspaceID: "w", Name: "Shop", Slug: "shop-" + access, Description: "What we sell", Access: access,
			Pages: []domain.AppPage{{Title: "Home"}, {Title: "Prices", Path: "prices", Summary: "What each thing costs"}, {Title: "Contact", Path: "contact"}}})
		if err != nil {
			t.Fatal(err)
		}
		if name, about := a.aboutApp(ctx, app.ID, ""); name != want || (about != "") != (want != "") {
			t.Errorf("%s: %q %q", access, name, about)
		}
		if want == "" {
			continue
		}
		// Each page has a title of its own, and says what it is about.
		for path, want := range map[string][2]string{"prices": {"Prices · Shop", "What each thing costs"}, "contact": {"Contact · Shop", "What we sell"}, "nothing": {"Shop", "What we sell"}} {
			if name, about := a.aboutApp(ctx, app.ID, path); name != want[0] || about != want[1] {
				t.Errorf("%s: %q %q", path, name, about)
			}
		}
	}
	if name, _ := a.aboutApp(ctx, "missing", ""); name != "" {
		t.Error("an app that does not exist")
	}
}
