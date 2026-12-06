package clock

import (
	"math"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestParseISO6709(t *testing.T) {
	tests := []struct {
		in       string
		lat, lon float64
	}{
		{"+5540+01235", 55 + 40.0/60, 12 + 35.0/60},                               // Copenhagen
		{"-3352+15113", -(33 + 52.0/60), 151 + 13.0/60},                           // Sydney
		{"+404251-0740023", 40 + 42.0/60 + 51.0/3600, -(74 + 0.0/60 + 23.0/3600)}, // New York
	}
	for _, tt := range tests {
		lat, lon, ok := parseISO6709(tt.in)
		if !ok || math.Abs(lat-tt.lat) > 1e-9 || math.Abs(lon-tt.lon) > 1e-9 {
			t.Errorf("parseISO6709(%q) = %v, %v, %v; want %v, %v", tt.in, lat, lon, ok, tt.lat, tt.lon)
		}
	}
}

func TestZoneTabCoversZones(t *testing.T) {
	zones := parseZoneTab(zoneTab)
	for _, z := range []string{"Europe/Copenhagen", "America/New_York", "Asia/Tokyo", "Australia/Sydney"} {
		if _, ok := zones[z]; !ok {
			t.Errorf("zone.tab has no %s", z)
		}
	}
}

func TestHandler(t *testing.T) {
	h := Handler()
	for path, want := range map[string]int{
		"/":              http.StatusOK,
		"/Europe/London": http.StatusOK,
		"/favicon.ico":   http.StatusNotFound,
		"/.env":          http.StatusNotFound,
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != want {
			t.Errorf("GET %s = %d, want %d", path, w.Code, want)
		}
		if want == http.StatusOK && !strings.Contains(w.Body.String(), `"Europe/Copenhagen":[55.6`) {
			t.Errorf("GET %s: page does not carry the zone coordinates", path)
		}
	}
}

func TestNow(t *testing.T) {
	w := httptest.NewRecorder()
	Handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/now", nil))

	ms, err := strconv.ParseInt(w.Body.String(), 10, 64)
	if w.Code != http.StatusOK || err != nil {
		t.Fatalf("GET /api/now = %d %q", w.Code, w.Body.String())
	}
	if d := time.Since(time.UnixMilli(ms)); d < 0 || d > time.Second {
		t.Errorf("GET /api/now is %v off", d)
	}
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Error("GET /api/now may be cached")
	}
}
