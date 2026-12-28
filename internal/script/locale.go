package script

import (
	"errors"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/dop251/goja"
	"golang.org/x/text/currency"
	"golang.org/x/text/language"
	"golang.org/x/text/message"
	"golang.org/x/text/number"
)

// Numbers and dates as people of a language write them: what JavaScript has in
// toLocaleString and Intl, which the engine lacks. Names of months and days
// are known in English, Portuguese and Spanish; in other languages a date is
// written with numbers.

// intl is the older way to ask for the same.
var intl = goja.MustCompile("intl.js", `globalThis.Intl = {
	NumberFormat: function (l, o) { return { format: (n) => Number(n).toLocaleString(l, o) } },
	DateTimeFormat: function (l, o) { return { format: (d) => {
		const at = d === undefined ? new Date() : new Date(d);
		return o && (o.hour || o.minute || o.timeStyle) ? at.toLocaleString(l, o) : at.toLocaleDateString(l, o);
	} } },
}`, true)

// localeOptions are the options of toLocaleString that count here.
type localeOptions struct {
	Style                 string `json:"style"`
	Currency              string `json:"currency"`
	UseGrouping           *bool  `json:"useGrouping"`
	MinimumFractionDigits *int   `json:"minimumFractionDigits"`
	MaximumFractionDigits *int   `json:"maximumFractionDigits"`

	TimeZone  string `json:"timeZone"`
	DateStyle string `json:"dateStyle"`
	TimeStyle string `json:"timeStyle"`
	Weekday   string `json:"weekday"`
	Year      string `json:"year"`
	Month     string `json:"month"`
	Day       string `json:"day"`
	Hour      string `json:"hour"`
	Minute    string `json:"minute"`
	Second    string `json:"second"`
	Hour12    *bool  `json:"hour12"`
}

// installLocales gives numbers, dates and Intl their ways of a language.
func installLocales(rt *goja.Runtime) {
	read := func(call goja.FunctionCall) (language.Tag, localeOptions) {
		name := ""
		if v := call.Argument(0); !goja.IsUndefined(v) && !goja.IsNull(v) {
			if list, ok := v.Export().([]any); ok && len(list) > 0 {
				name = Stringify(list[0])
			} else {
				name = v.String()
			}
		}
		tag := language.AmericanEnglish
		if name != "" {
			t, err := language.Parse(name)
			if err != nil {
				panic(rt.NewTypeError("unknown language %q (write it like pt-BR)", name))
			}
			tag = t
		}
		var o localeOptions
		if v := call.Argument(1); !goja.IsUndefined(v) && !goja.IsNull(v) {
			if err := rt.ExportTo(v, &o); err != nil {
				panic(rt.NewTypeError("the options to write a number or a date: %v", err))
			}
		}
		return tag, o
	}
	set := func(kind, name string, f func(goja.FunctionCall) goja.Value) {
		proto := rt.Get(kind).ToObject(rt).Get("prototype").ToObject(rt)
		_ = proto.DefineDataProperty(name, rt.ToValue(f), goja.FLAG_TRUE, goja.FLAG_TRUE, goja.FLAG_FALSE)
	}
	set("Number", "toLocaleString", func(call goja.FunctionCall) goja.Value {
		tag, o := read(call)
		s, err := localeNumber(call.This.ToFloat(), tag, o)
		if err != nil {
			panic(rt.NewTypeError(err.Error()))
		}
		return rt.ToValue(s)
	})
	for name, parts := range map[string][2]bool{"toLocaleDateString": {true, false}, "toLocaleTimeString": {false, true}, "toLocaleString": {true, true}} {
		set("Date", name, func(call goja.FunctionCall) goja.Value {
			at, ok := call.This.Export().(time.Time)
			if !ok {
				return rt.ToValue("Invalid Date")
			}
			tag, o := read(call)
			if o.TimeZone != "" {
				loc, err := time.LoadLocation(o.TimeZone)
				if err != nil {
					panic(rt.NewTypeError("unknown time zone %q (use names like UTC or America/Sao_Paulo)", o.TimeZone))
				}
				at = at.In(loc)
			}
			return rt.ToValue(localeDate(at, tag, o, parts[0], parts[1]))
		})
	}
	_, _ = rt.RunProgram(intl)
}

func localeNumber(v float64, tag language.Tag, o localeOptions) (string, error) {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return strconv.FormatFloat(v, 'g', -1, 64), nil
	}
	least, most := 0, 3
	var unit currency.Unit
	switch o.Style {
	case "currency":
		var err error
		if unit, err = currency.ParseISO(o.Currency); err != nil {
			return "", errCurrency(o.Currency)
		}
		least, _ = currency.Standard.Rounding(unit)
		most = least
	case "percent":
		v, most = v*100, 0
	}
	for _, digits := range []*int{o.MinimumFractionDigits, o.MaximumFractionDigits} {
		if digits != nil && (*digits < 0 || *digits > 20) {
			return "", errors.New("a number is written with 0 to 20 digits after the comma")
		}
	}
	if o.MinimumFractionDigits != nil {
		least = *o.MinimumFractionDigits
		most = max(most, least)
	}
	if o.MaximumFractionDigits != nil {
		most = *o.MaximumFractionDigits
		least = min(least, most)
	}
	opts := []number.Option{number.MinFractionDigits(least), number.MaxFractionDigits(most)}
	if o.UseGrouping != nil && !*o.UseGrouping {
		opts = append(opts, number.NoSeparator())
	}
	p := message.NewPrinter(tag)
	sign := ""
	if v < 0 {
		sign, v = "-", -v
	}
	text := p.Sprint(number.Decimal(v, opts...))
	switch o.Style {
	case "currency":
		symbol := strings.TrimSpace(p.Sprint(currency.Symbol(unit)))
		if first, space := symbolFirst(tag); first {
			return sign + symbol + space + text, nil
		}
		return sign + text + "\u00a0" + symbol, nil
	case "percent":
		text += "%"
	}
	return sign + text, nil
}

type errCurrency string

func (e errCurrency) Error() string {
	return `money needs its currency: { style: "currency", currency: "BRL" }`
}

// symbolFirst tells where a language writes the symbol of a currency.
func symbolFirst(tag language.Tag) (bool, string) {
	base, _ := tag.Base()
	region, _ := tag.Region()
	switch base.String() {
	case "en", "ja", "zh", "ko", "th", "hi":
		return true, ""
	case "pt":
		return region.String() != "PT", "\u00a0"
	case "nl":
		return true, "\u00a0"
	case "es":
		switch region.String() {
		case "MX", "US", "GT", "HN", "NI", "PA", "SV", "PR":
			return true, ""
		case "ES":
			return false, ""
		}
		return true, "\u00a0"
	}
	return false, ""
}

// dayNames are the months and the days of the week, long and short.
var dayNames = map[string]struct{ months, monthsShort, days, daysShort []string }{
	"en": {strings.Fields("January February March April May June July August September October November December"),
		strings.Fields("Jan Feb Mar Apr May Jun Jul Aug Sep Oct Nov Dec"),
		strings.Fields("Sunday Monday Tuesday Wednesday Thursday Friday Saturday"), strings.Fields("Sun Mon Tue Wed Thu Fri Sat")},
	"pt": {strings.Fields("janeiro fevereiro março abril maio junho julho agosto setembro outubro novembro dezembro"),
		strings.Fields("jan. fev. mar. abr. mai. jun. jul. ago. set. out. nov. dez."),
		strings.Fields("domingo segunda-feira terça-feira quarta-feira quinta-feira sexta-feira sábado"), strings.Fields("dom. seg. ter. qua. qui. sex. sáb.")},
	"es": {strings.Fields("enero febrero marzo abril mayo junio julio agosto septiembre octubre noviembre diciembre"),
		strings.Fields("ene feb mar abr may jun jul ago sept oct nov dic"),
		strings.Fields("domingo lunes martes miércoles jueves viernes sábado"), strings.Fields("dom lun mar mié jue vie sáb")},
}

func localeDate(t time.Time, tag language.Tag, o localeOptions, date, clock bool) string {
	base, _ := tag.Base()
	lang := base.String()
	switch o.DateStyle {
	case "full":
		o.Weekday, o.Day, o.Month, o.Year = "long", "numeric", "long", "numeric"
	case "long":
		o.Day, o.Month, o.Year = "numeric", "long", "numeric"
	case "medium":
		o.Day, o.Month, o.Year = "numeric", "short", "numeric"
	case "short":
		o.Day, o.Month, o.Year = "numeric", "numeric", "2-digit"
	}
	if o.TimeStyle != "" {
		o.Hour, o.Minute = "2-digit", "2-digit"
		if o.TimeStyle != "short" {
			o.Second = "2-digit"
		}
	}
	asked := o.Weekday+o.Day+o.Month+o.Year != ""
	askedClock := o.Hour+o.Minute+o.Second != ""
	if date && !asked && (!askedClock || !clock) {
		o.Day, o.Month, o.Year = "numeric", "numeric", "numeric"
	}
	if clock && !askedClock && (!asked || !date) {
		o.Hour, o.Minute, o.Second = "2-digit", "2-digit", "2-digit"
	}
	var out []string
	if o.Weekday+o.Day+o.Month+o.Year != "" {
		out = append(out, writeDay(t, lang, tag, o))
	}
	if o.Hour+o.Minute+o.Second != "" {
		out = append(out, writeClock(t, lang, tag, o))
	}
	return strings.Join(out, ", ")
}

func isUS(lang string, tag language.Tag) bool {
	region, _ := tag.Region()
	return lang == "en" && region.String() == "US"
}

func writeDay(t time.Time, lang string, tag language.Tag, o localeOptions) string {
	names, named := dayNames[lang]
	year := strconv.Itoa(t.Year())
	if o.Year == "2-digit" {
		year = t.Format("06")
	} else if o.Year == "" {
		year = ""
	}
	day := ""
	if o.Day != "" {
		day = strconv.Itoa(t.Day())
	}
	weekday := ""
	if named && o.Weekday != "" {
		if weekday = names.days[t.Weekday()]; o.Weekday != "long" {
			weekday = names.daysShort[t.Weekday()]
		}
	}
	join := func(sep string, parts ...string) string {
		var has []string
		for _, p := range parts {
			if p != "" {
				has = append(has, p)
			}
		}
		return strings.Join(has, sep)
	}
	if named && (o.Month == "long" || o.Month == "short") {
		month := names.months[t.Month()-1]
		if o.Month == "short" {
			month = names.monthsShort[t.Month()-1]
		}
		switch {
		case lang == "en" && isUS(lang, tag):
			if text := join(" ", month, day); year != "" && day != "" {
				return join(", ", weekday, text, year)
			} else {
				return join(", ", weekday, join(" ", text, year))
			}
		case lang == "en", lang == "es" && o.Month == "short":
			return join(", ", weekday, join(" ", day, month, year))
		}
		return join(", ", weekday, join(" de ", day, month, year))
	}
	two := func(n int) string { return twoDigits(n) }
	month := ""
	if o.Month != "" {
		month = two(int(t.Month()))
	}
	if day != "" {
		day = two(t.Day())
	}
	var text string
	switch lang {
	case "en":
		if text = join("/", day, month, year); isUS(lang, tag) {
			if o.Day != "2-digit" && day != "" {
				day = strconv.Itoa(t.Day())
			}
			if o.Month != "2-digit" && month != "" {
				month = strconv.Itoa(int(t.Month()))
			}
			text = join("/", month, day, year)
		}
	case "pt", "es", "fr", "it", "ca", "gl", "el", "vi", "id":
		text = join("/", day, month, year)
	case "de", "ru", "pl", "tr", "cs", "sk", "fi", "nb", "no", "da", "uk", "ro", "bg", "hr", "et", "lv":
		text = join(".", day, month, year)
	case "nl":
		text = join("-", day, month, year)
	case "ja", "zh":
		text = join("/", year, month, day)
	default:
		text = join("-", year, month, day)
	}
	return join(", ", weekday, text)
}

func twoDigits(n int) string {
	if n < 10 {
		return "0" + strconv.Itoa(n)
	}
	return strconv.Itoa(n)
}

func writeClock(t time.Time, lang string, tag language.Tag, o localeOptions) string {
	twelve := isUS(lang, tag)
	if o.Hour12 != nil {
		twelve = *o.Hour12
	}
	var parts []string
	if o.Hour != "" {
		hour := twoDigits(t.Hour())
		if twelve {
			hour = strconv.Itoa((t.Hour()+11)%12 + 1)
		}
		parts = append(parts, hour)
	}
	if o.Minute != "" {
		parts = append(parts, twoDigits(t.Minute()))
	}
	if o.Second != "" {
		parts = append(parts, twoDigits(t.Second()))
	}
	text := strings.Join(parts, ":")
	if twelve && o.Hour != "" {
		text += t.Format(" PM")
	}
	return text
}
