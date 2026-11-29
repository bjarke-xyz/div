// Package stonks serves stonks.bjarke.xyz: stock and fund prices scraped from
// Yahoo Finance and Börse Frankfurt, read mostly by spreadsheets
// (Google Sheets =IMPORTHTML, LibreOffice Calc ?format=xml).
package stonks

import (
	"bytes"
	"context"
	"database/sql"
	"embed"
	"encoding/xml"
	"fmt"
	"html/template"
	"io/fs"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/bjarke-xyz/div/internal/cache"
	"github.com/bjarke-xyz/div/internal/httpx"
	"github.com/bjarke-xyz/div/internal/jobmetrics"
	"github.com/bjarke-xyz/div/internal/stonks/chart"
)

//go:embed static views/*.html
var files embed.FS

type Site struct {
	store  *store
	cache  *cache.Cache
	jobKey string
}

func New(db *sql.DB, c *cache.Cache, jobKey string) *Site {
	return &Site{store: &store{db: db}, cache: c, jobKey: jobKey}
}

func (s *Site) Handler() http.Handler {
	mux := http.NewServeMux()

	// cron-job.org calls /api/job on weekdays, 08-17 UTC: 36h spans the
	// longest regular gap, Friday evening to Monday morning, with room to spare.
	jobmetrics.Register("scrape-quotes", 36*time.Hour)
	mux.Handle("POST /api/job", httpx.RequireKey(s.jobKey, s.handleJob))

	static, _ := fs.Sub(files, "static")
	mux.Handle("GET /static/", immutableCache(http.StripPrefix("/static/", http.FileServerFS(static))))
	for _, name := range []string{"favicon.ico", "favicon-16x16.png", "favicon-32x32.png", "apple-touch-icon.png", "site.webmanifest"} {
		mux.HandleFunc("GET /"+name, func(w http.ResponseWriter, r *http.Request) { http.ServeFileFS(w, r, static, name) })
	}

	// "/{$}" matches only "/"; a bare "GET /" would swallow every unmatched path.
	mux.HandleFunc("GET /{$}", s.handleIndex)
	mux.HandleFunc("GET /quote/{symbol}", s.handleQuote)
	// Bookmarked and spreadsheet URLs may carry a trailing slash.
	mux.HandleFunc("GET /quote/{symbol}/{$}", func(w http.ResponseWriter, r *http.Request) {
		target := strings.TrimSuffix(r.URL.Path, "/")
		if r.URL.RawQuery != "" {
			target += "?" + r.URL.RawQuery
		}
		http.Redirect(w, r, target, http.StatusMovedPermanently)
	})
	return mux
}

func (s *Site) handleJob(w http.ResponseWriter, r *http.Request) {
	run := func(ctx context.Context) error {
		return jobmetrics.Run("scrape-quotes", func() error { return s.scrape(ctx) })
	}
	if r.URL.Query().Get("fireAndForget") == "true" {
		// Detached from the request so the scrape outlives the response.
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		go func() {
			defer cancel()
			run(ctx)
		}()
	} else if err := run(r.Context()); err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func (s *Site) handleIndex(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, http.StatusOK, "index.html", "stonks", nil)
}

func (s *Site) handleQuote(w http.ResponseWriter, r *http.Request) {
	ticker := r.PathValue("symbol")
	q := r.URL.Query()
	duration, err := time.ParseDuration(q.Get("duration"))
	if err != nil {
		duration = 24 * time.Hour
	}
	now := time.Now().UTC()
	to := time.Date(now.Year(), now.Month(), now.Day(), 23, 59, 59, 0, time.UTC)

	quote, err := s.getQuote(r.Context(), ticker, to.Add(-duration), to)
	if err != nil {
		s.renderError(w, r, err)
		return
	}
	if currency := q.Get("currency"); currency != "" {
		if quote, err = convertQuote(quote, currency); err != nil {
			s.renderError(w, r, err)
			return
		}
	}

	if q.Get("format") == "xml" {
		// No XML declaration and this exact content type: what gin's c.XML
		// wrote, and what the spreadsheets reading it were built against.
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		xml.NewEncoder(w).Encode(quote.ToSerializableQuote())
		return
	}
	var svg template.HTML
	if q.Get("chart") != "false" {
		svg = template.HTML(makeChart(quote))
	}
	page := "quote.html"
	if q.Get("format") == "table" {
		page = "quote_table.html"
	}
	s.render(w, r, http.StatusOK, page, quote.Symbol.Symbol+" | Quote", struct {
		Quote    Quote
		ChartSvg template.HTML
	}{quote, svg})
}

func makeChart(q Quote) string {
	if len(q.HistoricalPrices) == 0 {
		return ""
	}
	layout := "15:04"
	first, last := q.HistoricalPrices[0].Timestamp, q.HistoricalPrices[len(q.HistoricalPrices)-1].Timestamp
	if last.Sub(first) > 24*time.Hour {
		layout = "01-02T15:04"
	}
	values := make([]float64, len(q.HistoricalPrices))
	labels := make([]string, len(q.HistoricalPrices))
	for i, p := range q.HistoricalPrices {
		values[i] = p.Price.InexactFloat64()
		labels[i] = p.Timestamp.Format(layout)
	}
	return chart.LineChart{Title: q.Price.Currency, Legend: q.Symbol.Symbol, XLabels: labels, Values: values}.SVG()
}

// immutableCache marks the cache-busted css and js as permanently cacheable.
// It wraps StripPrefix so it sees the full path.
func immutableCache(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/static/js") || strings.HasPrefix(r.URL.Path, "/static/css") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		next.ServeHTTP(w, r)
	})
}

// Each page gets its own template set, since every page defines the
// "content" template that layout.html renders.
var pages = func() map[string]*template.Template {
	funcs := template.FuncMap{
		"rfc3339": func(t time.Time) string { return t.Format(time.RFC3339) },
		"stamp":   func(t time.Time) string { return t.Format(time.Stamp) },
	}
	m := map[string]*template.Template{}
	for _, page := range []string{"index.html", "quote.html", "quote_table.html", "error.html"} {
		m[page] = template.Must(template.New(page).Funcs(funcs).ParseFS(files, "views/layout.html", "views/"+page))
	}
	return m
}()

// started busts the stylesheet cache once per deploy.
var started = time.Now().Unix()

type page struct {
	Path, Title   string
	UnixBuildTime int64
	Data          any
}

// render buffers the page, so a template error neither sends half a page nor
// commits a status code.
func (s *Site) render(w http.ResponseWriter, r *http.Request, status int, name, title string, data any) {
	var buf bytes.Buffer
	p := page{Path: r.URL.Path, Title: title + " | stonks", UnixBuildTime: started, Data: data}
	if err := pages[name].ExecuteTemplate(&buf, "layout.html", p); err != nil {
		slog.Error("rendering page failed", "page", name, "error", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	buf.WriteTo(w)
}

func (s *Site) renderError(w http.ResponseWriter, r *http.Request, err error) {
	slog.Error("handler error", "path", r.URL.Path, "error", err)
	s.render(w, r, http.StatusInternalServerError, "error.html", "error", fmt.Sprint(err))
}
