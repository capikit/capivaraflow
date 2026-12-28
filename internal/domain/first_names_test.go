package domain

import "testing"

func TestFirstNames(t *testing.T) {
	for _, c := range []struct{ locale, workspace, project string }{
		{"en", "Ana Lima's workspace", "General"},
		{"pt-BR", "Workspace de Ana Lima", "Geral"},
		{"es", "Espacio de trabajo de Ana Lima", "General"},
		{"", "Ana Lima's workspace", "General"},
		{"fr", "Ana Lima's workspace", "General"},
	} {
		if got := FirstWorkspaceName(c.locale, "Ana Lima"); got != c.workspace {
			t.Errorf("workspace in %q: %q", c.locale, got)
		}
		if got := FirstProjectName(c.locale); got != c.project {
			t.Errorf("project in %q: %q", c.locale, got)
		}
	}
	for _, l := range append([]string{""}, Locales...) {
		if err := CheckLocale(l); err != nil {
			t.Errorf("%q: %v", l, err)
		}
	}
	if CheckLocale("pt") == nil || CheckLocale("a language that does not exist") == nil {
		t.Error("a language the interface does not have was taken")
	}
}
