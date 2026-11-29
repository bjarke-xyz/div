package fuelprices

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"github.com/bjarke-xyz/div/internal/fuelprices/fuel"
	"github.com/bjarke-xyz/div/internal/httpx"
	"github.com/bjarke-xyz/div/internal/jobmetrics"
)

// Server serves fuelprices.bjarke.xyz: the HTML pages and the JSON API that
// the iOS shortcut reads.
type Server struct {
	store   *fuel.Store
	fetcher *fuel.Fetcher
	jobKey  string
}

func New(store *fuel.Store, fetcher *fuel.Fetcher, jobKey string) *Server {
	return &Server{store: store, fetcher: fetcher, jobKey: jobKey}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	// cron-job.org calls /api/job every few minutes between 10 and 16 UTC; one
	// success a day keeps the prices current.
	jobmetrics.Register("fetch-prices", 24*time.Hour)
	mux.Handle("POST /api/job", httpx.RequireKey(s.jobKey, s.handleJob))
	mux.HandleFunc("GET /api/prices", s.handlePrices)
	for _, l := range langs {
		mux.HandleFunc("GET "+l.Prefix+"/{$}", s.handleIndex(l))
		mux.HandleFunc("GET "+l.Prefix+"/historical", s.handleHistorical(l))
		if l.Prefix != "" {
			mux.Handle("GET "+l.Prefix, http.RedirectHandler(l.Prefix+"/", http.StatusMovedPermanently))
		}
	}
	return mux
}

func (s *Server) handleJob(w http.ResponseWriter, r *http.Request) {
	err := jobmetrics.Run("fetch-prices", func() error { return s.fetcher.Fetch(r.Context()) })
	if err != nil {
		http.Error(w, "fetch failed", http.StatusInternalServerError)
		return
	}
	w.Write([]byte("success"))
}

func (s *Server) handlePrices(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	day := fuel.ParseDay(q.Get("now"), fuel.Day(time.Now()))
	fuelType := fuel.ParseType(firstOf(q.Get("type"), q.Get("fueltype")))
	language := fuel.ParseLanguage(firstOf(q.Get("lang"), q.Get("language")))

	// Both failure paths answer 200: the iOS shortcut reads .message and would
	// otherwise treat the response as a hard failure.
	prices, err := s.store.PricesForDay(r.Context(), fuelType, day)
	if err != nil {
		slog.Error("get prices for day failed", "error", err)
		writeJSON(w, http.StatusOK, errorObj(fuel.ErrorText(language)))
		return
	}
	if prices == nil {
		writeJSON(w, http.StatusOK, errorObj(fuel.ErrorText(language)))
		return
	}

	writeJSON(w, http.StatusOK, struct {
		Message string         `json:"message"`
		Prices  fuel.DayPrices `json:"prices"`
	}{Message: fuel.Text(language, *prices, fuelType), Prices: *prices})
}

// errorObj mirrors the original response, which repeats the message in both
// fields.
func errorObj(msg string) any {
	return struct {
		Message string `json:"message"`
		Error   string `json:"error"`
	}{Message: msg, Error: msg}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Error("write json failed", "error", err)
	}
}

func firstOf(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
