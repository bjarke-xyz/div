// Package server wires the JSON API and the embedded frontend onto one mux.
//
// There is no web framework here, and no CORS layer: the API is only ever
// called by the pages this same binary serves, from the same origin.
package server

import (
	"encoding/json"
	"io/fs"
	"log/slog"
	"net/http"
	"time"

	"github.com/bjarke-xyz/div/internal/fooddays"
	"github.com/bjarke-xyz/div/internal/httpx"
	"github.com/bjarke-xyz/div/internal/jobmetrics"
	"github.com/bjarke-xyz/div/internal/va"
)

type Server struct {
	va       *va.Service
	fooddays *fooddays.Service
	jobKey   string
	dist     fs.FS
}

func New(vaService *va.Service, foodDaysService *fooddays.Service, jobKey string, dist fs.FS) *Server {
	return &Server{va: vaService, fooddays: foodDaysService, jobKey: jobKey, dist: dist}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("POST /api/dates/naturaldate/parse", s.handleParseDate)
	mux.HandleFunc("GET /api/food-days/events", s.handleFoodDays)
	mux.HandleFunc("GET /api/va/cities", s.handleCities)
	mux.HandleFunc("GET /api/va/sun", s.handleSun)
	mux.HandleFunc("GET /api/va/weather", s.handleWeather)
	mux.HandleFunc("GET /api/va/proxy/dmi/symbol/{id}/icon.svg", s.handleDMIIcon)
	// cron-job.org calls cache-refresh hourly. It fans out to 24 requests across four sites.
	jobmetrics.Register("cache-refresh", time.Hour)
	mux.Handle("POST /api/va/cache-refresh", httpx.RequireKey(s.jobKey, s.handleCacheRefresh))

	// Registered last and as a bare prefix: it is the catch-all, and every
	// route above is more specific, so ServeMux prefers them.
	mux.Handle("/", spaHandler(s.dist))

	return mux
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Error("write json failed", "error", err)
	}
}
