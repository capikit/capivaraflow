package domain

import "fmt"

// What an account starts with is named in its language when it is made:
// a workspace and, in every workspace, a first project. From then on the
// names are the person's; nothing renames them.

// Locales are the languages of the interface.
var Locales = []string{"en", "pt-BR", "es"}

var firstNames = map[string]struct{ workspace, project string }{
	"en":    {"%s's workspace", "General"},
	"pt-BR": {"Workspace de %s", "Geral"},
	"es":    {"Espacio de trabajo de %s", "General"},
}

// CheckLocale refuses a language the interface does not have; "" leaves the
// choice open.
func CheckLocale(locale string) error {
	if _, ok := firstNames[locale]; !ok && locale != "" {
		return Invalid("locale", "choose en, pt-BR or es")
	}
	return nil
}

func namesIn(locale string) struct{ workspace, project string } {
	if n, ok := firstNames[locale]; ok {
		return n
	}
	return firstNames["en"]
}

// FirstWorkspaceName names the workspace an account starts with.
func FirstWorkspaceName(locale, person string) string {
	return fmt.Sprintf(namesIn(locale).workspace, person)
}

// FirstProjectName names the project a workspace starts with.
func FirstProjectName(locale string) string { return namesIn(locale).project }
