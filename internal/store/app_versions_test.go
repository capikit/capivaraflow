package store

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/uptrace/bun"

	"capivaraflow/internal/domain"
)

// versioned is an app whose saves happen when the test says.
type versioned struct {
	t   *testing.T
	st  *Store
	app *domain.App
}

func text(title, path, words string) domain.AppPage {
	return domain.AppPage{Title: title, Path: path, Blocks: []domain.AppBlock{{Type: "text", Props: map[string]any{"text": words}}}}
}

// save records the app with these pages, changed by who, from source, at.
func (v *versioned) save(who, source string, at time.Time, change func(*domain.App)) {
	v.t.Helper()
	is := domain.App{ID: "app-1", WorkspaceID: "ws-1", Name: "Harbor Coffee", Slug: "harbor"}
	if v.app != nil {
		is = *v.app
		is.Pages = append([]domain.AppPage(nil), v.app.Pages...)
	}
	change(&is)
	if err := is.Normalize(); err != nil {
		v.t.Fatal(err)
	}
	ctx := domain.WithRevisionInfo(context.Background(), domain.RevisionInfo{Source: source, Actor: who})
	if err := v.st.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		return recordAppVersion(ctx, tx, v.app, is, at)
	}); err != nil {
		v.t.Fatal(err)
	}
	is.UpdatedAt = at
	v.app = &is
}

// is checks the versions kept, newest first: "number source actor words",
// words being the text of the first page.
func (v *versioned) is(want ...string) {
	v.t.Helper()
	list, err := v.st.AppVersions(context.Background(), "app-1")
	if err != nil {
		v.t.Fatal(err)
	}
	var got []string
	for i, x := range list {
		full, err := v.st.AppVersion(context.Background(), *v.app, x.Number)
		if err != nil {
			v.t.Fatal(err)
		}
		if x.App != nil || full.App == nil || x.Current != (i == 0) || full.Current != (i == 0) {
			v.t.Errorf("version %d: in the list %+v, alone %+v", x.Number, x, full)
		}
		got = append(got, fmt.Sprintf("%d %s %s %v", x.Number, x.Source, x.Actor, full.App.Pages[0].AllBlocks()[0].Props["text"]))
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		v.t.Errorf("the versions are\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func words(w string) func(*domain.App) {
	return func(a *domain.App) { a.Pages = []domain.AppPage{text("Home", "", w)} }
}

// What one person does in one go is one version, and what the app was before
// it stays; somebody else's change, or one made another way, is another.
func TestAppVersionsAreWhatAPersonWouldCount(t *testing.T) {
	v := &versioned{t: t, st: newStore(t)}
	at := time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC)
	min := func(n int) time.Time { return at.Add(time.Duration(n) * time.Minute) }

	v.save("ana", domain.RevisionForm, min(0), words("a"))
	v.save("ana", domain.RevisionForm, min(1), words("ab"))
	v.save("ana", domain.RevisionForm, min(9), words("abc"))
	v.is("1 form ana abc")
	// The assistant builds the rest for Ana, page by page.
	for i := range 45 {
		v.save("ana", domain.RevisionAssistant, min(10).Add(time.Duration(i)*20*time.Second), func(a *domain.App) {
			a.Pages = append(a.Pages, text(fmt.Sprintf("Page %d", i+1), fmt.Sprintf("p%d", i+1), "long"))
		})
	}
	v.is("2 assistant ana abc", "1 form ana abc")
	list, _ := v.st.AppVersions(t.Context(), "app-1")
	if c := list[0].Changes; len(c.Added) != 45 || c.Added[0] != "Page 1" || len(c.Changed)+len(c.Removed) > 0 || c.Look || c.Details || c.Order {
		t.Errorf("what the assistant changed: %+v", c)
	}
	// Somebody else, then Ana again; a save that changes nothing is none.
	v.save("bruno", domain.RevisionForm, min(26), words("bruno's"))
	v.save("bruno", domain.RevisionForm, min(27), words("bruno's"))
	v.save("ana", domain.RevisionForm, min(28), words("ana's"))
	v.is("4 form ana ana's", "3 form bruno bruno's", "2 assistant ana abc", "1 form ana abc")
	// After a pause, or an hour of work, a new one begins.
	v.save("ana", domain.RevisionForm, min(39), words("after a pause"))
	for m := 45; m <= 110; m += 5 {
		v.save("ana", domain.RevisionForm, min(m), words(fmt.Sprint("minute ", m)))
	}
	v.is("6 form ana minute 110", "5 form ana minute 95", "4 form ana ana's", "3 form bruno bruno's", "2 assistant ana abc", "1 form ana abc")
	// Undone, the work leaves no version of its own.
	v.save("bruno", domain.RevisionCLI, min(111), words("a mistake"))
	v.save("bruno", domain.RevisionCLI, min(112), words("minute 110"))
	v.is("6 form ana minute 110", "5 form ana minute 95", "4 form ana ana's", "3 form bruno bruno's", "2 assistant ana abc", "1 form ana abc")
}

// Who can open an app and what it is called in files are not what a version
// is about, and going back changes neither.
func TestAppVersionsLeaveTheAddressAlone(t *testing.T) {
	v := &versioned{t: t, st: newStore(t)}
	at := time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC)
	v.save("ana", domain.RevisionForm, at, words("a"))
	v.save("bruno", domain.RevisionForm, at, func(a *domain.App) { a.Access, a.Slug, a.ProjectID = domain.AppPublic, "coffee", "p1" })
	v.is("1 form ana a")
	v.save("bruno", domain.RevisionForm, at, func(a *domain.App) { a.Name = "Harbor" })
	was, err := v.st.AppVersion(t.Context(), *v.app, 1)
	if err != nil || was.App.Name != "Harbor Coffee" || was.App.Access != domain.AppPublic || was.App.Slug != "coffee" || was.App.ProjectID != "p1" || was.App.ID != "app-1" {
		t.Errorf("%v: going back would make it %+v", err, was.App)
	}
	if _, err := v.st.AppVersion(t.Context(), *v.app, 9); err != domain.ErrNotFound {
		t.Errorf("a version that is not there: %v", err)
	}
}

// An app keeps its last versions, fewer when they are large, and always the
// one before.
func TestAppVersionsKept(t *testing.T) {
	at := time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC)
	for _, c := range []struct{ size, kept int }{{10, domain.AppVersionsKept}, {domain.AppVersionsBytes / 10, 9}, {domain.AppVersionsBytes, 2}} {
		v := &versioned{t: t, st: newStore(t)}
		for i := range domain.AppVersionsKept + 5 {
			v.save(fmt.Sprint("person ", i%2), domain.RevisionForm, at, words(fmt.Sprint(i, strings.Repeat("x", c.size))))
			if c.size > 10 && i > 12 {
				break
			}
		}
		list, err := v.st.AppVersions(t.Context(), "app-1")
		if err != nil || len(list) != c.kept || list[0].Number != list[len(list)-1].Number+c.kept-1 {
			t.Errorf("of %d bytes each: %d versions, want %d (%v)", c.size, len(list), c.kept, err)
		}
	}
}

// Through SaveApp: a new app has a version from the start, one saved before
// versions were kept gets what it was as the first, and they go with it.
func TestAppVersionsOfAnAppSavedBefore(t *testing.T) {
	ctx := t.Context()
	st := newStore(t)
	ana := &domain.User{Email: "ana@example.com", Name: "Ana Lima"}
	ws, err := st.Bootstrap(ctx, ana, "Main")
	if err != nil {
		t.Fatal(err)
	}
	a, err := st.SaveApp(ctx, domain.App{WorkspaceID: ws.ID, Name: "Harbor Coffee", Pages: []domain.AppPage{text("Home", "", "a")}})
	if err != nil {
		t.Fatal(err)
	}
	list, err := st.AppVersions(ctx, a.ID)
	if err != nil || len(list) != 1 || list[0].Source != domain.RevisionAPI || len(list[0].Changes.Added) != 1 {
		t.Fatalf("a new app: %+v %v", list, err)
	}
	if _, err := st.db.NewDelete().Model((*appVersionRow)(nil)).Where("app_id = ?", a.ID).Exec(ctx); err != nil {
		t.Fatal(err)
	}
	was := a
	a.Pages = []domain.AppPage{text("Home", "", "b")}
	if a, err = st.SaveApp(domain.WithRevisionInfo(ctx, domain.RevisionInfo{Source: domain.RevisionForm, Actor: ana.ID}), a); err != nil {
		t.Fatal(err)
	}
	if list, err = st.AppVersions(ctx, a.ID); err != nil || len(list) != 2 {
		t.Fatalf("%+v %v", list, err)
	}
	if n := list[0]; n.ActorName != "Ana Lima" || !n.Current || len(n.Changes.Changed) != 1 || n.Changes.Changed[0] != "Home" {
		t.Errorf("the change: %+v", n)
	}
	if f := list[1]; f.Source != "" || f.Actor != "" || !f.UpdatedAt.Equal(was.UpdatedAt) {
		t.Errorf("what it was before: %+v", f)
	}
	if err := st.DeleteApp(ctx, ws.ID, a.ID); err != nil {
		t.Fatal(err)
	}
	if list, _ = st.AppVersions(ctx, a.ID); len(list) != 0 {
		t.Errorf("a deleted app keeps %d versions", len(list))
	}
}
