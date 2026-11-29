package fuelprices

import (
	"fmt"
	"strings"
	"time"
)

// lang is one language edition of the HTML pages. Danish is served unprefixed
// and is the default; every other edition lives under its own prefix.
type lang struct {
	Code   string
	Prefix string // "" for Danish, "/en" for English
	// Endonym is the language's name in itself. It labels the language
	// switcher, which is read by someone who wants that language.
	Endonym  string
	weekdays [7]string
	months   [12]string
	comma    bool // decimal comma
	msgs     map[string]string
}

var langs = []lang{
	{
		Code: "da", Prefix: "", Endonym: "Dansk", comma: true,
		weekdays: [7]string{"søndag", "mandag", "tirsdag", "onsdag", "torsdag", "fredag", "lørdag"},
		months:   [12]string{"januar", "februar", "marts", "april", "maj", "juni", "juli", "august", "september", "oktober", "november", "december"},
		msgs: map[string]string{
			"title":            "Brændstofpriser",
			"nav.today":        "I dag",
			"nav.historical":   "Historik",
			"day.prev":         "Forrige dag",
			"day.next":         "Næste dag",
			"change.caption":   "Ændring fra dagen før · sidste 30 dage",
			"change.unchanged": "uændret",
			"change.earlier":   "Tidligere",
			"change.until":     "indtil",
			"price.missing":    "Ingen pris endnu",
			"form.fuel":        "Brændstof",
			"form.from":        "Fra",
			"form.to":          "Til",
			"form.show":        "Vis",
			"chart.empty":      "Ingen priser i perioden.",
			"footer.source":    "Datakilde:",
		},
	},
	{
		Code: "en", Prefix: "/en", Endonym: "English",
		weekdays: [7]string{"Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"},
		months:   [12]string{"January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"},
		msgs: map[string]string{
			"title":            "Fuel Prices",
			"nav.today":        "Today",
			"nav.historical":   "History",
			"day.prev":         "Previous day",
			"day.next":         "Next day",
			"change.caption":   "Change from the day before · last 30 days",
			"change.unchanged": "unchanged",
			"change.earlier":   "Earlier",
			"change.until":     "until",
			"price.missing":    "No price yet",
			"form.fuel":        "Fuel",
			"form.from":        "From",
			"form.to":          "To",
			"form.show":        "Show",
			"chart.empty":      "No prices in this period.",
			"footer.source":    "Data source:",
		},
	},
}

// T looks up a message. A missing key is an error, which fails template
// execution, so TestPagesRender catches it rather than a visitor.
func (l lang) T(key string) (string, error) {
	msg, ok := l.msgs[key]
	if !ok {
		return "", fmt.Errorf("lang %s: no message %q", l.Code, key)
	}
	return msg, nil
}

// Price formats a price with two decimals, in the edition's decimal separator.
func (l lang) Price(p float64) string {
	s := fmt.Sprintf("%.2f", p)
	if l.comma {
		s = strings.Replace(s, ".", ",", 1)
	}
	return s
}

// Day formats a day in words: "fredag 27. november 2026", "Friday 27 November 2026".
func (l lang) Day(t time.Time) string {
	dot := ""
	if l.Code == "da" {
		dot = "."
	}
	return fmt.Sprintf("%s %d%s %s %d", l.weekdays[t.Weekday()], t.Day(), dot, l.months[t.Month()-1], t.Year())
}
