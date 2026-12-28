package script

import (
	"strings"
	"testing"
	"time"
)

// Numbers and dates come out as people of each language write them.
func TestNumbersAndDatesInALanguage(t *testing.T) {
	e := New(time.Second)
	env := &Env{JSON: map[string]any{"total": 1234.5, "at": "2026-12-05T21:07:09Z"}}
	at := "new Date($json.at)"
	for code, want := range map[string]string{
		`$json.total.toLocaleString('pt-BR')`:                                                 "1.234,5",
		`$json.total.toLocaleString('en-US')`:                                                 "1,234.5",
		`$json.total.toLocaleString()`:                                                        "1,234.5",
		`$json.total.toLocaleString('pt-BR', { minimumFractionDigits: 2 })`:                   "1.234,50",
		`(1234.5678).toLocaleString('en', { maximumFractionDigits: 1, useGrouping: false })`:  "1234.6",
		`$json.total.toLocaleString('pt-BR', { style: 'currency', currency: 'BRL' })`:         "R$ 1.234,50",
		`(-9.9).toLocaleString('pt-BR', { style: 'currency', currency: 'BRL' })`:              "-R$ 9,90",
		`$json.total.toLocaleString('en-US', { style: 'currency', currency: 'USD' })`:         "$1,234.50",
		`$json.total.toLocaleString('de-DE', { style: 'currency', currency: 'EUR' })`:         "1.234,50 €",
		`$json.total.toLocaleString('es-ES', { style: 'currency', currency: 'EUR' })`:         "1.234,50 €",
		`$json.total.toLocaleString('es-MX', { style: 'currency', currency: 'MXN' })`:         "$1,234.50",
		`$json.total.toLocaleString('es-CO', { style: 'currency', currency: 'USD' })`:         "US$ 1.234,50",
		`$json.total.toLocaleString('nl', { style: 'currency', currency: 'EUR' })`:            "€ 1.234,50",
		`(0.256).toLocaleString('pt-BR', { style: 'percent' })`:                               "26%",
		`(0/0).toLocaleString('pt-BR')`:                                                       "NaN",
		`new Intl.NumberFormat('pt-BR', { style: 'currency', currency: 'BRL' }).format('10')`: "R$ 10,00",

		at + `.toLocaleDateString('pt-BR', { timeZone: 'UTC' })`:                                                           "05/12/2026",
		at + `.toLocaleDateString('en-US', { timeZone: 'UTC' })`:                                                           "12/5/2026",
		at + `.toLocaleDateString('en-US', { timeZone: 'UTC', day: '2-digit', month: '2-digit' })`:                         "12/05",
		at + `.toLocaleDateString('en-GB', { timeZone: 'UTC' })`:                                                           "05/12/2026",
		at + `.toLocaleDateString('de-DE', { timeZone: 'UTC' })`:                                                           "05.12.2026",
		at + `.toLocaleDateString('nl-NL', { timeZone: 'UTC' })`:                                                           "05-12-2026",
		at + `.toLocaleDateString('ja-JP', { timeZone: 'UTC' })`:                                                           "2026/12/05",
		at + `.toLocaleDateString('sv-SE', { timeZone: 'UTC' })`:                                                           "2026-12-05",
		at + `.toLocaleString('pt-BR', { timeZone: 'America/Sao_Paulo' })`:                                                 "05/12/2026, 18:07:09",
		at + `.toLocaleString('en-US', { timeZone: 'UTC' })`:                                                               "12/5/2026, 9:07:09 PM",
		at + `.toLocaleTimeString('pt-BR', { timeZone: 'UTC', hour: '2-digit', minute: '2-digit' })`:                       "21:07",
		at + `.toLocaleTimeString('pt-BR', { timeZone: 'UTC', timeStyle: 'short', hour12: true })`:                         "9:07 PM",
		at + `.toLocaleDateString('pt-BR', { timeZone: 'UTC', dateStyle: 'full' })`:                                        "sábado, 5 de dezembro de 2026",
		at + `.toLocaleDateString('pt-BR', { timeZone: 'UTC', dateStyle: 'medium' })`:                                      "5 de dez. de 2026",
		at + `.toLocaleDateString('pt-BR', { timeZone: 'UTC', dateStyle: 'short' })`:                                       "05/12/26",
		at + `.toLocaleDateString('pt-BR', { timeZone: 'UTC', month: 'long' })`:                                            "dezembro",
		at + `.toLocaleDateString('pt-BR', { timeZone: 'UTC', weekday: 'short' })`:                                         "sáb.",
		at + `.toLocaleDateString('es', { timeZone: 'UTC', dateStyle: 'long' })`:                                           "5 de diciembre de 2026",
		at + `.toLocaleDateString('es', { timeZone: 'UTC', dateStyle: 'medium' })`:                                         "5 dic 2026",
		at + `.toLocaleDateString('en-US', { timeZone: 'UTC', dateStyle: 'full' })`:                                        "Saturday, December 5, 2026",
		at + `.toLocaleDateString('en-US', { timeZone: 'UTC', month: 'long', year: 'numeric' })`:                           "December 2026",
		at + `.toLocaleDateString('en-GB', { timeZone: 'UTC', dateStyle: 'long' })`:                                        "5 December 2026",
		at + `.toLocaleString(['pt-BR', 'en'], { timeZone: 'UTC', dateStyle: 'long', timeStyle: 'medium' })`:               "5 de dezembro de 2026, 21:07:09",
		`new Intl.DateTimeFormat('pt-BR', { timeZone: 'UTC' }).format($json.at)`:                                           "05/12/2026",
		`new Intl.DateTimeFormat('pt-BR', { timeZone: 'UTC', dateStyle: 'short', timeStyle: 'short' }).format(` + at + `)`: "05/12/26, 21:07",
		`new Date('no date').toLocaleDateString('pt-BR')`:                                                                  "Invalid Date",
	} {
		got, err := e.Eval(t.Context(), code, env)
		if err != nil {
			t.Errorf("%s: %v", code, err)
			continue
		}
		if s := strings.ReplaceAll(Stringify(got), "\u00a0", " "); s != want {
			t.Errorf("%s = %q, want %q", code, s, want)
		}
	}
	for code, want := range map[string]string{
		`(1).toLocaleString('not a language')`:                            "unknown language",
		`(1).toLocaleString('pt-BR', { style: 'currency' })`:              "money needs its currency",
		`(1).toLocaleString('en', { minimumFractionDigits: 2000000000 })`: "0 to 20 digits",
		`(1).toLocaleString('en', { maximumFractionDigits: -1 })`:         "0 to 20 digits",
		at + `.toLocaleString('pt-BR', { timeZone: 'Brazil' })`:           "unknown time zone",
	} {
		if _, err := e.Eval(t.Context(), code, env); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", code, err, want)
		}
	}
}
