package fuelprices

import (
	"bytes"
	"embed"
	"html/template"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/bjarke-xyz/div/internal/fuelprices/fuel"
)

//go:embed templates/*.html
var templateFS embed.FS

// pages holds each page's template set per language code. The sets are
// parsed per language so that t, price and day close over it, and the
// templates need not pass the language around.
var pages = parsePages()

func parsePages() map[string]map[string]*template.Template {
	sets := map[string]map[string]*template.Template{}
	for _, l := range langs {
		funcs := template.FuncMap{
			"t":     l.T,
			"fuel":  func(t fuel.Type) string { return t.Name(fuel.Language(l.Code)) },
			"price": l.Price,
			"day":   l.Day,
			"date":  func(t time.Time) string { return t.Format(time.DateOnly) },
			"clock": func(t time.Time) string { return t.In(fuel.Copenhagen).Format("15:04") },
		}
		sets[l.Code] = map[string]*template.Template{}
		for _, name := range []string{"index", "historical"} {
			sets[l.Code][name] = template.Must(template.New("layout.html").Funcs(funcs).
				ParseFS(templateFS, "templates/layout.html", "templates/"+name+".html"))
		}
	}
	return sets
}

// displayOrder is the order fuels are listed in, petrol before diesel.
var displayOrder = []fuel.Type{fuel.Unleaded95, fuel.Octane100, fuel.Diesel}

// page is what every template sees. Query is the request's query string, kept
// so links and forms carry the fuel type and colours along.
type page struct {
	Lang      lang
	Langs     []lang
	Path      string
	Query     url.Values
	FuelType  fuel.Type
	Fuels     []fuel.Type
	BgColor   string
	TextColor string
	Data      any
}

// hexColor guards the bgColor and textColor parameters, which let the page be
// embedded with matching colours.
var hexColor = regexp.MustCompile(`^[0-9a-fA-F]{3,8}$`)

func newPage(r *http.Request, l lang, data any) page {
	q := r.URL.Query()
	p := page{
		Lang:     l,
		Langs:    langs,
		Path:     r.URL.Path,
		Query:    q,
		FuelType: fuel.ParseType(q.Get("type")),
		Fuels:    displayOrder,
		Data:     data,
	}
	if c := q.Get("bgColor"); hexColor.MatchString(c) {
		p.BgColor = c
	}
	if c := q.Get("textColor"); hexColor.MatchString(c) {
		p.TextColor = c
	}
	return p
}

// Href returns a path within the page's language edition.
func (p page) Href(path string) string {
	return p.Lang.Prefix + path
}

// With returns the current page's URL with key set to value.
func (p page) With(key, value string) string {
	q := url.Values{}
	for k, v := range p.Query {
		q[k] = v
	}
	q.Set(key, value)
	return p.Path + "?" + q.Encode()
}

// In returns the current page, query and all, in another language edition.
func (p page) In(l lang) string {
	path := strings.TrimPrefix(p.Path, p.Lang.Prefix)
	if path == "" {
		path = "/"
	}
	u := l.Prefix + path
	if len(p.Query) > 0 {
		u += "?" + p.Query.Encode()
	}
	return u
}

// Hidden returns the query parameters a form must resubmit, other than the
// ones it has inputs for.
func (p page) Hidden(except ...string) map[string]string {
	h := map[string]string{}
	for k := range p.Query {
		h[k] = p.Query.Get(k)
	}
	for _, k := range except {
		delete(h, k)
	}
	return h
}

// render executes into a buffer first, so a template error becomes a 500
// rather than a page cut off part way.
func render(w http.ResponseWriter, name string, p page) {
	var b bytes.Buffer
	if err := pages[p.Lang.Code][name].Execute(&b, p); err != nil {
		slog.Error("render failed", "page", name, "lang", p.Lang.Code, "error", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	b.WriteTo(w)
}

// fuelRow is one fuel on the front page.
type fuelRow struct {
	Type   fuel.Type
	Today  *fuel.Price
	Change *change // nil unless both the day and the day before have a price
	Trend  *chart  // the last 30 days, drawn as a sparkline
}

type change struct {
	Dir    string // "up", "down" or "same"
	Amount float64
}

func newChange(before, after float64) *change {
	d := math.Round((after-before)*100) / 100 // in whole øre, free of float noise
	switch {
	case d > 0:
		return &change{"up", d}
	case d < 0:
		return &change{"down", -d}
	}
	return &change{"same", 0}
}

func (s *Server) handleIndex(l lang) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		today := fuel.Day(time.Now())
		day := fuel.ParseDay(r.URL.Query().Get("now"), today)
		if day.After(today) {
			day = today
		}
		p := newPage(r, l, nil)

		trendFrom := fuel.AddDays(day, -29)
		var rows []fuelRow
		for _, t := range displayOrder {
			prices, err := s.store.PricesBetween(r.Context(), t, trendFrom, day)
			if err != nil {
				slog.Error("get prices failed", "error", err)
				http.Error(w, "internal error", http.StatusInternalServerError)
				return
			}
			row := fuelRow{Type: t}
			if n := len(prices); n > 0 && prices[n-1].Date.Equal(day) {
				row.Today = &prices[n-1]
				if n > 1 && prices[n-2].Date.Equal(fuel.AddDays(day, -1)) {
					row.Change = newChange(prices[n-2].Price, prices[n-1].Price)
				}
			}
			if len(prices) > 1 {
				row.Trend = newChart(prices)
			}
			rows = append(rows, row)
		}
		p.Data = struct {
			Day, PrevDay, NextDay, TrendFrom time.Time
			IsToday                          bool
			Rows                             []fuelRow
		}{day, fuel.AddDays(day, -1), fuel.AddDays(day, 1), trendFrom, !day.Before(today), rows}
		render(w, "index", p)
	}
}

func (s *Server) handleHistorical(l lang) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		today := fuel.Day(time.Now())
		from := fuel.ParseDay(r.URL.Query().Get("from"), fuel.AddDays(today, -365))
		to := fuel.ParseDay(r.URL.Query().Get("to"), today)
		p := newPage(r, l, nil)

		prices, err := s.store.PricesBetween(r.Context(), p.FuelType, from, to)
		if err != nil {
			slog.Error("get prices failed", "error", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		p.Data = struct {
			From, To time.Time
			Chart    *chart
		}{from, to, newChart(prices)}
		render(w, "historical", p)
	}
}

// chart is a line chart of prices, laid out for an SVG viewBox of
// chartWidth x chartHeight.
type chart struct {
	Points      []chartPoint
	Min, Max    float64
	First, Last time.Time
}

type chartPoint struct {
	X, Y float64
	// The hover band is the strip of the chart closest to this point; hovering
	// anywhere in it shows the point's label.
	BandX, BandW float64
	// The label sits beside the point, flipped left in the right half so it
	// stays inside the chart.
	LabelX float64
	Anchor string
	Date   time.Time
	Price  float64
}

const chartWidth, chartHeight = 800.0, 300.0

func newChart(prices []fuel.Price) *chart {
	if len(prices) == 0 {
		return nil
	}
	c := &chart{Min: prices[0].Price, Max: prices[0].Price, First: prices[0].Date, Last: prices[len(prices)-1].Date}
	for _, p := range prices {
		c.Min, c.Max = min(c.Min, p.Price), max(c.Max, p.Price)
	}
	span := max(c.Max-c.Min, 0.01) // a flat line still needs a scale
	steps := max(float64(len(prices)-1), 1)
	bandW := round1(chartWidth / steps)
	for i, p := range prices {
		pt := chartPoint{
			X:      round1(float64(i) / steps * chartWidth),
			Y:      round1(chartHeight - (p.Price-c.Min)/span*chartHeight),
			Anchor: "start",
			Date:   p.Date,
			Price:  p.Price,
		}
		// Clamped so the end bands stay inside the chart.
		pt.BandX = max(pt.X-bandW/2, 0)
		pt.BandW = min(pt.X+bandW/2, chartWidth) - pt.BandX
		pt.LabelX = pt.X + 8
		if pt.X > chartWidth/2 {
			pt.Anchor, pt.LabelX = "end", pt.X-8
		}
		c.Points = append(c.Points, pt)
	}
	return c
}

func round1(f float64) float64 { return math.Round(f*10) / 10 }
